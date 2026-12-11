package dissect

import (
	"encoding/binary"
	"math"
	"sort"
)

// Map object states (docs/format/entities.md#map-object-states). Fixed parts of the map (the static
// entities of staticFrames) send updates whose transform group (update mask 0x80, sub-mask bit 8)
// carries a u16 state word. On the map's hatches 0x8000 is intact; the other values are not named. The
// word and its meaning on hatches are from SorrowXXX/r6-rec-reverse (MIT, format/entities.go
// readTransform, cmd/recexport/world.go map_states.csv), reimplemented here.
//
// Transform group: [u8 s] (s&0xE0 is 0), then s&1 [3 × f32 position][f32], s&2 [4 × f32 quaternion],
// s&4 [u8 placed flag], s&8 [u16 word].

// MapState is a change of a map object's state word.
type MapState struct {
	EntityTime
	Object   uint64 `json:"object"`
	Position Vec3   `json:"position"`
	Yaw      int    `json:"yaw"` // degrees, of the object's +X axis
	State    int    `json:"state"`
	// Hatch is set when the object is within 1.5 m of a known hatch of the map (mapHatches).
	Hatch bool `json:"hatch,omitempty"`
}

func (r *Reader) readMapStates(clock roundClock) {
	entries := r.channel(EntityChannel)
	if len(entries) == 0 {
		return
	}
	frames := r.staticFrames()
	if len(frames) == 0 {
		return
	}
	hatches := mapHatches[r.Header.Map.String()]
	last := map[uint64]int{}
	for _, en := range entries {
		walkEntityRecords(r.b, en.Off, en.Off+en.Len, func(entity uint64, arch uint32, start, end int) {
			if arch != updateArchetype {
				return
			}
			f, ok := frames[entity]
			if !ok {
				return
			}
			word, ok := transformWord(r.b[start:end])
			if !ok {
				return
			}
			if last[entity] == word { // the word starts at 0: a first 0 is not a change
				return
			}
			last[entity] = word
			phase, c, elapsed := clock.at(en.Tick)
			s := MapState{EntityTime: EntityTime{Tick: en.Tick, Phase: phase, Clock: c, Time: elapsed}, Object: entity,
				Position: f.pos, Yaw: yawOf(f.rot), State: word}
			for _, h := range hatches {
				if length(sub(h, f.pos)) < 1.5 {
					s.Hatch = true
				}
			}
			r.MapStates = append(r.MapStates, s)
		})
	}
	sort.SliceStable(r.MapStates, func(a, b int) bool { return r.MapStates[a].Tick < r.MapStates[b].Tick })
}

// transformWord reads the state word of an update's transform group.
func transformWord(p []byte) (int, bool) {
	if len(p) < 6 || binary.LittleEndian.Uint32(p) != updateArchetype || p[4]&0x80 == 0 {
		return 0, false
	}
	s, at := p[5], 6
	if s&0xE0 != 0 || s&8 == 0 {
		return 0, false
	}
	if s&1 != 0 {
		at += 16
	}
	if s&2 != 0 {
		at += 16
	}
	if s&4 != 0 {
		at++
	}
	if at+2 > len(p) {
		return 0, false
	}
	return int(binary.LittleEndian.Uint16(p[at:])), true
}

// yawOf is the heading of a quaternion's +X axis, degrees.
func yawOf(q [4]float32) int {
	x := quatRotate(q, Vec3{X: 1})
	return int(math.Round(math.Atan2(float64(x.Y), float64(x.X)) * 180 / math.Pi))
}
