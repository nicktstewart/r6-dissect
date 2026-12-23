package dissect

import (
	"reflect"
	"testing"
)

// A body stands still from tick 10, turns once at 40 after holding its view, turns on at 48, and moves again at 80.
func TestLookTrack(t *testing.T) {
	a, b, c, d := [2]float32{10, 0}, [2]float32{20, 1}, [2]float32{30, 2}, [2]float32{40, 3}
	l := &lookTrack{aim: a, seen: 10, sent: 10}
	l.update(18, a, false)
	l.update(32, a, false) // still the same view: listed only once it changes
	l.update(40, b, false)
	l.update(48, c, false) // the last view was just listed: nothing between
	l.update(72, c, false)
	l.update(80, d, true) // moving again: the sample has the new view, the list where the old one ended
	l.update(60, a, false) // out of order
	want := []lookAt{{32, a}, {40, b}, {48, c}, {72, c}}
	if !reflect.DeepEqual(l.at, want) {
		t.Errorf("got %v, want %v", l.at, want)
	}
}
