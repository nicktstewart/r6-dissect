package dissect

import (
	"bytes"
	"encoding/binary"
	"math"
	"sort"
	"strconv"
	"time"
)

// The uncompressed container prefix of Dissect V7 / V8 files (the header the parser otherwise reads as
// strings) continues with the frame time table, which gives the exact time of every tick:
//
//	"dissect\0" [u32 version 7 or 8] [u64 n][label] [u32 first frame][u32 last frame]
//	[u64 metadata count] count x ([u64 n][key][u64 n][value])
//	[u64 opaque]
//	[u32 frame count] count x ([u32 frame][f64 seconds])
//	[u32 aux count] count x 20 bytes
//
// Frames are the ticks of the channel entries. The layout was found by Zaesho in a pull request
// to SorrowXXX/r6-rec-reverse (MIT; rec/container.go, readHeaderAndMeta); it is reimplemented here. In
// V8 (chunked) files the prefix is the start of the raw file; in V7 (single stream) files it is the
// start of the decompressed data. See docs/format/overview.md#frame-time-table.

// frameTable is the container's frame time table.
type frameTable struct {
	first   uint32    // frame of seconds[0] when the frames are consecutive
	seconds []float64 // seconds per frame
	frames  []uint32  // the frames, when they are not consecutive (else nil)
	meta    map[string]string
}

const (
	maxFrameTimes  = 4 << 20
	maxMetaRows    = 4096
	maxMetaStrSize = 1 << 20
)

// containerPrefix is what parseContainerPrefix reads: the version, the label, the number of metadata
// pairs and where they start, the frame time table, and end, the offset just after the table.
type containerPrefix struct {
	version    uint32
	label      string
	pairs      int
	pairsStart int
	end        int
	ft         frameTable
}

// parseFrameTable reads the container prefix at the start of b. ok is false when b does not start with a
// V4 / V7 / V8 prefix that reads exactly up to the end of the frame time table.
func parseFrameTable(b []byte) (ft frameTable, ok bool) {
	cp, ok := parseContainerPrefix(b)
	return cp.ft, ok
}

// parseContainerPrefix reads "dissect\x00", the version, the label, the frame range, the metadata pairs
// and the frame time table. V7 and V8 store [u64 opaque][u32 n] n x ([u32 frame][f64 seconds]); V4
// (Y6S1) stores [u64 n] n x ([f64 seconds][u32 frame]) right after the pairs (SorrowXXX/r6-rec-reverse#17,
// MIT, rec/container.go: readV4HeaderAndMeta, reimplemented here).
func parseContainerPrefix(b []byte) (cp containerPrefix, ok bool) {
	var ft frameTable
	p := 0
	need := func(n int) bool { return n >= 0 && p+n <= len(b) }
	u32 := func() uint32 { v := binary.LittleEndian.Uint32(b[p:]); p += 4; return v }
	u64 := func() uint64 { v := binary.LittleEndian.Uint64(b[p:]); p += 8; return v }
	str := func() (string, bool) {
		if !need(8) {
			return "", false
		}
		n := u64()
		if n > maxMetaStrSize || !need(int(n)) {
			return "", false
		}
		s := string(b[p : p+int(n)])
		p += int(n)
		return s, true
	}
	if !need(12) || !bytes.Equal(b[:8], []byte("dissect\x00")) {
		return cp, false
	}
	p = 8
	cp.version = u32()
	if v := cp.version; v != 4 && v != 7 && v != 8 {
		return cp, false
	}
	label, ok := str()
	if !ok || !need(16) {
		return cp, false
	}
	cp.label = label
	first, last := u32(), u32()
	count := u64()
	if first > last || count > maxMetaRows {
		return cp, false
	}
	cp.pairs, cp.pairsStart = int(count), p
	ft.meta = make(map[string]string, count)
	for i := uint64(0); i < count; i++ {
		k, ok1 := str()
		v, ok2 := str()
		if !ok1 || !ok2 {
			return cp, false
		}
		if _, dup := ft.meta[k]; !dup { // keys repeat per player; the first value is enough here
			ft.meta[k] = v
		}
	}
	var n int
	if cp.version == 4 {
		if !need(8) {
			return cp, false
		}
		c := u64()
		if c > maxFrameTimes {
			return cp, false
		}
		n = int(c)
	} else {
		if !need(12) {
			return cp, false
		}
		u64() // opaque
		n = int(u32())
	}
	if n == 0 || n > maxFrameTimes || !need(12*n) {
		return cp, false
	}
	ft.seconds = make([]float64, n)
	frames := make([]uint32, n)
	consecutive := true
	for i := 0; i < n; i++ {
		var s float64
		if cp.version == 4 {
			s = math.Float64frombits(u64())
			frames[i] = u32()
		} else {
			frames[i] = u32()
			s = math.Float64frombits(u64())
		}
		if math.IsNaN(s) || math.IsInf(s, 0) {
			return containerPrefix{}, false
		}
		ft.seconds[i] = s
		if i > 0 && frames[i] <= frames[i-1] {
			return containerPrefix{}, false // frames must increase
		}
		consecutive = consecutive && frames[i] == frames[0]+uint32(i)
	}
	ft.first = frames[0]
	if !consecutive {
		ft.frames = frames
	}
	cp.ft, cp.end = ft, p
	return cp, true
}

// at returns the seconds at frame tick, interpolating between table frames and false outside the table.
func (ft *frameTable) at(tick int) (float64, bool) {
	if len(ft.seconds) == 0 || tick < 0 {
		return 0, false
	}
	if ft.frames == nil {
		i := tick - int(ft.first)
		if i < 0 || i >= len(ft.seconds) {
			return 0, false
		}
		return ft.seconds[i], true
	}
	t := uint32(tick)
	k := sort.Search(len(ft.frames), func(i int) bool { return ft.frames[i] >= t })
	switch {
	case k < len(ft.frames) && ft.frames[k] == t:
		return ft.seconds[k], true
	case k == 0 || k == len(ft.frames):
		return 0, false
	}
	a, b := ft.frames[k-1], ft.frames[k]
	f := float64(t-a) / float64(b-a)
	return ft.seconds[k-1] + f*(ft.seconds[k]-ft.seconds[k-1]), true
}

// since returns the seconds from the table's first frame to tick, holding the first or last time for a
// tick outside the table.
func (ft *frameTable) since(tick int) float64 {
	if s, ok := ft.at(tick); ok {
		return s - ft.seconds[0]
	}
	first := int(ft.first)
	if ft.frames != nil {
		first = int(ft.frames[0])
	}
	if tick < first {
		return 0
	}
	return ft.seconds[len(ft.seconds)-1] - ft.seconds[0]
}

// TickSeconds returns the recording time in seconds at tick from the container's frame time table, and
// false when the replay has no table (single-stream files before V7, or a prefix that did not read)
// or tick lies outside it. Differences of TickSeconds are real time: during the action phase
// TickSeconds(tick) + the timer's seconds left stays constant to within a few hundredths of a second.
func (r *Reader) TickSeconds(tick int) (float64, bool) {
	return r.frames.at(tick)
}

// applyFrameTable keeps the frame time table and the metadata the string header reader stops before
// (endtime comes after teamscore1).
func (r *Reader) applyFrameTable(prefix []byte) {
	ft, ok := parseFrameTable(prefix)
	if !ok {
		return
	}
	r.frames = ft
	if v, ok := ft.meta["endtime"]; ok {
		if ms, err := strconv.ParseInt(v, 10, 64); err == nil && ms > 0 {
			t := time.UnixMilli(ms).UTC()
			r.Header.EndTime = &t
		}
	}
	ft.meta = nil
	r.frames.meta = nil
}
