package dissect

import (
	"encoding/binary"
	"math"
	"sort"
	"strconv"

	"github.com/rs/zerolog/log"
)

// The game's own record of what it cut out of walls, barricades and reinforcements ("RealBlast"). A
// destructible object's update in the entity channel carries
//
//	[u32 0xFE857360][...][u32 groups] groups × (op 0xFE: the object collapsed |
//	    [u8 op][104 bytes, 105 from Y11S4: … u64 source at +49, 3×3 cut rotation at +65, u32 0xFFFFFFFF]
//	    [u32 n] n × [f32 x, y, z][f32 flag 0|1][f32 dx, dy, dz][u32 0][u32 type][f32 scale])
//
// with the cut positions and directions local to the object. Unlike the destruction hits (holes.go) these
// are the cuts the game applies when it plays the replay, so explosives, Sledge's hammer and charges are in
// them too. The layout, the group header sizes and the transforms are from SorrowXXX/r6-rec-reverse (MIT;
// H-402, H-441; format/entity.go DecodeRealBlast and DecodeSpawnHeader, cmd/recexport/world.go),
// reimplemented here. See docs/format/destruction.md#cuts.

const (
	staticSpawnArchetype uint32 = 0xFE857362 // fixed parts of the map: wall panels, floors
	cutMaxPerGroup              = 1024
)

var staticSpawnMarker = []byte{0x62, 0x73, 0x85, 0xFE}

// Cut is one cut the game made in an object.
type Cut struct {
	Time      EntityTime `json:"time"`
	Object    uint64     `json:"object"` // the entity cut: a map panel, a barricade or a reinforcement
	On        string     `json:"on"`     // "map", or the object's type
	Position  Vec3       `json:"position"`
	Direction Vec3       `json:"direction"`
	// Source is the content ID (decimal) of the game's destruction input that made the cut: a bullet, a pellet, a
	// grenade, a charge. Its size and strength are in the game's files (r6-maps writes them into its levels).
	Source   string      `json:"source"`
	Scale    float32     `json:"scale"`
	Type     uint32      `json:"type"`
	Flag     bool        `json:"flag,omitempty"`
	// Rotation is the input's frame in the replay's frame, when it is not the identity: its rows are the input's
	// x, y and z axes. A box input's half sizes and offset are along these axes.
	Rotation *[9]float32 `json:"rotation,omitempty"`
	local    [3]float32
}

// CutObject is an object the game cut, with its frame.
type CutObject struct {
	Object    uint64      `json:"object"`
	On        string      `json:"on"`
	Position  Vec3        `json:"position"`
	Rotation  [4]float32  `json:"rotation"` // quaternion x, y, z, w
	Cuts      int         `json:"cuts"`
	Collapsed *EntityTime `json:"collapsed,omitempty"` // the whole object fell
}

type cutFrame struct {
	pos Vec3
	rot [4]float32
	on  string
}

// readCuts reads the game's cuts from the entity channel into Cuts and CutObjects.
func (r *Reader) readCuts(clock roundClock) {
	entries := r.channel(EntityChannel)
	if len(entries) == 0 {
		return
	}
	frames := r.staticFrames()
	for _, e := range r.Entities {
		if e.Position == nil || e.Rotation == nil {
			continue
		}
		frames[e.Entity] = cutFrame{pos: *e.Position, rot: *e.Rotation, on: e.Type}
	}
	objects := make(map[uint64]*CutObject)
	timeOf := func(tick int) EntityTime {
		phase, c, elapsed := clock.at(tick)
		return EntityTime{Tick: tick, Phase: phase, Clock: c, Time: elapsed}
	}
	for _, en := range entries {
		walkEntityRecords(r.b, en.Off, en.Off+en.Len, func(entity uint64, arch uint32, start, end int) {
			if arch != updateArchetype {
				return
			}
			f, ok := frames[entity]
			if !ok {
				return
			}
			u, ok := decodeRealBlast(r.b[start:end])
			if !ok {
				return
			}
			o := objects[entity]
			if o == nil {
				o = &CutObject{Object: entity, On: f.on, Position: f.pos, Rotation: f.rot}
				objects[entity] = o
			}
			if u.collapsed && o.Collapsed == nil {
				t := timeOf(en.Tick)
				o.Collapsed = &t
			}
			for _, h := range u.holes {
				p := quatRotate(f.rot, Vec3{h.pos[0], h.pos[1], h.pos[2]})
				d := quatRotate(f.rot, Vec3{h.dir[0], h.dir[1], h.dir[2]})
				c := Cut{Time: timeOf(en.Tick), Object: entity, On: f.on, Position: Vec3{p.X + f.pos.X, p.Y + f.pos.Y, p.Z + f.pos.Z},
					Direction: d, Source: strconv.FormatUint(h.source, 10), Scale: h.scale, Type: h.htype, Flag: h.flag == 1, local: h.pos}
				if rot, ok := worldRotation(f.rot, h.rot); ok {
					c.Rotation = &rot
				}
				r.Cuts = append(r.Cuts, c)
				o.Cuts++
			}
		})
	}
	sort.SliceStable(r.Cuts, func(a, b int) bool { return r.Cuts[a].Time.Tick < r.Cuts[b].Time.Tick })
	for _, o := range objects {
		r.CutObjects = append(r.CutObjects, *o)
	}
	sort.Slice(r.CutObjects, func(a, b int) bool { return r.CutObjects[a].Object < r.CutObjects[b].Object })
	log.Debug().Int("cuts", len(r.Cuts)).Int("objects", len(r.CutObjects)).Msg("cuts")
}

// staticFrames reads the frames of the map's fixed parts from their spawn records (0xFE857362), which sit
// in the prelude as well as in the entity channel: [u64 entity][u32 size][marker][u64 entity][u32]
// [f32 x, y, z at +16][quaternion x, y, z, w at +28, or +32 before Y10S4].
func (r *Reader) staticFrames() map[uint64]cutFrame {
	out := make(map[uint64]cutFrame)
	for i := indexFrom(r.b, staticSpawnMarker, 12); i >= 0; i = indexFrom(r.b, staticSpawnMarker, i+1) {
		if i+48 > len(r.b) {
			break
		}
		entity := binary.LittleEndian.Uint64(r.b[i-12:])
		if binary.LittleEndian.Uint64(r.b[i+4:]) != entity { // static IDs use the upper 32 bits too
			continue
		}
		pos := Vec3{float32At(r.b, i+16), float32At(r.b, i+20), float32At(r.b, i+24)}
		if !finiteVec(pos) {
			continue
		}
		q, ok := unitQuatAt(r.b, i+28)
		if !ok {
			if q, ok = unitQuatAt(r.b, i+32); !ok {
				continue
			}
		}
		out[entity] = cutFrame{pos: pos, rot: q, on: "map"}
	}
	return out
}

// worldRotation turns a cut's rotation, whose rows are the input's axes in the object's frame, into the
// replay's frame. It reports false when the result is the identity.
func worldRotation(q [4]float32, m [9]float32) ([9]float32, bool) {
	var out [9]float32
	maxErr := 0.0
	for i := 0; i < 3; i++ {
		a := quatRotate(q, Vec3{m[3*i], m[3*i+1], m[3*i+2]})
		for k, v := range [3]float32{a.X, a.Y, a.Z} {
			out[3*i+k] = v
			want := 0.0
			if i == k {
				want = 1
			}
			maxErr = math.Max(maxErr, math.Abs(float64(v)-want))
		}
	}
	return out, maxErr >= 1e-4
}

func finiteVec(v Vec3) bool {
	for _, x := range [3]float32{v.X, v.Y, v.Z} {
		if math.IsNaN(float64(x)) || math.IsInf(float64(x), 0) || math.Abs(float64(x)) > 1e4 {
			return false
		}
	}
	return true
}

func unitQuatAt(b []byte, o int) ([4]float32, bool) {
	if o+16 > len(b) {
		return [4]float32{}, false
	}
	q := [4]float32{float32At(b, o), float32At(b, o+4), float32At(b, o+8), float32At(b, o+12)}
	m := 0.0
	for _, v := range q {
		if math.IsNaN(float64(v)) || math.IsInf(float64(v), 0) {
			return q, false
		}
		m += float64(v) * float64(v)
	}
	return q, math.Abs(m-1) < 1e-3
}

type realBlastHole struct {
	source      uint64
	pos, dir    [3]float32
	flag, scale float32
	htype       uint32
	hasRot      bool
	rot         [9]float32
}

type realBlastUpdate struct {
	holes     []realBlastHole
	collapsed bool
}

// decodeRealBlast reads one update (from its archetype). The group count sits at +5, +42 or +8 depending
// on the components before it, and the group header is 104 bytes before Y11S4 and 105 from it; the
// reading that frames the update to its last byte wins.
func decodeRealBlast(p []byte) (realBlastUpdate, bool) {
	le := binary.LittleEndian
	if len(p) < 10 || le.Uint32(p) != updateArchetype {
		return realBlastUpdate{}, false
	}
	for _, extra := range [2]int{1, 0} {
		for _, off := range [3]int{5, 42, 8} {
			if off+5 > len(p) {
				continue
			}
			groups := int(le.Uint32(p[off:]))
			if groups <= 0 || groups >= 512 {
				continue
			}
			at, ok := off+4, true
			var u realBlastUpdate
			for g := 0; g < groups && ok; g++ {
				if at >= len(p) {
					ok = false
					break
				}
				op := p[at]
				if op == 0xFE {
					u.collapsed = true
					at++
					continue
				}
				if op > 3 || at+109+extra > len(p) {
					ok = false
					break
				}
				s := at + 101
				sent := le.Uint32(p[s:])
				if (sent != 0xFFFFFFFF && sent > 1024) || (extra == 1 && p[s+4] != 0) {
					ok = false
					break
				}
				n := int(le.Uint32(p[s+4+extra:]))
				base := s + 8 + extra
				if n > cutMaxPerGroup || n > (len(p)-base)/40 {
					ok = false
					break
				}
				src := le.Uint64(p[s-52:])
				if src < 0x10000 || src >= 1<<40 {
					ok = false
					break
				}
				var rot [9]float32
				identity := [9]float32{1, 0, 0, 0, 1, 0, 0, 0, 1}
				maxErr, finite := 0.0, true
				for i := 0; i < 9; i++ {
					v := float32At(p, s-36+i*4)
					if math.IsNaN(float64(v)) || math.IsInf(float64(v), 0) {
						finite = false
						break
					}
					rot[i] = v
					maxErr = math.Max(maxErr, math.Abs(float64(v-identity[i])))
				}
				if !finite {
					rot = identity
				}
				for k := 0; k < n; k++ {
					hb := base + k*40
					h := realBlastHole{source: src, pos: [3]float32{float32At(p, hb), float32At(p, hb+4), float32At(p, hb+8)},
						flag: float32At(p, hb+12), dir: [3]float32{float32At(p, hb+16), float32At(p, hb+20), float32At(p, hb+24)},
						htype: le.Uint32(p[hb+32:]), scale: float32At(p, hb+36), hasRot: finite && maxErr >= 1e-4, rot: rot}
					nd := float64(h.dir[0])*float64(h.dir[0]) + float64(h.dir[1])*float64(h.dir[1]) + float64(h.dir[2])*float64(h.dir[2])
					if !finiteVec(Vec3{h.pos[0], h.pos[1], h.pos[2]}) || (h.flag != 0 && h.flag != 1) || nd < 0.99 || nd > 1.01 ||
						le.Uint32(p[hb+28:]) != 0 || math.IsNaN(float64(h.scale)) || h.scale < 0 || h.scale > 1 {
						ok = false
						break
					}
					if math.Abs(float64(h.pos[0])) <= 60 && math.Abs(float64(h.pos[1])) <= 60 && math.Abs(float64(h.pos[2])) <= 60 {
						u.holes = append(u.holes, h)
					}
				}
				at = base + n*40
			}
			if ok && at == len(p) && (len(u.holes) > 0 || u.collapsed) {
				return u, true
			}
		}
	}
	return realBlastUpdate{}, false
}
