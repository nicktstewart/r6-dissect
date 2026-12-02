package dissect

import (
	"encoding/json"
	"image"
	"image/color"
	_ "image/jpeg"
	"math"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

// MeleeTarget is what a swing's view ray from the eye meets first within reach (meleeTargets): another
// player, a barricade, reinforcement, Armor Panel, hatch cover, drone or other placed object, the floor,
// the ceiling, a wall, or nothing ("air").
type MeleeTarget struct {
	Type     string  `json:"type"`
	Name     string  `json:"name,omitempty"`   // the player, or the object's type
	Entity   uint64  `json:"entity,omitempty"` // the object
	Point    *Vec3   `json:"point,omitempty"`
	Distance float32 `json:"distance,omitempty"` // from the eye, metres
	// By: what put a wall there: "plan" (the calibrated floor plan, R6_MAP_CALIBRATION) or "hits" (bullet
	// impacts on that surface in the round).
	By string `json:"by,omitempty"`
	// Destroyed: the object was removed within 1 s after the hit.
	Destroyed bool `json:"destroyed,omitempty"`
	// Ray: for hammer impacts (which give the point), what the view ray alone finds (research check).
	Ray *MeleeTarget `json:"ray,omitempty"`
	// Hole: index into Holes of a hole whose discs lie within 0.5 m of the point (opened up to 10 s later).
	Hole *int `json:"hole,omitempty"`
	// Spot: wall and floor swings within 0.6 m of each other on one surface (melee.go, meleeSpots); SpotSwings
	// counts the swings there.
	Spot       *int `json:"spot,omitempty"`
	SpotSwings int  `json:"spotSwings,omitempty"`
}

// Reach, measured on 531 knife hits on barricades (eye to the damage point: median 0.92 m, p90 1.52 m) and
// 72 melee kills (eye to the victim's chest: median 1.13 m, p90 1.58 m). Players and objects get some slack:
// the view at the hit is a median 14° off the contact point.
const (
	meleeSwingReach = 1.6
	meleeSlack      = 0.3
	meleeStep       = 0.02
	meleeCeiling    = 2.7 // m over the feet
	meleeHoleNear   = 0.5
)

// object boxes in the entity's own axes (x across, y along its height, z through it), from the damage
// points players leave on them
var meleeBoxes = map[string][3][2]float32{
	"barricade":     {{-0.75, 0.75}, {-2.05, 0.1}, {-0.2, 0.2}},
	"Armor Panel":   {{-0.75, 0.75}, {-2.05, 0.1}, {-0.25, 0.25}},
	"reinforcement": {{-1.0, 1.0}, {-0.1, 3.3}, {-0.2, 0.2}},
}

type meleeObject struct {
	e      *WorldEntity
	box    bool
	center Vec3
	axes   [3]Vec3
	lim    [3][2]float32
}

func quatRotate(q [4]float32, v Vec3) Vec3 {
	x, y, z, w := q[0], q[1], q[2], q[3]
	ix := w*v.X + y*v.Z - z*v.Y
	iy := w*v.Y + z*v.X - x*v.Z
	iz := w*v.Z + x*v.Y - y*v.X
	iw := -x*v.X - y*v.Y - z*v.Z
	return Vec3{ix*w - iw*x - iy*z + iz*y, iy*w - iw*y - iz*x + ix*z, iz*w - iw*z - ix*y + iy*x}
}

func (o meleeObject) contains(p Vec3) bool {
	d := sub(p, o.center)
	if !o.box {
		if o.e.Type == "hatch cover" {
			return abs32(d.X) <= 0.8 && abs32(d.Y) <= 0.8 && abs32(d.Z) <= 0.2
		}
		return length(d) <= 0.35 // gadgets and drones
	}
	for k := 0; k < 3; k++ {
		s := dot(d, o.axes[k])
		if s < o.lim[k][0] || s > o.lim[k][1] {
			return false
		}
	}
	return true
}

func (r *Reader) meleeObjects(tick int) []meleeObject {
	var out []meleeObject
	for k := range r.Entities {
		e := &r.Entities[k]
		if e.Position == nil || e.Placed == nil || e.Placed.Tick > tick || e.Removed != nil && e.Removed.Tick < tick {
			continue
		}
		if e.Type == "defuser" || e.Type == "dropped weapon" || e.Type == deathMarker || e.Samples != nil && e.Type != "drone" {
			continue // carried, thrown or moving things
		}
		o := meleeObject{e: e, center: *e.Position}
		if lim, ok := meleeBoxes[e.Type]; ok {
			if e.Rotation == nil {
				continue
			}
			o.box, o.lim = true, lim
			for i, a := range []Vec3{{1, 0, 0}, {0, 1, 0}, {0, 0, 1}} {
				o.axes[i] = quatRotate(*e.Rotation, a)
			}
		}
		if e.Samples != nil { // a drone: its position at the tick
			s := e.Samples[0]
			for _, x := range e.Samples {
				if x.Tick > tick {
					break
				}
				s = x
			}
			o.center = Vec3{s.X, s.Y, s.Z}
		}
		out = append(out, o)
	}
	return out
}

func meleeObjectType(t string) string {
	switch t {
	case "barricade", "reinforcement", "drone":
		return t
	case "Armor Panel":
		return "panel"
	case "hatch cover":
		return "hatch"
	}
	return "gadget"
}

// meleeTargets casts each swing's view ray from the eye at the hit tick.
func (r *Reader) meleeTargets(tps float64) {
	plan := r.meleePlan()
	deathTick := make(map[string]int)
	for _, d := range r.Deaths {
		deathTick[d.Username] = d.Tick
	}
	for k := range r.Melee {
		if sw := &r.Melee[k]; sw.Eye != nil {
			sw.Target = r.castMelee(sw, plan, deathTick, tps)
			if t := sw.Target; t.Point != nil && (t.Type == "wall" || t.Type == "floor") {
				t.Hole = r.meleeHole(*t.Point, sw.Hit, tps)
			}
		}
	}
}

// castMelee walks the swing's view ray from the eye in 2 cm steps: the first player or object within reach
// plus slack, and the first floor, ceiling or wall within reach.
func (r *Reader) castMelee(sw *MeleeSwing, plan *meleePlanMap, deathTick map[string]int, tps float64) *MeleeTarget {
	type body struct {
		name string
		pos  Vec3
		h    float32
	}
	{
		eye, feet := *sw.Eye, sw.Position.Z
		dir := viewSample{yaw: sw.Yaw, pitch: sw.Pitch}.dir()
		var bodies []body
		for _, p := range r.Header.Players {
			if p.Username == sw.Player {
				continue
			}
			if dt, ok := deathTick[p.Username]; ok && dt < sw.Tick {
				continue // a victim of this swing dies between its start and the hit tick
			}
			if v, ok := r.viewAt(p.Username, sw.Hit); ok && float64(sw.Hit-v.tick) <= tps {
				bodies = append(bodies, body{p.Username, v.pos, 0.6 + 1.2*(v.stance+1)/2})
			}
		}
		objects := r.meleeObjects(sw.Hit)
		var planWall func(Vec3) bool
		if plan != nil {
			planWall = plan.wallAt(feet + 0.3)
		}
		var found, surface *MeleeTarget
		for i := 8; float64(i)*meleeStep <= meleeSwingReach+meleeSlack; i++ {
			d := float32(float64(i) * meleeStep)
			p := add(eye, scale(dir, d))
			for _, b := range bodies {
				if float32(math.Hypot(float64(p.X-b.pos.X), float64(p.Y-b.pos.Y))) <= 0.4 && p.Z >= b.pos.Z-0.05 && p.Z <= b.pos.Z+b.h {
					q := p
					found = &MeleeTarget{Type: "player", Name: b.name, Point: &q, Distance: d}
					break
				}
			}
			if found == nil {
				for _, o := range objects {
					if o.contains(p) {
						q := p
						found = &MeleeTarget{Type: meleeObjectType(o.e.Type), Name: o.e.Type, Entity: o.e.Entity, Point: &q, Distance: d,
							Destroyed: o.e.Removed != nil && float64(o.e.Removed.Tick-sw.Hit) <= tps}
						break
					}
				}
			}
			if surface == nil && float64(d) <= meleeSwingReach {
				q := p
				switch {
				case p.Z <= feet+0.02:
					surface = &MeleeTarget{Type: "floor", Point: &q, Distance: d}
				case p.Z >= feet+meleeCeiling:
					surface = &MeleeTarget{Type: "ceiling", Point: &q, Distance: d}
				case planWall != nil && planWall(p):
					surface = &MeleeTarget{Type: "wall", Point: &q, Distance: d, By: "plan"}
				case r.meleeHitSurface(p):
					surface = &MeleeTarget{Type: "wall", Point: &q, Distance: d, By: "hits"}
				}
			}
			if found != nil {
				break
			}
		}
		// Doorways and windows are drawn closed on the plans: an object up to 0.5 m behind a plan wall wins.
		margin := float32(0.5)
		if found != nil && found.Type == "player" {
			margin = 0.2
		}
		switch {
		case found != nil && (surface == nil || found.Distance <= surface.Distance+margin):
			return found
		case surface != nil:
			return surface
		}
		return &MeleeTarget{Type: "air"}
	}
}

// meleeHitSurface: a bullet impact on a wall or floor of the round lies within 10 cm of p's plane and 25 cm
// of p along it.
func (r *Reader) meleeHitSurface(p Vec3) bool {
	for _, h := range r.DestructionHits {
		if h.Target != "" {
			continue
		}
		d := sub(p, h.Position)
		if abs32(d.X) > 0.3 || abs32(d.Y) > 0.3 || abs32(d.Z) > 0.3 {
			continue
		}
		n := dot(d, h.Normal)
		if abs32(n) <= 0.1 && length(sub(d, scale(h.Normal, n))) <= 0.25 {
			return true
		}
	}
	return false
}

// meleeHole is the hole (Holes) opened by 10 s after tick whose discs lie within meleeHoleNear of p.
func (r *Reader) meleeHole(p Vec3, tick int, tps float64) *int {
	best, bestD := -1, float32(meleeHoleNear)
	for k, h := range r.Holes {
		if float64(h.Opened.Tick-tick) > 10*tps {
			continue
		}
		d := sub(p, h.Origin)
		if abs32(dot(d, h.Normal)) > meleeHoleNear {
			continue
		}
		u, v := dot(d, h.U), dot(d, h.V)
		for _, c := range h.Discs {
			if e := float32(math.Hypot(float64(u-c[0]), float64(v-c[1]))) - c[2]; e < bestD {
				best, bestD = k, e
			}
		}
	}
	if best < 0 {
		return nil
	}
	return &best
}

// Floor plans: R6_MAP_CALIBRATION names maps/calibration.json and R6_MAP_IMAGES a local checkout of the
// siegemaps repository (the calibrated images). Each floor image is read once per process, and dark pixels
// (grey < 90) are walls. The older research format (map names at the top level, each with its own
// blueprintRoot) still works.

type meleePlanFloor struct {
	lo, hi *float64
	matrix [2][2]float64
	offset [2]float64
	path   string
	once   sync.Once
	img    *image.Gray
}

type meleePlanMap struct{ floors []*meleePlanFloor }

var (
	meleePlans     map[string]*meleePlanMap
	meleePlansOnce sync.Once
)

func (r *Reader) meleePlan() *meleePlanMap {
	path := os.Getenv("R6_MAP_CALIBRATION")
	if path == "" {
		return nil
	}
	meleePlansOnce.Do(func() {
		meleePlans = map[string]*meleePlanMap{}
		raw, err := os.ReadFile(path)
		if err != nil {
			return
		}
		var cal map[string]json.RawMessage
		if json.Unmarshal(raw, &cal) != nil {
			return
		}
		if maps, ok := cal["maps"]; ok {
			cal = nil
			if json.Unmarshal(maps, &cal) != nil {
				return
			}
		}
		images := os.Getenv("R6_MAP_IMAGES")
		for name, m := range cal {
			var entry struct {
				Root   string `json:"blueprintRoot"`
				Floors []struct {
					File   string        `json:"file"`
					Z      [2]*float64   `json:"z"`
					Matrix [2][2]float64 `json:"matrix"`
					Offset [2]float64    `json:"offset"`
				} `json:"floors"`
			}
			if json.Unmarshal(m, &entry) != nil || len(entry.Floors) == 0 {
				continue
			}
			if entry.Root == "" {
				entry.Root = images
			}
			pm := &meleePlanMap{}
			for _, f := range entry.Floors {
				pm.floors = append(pm.floors, &meleePlanFloor{lo: f.Z[0], hi: f.Z[1], matrix: f.Matrix, offset: f.Offset,
					path: filepath.Join(entry.Root, f.File)})
			}
			meleePlans[name] = pm
		}
	})
	return meleePlans[r.Header.Map.String()]
}

// wallAt returns the wall test of the floor holding height z (nil without a readable plan).
func (m *meleePlanMap) wallAt(z float32) func(Vec3) bool {
	for _, f := range m.floors {
		if (f.lo == nil || float64(z) >= *f.lo) && (f.hi == nil || float64(z) < *f.hi) {
			f.once.Do(f.load)
			if f.img == nil {
				return nil
			}
			return func(p Vec3) bool {
				px := f.matrix[0][0]*float64(p.X) + f.matrix[0][1]*float64(p.Y) + f.offset[0]
				py := f.matrix[1][0]*float64(p.X) + f.matrix[1][1]*float64(p.Y) + f.offset[1]
				x, y := int(math.Round(px)), int(math.Round(py))
				b := f.img.Bounds()
				if x < b.Min.X || y < b.Min.Y || x >= b.Max.X || y >= b.Max.Y {
					return false
				}
				return f.img.GrayAt(x, y).Y < 90
			}
		}
	}
	return nil
}

func (f *meleePlanFloor) load() {
	fh, err := os.Open(f.path)
	if err != nil {
		return
	}
	defer fh.Close()
	src, _, err := image.Decode(fh)
	if err != nil {
		return
	}
	b := src.Bounds()
	// Blue blueprint variants (white walls on blue): near-white pixels are walls.
	var sumB, sumR float64
	n := 0
	for y := b.Min.Y; y < b.Max.Y; y += 50 {
		for x := b.Min.X; x < b.Max.X; x += 50 {
			c := color.RGBAModel.Convert(src.At(x, y)).(color.RGBA)
			sumB += float64(c.B)
			sumR += float64(c.R)
			n++
		}
	}
	blue := !strings.Contains(strings.ToUpper(filepath.Base(f.path)), "BW") && n > 0 && (sumB-sumR)/float64(n) >= 40
	g := image.NewGray(b)
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			c := color.RGBAModel.Convert(src.At(x, y)).(color.RGBA)
			if blue {
				v := uint8(255)
				if c.R > 185 && c.G > 185 && c.B > 185 {
					v = 0
				}
				g.SetGray(x, y, color.Gray{Y: v})
			} else {
				g.SetGray(x, y, color.GrayModel.Convert(c).(color.Gray))
			}
		}
	}
	f.img = g
}
