package dissect

import (
	"encoding/binary"
	"math"
	"slices"
	"sort"

	"github.com/rs/zerolog/log"
)

// Player lists before the entity stream are chains of entries
//
//	[u64 player ID][u8 type][u8 mask][header rest][fields by mask bit]
//
// The header is [type][mask][0xFF], or [type][mask][u8 slot][u8][0xFF] when type has both 0x08 and 0x10
// set (0x39, 0xF9). The mask selects the fields that follow, in this order:
//
//	0x01  [u8][u64 entity] the drone slot (one more u8 before the entity when type has 0x80)
//	0x10  8 bytes, not decoded
//	0x04  [u64 entity] the character slot: the body the player controls, 0 when cleared
//
// Over 60 pro rounds every decoded character slot named the player's own character (or, for Skopos,
// one of her two shells) and never another player's. See docs/FORMAT.md.
//
// Y11S4 renumbered the mask (slotLayoutY11S4): 0x01 is the character slot and 0x04 the 8-byte field,
// which now comes before it; entries with mask 0x00 still carry an entity (drones), never the
// player's character. bodyLinks reads the layout of the replay's version (Y11S4 from code version 10050079)
// and falls back to the other one only when it links more players.

// bodyLink is a character slot assignment: from tick on the player controls entity (0: none).
type bodyLink struct {
	tick   int
	entity uint64
}

// slotLayout is a way of reading the mask of a player list entry.
type slotLayout int

const (
	slotLayoutClassic slotLayout = iota // through Y11S3
	slotLayoutY11S4
)

// characterSlot decodes the character slot of the entry starting at o, right after a player ID.
func characterSlot(b []byte, o int, layout slotLayout) (uint64, bool) {
	if o+3 > len(b) {
		return 0, false
	}
	kind, mask := b[o], b[o+1]
	header := 3
	if kind&0x18 == 0x18 {
		header = 5
	}
	if o+header > len(b) || b[o+header-1] != 0xFF {
		return 0, false
	}
	p := o + header
	switch layout {
	case slotLayoutY11S4:
		// 0x01 character slot, 0x04 eight bytes before it; other bits have not been seen with a slot.
		if mask&0x01 == 0 || mask&^0x05 != 0 {
			return 0, false
		}
		if mask&0x04 != 0 {
			p += 8
		}
	default:
		// Bits 0x02, 0x08, 0x40 and 0x80 have not been seen with a character slot; their fields are unknown.
		if mask&0x04 == 0 || mask&0xCA != 0 {
			return 0, false
		}
		if mask&0x01 != 0 {
			p += 1 + 8
			if kind&0x80 != 0 {
				p++
			}
		}
		if mask&0x10 != 0 {
			p += 8
		}
	}
	if p+8 > len(b) {
		return 0, false
	}
	v := binary.LittleEndian.Uint64(b[p:])
	if v != 0 && !isEntityID(v) {
		return 0, false
	}
	return v, true
}

// recordingSlot decodes a character slot entry of the recording player in Team Deathmatch, starting at
// o right after the player ID. Their entries lack the 0xFF that ends the header of other players' entries:
//
//	[u8 type][0x01][u64 entity]                    e.g. 07 01 17 C0 06 F0 00 00 00 00 (a respawn)
//	[u8 type][0x01][3 bytes][u64 entity]           type with 0x08 and 0x10 set (39 01 00 01 01 ..., the opening snapshot)
//
// The entity is 0 when the slot is cleared (02 01 or 03 01 and eight zero bytes, at each death).
func recordingSlot(b []byte, o int) (uint64, bool) {
	if o+2 > len(b) || b[o+1] != 0x01 {
		return 0, false
	}
	p := o + 2
	if b[o]&0x18 == 0x18 {
		p += 3
	}
	if p+8 > len(b) {
		return 0, false
	}
	v := binary.LittleEndian.Uint64(b[p:])
	if v != 0 && !isEntityID(v) {
		return 0, false
	}
	return v, true
}

func isEntityID(v uint64) bool {
	return v>>32 == 0 && v>>24 == 0xF0
}

// bodyLinks returns each player's character slot assignments in file order (which is tick order). It reads
// the slots in the layout of the replay's version and tries the other layout only when that leaves a
// player unlinked, keeping it only if it links more players: builds between the versions seen so far, or
// a version constant set too early or too late, still read.
func (r *Reader) bodyLinks(streamStart int) [][]bodyLink {
	primary, fallback := slotLayoutClassic, slotLayoutY11S4
	if r.Header.CodeVersion >= Y11S4 {
		primary, fallback = slotLayoutY11S4, slotLayoutClassic
	}
	links := r.bodyLinksWith(streamStart, primary)
	linked, players := linkedPlayers(links), 0
	for _, p := range r.Header.Players {
		if p.ID != 0 {
			players++
		}
	}
	if linked < players {
		other := r.bodyLinksWith(streamStart, fallback)
		if n := linkedPlayers(other); n > linked {
			log.Debug().Int("version", r.Header.CodeVersion).Int("players", n).Int("versionLayout", linked).Msg("movement: character slots read in the other layout")
			return other
		}
	}
	return links
}

func (r *Reader) bodyLinksWith(streamStart int, layout slotLayout) [][]bodyLink {
	links := make([][]bodyLink, len(r.Header.Players))
	if streamStart < 0 {
		streamStart = len(r.b)
	}
	id := make([]byte, 8)
	for playerIndex, player := range r.Header.Players {
		if player.ID == 0 || player.ReplacedBy != "" {
			continue
		}
		binary.LittleEndian.PutUint64(id, player.ID)
		for i := indexFrom(r.b, id, 0); i >= 0 && i < streamStart; i = indexFrom(r.b, id, i+1) {
			if entity, ok := characterSlot(r.b, i+8, layout); ok {
				links[playerIndex] = append(links[playerIndex], bodyLink{tickBefore(r.b, i), entity})
			}
		}
	}
	// In Team Deathmatch the recording player's entries have their own header (recordingSlot); without
	// them that player's track ended at the first death.
	if r.Header.MatchType == TeamDeathmatch {
		for playerIndex, player := range r.Header.Players {
			if player.ID == 0 || player.ID != r.Header.RecordingPlayerID || len(links[playerIndex]) > 0 {
				continue
			}
			binary.LittleEndian.PutUint64(id, player.ID)
			for i := indexFrom(r.b, id, 0); i >= 0 && i < streamStart; i = indexFrom(r.b, id, i+1) {
				if entity, ok := recordingSlot(r.b, i+8); ok {
					links[playerIndex] = append(links[playerIndex], bodyLink{tickBefore(r.b, i), entity})
				}
			}
		}
	}
	return links
}

// bodyLife is one life of a player in a mode with respawns (Team Deathmatch): the body controlled from
// start until end, the tick the character slot is cleared or names another body (-1: still controlled
// when the recording ends).
type bodyLife struct {
	entity     uint64
	start, end int
}

// splitLives cuts a player's character slot assignments into lives. Each respawn spawns a new body; the
// slot is cleared 0–10 ticks after each death and names the new body at the respawn, a few seconds
// later. A slot that names the body of the life before again continues that life.
func splitLives(links []bodyLink) []bodyLife {
	var lives []bodyLife
	for _, l := range links {
		n := len(lives)
		if n > 0 && l.entity == lives[n-1].entity {
			lives[n-1].end = -1
			continue
		}
		if n > 0 && lives[n-1].end < 0 {
			lives[n-1].end = max(l.tick, lives[n-1].start)
		}
		if l.entity != 0 {
			lives = append(lives, bodyLife{entity: l.entity, start: max(l.tick, 0), end: -1})
		}
	}
	return lives
}

// lifeOf returns the 1-based life whose body is entity (0: none).
func lifeOf(lives []bodyLife, entity uint64) int {
	for k, l := range lives {
		if l.entity == entity {
			return k + 1
		}
	}
	return 0
}

// linkedPlayers counts players with at least one entity in their slots that no other player's slots name.
func linkedPlayers(links [][]bodyLink) int {
	owner := make(map[uint64]int)
	for playerIndex, ls := range links {
		for _, l := range ls {
			if l.entity == 0 {
				continue
			}
			if other, ok := owner[l.entity]; ok && other != playerIndex {
				owner[l.entity] = -1
			} else if !ok {
				owner[l.entity] = playerIndex
			}
		}
	}
	n := 0
	for playerIndex, ls := range links {
		for _, l := range ls {
			if l.entity != 0 && owner[l.entity] == playerIndex {
				n++
				break
			}
		}
	}
	return n
}

// bodies is the result of linking players to the entities they control.
type bodies struct {
	owner map[uint64]int // entity → header player index
	// control holds the character slot timeline of players who switch between several bodies
	// (Skopos and her two shells); a sample of such a body counts only while it is controlled.
	control map[int][]bodyLink
	// listed marks entities named in a character slot (not found by the fallback heuristic).
	listed map[uint64]bool
	// lives holds each player's lives in Team Deathmatch (splitLives); nil in other modes.
	lives map[int][]bodyLife
}

// controlled returns the body a multi-body player controls at tick (0: none).
func controlled(links []bodyLink, tick int) uint64 {
	k := sort.Search(len(links), func(i int) bool { return links[i].tick > tick }) - 1
	if k < 0 {
		return links[0].entity
	}
	return links[k].entity
}

// minCharacterState tells a character's full state (over 1,000 bytes) from a drone's, which names its
// player in the same way, is 220.
const minCharacterState = 500

// maxSeats bounds the seat of a full state: 0 to 4, and 5 for a player of a Y9S4 match with nobody in one of the others.
const maxSeats = 10

// stateOwners reads whose character each body is from the bodies' own full states: the first update of a
// character (and of a drone) ends with
//
//	[u8 seat][u8 team index][u32 role: 3 attack, 4 defence][u64 player ID] (0 to 8 bytes)
//	07 [u8 seat][u8 team index][u64 player ID]                  without the role
//
// Builds before Y10S4 have no controller channel, so no character slots; this names all ten bodies in them.
//
// Before Y10S2 the states end differently: a body's first or second large state has the player ID near its start
// (offset 167 of an attacker's first, 12 to 85 of a defender's second, on nine Y8S1 to Y9S1 rounds). A body is an
// entity whose first state is over 1,000 bytes; earlyStateOwners reads those.
func (r *Reader) stateOwners() map[uint64]int {
	ids := make(map[uint64]int, len(r.Header.Players))
	for i, p := range r.Header.Players {
		if p.ID != 0 && p.ReplacedBy == "" {
			ids[p.ID] = i
		}
	}
	owner := make(map[uint64]int)
	for i := indexFrom(r.b, movementMarker, 12); i >= 0; i = indexFrom(r.b, movementMarker, i+1) {
		size := int(binary.LittleEndian.Uint32(r.b[i-4:]))
		entity := binary.LittleEndian.Uint64(r.b[i-12:])
		if size < minCharacterState || size > 1<<16 || !isEntityID(entity) || i+size > len(r.b) {
			continue
		}
		if _, ok := owner[entity]; ok {
			continue
		}
		end := i + size
		for o := end - 8; o >= end-16; o-- {
			player, ok := ids[binary.LittleEndian.Uint64(r.b[o:])]
			if !ok {
				continue
			}
			team := r.Header.Players[player].TeamIndex
			role := binary.LittleEndian.Uint32(r.b[o-4:])
			full := r.b[o-6] < maxSeats && int(r.b[o-5]) == team && (role == 3 || role == 4)
			short := o == end-8 && r.b[o-3] == 0x07 && r.b[o-2] < maxSeats && int(r.b[o-1]) == team
			if full || short {
				owner[entity] = player
				break
			}
		}
	}
	if len(owner) == 0 {
		return r.earlyStateOwners(ids)
	}
	return owner
}

const (
	earlyBodyState = 1000 // bytes of a body's first state before Y10S2; a drone's is 233 to 245
	earlyIDWithin  = 256  // the player ID starts within this many bytes of the state
)

// earlyStateOwners is stateOwners before Y10S2: the first player ID near the start of a body's large states.
func (r *Reader) earlyStateOwners(ids map[uint64]int) map[uint64]int {
	owner := make(map[uint64]int)
	body := make(map[uint64]bool)
	for i := indexFrom(r.b, movementMarker, 12); i >= 0; i = indexFrom(r.b, movementMarker, i+1) {
		size := int(binary.LittleEndian.Uint32(r.b[i-4:]))
		entity := binary.LittleEndian.Uint64(r.b[i-12:])
		if size > 1<<16 || !isEntityID(entity) || i+size > len(r.b) {
			continue
		}
		if _, seen := body[entity]; !seen {
			body[entity] = size >= earlyBodyState
		}
		if _, ok := owner[entity]; ok || !body[entity] || size < earlyBodyState {
			continue
		}
		for o := i + len(movementMarker); o < i+earlyIDWithin && o+8 <= i+size; o++ {
			if player, ok := ids[binary.LittleEndian.Uint64(r.b[o:])]; ok {
				owner[entity] = player
				break
			}
		}
	}
	return owner
}

// addStateLinks links the players without a character slot to the body whose state names them. Of several bodies
// (Skopos' shells) it takes the one that moved most: nothing says when these builds change shells.
func (r *Reader) addStateLinks(links [][]bodyLink, positions map[uint64]int) {
	missing := false
	for i, p := range r.Header.Players {
		missing = missing || p.ID != 0 && p.ReplacedBy == "" && len(links[i]) == 0
	}
	if !missing {
		return
	}
	best := make(map[int]uint64)
	for entity, player := range r.stateOwners() {
		if len(links[player]) > 0 {
			continue
		}
		if e, ok := best[player]; !ok || positions[entity] > positions[e] || positions[entity] == positions[e] && entity < e {
			best[player] = entity
		}
	}
	for player, entity := range best {
		links[player] = []bodyLink{{0, entity}}
	}
}

// linkBodies links players to their bodies. The character slot of the player lists decides when a
// player has one; players without one fall back to the older heuristic (movementOwners).
func (r *Reader) linkBodies(positions map[uint64]int) bodies {
	streamStart := indexFrom(r.b, movementMarker, 0)
	links := r.bodyLinks(streamStart)
	r.addStateLinks(links, positions)
	res := bodies{owner: make(map[uint64]int), control: make(map[int][]bodyLink), listed: make(map[uint64]bool)}
	claimed := make(map[uint64]int)
	for playerIndex, ls := range links {
		for _, l := range ls {
			if l.entity == 0 {
				continue
			}
			if other, ok := claimed[l.entity]; ok && other != playerIndex {
				claimed[l.entity] = -1
				continue
			}
			claimed[l.entity] = playerIndex
		}
	}
	linked := make([]bool, len(r.Header.Players))
	for playerIndex, ls := range links {
		var distinct []uint64
		seen := make(map[uint64]bool)
		for _, l := range ls {
			if l.entity != 0 && !seen[l.entity] && claimed[l.entity] == playerIndex {
				seen[l.entity] = true
				distinct = append(distinct, l.entity)
			}
		}
		if len(distinct) == 0 {
			continue
		}
		linked[playerIndex] = true
		for _, e := range distinct {
			res.owner[e] = playerIndex
			res.listed[e] = true
		}
		if len(distinct) > 1 {
			res.control[playerIndex] = ls
		}
		if r.Header.MatchType == TeamDeathmatch {
			// Each respawn is a new body: the slot timeline (which the multi-body tracking above follows
			// already) also cuts the track into lives. Bodies another player's slot names are left out.
			own := make([]bodyLink, 0, len(ls))
			for _, l := range ls {
				if l.entity == 0 || claimed[l.entity] == playerIndex {
					own = append(own, l)
				}
			}
			if res.lives == nil {
				res.lives = make(map[int][]bodyLife)
			}
			res.lives[playerIndex] = splitLives(own)
		}
	}
	for entity, playerIndex := range claimed {
		if playerIndex < 0 {
			log.Debug().Hex("entity", []byte{byte(entity >> 24), byte(entity >> 16), byte(entity >> 8), byte(entity)}).Msg("movement: character slot claimed by two players")
		}
	}
	// Fallback for players without a character slot. It never takes a listed entity, nor one spawned
	// as another class than the listed bodies (it linked attackers to their prep drones).
	taken := make(map[uint64]int, len(claimed))
	for entity, playerIndex := range claimed {
		taken[entity] = playerIndex
	}
	if needed := slices.Contains(linked, false); needed {
		kinds := make(map[int]bool)
		spawned := r.readSpawns()
		for _, s := range spawned {
			if res.listed[s.entity] {
				kinds[s.kind] = true
			}
		}
		for _, s := range spawned {
			if s.kind == spawnKindDrone || len(kinds) > 0 && !kinds[s.kind] {
				taken[s.entity] = -1
			}
		}
	}
	for entity, playerIndex := range r.movementOwners(positions, linked, taken) {
		res.owner[entity] = playerIndex
	}
	return res
}

// multiBodyKey is the entity a multi-body track is filed under: the first body controlled.
func multiBodyKey(links []bodyLink) uint64 {
	return multiBodies(links)[0]
}

func multiBodies(links []bodyLink) []uint64 {
	var out []uint64
	seen := make(map[uint64]bool)
	for _, l := range links {
		if l.entity != 0 && !seen[l.entity] {
			seen[l.entity] = true
			out = append(out, l.entity)
		}
	}
	return out
}

// addStaticBodies gives a listed body that never sent a position update a track of one sample at its
// spawn position, such as an attacker who had not moved when the recording ended.
func (r *Reader) addStaticBodies(tracks map[uint64]*PlayerMovement, links bodies, tickAt func(int) int, clock roundClock) {
	missing := make(map[uint64]bool)
	for entity, playerIndex := range links.owner {
		if _, multi := links.control[playerIndex]; multi || !links.listed[entity] || tracks[entity] != nil {
			continue
		}
		missing[entity] = true
	}
	if len(missing) == 0 {
		return
	}
	for entity, sample := range r.spawnSamples(missing, tickAt, clock) {
		player := r.Header.Players[links.owner[entity]]
		tracks[entity] = &PlayerMovement{Username: player.Username, TeamIndex: player.TeamIndex, Entity: entity, Static: true, Samples: []MovementSample{sample}}
	}
}

// spawnSample returns a sample at an entity's spawn position, for a body that never sent a position
// update (a player who did not move before the recording ended).
func (r *Reader) spawnSamples(entities map[uint64]bool, tickAt func(int) int, clock roundClock) map[uint64]MovementSample {
	out := make(map[uint64]MovementSample)
	for _, s := range r.readSpawns() {
		if !entities[s.entity] || s.offset+44 > len(r.b) {
			continue
		}
		if !isWorldCoordinate(s.pos.X, s.pos.Y, s.pos.Z) || s.pos.Z < hiddenZ {
			continue
		}
		tick := tickAt(s.offset)
		if tick < 0 {
			continue
		}
		var yaw float32
		if qz, qw := float32At(r.b, s.offset+36), float32At(r.b, s.offset+40); isUnitish(qz, qw) {
			yaw = facing(2 * math.Atan2(float64(qz), float64(qw)))
		}
		phase, timer, elapsed := clock.at(tick)
		out[s.entity] = MovementSample{Tick: tick, Phase: phase, Clock: timer, Time: elapsed, X: s.pos.X, Y: s.pos.Y, Z: s.pos.Z, Yaw: yaw}
	}
	return out
}

// dropOutOfOrder removes samples whose tick is later than a sample after them. Updates come in tick
// order, so such a tick is wrong: in some rounds the block holding the opening entity snapshot carries a
// coincidental header (tick 18,542 where the next blocks have ticks 256 and 10), which put a body's first
// position at a time it was not there and made the death trim drop the whole track.
func dropOutOfOrder(tracks map[uint64]*PlayerMovement) {
	for _, track := range tracks {
		s := track.Samples
		keep := make([]bool, len(s))
		least := math.MaxInt
		dropped := false
		for k := len(s) - 1; k >= 0; k-- {
			keep[k] = s[k].Tick <= least
			if !keep[k] {
				dropped = true
			}
			least = min(least, s[k].Tick)
		}
		if !dropped {
			continue
		}
		out := s[:0]
		for k, sample := range s {
			if keep[k] {
				out = append(out, sample)
			}
		}
		track.Samples = out
	}
}
