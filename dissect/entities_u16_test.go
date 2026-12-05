package dissect

import (
	"bytes"
	"encoding/binary"
	"testing"
)

// After SorrowXXX/r6-rec-reverse (MIT, format/entities_u16_test.go).

// recordU16 builds one record in the pre-Y10 layout: [ref u64][size u16][archetype u32][body].
func recordU16(ref uint64, arch uint32, body []byte) []byte {
	b := binary.LittleEndian.AppendUint64(nil, ref)
	b = binary.LittleEndian.AppendUint16(b, uint16(4+len(body)))
	b = binary.LittleEndian.AppendUint32(b, arch)
	return append(b, body...)
}

// recordU32 builds one record in the current layout.
func recordU32(ref uint64, arch uint32, body []byte) []byte {
	b := binary.LittleEndian.AppendUint64(nil, ref)
	b = binary.LittleEndian.AppendUint32(b, uint32(4+len(body)))
	b = binary.LittleEndian.AppendUint32(b, arch)
	return append(b, body...)
}

func entryOf(recs ...[]byte) []byte {
	b := binary.LittleEndian.AppendUint16(nil, uint16(len(recs)))
	for _, r := range recs {
		b = append(b, r...)
	}
	return b
}

func TestEntityEntryRecords(t *testing.T) {
	narrow := entryOf(recordU16(0x1111, 0xFE857361, []byte{1, 2, 3, 4, 5, 6, 7, 8}), recordU16(0x2222, 0xFE857362, []byte{9, 10, 11, 12}))
	if n, ok := entityEntryRecords(narrow, true); !ok || n != 2 {
		t.Fatalf("u16 entry = %d, %v", n, ok)
	}
	wide := entryOf(recordU32(0x1111, 0xFE857361, []byte{1, 2, 3, 4, 5, 6, 7, 8}), recordU32(0x2222, 0xFE857362, []byte{9, 10, 11, 12}))
	if n, ok := entityEntryRecords(wide, false); !ok || n != 2 {
		t.Fatalf("u32 entry = %d, %v", n, ok)
	}
	// The layouts reject each other's entries.
	if _, ok := entityEntryRecords(narrow, false); ok {
		t.Fatal("u32 walker accepted a u16 entry")
	}
	if _, ok := entityEntryRecords(wide, true); ok {
		t.Fatal("u16 walker accepted a u32 entry")
	}
	if !narrowEntityEntry(narrow) || narrowEntityEntry(wide) {
		t.Fatal("narrowEntityEntry")
	}
	// Widening gives the u32 layout of the same records.
	if got := widenEntityEntry(nil, narrow); !bytes.Equal(got, wide) {
		t.Fatalf("widen = % x\nwant   % x", got, wide)
	}
	// A wrong count, a cut, a trailing byte and a foreign archetype are rejected.
	bad := append([]byte{}, narrow...)
	bad[0] = 3
	for _, p := range [][]byte{bad, narrow[:len(narrow)-1], append(append([]byte{}, narrow...), 0),
		entryOf(recordU16(1, 0x12345661, []byte{1, 2, 3, 4})), {0, 0}} {
		if _, ok := entityEntryRecords(p, true); ok {
			t.Fatalf("accepted % x", p)
		}
	}
}

// v8Body builds a V8 body: one prelude block, then one block with an EntityChannel and a Timeline channel.
func v8Body(prelude []byte, entity [][]byte) []byte {
	var w tlBuf
	w.u32(uint32(len(prelude)))
	w.u32(0)
	w.b = append(w.b, prelude...)
	w.u32(0)
	w.u32(9)
	w.u64(2)
	w.u32(EntityChannel)
	w.u64(1)
	w.u8(0)
	w.u64(uint64(len(entity)))
	for i, p := range entity {
		w.u32(uint32(5 + i))
		w.u64(uint64(len(p)))
		w.b = append(w.b, p...)
	}
	w.u32(TimelineChannel)
	w.u64(2)
	w.u8(0)
	w.u64(1)
	w.u32(9)
	w.u64(3)
	w.b = append(w.b, 0xAA, 0xBB, 0xCC)
	return w.b
}

func TestWidenEntityRecords(t *testing.T) {
	spawn := recordU16(0xF0000001, 0xFE857361, make([]byte, 60))
	move := recordU16(0xF0000001, 0xFE857360, []byte{0x80, 0x01, 1, 2, 3, 4})
	other := recordU16(0xF0000002, 0xFE857360, []byte{0x80, 0x01})
	b := v8Body(entryOf(spawn), [][]byte{entryOf(move, other), {0xDE, 0xAD}})
	r := &Reader{b: b, container: containerInfo{version: 8}, Header: Header{CodeVersion: Y9S1}}
	r.widenEntityRecords()
	if bytes.Equal(r.b, b) {
		t.Fatal("nothing widened")
	}
	ents := r.channel(EntityChannel)
	if len(ents) != 2 {
		t.Fatalf("entity entries = %+v", ents)
	}
	if n, ok := entityEntryRecords(r.b[ents[0].Off:ents[0].Off+ents[0].Len], false); !ok || n != 2 {
		t.Fatalf("widened entry = %d, %v", n, ok)
	}
	if !bytes.Equal(r.b[ents[1].Off:ents[1].Off+ents[1].Len], []byte{0xDE, 0xAD}) {
		t.Fatal("an entry that is not entity records changed")
	}
	if tl := r.channel(TimelineChannel); len(tl) != 1 || !bytes.Equal(r.b[tl[0].Off:tl[0].Off+3], []byte{0xAA, 0xBB, 0xCC}) {
		t.Fatalf("timeline after widening = %+v", tl)
	}
	// The body still frames, and the record scanners find the entity 12 bytes before the marker.
	if secs, ok := frameChannels(r.b); !ok || len(secs) != 2 {
		t.Fatalf("widened body does not frame: %v", ok)
	}
	i := indexFrom(r.b, movementMarker, 12)
	if i < 0 || binary.LittleEndian.Uint64(r.b[i-12:]) != 0xF0000001 || binary.LittleEndian.Uint32(r.b[i-4:]) != 10 {
		t.Fatalf("movement record at %d", i)
	}
	if k := indexFrom(r.b, spawnMarker, 12); k < 0 || binary.LittleEndian.Uint64(r.b[k-12:]) != 0xF0000001 {
		t.Fatal("prelude spawn not widened")
	}
	// From the first u32 build on nothing changes.
	r = &Reader{b: b, container: containerInfo{version: 8}, Header: Header{CodeVersion: firstU32EntityCode}}
	r.widenEntityRecords()
	if !bytes.Equal(r.b, b) {
		t.Fatal("a u32 build was rewritten")
	}
}
