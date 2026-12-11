package dissect

import (
	"encoding/binary"
	"math"
	"sort"

	"github.com/rs/zerolog/log"
)

// The events channel follows the entity channel. Each block body is column-oriented:
//
//	[u8 sections] then, for each set bit in the order 0x01 0x04 0x08 0x10 0x20 0x02 0x40 0x80,
//	[u32 count][count entries]
//	0x01 header [u32 class][u32 flags][u64 entity][u32 seq][u32][u64 instigator][u32]
//	0x04 [u32 seq][u32 property][u32]
//	0x08 [u32 seq][u32 property][f32]
//	0x10 [u32 seq][u32 property][4 × f32]
//	0x20 [u32 seq][u32 property][4 × f32 quaternion]
//	0x02 [u32 seq][3 bytes]
//	0x40 [u32 seq][u32 property][u32 n][n × (f32 x, y, z, w)] point lists such as paths
//	0x80 [u8 tag][u32 seq][payload: tag 1 = 29 bytes, 2 = 1, 3 = 36; tags 1 and 3 start with a property]
//
// Properties attach to the header with the same sequence number. See docs/FORMAT.md.

type channelEvent struct {
	tick       int
	class      uint32
	entity     uint64
	instigator uint64
	flags      uint32
	end        int           // tick of the 0x02 entry that ends the event (effects.go); 0 when not seen
	extra      uint64        // the header's u32 at 20 (high) and u32 at 32 (low)
	variants   [][]byte      // 0x80 entries: tag then payload
	points     int           // 0x40 point-list points
	pointList  []EffectPoint // the distinct 0x40 points with the tick each first appeared (effects.go)
	ints       map[uint32]uint32
	floats     map[uint32]float32
	vecs       map[uint32][4]float32
}

var eventSectionOrder = []byte{0x01, 0x04, 0x08, 0x10, 0x20, 0x02, 0x40, 0x80}
var eventSectionSize = map[byte]int{0x01: 36, 0x04: 12, 0x08: 12, 0x10: 24, 0x20: 24, 0x02: 7}
var eventVariantSize = map[byte]int{1: 29, 2: 1, 3: 36} // payload after [u8 tag][u32 seq]

// readEventChannel parses the events channel into events keyed by sequence number. Blocks that do not
// parse exactly (unknown variant tags) are skipped whole.
func (r *Reader) readEventChannel(blocks []tickBlock) []*channelEvent {
	last := lastIndex(r.b, movementMarker)
	if last < 0 {
		return nil
	}
	k := sort.Search(len(blocks), func(i int) bool { return blocks[i].start > last })
	byID := make(map[uint32]*channelEvent)
	var order []*channelEvent
	parsed, skipped := 0, 0
	started := false
	for ; k < len(blocks); k++ {
		b := blocks[k]
		body := r.b[b.start+12 : b.end]
		events, ok := parseEventBlock(body, b.tick, byID)
		if !ok {
			if started && k > 0 && b.start != blocks[k-1].end && b.start != blocks[k-1].end+2 {
				break // the next channel
			}
			skipped++
			continue
		}
		started = true
		parsed++
		order = append(order, events...)
	}
	log.Debug().Int("blocks", parsed).Int("skipped", skipped).Int("events", len(order)).Msg("events channel")
	return order
}

func parseEventBlock(body []byte, tick int, byID map[uint32]*channelEvent) ([]*channelEvent, bool) {
	if len(body) < 5 {
		return nil, false
	}
	mask := body[0]
	p := 1
	var created []*channelEvent
	get := func(seq uint32) *channelEvent {
		e := byID[seq]
		if e == nil {
			e = &channelEvent{tick: tick}
			byID[seq] = e
		}
		return e
	}
	type pending struct {
		bit   byte
		start int
		n     int
	}
	var sections []pending
	for _, bit := range eventSectionOrder {
		if mask&bit == 0 {
			continue
		}
		if p+4 > len(body) {
			return nil, false
		}
		n := int(binary.LittleEndian.Uint32(body[p:]))
		p += 4
		if n > 100000 {
			return nil, false
		}
		start := p
		if bit == 0x40 {
			for i := 0; i < n; i++ {
				if p+12 > len(body) {
					return nil, false
				}
				count := int(binary.LittleEndian.Uint32(body[p+8:]))
				if count > 10000 || p+12+16*count > len(body) {
					return nil, false
				}
				p += 12 + 16*count
			}
		} else if bit == 0x80 {
			for i := 0; i < n; i++ {
				if p >= len(body) {
					return nil, false
				}
				size, ok := eventVariantSize[body[p]]
				if !ok || p+5+size > len(body) {
					return nil, false
				}
				p += 5 + size
			}
		} else {
			p += n * eventSectionSize[bit]
			if p > len(body) {
				return nil, false
			}
		}
		sections = append(sections, pending{bit, start, n})
	}
	if p != len(body) {
		return nil, false
	}
	for _, s := range sections {
		if s.bit == 0x80 {
			// [u8 tag][u32 seq][payload]: kept raw for research (trace.go)
			for i, o := 0, s.start; i < s.n; i++ {
				size := eventVariantSize[body[o]]
				e := get(binary.LittleEndian.Uint32(body[o+1:]))
				e.variants = append(e.variants, append([]byte{body[o]}, body[o+5:o+5+size]...))
				o += 5 + size
			}
			continue
		}
		if s.bit == 0x40 {
			// [u32 seq][u32 property][u32 n][n × 4 f32]: a cloud's points (gas, fire, swarm); every
			// update sends all of them again (r6-rec-reverse format/effects.go)
			for i, o := 0, s.start; i < s.n; i++ {
				e := get(binary.LittleEndian.Uint32(body[o:]))
				n := int(binary.LittleEndian.Uint32(body[o+8:]))
				e.points += n
				for k := 0; k < n; k++ {
					q := o + 12 + 16*k
					p := Vec3{float32At(body, q), float32At(body, q+4), float32At(body, q+8)}
					if !isWorldCoordinate(p.X, p.Y, p.Z) {
						continue
					}
					seen := false
					for _, x := range e.pointList {
						if x.Position == p {
							seen = true
							break
						}
					}
					if !seen && len(e.pointList) < 512 {
						e.pointList = append(e.pointList, EffectPoint{Tick: tick, Position: p})
					}
				}
				o += 12 + 16*n
			}
			continue
		}
		size := eventSectionSize[s.bit]
		for i := 0; i < s.n; i++ {
			o := s.start + i*size
			switch s.bit {
			case 0x01:
				seq := binary.LittleEndian.Uint32(body[o+16:])
				e := get(seq)
				e.tick = tick
				e.class = binary.LittleEndian.Uint32(body[o:])
				e.entity = binary.LittleEndian.Uint64(body[o+8:])
				e.instigator = binary.LittleEndian.Uint64(body[o+24:])
				e.flags = binary.LittleEndian.Uint32(body[o+4:])
				e.extra = uint64(binary.LittleEndian.Uint32(body[o+20:]))<<32 | uint64(binary.LittleEndian.Uint32(body[o+32:]))
				created = append(created, e)
			case 0x04:
				e := get(binary.LittleEndian.Uint32(body[o:]))
				if e.ints == nil {
					e.ints = make(map[uint32]uint32)
				}
				e.ints[binary.LittleEndian.Uint32(body[o+4:])] = binary.LittleEndian.Uint32(body[o+8:])
			case 0x08:
				e := get(binary.LittleEndian.Uint32(body[o:]))
				if e.floats == nil {
					e.floats = make(map[uint32]float32)
				}
				e.floats[binary.LittleEndian.Uint32(body[o+4:])] = float32At(body, o+8)
			case 0x02:
				if e := byID[binary.LittleEndian.Uint32(body[o:])]; e != nil {
					e.end = tick
				}
			case 0x10, 0x20:
				e := get(binary.LittleEndian.Uint32(body[o:]))
				if e.vecs == nil {
					e.vecs = make(map[uint32][4]float32)
				}
				e.vecs[binary.LittleEndian.Uint32(body[o+4:])] = [4]float32{float32At(body, o+8), float32At(body, o+12), float32At(body, o+16), float32At(body, o+20)}
			}
		}
	}
	return created, true
}

const (
	propPosition    = 0x31B59556 // f32 x, y, z, flag
	propSize        = 0x4AB8E3F1 // radius first; some classes carry more radii
	propStrength    = 0x87174651
	propOrientation = 0x5EE5E952 // quaternion; its +Z axis is the surface normal
	propEffectSize  = 0x1F3800D2
)

// DestructionHit is one destruction input the game applies to a surface: where, how big, how strong,
// and the surface's normal. The game builds holes from these against the map's wall fracture data,
// which is not in the replay.
type DestructionHit struct {
	Tick     int        `json:"tick"`
	Phase    string     `json:"phase"`
	Clock    float64    `json:"clock"`
	Time     float64    `json:"time"`
	Class    string     `json:"class"`
	Position Vec3       `json:"position"`
	Normal   Vec3       `json:"normal"`
	Radius   float32    `json:"radius"`
	Size     [4]float32 `json:"size"`
	Strength float32    `json:"strength"`
	// Target names what was hit when it is not a wall or floor (destruction.go: character, shield, …).
	Target string `json:"target,omitempty"`
	// Surface: wall, floor (the top of a slab) or ceiling (its underside), from the normal (surface.go).
	Surface   string     `json:"surface,omitempty"`
	SurfaceBy string     `json:"surfaceBy,omitempty"`
	Source    *HitSource `json:"source,omitempty"`

	instigator uint64 // the header's instigator: the character hit (target character)
}

// SurfaceEffect is an effect event at a surface (debris, splinters, sparks). Its class depends on the
// surface material; docs/FORMAT.md lists the ones identified.
type SurfaceEffect struct {
	Tick     int     `json:"tick"`
	Phase    string  `json:"phase"`
	Class    string  `json:"class"`
	Position Vec3    `json:"position"`
	Normal   Vec3    `json:"normal"`
	Material string  `json:"material,omitempty"`
	Value    float32 `json:"value,omitempty"`
}

func (r *Reader) readDestruction(blocks []tickBlock, clock roundClock, lastTick int) {
	weaponTicks := make(map[int]map[int]bool) // tick -> players whose carried item has an event then
	events := r.readEventChannel(blocks)
	for _, e := range events {
		if playerIndex, ok := r.heldBy[e.entity]; ok {
			if weaponTicks[e.tick] == nil {
				weaponTicks[e.tick] = make(map[int]bool)
			}
			weaponTicks[e.tick][playerIndex] = true
		}
		pos, ok := e.vecs[propPosition]
		if !ok || e.tick > lastTick || !isWorldCoordinate(pos[0], pos[1], pos[2]) {
			continue
		}
		var normal Vec3
		if q, ok := e.vecs[propOrientation]; ok {
			normal = quatZ(q)
		}
		phase, timer, elapsed := clock.at(e.tick)
		if size, ok := e.vecs[propSize]; ok && size[0] > 0 {
			r.DestructionHits = append(r.DestructionHits, DestructionHit{
				Tick: e.tick, Phase: phase, Clock: timer, Time: elapsed, Class: hex32(e.class),
				Position: Vec3{pos[0], pos[1], pos[2]}, Normal: normal, Radius: size[0], Size: size,
				Strength: e.floats[propStrength], instigator: e.instigator, Surface: surfaceOfNormal(normal),
			})
			if h := &r.DestructionHits[len(r.DestructionHits)-1]; h.Surface != "" {
				h.SurfaceBy = "normal"
			}
			continue
		}
		if _, ok := e.vecs[propOrientation]; !ok {
			continue
		}
		r.SurfaceEffects = append(r.SurfaceEffects, SurfaceEffect{
			Tick: e.tick, Phase: phase, Class: hex32(e.class), Position: Vec3{pos[0], pos[1], pos[2]},
			Normal: normal, Material: effectMaterials[e.class], Value: e.floats[propEffectSize],
		})
	}
	sort.SliceStable(r.DestructionHits, func(a, b int) bool { return r.DestructionHits[a].Tick < r.DestructionHits[b].Tick })
	sort.SliceStable(r.SurfaceEffects, func(a, b int) bool { return r.SurfaceEffects[a].Tick < r.SurfaceEffects[b].Tick })
	r.guessImpacts(weaponTicks)
	r.readBlasts(events, clock, lastTick)
	log.Debug().Int("hits", len(r.DestructionHits)).Int("effects", len(r.SurfaceEffects)).Msg("destruction")
}

// effectMaterials names effect classes by the surfaces they occur on; see research/format/vfx_materials.py.
var effectMaterials = map[uint32]string{}

func quatZ(q [4]float32) Vec3 {
	x, y, z, w := float64(q[0]), float64(q[1]), float64(q[2]), float64(q[3])
	n := Vec3{float32(2 * (x*z + y*w)), float32(2 * (y*z - x*w)), float32(1 - 2*(x*x+y*y))}
	l := float32(math.Sqrt(float64(n.X*n.X + n.Y*n.Y + n.Z*n.Z)))
	if l > 0 {
		n = Vec3{n.X / l, n.Y / l, n.Z / l}
	}
	return n
}

func hex32(v uint32) string {
	const digits = "0123456789ABCDEF"
	b := make([]byte, 8)
	for i := 7; i >= 0; i-- {
		b[i] = digits[v&0xF]
		v >>= 4
	}
	return string(b)
}

func lastIndex(b, sep []byte) int {
	for i := len(b) - len(sep); i >= 0; i-- {
		if b[i] == sep[0] && binary.LittleEndian.Uint32(b[i:]) == binary.LittleEndian.Uint32(sep) {
			return i
		}
	}
	return -1
}
