package dissect

import (
	"encoding/binary"
	"sort"
)

// The in-game scoreboard (Y11S2+) is one stat row object per player, a child of the player object:
//
//	1B [u64 player object] EB 21 9B 38 [u64 stat row]
//	1B [u64 player object] 27 C0 8D CA ... 22 07 94 9B DC [n][username]   (within 256 bytes)
//	23 [u64 stat row] [u32 hash][u8 n][value] (22 [u32 hash][u8 n][value])*
//
// Values are match totals: the round's file starts with the totals before the round and updates
// them as they change. See docs/FORMAT.md, "Scoreboard".
const (
	statKills   uint32 = 0x9DB1D21C
	statDeaths  uint32 = 0x725D9CCD
	statAssists uint32 = 0x9E7F734D
	statPlants  uint32 = 0xD2D4A331
	statScore   uint32 = 0x804FDAEC
	statUnknown uint32 = 0xF4F41083 // always 0 in the pro rounds checked
)

var (
	statRowLink    = []byte{0xEB, 0x21, 0x9B, 0x38}
	playerObjectID = []byte{0x27, 0xC0, 0x8D, 0xCA}
	playerNameProp = []byte{0x22, 0x07, 0x94, 0x9B, 0xDC}
)

// ScoreboardValues are a player's match totals on the scoreboard. Score can go negative (team kills).
type ScoreboardValues struct {
	Kills   int `json:"kills"`
	Deaths  int `json:"deaths"`
	Assists int `json:"assists"`
	Plants  int `json:"plants"`
	Score   int `json:"score"`
}

// ScoreboardRow is one player's scoreboard row: match totals when the round's file starts and at its
// end. The scoreboard credits a kill to the player who downed the victim; the kill feed names the
// player who finished them (see docs/FORMAT.md).
type ScoreboardRow struct {
	Username string           `json:"username"`
	Start    ScoreboardValues `json:"start"`
	End      ScoreboardValues `json:"end"`
	Entity   uint64           `json:"entity"`
	Updates  int              `json:"updates"`
	Others   int              `json:"others,omitempty"` // further rows with this username (reconnects)
	// Ticks at which the kill and death totals went up during the round.
	KillTicks  []int `json:"killTicks,omitempty"`
	DeathTicks []int `json:"deathTicks,omitempty"`
	// ScoreTicks are the score's changes during the round: [tick, change].
	ScoreTicks [][2]int `json:"scoreTicks,omitempty"`
}

// Round returns this round's change on the scoreboard.
func (row ScoreboardRow) Round() ScoreboardValues {
	return ScoreboardValues{
		Kills:   row.End.Kills - row.Start.Kills,
		Deaths:  row.End.Deaths - row.Start.Deaths,
		Assists: row.End.Assists - row.Start.Assists,
		Plants:  row.End.Plants - row.Start.Plants,
		Score:   row.End.Score - row.Start.Score,
	}
}

func setStat(v *ScoreboardValues, hash uint32, value int) {
	switch hash {
	case statKills:
		v.Kills = value
	case statDeaths:
		v.Deaths = value
	case statAssists:
		v.Assists = value
	case statPlants:
		v.Plants = value
	case statScore:
		v.Score = value
	}
}

// readScoreboardRows decodes every player's stat row into r.ScoreboardRows, in header order.
func (r *Reader) readScoreboardRows() {
	b := r.b
	parents := make(map[uint64]uint64) // stat row -> player object
	linked := make(map[uint64][]int)   // stat row -> offsets of its link records
	for i := indexFrom(b, statRowLink, 9); i >= 0; i = indexFrom(b, statRowLink, i+1) {
		if b[i-9] != 0x1B || i+12 > len(b) {
			continue
		}
		row := binary.LittleEndian.Uint64(b[i+4:])
		parents[row] = binary.LittleEndian.Uint64(b[i-8:])
		linked[row] = append(linked[row], i)
	}
	// The totals before the round follow the row's link record directly; their tick is meaningless.
	snapshot := func(row uint64, offset int) bool {
		for _, l := range linked[row] {
			if offset > l && offset-l <= 64 {
				return true
			}
		}
		return false
	}
	names := playerObjectNames(b) // player object -> username
	type update struct {
		tick, offset int
		hash         uint32
		value        int
	}
	rows := make(map[string][]ScoreboardRow)
	key := make([]byte, 9)
	key[0] = 0x23
	for row, object := range parents {
		username, ok := names[object]
		if !ok || r.PlayerIndexByUsername(username) < 0 {
			continue
		}
		binary.LittleEndian.PutUint64(key[1:], row)
		var updates []update
		for i := indexFrom(b, key, 0); i >= 0; i = indexFrom(b, key, i+1) {
			tick := tickBefore(b, i)
			if snapshot(row, i) || (r.lastTick > 0 && tick > r.lastTick) {
				tick = -1
			}
			for o := i + 9; o+5 <= len(b); {
				hash := binary.LittleEndian.Uint32(b[o:])
				n := int(b[o+4])
				if o+5+n > len(b) {
					break
				}
				if n == 4 {
					value := int(int32(binary.LittleEndian.Uint32(b[o+5:])))
					updates = append(updates, update{tick, o, hash, value})
				}
				o += 5 + n
				if o >= len(b) || b[o] != 0x22 {
					break
				}
				o++
			}
		}
		if len(updates) == 0 {
			continue
		}
		// Values written before the first tick block (the totals before the round) come first.
		sort.SliceStable(updates, func(a, c int) bool {
			if updates[a].tick != updates[c].tick {
				return updates[a].tick < updates[c].tick
			}
			return updates[a].offset < updates[c].offset
		})
		sr := ScoreboardRow{Username: username, Entity: row, Updates: len(updates)}
		seen := make(map[uint32]bool)
		for _, u := range updates {
			if !seen[u.hash] {
				seen[u.hash] = true
				setStat(&sr.Start, u.hash, u.value)
			} else if u.tick >= 0 {
				switch {
				case u.hash == statKills && u.value > sr.End.Kills:
					sr.KillTicks = append(sr.KillTicks, u.tick)
				case u.hash == statDeaths && u.value > sr.End.Deaths:
					sr.DeathTicks = append(sr.DeathTicks, u.tick)
				case u.hash == statScore && u.value != sr.End.Score:
					sr.ScoreTicks = append(sr.ScoreTicks, [2]int{u.tick, u.value - sr.End.Score})
				}
			}
			setStat(&sr.End, u.hash, u.value)
		}
		rows[username] = append(rows[username], sr)
	}
	r.ScoreboardRows = r.ScoreboardRows[:0]
	for _, p := range r.Header.Players {
		candidates := rows[p.Username]
		if len(candidates) == 0 {
			continue
		}
		// A player who reconnected can have a second row; keep the one updated most.
		best := candidates[0]
		for _, c := range candidates[1:] {
			if c.Updates > best.Updates {
				best = c
			}
		}
		best.Others = len(candidates) - 1
		r.ScoreboardRows = append(r.ScoreboardRows, best)
	}
}
