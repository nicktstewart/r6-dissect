package dissect

import (
	"encoding/binary"
	"sort"

	"github.com/rs/zerolog/log"
)

// Entity records before Y10 have a narrower header. An EntityChannel entry (and an entity opening) is
//
//	[u16 n] n x record
//	record, Y10S3 on: [u64 entity][u32 size][u32 archetype][size-4 bytes]
//	record, before:   [u64 entity][u16 size][u32 archetype][size-4 bytes]
//
// where the archetype is FE8573xx (60 update, 61 spawn, 63 remove). The u16 layout was measured by
// nezumi0627 on the public r6-dissect test replays (Y8S1, Y8S2 and Y9S1: every non-empty entry, 993,623
// records, frames exactly as u16 and none as u32) and u32 from code 9319182 (Y10S3) on; the switch inside
// (8211379, 9319182) is not measured, so an entry there takes the layout that reads it exactly. From
// SorrowXXX/r6-rec-reverse#13 (MIT, format/entities_u16.go), reimplemented here.
//
// The decoders that scan for records (movement, entities and the others that run with them) expect the
// u32 header, so for older builds widenEntityRecords rewrites every entry that frames exactly as u16 into
// the u32 layout before they run. See docs/format/entities.md#before-y10.

// firstU32EntityCode is the first build measured with the u32 record header.
const firstU32EntityCode = 9319182

const entityArchetype = 0xFE857300

// entityEntryRecords frames one entry payload exactly with a u16 (narrow) or u32 size field and returns
// its record count; ok is false unless the n records read to the payload's last byte.
func entityEntryRecords(p []byte, narrow bool) (n int, ok bool) {
	if len(p) < 2 {
		return 0, false
	}
	hdr := 12
	if narrow {
		hdr = 10
	}
	want := int(binary.LittleEndian.Uint16(p))
	q := 2
	for q+hdr+4 <= len(p) {
		var size int
		var arch uint32
		if narrow {
			size = int(binary.LittleEndian.Uint16(p[q+8:]))
			arch = binary.LittleEndian.Uint32(p[q+10:])
		} else {
			size = int(binary.LittleEndian.Uint32(p[q+8:]))
			arch = binary.LittleEndian.Uint32(p[q+12:])
		}
		if arch&0xFFFFFF00 != entityArchetype || size < 4 || size > len(p)-q-hdr {
			return 0, false
		}
		n++
		q += hdr + size
	}
	return n, q == len(p) && n == want && n > 0
}

// narrowEntityEntry reports whether an entry payload is in the u16 layout: it frames exactly as u16 and
// not as u32 (the two layouts reject each other's entries).
func narrowEntityEntry(p []byte) bool {
	if _, ok := entityEntryRecords(p, true); !ok {
		return false
	}
	_, wide := entityEntryRecords(p, false)
	return !wide
}

// widenEntityEntry rewrites a u16-layout payload (checked by narrowEntityEntry) with u32 size fields.
func widenEntityEntry(dst, p []byte) []byte {
	dst = append(dst, p[:2]...)
	for q := 2; q < len(p); {
		size := int(binary.LittleEndian.Uint16(p[q+8:]))
		dst = append(dst, p[q:q+8]...)
		dst = binary.LittleEndian.AppendUint32(dst, uint32(size))
		dst = append(dst, p[q+10:q+10+size]...)
		q += 10 + size
	}
	return dst
}

// preludeBlocks returns the payloads of the prelude blocks [u32 len][u32 0][len bytes] of a V8 body
// (channels.go: frameChannels walks the same blocks).
func preludeBlocks(b []byte) []ChannelEntry {
	var out []ChannelEntry
	p := 0
	for x := 1; x <= 64; x++ {
		if p+8 > len(b) || binary.LittleEndian.Uint32(b[p+4:]) != 0 {
			return nil
		}
		l := int(binary.LittleEndian.Uint32(b[p:]))
		if l < 0 || p+8+l > len(b) {
			return nil
		}
		out = append(out, ChannelEntry{Off: p + 8, Len: l})
		p += 8 + l
		if _, ok := walkBlocks(b, p); ok {
			return out
		}
	}
	return nil
}

// widenEntityRecords rewrites the u16-layout entity records of a build before firstU32EntityCode into
// the u32 layout: EntityChannel entries, prelude blocks (V8) and openings (V4, V7). Each rewritten
// payload's u64 length field (the 8 bytes before it) is updated and the channel offsets follow, so the
// record scanners and the channel reader see a modern body. It replaces r.b; run it after the pattern
// listeners (which read the original body). It reports whether anything was rewritten. It reports whether anything was rewritten.
func (r *Reader) widenEntityRecords() bool {
	if r.Header.CodeVersion >= firstU32EntityCode {
		return false
	}
	r.channel(EntityChannel) // frame the body
	var regions []ChannelEntry
	add := func(e ChannelEntry) {
		if e.Off >= 8 && e.Off+e.Len <= len(r.b) && narrowEntityEntry(r.b[e.Off:e.Off+e.Len]) {
			regions = append(regions, e)
		}
	}
	if r.container.version == 8 {
		for _, e := range preludeBlocks(r.b) {
			add(e)
		}
	}
	for _, o := range r.openings {
		add(ChannelEntry{Off: o.Off, Len: o.Len})
	}
	for _, s := range r.channels {
		if s.Hash == EntityChannel {
			for _, e := range s.Entries {
				add(e)
			}
		}
	}
	if len(regions) == 0 {
		return false
	}
	sort.Slice(regions, func(i, j int) bool { return regions[i].Off < regions[j].Off })
	kept := regions[:0]
	for _, e := range regions {
		if len(kept) == 0 || e.Off >= kept[len(kept)-1].Off+kept[len(kept)-1].Len {
			kept = append(kept, e)
		}
	}
	regions = kept
	out := make([]byte, 0, len(r.b)+len(r.b)/16)
	starts := make([]int, len(regions)) // old offsets of the rewritten payloads
	shift := make([]int, len(regions))  // bytes added before each (and by it, at index+1)
	newLen := make([]int, len(regions))
	prev := 0
	records := 0
	for k, e := range regions {
		out = append(out, r.b[prev:e.Off]...)
		n, _ := entityEntryRecords(r.b[e.Off:e.Off+e.Len], true)
		records += n
		start := len(out)
		out = widenEntityEntry(out, r.b[e.Off:e.Off+e.Len])
		newLen[k] = len(out) - start
		binary.LittleEndian.PutUint64(out[start-8:], uint64(newLen[k]))
		starts[k] = e.Off
		shift[k] = start - e.Off
		prev = e.Off + e.Len
	}
	out = append(out, r.b[prev:]...)
	// remap moves an old offset outside the rewritten payloads (or at the start of one) to the new body.
	remap := func(o int) int {
		k := sort.SearchInts(starts, o+1) - 1 // last payload starting at or before o
		if k < 0 {
			return o
		}
		if o == starts[k] {
			return o + shift[k]
		}
		return o + shift[k] + newLen[k] - regions[k].Len
	}
	for i := range r.channels {
		s := &r.channels[i]
		s.Off, s.End = remap(s.Off), remap(s.End)
		for j := range s.Entries {
			e := &s.Entries[j]
			k := sort.SearchInts(starts, e.Off)
			if k < len(starts) && starts[k] == e.Off && e.Len == regions[k].Len {
				e.Len = newLen[k]
			}
			e.Off = remap(e.Off)
		}
	}
	for i := range r.openings {
		o := &r.openings[i]
		k := sort.SearchInts(starts, o.Off)
		if k < len(starts) && starts[k] == o.Off && o.Len == regions[k].Len {
			o.Len = newLen[k]
		}
		o.Off = remap(o.Off)
	}
	log.Debug().Int("payloads", len(regions)).Int("records", records).Msg("widened u16 entity records")
	r.b = out
	return true
}
