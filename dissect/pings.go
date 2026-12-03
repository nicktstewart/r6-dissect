package dissect

import (
	"encoding/binary"
	"math"
)

// The marker channel (MarkerChannel) carries the tactical pings players place. Each entry is
//
//	[u16 n][n × ping (55 or 112 bytes)][u16 m][m × 42 bytes]
//
// and a ping, from its position field (byte 0 of a 55-byte ping, byte 48 of a 112-byte one):
//
//	+0  f32 x, y, z, then f32 1
//	+16 u64 owner
//	+32 u32 flag
//	+36 u32 channel
//	+48 u32 kind
//	+52 u8  cleared
//
// The framing and field positions are from SorrowXXX/r6-rec-reverse#2 (MIT, format/channels.go,
// DecodeMarkerChannel), reimplemented here. See docs/format/pings.md.

type markerPing struct {
	pos     Vec3
	owner   uint64
	flag    uint32
	channel uint32
	kind    uint32
	cleared bool
}

// decodeMarkers decodes one marker channel payload. ok is false when the payload does not frame
// exactly with either ping size.
func decodeMarkers(b []byte) (pings []markerPing, ok bool) {
	if len(b) < 4 {
		return nil, false
	}
	le := binary.LittleEndian
	n := int(le.Uint16(b))
	for _, layout := range [2][2]int{{55, 0}, {112, 48}} {
		size, posAt := layout[0], layout[1]
		o2 := 2 + n*size
		if o2+2 > len(b) || len(b)-(o2+2) != int(le.Uint16(b[o2:]))*42 {
			continue
		}
		for k := 0; k < n; k++ {
			p := 2 + k*size + posAt
			x, y, z := float32At(b, p), float32At(b, p+4), float32At(b, p+8)
			if !finiteWithin(x, y, z, 10000) {
				continue
			}
			pings = append(pings, markerPing{
				pos:     Vec3{x, y, z},
				owner:   le.Uint64(b[p+16:]),
				flag:    le.Uint32(b[p+32:]),
				channel: le.Uint32(b[p+36:]),
				kind:    le.Uint32(b[p+48:]),
				cleared: b[p+52] == 1,
			})
		}
		return pings, true
	}
	return nil, false
}

// finiteWithin reports whether x, y and z are finite and within ±limit.
func finiteWithin(x, y, z, limit float32) bool {
	for _, v := range [3]float32{x, y, z} {
		f := float64(v)
		if math.IsNaN(f) || math.IsInf(f, 0) || math.Abs(f) > float64(limit) {
			return false
		}
	}
	return true
}

// Ping kinds. The marker channel's kind codes, checked on 141 Y11S4 rounds (docs/format/pings.md):
// 3 a ping on a spot (yellow), 1 a ping on an object or player (smart: a median 0.22 m from the nearest
// gadget, drone or player, against 1.7 m for code 3), 6 an enemy spotted (red: the marker sits on that
// player's character, a median 0.02 m from it). Code 2 is rare and not identified.
var pingKinds = map[uint32]string{1: "smart", 3: "yellow", 6: "spotted"}

// Ping is a tactical marker from the marker channel.
type Ping struct {
	EntityTime
	Kind     string `json:"kind,omitempty"` // yellow, smart or spotted (pingKinds); empty for unidentified codes
	KindCode int    `json:"kindCode"`
	Position *Vec3  `json:"position,omitempty"` // absent on a spotted marker's removal
	// Player placed a yellow or smart ping: the record carries that player's ID, also when they ping from
	// a drone or camera, or while dead.
	Player string `json:"player,omitempty"`
	// Target is the player a spotted marker sits on (the record names that player's character, not the
	// spotter).
	Target string `json:"target,omitempty"`
	// Cleared marks the removal of a spotted marker: at the target's death (a median 0 ticks after it).
	Cleared bool `json:"cleared,omitempty"`
}

// readPings decodes the marker channel. bodies maps character entities to header player indexes.
func (r *Reader) readPings(clock roundClock, bodies map[uint64]int) {
	ids := make(map[uint64]int, len(r.Header.Players))
	for i, p := range r.Header.Players {
		if p.ID != 0 {
			ids[p.ID] = i
		}
	}
	shells := make(map[uint64]string) // Skopos's shells carry her spotted markers
	for _, e := range r.Entities {
		if e.Kind == 482 && e.Owner != "" {
			shells[e.Entity] = e.Owner
		}
	}
	for _, e := range r.channel(MarkerChannel) {
		pings, ok := decodeMarkers(r.b[e.Off : e.Off+e.Len])
		if !ok {
			continue
		}
		for _, m := range pings {
			p := Ping{EntityTime: clock.time(e.Tick), Kind: pingKinds[m.kind], KindCode: int(m.kind), Cleared: m.cleared}
			if m.pos != (Vec3{}) {
				pos := m.pos
				p.Position = &pos
			}
			if i, ok := ids[m.owner]; ok {
				p.Player = r.Header.Players[i].Username
			} else if i, ok := bodies[m.owner]; ok {
				p.Target = r.Header.Players[i].Username
			} else if u, ok := shells[m.owner]; ok {
				p.Target = u
			}
			r.Pings = append(r.Pings, p)
		}
	}
}
