package dissect

import (
	"fmt"
	"math"
)

// Openings of thrown and fired gadgets and of Sledge's hammer, from their blasts (blasts.go), by the
// author's answers (research/founder_destruction_answers.md, 2026-10-29), which override online sources
// and replay fits. Blasts of one gadget on one wall spot are grouped (within gadgetSpot horizontally and
// gadgetStack vertically) and counted; the count and the opening's height above the floor below give the
// class. Placed charges are in charges.go.
//
//	Hibana X-KAIROS (any wall)  pellets: up to 9 peek; 10–17 crouch or vault; 18+ walk or vault (#1, #2)
//	Ace S.E.L.M.A.              breaches stacked on the wall (one throw makes 2): 1–2 vault or crouch,
//	                            3+ walkable (#3; horizontal spread does not matter)
//	Sledge's hammer (soft wall) swings: 1 crouch or vault, 2+ walkable (#5)
//	Ash's Breaching Round       walkable; crouch or vault only when placed badly (low or high) (#11)
//	Impact Grenade, Zofia's KS79, Nitro Cell (C4)
//	                            by height: foot, crouch, walk or vault (author rule; #12, #13)
//	Frag Grenade                a prone (foot) hole at best; opens soft hatches (#13)
//	Claymore, Fuze's Cluster Charge, Goyo's Volcán
//	                            peek (#13, #14)
//	Kali's LV Explosive Lance   about a Maverick tap per shot: peek; about 10 shots crouch or vault (#14)
//	Flores's RCE-Ratero         like an impact grenade or smaller: crouch or vault (#14)
//
// "Vault or crouch" is the same opening at a different height on the wall: crouch when its centre is below
// crouchVaultSplit, else vault. "Walk or vault": walk below walkVaultSplit. "Peek" is the sightline band at
// its height. Not in the replay at all: knife, Aruni's and Skopós's punches (1 punch peek, 4 crouch or
// vault, about 8 walk, #10), Maverick's torch (peek until a line is closed, #4), Noor's lance (#15).
const (
	gadgetSpot       = 1.0 // metres along the floor: blasts this close are one opening
	gadgetStack      = 2.2 // metres up the wall: S.E.L.M.A. breaches stack vertically
	crouchVaultSplit = 0.9 // centre height: crouch below, vault above
	walkVaultSplit   = 1.2 // centre height: walk below, vault above
	impactWallMin    = 0.15
	impactFootTop    = 0.35
	impactCrouchTop  = 0.6
	impactWalkTop    = 1.2
)

type gadgetRule struct {
	class      func(count int, height float32) string
	softHatch  bool // opens an unreinforced hatch
	wallsOnly  bool // the hammer: floor hits are never openings (author)
	countLabel string
}

func peekBand(h float32) string {
	switch {
	case h >= holeCrouchBody:
		return "head"
	case h >= 0.6:
		return "crouch"
	}
	return "foot"
}

func crouchOrVault(h float32) string {
	if h < crouchVaultSplit {
		return "crouchWalkable"
	}
	return "vaultable"
}

func impactBands(_ int, h float32) string {
	switch {
	case h < impactFootTop:
		return "foot"
	case h < impactCrouchTop:
		return "crouchWalkable"
	case h < impactWalkTop:
		return "walkable"
	}
	return "vaultable"
}

var gadgetRules = map[string]gadgetRule{
	"X-Kairos": {class: func(n int, h float32) string {
		switch {
		case n >= 18:
			if h < walkVaultSplit {
				return "walkable"
			}
			return "vaultable"
		case n >= 10:
			return crouchOrVault(h)
		}
		return peekBand(h)
	}, countLabel: "pellets"},
	"S.E.L.M.A. Aqua Breacher": {class: func(n int, h float32) string {
		if n >= 3 {
			return "walkable"
		}
		return crouchOrVault(h)
	}, countLabel: "breaches"},
	"Breaching Hammer": {class: func(n int, h float32) string {
		if n >= 2 {
			return "walkable"
		}
		return crouchOrVault(h)
	}, softHatch: true, wallsOnly: true, countLabel: "swings"},
	"Breaching Round": {class: func(_ int, h float32) string {
		switch {
		case h < 0.5:
			return "crouchWalkable"
		case h > 1.5:
			return "vaultable"
		}
		return "walkable"
	}, softHatch: true, countLabel: "rounds"},
	"Impact Grenade":    {class: impactBands, softHatch: true, countLabel: "grenades"},
	"KS79 Lifeline":     {class: impactBands, softHatch: true, countLabel: "grenades"},
	"Nitro Cell":        {class: impactBands, softHatch: true, countLabel: "cells"},
	"Frag Grenade":      {class: func(int, float32) string { return "foot" }, softHatch: true, countLabel: "frags"},
	"Claymore":          {class: func(_ int, h float32) string { return peekBand(h) }, countLabel: "claymores"},
	"Cluster Charge":    {class: func(_ int, h float32) string { return peekBand(h) }, countLabel: "bomblets"},
	"Volcán Canister":   {class: func(_ int, h float32) string { return peekBand(h) }, countLabel: "canisters"},
	"RCE-Ratero Charge": {class: func(_ int, h float32) string { return crouchOrVault(h) }, softHatch: true, countLabel: "charges"},
	"LV Explosive Lance": {class: func(n int, h float32) string {
		if n >= 10 {
			return crouchOrVault(h)
		}
		return peekBand(h)
	}, softHatch: true, countLabel: "shots"},
}

// thrownOpenings adds the openings of gadgetRules' gadgets: one hole per group of blasts on a wall spot,
// and hatchOpen for soft-hatch openers on an unreinforced hatch.
func (r *Reader) thrownOpenings(timeOf func(int) EntityTime, reinforced func(Vec3, int) bool) {
	type group struct {
		gadget  string
		blasts  []Blast
		floor   float32
		surface string
	}
	var groups []*group
	hatches := mapHatches[r.Header.Map.String()]
	hatchDone := map[int]bool{}
	for _, b := range r.Blasts {
		rule, ok := gadgetRules[b.Gadget]
		if !ok || b.Surface == "unknown" {
			continue
		}
		floor, hasFloor := r.floorBelow(b.Position)
		onWall := b.Surface == "wall" && hasFloor && b.Position.Z-floor >= impactWallMin
		if !onWall {
			// floors and ceilings are never passable (author); soft-hatch openers open an unreinforced hatch
			if !rule.softHatch {
				continue
			}
			for i, p := range hatches {
				if hatchDone[i] || math.Hypot(float64(p.X-b.Position.X), float64(p.Y-b.Position.Y)) > 1.0 || abs32(p.Z-b.Position.Z) > 0.8 || r.hatchReinforced(p, b.Tick) {
					continue
				}
				hatchDone[i] = true
				yes := true
				r.Holes = append(r.Holes, Hole{Surface: b.Surface, Origin: p, Normal: Vec3{0, 0, 1}, U: Vec3{1, 0, 0}, V: Vec3{0, 1, 0},
					Opened: timeOf(b.Tick), Last: timeOf(b.Tick), Gadget: b.Gadget, Classes: map[string]int{}, Class: "other", Basis: "floor",
					Sources:  []HoleSource{{Player: b.Player, Operator: b.Operator, Kind: "gadget", Item: b.Gadget}},
					Geometry: &HoleGeometry{Class: "hatchOpen", Fits: "hatchOpen", StudsBroken: &yes, ClassBy: "author rule", StudsBy: b.Gadget + " on a soft hatch"}})
			}
			continue
		}
		var into *group
		for _, g := range groups {
			if g.gadget != b.Gadget {
				continue
			}
			c := g.blasts[0].Position
			if math.Hypot(float64(c.X-b.Position.X), float64(c.Y-b.Position.Y)) < gadgetSpot && abs32(c.Z-b.Position.Z) < gadgetStack {
				into = g
				break
			}
		}
		if into == nil {
			into = &group{gadget: b.Gadget, floor: floor, surface: b.Surface}
			groups = append(groups, into)
		}
		into.blasts = append(into.blasts, b)
	}
	for _, g := range groups {
		rule := gadgetRules[g.gadget]
		var c Vec3
		low := float32(math.Inf(1))
		for _, b := range g.blasts {
			c = add(c, b.Position)
			low = min32(low, b.Position.Z)
		}
		c = scale(c, 1/float32(len(g.blasts)))
		height := c.Z - g.floor
		if g.gadget == "S.E.L.M.A. Aqua Breacher" {
			height = low - g.floor // stacked breaches grow up from the lowest
		}
		first, last := g.blasts[0], g.blasts[len(g.blasts)-1]
		n := len(g.blasts)
		cls := rule.class(n, height)
		ch, fz := round3(height), round3(g.floor)
		broken := cls == "walkable" || cls == "crouchWalkable" || cls == "vaultable"
		h := Hole{Surface: "wall", Origin: c, Opened: timeOf(first.Tick), Last: timeOf(last.Tick), Gadget: g.gadget, Classes: map[string]int{},
			Sources: []HoleSource{{Player: first.Player, Operator: first.Operator, Kind: "gadget", Item: g.gadget, Hits: n}},
			Geometry: &HoleGeometry{Class: cls, Fits: cls, StudsBroken: &broken, ClassBy: "author rule", ChargeHeight: &ch,
				StudsBy: fmt.Sprintf("%s: %d %s", g.gadget, n, rule.countLabel)},
			Evidence: &HoleEvidence{FloorZ: &fz}, Class: "other", Basis: "unused"}
		// the wall's orientation from wall hits nearby
		var s2, c2 float64
		k := 0
		for _, x := range r.DestructionHits {
			if x.Surface == "wall" && x.Target == "" && length(sub(x.Position, c)) < 1.5 {
				a := math.Atan2(float64(x.Normal.Y), float64(x.Normal.X))
				s2, c2, k = s2+math.Sin(2*a), c2+math.Cos(2*a), k+1
			}
		}
		if k == 0 {
			h.Normal, h.U, h.V = Vec3{1, 0, 0}, Vec3{0, 1, 0}, Vec3{0, 0, 1}
			h.Geometry.Note = "wall orientation unknown (no wall hits nearby): no crossings counted"
			r.Holes = append(r.Holes, h)
			continue
		}
		a := math.Atan2(s2, c2) / 2
		h.Normal = Vec3{float32(math.Cos(a)), float32(math.Sin(a)), 0}
		h.U, h.V = cross(Vec3{0, 0, 1}, h.Normal), Vec3{0, 0, 1}
		h.Evidence.Crossings = r.chargeCrossings(&h, g.floor, true)
		for _, x := range h.Evidence.Crossings {
			if !x.Vault {
				h.Class, h.Basis = "rotate", "crossed"
				break
			}
			h.Class, h.Basis = "vaultRotate", "vaulted"
		}
		r.Holes = append(r.Holes, h)
	}
}

// hatchReinforced: a reinforcement lies on the hatch at p by tick. The "hatch cover" entity (8C09105A) is the
// hatch reinforcement itself (docs/FORMAT.md "Hatch reinforcements"): placed by a defender standing on the
// hatch, counted in the team's 10 reinforcements, and only reinforced-hatch breachers open it.
func (r *Reader) hatchReinforced(p Vec3, tick int) bool {
	for _, e := range r.Entities {
		if e.Type == "hatch cover" && e.Position != nil && e.Placed != nil && e.Placed.Tick <= tick &&
			(e.Removed == nil || e.Removed.Tick > tick) &&
			math.Hypot(float64(e.Position.X-p.X), float64(e.Position.Y-p.Y)) < 1.0 && abs32(e.Position.Z-p.Z) < 0.6 {
			return true
		}
		if e.Type == "reinforcement" && e.Position != nil && e.Placed != nil && e.Placed.Tick <= tick &&
			math.Hypot(float64(e.Position.X-p.X), float64(e.Position.Y-p.Y)) < 1.0 && abs32(e.Position.Z-p.Z) < 0.6 {
			return true
		}
	}
	return false
}
