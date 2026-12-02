package dissect

import (
	"math"
	"sort"
)

// Surfaces: whether a destruction event lands on a wall, a floor (the top of a slab) or a ceiling (the
// underside of the slab above), and how that was decided (docs/FORMAT.md, "Surfaces").
//
//   - Hits (bullets, pellets, slugs): their normal (orientation 5EE5E952, +Z axis): pointing up floor,
//     down ceiling, else wall ("normal"). A bullet through a slab writes both faces: the entry face and
//     the exit face, so a hole in a slab is a floor or a ceiling by the side its shooters stood on.
//   - Placed charges (Breach Charge, Hard Breach Charge, Exothermic Charge): the removed charge's
//     placement rotation, local +Z = the surface normal ("rotation"; on 428 charges it agrees with the
//     height rule for 389). The other gadgets' rotations (S.E.L.M.A., X-KAIROS, Kali's lance, grenades)
//     do not hold the surface, and the blasts' own orientation does not either (a frag on the floor reads
//     as a wall in 160 of 197).
//   - Other blasts and Sledge's hammer: the height against the feet levels of players within 1 m
//     ("height"): within 0.12 m of a level is a slab; a slab is a floor when the player who made the
//     blast stands no more than 1 m below it at that moment, else a ceiling ("height+actor"); 0.3 m or
//     more above a level, with no level within 0.6 m above, is a wall. Else unknown.
//   - Melee (the knife, Aruni, Skopós): no event exists (destruction.go), so no surface.

const (
	slabTolerance   = 0.12 // a blast this close to a feet level is on the slab
	wallAboveFloor  = 0.3  // a blast this far above a level is on a wall …
	wallBelowLevel  = 0.6  // … when no level lies this close above it
	actorBelowSlab  = 1.0  // the actor's feet this far below a slab: they hit its underside
	levelRadius     = 1.0  // metres around the event for feet levels
	levelMinSamples = 5
)

// surfaceOfNormal names the face a normal belongs to.
func surfaceOfNormal(n Vec3) string {
	switch {
	case n == (Vec3{}):
		return ""
	case n.Z > 0.7:
		return "floor"
	case n.Z < -0.7:
		return "ceiling"
	}
	return "wall"
}

// feetLevels are the feet heights (5 cm bins with at least levelMinSamples samples) of all players within
// levelRadius of p, ascending.
func (r *Reader) feetLevels(p Vec3) []float32 {
	bins := map[int]int{}
	for _, m := range r.Movement {
		for _, s := range m.Samples {
			if abs32(s.X-p.X) < levelRadius && abs32(s.Y-p.Y) < levelRadius && math.Hypot(float64(s.X-p.X), float64(s.Y-p.Y)) < levelRadius {
				bins[int(math.Round(float64(s.Z)/0.05))]++
			}
		}
	}
	var out []float32
	for b, n := range bins {
		if n >= levelMinSamples {
			out = append(out, float32(b)*0.05)
		}
	}
	sort.Slice(out, func(a, b int) bool { return out[a] < out[b] })
	return out
}

// surfaceByHeight decides a blast's surface from the feet levels around it and the feet of the player
// who made it (actorZ, NaN when unknown).
func (r *Reader) surfaceByHeight(p Vec3, actorZ float64) (string, string) {
	levels := r.feetLevels(p)
	if len(levels) == 0 {
		return "", ""
	}
	nearest, below, above := float32(math.Inf(1)), float32(math.Inf(-1)), float32(math.Inf(1))
	for _, l := range levels {
		if abs32(p.Z-l) < abs32(p.Z-nearest) {
			nearest = l
		}
		if l <= p.Z && l > below {
			below = l
		}
		if l > p.Z && l < above {
			above = l
		}
	}
	switch {
	case abs32(p.Z-nearest) <= slabTolerance:
		if math.IsNaN(actorZ) {
			return "floor", "height"
		}
		if float32(actorZ) < p.Z-actorBelowSlab {
			return "ceiling", "height+actor"
		}
		return "floor", "height+actor"
	case p.Z-below >= wallAboveFloor && above-p.Z > wallBelowLevel:
		return "wall", "height"
	}
	return "", ""
}

// placedCharges are gadgets whose placement rotation holds the surface (local +Z is its normal).
var placedCharges = map[string]bool{"Breach Charge": true, "Hard Breach Charge": true, "Exothermic Charge": true}

func (r *Reader) blastSurfaces() {
	for k := range r.Blasts {
		b := &r.Blasts[k]
		if b.charge != nil && b.charge.Rotation != nil && placedCharges[b.Gadget] {
			n := quatMatrix(*b.charge.Rotation)[2]
			b.Surface, b.SurfaceBy = surfaceOfNormal(n), "rotation"
			continue
		}
		actor := math.NaN()
		if b.Player != "" {
			if v, ok := r.viewAt(b.Player, b.Tick); ok {
				actor = float64(v.pos.Z)
			}
		}
		b.Surface, b.SurfaceBy = r.surfaceByHeight(b.Position, actor)
		if b.Surface == "" {
			b.Surface, b.SurfaceBy = "unknown", "height"
		}
	}
}

// holeSide names a hole in a slab: floor when its shooters stood above it (opened from above), ceiling
// when below; without shooters, by the faces of its hits.
func (r *Reader) holeSide(hits []DestructionHit, z float32) (string, string) {
	above, below, up, down := 0, 0, 0, 0
	for _, h := range hits {
		if h.Normal.Z > 0 {
			up++
		} else {
			down++
		}
		if s := h.Source; s != nil && s.Player != "" {
			if v, ok := r.viewAt(s.Player, h.Tick); ok {
				if v.pos.Z > z-0.5 {
					above++
				} else {
					below++
				}
			}
		}
	}
	switch {
	case above > below:
		return "floor", "shooters"
	case below > above:
		return "ceiling", "shooters"
	case up >= down:
		return "floor", "normals"
	}
	return "ceiling", "normals"
}
