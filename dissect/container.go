package dissect

import (
	"encoding/binary"
	"errors"
	"fmt"
	"strconv"

	"github.com/rs/zerolog/log"
)

// Single-stream containers (Dissect V4, Y6S1, and V7, Y8S1 to Y8S3) are one run of zstd frames whose
// decompressed data holds the container prefix (frametime.go) followed by the stream tables, not the
// prelude + blocks body of V8 files (channels.go):
//
//	[u32 n] n x 20-byte aux rows
//	V7 only: [u32 n] n x 24-byte history rows, [u32 n] n x ([u32 size][u32 id][size bytes])
//	[u32 n] n x registry rows [u64 key][u32][u32 kind][u32 first][u32 last][u8 flag][u32 id]
//	[u32 n] n x openings ([u32 size][u32 id][size bytes]), each [u64 len][len bytes]
//	[u64 n] n x ([u32 block key][u32 id])
//	[u32 n] n x ([u32 size][u32 id][size bytes]), each a block:
//	  [u32 first tick][u32 last tick][u64 stream count] count x
//	  ([u32 id][u32 hash][u64 key][u8 flag][u64 entry count] entries [u32 tick][u64 len][len bytes])
//
// A block holds one stream per (channel, key), so a channel can have several streams in a block. V4 has
// no history rows, and its entities are not one EntityChannel: each entity is its own stream of kind
// entityStreamV4, whose opening is the spawn record. The layout was found by Zaesho and nezumi0627 in
// SorrowXXX/r6-rec-reverse (MIT; rec/container.go: parseV7Container, parseV4Container, readStreamTables,
// parseBlockPayload, #17); it is reimplemented here. See docs/format/overview.md#single-stream-containers.

// entityStreamV4 is the stream kind of V4 entity streams (its channel name is not known).
const entityStreamV4 uint32 = 0x97324344

const (
	maxContainerRows = 1 << 20
	maxBlockEntries  = 4 << 20
)

// errContainer wraps every container parse failure, so callers can tell it from other errors.
var errContainer = errors.New("dissect: container did not parse")

func containerErr(format string, a ...any) error {
	return fmt.Errorf("%w: %s", errContainer, fmt.Sprintf(format, a...))
}

// streamOpening is an opening (baseline) payload of a single-stream container: b[Off:Off+Len].
type streamOpening struct {
	Hash     uint32 // the registry row's channel hash, 0 when no row names it
	Key      uint64
	Off, Len int
}

// singleStream is a parsed single-stream container.
type singleStream struct {
	prefix   containerPrefix
	openings []streamOpening
	sections []channelSection
}

// parseSingleStream reads the stream tables of a V4 or V7 single-stream container in b (the
// decompressed data, starting with "dissect\0"). Offsets in the result index b.
func parseSingleStream(b []byte) (ss singleStream, err error) {
	cp, ok := parseContainerPrefix(b)
	if !ok {
		return ss, containerErr("the prefix or frame time table does not read")
	}
	if cp.version != 4 && cp.version != 7 {
		return ss, containerErr("version %d is not a single-stream container", cp.version)
	}
	ss.prefix = cp
	p := cp.end
	n := len(b)
	bad := false
	u32 := func() int {
		if bad || p+4 > n {
			bad = true
			return 0
		}
		p += 4
		return int(binary.LittleEndian.Uint32(b[p-4:]))
	}
	u64 := func() uint64 {
		if bad || p+8 > n {
			bad = true
			return 0
		}
		p += 8
		return binary.LittleEndian.Uint64(b[p-8:])
	}
	skip := func(k int) {
		if bad || k < 0 || p+k > n {
			bad = true
			return
		}
		p += k
	}
	count := func(what string, rowSize int) (int, error) {
		c := u32()
		if bad || c > maxContainerRows || c*rowSize > n-p {
			return 0, containerErr("%s count at %d does not fit", what, p-4)
		}
		return c, nil
	}
	// sized reads [u32 size][u32 id] and returns the start of the size bytes.
	sized := func() (start, size, id int) {
		size = u32()
		id = u32()
		start = p
		skip(size)
		return
	}
	c, err := count("aux", 20)
	if err != nil {
		return ss, err
	}
	skip(20 * c)
	if cp.version == 7 {
		if c, err = count("history", 24); err != nil {
			return ss, err
		}
		skip(24 * c)
		if c, err = count("history payload", 8); err != nil {
			return ss, err
		}
		for i := 0; i < c && !bad; i++ {
			sized()
		}
		if bad {
			return ss, containerErr("history payloads run past the end")
		}
	}
	if c, err = count("registry", 29); err != nil {
		return ss, err
	}
	type regRow struct {
		hash uint32
		key  uint64
	}
	rows := make(map[int]regRow, c)
	for i := 0; i < c; i++ {
		key := u64()
		u32()
		hash := uint32(u32())
		u32()
		u32()
		skip(1)
		rows[u32()] = regRow{hash, key}
	}
	if c, err = count("opening", 8); err != nil {
		return ss, err
	}
	for i := 0; i < c && !bad; i++ {
		start, size, id := sized()
		if bad {
			break
		}
		o := streamOpening{Off: start, Len: size}
		if size >= 8 && binary.LittleEndian.Uint64(b[start:]) == uint64(size-8) {
			o.Off, o.Len = start+8, size-8 // the [u64 len] wrapper
		}
		if row, ok := rows[id]; ok {
			o.Hash, o.Key = row.hash, row.key
		}
		ss.openings = append(ss.openings, o)
	}
	if bad {
		return ss, containerErr("openings run past the end")
	}
	blocks := u64()
	if bad || blocks > maxContainerRows || int(blocks)*8 > n-p {
		return ss, containerErr("block table at %d does not fit", p-8)
	}
	skip(8 * int(blocks))
	if c, err = count("block payload", 8); err != nil {
		return ss, err
	}
	entries := 0
	for i := 0; i < c; i++ {
		start, size, _ := sized()
		if bad {
			return ss, containerErr("block payload %d runs past the end", i)
		}
		secs, err := walkStreamBlock(b, start, start+size, &entries)
		if err != nil {
			return ss, containerErr("block payload %d at %d: %v", i, start, err)
		}
		ss.sections = append(ss.sections, secs...)
	}
	if p != n {
		return ss, containerErr("%d bytes after the block payloads", n-p)
	}
	return ss, nil
}

// walkStreamBlock reads one block payload of a single-stream container in b[p:end].
func walkStreamBlock(b []byte, p, end int, entries *int) ([]channelSection, error) {
	u32 := func(i int) uint32 { return binary.LittleEndian.Uint32(b[i:]) }
	u64 := func(i int) uint64 { return binary.LittleEndian.Uint64(b[i:]) }
	if p+16 > end || u32(p) > u32(p+4) {
		return nil, errors.New("bad block head")
	}
	streams := u64(p + 8)
	p += 16
	if streams > uint64((end-p)/25) {
		return nil, errors.New("stream count does not fit")
	}
	var secs []channelSection
	for s := uint64(0); s < streams; s++ {
		if p+25 > end {
			return nil, errors.New("stream head runs past the block")
		}
		sec := channelSection{Hash: u32(p + 4), Off: p}
		cnt := u64(p + 17)
		q := p + 25
		if cnt > uint64((end-q)/12) || *entries+int(cnt) > maxBlockEntries {
			return nil, errors.New("entry count does not fit")
		}
		*entries += int(cnt)
		for i := uint64(0); i < cnt; i++ {
			if q+12 > end {
				return nil, errors.New("entry runs past the block")
			}
			l := u64(q + 4)
			if l > uint64(end-q-12) {
				return nil, errors.New("entry runs past the block")
			}
			sec.Entries = append(sec.Entries, ChannelEntry{Tick: int(u32(q)), Off: q + 12, Len: int(l)})
			q += 12 + int(l)
		}
		sec.End = q
		secs = append(secs, sec)
		p = q
	}
	if p != end {
		return nil, fmt.Errorf("%d bytes after the streams", end-p)
	}
	return secs, nil
}

// applySingleStream reads the stream tables of a single-stream container (V4 or V7) in the decompressed
// data and gives its streams to the channel reader. A container that does not parse is reported on
// ContainerErr and the replay reads as before (header, kill feed and scoreboard by pattern).
func (r *Reader) applySingleStream(b []byte) {
	if r.container.version != 4 && r.container.version != 7 {
		return
	}
	ss, err := parseSingleStream(b)
	if err != nil {
		r.setContainerErr(err)
		return
	}
	r.channels, r.channelsFramed = ss.sections, true
	r.openings = ss.openings
	log.Debug().Uint32("container", ss.prefix.version).Int("streams", len(ss.sections)).
		Int("openings", len(ss.openings)).Msg("single-stream container")
}

// setContainerErr records the first container parse failure and logs it.
func (r *Reader) setContainerErr(err error) {
	if r.ContainerErr != nil {
		return
	}
	r.ContainerErr = err
	log.Warn().Err(err).Str("season", r.Header.GameVersion).Int("code", r.Header.CodeVersion).
		Msg("container did not parse: reading without its channels")
}

// containerInfo is the part of the container prefix the header reader needs.
type containerInfo struct {
	version    uint32 // 4, 7 or 8; 0 when the prefix did not read
	label      string
	pairs      int // number of metadata pairs
	pairsStart int // offset of the first pair
}

// readContainerInfo reads the container prefix at the start of b (the raw file for V8, the decompressed
// data for V4 and V7).
func (r *Reader) readContainerInfo(b []byte) {
	cp, ok := parseContainerPrefix(b)
	if !ok {
		if len(b) >= 12 && string(b[:8]) == "dissect\x00" {
			v := binary.LittleEndian.Uint32(b[8:])
			err := containerErr("container version %d: the prefix or frame time table does not read", v)
			if v != 4 && v != 7 && v != 8 {
				// An older container generation: the header still reads by pattern.
				r.ContainerErr = err
				log.Debug().Err(err).Send()
				return
			}
			r.setContainerErr(err)
		}
		return
	}
	r.container = containerInfo{version: cp.version, label: cp.label, pairs: cp.pairs, pairsStart: cp.pairsStart}
}

// v4HeaderProps maps the V4 (Y6S1) metadata onto the keys the header reader expects: the label is the
// game version, the version pair holds the code, and there are no team scores.
func v4HeaderProps(props map[string]string, label string) {
	if _, ok := props["code"]; !ok {
		if _, err := strconv.Atoi(props["version"]); err == nil {
			props["code"] = props["version"]
			props["version"] = label
		}
	}
	for _, k := range []string{"teamscore0", "teamscore1"} {
		if _, ok := props[k]; !ok {
			props[k] = "0"
		}
	}
}
