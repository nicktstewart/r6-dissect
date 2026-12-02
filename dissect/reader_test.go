package dissect

import (
	"errors"
	"io"
	"testing"
)

func TestSeekFirstPicksNearestPattern(t *testing.T) {
	r := &Reader{b: []byte{0, 0xAA, 0xBB, 0, 0xCC, 0xDD, 0xEE}}
	if err := r.SeekFirst([]byte{0xCC, 0xDD}, []byte{0xAA, 0xBB}); err != nil {
		t.Fatal(err)
	}
	if r.offset != 3 {
		t.Fatalf("offset = %d, want 3 (after the nearer pattern)", r.offset)
	}
	if err := r.SeekFirst([]byte{0xCC, 0xDD}, []byte{0xAA, 0xBB}); err != nil {
		t.Fatal(err)
	}
	if r.offset != 6 {
		t.Fatalf("offset = %d, want 6", r.offset)
	}
	if err := r.SeekFirst([]byte{0xAA}); !errors.Is(err, io.EOF) {
		t.Fatalf("err = %v, want io.EOF", err)
	}
}
