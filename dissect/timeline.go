package dissect

import (
	"encoding/binary"
	"sort"

	"github.com/rs/zerolog/log"
)

// The timeline channel (TimelineChannel, 0x832DE4EE) is the game's own log of the round: kills, team
// kills, suicides, downs, revives, round phases and defuser events, each with its tick and the players
// as player IDs (the header's playerid). Each entry of the channel holds a list of events; events repeat
// across entries and block boundaries, so they are deduplicated.
//
// The layouts per season were found by Zaesho in an open pull request to SorrowXXX/r6-rec-reverse
// (MIT; format/channels.go: DecodeTimelineY11S1, DecodeTimelineY11S2, DecodeTimelineY11S3). They are
// reimplemented here; the Y9S2 layout is from SorrowXXX/r6-rec-reverse#20 (MIT). See
// docs/format/timeline.md.

// timelineSeat is the 20-byte participant of Y11S2+ events: [u64 player ID][u64 image][u32 side].
type timelineSeat struct {
	PlayerID uint64
	ImageID  uint64
	Side     uint32
}

// noTimelinePlayer is the player ID of a seat without a player (a down without a downer, e.g. a fall).
const noTimelinePlayer = ^uint64(0)

// Timeline event kinds (the tag byte of the Y11S3+ layout; Y11S2 and Y11S1 events are mapped to them).
const (
	tlKill     byte = 1
	tlTeamKill byte = 2
	tlSuicide  byte = 3
	tlDown     byte = 5
	tlRevive   byte = 7
	tlPhase    byte = 9
	tlDefuser  byte = 10
)

// timelineEvent is one decoded event, in any season's layout.
type timelineEvent struct {
	Kind     byte
	Tick     uint32
	Weapon   uint64
	Source   uint64
	Actor    timelineSeat
	Target   timelineSeat
	Headshot bool
	Phase    uint32 // tlPhase: the new phase
	Action   byte   // tlDefuser: the action
}

// maxTimelineEvents bounds an entry's event count (a round has a few dozen).
const maxTimelineEvents = 4096

// tlCursor reads little-endian values and records a short read.
type tlCursor struct {
	b   []byte
	p   int
	bad bool
}

func (c *tlCursor) need(n int) bool {
	if c.bad || c.p+n > len(c.b) {
		c.bad = true
		return false
	}
	return true
}

func (c *tlCursor) u8() byte {
	if !c.need(1) {
		return 0
	}
	c.p++
	return c.b[c.p-1]
}

func (c *tlCursor) u32() uint32 {
	if !c.need(4) {
		return 0
	}
	c.p += 4
	return binary.LittleEndian.Uint32(c.b[c.p-4:])
}

func (c *tlCursor) u64() uint64 {
	if !c.need(8) {
		return 0
	}
	c.p += 8
	return binary.LittleEndian.Uint64(c.b[c.p-8:])
}

func (c *tlCursor) seat() timelineSeat {
	return timelineSeat{PlayerID: c.u64(), ImageID: c.u64(), Side: c.u32()}
}

// count reads a u32 list length and checks that the rest of the payload can hold it.
func (c *tlCursor) count(minSize int) int {
	n := int(c.u32())
	if c.bad || n > maxTimelineEvents || n*minSize > len(c.b)-c.p {
		c.bad = true
		return 0
	}
	return n
}

// decodeTimelineY11S3 reads the Y11S3+ layout (also Y11S4): [u32 n] then n tagged events
// [u8 kind][u32 tick] + a body per kind:
//
//	1 kill, 2 team kill  [u64 weapon][u64 source][seat actor][seat target][u8 headshot]
//	3 suicide            [u64 weapon][u64 source][seat target]
//	5 down, 7 revive     [u64 source][seat actor][seat target]
//	9 phase              [u32 phase]
//	10 defuser           [seat actor][u8 action]
//
// ok is false unless the payload is read exactly.
func decodeTimelineY11S3(b []byte) (events []timelineEvent, ok bool) {
	c := &tlCursor{b: b}
	n := c.count(9)
	for i := 0; i < n && !c.bad; i++ {
		ev := timelineEvent{Kind: c.u8(), Tick: c.u32()}
		switch ev.Kind {
		case tlKill, tlTeamKill:
			ev.Weapon, ev.Source = c.u64(), c.u64()
			ev.Actor, ev.Target = c.seat(), c.seat()
			ev.Headshot = c.u8() != 0
		case tlSuicide:
			ev.Weapon, ev.Source = c.u64(), c.u64()
			ev.Target = c.seat()
		case tlDown, tlRevive:
			ev.Source = c.u64()
			ev.Actor, ev.Target = c.seat(), c.seat()
		case tlPhase:
			ev.Phase = c.u32()
		case tlDefuser:
			ev.Actor = c.seat()
			ev.Action = c.u8()
		default:
			return nil, false
		}
		events = append(events, ev)
	}
	if c.bad || c.p != len(b) {
		return nil, false
	}
	return events, true
}

// decodeTimelineY11S2 reads the Y11S2 layout: u32-counted lists in a row:
//
//	kills    [u32 tick][u32 kind][seat killer][seat victim][u64 weapon][u64 source][u8 headshot]  65 B, kind 3 a team kill
//	downs    [u32 tick][seat downer][seat victim][u64 source]                                     52 B
//	revives  [u32 tick][seat reviver][seat revived][u64 source]                                   52 B
//	phases   [u32 tick][u32 phase]                                                                8 B
//	defuser  [u32 tick][u32 action][u64 source][seat player]                                      36 B
//
// The defuser list is missing in some Y11S2 builds (9769907 and 9820472 have it; the reference
// implementation's builds did not), so it is read only when bytes are left.
func decodeTimelineY11S2(b []byte) (events []timelineEvent, ok bool) {
	c := &tlCursor{b: b}
	n := c.count(65)
	for i := 0; i < n && !c.bad; i++ {
		ev := timelineEvent{Kind: tlKill, Tick: c.u32()}
		if c.u32() == 3 {
			ev.Kind = tlTeamKill
		}
		ev.Actor, ev.Target = c.seat(), c.seat()
		ev.Weapon, ev.Source = c.u64(), c.u64()
		ev.Headshot = c.u8() != 0
		events = append(events, ev)
	}
	for _, kind := range []byte{tlDown, tlRevive} {
		n := c.count(52)
		for i := 0; i < n && !c.bad; i++ {
			ev := timelineEvent{Kind: kind, Tick: c.u32()}
			ev.Actor, ev.Target = c.seat(), c.seat()
			ev.Source = c.u64()
			events = append(events, ev)
		}
	}
	n = c.count(8)
	for i := 0; i < n && !c.bad; i++ {
		events = append(events, timelineEvent{Kind: tlPhase, Tick: c.u32(), Phase: c.u32()})
	}
	if !c.bad && c.p < len(b) {
		n = c.count(36)
		for i := 0; i < n && !c.bad; i++ {
			ev := timelineEvent{Kind: tlDefuser, Tick: c.u32()}
			action := c.u32()
			ev.Action = byte(action)
			if action > 0xFF {
				c.bad = true
			}
			ev.Source = c.u64()
			ev.Actor = c.seat()
			events = append(events, ev)
		}
	}
	if c.bad || c.p != len(b) {
		return nil, false
	}
	return events, true
}

// decodeTimelineY11S1 reads the Y11S1 layout: [u32 n] then n fixed records of 57 bytes
// [u32 tick][u32 kind][u64 source][u64 killer][u64 victim][16 bytes][u64 weapon][u8 headshot], or of
// 41 bytes without the 16 bytes. Only kills are known in it; kind 3 is read as a team kill as in Y11S2.
// Not checked on local replays (none are Y11S1).
func decodeTimelineY11S1(b []byte) (events []timelineEvent, ok bool) {
	if len(b) < 4 {
		return nil, false
	}
	n := int(binary.LittleEndian.Uint32(b))
	if n > maxTimelineEvents {
		return nil, false
	}
	var stride int
	switch len(b) - 4 {
	case 57 * n:
		stride = 57
	case 41 * n:
		stride = 41
	default:
		return nil, false
	}
	for p := 4; p+stride <= len(b); p += stride {
		ev := timelineEvent{
			Kind:   tlKill,
			Tick:   binary.LittleEndian.Uint32(b[p:]),
			Source: binary.LittleEndian.Uint64(b[p+8:]),
			Actor:  timelineSeat{PlayerID: binary.LittleEndian.Uint64(b[p+16:])},
			Target: timelineSeat{PlayerID: binary.LittleEndian.Uint64(b[p+24:])},
		}
		if binary.LittleEndian.Uint32(b[p+4:]) == 3 {
			ev.Kind = tlTeamKill
		}
		ev.Weapon = binary.LittleEndian.Uint64(b[p+stride-9:])
		ev.Headshot = b[p+stride-1] != 0
		events = append(events, ev)
	}
	return events, true
}

// decodeTimelineY9S2 reads the Y9S2 layout (measured on code 8365666), two u32-counted lists after a
// leading zero word:
//
//	[u32 0]
//	[u32 n] kills   n x [u32 tick][u32 kind][u64 killer ref][u32 side][u8 ordinal]   21 B
//	[u32 n] phases  n x [u32 tick][u32 phase]                                        8 B
//
// The killer ref is a per-round entity reference, not a player ID, and there is no victim or weapon, so
// kills carry only their tick. Kind is 1 on every record seen. Phases are 1 round start, 2 action phase
// start, 3 round end (not the Y11 codes, where 3 starts the action phase). A non-zero leading word would
// head a list of unknown size and is rejected. From SorrowXXX/r6-rec-reverse#20 (MIT, format/channels.go:
// DecodeTimelineY9S2), reimplemented here.
func decodeTimelineY9S2(b []byte) (events []timelineEvent, ok bool) {
	c := &tlCursor{b: b}
	if c.u32() != 0 || c.bad {
		return nil, false
	}
	n := c.count(21)
	for i := 0; i < n && !c.bad; i++ {
		ev := timelineEvent{Kind: tlKill, Tick: c.u32()}
		c.u32()             // kind, 1
		ev.Source = c.u64() // killer ref
		c.u32()             // side
		c.u8()              // the killer's kill count in the round
		events = append(events, ev)
	}
	n = c.count(8)
	for i := 0; i < n && !c.bad; i++ {
		events = append(events, timelineEvent{Kind: tlPhase, Tick: c.u32(), Phase: c.u32()})
	}
	if c.bad || c.p != len(b) {
		return nil, false
	}
	return events, true
}

// decodeTimelineEntry reads one entry's payload in the first layout that reads it exactly: Y11S3+,
// then Y11S2, then (before Y11S2 builds only) Y11S1. Before Y11S1 the Y9S2 layout is tried first.
func decodeTimelineEntry(b []byte, code int) ([]timelineEvent, bool) {
	if code < Y11S1 {
		if ev, ok := decodeTimelineY9S2(b); ok {
			return ev, true
		}
	}
	if ev, ok := decodeTimelineY11S3(b); ok {
		return ev, true
	}
	if ev, ok := decodeTimelineY11S2(b); ok {
		return ev, true
	}
	if code < Y11S2 {
		return decodeTimelineY11S1(b)
	}
	return nil, false
}

// dedupeTimeline merges the events of all entries: an event repeated in later entries (or in the
// next block's first entry) is kept once. Events are sorted by tick, keeping their order within a tick.
func dedupeTimeline(entries [][]timelineEvent) []timelineEvent {
	seen := make(map[timelineEvent]struct{})
	var out []timelineEvent
	for _, evs := range entries {
		for _, ev := range evs {
			if _, ok := seen[ev]; ok {
				continue
			}
			seen[ev] = struct{}{}
			out = append(out, ev)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Tick < out[j].Tick })
	return out
}

// TimelineEvent is one event of the timeline channel.
type TimelineEvent struct {
	// kill, teamKill, suicide, down, revive, phase or defuser
	Type    string  `json:"type"`
	Tick    int     `json:"tick"`
	Seconds float64 `json:"seconds,omitempty"` // the frame time table's time at Tick (see Reader.TickSeconds)
	Phase   string  `json:"phase,omitempty"`   // the round clock's phase at Tick (prep, action, planted)
	Clock   float64 `json:"clock"`             // seconds left on the timer at Tick
	Time    float64 `json:"time"`              // seconds since the action began (see clock.go)
	// The acting player (killer, downer, reviver, defuser player) and the target (victim, revived
	// player); a player ID not in the header is left as ActorID / TargetID.
	Actor      string  `json:"actor,omitempty"`
	ActorID    uint64  `json:"actorID,omitempty"`
	Target     string  `json:"target,omitempty"`
	TargetID   uint64  `json:"targetID,omitempty"`
	Weapon     string  `json:"weapon,omitempty"` // weapon or gadget hash (hex), as in the kill feed
	WeaponName string  `json:"weaponName,omitempty"`
	Headshot   bool    `json:"headshot,omitempty"`
	RoundPhase *uint32 `json:"roundPhase,omitempty"` // phase events: the raw phase (3: the action phase began)
	Action     *int    `json:"action,omitempty"`     // defuser events: the raw action (1 plant started, 2 plant completed)
	actorIdx   int     // header player index, -1 when unknown
	targetIdx  int     // the same for the target
	raw        timelineEvent
}

var timelineTypes = map[byte]string{
	tlKill: "kill", tlTeamKill: "teamKill", tlSuicide: "suicide", tlDown: "down", tlRevive: "revive",
	tlPhase: "phase", tlDefuser: "defuser",
}

// readTimeline decodes the timeline channel into r.Timeline. Run after the header and deaths are read
// (the clock is rebuilt here).
func (r *Reader) readTimeline() {
	entries := r.channel(TimelineChannel)
	if len(entries) == 0 {
		return
	}
	var lists [][]timelineEvent
	failed := 0
	for _, e := range entries {
		if e.Len == 0 {
			continue
		}
		evs, ok := decodeTimelineEntry(r.b[e.Off:e.Off+e.Len], r.Header.CodeVersion)
		if !ok {
			failed++
			continue
		}
		lists = append(lists, evs)
	}
	events := dedupeTimeline(lists)
	if failed > 0 {
		log.Debug().Int("entries", len(entries)).Int("failed", failed).Msg("timeline entries not decoded")
	}
	if len(events) == 0 {
		return
	}
	byID := make(map[uint64]int, len(r.Header.Players))
	for i, p := range r.Header.Players {
		if p.ID != 0 {
			byID[p.ID] = i
		}
	}
	clock := r.newRoundClock(completedPlant(r.readDefuserFrames()))
	limit := r.tickLimit()
	for _, ev := range events {
		if int(ev.Tick) > limit {
			continue // a record that is not one: a Y10S3 round had a suicide 93 hours in
		}
		t := TimelineEvent{Type: timelineTypes[ev.Kind], Tick: int(ev.Tick), actorIdx: -1, targetIdx: -1, raw: ev}
		t.Seconds = r.tickSeconds3(t.Tick)
		t.Phase, t.Clock, t.Time = clock.at(t.Tick)
		name := func(id uint64) (string, uint64, int) {
			if id == 0 || id == noTimelinePlayer {
				return "", 0, -1
			}
			if k, ok := byID[id]; ok {
				return r.Header.Players[k].Username, 0, k
			}
			return "", id, -1
		}
		switch ev.Kind {
		case tlKill, tlTeamKill, tlSuicide:
			if ev.Weapon != 0 {
				t.Weapon, t.WeaponName = hashHex(ev.Weapon), WeaponName(ev.Weapon)
			}
			t.Headshot = ev.Headshot
		case tlPhase:
			p := ev.Phase
			t.RoundPhase = &p
		case tlDefuser:
			a := int(ev.Action)
			t.Action = &a
		}
		t.Actor, t.ActorID, t.actorIdx = name(ev.Actor.PlayerID)
		t.Target, t.TargetID, t.targetIdx = name(ev.Target.PlayerID)
		r.Timeline = append(r.Timeline, t)
	}
	log.Debug().Int("events", len(r.Timeline)).Msg("timeline")
}
