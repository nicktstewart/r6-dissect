package dissect

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"math"
	"sort"
	"strconv"

	"github.com/rs/zerolog/log"
)

// The game-events channel holds one slot object per player, `23 [u64 slot]` followed by properties
// `[u32 hash][u8 length][value]` (later ones prefixed by 0x22). The slot names its player
// (slotPlayerIDProp, a header player ID) and, in `1B [u64 slot]` records, the player's current
// interaction object (slotInteractionProp). That object carries the plant and disable progress while
// its own player holds the action: the kind (interactionKindProp: 0 plant, 1 disable, 2 idle), the
// progress (EB7FA3E9, f32 1 → 0) and the seconds left as text (interactionLeftProp, "6.980"). So the
// object whose progress runs names the player who plants or disables. See docs/FORMAT.md.
var (
	slotPlayerIDProp    = []byte{0xEE, 0xD4, 0x45, 0xC8, 0x08} // C845D4EE, 8 bytes: the player ID
	slotInteractionProp = []byte{0x27, 0xC0, 0x8D, 0xCA}       // CA8DC027: [u64 interaction object]
	interactionKindProp = []byte{0xE5, 0x8C, 0x06, 0xE9}       // E9068CE5, u32
	interactionLeftProp = []byte{0xA9, 0xC8, 0x58, 0xD9}       // D958C8A9, text
	// 484CB451, 8 bytes: a defuser handle. Set on the acting player's object when an attempt starts, and
	// on every defender's object the moment a plant completes (the planted defuser they can now disable).
	interactionDefuserProp = []byte{0x51, 0xB4, 0x4C, 0x48}
)

// defuserProgressMarker is the progress property when another property precedes it in the record. Old
// replays without player slots are read from it alone.
var defuserProgressMarker = []byte{0x22, 0xA9, 0xC8, 0x58, 0xD9}

const (
	interactionPlant   = 0
	interactionDisable = 1
	interactionIdle    = 2
)

// DefuserAction is one continuous plant or disable attempt, read from the progress frames.
type DefuserAction struct {
	Kind      string     `json:"kind"` // "plant" or "disable"
	Start     EntityTime `json:"start"`
	End       EntityTime `json:"end"`
	Left      float64    `json:"secondsLeft"` // progress left when the attempt ended
	Completed bool       `json:"completed"`
	Player    string     `json:"player,omitempty"`
	// "interaction" (the replay's own record: the progress ran on that player's interaction object),
	// "feed" (the in-game feed's start message) or "nearest" (closest player of the acting side, a guess).
	PlayerBy string `json:"playerBy,omitempty"`
	// The defuser's carrier when a plant started (from the defuser's own updates); it must be the planter.
	Carrier  string `json:"carrier,omitempty"`
	Position *Vec3  `json:"position,omitempty"`
}

// DefuserCarry is one stretch of the round during which a player held the defuser.
type DefuserCarry struct {
	Player string      `json:"player"`
	From   EntityTime  `json:"from"`
	To     *EntityTime `json:"to,omitempty"`    // nil when still carried at the end of the replay
	Ended  string      `json:"ended,omitempty"` // "dropped" (on death or by choice), "planted" or "plant interrupted"
	At     *Vec3       `json:"at,omitempty"`    // where it was dropped or placed
	Rest   *Vec3       `json:"rest,omitempty"`  // where it lay last before the next pick-up (after falling or bouncing)
}

type defuserFrame struct {
	tick   int
	text   bool    // a seconds-left value
	handle bool    // a defuser handle was set (neither text nor kind)
	left   float64 // seconds left; -1 for an empty value
	kind   int     // interaction kind set in this record, -1 if none
	entity uint64  // interaction object, 0 for frames read without slots
	player int     // header player index of the interaction object, -1 if unknown
	team   int     // that player's team index, -1 if unknown
	offset int     // position in the replay
}

// readDefuserFrames returns the progress frames, attributed to players through their interaction
// objects when the replay has player slots, else from the bare progress marker.
func (r *Reader) readDefuserFrames() []defuserFrame {
	if links := r.interactionLinks(); len(links) > 0 {
		if frames := r.interactionFrames(links); len(frames) > 0 {
			return frames
		}
	}
	var frames []defuserFrame
	for i := indexFrom(r.b, defuserProgressMarker, 0); i >= 0; i = indexFrom(r.b, defuserProgressMarker, i+1) {
		left, ok := progressText(r.b, i+1)
		if !ok || left < 0 {
			continue
		}
		tick := tickBefore(r.b, i)
		if tick < 0 {
			continue
		}
		frames = append(frames, defuserFrame{tick: tick, text: true, left: left, kind: -1, player: -1, team: -1})
	}
	return frames
}

// progressText reads the seconds-left text after the property hash at o: -1 for an empty value.
func progressText(b []byte, o int) (float64, bool) {
	if o+5 > len(b) {
		return 0, false
	}
	n := int(b[o+4])
	if n == 0 {
		return -1, true
	}
	if n > 8 || o+5+n > len(b) {
		return 0, false
	}
	left, err := strconv.ParseFloat(string(b[o+5:o+5+n]), 64)
	if err != nil || left < 0 || left > 20 {
		return 0, false
	}
	return left, true
}

// interactionLinks maps each interaction object to the header player whose slot pointed at it.
func (r *Reader) interactionLinks() map[uint64]int {
	ids := make(map[uint64]int, len(r.Header.Players))
	for k, p := range r.Header.Players {
		if p.ID != 0 {
			ids[p.ID] = k
		}
	}
	slots := make(map[uint64]int)
	for i := indexFrom(r.b, slotPlayerIDProp, 9); i >= 0 && i+13 <= len(r.b); i = indexFrom(r.b, slotPlayerIDProp, i+1) {
		slot, ok := slotOfPlayerProp(r.b, i)
		if !ok {
			continue
		}
		if k, ok := ids[binary.LittleEndian.Uint64(r.b[i+5:])]; ok {
			slots[slot] = k
		}
	}
	links := make(map[uint64]int)
	if len(slots) == 0 {
		return links
	}
	conflicts := 0
	for i := indexFrom(r.b, slotInteractionProp, 9); i >= 0 && i+12 <= len(r.b); i = indexFrom(r.b, slotInteractionProp, i+1) {
		if r.b[i-9] != 0x1B {
			continue
		}
		k, ok := slots[binary.LittleEndian.Uint64(r.b[i-8:])]
		entity := binary.LittleEndian.Uint64(r.b[i+4:])
		if !ok || entity == 0 {
			continue
		}
		if prev, seen := links[entity]; seen && prev != k {
			links[entity] = -1 // two players' slots named the same object: not usable
			conflicts++
			continue
		}
		if prev, seen := links[entity]; !seen || prev >= 0 {
			links[entity] = k
		}
	}
	for e, k := range links {
		if k < 0 {
			delete(links, e)
		}
	}
	log.Debug().Int("slots", len(slots)).Int("objects", len(links)).Int("conflicts", conflicts).Msg("interaction links")
	return links
}

// slotPrefixProp (CE91504C) opens the slot record in Y11S4: `1B [u64 slot] 4C 50 91 CE [12 bytes] 22`
// and then the player ID property. Through Y11S3 the record was `23 [u64 slot]` with the player ID first.
var slotPrefixProp = []byte{0x4C, 0x50, 0x91, 0xCE}

// slotOfPlayerProp returns the slot object whose record holds the player ID property at i.
func slotOfPlayerProp(b []byte, i int) (uint64, bool) {
	if i >= 9 && b[i-9] == 0x23 {
		return binary.LittleEndian.Uint64(b[i-8:]), true
	}
	// Y11S4: the prefix property sits a few bytes before (17 in every slot record seen). Some records
	// put other 16-byte properties ([hash][12 bytes], then one separator byte) between the slot and it.
	for h := i - 5; h >= 9 && h >= i-40; h-- {
		if b[h] != slotPrefixProp[0] || !bytes.Equal(b[h:h+4], slotPrefixProp) {
			continue
		}
		for start := h - 9; start >= 0 && start >= h-9-3*17; start -= 17 {
			if b[start] != 0x1B && b[start] != 0x23 {
				continue
			}
			if slot := binary.LittleEndian.Uint64(b[start+1:]); isEntityID(slot) {
				return slot, true
			}
		}
	}
	return 0, false
}

// interactionFrames reads the kind and progress properties of the linked interaction objects.
func (r *Reader) interactionFrames(links map[uint64]int) []defuserFrame {
	const (
		hitText = iota
		hitKind
		hitHandle
	)
	type hit struct {
		offset int
		what   int
	}
	var hits []hit
	for what, prop := range [][]byte{interactionLeftProp, interactionKindProp, interactionDefuserProp} {
		for i := indexFrom(r.b, prop, 9); i >= 0; i = indexFrom(r.b, prop, i+1) {
			hits = append(hits, hit{i, what})
		}
	}
	sort.Slice(hits, func(a, b int) bool { return hits[a].offset < hits[b].offset })
	var frames []defuserFrame
	for _, h := range hits {
		entity, ok := recordEntity(r.b, h.offset, links)
		if !ok {
			continue
		}
		f := defuserFrame{left: -1, kind: -1, entity: entity, player: links[entity], team: r.Header.Players[links[entity]].TeamIndex, offset: h.offset}
		switch h.what {
		case hitKind:
			if h.offset+9 > len(r.b) || r.b[h.offset+4] != 4 {
				continue
			}
			f.kind = int(binary.LittleEndian.Uint32(r.b[h.offset+5:]))
		case hitHandle:
			if h.offset+13 > len(r.b) || r.b[h.offset+4] != 8 || binary.LittleEndian.Uint64(r.b[h.offset+5:]) == math.MaxUint64 {
				continue
			}
			f.handle = true
		default:
			left, ok := progressText(r.b, h.offset)
			if !ok {
				continue
			}
			f.text, f.left = true, left
		}
		if f.tick = tickBefore(r.b, h.offset); f.tick < 0 {
			continue
		}
		frames = append(frames, f)
	}
	return frames
}

// recordEntity finds the `23 [u64 entity]` record that holds the property whose hash is at o: either
// the record's first property or one reached by stepping over earlier `[hash][length][value]` fields.
func recordEntity(b []byte, o int, links map[uint64]int) (uint64, bool) {
	for start := o - 9; start >= 0 && start >= o-80; start-- {
		if b[start] != 0x23 {
			continue
		}
		entity := binary.LittleEndian.Uint64(b[start+1:])
		if _, ok := links[entity]; !ok {
			continue
		}
		p := start + 9
		for n := 0; n < 8 && p < o; n++ {
			if n > 0 {
				if b[p] != 0x22 {
					break
				}
				p++
			}
			if p >= o || p+5 > len(b) {
				break
			}
			p += 5 + int(b[p+4])
		}
		if p == o || p+1 == o && b[p] == 0x22 {
			return entity, true
		}
	}
	return 0, false
}

type defuserAttempt struct {
	frames    []defuserFrame // seconds-left frames with a value
	kind      int            // interaction kind set at the start, -1 if unknown; resolved by resolveAttempts
	entity    uint64
	player    int
	team      int
	completed bool // set by resolveAttempts
	released  bool // the object went back to idle (or its value was cleared) after the attempt
}

// defuserAttempts splits progress frames into attempts, per interaction object: an attempt starts when
// the kind is set to plant or disable or the time left goes back up, and ends when the kind returns to
// idle (that record still carries the last value), the value is cleared, or the frames stop for more
// than 2 s (about 500 ticks). Idle records can repeat a finished attempt's last value, and a lone
// "0.000" can follow its idle record a few ticks later; those are not attempts. Attempts are ordered by their first frame.
func defuserAttempts(frames []defuserFrame) []defuserAttempt {
	open := make(map[uint64]int)     // entity → index of its open attempt
	idleAt := make(map[uint64]int)   // entity → tick its open attempt was set back to idle
	lastIdle := make(map[uint64]int) // entity → tick of its latest idle record
	closeAttempt := func(entity uint64) {
		delete(open, entity)
		delete(idleAt, entity)
	}
	var attempts []defuserAttempt
	for _, f := range frames {
		if f.handle {
			continue
		}
		if f.kind == interactionPlant || f.kind == interactionDisable {
			closeAttempt(f.entity)
			attempts = append(attempts, defuserAttempt{kind: f.kind, entity: f.entity, player: f.player, team: f.team})
			open[f.entity] = len(attempts) - 1
			continue
		}
		k, isOpen := open[f.entity]
		if !f.text {
			if _, idled := idleAt[f.entity]; isOpen && !idled {
				idleAt[f.entity] = f.tick
				attempts[k].released = true
			}
			lastIdle[f.entity] = f.tick
			continue
		}
		if isOpen {
			idle, idled := idleAt[f.entity]
			stop := f.left < 0 || idled && f.tick > idle
			if f.left < 0 {
				attempts[k].released = true
			}
			if n := len(attempts[k].frames); n > 0 && !stop {
				last := attempts[k].frames[n-1]
				stop = f.left > last.left+0.2 || f.tick-last.tick > 500
			}
			if stop {
				closeAttempt(f.entity)
				isOpen = false
			}
		}
		if f.left < 0 {
			continue
		}
		if idle, idled := lastIdle[f.entity]; !isOpen && idled && f.tick-idle < 100 {
			continue // the last value of a finished attempt, repeated by or just after its idle record
		}
		if !isOpen {
			attempts = append(attempts, defuserAttempt{kind: -1, entity: f.entity, player: f.player, team: f.team})
			k = len(attempts) - 1
			open[f.entity] = k
		}
		attempts[k].frames = append(attempts[k].frames, f)
		if idle, idled := idleAt[f.entity]; idled && idle == f.tick {
			closeAttempt(f.entity)
		}
	}
	kept := attempts[:0]
	for _, a := range attempts {
		if len(a.frames) > 0 {
			kept = append(kept, a)
		}
	}
	sort.SliceStable(kept, func(a, b int) bool { return kept[a].frames[0].tick < kept[b].frames[0].tick })
	return kept
}

// resolveAttempts groups the frames into attempts and decides each one's kind and whether it completed.
//
// A plant completed when the defuser handle is set on the other team's interaction objects at its end
// (the game hands the planted defuser to the defenders); an attempt cut off a few hundredths of a second
// short (0.051 left when the planter was killed) gets no handle. A disable completed when its time left
// reached 0, or got below 0.1 s and either was never released or is the round's last attempt: a
// completed disable ends the round, its last frames can read 0.001 before the idle record, and some
// recordings stop before the last frame ("0.014"). Replays without handles or kinds fall back to: completed below 0.1 s left, and attempts
// after the first completed plant are disables.
func resolveAttempts(frames []defuserFrame) []defuserAttempt {
	attempts := defuserAttempts(frames)
	var handles []defuserFrame
	for _, f := range frames {
		if f.handle {
			handles = append(handles, f)
		}
	}
	plantCompleted := func(a defuserAttempt) bool {
		last := a.frames[len(a.frames)-1]
		otherTeam := false // a team without players (a solo custom game) never receives the handle
		for _, h := range handles {
			otherTeam = otherTeam || h.team >= 0 && h.team != a.team
		}
		if len(handles) == 0 || a.team < 0 || !otherTeam {
			return last.left < 0.1
		}
		for _, h := range handles {
			if h.team >= 0 && h.team != a.team && h.tick >= last.tick-20 && h.tick <= last.tick+200 {
				return true
			}
		}
		return false
	}
	plant := 0
	for k := range attempts {
		a := &attempts[k]
		last := a.frames[len(a.frames)-1]
		if a.kind < 0 {
			a.kind = interactionPlant
			if plant > 0 && a.frames[0].tick > plant {
				a.kind = interactionDisable
			}
		}
		if a.kind == interactionPlant {
			a.completed = plantCompleted(*a)
			if a.completed && plant == 0 {
				plant = last.tick
			}
		} else {
			a.completed = last.left < 0.1
			if len(handles) > 0 {
				final := k == len(attempts)-1
				a.completed = last.left == 0 || last.left < 0.1 && (final || !a.released)
			}
		}
	}
	return attempts
}

// completedPlant is the frames of the first plant that completed, or nil when nothing was planted.
func completedPlant(frames []defuserFrame) []defuserFrame {
	for _, a := range resolveAttempts(frames) {
		if a.kind == interactionPlant && a.completed {
			return a.frames
		}
	}
	return nil
}

// plantTick is the tick of the first plant that completed, or 0 when nothing was planted.
func plantTick(frames []defuserFrame) int {
	if plant := completedPlant(frames); len(plant) > 0 {
		return plant[len(plant)-1].tick
	}
	return 0
}

func (r *Reader) readDefuserActions(frames []defuserFrame, clock roundClock, tickAt func(int) int) {
	timeOf := func(tick int) EntityTime {
		phase, timer, elapsed := clock.at(tick)
		return EntityTime{Tick: tick, Phase: phase, Clock: timer, Time: elapsed}
	}
	var defuser *WorldEntity
	for k := range r.Entities {
		if r.Entities[k].Type == "defuser" {
			defuser = &r.Entities[k]
		}
	}
	r.DefuserCarriers = r.readDefuserCarriers(tickAt, clock, timeOf)
	if len(frames) == 0 {
		return
	}
	feed := r.defuserFeed()
	for _, g := range resolveAttempts(frames) {
		first, last := g.frames[0], g.frames[len(g.frames)-1]
		a := DefuserAction{
			Kind: "plant", Start: timeOf(first.tick), End: timeOf(last.tick),
			Left: last.left, Completed: g.completed,
		}
		if g.kind == interactionDisable {
			a.Kind = "disable"
		}
		if defuser != nil {
			a.Position = positionAt(defuser.Samples, defuser.Position, first.tick)
		}
		if a.Kind == "plant" {
			a.Carrier = carrierAt(r.DefuserCarriers, first.tick)
		}
		if g.player >= 0 && g.player < len(r.Header.Players) {
			a.Player, a.PlayerBy = r.Header.Players[g.player].Username, "interaction"
		} else if a.Player = feed.match(a.Kind, a.Start.Clock); a.Player != "" {
			a.PlayerBy = "feed"
		} else if a.Player = r.nearestPlayer(a.Position, first.tick, a.Kind == "plant"); a.Player != "" {
			a.PlayerBy = "nearest"
		}
		if a.Carrier != "" && a.Player != "" && a.Carrier != a.Player {
			log.Debug().Str("player", a.Player).Str("carrier", a.Carrier).Int("tick", first.tick).Msg("plant by a player not carrying the defuser")
		}
		r.DefuserActions = append(r.DefuserActions, a)
	}
	markPlantedCarries(r.DefuserCarriers, r.DefuserActions)
	log.Debug().Int("frames", len(frames)).Int("actions", len(r.DefuserActions)).Msg("defuser")
}

// readDefuserCarriers follows the defuser item through the round from its own entity updates: an
// update that names a player ID (`02 [u64 player ID]`, flags 0x0260 when assigned at the start, 0x05E0
// when picked up) gives it to that player; one that puts it back at (0, 0, 0) without an ID (0x05A0) is
// the same player picking it up again; an update with a world position ends the carry: 0x03C0 is
// the placement for a plant (0x03C0 in Y11S3) or a drop (0x17A0, then falling 0x0180 updates).
func (r *Reader) readDefuserCarriers(tickAt func(int) int, clock roundClock, timeOf func(int) EntityTime) []DefuserCarry {
	entity, ok := r.defuserEntity()
	if !ok || tickAt == nil {
		return nil
	}
	firstTick, lastTick := clock.tickSpan()
	ids := make(map[uint64]string, len(r.Header.Players))
	for _, p := range r.Header.Players {
		if p.ID != 0 {
			ids[p.ID] = p.Username
		}
	}
	deaths := make(map[string]int) // username → tick of the feed entry of their death
	for _, u := range r.MatchFeedback {
		name := u.Target
		if u.Type == Death {
			name = u.Username
		}
		if (u.Type == Kill || u.Type == Death) && u.offset > 0 && name != "" {
			if _, seen := deaths[name]; !seen {
				if t := tickBefore(r.b, u.offset); t >= 0 {
					deaths[name] = t
				}
			}
		}
	}
	var carries []DefuserCarry
	lastNamed := ""
	open := func() *DefuserCarry {
		if n := len(carries); n > 0 && carries[n-1].To == nil {
			return &carries[n-1]
		}
		return nil
	}
	for i := indexFrom(r.b, movementMarker, 12); i >= 0; i = indexFrom(r.b, movementMarker, i+1) {
		if binary.LittleEndian.Uint64(r.b[i-12:]) != entity || i+6 > len(r.b) {
			continue
		}
		end := i + int(binary.LittleEndian.Uint32(r.b[i-4:]))
		tick := tickAt(i)
		if tick < 0 || tick > lastTick+5000 {
			tick = firstTick // the opening snapshot
		}
		if player := findPlayerID(r.b, i+4, end, ids); player != "" {
			lastNamed = player
			if c := open(); c != nil {
				if c.Player == player {
					continue
				}
				t := timeOf(tick)
				c.To = &t
			}
			carries = append(carries, DefuserCarry{Player: player, From: timeOf(tick)})
			continue
		}
		flags := binary.LittleEndian.Uint16(r.b[i+4:])
		if flags&movementFlagPosition != movementFlagPosition || i+18 > len(r.b) {
			continue
		}
		x, y, z := float32At(r.b, i+6), float32At(r.b, i+10), float32At(r.b, i+14)
		if x == 0 && y == 0 && (z == 0 || z < hiddenZ) {
			// back in an inventory without a player ID: the carrier field is only sent when it
			// changes, so the last named carrier picked it up again, if still alive (after the
			// carrier's death the same update clears the defuser at the round's end; the feed entry of
			// a death comes a few ticks after it)
			if died, ok := deaths[lastNamed]; open() == nil && lastNamed != "" && len(carries) > 0 && (!ok || tick < died-30) {
				carries = append(carries, DefuserCarry{Player: lastNamed, From: timeOf(tick)})
			}
			continue
		}
		if !isWorldCoordinate(x, y, z) || z < hiddenZ {
			continue
		}
		if c := open(); c != nil {
			t := timeOf(tick)
			c.To, c.At, c.Ended = &t, &Vec3{x, y, z}, "dropped"
		} else if n := len(carries); n > 0 {
			carries[n-1].Rest = &Vec3{x, y, z}
		}
	}
	return carries
}

// markPlantedCarries marks the carries that ended because the carrier placed the defuser to plant: the
// defuser goes into the world when a plant starts. "planted" when that plant completed, "plant
// interrupted" when it did not (the defuser then lies at the plant spot until picked up).
func markPlantedCarries(carries []DefuserCarry, actions []DefuserAction) {
	for k := range carries {
		c := &carries[k]
		if c.To == nil {
			continue
		}
		for _, a := range actions {
			if a.Kind != "plant" || a.Player != c.Player {
				continue
			}
			inTime := a.Start.Tick >= c.To.Tick-60 && a.Start.Tick <= c.To.Tick+250
			// a carry whose end tick is unreliable (a replay whose blocks do not chain) still ends
			// exactly where the plant placed the defuser
			atSpot := c.At != nil && a.Position != nil && a.Start.Tick >= c.From.Tick &&
				(k+1 == len(carries) || a.Start.Tick <= carries[k+1].From.Tick) &&
				math.Abs(float64(c.At.X-a.Position.X)) < 0.5 && math.Abs(float64(c.At.Y-a.Position.Y)) < 0.5 && math.Abs(float64(c.At.Z-a.Position.Z)) < 0.5
			if inTime || atSpot {
				if !inTime {
					t := a.Start
					c.To = &t
				}
				c.Ended = "plant interrupted"
				if a.Completed {
					c.Ended = "planted"
				}
				break
			}
		}
	}
}

// tickSpan is the first and last tick of the round timer: records of the opening snapshot get
// ticks outside it (none, or a block tick in the millions).
func (c roundClock) tickSpan() (int, int) {
	first, last := -1, 0
	for _, p := range c.phases {
		for _, q := range p.points {
			if first < 0 || q.tick < first {
				first = q.tick
			}
			if q.tick > last {
				last = q.tick
			}
		}
	}
	return max(first, 0), last
}

// defuserEntity is the defuser item: the defuser-asset spawn that is placed in the world (the round's
// other defuser-asset spawns stay in inventories untouched).
func (r *Reader) defuserEntity() (uint64, bool) {
	for _, e := range r.Entities {
		if e.Type == "defuser" {
			return e.Entity, true
		}
	}
	for _, s := range r.readSpawns() {
		if s.asset == assetDefuser && s.pos.Z > hiddenZ {
			return s.entity, true
		}
	}
	return 0, false
}

// carrierAt is the player holding the defuser at tick. A plant's first progress frame comes a few ticks
// after the placement update that ends the carry, so a carry that ended up to 2 s earlier still counts.
func carrierAt(carries []DefuserCarry, tick int) string {
	for k := len(carries) - 1; k >= 0; k-- {
		c := carries[k]
		if c.From.Tick > tick {
			continue
		}
		if c.To == nil || c.To.Tick >= tick-500 {
			return c.Player
		}
		return ""
	}
	return ""
}

// positionAt is where the defuser was when an attempt began: its last position up to a few ticks after
// tick (a plant places it on the attempt's first ticks). A later window picked up the next placement
// when an interrupted plant was retried elsewhere.
func positionAt(samples []MovementSample, fallback *Vec3, tick int) *Vec3 {
	var p *Vec3
	for _, s := range samples {
		if s.Tick > tick+60 {
			break
		}
		p = &Vec3{s.X, s.Y, s.Z}
	}
	if p == nil {
		return fallback
	}
	return p
}

// nearestPlayer returns the closest living player of the attacking (or defending) side to p at tick.
func (r *Reader) nearestPlayer(p *Vec3, tick int, attackers bool) string {
	if p == nil {
		return ""
	}
	best, bestDist := "", math.MaxFloat64
	for _, track := range r.Movement {
		role := r.Header.Teams[track.TeamIndex].Role
		if (role == Attack) != attackers {
			continue
		}
		var s *MovementSample
		for k := range track.Samples {
			if track.Samples[k].Tick > tick {
				break
			}
			s = &track.Samples[k]
		}
		if s == nil || tick-s.Tick > 3000 {
			continue
		}
		dx, dy, dz := float64(s.X-p.X), float64(s.Y-p.Y), float64(s.Z-p.Z)
		if d := dx*dx + dy*dy + dz*dz; d < bestDist {
			best, bestDist = track.Username, d
		}
	}
	return best
}

type defuserStart struct {
	kind   string
	player string
	clock  float64
}

type defuserFeedStarts []defuserStart

// defuserFeed lists the in-game feed's plant and disable start messages, which name the player.
func (r *Reader) defuserFeed() defuserFeedStarts {
	var starts defuserFeedStarts
	for _, u := range r.MatchFeedback {
		switch u.Type {
		case DefuserPlantStart:
			starts = append(starts, defuserStart{"plant", u.Username, u.TimeInSeconds})
		case DefuserDisableStart:
			starts = append(starts, defuserStart{"disable", u.Username, u.TimeInSeconds})
		}
	}
	return starts
}

// match returns the player of a feed start message of the same kind within 1.5 s of clock.
func (f defuserFeedStarts) match(kind string, clock float64) string {
	for _, s := range f {
		if s.kind == kind && s.player != "" && math.Abs(s.clock-clock) <= 1.5 {
			return s.player
		}
	}
	return ""
}

// attributeDefuserFeedback rebuilds the plant and disable entries of the match feedback from the
// replay's own attempts when they name their players (interaction objects): a start entry per attempt
// and a completion entry per completed attempt. The marker-based entries name players by inference and
// are kept only for replays without interaction objects. Reports whether the feedback was rebuilt.
func (r *Reader) attributeDefuserFeedback() bool {
	frames := r.readDefuserFrames()
	if len(frames) == 0 || frames[0].entity == 0 {
		return false
	}
	clock := r.newRoundClock(completedPlant(frames))
	type event struct {
		u      MatchUpdate
		tick   int
		phase2 bool // after the plant: the feedback shows the defuser timer
	}
	var events []event
	add := func(t MatchUpdateType, player int, tick, offset int) {
		phase, timer, _ := clock.at(tick)
		seconds := math.Max(math.Ceil(timer), 0)
		if t == DefuserPlantComplete {
			seconds = 45 // the completion starts the defuser timer (the round clock may switch a few ticks later)
		}
		s := int(seconds)
		events = append(events, event{MatchUpdate{
			Type: t, Username: r.Header.Players[player].Username,
			Time: fmt.Sprintf("%d:%02d", s/60, s%60), TimeInSeconds: seconds, offset: offset,
		}, tick, phase == "planted"})
	}
	for _, a := range resolveAttempts(frames) {
		if a.player < 0 {
			return false
		}
		start, complete := DefuserPlantStart, DefuserPlantComplete
		if a.kind == interactionDisable {
			start, complete = DefuserDisableStart, DefuserDisableComplete
		}
		first, last := a.frames[0], a.frames[len(a.frames)-1]
		add(start, a.player, first.tick, first.offset)
		if a.completed {
			add(complete, a.player, last.tick, last.offset)
		}
	}
	isDefuser := func(t MatchUpdateType) bool {
		return t == DefuserPlantStart || t == DefuserPlantComplete || t == DefuserDisableStart || t == DefuserDisableComplete
	}
	// Keep the other entries in order and insert each event before the first later entry. Feed times
	// count down, and restart at 45 at the plant. A kill is after the plant once its time goes back up
	// to the defuser timer, or once it is below the action timer at the plant (that timer stopped there:
	// every earlier kill shows at least that time, rounded up).
	var kept []MatchUpdate
	var keptPlanted []bool
	plantClock := math.Inf(-1)
	for _, e := range events {
		if e.u.Type == DefuserPlantComplete {
			if _, timer, _ := clock.at(e.tick - 1); timer > 0 {
				plantClock = timer
			}
			break
		}
	}
	planted, prev := false, math.Inf(1)
	completedPlant := false
	for _, e := range events {
		completedPlant = completedPlant || e.u.Type == DefuserPlantComplete
	}
	for _, u := range r.MatchFeedback {
		if isDefuser(u.Type) {
			continue
		}
		if completedPlant && !planted && (u.Type == Kill || u.Type == Death) {
			planted = u.TimeInSeconds > prev+1 && u.TimeInSeconds <= 46 || u.TimeInSeconds < plantClock-0.5
			prev = u.TimeInSeconds
		}
		kept = append(kept, u)
		keptPlanted = append(keptPlanted, planted)
	}
	sort.SliceStable(events, func(a, b int) bool { return events[a].tick < events[b].tick })
	// Entries read from the replay carry their position in it, which orders them exactly; the times
	// above are the fallback for entries added afterwards.
	byOffset := true
	for _, u := range kept {
		byOffset = byOffset && u.offset > 0
	}
	out := make([]MatchUpdate, 0, len(kept)+len(events))
	k := 0
	for _, e := range events {
		for k < len(kept) && (byOffset && kept[k].offset < e.u.offset ||
			!byOffset && (keptPlanted[k] == e.phase2 && kept[k].TimeInSeconds >= e.u.TimeInSeconds || !keptPlanted[k] && e.phase2)) {
			out = append(out, kept[k])
			k++
		}
		out = append(out, e.u)
	}
	out = append(out, kept[k:]...)
	r.MatchFeedback = out
	return true
}
