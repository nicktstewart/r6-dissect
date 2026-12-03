package dissect

import (
	"encoding/binary"
	"testing"
)

func TestFrameChannels(t *testing.T) {
	le := binary.LittleEndian
	var b []byte
	put32 := func(v uint32) { b = le.AppendUint32(b, v) }
	// prelude: one block of 3 bytes
	put32(3)
	put32(0)
	b = append(b, 1, 2, 3)
	put32(0)
	put32(2)
	put32(1)
	put32(0)
	// channel with two entries
	put32(TimelineChannel)
	put32(7)
	put32(9)
	b = append(b, 0)
	put32(2)
	put32(0)
	for i, payload := range [][]byte{{0xAA}, {0xBB, 0xCC}} {
		put32(uint32(100 + i))
		put32(uint32(len(payload)))
		put32(0)
		b = append(b, payload...)
	}
	secs, ok := frameChannels(b)
	if !ok || len(secs) != 1 || secs[0].Hash != TimelineChannel || len(secs[0].Entries) != 2 {
		t.Fatalf("frameChannels = %+v, %v", secs, ok)
	}
	e := secs[0].Entries[1]
	if e.Tick != 101 || e.Len != 2 || b[e.Off] != 0xBB {
		t.Fatalf("entry = %+v", e)
	}
	if _, ok := frameChannels(b[:len(b)-1]); ok {
		t.Fatal("a cut body must not frame")
	}
}
