package dissect

import (
	"encoding/binary"
	"math"
	"os"
	"path/filepath"
	"testing"
)

func le32(b []byte, v uint32) []byte { return binary.LittleEndian.AppendUint32(b, v) }
func lef(b []byte, v float32) []byte { return le32(b, math.Float32bits(v)) }
func closeTo(a, b float32) bool      { return math.Abs(float64(a-b)) < 0.1 }
func filled(n int, v byte) []byte {
	b := make([]byte, n)
	for i := range b {
		b[i] = v
	}
	return b
}

// Builds before Y10S4: a body's first full state ends with its player.
func TestStateOwners(t *testing.T) {
	const alice, bob, carol = 0x1111222233334444, 0x5555666677778888, 0x99990000AAAABBBB
	state := func(entity uint64, size int, tail []byte) []byte {
		b := binary.LittleEndian.AppendUint64(nil, entity)
		b = le32(b, uint32(size))
		b = append(b, movementMarker...)
		b = append(b, filled(size-len(movementMarker)-len(tail), 0xEE)...)
		return append(b, tail...)
	}
	full := func(seat, team byte, role uint32, id uint64, pad int) []byte {
		return append(binary.LittleEndian.AppendUint64(le32([]byte{seat, team}, role), id), filled(pad, 0)...)
	}
	const e = uint64(0xF0000000)
	b := filled(16, 0)
	b = append(b, state(e+1, 220, full(0, 0, 3, alice, 0))...)  // her drone
	b = append(b, state(e+2, 1100, full(1, 0, 3, alice, 8))...) // her body
	b = append(b, state(e+3, 1100, full(5, 1, 4, bob, 0))...)
	b = append(b, state(e+3, 1100, full(2, 0, 3, alice, 0))...) // a later state does not rename a body
	b = append(b, state(e+4, 1100, binary.LittleEndian.AppendUint64([]byte{7, 3, 1}, carol))...)
	b = append(b, state(e+5, 1100, full(1, 1, 3, alice, 0))...) // the wrong team
	r := &Reader{b: append(b, filled(32, 0)...)}
	r.Header.Players = []Player{{ID: alice, TeamIndex: 0}, {ID: bob, TeamIndex: 1}, {ID: carol, TeamIndex: 1}}
	got := r.stateOwners()
	want := map[uint64]int{e + 2: 0, e + 3: 1, e + 4: 2}
	if len(got) != len(want) {
		t.Fatalf("owners = %v, want %v", got, want)
	}
	for k, v := range want {
		if got[k] != v {
			t.Fatalf("owners = %v, want %v", got, want)
		}
	}
}

// Y10S2 and Y10S3 send the view quaternion twice after the mask.
func TestOlderAim(t *testing.T) {
	half := float32(math.Sqrt(0.5))
	quat := func(b []byte, z, w float32) []byte { return lef(lef(lef(lef(b, 0), 0), z), w) }
	b := append(filled(7, 0xAB), quat(quat(le32(nil, 0x0E), half, half), half, half)...)
	a, ok := olderAim(b, 0, len(b))
	if !ok || !closeTo(float32(math.Abs(float64(a[0]))), 180) || !closeTo(a[1], 0) { // +Y turned by 90 degrees points along -X
		t.Fatalf("aim = %v, %v", a, ok)
	}
	differ := append(filled(7, 0xAB), quat(quat(le32(nil, 0x0E), half, half), 0, 1)...)
	if _, ok := olderAim(differ, 0, len(differ)); ok {
		t.Fatal("two different rotations read as a view")
	}
	once := append(filled(7, 0xAB), quat(quat(le32(nil, 0x0A), half, half), half, half)...)
	if _, ok := olderAim(once, 0, len(once)); ok {
		t.Fatal("a mask without the second copy read as a view")
	}
}

func TestOlderBlob(t *testing.T) {
	for _, sc := range olderSchemas {
		blob := binary.LittleEndian.AppendUint16(nil, sc.len1)
		blob = le32(blob, sc.hash)
		blob = binary.LittleEndian.AppendUint16(blob, sc.len2)
		blob = append(blob, filled(int(sc.len1), 0)...)
		binary.LittleEndian.PutUint32(blob[2+sc.standing:], math.Float32bits(-1)) // prone
		b := append(filled(20, 0xCC), blob...)
		h, got := olderBlob(b, 0, len(b))
		if h != 22 || got.hash != sc.hash {
			t.Fatalf("%08X: blob at %d, schema %08X", sc.hash, h, got.hash)
		}
		if v, ok := blobStance(b, h, sc); !ok || v != -1 {
			t.Fatalf("%08X: stance = %v, %v", sc.hash, v, ok)
		}
		if h, _ := olderBlob(b, 0, len(b)-int(sc.len1)); h >= 0 {
			t.Fatalf("%08X: a cut table was read", sc.hash)
		}
	}
}

// Y10S2's list headers are one byte longer; the count is their last byte.
func TestSkipListsOlderHeader(t *testing.T) {
	item := append([]byte{0x03, 1, 2, 3, 4}, filled(18, 0)...)
	for _, header := range []int{listHeader, listHeaderOlder} {
		b := append([]byte{1}, filled(header-1, 0)...)
		b = append(append(append(b, 1), item...), 0, 0)
		if p, ok := skipLists(b, 0, len(b), header); !ok || p != len(b) {
			t.Fatalf("header %d: %d, %v, want %d", header, p, ok, len(b))
		}
	}
}

// Before Y10S2: a body's early large states name its player near their start.
func TestEarlyStateOwners(t *testing.T) {
	const alice, bob = 0x1111222233334444, 0x5555666677778888
	state := func(entity uint64, size, at int, id uint64) []byte {
		b := le32(binary.LittleEndian.AppendUint64(nil, entity), uint32(size))
		s := append(append([]byte{}, movementMarker...), filled(size-len(movementMarker), 0xEE)...)
		if id != 0 {
			binary.LittleEndian.PutUint64(s[at:], id)
		}
		return append(b, s...)
	}
	const e = uint64(0xF0000000)
	b := filled(16, 0)
	b = append(b, state(e+1, 233, 72, alice)...) // her drone
	b = append(b, state(e+1, 1200, 30, alice)...)
	b = append(b, state(e+2, 1717, 167, alice)...) // an attacker's first state
	b = append(b, state(e+3, 1332, 0, 0)...)       // a defender's first state has no ID, the second does
	b = append(b, state(e+3, 2670, 30, bob)...)
	b = append(b, state(e+4, 1332, 600, bob)...) // too far in: another player's
	r := &Reader{b: append(b, filled(32, 0)...)}
	r.Header.Players = []Player{{ID: alice}, {ID: bob, TeamIndex: 1}}
	got := r.stateOwners()
	if len(got) != 2 || got[e+2] != 0 || got[e+3] != 1 {
		t.Fatalf("owners = %v", got)
	}
}

// Y8S1 and Y8S2 send the view once, before a fixed marker.
func TestEarlyAim(t *testing.T) {
	half := float32(math.Sqrt(0.5))
	b := append(filled(30, 0xAB), 2, 0)
	b = lef(lef(lef(lef(b, 0), 0), half), half)
	b = append(append(b, earlyViewEnd...), filled(40, 0)...)
	if a, ok := olderAim(b, 0, len(b)); !ok || !closeTo(a[0], 180) && !closeTo(a[0], -180) || !closeTo(a[1], 0) {
		t.Fatalf("aim = %v %v", a, ok)
	}
	b[31] = 1
	if a, ok := olderAim(b, 0, len(b)); ok {
		t.Fatalf("aim without its prefix = %v", a)
	}
}

// Every player of the Y8S1 to Y9S1 test rounds has a track and a view.
func TestOlderMovement(t *testing.T) {
	files, _ := filepath.Glob("test/data/replays/valid/*/*.rec")
	if len(files) == 0 {
		t.Skip("no test replays")
	}
	for _, name := range files {
		t.Run(filepath.Base(name), func(t *testing.T) {
			t.Parallel()
			f, err := os.Open(name)
			if err != nil {
				t.Fatal(err)
			}
			defer f.Close()
			r, err := NewReader(f)
			if err != nil {
				t.Fatal(err)
			}
			r.ReadMovement = true
			if err := r.Read(); !Ok(err) {
				t.Fatal(err)
			}
			if len(r.Movement) != 10 {
				t.Errorf("%d tracks, want 10", len(r.Movement))
			}
			for _, m := range r.Movement {
				if len(m.Samples) < 200 || len(m.Look) == 0 {
					t.Errorf("%s: %d samples, %d looks", m.Username, len(m.Samples), len(m.Look))
				}
			}
		})
	}
}
