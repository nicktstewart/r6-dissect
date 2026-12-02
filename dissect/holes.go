package dissect

import (
	"encoding/binary"
	"math"
	"sort"
)

// Holes approximate surface destruction from the destruction hits. The replay does not store hole
// geometry: the game reapplies each hit to the map's pre-fractured walls. Here hits on one plane whose
// discs touch form a hole, and the hole is the union of those discs.
//
// holeRadiusScale scales each hit's stored radius. Calibrated on 8,269 crossings through holes on
// 160 pro rounds (docs/FORMAT.md, "Hole shapes"): through holes made of 5+ hits, the body of a
// player walking or vaulting through fits inside the union for 30 % of the crossings at 0.5 (the old
// prior), 65 % at 0.7, 71 % at 0.8 and then rises slowly (75 % at 0.9, 78 % at 1.0, 90 % at 2.0: crossings
// beside the hole), whatever body size is assumed (0.6 to 0.82 fit at 0.8 for half-widths 0.1 to 0.3 m).
const holeRadiusScale = 0.8

// Hole is a cluster of destruction hits on one wall or floor plane. U runs along the surface (walls:
// horizontal, floors: world x), V runs up (walls: world z) or along world y (floors). Discs are
// [u, v, radius] in metres from Origin.
type Hole struct {
	Surface string         `json:"surface"` // wall, floor (opened from above) or ceiling (from below)
	// SurfaceBy: normals (walls; slabs without attributed shooters) or shooters (the side they stood on).
	SurfaceBy string `json:"surfaceBy,omitempty"`
	Origin  Vec3           `json:"origin"`
	Normal  Vec3           `json:"normal"`
	U       Vec3           `json:"u"`
	V       Vec3           `json:"v"`
	Width   float32        `json:"width"`
	Height  float32        `json:"height"`
	Area    float32        `json:"area"` // m², from a 5 cm raster of the discs
	Opened  EntityTime     `json:"opened"`
	Last    EntityTime     `json:"last"`
	Hits    int            `json:"hits"`
	Classes map[string]int `json:"classes"`
	Discs   [][3]float32   `json:"discs"`
	Closed  *EntityTime    `json:"closed,omitempty"` // a reinforcement placed over it later
	// Sources: who and what made the hits (destruction.go), per player and item.
	Sources []HoleSource `json:"sources,omitempty"`
	// Gadget: a charge opening (charges.go) rather than hits: the charge that made it.
	Gadget string `json:"gadget,omitempty"`
	// Class is what players used the hole for (holeclass.go): rotate, vaultRotate, head, crouch, foot or
	// other; Basis the evidence it rests on: crossed, vaulted, peeked, shot, unused or floor.
	Class    string        `json:"class,omitempty"`
	Basis    string        `json:"basis,omitempty"`
	Evidence *HoleEvidence `json:"evidence,omitempty"`
	// Geometry is what the opening allows (holegeom.go), whether or not anyone used it.
	Geometry *HoleGeometry `json:"geometry,omitempty"`
	// Melee: melee swings and hammer impacts whose point lies on this hole (melee.go); they open the wall
	// without destruction hits.
	Melee int `json:"melee,omitempty"`

	crossScore                                      []float32 // per crossing: depth of the body point in the discs
	useHeights, useStances, useWeights, killHeights []float64
	walkedPast                                      bool
}

type panelBox struct {
	origin, along, up, normal Vec3
	placed                    int
}

// doorwayNear: barricades and Castle panels stand in doorways and windows; hits on them are not wall
// holes, and players crossing there use the opening.
func (r *Reader) doorways() []Vec3 {
	var out []Vec3
	for _, e := range r.Entities {
		if (e.Type == "barricade" || e.Type == "Armor Panel") && e.Position != nil {
			out = append(out, *e.Position)
		}
	}
	return out
}

func nearDoorway(doors []Vec3, p Vec3) bool {
	for _, d := range doors {
		if math.Hypot(float64(p.X-d.X), float64(p.Y-d.Y)) < 1.1 && abs32(p.Z-d.Z) < 1.4 {
			return true
		}
	}
	return false
}

func (r *Reader) buildHoles(clock roundClock) {
	var panels []panelBox
	for _, e := range r.Entities {
		if e.Type != "reinforcement" || e.Rotation == nil || e.Position == nil {
			continue
		}
		m := quatMatrix(*e.Rotation)
		panels = append(panels, panelBox{*e.Position, m[0], m[1], m[2], e.Placed.Tick})
	}
	onPanel := func(h DestructionHit) bool {
		for _, p := range panels {
			if h.Tick < p.placed {
				continue
			}
			d := sub(h.Position, p.origin)
			if abs32(dot(d, p.along)) < 0.9 && dot(d, p.up) > -0.1 && dot(d, p.up) < 2.7 && abs32(dot(d, p.normal)) < 0.4 {
				return true
			}
		}
		return false
	}
	doors := r.doorways()
	// Each hit's plane: floors by a vertical normal; walls by the horizontal normal folded onto 0–180°
	// (both faces of a wall are one plane) and the offset along it, so walls of any angle work.
	var hits []DestructionHit
	var az, off []float64
	var floor []bool
	for _, h := range r.DestructionHits {
		if h.Radius <= 0 || h.Target != "" || (h.Radius < 0.4 && onPanel(h)) || nearDoorway(doors, h.Position) {
			continue // bullets and pellets on a reinforced panel do not break it; barricades are not walls
		}
		isFloor := abs32(h.Normal.Z) > 0.7
		a := math.Mod(math.Atan2(float64(h.Normal.Y), float64(h.Normal.X))*180/math.Pi+360, 180)
		var o float64
		if isFloor {
			o = float64(h.Position.Z)
		} else {
			o = math.Cos(a*math.Pi/180)*float64(h.Position.X) + math.Sin(a*math.Pi/180)*float64(h.Position.Y)
		}
		hits = append(hits, h)
		az, off, floor = append(az, a), append(off, o), append(floor, isFloor)
	}
	parent := make([]int, len(hits))
	for i := range parent {
		parent[i] = i
	}
	var find func(int) int
	find = func(i int) int {
		for parent[i] != i {
			parent[i] = parent[parent[i]]
			i = parent[i]
		}
		return i
	}
	for i := range hits {
		for j := i + 1; j < len(hits); j++ {
			if floor[i] != floor[j] || math.Abs(off[i]-off[j]) > 0.4 {
				continue
			}
			if !floor[i] {
				da := math.Abs(az[i] - az[j])
				if math.Min(da, 180-da) > 12 {
					continue
				}
			}
			if length(sub(hits[i].Position, hits[j].Position)) < (hits[i].Radius+hits[j].Radius)*holeRadiusScale {
				parent[find(i)] = find(j)
			}
		}
	}
	groups := make(map[int][]int)
	var roots []int
	for i := range hits {
		k := find(i)
		if _, ok := groups[k]; !ok {
			roots = append(roots, k)
		}
		groups[k] = append(groups[k], i)
	}
	for _, k := range roots {
		g := groups[k]
		group := make([]DestructionHit, len(g))
		var s2, c2 float64
		for n, i := range g {
			group[n] = hits[i]
			s2 += math.Sin(2 * az[i] * math.Pi / 180)
			c2 += math.Cos(2 * az[i] * math.Pi / 180)
		}
		surface, normal, u, v := "floor", Vec3{0, 0, 1}, Vec3{1, 0, 0}, Vec3{0, 1, 0}
		if !floor[g[0]] {
			a := math.Atan2(s2, c2) / 2
			normal = Vec3{float32(math.Cos(a)), float32(math.Sin(a)), 0}
			surface, u, v = "wall", cross(Vec3{0, 0, 1}, normal), Vec3{0, 0, 1}
		}
		h := makeHole(group, surface, normal, u, v, clock)
		h.SurfaceBy = "normals"
		if surface == "floor" {
			h.Surface, h.SurfaceBy = r.holeSide(group, h.Origin.Z)
		}
		for _, p := range panels {
			d := sub(h.Origin, p.origin)
			if p.placed > h.Opened.Tick && abs32(dot(d, p.along)) < 0.9 && dot(d, p.up) > -0.1 && dot(d, p.up) < 2.7 && abs32(dot(d, p.normal)) < 0.4 {
				phase, timer, elapsed := clock.at(p.placed)
				h.Closed = &EntityTime{Tick: p.placed, Phase: phase, Clock: timer, Time: elapsed}
				break
			}
		}
		r.Holes = append(r.Holes, h)
	}
	sort.SliceStable(r.Holes, func(a, b int) bool { return r.Holes[a].Opened.Tick < r.Holes[b].Opened.Tick })
	r.classifyHoles(doors)
}

func makeHole(hits []DestructionHit, surface string, normal, u, v Vec3, clock roundClock) Hole {
	var c Vec3
	for _, h := range hits {
		c = add(c, h.Position)
	}
	c = scale(c, 1/float32(len(hits)))
	hole := Hole{Surface: surface, Origin: c, Normal: normal, U: u, V: v, Hits: len(hits), Classes: map[string]int{}}
	minU, maxU, minV, maxV := float32(math.Inf(1)), float32(math.Inf(-1)), float32(math.Inf(1)), float32(math.Inf(-1))
	first, last := hits[0].Tick, hits[0].Tick
	for _, h := range hits {
		d := sub(h.Position, c)
		du, dv, rr := dot(d, u), dot(d, v), h.Radius*holeRadiusScale
		hole.Discs = append(hole.Discs, [3]float32{round3(du), round3(dv), round3(rr)})
		minU, maxU = min32(minU, du-rr), max32(maxU, du+rr)
		minV, maxV = min32(minV, dv-rr), max32(maxV, dv+rr)
		hole.Classes[h.Class]++
		if h.Tick < first {
			first = h.Tick
		}
		if h.Tick > last {
			last = h.Tick
		}
	}
	hole.Width, hole.Height = maxU-minU, maxV-minV
	const cell = 0.05
	covered := 0
	for x := minU + cell/2; x < maxU; x += cell {
		for y := minV + cell/2; y < maxV; y += cell {
			if hole.inside(x, y, 0) {
				covered++
			}
		}
	}
	hole.Area = round3(float32(covered) * cell * cell)
	timeOf := func(tick int) EntityTime {
		phase, timer, elapsed := clock.at(tick)
		return EntityTime{Tick: tick, Phase: phase, Clock: timer, Time: elapsed}
	}
	hole.Opened, hole.Last = timeOf(first), timeOf(last)
	hole.Sources = holeSources(hits)
	return hole
}

// HoleSource sums a hole's hits by source.
type HoleSource struct {
	Player    string  `json:"player,omitempty"`
	Operator  string  `json:"operator,omitempty"`
	Kind      string  `json:"kind"` // gun, melee, gadget, unknown
	Item      string  `json:"item,omitempty"`
	ItemClass string  `json:"itemClass,omitempty"`
	Hits      int     `json:"hits"`
	Shots     int     `json:"shots,omitempty"`    // distinct ammo updates (shots) behind the hits
	MinRange  float32 `json:"minRange,omitempty"` // closest shot or swing, metres from the eye
}

func holeSources(hits []DestructionHit) []HoleSource {
	type key struct{ player, kind, item string }
	idx := map[key]int{}
	shots := map[key]map[int]bool{}
	var out []HoleSource
	for _, h := range hits {
		k := key{kind: "unknown"}
		if s := h.Source; s != nil {
			k = key{s.Player, s.Kind, s.Item}
		}
		i, ok := idx[k]
		if !ok {
			i = len(out)
			idx[k] = i
			hs := HoleSource{Player: k.player, Kind: k.kind, Item: k.item}
			if s := h.Source; s != nil {
				hs.Operator, hs.ItemClass = s.Operator, s.ItemClass
			}
			out = append(out, hs)
			shots[k] = map[int]bool{}
		}
		out[i].Hits++
		if s := h.Source; s != nil {
			if s.By == "shot" {
				shots[k][h.Tick+s.Delay] = true
			}
			if s.Range > 0 && (out[i].MinRange == 0 || s.Range < out[i].MinRange) {
				out[i].MinRange = round3(s.Range)
			}
		}
	}
	for k, i := range idx {
		out[i].Shots = len(shots[k])
	}
	sort.SliceStable(out, func(a, b int) bool { return out[a].Hits > out[b].Hits })
	return out
}

// inside reports whether (u, v) lies in the union of the discs grown by margin.
func (h *Hole) inside(u, v, margin float32) bool {
	for _, d := range h.Discs {
		r := d[2] + margin
		if (u-d[0])*(u-d[0])+(v-d[1])*(v-d[1]) <= r*r {
			return true
		}
	}
	return false
}

func quatMatrix(q [4]float32) [3]Vec3 {
	x, y, z, w := q[0], q[1], q[2], q[3]
	return [3]Vec3{
		{1 - 2*(y*y+z*z), 2 * (x*y + z*w), 2 * (x*z - y*w)},
		{2 * (x*y - z*w), 1 - 2*(x*x+z*z), 2 * (y*z + x*w)},
		{2 * (x*z + y*w), 2 * (y*z - x*w), 1 - 2*(x*x+y*y)},
	}
}

func sub(a, b Vec3) Vec3           { return Vec3{a.X - b.X, a.Y - b.Y, a.Z - b.Z} }
func add(a, b Vec3) Vec3           { return Vec3{a.X + b.X, a.Y + b.Y, a.Z + b.Z} }
func scale(a Vec3, s float32) Vec3 { return Vec3{a.X * s, a.Y * s, a.Z * s} }
func dot(a, b Vec3) float32        { return a.X*b.X + a.Y*b.Y + a.Z*b.Z }
func length(a Vec3) float32        { return float32(math.Sqrt(float64(dot(a, a)))) }
func cross(a, b Vec3) Vec3 {
	return Vec3{a.Y*b.Z - a.Z*b.Y, a.Z*b.X - a.X*b.Z, a.X*b.Y - a.Y*b.X}
}
func abs32(v float32) float32 { return float32(math.Abs(float64(v))) }
func min32(a, b float32) float32 {
	if a < b {
		return a
	}
	return b
}
func max32(a, b float32) float32 {
	if a > b {
		return a
	}
	return b
}
func round3(v float32) float32 { return float32(math.Round(float64(v)*1000) / 1000) }

// Damage is a hit recorded on a placed object (a reinforcement breached by a charge, a panel shot):
// inside the object's update, the source entity sits 16 bytes before a u32 damage type and 32 bytes
// after the hit point in the object's own axes.
type Damage struct {
	Tick        int     `json:"tick"`
	Phase       string  `json:"phase"`
	Clock       float64 `json:"clock"`
	Target      uint64  `json:"target"`
	TargetType  string  `json:"targetType"`
	Source      uint64  `json:"source"`
	SourceType  string  `json:"sourceType"`
	SourceOwner string  `json:"sourceOwner,omitempty"`
	DamageType  string  `json:"damageType"`
	DamageBy    string  `json:"damageBy,omitempty"` // operator or gadget that deals this damage type (damage_generated.go)
	Local       Vec3    `json:"local"`
	Position    *Vec3   `json:"position,omitempty"`
	// SourceOnRappel: the player dealing the damage hung on a rappel rope (rappel.go).
	SourceOnRappel bool `json:"sourceOnRappel,omitempty"`
}

func (r *Reader) readDamage(tickAt func(int) int, clock roundClock) {
	byEntity := make(map[uint64]*WorldEntity, len(r.Entities))
	for k := range r.Entities {
		byEntity[r.Entities[k].Entity] = &r.Entities[k]
	}
	characters := make(map[uint64]string, len(r.Movement))
	for _, m := range r.Movement {
		characters[m.Entity] = m.Username
	}
	seen := make(map[[2]uint64]int)
	for i := indexFrom(r.b, movementMarker, 12); i >= 0; i = indexFrom(r.b, movementMarker, i+1) {
		target := byEntity[binary.LittleEndian.Uint64(r.b[i-12:])]
		if target == nil {
			continue
		}
		end := i + int(binary.LittleEndian.Uint32(r.b[i-4:]))
		if end > len(r.b) || end-i > 400 {
			continue
		}
		for o := i + 4 + 32; o+20 <= end; o++ {
			id := binary.LittleEndian.Uint64(r.b[o:])
			src, isEntity := byEntity[id]
			who, isCharacter := characters[id]
			if id == target.Entity || (!isEntity && !isCharacter) {
				continue
			}
			kind := binary.LittleEndian.Uint32(r.b[o+16:])
			if kind == 0 || binary.LittleEndian.Uint32(r.b[o+8:]) != 0 {
				continue
			}
			local := Vec3{float32At(r.b, o-32), float32At(r.b, o-28), float32At(r.b, o-24)}
			if !isWorldCoordinate(local.X, local.Y, local.Z) || abs32(local.X) > 5 || abs32(local.Y) > 5 || abs32(local.Z) > 5 {
				continue
			}
			tick := tickAt(i)
			key := [2]uint64{target.Entity, id}
			if prev, ok := seen[key]; ok && tick-prev < 50 {
				continue
			}
			seen[key] = tick
			phase, timer, _ := clock.at(tick)
			d := Damage{Tick: tick, Phase: phase, Clock: timer, Target: target.Entity, TargetType: target.Type,
				Source: id, DamageType: hex32(kind), DamageBy: damageTypeSources[kind], Local: local}
			if isEntity {
				d.SourceType, d.SourceOwner = src.Type, src.Owner
			} else {
				d.SourceType, d.SourceOwner = "player", who
			}
			if target.Position != nil && target.Rotation != nil {
				m := quatMatrix(*target.Rotation)
				w := add(*target.Position, add(add(scale(m[0], local.X), scale(m[1], local.Y)), scale(m[2], local.Z)))
				d.Position = &w
			}
			r.Damage = append(r.Damage, d)
			break
		}
	}
}
