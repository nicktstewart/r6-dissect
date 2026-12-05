package dissect

import (
	"encoding/json"
	"testing"
)

// soundStartRecord builds a Y9S4+ sound start: the 56-byte prefix and two extension slots, the first
// holding the Wwise event when event is not 0.
func soundStartRecord(emitter, id uint64, a, seq uint16, carrier uint64, category, event uint32) []byte {
	r := make([]byte, 56)
	tle.PutUint64(r, emitter)
	tle.PutUint64(r[12:], id)
	tle.PutUint16(r[36:], a)
	tle.PutUint16(r[38:], seq)
	tle.PutUint64(r[40:], carrier)
	tle.PutUint32(r[48:], category)
	if event == 0 {
		return append(r, 0, 1, 0xFF) // slot 0 absent, slot 1 present with the FF tag
	}
	slot := make([]byte, 38)
	tle.PutUint32(slot, event)
	putF32(slot, 8, 400)
	putF32(slot, 16, 1.5)
	r = append(r, 1, 0)
	r = append(r, slot...)
	return append(r, 0)
}

// soundPayload builds a payload with starts (bit 0), one position (bit 1), one material switch (bit 3)
// and ends (bit 7).
func soundPayload(starts [][]byte, emitter uint64, pos Vec3, switchValue uint32, ends [][3]uint64) []byte {
	mask := uint16(0)
	var b []byte
	if len(starts) > 0 {
		mask |= 1
		b = tle.AppendUint16(b, uint16(len(starts)))
		for _, s := range starts {
			b = append(b, s...)
		}
	}
	if pos != (Vec3{}) {
		mask |= 2
		r := make([]byte, 24)
		tle.PutUint64(r, emitter)
		putF32(r, 8, pos.X)
		putF32(r, 12, pos.Y)
		putF32(r, 16, pos.Z)
		b = append(tle.AppendUint16(b, 1), r...)
	}
	if switchValue != 0 {
		mask |= 8
		r := make([]byte, 16)
		tle.PutUint64(r, emitter)
		tle.PutUint32(r[8:], swPhysicMat)
		tle.PutUint32(r[12:], switchValue)
		b = append(tle.AppendUint16(b, 1), r...)
	}
	if len(ends) > 0 {
		mask |= 0x80
		b = tle.AppendUint16(b, uint16(len(ends)))
		for _, k := range ends {
			r := make([]byte, 12)
			tle.PutUint64(r, k[0])
			tle.PutUint16(r[8:], uint16(k[1]))
			tle.PutUint16(r[10:], uint16(k[2]))
			b = append(b, r...)
		}
	}
	return append(tle.AppendUint16(nil, mask), b...)
}

func TestDecodeSounds(t *testing.T) {
	concrete := fnv1("sw_physic_mat_concrete_nb")
	b := soundPayload([][]byte{
		soundStartRecord(0xF0001111, 0x61AC2AD309, 7, 9, 0xF0002222, 4, 0),
		soundStartRecord(0xF0003333, 0, 1, 2, 0, 1, 0xCAFEF00D),
	}, 0xF0001111, Vec3{1.5, -2, 3}, concrete, [][3]uint64{{0xF0003333, 1, 2}})
	f, ok := decodeSounds(b, soundLayoutFor(Y11S4))
	if !ok || len(f.starts) != 2 || len(f.ends) != 1 || len(f.switches) != 1 {
		t.Fatalf("decodeSounds = %+v, %v", f, ok)
	}
	s := f.starts[0]
	if s.emitter != 0xF0001111 || s.id != 0x61AC2AD309 || s.a != 7 || s.seq != 9 || s.carrier != 0xF0002222 || s.category != 4 || s.event != 0 {
		t.Fatalf("start 0 = %+v", s)
	}
	if s := f.starts[1]; s.event != 0xCAFEF00D || s.duration != 1.5 || s.category != 1 {
		t.Fatalf("start 1 = %+v", s)
	}
	if f.positions[0xF0001111] != (Vec3{1.5, -2, 3}) || f.switches[0].value != concrete {
		t.Fatalf("positions %v, switches %v", f.positions, f.switches)
	}
	if f.ends[0] != (soundKey{0xF0003333, 1, 2}) {
		t.Fatalf("end = %+v", f.ends[0])
	}
	if _, ok := decodeSounds(b[:len(b)-1], soundLayoutFor(Y11S4)); ok {
		t.Fatal("a cut payload must not decode")
	}
	if _, ok := decodeSounds(append(b, 0), soundLayoutFor(Y11S4)); ok {
		t.Fatal("a payload with trailing bytes must not decode")
	}

	// Before Y8S2 a start is 37 bytes with one slot, the category at +32.
	old := make([]byte, 37)
	tle.PutUint64(old, 0xF0004444)
	tle.PutUint32(old[32:], 10)
	old = append(old, 0)
	pre := append(tle.AppendUint16(tle.AppendUint16(nil, 1), 1), old...)
	f, ok = decodeSounds(pre, soundLayoutFor(Y8S1))
	if !ok || len(f.starts) != 1 || f.starts[0].emitter != 0xF0004444 || f.starts[0].category != 10 {
		t.Fatalf("Y8S1 start = %+v, %v", f, ok)
	}
}

func TestSoundSwitchNames(t *testing.T) {
	for name, want := range map[string]uint32{
		"sw_physic_mat": swPhysicMat, "sw_f_nav_weapontype": swWeaponType, "sw_w_caliber": swCaliber,
		"sw_physic_mat_concrete_nb": 0x95C53048, "sw_w_caliber_med": 0x5ED8670F,
	} {
		if got := fnv1(name); got != want {
			t.Errorf("fnv1(%q) = %08X, want %08X", name, got, want)
		}
	}
	if soundSwitchNames[0x95C53048] != "concrete" || soundSwitchNames[0x82347AE1] != "bodyflesh" || soundSwitchNames[0x60F7A92F] != "smg" {
		t.Fatalf("switch names: %q %q %q", soundSwitchNames[0x95C53048], soundSwitchNames[0x82347AE1], soundSwitchNames[0x60F7A92F])
	}
}

func TestSoundJSON(t *testing.T) {
	got, err := json.Marshal([]Sound{
		{Tick: 10, End: 25, Category: "actor", ID: 0x61AC2AD309, Player: "Alpha", Position: &Vec3{1.234, -5.678, 0.004}, Material: "concrete"},
		{Tick: 11, Category: "weapon", Weapon: "smg med", Event: 0xCAFEF00D},
	})
	if err != nil {
		t.Fatal(err)
	}
	want := `[[10,25,"actor","61AC2AD309","Alpha",1.23,-5.68,0,"concrete","",""],` +
		`[11,null,"weapon","","",null,null,null,"","smg med","CAFEF00D"]]`
	if string(got) != want {
		t.Fatalf("got  %s\nwant %s", got, want)
	}
	if len(soundColumns) != 11 {
		t.Fatalf("%d columns", len(soundColumns))
	}
}

// readSounds pairs starts with their ends, takes the emitter's position and material, and names the
// player whose character emits the sound.
func TestReadSounds(t *testing.T) {
	const body, other = 0xF0001111, 0xF0005555
	e1 := soundPayload([][]byte{
		soundStartRecord(body, 0x61AC2AD309, 7, 9, body, 4, 0),
		soundStartRecord(other, 0xF0009999, 1, 1, 0, 0x2A, 0),
	}, body, Vec3{4, 5, 6}, fnv1("sw_physic_mat_carpet_nb"), nil)
	e2 := soundPayload(nil, 0, Vec3{}, 0, [][3]uint64{{body, 7, 9}})
	r := &Reader{b: append(append([]byte{}, e1...), e2...), channelsFramed: true}
	r.Header.CodeVersion = Y11S4
	r.Header.Players = []Player{{Username: "Alpha"}, {Username: "Bravo"}}
	r.channels = []channelSection{{Hash: SoundChannel, Entries: []ChannelEntry{{Tick: 100, Off: 0, Len: len(e1)}, {Tick: 140, Off: len(e1), Len: len(e2)}}}}
	r.readSounds(map[uint64]int{body: 1})
	if len(r.Sounds) != 2 {
		t.Fatalf("sounds = %+v", r.Sounds)
	}
	s := r.Sounds[0]
	if s.Tick != 100 || s.End != 140 || s.Category != "actor" || s.Player != "Bravo" || s.Material != "carpet" || s.Position == nil || *s.Position != (Vec3{4, 5, 6}) {
		t.Fatalf("sound 0 = %+v", s)
	}
	if s := r.Sounds[1]; s.End != 0 || s.Category != "42" || s.ID != 0 || s.Player != "" || s.Position != nil {
		t.Fatalf("sound 1 = %+v (an entity reference is not a sound id; an unknown category keeps its code)", s)
	}
}

// fxBlock builds an FX channel entry: created effects (0x01), their positions (0x10) and ended
// instances (0x02).
func fxBlock(created [][2]uint32, pos map[uint32]Vec3, ended []uint32) []byte {
	mask := byte(0)
	var b []byte
	if len(created) > 0 {
		mask |= 0x01
		b = tle.AppendUint32(b, uint32(len(created)))
		for _, c := range created {
			h := make([]byte, 36)
			tle.PutUint32(h, c[0])               // class
			tle.PutUint64(h[8:], 0xF0001111)     // entity
			tle.PutUint32(h[16:], c[1])          // instance
			tle.PutUint64(h[24:], 0x00ABCDEF123) // instigator
			b = append(b, h...)
		}
	}
	if len(pos) > 0 {
		mask |= 0x10
		b = tle.AppendUint32(b, uint32(len(pos)))
		for id, p := range pos {
			v := make([]byte, 24)
			tle.PutUint32(v, id)
			tle.PutUint32(v[4:], propPosition)
			putF32(v, 8, p.X)
			putF32(v, 12, p.Y)
			putF32(v, 16, p.Z)
			b = append(b, v...)
		}
	}
	if len(ended) > 0 {
		mask |= 0x02
		b = tle.AppendUint32(b, uint32(len(ended)))
		for _, id := range ended {
			b = append(tle.AppendUint32(b, id), 4, 0, 0)
		}
	}
	return append([]byte{mask}, b...)
}

func TestReadEffects(t *testing.T) {
	e1 := fxBlock([][2]uint32{{0x2D0283DA, 1}, {0x12345678, 2}}, map[uint32]Vec3{1: {10, 20, 3}}, nil)
	e2 := fxBlock(nil, nil, []uint32{1})
	r := &Reader{b: append(append([]byte{}, e1...), e2...), channelsFramed: true}
	r.Header.Players = []Player{{Username: "Alpha"}}
	r.channels = []channelSection{{Hash: FXChannel, Entries: []ChannelEntry{{Tick: 50, Off: 0, Len: len(e1)}, {Tick: 90, Off: len(e1), Len: len(e2)}}}}
	r.readEffects(map[uint64]int{0xF0001111: 0})
	if len(r.VisualEffects) != 2 {
		t.Fatalf("effects = %+v", r.VisualEffects)
	}
	f := r.VisualEffects[0]
	if f.Tick != 50 || f.End != 90 || f.Class != "2D0283DA" || f.Name != "Frag Grenade" || f.Kind != "explosion" || f.Player != "Alpha" || f.Position == nil || *f.Position != (Vec3{10, 20, 3}) {
		t.Fatalf("effect 0 = %+v", f)
	}
	if f := r.VisualEffects[1]; f.End != 0 || f.Name != "" || f.Kind != "" || f.Position != nil {
		t.Fatalf("effect 1 = %+v", f)
	}
	// Names measured by blasts.go replace the catalog's, and keep its kind.
	if n := effectNames[0x52CE0ABA]; n.name != "X-Kairos" || n.kind != "breach" || n.operator != "Hibana" {
		t.Fatalf("X-Kairos = %+v", n)
	}
}
