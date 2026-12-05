package dissect

import (
	"bytes"
	"encoding/binary"
	"errors"
	"math"
	"os"
	"testing"

	"github.com/klauspost/compress/zstd"
)

// Synthetic single-stream containers, after the encoder of SorrowXXX/r6-rec-reverse (MIT,
// internal/rectest/encode.go: EncodeV4) and its V4 test (rec/container_v4_test.go).

type ssStream struct {
	hash    uint32
	key     uint64
	entries []ssEntry
}

type ssEntry struct {
	tick    uint32
	payload []byte
}

type ssContainer struct {
	version  uint32
	label    string
	pairs    [][2]string
	frames   []uint32
	seconds  []float64
	openings []ssStream // hash, key and one payload each
	blocks   [][]ssStream
}

func (c ssContainer) encode() []byte {
	var w tlBuf
	str := func(s string) {
		w.u64(uint64(len(s)))
		w.b = append(w.b, s...)
	}
	w.b = append(w.b, "dissect\x00"...)
	w.u32(c.version)
	str(c.label)
	w.u32(c.frames[0])
	w.u32(c.frames[len(c.frames)-1])
	w.u64(uint64(len(c.pairs)))
	for _, kv := range c.pairs {
		str(kv[0])
		str(kv[1])
	}
	if c.version == 4 {
		w.u64(uint64(len(c.frames)))
		for i := range c.frames {
			w.u64(math.Float64bits(c.seconds[i]))
			w.u32(c.frames[i])
		}
	} else {
		w.u64(0x1234)
		w.u32(uint32(len(c.frames)))
		for i := range c.frames {
			w.u32(c.frames[i])
			w.u64(math.Float64bits(c.seconds[i]))
		}
	}
	w.u32(1) // one aux row
	w.b = append(w.b, make([]byte, 20)...)
	if c.version == 7 {
		w.u32(1) // one history row and one history payload
		w.b = append(w.b, make([]byte, 24)...)
		w.u32(1)
		w.u32(3)
		w.u32(99)
		w.b = append(w.b, 1, 2, 3)
	}
	w.u32(uint32(len(c.openings)))
	for i, o := range c.openings {
		w.u64(o.key)
		w.u32(0)
		w.u32(o.hash)
		w.u32(c.frames[0])
		w.u32(c.frames[len(c.frames)-1])
		w.u8(0)
		w.u32(uint32(i + 1)) // backing id
	}
	w.u32(uint32(len(c.openings)))
	for i, o := range c.openings {
		p := o.entries[0].payload
		w.u32(uint32(8 + len(p)))
		w.u32(uint32(i + 1))
		w.u64(uint64(len(p)))
		w.b = append(w.b, p...)
	}
	w.u64(uint64(len(c.blocks)))
	for i := range c.blocks {
		w.u32(uint32(i))
		w.u32(uint32(100 + i))
	}
	w.u32(uint32(len(c.blocks)))
	for i, streams := range c.blocks {
		var bw tlBuf
		bw.u32(c.frames[0])
		bw.u32(c.frames[len(c.frames)-1])
		bw.u64(uint64(len(streams)))
		for _, s := range streams {
			bw.u32(7) // stream id
			bw.u32(s.hash)
			bw.u64(s.key)
			bw.u8(0)
			bw.u64(uint64(len(s.entries)))
			for _, e := range s.entries {
				bw.u32(e.tick)
				bw.u64(uint64(len(e.payload)))
				bw.b = append(bw.b, e.payload...)
			}
		}
		w.u32(uint32(len(bw.b)))
		w.u32(uint32(100 + i))
		w.b = append(w.b, bw.b...)
	}
	return w.b
}

// file compresses the container as one zstd stream followed by a trailer, as single-stream files are.
func (c ssContainer) file(t *testing.T) []byte {
	t.Helper()
	enc, err := zstd.NewWriter(nil)
	if err != nil {
		t.Fatal(err)
	}
	out := enc.EncodeAll(c.encode(), nil)
	trailer := make([]byte, 20)
	copy(trailer[12:], []byte{0x49, 0xCC, 0xD5, 0x76, 0xF4, 0x05, 0x5A, 0x22})
	return append(out, trailer...)
}

var v4Pairs = [][2]string{
	{"playerid", "11"}, {"playername", "a"}, {"team", "0"},
	{"version", "6185636"}, {"datetime", "2021-05-14-21-40-25"}, {"matchtype", "8"}, {"worldid", "0"},
	{"recordingplayerid", "11"}, {"recordingprofileid", "x"}, {"additionaltags", ""}, {"gamemodeid", "0"},
	{"roundspermatch", "12"}, {"roundspermatchovertime", "0"}, {"roundnumber", "1"},
	{"overtimeroundnumber", "0"}, {"teamname0", ""}, {"teamname1", ""}, {"id", "4042a3fd-c58c-47f9-969d-84e33676545b"},
}

func sampleV4() ssContainer {
	world := []byte{0x05, 0xA0, 0x86, 0x01, 0x00, 0x04, 0x00}
	return ssContainer{
		version: 4,
		label:   "Unofficial_4.4.2",
		pairs:   v4Pairs,
		frames:  []uint32{0, 1, 2},
		seconds: []float64{0, 1.0 / 60, 2.0 / 60},
		openings: []ssStream{
			{hash: WorldChannel, key: 0x1111, entries: []ssEntry{{0, world}}},
			{hash: entityStreamV4, key: 0x2222, entries: []ssEntry{{0, []byte{0x62, 0x73, 0x85, 0xFE, 0, 0, 0, 0}}}},
		},
		blocks: [][]ssStream{{
			{hash: WorldChannel, key: 0x1111, entries: []ssEntry{{0, world}, {1, []byte{0x04, 0x08, 0x00}}}},
			{hash: entityStreamV4, key: 0x2222, entries: []ssEntry{{0, nil}, {2, []byte{0x60, 0x73, 0x85, 0xFE, 0x01}}}},
		}},
	}
}

func TestParseSingleStreamV4(t *testing.T) {
	c := sampleV4()
	b := c.encode()
	ss, err := parseSingleStream(b)
	if err != nil {
		t.Fatalf("parseSingleStream: %v", err)
	}
	if ss.prefix.version != 4 || ss.prefix.label != "Unofficial_4.4.2" || ss.prefix.pairs != len(v4Pairs) {
		t.Fatalf("prefix = %+v", ss.prefix)
	}
	if s, ok := ss.prefix.ft.at(1); !ok || math.Abs(s-1.0/60) > 1e-12 {
		t.Fatalf("frame 1 = %v, %v", s, ok)
	}
	if len(ss.openings) != 2 || ss.openings[0].Hash != WorldChannel || ss.openings[0].Len != 7 ||
		ss.openings[1].Hash != entityStreamV4 || b[ss.openings[1].Off] != 0x62 {
		t.Fatalf("openings = %+v", ss.openings)
	}
	if len(ss.sections) != 2 || ss.sections[0].Hash != WorldChannel || len(ss.sections[1].Entries) != 2 {
		t.Fatalf("sections = %+v", ss.sections)
	}
	e := ss.sections[1].Entries[1]
	if e.Tick != 2 || e.Len != 5 || b[e.Off] != 0x60 {
		t.Fatalf("entity entry = %+v", e)
	}
	// Every cut of the tables is an error, never a panic.
	for n := ss.prefix.end; n < len(b); n++ {
		if _, err := parseSingleStream(b[:n]); err == nil {
			t.Fatalf("cut at %d of %d accepted", n, len(b))
		}
	}
	if _, err := parseSingleStream(append(append([]byte{}, b...), 0)); err == nil {
		t.Fatal("trailing byte accepted")
	}
}

func TestReadV4File(t *testing.T) {
	r, err := NewReader(bytes.NewReader(sampleV4().file(t)))
	if err != nil {
		t.Fatalf("NewReader: %v", err)
	}
	if r.ContainerErr != nil {
		t.Fatalf("ContainerErr = %v", r.ContainerErr)
	}
	h := r.Header
	if h.CodeVersion != 6185636 || h.GameVersion != "Unofficial_4.4.2" || h.MatchID != "4042a3fd-c58c-47f9-969d-84e33676545b" ||
		len(h.Players) != 1 || h.Players[0].Username != "a" || h.RoundsPerMatch != 12 {
		t.Fatalf("header = %+v", h)
	}
	if s, ok := r.TickSeconds(2); !ok || math.Abs(s-2.0/60) > 1e-12 {
		t.Fatalf("TickSeconds(2) = %v, %v", s, ok)
	}
	if got := r.channel(WorldChannel); len(got) != 2 || got[1].Tick != 1 {
		t.Fatalf("WorldChannel = %+v", got)
	}
	r.ReadMovement = true
	if err := r.Read(); !Ok(err) {
		t.Fatalf("Read: %v", err)
	}
}

func TestReadSingleStreamContainerErr(t *testing.T) {
	c := sampleV4()
	b := c.encode()
	binary.LittleEndian.PutUint64(b[len(b)-40:], 1<<40) // break an entry length in the block payload
	enc, _ := zstd.NewWriter(nil)
	f := append(enc.EncodeAll(b, nil), make([]byte, 20)...)
	r, err := NewReader(bytes.NewReader(f))
	if err != nil {
		t.Fatalf("NewReader: %v (the header must still read)", err)
	}
	if r.ContainerErr == nil || !errors.Is(r.ContainerErr, errContainer) {
		t.Fatalf("ContainerErr = %v", r.ContainerErr)
	}
	if r.Header.CodeVersion != 6185636 {
		t.Fatalf("header = %+v", r.Header)
	}
	if got := r.channel(WorldChannel); len(got) != 0 {
		t.Fatalf("channels of a broken container = %+v", got)
	}
}

func TestParseSingleStreamV7(t *testing.T) {
	c := sampleV4()
	c.version = 7
	c.label = "UNKNOWN"
	b := c.encode()
	ss, err := parseSingleStream(b)
	if err != nil {
		t.Fatalf("parseSingleStream: %v", err)
	}
	if len(ss.sections) != 2 || len(ss.openings) != 2 || ss.prefix.version != 7 {
		t.Fatalf("parsed = %+v", ss)
	}
	if ft, ok := parseFrameTable(b); !ok || len(ft.seconds) != 3 {
		t.Fatalf("V7 frame table = %+v, %v", ft, ok)
	}
	// A V8 prefix is not a single-stream container.
	b[8] = 8
	if _, err := parseSingleStream(b); err == nil {
		t.Fatal("V8 accepted")
	}
}

func TestParseFrameTableV4(t *testing.T) {
	b := sampleV4().encode()
	ft, ok := parseFrameTable(b)
	if !ok || len(ft.seconds) != 3 || ft.frames != nil {
		t.Fatalf("V4 frame table = %+v, %v", ft, ok)
	}
	// The V7 reading of the same bytes must not pass for a table.
	b[8] = 7
	if _, ok := parseFrameTable(b); ok {
		t.Fatal("V4 table read as V7")
	}
}

// The public test replays: Y8S1 and Y8S2 are V7 single-stream files, Y9S1 a V8 file; their entity entries
// use the u16 record layout.
func TestOldReplayContainers(t *testing.T) {
	for _, tc := range []struct {
		file    string
		version uint32
	}{
		{"test/data/replays/valid/Y8S1/quick_1.rec", 7},
		{"test/data/replays/valid/Y8S2/attacker_recorder_site_test.rec", 7},
		{"test/data/replays/valid/Y9S1/custom_1.rec", 8},
	} {
		f, err := os.Open(tc.file)
		if err != nil {
			t.Skipf("%s: %v", tc.file, err)
		}
		r, err := NewReader(f)
		f.Close()
		if err != nil {
			t.Fatalf("%s: %v", tc.file, err)
		}
		if r.ContainerErr != nil || r.container.version != tc.version {
			t.Fatalf("%s: container %d, %v", tc.file, r.container.version, r.ContainerErr)
		}
		if _, ok := r.TickSeconds(100); !ok {
			t.Errorf("%s: no frame time table", tc.file)
		}
		entries, narrow := r.channel(EntityChannel), 0
		for _, e := range entries {
			if e.Len > 0 && narrowEntityEntry(r.b[e.Off:e.Off+e.Len]) {
				narrow++
			}
		}
		if len(entries) == 0 || narrow == 0 {
			t.Fatalf("%s: %d entity entries, %d in the u16 layout", tc.file, len(entries), narrow)
		}
		if !r.widenEntityRecords() {
			t.Fatalf("%s: nothing widened", tc.file)
		}
		for _, e := range r.channel(EntityChannel) {
			if e.Len > 0 && narrowEntityEntry(r.b[e.Off:e.Off+e.Len]) {
				t.Fatalf("%s: an entry is still in the u16 layout", tc.file)
			}
		}
	}
}
