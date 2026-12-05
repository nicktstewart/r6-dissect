package dissect

import (
	"encoding/binary"
	"math"
	"testing"
)

var tle = binary.LittleEndian

func putF32(b []byte, o int, v float32) { tle.PutUint32(b[o:], math.Float32bits(v)) }

func TestDecodeMarkers(t *testing.T) {
	ping := make([]byte, 55)
	putF32(ping, 0, 1.5)
	putF32(ping, 4, -2)
	putF32(ping, 8, 3)
	putF32(ping, 12, 1)
	tle.PutUint64(ping[16:], 0x1122334455667788)
	tle.PutUint32(ping[32:], 1)
	tle.PutUint32(ping[36:], 4)
	tle.PutUint32(ping[48:], 6)
	ping[52] = 1
	b := tle.AppendUint16(nil, 1)
	b = append(b, ping...)
	b = tle.AppendUint16(b, 1)
	b = append(b, make([]byte, 42)...)
	pings, ok := decodeMarkers(b)
	if !ok || len(pings) != 1 {
		t.Fatalf("decodeMarkers = %+v, %v", pings, ok)
	}
	p := pings[0]
	if p.pos != (Vec3{1.5, -2, 3}) || p.owner != 0x1122334455667788 || p.flag != 1 || p.channel != 4 || p.kind != 6 || !p.cleared {
		t.Fatalf("ping = %+v", p)
	}
	if _, ok := decodeMarkers(b[:len(b)-1]); ok {
		t.Fatal("a cut payload must not decode")
	}
	// the 112-byte form holds the same fields 48 bytes in
	long := make([]byte, 112)
	copy(long[48:], ping)
	b = tle.AppendUint16(nil, 1)
	b = append(b, long...)
	b = tle.AppendUint16(b, 0)
	if pings, ok := decodeMarkers(b); !ok || len(pings) != 1 || pings[0].kind != 6 {
		t.Fatalf("112-byte form = %+v, %v", pings, ok)
	}
}

func TestDecodeDecals(t *testing.T) {
	d := make([]byte, 82)
	tle.PutUint64(d, 0x65370FA3B2)
	tle.PutUint32(d[12:], 2)
	putF32(d, 32, -21.1)
	putF32(d, 36, -39.9)
	putF32(d, 40, 4.3)
	putF32(d, 48, 1) // normal (0, 1, 0)
	b := tle.AppendUint32(nil, 1)
	b = append(b, d...)
	b = tle.AppendUint32(b, 2)
	b = append(b, 1)
	b = append(b, make([]byte, 28)...)
	b = append(b, 0)
	b = append(b, make([]byte, 12)...)
	decals, ok := decodeDecals(b)
	if !ok || len(decals) != 1 {
		t.Fatalf("decodeDecals = %+v, %v", decals, ok)
	}
	if x := decals[0]; x.surface != 0x65370FA3B2 || x.typ != 2 || x.pos != (Vec3{-21.1, -39.9, 4.3}) || x.normal != (Vec3{0, 1, 0}) {
		t.Fatalf("decal = %+v", x)
	}
	if surfaceOfNormal(decals[0].normal) != "wall" || decalTypes[2] != "bullet" {
		t.Fatal("bullet hole on a wall")
	}
	b[len(b)-13] = 7 // unknown zone tag
	if _, ok := decodeDecals(b); ok {
		t.Fatal("an unknown zone tag must not decode")
	}
}

// y11s4Update builds character update bytes holding a Y11S4 animation table with the given values.
func y11s4Update(state, gait uint32, lean float32, ads uint32, hitDamage, hitSide, hitZone uint32) ([]byte, int) {
	sc := animSchemas[0x1DA01F18]
	b := make([]byte, 40+int(sc.len1)+20)
	h := 40
	tle.PutUint16(b[h-2:], sc.len1)
	tle.PutUint32(b[h:], sc.hash)
	tle.PutUint16(b[h+4:], sc.len2)
	copy(b[h+sc.stance:], stanceMarker)
	putF32(b, h+sc.stance+76, 0) // crouched
	tle.PutUint32(b[h+sc.state:], state)
	tle.PutUint32(b[h+sc.gait:], gait)
	putF32(b, h+sc.lean, lean)
	tle.PutUint32(b[h+sc.adsBool:], ads)
	putF32(b, h+sc.adsBlend, float32(ads))
	putF32(b, h+sc.pitch, -12.5)
	tle.PutUint32(b[h+sc.hitDamage:], hitDamage)
	tle.PutUint32(b[h+sc.hitSide:], hitSide)
	tle.PutUint32(b[h+sc.hitZone:], hitZone)
	return b, h
}

func TestPosture(t *testing.T) {
	b, want := y11s4Update(0, 4, -90, 1, 0, 0, 0)
	h, sc := animBlob(b, 0, len(b))
	if h != want {
		t.Fatalf("animBlob = %d, want %d", h, want)
	}
	p := decodePosture(b, h, sc)
	if p.state != 0 || p.gait != 4 || p.lean != -1 || !p.ads || p.adsBlend != 1 || !p.hasPitch || p.pitch != -12.5 {
		t.Fatalf("posture = %+v", p)
	}
	if s, ok := characterStance(b, 0, len(b), 76); !ok || s != 0 {
		t.Fatalf("the stance marker inside the table: %v, %v", s, ok)
	}
	b, _ = y11s4Update(7, 0, 90, 0, 0, 0, 0)
	if p := decodePosture(b, want, sc); postureStates[p.state] != "downed" || p.lean != 1 || p.ads || p.hasPitch {
		t.Fatalf("downed posture = %+v", p)
	}
	tle.PutUint16(b[want+4:], 1) // wrong inner length
	if h, _ := animBlob(b, 0, len(b)); h >= 0 {
		t.Fatal("a table with a wrong length must not match")
	}
}

func TestDeathReaction(t *testing.T) {
	b, h := y11s4Update(postureDead, 5, 0, 0, 1, 3, 17)
	sc := animSchemas[0x1DA01F18]
	d := PlayerDeath{Tick: 100}
	if !applyDeathReaction(&d, b, h, sc, 110, roundClock{}) {
		t.Fatal("not applied")
	}
	if d.HitDamage != "SMG" || d.HitSide != "left" || d.HitZone != 17 || !d.HitHead {
		t.Fatalf("death = %+v", d)
	}
}

func TestPostureChanges(t *testing.T) {
	stand := posture{gait: 2}
	tracks := map[uint64]*PlayerMovement{1: {DeathTick: 50}}
	readings := map[uint64][]postureAt{1: {
		{900, stand, 0}, // opening snapshot with a wrong tick
		{10, stand, 0}, {12, stand, 0}, {20, posture{gait: 2, ads: true}, 0}, {30, posture{state: 5}, 0}, {60, posture{state: postureDead}, 0},
	}}
	attachPostures(tracks, readings, roundClock{})
	got := tracks[1].Postures
	if len(got) != 3 || got[0].Tick != 10 || !got[1].ADS || got[2].State != "phone" {
		t.Fatalf("postures = %+v", got)
	}
}

func TestDecodeHUD(t *testing.T) {
	var lot []byte
	lot = append(lot, 0x18)
	lot = tle.AppendUint64(lot, 0xF0000001) // root
	lot = tle.AppendUint32(lot, 0xABCD)
	lot = tle.AppendUint32(lot, 3)
	lot = append(lot, 0x23) // IsReloading = 1 on the slot object
	lot = tle.AppendUint64(lot, 0xF00E45C7)
	lot = tle.AppendUint32(lot, hudIsReloading)
	lot = append(lot, 1, 1)
	lot = append(lot, 0x22) // another property of the same object
	lot = tle.AppendUint32(lot, 0xC13FD73B)
	lot = append(lot, 1, 0)
	lot = append(lot, 0x1A) // a reference
	lot = tle.AppendUint32(lot, 0x29AA7AA5)
	lot = tle.AppendUint64(lot, 0xF0000002)
	lot = tle.AppendUint32(lot, 0x1234)
	b := []byte{1}
	b = tle.AppendUint32(b, uint32(len(lot)))
	b = append(b, lot...)
	ops := decodeHUD(b, 0, len(b), 77, nil)
	if len(ops) != 3 {
		t.Fatalf("ops = %+v", ops)
	}
	if o := ops[0]; o.obj != 0xF00E45C7 || o.hash != hudIsReloading || len(o.value) != 1 || o.value[0] != 1 || o.tick != 77 {
		t.Fatalf("op 0 = %+v", o)
	}
	if ops[1].obj != 0xF00E45C7 || ops[2].ref != 0xF0000002 {
		t.Fatalf("current object / reference: %+v", ops)
	}
	if got := decodeHUD(b, 0, len(b)-1, 77, nil); len(got) != 0 {
		t.Fatal("a cut entry must add nothing")
	}
}
