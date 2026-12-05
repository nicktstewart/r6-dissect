package dissect

import (
	"testing"
)

// traceValue builds a tag 0x06 value of the given size (46, or 62 from Y11S3).
func traceValue(size int, origin, dir Vec3, far, impact float32) []byte {
	v := make([]byte, size)
	putF32(v, 2, origin.X)
	putF32(v, 6, origin.Y)
	putF32(v, 10, origin.Z)
	putF32(v, 14, 1)
	putF32(v, 18, dir.X)
	putF32(v, 22, dir.Y)
	putF32(v, 26, dir.Z)
	putF32(v, 34, far)
	putF32(v, 38, impact)
	return v
}

// cycleValue builds a tag 0x0A value: flags, sub-code and cycle time.
func cycleValue(flags uint16, sub uint32, interval float32) []byte {
	v := tle.AppendUint16(nil, flags)
	if flags&0x1000 != 0 {
		v = append(v, make([]byte, 32)...)
	}
	v = tle.AppendUint32(v, sub)
	v = tle.AppendUint32(v, 0)
	v = tle.AppendUint32(v, 0)
	putF32(v, len(v)-4, interval)
	if sub == 8 {
		v = append(v, make([]byte, 8)...)
	}
	return v
}

func dGroup(tags ...[]byte) []byte {
	b := []byte{byte(len(tags))}
	for _, t := range tags {
		b = append(b, t...)
	}
	return b
}

func tagged(tag byte, v []byte) []byte { return append([]byte{tag}, v...) }

func TestWalkWeaponTags(t *testing.T) {
	trace := tagged(0x06, traceValue(62, Vec3{5, 6, 1.5}, Vec3{0, 1.02, 0}, 30, 12))
	long02 := tagged(0x02, append(tle.AppendUint16(nil, 0x1004), make([]byte, 32)...))
	g := dGroup(long02, tagged(0x0A, cycleValue(1, 0, 0.075)), trace, tagged(0x03, []byte{0x10, 0}),
		tagged(0x0A, cycleValue(0x1001, 8, 0.075)))
	tags, ok := walkWeaponTags(g, 0, len(g), true)
	if !ok || len(tags) != 5 || tags[2].tag != weaponTagTrace || tags[2].size != 62 || tags[4].size != 14+32+8 {
		t.Fatalf("wide walk = %+v, %v", tags, ok)
	}
	if sub, iv := weaponCycle(g, tags[1].v, tags[1].size); sub != 0 || iv != 0.075 {
		t.Fatalf("cycle = %d, %v", sub, iv)
	}
	if sub, _ := weaponCycle(g, tags[4].v, tags[4].size); sub != 8 {
		t.Fatalf("long cycle sub-code = %d", sub)
	}
	tr, ok := decodeWeaponTrace(g, tags[2].v, tags[2].size)
	if !ok || tr.origin != (Vec3{5, 6, 1.5}) || tr.dir != (Vec3{0, 1, 0}) || tr.dist != 12 {
		t.Fatalf("trace = %+v, %v", tr, ok)
	}
	// The same bytes read with the sizes from before Y11S3 do not end the group.
	if _, ok := walkWeaponTags(g, 0, len(g), false); ok {
		t.Fatal("wide tags read with the old sizes")
	}
	old := dGroup(tagged(0x06, traceValue(46, Vec3{1, 2, 3}, Vec3{1, 0, 0}, 20, 0)))
	if _, ok := walkWeaponTags(old, 0, len(old), false); !ok {
		t.Fatal("old sizes")
	}
	if tags, _ := walkWeaponTags(old, 0, len(old), false); len(tags) == 1 {
		if tr, ok := decodeWeaponTrace(old, tags[0].v, tags[0].size); !ok || tr.dist != 20 {
			t.Fatalf("a trace without an impact keeps its range: %+v", tr)
		}
	}
	// An unknown tag, or bytes left after the group, fail the walk.
	if _, ok := walkWeaponTags(dGroup(tagged(0x7F, []byte{0, 0})), 0, 4, true); ok {
		t.Fatal("unknown tag")
	}
	if _, ok := walkWeaponTags(append(g, 0), 0, len(g)+1, true); ok {
		t.Fatal("trailing byte")
	}
	// A trace whose direction is not a unit vector is rejected.
	bad := traceValue(46, Vec3{1, 2, 3}, Vec3{0.2, 0, 0}, 20, 10)
	if _, ok := decodeWeaponTrace(bad, 0, len(bad)); ok {
		t.Fatal("non-unit direction")
	}
}

var testWeaponChain = []uint32{weaponAttachComp, listsComponent, packetComponent, weaponComponent}

// weaponUpdateBytes builds an update record (from the archetype) of a carried weapon: the lists group
// (one empty list), the P packet with a weapon block in the given state, and the D group.
func weaponUpdateBytes(withTransform bool, state uint32, d []byte) []byte {
	mask := byte(0x38)
	if withTransform {
		mask |= 0x80
	}
	b := tle.AppendUint32(nil, updateArchetype)
	b = append(b, mask)
	if withTransform {
		b = append(b, 0x01) // position
		b = append(b, make([]byte, 16)...)
	}
	b = append(b, 1, 0, 0, 0, 0, 0, 0) // lists: one list of 0 entries
	block := tle.AppendUint32(nil, 0x3D215B63)
	block = tle.AppendUint32(block, 0x20)
	block = tle.AppendUint32(block, state)
	block = append(block, make([]byte, 80)...)
	b = append(b, 0x04)
	b = tle.AppendUint16(b, uint16(len(block)))
	b = append(b, block...)
	return append(b, d...)
}

func TestParseWeaponUpdate(t *testing.T) {
	d := dGroup(tagged(0x0A, cycleValue(1, 0, 0.1)), tagged(0x06, traceValue(62, Vec3{1, 1, 1}, Vec3{0, 0, 1}, 10, 5)))
	for _, transform := range []bool{false, true} {
		b := weaponUpdateBytes(transform, 5, d)
		u, ok := parseWeaponUpdate(b, 0, len(b), testWeaponChain)
		if !ok || u.state != 5 || len(u.tags) != 2 {
			t.Fatalf("update (transform %v) = %+v, %v", transform, u, ok)
		}
	}
	// Old D-group sizes are found by reading the group to the end.
	old := dGroup(tagged(0x06, traceValue(46, Vec3{1, 1, 1}, Vec3{0, 0, 1}, 10, 5)))
	b := weaponUpdateBytes(false, 0, old)
	if u, ok := parseWeaponUpdate(b, 0, len(b), testWeaponChain); !ok || len(u.tags) != 1 || u.tags[0].size != 46 {
		t.Fatalf("old sizes = %+v, %v", u, ok)
	}
	// A mask bit outside the chain fails.
	b = weaponUpdateBytes(false, 0, d)
	b[4] |= 0x04
	if _, ok := parseWeaponUpdate(b, 0, len(b), testWeaponChain); ok {
		t.Fatal("a mask bit outside the chain")
	}
	if !isWeaponChain(testWeaponChain) || isWeaponChain([]uint32{0x725A7F58, weaponComponent}) || isWeaponChain([]uint32{weaponComponent}) {
		t.Fatal("isWeaponChain")
	}
}

func TestWalkEntityRecords(t *testing.T) {
	rec := weaponUpdateBytes(false, 0, dGroup())
	b := tle.AppendUint16(nil, 2)
	for _, e := range []uint64{0xF0000010, 0xF0000020} {
		b = tle.AppendUint64(b, e)
		b = tle.AppendUint32(b, uint32(len(rec)))
		b = append(b, rec...)
	}
	var seen []uint64
	if !walkEntityRecords(b, 0, len(b), func(e uint64, arch uint32, start, end int) {
		if arch == updateArchetype && end-start == len(rec) {
			seen = append(seen, e)
		}
	}) || len(seen) != 2 || seen[1] != 0xF0000020 {
		t.Fatalf("records = %X", seen)
	}
	if walkEntityRecords(b, 0, len(b)-1, func(uint64, uint32, int, int) { t.Fatal("visited a cut payload") }) {
		t.Fatal("a cut payload must not frame")
	}
}

func TestWeaponTrack(t *testing.T) {
	tr := &weaponTrack{lastState: -1, intervals: map[float32]int{}}
	shot := dGroup(tagged(0x0A, cycleValue(1, 0, 0.075)))
	trace := dGroup(tagged(0x03, []byte{0x10, 0}), tagged(0x06, traceValue(62, Vec3{1, 2, 3}, Vec3{1, 0, 0}, 9, 8)))
	add := func(tick int, state int, d []byte) {
		tags, ok := walkWeaponTags(d, 0, len(d), true)
		if !ok {
			t.Fatalf("tags at %d", tick)
		}
		// the tags point into d; copy them into one buffer per call
		tr.add(d, tick, weaponUpdate{state: state, tags: tags}, roundClock{})
	}
	add(10, 12, dGroup())
	add(20, 0, dGroup())
	add(30, 5, shot)
	add(31, 5, trace) // the shot's trace, one update later
	add(32, 4, shot)  // the second shot: 4 and 5 make one firing state
	add(32+shotTraceTicks+1, 3, trace)
	if len(tr.shots) != 2 || !tr.shots[0].hasTrace || tr.shots[0].trace.dist != 8 || tr.shots[1].hasTrace {
		t.Fatalf("shots = %+v", tr.shots)
	}
	codes := []int{}
	for _, s := range tr.states {
		codes = append(codes, s.Code)
	}
	if len(codes) != 4 || codes[0] != 12 || codes[2] != 4 || codes[3] != 3 || tr.states[0].State != "drawing" || tr.states[2].State != "firing" {
		t.Fatalf("states = %+v", tr.states)
	}
	if tr.intervals[0.075] != 2 {
		t.Fatalf("intervals = %v", tr.intervals)
	}
}

func TestWeaponAttachments(t *testing.T) {
	// a spawn record from its marker: chain of 4 components, asset, then the slot table
	b := make([]byte, 57)
	copy(b, spawnMarker)
	tle.PutUint32(b[53:], 4)
	for _, c := range testWeaponChain {
		b = tle.AppendUint32(b, c)
	}
	b = tle.AppendUint64(b, 0x37802D171D) // asset
	b = tle.AppendUint32(b, 0)
	b = tle.AppendUint32(b, 3)
	for _, s := range []struct {
		item uint64
		slot uint32
	}{{0x37802CCDF7, 0x9DCD3281}, {0, 0x49CE4B2E}, {0x55A4F2882A, 0x486B73A0}} {
		b = tle.AppendUint64(b, s.item)
		b = tle.AppendUint32(b, s.slot)
		b = tle.AppendUint32(b, 0)
	}
	a := weaponAttachments(b, 0)
	if len(a) != 2 || a["barrel"] != "37802CCDF7" || a["sight"] != "55A4F2882A" {
		t.Fatalf("attachments = %v", a)
	}
}

func TestPlayerBlockWeaponAndSpeed(t *testing.T) {
	b, h := y11s4Update(0, 3, 0, 0, 1, 2, 8)
	tle.PutUint32(b[h+432:], 7)
	tle.PutUint32(b[h+616:], 3)
	putF32(b, h+332, 4.25)
	x, ok := readPlayerBlock(b, 0, len(b))
	if !ok || !x.hasWeapon || x.class != 7 || x.fireMode != 3 || x.hitDamage != 1 || x.hitSide != 2 || x.hitZone != 8 {
		t.Fatalf("player block = %+v, %v", x, ok)
	}
	if v, ok := animSpeed(b, h, animSchemas[0x1DA01F18]); !ok || v != 4.25 {
		t.Fatalf("speed = %v, %v", v, ok)
	}
	putF32(b, h+332, -1)
	if _, ok := animSpeed(b, h, animSchemas[0x1DA01F18]); ok {
		t.Fatal("a negative speed")
	}
	// the table at or after each shot votes; class 0 (most rifles) is a class like any other
	readings := []playerBlockReading{{tick: 10, class: 7, fireMode: 3, hasWeapon: true}, {tick: 20, class: 0, hasWeapon: true},
		{tick: 30, class: 0, hasWeapon: true}}
	if class, mode := weaponClass(readings, []weaponShot{{tick: 9}, {tick: 15}, {tick: 25}}); class == nil || *class != 0 || *mode != 0 {
		t.Fatalf("class, mode = %v, %v", class, mode)
	}
	if class, _ := weaponClass(readings, []weaponShot{{tick: 31}}); class != nil {
		t.Fatal("a shot after the last table")
	}
}

func TestHitDetails(t *testing.T) {
	r := &Reader{}
	r.Header.Players = []Player{{Username: "Alpha"}}
	r.Deaths = []PlayerDeath{{Username: "Alpha", HitZone: 17}}
	r.Health = []PlayerHealth{{Username: "Alpha", Events: []HealthEvent{
		{Tick: 100, Type: "damage"}, {Tick: 200, Type: "heal"}, {Tick: 300, Type: "damage"},
	}}}
	r.fillHitDetails(map[int][]playerBlockReading{0: {
		{tick: 90, hitDamage: 1, hitSide: 1, hitZone: 1, hasHitData: true},
		{tick: 104, hitDamage: 0, hitSide: 2, hitZone: 12, hasHitData: true},
		{tick: 300 + hitDetailTicks + 1, hitDamage: 4, hitSide: 3, hitZone: 8, hasHitData: true},
	}})
	e := r.Health[0].Events
	if e[0].HitDamage != "AR" || e[0].HitSide != "back" || e[0].HitZone != 12 || e[0].HitRegion != "leg" {
		t.Fatalf("hit = %+v", e[0])
	}
	if e[1].HitZone != 0 || e[2].HitZone != 0 {
		t.Fatalf("events without a table in time = %+v", e)
	}
	if r.Deaths[0].HitRegion != "head" {
		t.Fatalf("death region = %q", r.Deaths[0].HitRegion)
	}
	for zone, want := range map[int]string{1: "head", 4: "arm", 9: "torso", 10: "pelvis", 15: "leg", 0: "", 30: ""} {
		if got := hitRegion(zone); got != want {
			t.Errorf("hitRegion(%d) = %q, want %q", zone, got, want)
		}
	}
}

func TestReloadingAt(t *testing.T) {
	end := EntityTime{Tick: 200}
	reloads := []Reload{{Username: "Alpha", Slot: SlotPrimary, Start: EntityTime{Tick: 100}, End: &end},
		{Username: "Alpha", Slot: SlotSecondary, Start: EntityTime{Tick: 500}}}
	for _, c := range []struct {
		slot LoadoutSlot
		tick int
		want bool
	}{{SlotPrimary, 99, false}, {SlotPrimary, 150, true}, {SlotPrimary, 200 + reloadGraceTicks, true},
		{SlotPrimary, 201 + reloadGraceTicks, false}, {SlotSecondary, 9000, true}, {SlotSecondary, 150, false}} {
		if got := reloadingAt(reloads, "Alpha", c.slot, c.tick); got != c.want {
			t.Errorf("reloadingAt(%s, %d) = %v", c.slot, c.tick, got)
		}
	}
}
