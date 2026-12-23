package dissect

import (
	"math"
	"testing"
)

func TestToolViews(t *testing.T) {
	r := &Reader{}
	r.Header.Players = []Player{{Username: "a", TeamIndex: 1}}
	id := func(v uint64) []byte { return tle.AppendUint64(nil, v) }
	ops := []hudOp{
		// the flag comes before the tool it is about: one stretch, on tool 71 which the opening named
		{tick: 10, obj: 1, code: 0x23, hash: hudIsObservingTool, value: []byte{1}},
		{tick: 10, obj: 1, code: 0x1A, hash: hudObservedTool, ref: 100},
		// another camera
		{tick: 20, obj: 1, code: 0x1B, hash: hudObservedTool, ref: 101},
		{tick: 20, obj: 101, code: 0x23, hash: hudToolEntity, value: id(72)},
		{tick: 20, obj: 101, code: 0x22, hash: hudToolKind, value: []byte{2, 0, 0, 0}},
		{tick: 30, obj: 1, code: 0x23, hash: hudIsObservingTool, value: []byte{0}},
		// back on the same one: no tool is written again
		{tick: 40, obj: 1, code: 0x23, hash: hudIsObservingTool, value: []byte{1}},
	}
	views := r.toolViews(ops, map[uint64]string{1: "a"}, map[uint64]shownTool{100: {71, 1}}, roundClock{})
	want := []struct {
		tool             uint64
		kind, start, end int
	}{{71, 1, 10, 20}, {72, 2, 20, 30}, {72, 2, 40, -1}}
	if len(views) != len(want) {
		t.Fatalf("views = %+v", views)
	}
	for i, w := range want {
		v, end := views[i], -1
		if v.End != nil {
			end = v.End.Tick
		}
		if v.Tool != w.tool || v.Kind != w.kind || v.Start.Tick != w.start || end != w.end || v.TeamIndex != 1 {
			t.Errorf("view %d = %+v, want %+v", i, v, w)
		}
	}
}

// The preparation phase starts with the attackers on their drones: that is only in the prelude.
func TestOpeningObservation(t *testing.T) {
	const vm, other = 0xF0000001, 0xF0000002
	block := func(vm uint64, on byte, tool uint64) []byte {
		b := tle.AppendUint64([]byte{0x23}, vm)
		b = append(b, 0xDE, 0xAE, 0xCA, 0x09, 1, 1)
		b = append(tle.AppendUint32(append(b, 0x22), hudIsObservingPlayer), 1, 0)
		b = append(tle.AppendUint32(append(b, 0x22), hudIsObservingTool), 1, on)
		return append(tle.AppendUint64(tle.AppendUint32(append(b, 0x1A), hudObservedTool), tool), 0, 0, 0, 0)
	}
	body := append(block(vm, 1, 0xF0000064), block(other, 0, 0)...)
	b := tle.AppendUint32(nil, uint32(len(body)))
	b = append(append(b, 0, 0, 0, 0), body...)
	owners := map[uint64]string{vm: "a", other: "b"}
	ops := openingObservationIn([]ChannelEntry{{Off: 8, Len: len(body)}}, b, owners)
	views := (&Reader{}).toolViews(append(ops, hudOp{tick: 50, obj: vm, code: 0x23, hash: hudIsObservingTool, value: []byte{0}}), owners, map[uint64]shownTool{0xF0000064: {71, 2}}, roundClock{})
	if len(views) != 1 || views[0].Username != "a" || views[0].Tool != 71 || views[0].Start.Tick != 0 || views[0].End == nil || views[0].End.Tick != 50 {
		t.Fatalf("views = %+v", views)
	}
}

func TestRestingDirection(t *testing.T) {
	h := float32(math.Sqrt(0.5))
	for _, c := range []struct {
		name      string
		q         [4]float32
		mapCamera bool
		yaw, up   float64
		guess     bool
	}{
		{"map camera", [4]float32{0, 0, 0, 1}, true, 90, 0, false},
		{"wall", [4]float32{0, h, 0, h}, false, 0, 0, false},
		{"ceiling", [4]float32{1, 0, 0, 0}, false, 90, -90, false},
		{"floor", [4]float32{0, 0, 0, 1}, false, -90, 90, true},
	} {
		rest, guess := restingDirection(c.q, c.mapCamera)
		if math.Abs(rest[0]-c.yaw) > 0.1 || math.Abs(rest[1]-c.up) > 0.1 || guess != c.guess {
			t.Errorf("%s: %v %v, want %v %v %v", c.name, rest, guess, c.yaw, c.up, c.guess)
		}
	}
}
