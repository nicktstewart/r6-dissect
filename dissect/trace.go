package dissect

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"os"
	"sort"
)

// Trace holds research signals for auditing kills and deaths (research/audit_*.py); Read fills it when
// Reader.Research is set, after the movement. It is not part of the normal export.
type Trace struct {
	// Shots are the updates of each player's slot ammo (loaded and reserve). A decrease of loaded is a
	// shot (or a thrown gadget); an increase with a reserve decrease is a reload.
	Shots []TraceAmmo `json:"shots"`
	// Bodies are every update of each tracked character (also those without a position): the flags,
	// the position when present and the head bone's offset from the body (its height tells standing,
	// crouching, prone or down).
	Bodies []TraceBody `json:"bodies"`
	// Events are the events channel's events (class, entity, instigator) with their position.
	Events []TraceEvent `json:"events"`
	// Held are the carried entities (weapons, gadgets, attachments): holder, spawn asset and kind.
	Held []TraceHeld `json:"held"`
}

type TraceHeld struct {
	Entity   string `json:"entity"`
	Username string `json:"username"`
	Asset    string `json:"asset"`
	Kind     int    `json:"kind"`
}

type TraceAmmo struct {
	Username string      `json:"username"`
	Slot     LoadoutSlot `json:"slot"`
	Item     string      `json:"item"`
	Tick     int         `json:"tick"`
	Loaded   int         `json:"loaded"`
	Reserve  int         `json:"reserve"`
	HasRes   bool        `json:"hasReserve"`
}

type TraceBody struct {
	Username string      `json:"username"`
	Tick     int         `json:"tick"`
	Flags    uint16      `json:"flags"`
	Pos      *Vec3       `json:"pos,omitempty"`
	Head     *[3]float32 `json:"head,omitempty"`  // head bone offset x, y, z
	HeadQ    *[4]float32 `json:"headQ,omitempty"` // head bone rotation relative to the body
	Length   int         `json:"length"`
	Raw      string      `json:"raw,omitempty"` // the update's bytes after the archetype (R6_TRACE_RAW=1)
	Anim     string      `json:"anim,omitempty"` // the animation graph's groups (R6_TRACE_ANIM=1, animgraph.go)
}

type TraceEvent struct {
	Tick       int                   `json:"tick"`
	Class      string                `json:"class"`
	Entity     string                `json:"entity"`
	Instigator string                `json:"instigator"`
	Flags      uint32                `json:"flags"`
	Extra      string                `json:"extra"`
	Variants   []string              `json:"variants,omitempty"` // 0x80 entries: tag byte then payload, hex
	Points     int                   `json:"points,omitempty"`   // 0x40 point-list points
	Ints       map[string]uint32     `json:"ints,omitempty"`
	Floats     map[string]float32    `json:"floats,omitempty"`
	Vecs       map[string][4]float32 `json:"vecs,omitempty"`
}

type slotOwner struct {
	owner string
	slot  LoadoutSlot
	item  uint64
}

func (r *Reader) readTrace() {
	t := &Trace{}
	b := r.b
	// ammo updates
	slotOf := ammoSlotObjects(b)
	for i := indexFrom(b, ammoLoaded, 9); i >= 0; i = indexFrom(b, ammoLoaded, i+1) {
		if b[i-9] != 0x23 || i+9 > len(b) {
			continue
		}
		so, ok := r.slotObjects[slotOf[binary.LittleEndian.Uint64(b[i-8:])]]
		if !ok {
			continue
		}
		tick := tickBefore(b, i)
		if tick < 0 {
			continue
		}
		a := TraceAmmo{Username: so.owner, Slot: so.slot, Item: hashHex(so.item), Tick: tick,
			Loaded: int(binary.LittleEndian.Uint32(b[i+5:]))}
		for o := i + 9; o+10 <= len(b) && b[o] == 0x22 && b[o+5] == 4; o += 10 {
			if binary.LittleEndian.Uint32(b[o+1:]) == ammoReserve {
				a.Reserve, a.HasRes = int(binary.LittleEndian.Uint32(b[o+6:])), true
			}
		}
		t.Shots = append(t.Shots, a)
	}
	sort.SliceStable(t.Shots, func(x, y int) bool { return t.Shots[x].Tick < t.Shots[y].Tick })
	// character updates
	blocks := findTickBlocks(b, r.tickLimit())
	tickAt := func(offset int) int {
		k := sort.Search(len(blocks), func(i int) bool { return blocks[i].start > offset }) - 1
		if k < 0 || offset >= blocks[k].end {
			return -1
		}
		return blocks[k].tick
	}
	owner := make(map[uint64]string)
	for _, m := range r.Movement {
		owner[m.Entity] = m.Username
	}
	// R6_TRACE_RAW=1: raw bytes of every update; =kills: only the killer's updates in the 8 ticks
	// up to each kill; =killsvictims: the killer's and the victim's updates in the 16 ticks up to each
	// kill; =deaths: only the victim's updates in the 1,500 ticks up to the death.
	rawMode := os.Getenv("R6_TRACE_RAW")
	killTicks := make(map[string][]int)
	for _, u := range r.MatchFeedback {
		if u.Type == Kill && u.Tick > 0 {
			killTicks[u.Username] = append(killTicks[u.Username], u.Tick)
			if rawMode == "killsvictims" {
				killTicks[u.Target] = append(killTicks[u.Target], u.Tick)
			}
		}
	}
	// R6_TRACE_BODIES=0 leaves the character updates out (they are most of the trace's size).
	skipBodies := os.Getenv("R6_TRACE_BODIES") == "0"
	traceAnim := os.Getenv("R6_TRACE_ANIM") == "1"
	for i := indexFrom(b, movementMarker, 12); i >= 0 && !skipBodies; i = indexFrom(b, movementMarker, i+1) {
		name, ok := owner[binary.LittleEndian.Uint64(b[i-12:])]
		if !ok || i+6+32 > len(b) {
			continue
		}
		tick := tickAt(i)
		if tick < 0 {
			continue
		}
		length := int(binary.LittleEndian.Uint32(b[i-4:]))
		flags := binary.LittleEndian.Uint16(b[i+4:])
		u := TraceBody{Username: name, Tick: tick, Flags: flags, Length: length}
		if flags&movementFlagPosition == movementFlagPosition {
			x, y, z := float32At(b, i+6), float32At(b, i+10), float32At(b, i+14)
			if isWorldCoordinate(x, y, z) {
				u.Pos = &Vec3{X: x, Y: y, Z: z}
			}
		}
		end := i + length
		if end > len(b) {
			end = len(b)
		}
		if k := bytes.Index(b[i+6:end], headMarker); k >= 0 && i+6+k+6+12 <= end {
			o := i + 6 + k + 6
			u.Head = &[3]float32{float32At(b, o), float32At(b, o+4), float32At(b, o+8)}
			if o+32 <= end {
				u.HeadQ = &[4]float32{float32At(b, o+16), float32At(b, o+20), float32At(b, o+24), float32At(b, o+28)}
			}
		}
		raw := rawMode == "1"
		if rawMode == "deaths" {
			for _, d := range r.Deaths {
				raw = raw || (d.Username == name && tick <= d.Tick && tick > d.Tick-1500)
			}
		}
		if rawMode == "kills" || rawMode == "killsvictims" {
			window := 8
			if rawMode == "killsvictims" {
				window = 16
			}
			for _, kt := range killTicks[name] {
				raw = raw || (tick <= kt && tick > kt-window)
			}
		}
		if traceAnim {
			u.Anim = animString(animGroups(b, i+6, end))
		}
		if raw {
			u.Raw = fmt.Sprintf("%X", b[i+4:end])
		}
		t.Bodies = append(t.Bodies, u)
	}
	// events channel
	hx := func(v uint32) string { return fmt.Sprintf("%08X", v) }
	for _, e := range r.readEventChannel(blocks) {
		te := TraceEvent{Tick: e.tick, Class: hx(e.class), Entity: fmt.Sprintf("%X", e.entity), Instigator: fmt.Sprintf("%X", e.instigator),
			Flags: e.flags, Extra: fmt.Sprintf("%X", e.extra)}
		te.Points = e.points
		for _, v := range e.variants {
			te.Variants = append(te.Variants, fmt.Sprintf("%X", v))
		}
		if len(e.ints) > 0 {
			te.Ints = map[string]uint32{}
			for k, v := range e.ints {
				te.Ints[hx(k)] = v
			}
		}
		if len(e.floats) > 0 {
			te.Floats = map[string]float32{}
			for k, v := range e.floats {
				te.Floats[hx(k)] = v
			}
		}
		if len(e.vecs) > 0 {
			te.Vecs = map[string][4]float32{}
			for k, v := range e.vecs {
				te.Vecs[hx(k)] = v
			}
		}
		t.Events = append(t.Events, te)
	}
	for e, h := range r.heldItems {
		if h.player >= 0 && h.player < len(r.Header.Players) {
			t.Held = append(t.Held, TraceHeld{Entity: fmt.Sprintf("%X", e), Username: r.Header.Players[h.player].Username,
				Asset: fmt.Sprintf("%08X", h.asset), Kind: h.kind})
		}
	}
	sort.Slice(t.Held, func(x, y int) bool { return t.Held[x].Entity < t.Held[y].Entity })
	r.Trace = t
}
