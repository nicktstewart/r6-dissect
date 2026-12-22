package dissect

import (
	"encoding/binary"
	"fmt"
	"sort"
	"strings"

	"github.com/rs/zerolog/log"
)

// Kill feed rows (Y11S2+) are replicated objects in the game-events channel:
//
//	0x23 [u64 row entity] 59 34 E5 8B 04 [u32] then properties until a byte other than 0x22/0x26
//	0x22 [u32 hash][u8 n][n bytes]            a value: u8, u32, u64 or a string of n bytes
//	0x26 [u32 hash][u32 index][u8 n][n bytes] a list element
//
// A row is sent when it appears and again whenever one of its fields changes (the row's age and
// display counters), so a kill is the first appearance of a row entity with a victim. The record's
// tick block gives the exact tick. See docs/FORMAT.md, "Deaths and the kill feed".
const (
	feedKiller        uint32 = 0xBA3C13D9 // string; empty for deaths without a killer
	feedKillerTeam    uint32 = 0x70DE98C1 // 1 recording player's team, 2 the other team, 0 no killer (not the team index)
	feedVictim        uint32 = 0x700F19AC // string
	feedVictimTeam    uint32 = 0x507B2E78 // the same for the victim; equal values: team kill
	feedHeadshot      uint32 = 0x4EA45BC3 // u8 1 = headshot
	feedWeapon        uint32 = 0x65DD6CF8 // u64 hash of the killing weapon or gadget
	feedKillerOp      uint32 = 0xB616D882 // u64 killer's operator
	feedVictimOp      uint32 = 0xD79D9D41 // u64 victim's operator
	feedRowMarkerSize        = 5
)

var feedRowMarker = []byte{0x59, 0x34, 0xE5, 0x8B, 0x04}

type feedRow struct {
	entity   uint64
	strings  map[uint32]string
	values   map[uint32]uint64
	complete bool // the property list ended cleanly
}

// parseFeedRow reads the property list after a feed row marker at offset (the marker's first byte).
func parseFeedRow(b []byte, offset int) feedRow {
	row := feedRow{strings: map[uint32]string{}, values: map[uint32]uint64{}}
	if offset >= 9 && b[offset-9] == 0x23 {
		row.entity = binary.LittleEndian.Uint64(b[offset-8:])
	}
	o := offset + feedRowMarkerSize + 4
	for o+6 <= len(b) {
		switch b[o] {
		case 0x22:
			hash := binary.LittleEndian.Uint32(b[o+1:])
			n := int(b[o+5])
			o += 6
			if o+n > len(b) {
				return row
			}
			v := b[o : o+n]
			switch hash {
			case feedKiller, feedVictim:
				row.strings[hash] = string(v)
			default:
				switch n {
				case 1:
					row.values[hash] = uint64(v[0])
				case 4:
					row.values[hash] = uint64(binary.LittleEndian.Uint32(v))
				case 8:
					row.values[hash] = binary.LittleEndian.Uint64(v)
				}
			}
			o += n
		case 0x26:
			if o+10 > len(b) {
				return row
			}
			o += 10 + int(b[o+9])
		default:
			row.complete = true
			return row
		}
	}
	return row
}

// readY11S2FeedRow records a kill or death from a kill feed row the first time the row appears.
func readY11S2FeedRow(r *Reader) error {
	offset := r.offset - feedRowMarkerSize
	if offset < 0 {
		return nil
	}
	row := parseFeedRow(r.b, offset)
	victim := row.strings[feedVictim]
	killer := row.strings[feedKiller]
	// A player with an empty playername in the header (some Y11S3 players; the name is in no other
	// field of the record either) also has empty names in the feed. Their side of the row still has a
	// team, which is 0 for the missing killer of a death without killer and for rows that are not
	// kills, so the row is theirs. Their username is "", the key used for them everywhere else.
	unnamed := r.hasUnnamedPlayer()
	victimSet := victim != "" || (unnamed && row.values[feedVictimTeam] != 0)
	killerSet := killer != "" || (unnamed && row.values[feedKillerTeam] != 0)
	if !victimSet {
		return nil
	}
	if r.feedRows == nil {
		r.feedRows = make(map[uint64]struct{})
	}
	if row.entity != 0 {
		if _, seen := r.feedRows[row.entity]; seen {
			return nil
		}
		r.feedRows[row.entity] = struct{}{}
	}
	if !killerSet {
		r.recordDeathUpdate(MatchUpdate{
			Type:          Death,
			Username:      victim,
			Time:          r.timeRaw,
			TimeInSeconds: r.time,
			offset:        offset,
		})
		return nil
	}
	headshot := row.values[feedHeadshot] == 1
	u := MatchUpdate{
		Type:          Kill,
		Username:      killer,
		Target:        victim,
		Headshot:      &headshot,
		Time:          r.timeRaw,
		TimeInSeconds: r.time,
		offset:        offset,
	}
	if w := row.values[feedWeapon]; w != 0 {
		u.Weapon = fmt.Sprintf("%X", w)
	}
	if row.values[feedKillerTeam] != 0 && row.values[feedKillerTeam] == row.values[feedVictimTeam] {
		u.TeamKill = true
	}
	r.recordKillUpdate(u)
	return nil
}

// hasUnnamedPlayer reports whether a player in the round has an empty username.
func (r *Reader) hasUnnamedPlayer() bool {
	for _, p := range r.Header.Players {
		if p.Username == "" {
			return true
		}
	}
	return false
}

// PlayerDeath is one player's death in the round, from the kill feed row's tick and the team status channel.
type PlayerDeath struct {
	Username       string  `json:"username"`
	TeamIndex      int     `json:"teamIndex"`
	Tick           int     `json:"tick"`                     // see resolveDeaths
	Phase          string  `json:"phase"`                    // prep, action or planted
	Clock          float64 `json:"clock"`                    // seconds left on the timer (precise millisecond timer)
	Seconds        float64 `json:"seconds,omitempty"`        // the frame time table's time at Tick (Reader.TickSeconds)
	FeedTick       int     `json:"feedTick,omitempty"`       // the kill feed row's tick
	ScoreboardTick int     `json:"scoreboardTick,omitempty"` // the scoreboard row's death total going up
	StatusTick     int     `json:"statusTick,omitempty"`     // the team status showing the player dead
	Source         string  `json:"source"`                   // the signals present, e.g. "feed+scoreboard+status"
	// Team Deathmatch only (respawnDeaths): deaths holds every death; TimelineTick is the timeline event's
	// tick, Killer the timeline's killer (empty for a suicide) and Life the victim's life that ended,
	// counted from 1 (the n-th death of the player ends life n; movement[].lives uses the same numbers).
	TimelineTick int    `json:"timelineTick,omitempty"`
	Killer       string `json:"killer,omitempty"`
	Life         int    `json:"life,omitempty"`
	// Whether the victim or the feed's killer hung on a rappel rope at the death tick (rappel.go).
	VictimOnRappel bool `json:"victimOnRappel,omitempty"`
	KillerOnRappel bool `json:"killerOnRappel,omitempty"`
	// The killing hit from the dead character's animation table (posture.go, Y11S4, with movement):
	// HitDamage the damage class (AR, SMG, LMG, DMR, pistol, shotgun, machine pistol, explosive), HitSide
	// where it came from relative to the victim's body (front, back, left, right, blast), HitZone the body
	// zone code and HitHead whether it is a head zone (1 or 17).
	HitDamage string `json:"hitDamage,omitempty"`
	HitSide   string `json:"hitSide,omitempty"`
	HitZone   int    `json:"hitZone,omitempty"`
	HitHead   bool   `json:"hitHead,omitempty"`
	HitRegion string `json:"hitRegion,omitempty"` // head, arm, torso, pelvis or leg (weapons.go: hitRegion)
}

// teamStatusEntry is a player entry in the team status channel: [u64 player ID][u8 status][u8 flags]
// [u8 0xFF], status bit 0 alive. Entries with status bits 0x40/0x80 carry extra fields after the
// 0xFF, so entries are found by player ID rather than walked.
func (r *Reader) statusDeathTicks() map[int]int {
	deaths := make(map[int]int)
	id := make([]byte, 8)
	for playerIndex, player := range r.Header.Players {
		if player.ID == 0 || player.ReplacedBy != "" {
			continue
		}
		binary.LittleEndian.PutUint64(id, player.ID)
		type entry struct {
			tick  int
			alive bool
		}
		var entries []entry
		for i := indexFrom(r.b, id, 0); i >= 0; i = indexFrom(r.b, id, i+1) {
			if i+11 > len(r.b) || r.b[i+10] != 0xFF || r.b[i+8]&0x3E != 0x20 {
				continue
			}
			tick := tickBefore(r.b, i)
			if tick < 0 {
				continue
			}
			entries = append(entries, entry{tick, r.b[i+8]&1 == 1})
		}
		sort.SliceStable(entries, func(a, b int) bool { return entries[a].tick < entries[b].tick })
		// The death is the last change from alive to dead; a player shown alive later was not dead.
		death := 0
		wasAlive := false
		for _, e := range entries {
			if e.alive {
				wasAlive = true
				death = 0
			} else if wasAlive && death == 0 {
				death = e.tick
			}
		}
		if death > 0 {
			deaths[playerIndex] = death
		}
	}
	return deaths
}

// timerMsMarker is the round timer's precise remaining time, property 0x6C463718 with a u32 of
// milliseconds, on the timer entity ([0x23][u64 entity]) and inside kill events ([0x22]). It counts
// down prep, action and, after a plant, the defuser timer, and drops to 0 when the round ends.
var timerMsMarker = []byte{0x18, 0x37, 0x46, 0x6C, 0x04}

type timerPoint struct {
	tick int
	ms   int
}

// maxTimerSeconds is the longest timer taken as real: custom games run rounds of up to 30 minutes.
const maxTimerSeconds = 3600

// readTimerMs returns the millisecond timer readings in tick order, without the 0 readings (the
// start of the file and the drop at round end).
func (r *Reader) readTimerMs() []timerPoint {
	var pts []timerPoint
	for i := indexFrom(r.b, timerMsMarker, 1); i >= 0; i = indexFrom(r.b, timerMsMarker, i+1) {
		if i+9 > len(r.b) || (r.b[i-1] != 0x22 && (i < 9 || r.b[i-9] != 0x23)) {
			continue
		}
		ms := int(binary.LittleEndian.Uint32(r.b[i+5:]))
		if ms == 0 || ms > maxTimerSeconds*1000 {
			continue
		}
		tick := tickBefore(r.b, i)
		if tick < 0 {
			continue
		}
		pts = append(pts, timerPoint{tick, ms})
	}
	sort.SliceStable(pts, func(a, b int) bool { return pts[a].tick < pts[b].tick })
	return pts
}

// timerAt is the seconds left on the timer at tick: the lowest reading at the last tick with
// readings at or before it.
func timerAt(pts []timerPoint, tick int) (float64, bool) {
	k := sort.Search(len(pts), func(i int) bool { return pts[i].tick > tick }) - 1
	if k < 0 {
		return 0, false
	}
	ms := pts[k].ms
	for j := k - 1; j >= 0 && pts[j].tick == pts[k].tick; j-- {
		if pts[j].ms < ms {
			ms = pts[j].ms
		}
	}
	return float64(ms) / 1000, true
}

// maxDeathLead is how far (seconds) the scoreboard's death count may lead the feed row and still be
// taken as the same death: the row sometimes arrives 0.1–3 s after the scoreboard and the team status
// both show the death.
const maxDeathLead = 3.0

// resolveDeaths gives each death its tick and timer reading and records them in r.Deaths. Three
// signals: the kill feed row's tick, the scoreboard row's death total going up (usually 0–1 tick
// before the feed row) and the team status flip (often 0.1–2 s after). The death tick is the earlier
// of the feed and scoreboard ticks (the scoreboard only when it leads by at most maxDeathLead), else
// the status tick. Feed kills and deaths take that tick and its precise timer reading; TimeInSeconds
// becomes the whole second of that reading, which fixes round-ending kills read after the timer's
// drop to 0. The interpolated whole-second markers (roundClock) read about 1 s low, since marker N is
// sent when the precise timer is just under N+1 s, so the precise timer is used here.
func (r *Reader) resolveDeaths() {
	clock := r.newRoundClock(completedPlant(r.readDefuserFrames()))
	timer := r.readTimerMs()
	if len(timer) > 0 {
		r.lastTick = timer[len(timer)-1].tick
	}
	// The round can end (and the timer drop to 0) on the tick of the last death.
	for _, u := range r.MatchFeedback {
		if u.offset > 0 {
			if tick := tickBefore(r.b, u.offset); tick > r.lastTick {
				r.lastTick = tick
			}
		}
	}
	if r.lastTick > 0 {
		r.lastTick += 100
	}
	r.readScoreboardRows()
	at := deathClock(clock, timer)
	feedTicks := make(map[int]int)
	feedRow := make(map[int]bool) // victims with a feed row, with or without a readable tick
	for i := range r.MatchFeedback {
		u := &r.MatchFeedback[i]
		if (u.Type != Kill && u.Type != Death) || u.offset <= 0 {
			continue
		}
		victim := u.Target
		if u.Type == Death {
			victim = u.Username
		}
		idx := r.PlayerIndexByUsername(victim)
		if idx >= 0 {
			feedRow[idx] = true
		}
		tick := tickBefore(r.b, u.offset)
		if tick < 0 {
			continue
		}
		u.Tick = tick
		if idx >= 0 {
			if _, ok := feedTicks[idx]; !ok {
				feedTicks[idx] = tick
			}
		}
	}
	scoreboardTicks := make(map[string]int)
	for _, row := range r.ScoreboardRows {
		if len(row.DeathTicks) > 0 {
			scoreboardTicks[row.Username] = row.DeathTicks[len(row.DeathTicks)-1]
		}
	}
	statusTicks := r.statusDeathTicks()
	r.Deaths = r.Deaths[:0]
	deathTick := make(map[string]int)
	for idx, player := range r.Header.Players {
		feed, hasFeed := feedTicks[idx]
		status, hasStatus := statusTicks[idx]
		board, hasBoard := scoreboardTicks[player.Username]
		var sources []string
		if !hasFeed && !hasStatus && !hasBoard {
			continue
		}
		if feedRow[idx] && !hasFeed {
			sources = append(sources, "feed (no tick)")
		}
		d := PlayerDeath{Username: player.Username, TeamIndex: player.TeamIndex, FeedTick: feed, StatusTick: status, ScoreboardTick: board}
		switch {
		case hasFeed:
			d.Tick = feed
			sources = append(sources, "feed")
			if hasBoard && board < feed {
				_, a, okA := at(board)
				_, b, okB := at(feed)
				if okA && okB && a-b >= 0 && a-b <= maxDeathLead {
					d.Tick = board
				}
			}
		case hasBoard:
			d.Tick = board
		default:
			d.Tick = status
		}
		if hasBoard {
			sources = append(sources, "scoreboard")
		}
		if hasStatus {
			sources = append(sources, "status")
		}
		d.Source = strings.Join(sources, "+")
		d.Phase, d.Clock, _ = at(d.Tick)
		deathTick[player.Username] = d.Tick
		r.Deaths = append(r.Deaths, d)
	}
	sort.SliceStable(r.Deaths, func(a, b int) bool { return r.Deaths[a].Tick < r.Deaths[b].Tick })
	for i := range r.MatchFeedback {
		u := &r.MatchFeedback[i]
		if (u.Type != Kill && u.Type != Death) || u.offset <= 0 {
			continue
		}
		victim := u.Target
		if u.Type == Death {
			victim = u.Username
		}
		// A row near the end of the file can have no readable tick; the scoreboard still has the death.
		if tick, ok := deathTick[victim]; ok && (u.Tick == 0 || tick < u.Tick) {
			u.Tick = tick
		}
		if u.Tick == 0 {
			continue
		}
		if phase, seconds, ok := at(u.Tick); ok {
			u.Phase, u.Clock = phase, seconds
			whole := int(seconds)
			u.TimeInSeconds = float64(whole)
			u.Time = fmt.Sprintf("%d:%02d", whole/60, whole%60)
		}
	}
	log.Debug().Int("deaths", len(r.Deaths)).Msg("deaths resolved")
}

// deathClock gives a tick's phase (from the round clock) and seconds on the timer (the precise
// millisecond timer when it has a reading, else the round clock).
func deathClock(clock roundClock, timer []timerPoint) func(tick int) (string, float64, bool) {
	return func(tick int) (phase string, seconds float64, ok bool) {
		if len(clock.phases) > 0 {
			phase, seconds, _ = clock.at(tick)
			ok = true
		}
		if precise, found := timerAt(timer, tick); found {
			seconds, ok = precise, true
		}
		return phase, seconds, ok
	}
}

// respawnDeaths fills r.Deaths with every death of a Team Deathmatch round, one entry per death, and
// replaces the kill feed rows of matchFeedback with the timeline's (timelineFeed). resolveDeaths keeps
// one death per player, which with respawns is the first one only, and the recycled feed rows miss most
// deaths. The timeline lists every kill, team kill and suicide with its tick; a death is matched to the
// nearest unused rise of the victim's scoreboard death total within timelineMatchTicks, and the death's
// tick is the earlier of the two (as resolveDeaths takes the earlier of the feed and the scoreboard).
// Run after readTimeline and before readHealth.
func (r *Reader) respawnDeaths() {
	if len(r.Timeline) == 0 {
		return
	}
	r.timelineFeed()
	at := deathClock(r.newRoundClock(completedPlant(r.readDefuserFrames())), r.readTimerMs())
	board := make(map[string][]int)
	for _, row := range r.ScoreboardRows {
		board[row.Username] = append(board[row.Username], row.DeathTicks...)
	}
	used := make(map[string][]bool, len(board))
	for name, ticks := range board {
		used[name] = make([]bool, len(ticks))
	}
	lives := make(map[int]int)
	var deaths []PlayerDeath
	for _, t := range r.Timeline {
		if (t.raw.Kind != tlKill && t.raw.Kind != tlTeamKill && t.raw.Kind != tlSuicide) || t.targetIdx < 0 {
			continue
		}
		p := r.Header.Players[t.targetIdx]
		d := PlayerDeath{Username: p.Username, TeamIndex: p.TeamIndex, Tick: t.Tick, TimelineTick: t.Tick}
		if t.raw.Kind != tlSuicide && t.actorIdx >= 0 && t.actorIdx != t.targetIdx {
			d.Killer = t.Actor
		}
		sources := []string{"timeline"}
		best, bestD := -1, timelineMatchTicks+1
		for k, tick := range board[p.Username] {
			if dd := absInt(tick - t.Tick); !used[p.Username][k] && dd < bestD {
				best, bestD = k, dd
			}
		}
		if best >= 0 {
			used[p.Username][best] = true
			d.ScoreboardTick = board[p.Username][best]
			d.Tick = min(d.Tick, d.ScoreboardTick)
			sources = append(sources, "scoreboard")
		}
		lives[t.targetIdx]++
		d.Life = lives[t.targetIdx]
		d.Source = strings.Join(sources, "+")
		d.Phase, d.Clock, _ = at(d.Tick)
		deaths = append(deaths, d)
	}
	sort.SliceStable(deaths, func(a, b int) bool { return deaths[a].Tick < deaths[b].Tick })
	r.Deaths = deaths
	log.Debug().Int("deaths", len(r.Deaths)).Msg("deaths from the timeline (respawns)")
}
