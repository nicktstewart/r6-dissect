package dissect

import (
	"bytes"
	"encoding/binary"
	"encoding/json"

	"github.com/rs/zerolog/log"
)

// Operator ban entries use the same object layout as a player's operator entry:
//
//	22 b3 6f 6a 4a 01 <role>            role: 0 = defender op, 1 = attacker op
//	22 21 13 a4 79 08 <u64 roleportrait>
//	...
//	da 69 14 d5 08 <u64 roleimage>
//	23 <obj> 18 ff ca 5e 04 <u32> 22 2e 61 a2 a9 04 <u32 group>
//
// Player entries and attacker swaps have no group property (2e61a2a9) after the role image,
// which is what tells a ban apart. The ban list appears right after the player records
// and again near the end of the file; only the first list is used.
var (
	banIndicator          = []byte{0x22, 0xB3, 0x6F, 0x6A, 0x4A, 0x01}
	banPortraitIndicator  = []byte{0x22, 0x21, 0x13, 0xA4, 0x79, 0x08}
	banRoleImageIndicator = []byte{0xDA, 0x69, 0x14, 0xD5, 0x08}
	banGroupIndicator     = []byte{0x22, 0x2E, 0x61, 0xA2, 0xA9, 0x04}
)

const (
	banRoleImageSearch = 160  // bytes after the portrait id to look for the role image
	banGroupSearch     = 48   // bytes after the role image to look for the group property
	banClusterGap      = 4096 // max distance between entries of one ban list
)

type Ban struct {
	Operator    Operator `json:"-"`
	PortraitID  uint64   `json:"portraitID"`
	RoleImageID uint64   `json:"roleImageID,omitempty"`
	// Role of the banned operator.
	Role TeamRole `json:"role"`
	// TeamIndex is the banning team: attackers ban defenders and defenders ban attackers,
	// for the round the ban first appears in. -1 when team roles are unknown.
	TeamIndex int `json:"teamIndex"`
	// NewThisRound is only set when reading a match folder.
	NewThisRound *bool `json:"newThisRound,omitempty"`
	group        uint32
	offset       int
}

func (b Ban) MarshalJSON() ([]byte, error) {
	type banJSON struct {
		Operator     stringerIntMarshal `json:"operator"`
		PortraitID   uint64             `json:"portraitID"`
		RoleImageID  uint64             `json:"roleImageID,omitempty"`
		Role         TeamRole           `json:"role"`
		TeamIndex    int                `json:"teamIndex"`
		NewThisRound *bool              `json:"newThisRound,omitempty"`
	}
	name := UnknownOperatorName
	if b.Operator != 0 {
		name = b.Operator.Name()
	}
	return json.Marshal(banJSON{
		Operator:     stringerIntMarshal{Name: name, ID: int(b.Operator)},
		PortraitID:   b.PortraitID,
		RoleImageID:  b.RoleImageID,
		Role:         b.Role,
		TeamIndex:    b.TeamIndex,
		NewThisRound: b.NewThisRound,
	})
}

func indexWithin(b []byte, start int, n int, pattern []byte) int {
	if start < 0 || start >= len(b) {
		return -1
	}
	end := start + n
	if end > len(b) {
		end = len(b)
	}
	i := bytes.Index(b[start:end], pattern)
	if i < 0 {
		return -1
	}
	return start + i
}

func readBanEntry(r *Reader) error {
	start := r.offset - len(banIndicator)
	if r.offset+1+len(banPortraitIndicator)+8 > len(r.b) {
		return nil
	}
	roleByte := r.b[r.offset]
	if roleByte > 1 {
		return nil
	}
	i := r.offset + 1
	if !bytes.Equal(r.b[i:i+len(banPortraitIndicator)], banPortraitIndicator) {
		return nil
	}
	i += len(banPortraitIndicator)
	portrait := binary.LittleEndian.Uint64(r.b[i : i+8])
	i += 8
	j := indexWithin(r.b, i, banRoleImageSearch, banRoleImageIndicator)
	if j < 0 || j+len(banRoleImageIndicator)+8 > len(r.b) {
		return nil
	}
	j += len(banRoleImageIndicator)
	roleImage := binary.LittleEndian.Uint64(r.b[j : j+8])
	j += 8
	k := indexWithin(r.b, j, banGroupSearch, banGroupIndicator)
	if k < 0 || k+len(banGroupIndicator)+4 > len(r.b) {
		return nil // player entry or attacker swap
	}
	k += len(banGroupIndicator)
	group := binary.LittleEndian.Uint32(r.b[k : k+4])
	role := Defense
	if roleByte == 1 {
		role = Attack
	}
	r.banEntries = append(r.banEntries, Ban{
		PortraitID:  portrait,
		RoleImageID: roleImage,
		Role:        role,
		TeamIndex:   -1,
		group:       group,
		offset:      start,
	})
	return nil
}

// finalizeBans keeps the first ban list of the round, resolves operators and attributes bans to teams.
func (r *Reader) finalizeBans() {
	bans := make([]Ban, 0)
	seen := make(map[uint64]struct{})
	for i, b := range r.banEntries {
		if i > 0 && b.offset-r.banEntries[i-1].offset > banClusterGap {
			break
		}
		if _, ok := seen[b.PortraitID]; ok {
			continue
		}
		seen[b.PortraitID] = struct{}{}
		b.Operator = r.banOperator(b)
		if b.Operator != 0 {
			if opRole := b.Operator.Role(); opRole != "" && opRole != b.Role {
				log.Warn().Str("operator", b.Operator.String()).Str("entryRole", string(b.Role)).Msg("ban role mismatch")
			}
		} else {
			log.Warn().Uint64("portraitID", b.PortraitID).Uint64("roleImageID", b.RoleImageID).Msg("unknown banned operator")
		}
		b.TeamIndex = r.banningTeam(b.Role)
		bans = append(bans, b)
	}
	r.banEntries = nil
	r.Bans = bans
	log.Debug().Int("bans", len(bans)).Send()
}

// banOperator resolves the portrait id of a ban to an operator. Portrait ids of operators
// nobody plays in the round are only known from operatorByPortrait, so new operators
// must be added there (see "Adding a new operator" in README.md).
func (r *Reader) banOperator(b Ban) Operator {
	if op, ok := operatorByPortrait[b.PortraitID]; ok {
		return op
	}
	if op, ok := operatorByRoleImage[b.RoleImageID]; ok {
		return op
	}
	// Ids that changed (reworks): learn them from this round's players.
	for _, p := range r.Header.Players {
		if p.Operator == 0 {
			continue
		}
		if _, known := _Operator_map[p.Operator]; !known {
			continue
		}
		if (p.RolePortrait != 0 && uint64(p.RolePortrait) == b.PortraitID) ||
			(p.RoleImage != 0 && uint64(p.RoleImage) == b.RoleImageID) {
			return p.Operator
		}
	}
	return 0
}

// banningTeam returns the team that bans an operator of the given role:
// the team on the other side in this round.
func (r *Reader) banningTeam(bannedRole TeamRole) int {
	for i, t := range r.Header.Teams {
		if t.Role != "" && t.Role != bannedRole {
			return i
		}
	}
	return -1
}

// matchBans marks bans that first appear in each round and keeps the banning team
// of a ban from the round it first appeared in. The ban list is rebuilt at a side swap,
// so bans only carry over between rounds with the same team roles.
func matchBans(rounds []*Reader) [][]Ban {
	out := make([][]Ban, len(rounds))
	var prev map[uint64]Ban
	var prevRoles [2]TeamRole
	for i, r := range rounds {
		roles := [2]TeamRole{r.Header.Teams[0].Role, r.Header.Teams[1].Role}
		if i > 0 && roles != prevRoles {
			prev = nil
		}
		prevRoles = roles
		cur := make(map[uint64]Ban, len(r.Bans))
		list := make([]Ban, len(r.Bans))
		for j, b := range r.Bans {
			p, carried := prev[b.PortraitID]
			isNew := !carried
			if carried && p.TeamIndex >= 0 {
				b.TeamIndex = p.TeamIndex
			}
			b.NewThisRound = &isNew
			list[j] = b
			cur[b.PortraitID] = b
		}
		out[i] = list
		prev = cur
	}
	return out
}
