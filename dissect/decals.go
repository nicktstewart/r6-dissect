package dissect

import (
	"encoding/binary"
	"math"
)

// The decal channel (DecalChannel) lists the decals the game paints on surfaces. Each entry is
//
//	[u32 n][n × 82-byte decal] then optionally [u32 m][m zone records: tag 1 → 29 bytes, tag 0 → 13 bytes]
//
// and a decal
//
//	+0  u64 surface
//	+8  u32 (a hash; differs between decals of one type)
//	+12 u32 type
//	+16 f32 × 4 (1, 1, 1, 1 for bullet holes; sizes for other types, not decoded)
//	+32 f32 x, y, z
//	+44 f32 normal x, y, z (bullet holes: the matching destruction hit's normal exactly)
//	+56 26 bytes, not decoded
//
// The framing and field positions are from SorrowXXX/r6-rec-reverse#2 (MIT, format/channels.go,
// DecodeDecalChannel), reimplemented here. See docs/format/decals.md.

type decalRecord struct {
	surface uint64
	typ     uint32
	pos     Vec3
	normal  Vec3
	raw     []byte // the 82 bytes
}

// decodeDecals decodes one decal channel payload. ok is false when it does not frame exactly.
func decodeDecals(b []byte) (decals []decalRecord, ok bool) {
	if len(b) < 4 {
		return nil, false
	}
	le := binary.LittleEndian
	n := int(le.Uint32(b))
	if n < 0 || n > 4096 || 4+n*82 > len(b) {
		return nil, false
	}
	for i := 0; i < n; i++ {
		p := 4 + i*82
		x, y, z := float32At(b, p+32), float32At(b, p+36), float32At(b, p+40)
		if !finiteWithin(x, y, z, 10000) {
			continue
		}
		nrm := Vec3{float32At(b, p+44), float32At(b, p+48), float32At(b, p+52)}
		decals = append(decals, decalRecord{surface: le.Uint64(b[p:]), typ: le.Uint32(b[p+12:]), pos: Vec3{x, y, z}, normal: nrm, raw: b[p : p+82]})
	}
	p := 4 + n*82
	if p < len(b) {
		if p+4 > len(b) {
			return nil, false
		}
		m := int(le.Uint32(b[p:]))
		p += 4
		if m < 0 || m > 32 {
			return nil, false
		}
		for i := 0; i < m; i++ {
			if p >= len(b) {
				return nil, false
			}
			switch b[p] {
			case 1:
				p += 29
			case 0:
				p += 13
			default:
				return nil, false
			}
		}
	}
	return decals, p == len(b)
}

// Decal types, checked on 141 Y11S4 rounds against the parser's own events (docs/format/decals.md):
// 2 a bullet hole (91 % lie within 0.3 m of a destruction hit 60 ticks around, a median 0 m off),
// 3 blood spatter (90 % come within 0.5 s of a player losing health, 73 % within 4 m of that player),
// 6 a blood trail (93 % within 1 m of a downed player while downed, a median 0.12 m). Others (58, 5C,
// 5D) are not identified.
var decalTypes = map[uint32]string{2: "bullet", 3: "blood", 6: "bloodTrail"}

// Decal is a mark painted on a surface.
type Decal struct {
	EntityTime
	Type     string `json:"type,omitempty"` // bullet, blood or bloodTrail (decalTypes); empty for unidentified codes
	TypeCode int    `json:"typeCode"`
	Position Vec3   `json:"position"`
	Normal   *Vec3  `json:"normal,omitempty"`  // the surface normal (absent when not a unit vector)
	Surface  string `json:"surface,omitempty"` // wall, floor or ceiling, from the normal
	// Object is what the decal is painted on: a static map object (IDs above 32 bits) or an entity.
	Object uint64 `json:"object,omitempty"`
	// Player is set when the object is a player's character (bullet holes on players).
	Player string `json:"player,omitempty"`
}

// readDecals decodes the decal channel. bodies maps character entities to header player indexes.
// Records sent again unchanged are listed once.
func (r *Reader) readDecals(clock roundClock, bodies map[uint64]int) {
	seen := make(map[string]bool)
	for _, e := range r.channel(DecalChannel) {
		decals, ok := decodeDecals(r.b[e.Off : e.Off+e.Len])
		if !ok {
			continue
		}
		for _, d := range decals {
			if seen[string(d.raw)] {
				continue
			}
			seen[string(d.raw)] = true
			out := Decal{EntityTime: clock.time(e.Tick), Type: decalTypes[d.typ], TypeCode: int(d.typ), Position: d.pos, Object: d.surface}
			n := d.normal
			if l := math.Sqrt(float64(n.X*n.X + n.Y*n.Y + n.Z*n.Z)); l > 0.98 && l < 1.02 {
				out.Normal = &n
				out.Surface = surfaceOfNormal(n)
			}
			if i, ok := bodies[d.surface]; ok {
				out.Player = r.Header.Players[i].Username
			}
			r.Decals = append(r.Decals, out)
		}
	}
}
