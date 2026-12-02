package dissect

import (
	"fmt"
	"math"
	"sort"
)

// Charge openings: the author's rules (2026-10-29) for charges that went off (a blast, blasts.go),
// added to Holes with Gadget set, since charges write no destruction hits (research/FORMAT.md,
// "Charge openings"):
//
//   - Hard Breach Charge: on a wall always a vaultable or crouch-walkable hole; on a hatch it always opens it.
//   - Exothermic Charge (Thermite): on a wall always a standing-walkable breach, or vaultable when placed
//     high on the wall from a rappel (a low rappel placement is walkable too); it can also partly open an
//     adjacent wall at a corner within its blast; it always opens a hatch fully.
//   - Breach Charge: like Thermite's, standing-walkable (vaultable if placed high from a rappel), but only
//     on soft walls: on a reinforced wall it opens nothing.
//
// The surface is the charge's placement rotation (surface.go). Which of the two classes a hard breach
// makes comes from its height above the floor below (feet levels within 1.5 m): crossings of 303 hard
// breaches on walls (research/destruction_charges.py, 748 rounds) were crouched for charges 0.6–0.9 m
// up (120 crouched, 7 standing); "placed high" for Thermite and the soft breach is above every ground
// placement (ground Thermite charges sit 1.17–1.54 m up, p10–p90).
const (
	hardBreachVaultHeight = 0.9 // a hard breach centred this high or higher leaves a vaultable hole
	highPlacement         = 1.7 // a charge this high above the floor, placed from a rappel, leaves a vaultable hole
	chargeCrossReach      = 0.9 // crossings within this distance along the wall count as through the opening
)

func (r *Reader) buildChargeOpenings(clock roundClock) {
	var reinforcements []panelBox
	for _, e := range r.Entities {
		if e.Type == "reinforcement" && e.Rotation != nil && e.Position != nil {
			m := quatMatrix(*e.Rotation)
			p := panelBox{*e.Position, m[0], m[1], m[2], e.Placed.Tick}
			reinforcements = append(reinforcements, p)
		}
	}
	reinforced := func(p Vec3, tick int) bool {
		for _, b := range reinforcements {
			if b.placed > tick {
				continue
			}
			d := sub(p, b.origin)
			if abs32(dot(d, b.along)) < 0.9 && dot(d, b.up) > -0.1 && dot(d, b.up) < 2.7 && abs32(dot(d, b.normal)) < 0.5 {
				return true
			}
		}
		return false
	}
	timeOf := func(tick int) EntityTime {
		phase, timer, elapsed := clock.at(tick)
		return EntityTime{Tick: tick, Phase: phase, Clock: timer, Time: elapsed}
	}
	for _, b := range r.Blasts {
		if !placedCharges[b.Gadget] || b.charge == nil || b.charge.Rotation == nil {
			continue
		}
		n := quatMatrix(*b.charge.Rotation)[2]
		h := Hole{Surface: b.Surface, Origin: b.Position, Opened: timeOf(b.Tick), Last: timeOf(b.Tick), Gadget: b.Gadget,
			Classes: map[string]int{}, Sources: []HoleSource{{Player: b.Player, Operator: b.Operator, Kind: "gadget", Item: b.Gadget}}}
		yes := true
		g := &HoleGeometry{StudsBroken: &yes, StudsBy: b.Gadget + " (author rule)", ClassBy: "author rule"}
		h.Geometry = g
		re := reinforced(b.Position, b.Tick)
		if b.Surface != "wall" {
			h.Normal, h.U, h.V = Vec3{0, 0, 1}, Vec3{1, 0, 0}, Vec3{0, 1, 0}
			hatch := false
			for _, p := range mapHatches[r.Header.Map.String()] {
				if math.Hypot(float64(p.X-b.Position.X), float64(p.Y-b.Position.Y)) < 1.2 && abs32(p.Z-b.Position.Z) < 0.8 {
					hatch = true
				}
			}
			switch {
			case hatch && (b.Gadget != "Breach Charge" || !re):
				g.Class, g.Fits = "hatchOpen", "hatchOpen"
			case hatch:
				g.Class, g.Fits, g.StudsBroken, g.StudsBy = "hatch", "hatch", nil, "Breach Charge on a reinforced hatch opens nothing (author rule)"
			default:
				no := false
				g.Class, g.Fits, g.StudsBroken, g.StudsBy = "floor", "floor", &no, "floor joists are metal"
			}
			h.Class, h.Basis = "other", "floor"
			r.Holes = append(r.Holes, h)
			continue
		}
		nh := float32(math.Hypot(float64(n.X), float64(n.Y)))
		if nh == 0 {
			continue
		}
		h.Normal = Vec3{n.X / nh, n.Y / nh, 0}
		h.U, h.V = cross(Vec3{0, 0, 1}, h.Normal), Vec3{0, 0, 1}
		floor, ok := r.floorBelow(b.Position)
		if ok {
			fz := round3(floor)
			bot := round3(b.Position.Z - floor)
			h.Evidence = &HoleEvidence{FloorZ: &fz}
			g.ChargeHeight = &bot
		} else {
			h.Evidence = &HoleEvidence{}
		}
		height := b.Position.Z - floor
		onRope := false
		if b.charge.Placed != nil {
			for _, rp := range r.Rappels {
				if rp.Username == b.charge.Owner && b.charge.Placed.Tick >= rp.From.Tick-30 && b.charge.Placed.Tick <= rp.To.Tick+30 {
					onRope = true
				}
			}
		}
		switch b.Gadget {
		case "Hard Breach Charge":
			g.Class = "crouchWalkable"
			if ok && height >= hardBreachVaultHeight {
				g.Class = "vaultable"
			}
		case "Breach Charge":
			if re {
				no := false
				g.Class, g.StudsBroken, g.StudsBy = "none", &no, "Breach Charge on a reinforced wall opens nothing (author rule)"
				break
			}
			fallthrough
		case "Exothermic Charge":
			g.Class = "walkable"
			if onRope && ok && height >= highPlacement {
				g.Class = "vaultable"
			}
			if b.Gadget == "Exothermic Charge" {
				g.Note = "may also open part of an adjacent wall at a corner within the blast"
			}
		}
		g.Fits = g.Class
		if onRope {
			g.Note = joinNote(g.Note, "placed from a rappel")
		}
		h.Evidence.Crossings = r.chargeCrossings(&h, floor, ok)
		h.Class, h.Basis = "other", "unused"
		for _, c := range h.Evidence.Crossings {
			if !c.Vault {
				h.Class, h.Basis = "rotate", "crossed"
				break
			}
			h.Class, h.Basis = "vaultRotate", "vaulted"
		}
		r.Holes = append(r.Holes, h)
	}
	r.breacherHatches(timeOf)
	r.thrownOpenings(timeOf, reinforced)
	sort.SliceStable(r.Holes, func(a, b int) bool { return r.Holes[a].Opened.Tick < r.Holes[b].Opened.Tick })
}

// breacherHatches opens hatches by count (research/FORMAT.md, "Charge openings"; online research
// 2026-10-29, siege.gg Hibana and Ace guides, the Rainbow Six wiki): X-KAIROS pellets open a reinforced
// hatch at 4 and a soft one at 2; S.E.L.M.A. charges open a reinforced hatch at 2 and a soft one at 1.
// A hatch is reinforced when a reinforcement lies on it when the blast goes off.
func (r *Reader) breacherHatches(timeOf func(int) EntityTime) {
	need := map[string][2]int{"X-Kairos": {2, 4}, "S.E.L.M.A. Aqua Breacher": {1, 2}} // soft, reinforced
	hatches := mapHatches[r.Header.Map.String()]
	type key struct {
		gadget string
		hatch  int
	}
	count := map[key]int{}
	done := map[int]bool{}
	for _, b := range r.Blasts {
		n, ok := need[b.Gadget]
		if !ok || b.Surface == "wall" {
			continue
		}
		for i, p := range hatches {
			if done[i] || math.Hypot(float64(p.X-b.Position.X), float64(p.Y-b.Position.Y)) > 1.0 || abs32(p.Z-b.Position.Z) > 0.8 {
				continue
			}
			k := key{b.Gadget, i}
			count[k]++
			reinforced := false
			for _, e := range r.Entities {
				if e.Type == "reinforcement" && e.Position != nil && e.Placed != nil && e.Placed.Tick <= b.Tick &&
					math.Hypot(float64(e.Position.X-p.X), float64(e.Position.Y-p.Y)) < 1.0 && abs32(e.Position.Z-p.Z) < 0.6 {
					reinforced = true
				}
			}
			threshold, kind := n[0], "soft"
			if reinforced {
				threshold, kind = n[1], "reinforced"
			}
			if count[k] < threshold {
				continue
			}
			done[i] = true
			yes := true
			r.Holes = append(r.Holes, Hole{Surface: b.Surface, Origin: p, Normal: Vec3{0, 0, 1}, U: Vec3{1, 0, 0}, V: Vec3{0, 1, 0},
				Opened: timeOf(b.Tick), Last: timeOf(b.Tick), Gadget: b.Gadget, Classes: map[string]int{}, Class: "other", Basis: "floor",
				Sources: []HoleSource{{Player: b.Player, Operator: b.Operator, Kind: "gadget", Item: b.Gadget}},
				Geometry: &HoleGeometry{Class: "hatchOpen", Fits: "hatchOpen", StudsBroken: &yes, ClassBy: "hatch count rule",
					StudsBy: fmt.Sprintf("%s: %d on a %s hatch", b.Gadget, count[k], kind)}})
		}
	}
}

func joinNote(a, b string) string {
	if a == "" {
		return b
	}
	return a + "; " + b
}

// floorBelow is the highest feet level within 1.5 m of p that lies below it.
func (r *Reader) floorBelow(p Vec3) (float32, bool) {
	bins := map[int]int{}
	for _, m := range r.Movement {
		for _, s := range m.Samples {
			if abs32(s.X-p.X) < 1.5 && abs32(s.Y-p.Y) < 1.5 && s.Z <= p.Z-0.05 {
				bins[int(math.Round(float64(s.Z)/0.05))]++
			}
		}
	}
	best, ok := float32(0), false
	for b, n := range bins {
		if z := float32(b) * 0.05; n >= levelMinSamples && (!ok || z > best) {
			best, ok = z, true
		}
	}
	return best, ok
}

// chargeCrossings are the players passing through the wall plane within chargeCrossReach of the charge
// after it went off: a vault when the feet rise 0.25 m over the floor near the wall.
func (r *Reader) chargeCrossings(h *Hole, floor float32, hasFloor bool) []HoleCrossing {
	var out []HoleCrossing
	for mi := range r.Movement {
		m := &r.Movement[mi]
		S := m.Samples
		k0 := sort.Search(len(S), func(i int) bool { return S[i].Tick >= h.Opened.Tick })
		for k := k0; k+1 < len(S); k++ {
			if S[k+1].Time-S[k].Time > 0.4 {
				continue
			}
			s0, u0, _ := h.wallFrame(Vec3{S[k].X, S[k].Y, S[k].Z})
			s1, u1, _ := h.wallFrame(Vec3{S[k+1].X, S[k+1].Y, S[k+1].Z})
			if s0*s1 >= 0 {
				continue
			}
			a := s0 / (s0 - s1)
			if abs32(u0+a*(u1-u0)) > chargeCrossReach {
				continue
			}
			z := S[k].Z + a*(S[k+1].Z-S[k].Z)
			ref := h.Origin.Z - 1
			if hasFloor {
				ref = floor
			}
			if abs32(z-ref) > 1.6 {
				continue
			}
			peak, st := float32(math.Inf(-1)), S[k].Stance
			for j := max(k-12, 0); j < min(k+13, len(S)); j++ {
				peak = max32(peak, S[j].Z)
				if j >= k-4 && j <= k+4 {
					st = min32(st, S[j].Stance)
				}
			}
			rise := peak - ref
			out = append(out, HoleCrossing{Username: m.Username, Tick: S[k].Tick, Phase: S[k].Phase, Clock: S[k].Clock,
				Vault: rise >= holeVaultBump, Rise: round3(rise), Stance: round3(st)})
		}
	}
	return out
}
