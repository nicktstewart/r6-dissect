package dissect

import (
	"math"
	"sort"
)

// Entity deductions (docs/format/entities.md#how-gadgets-end), after SorrowXXX/r6-rec-reverse (MIT,
// cmd/recexport/deduced.go: objectEnds, droppedGadgets, selmaStages), rebuilt on this parser's records:
//
//   - EndCause and EndedBy: for an entity removed while in the world, "shot" when a shot's line ends
//     within 0.6 m of it from 0.6 s before to 0.05 s after (EndedBy the shooter, of either side), the
//     gadget of a blast within 4 m from 0.6 s before to 0.1 s after (EndedBy its player), or "pickedUp"
//     when its owner is within 2 m and nothing else explains it.
//   - DroppedBy: an entity that appears within 1 s of a player's death and 0.5 m of where they died.
//   - Follows: Ace's S.E.L.M.A. goes down and opens the wall a second time; each step is a new strip
//     entity with the same owner, within 0.1 m across, 0.45 to 0.6 m lower and 0.5 to 4.5 s later (about
//     1.1 s in Y11S4 pro rounds; r6-rec-reverse measured 3 to 4.5 s on its own clock). Follows is the
//     entity of the step before.
//
// EndCause "detonated" is a gadget ended by its own blast (a Candela, a cluster charge).

func (r *Reader) deduceEntityEnds() {
	if len(r.Entities) == 0 {
		return
	}
	tps := r.tickRate()
	ticks := func(s float64) int { return int(math.Round(s * tps)) }
	moves := duelMoves{}
	for _, m := range r.Movement {
		moves[m.Username] = append(moves[m.Username], m.Samples...)
	}
	for name := range moves {
		s := moves[name]
		sort.SliceStable(s, func(a, b int) bool { return s[a].Tick < s[b].Tick })
	}
	type end struct {
		tick int
		p    Vec3
		by   string
	}
	var shotEnds []end
	for _, s := range r.Shots {
		if s.Origin == nil || s.Direction == nil || s.Range <= 0 {
			continue
		}
		o, d := *s.Origin, *s.Direction
		shotEnds = append(shotEnds, end{s.Tick, Vec3{o.X + d.X*s.Range, o.Y + d.Y*s.Range, o.Z + d.Z*s.Range}, s.Username})
	}
	sort.Slice(shotEnds, func(a, b int) bool { return shotEnds[a].tick < shotEnds[b].tick })
	type death struct {
		tick int
		p    Vec3
		name string
	}
	var deaths []death
	for _, d := range r.Deaths {
		if s, ok := moves.at(d.Username, d.Tick); ok {
			deaths = append(deaths, death{d.Tick, Vec3{s.X, s.Y, s.Z}, d.Username})
		}
	}
	where := func(e *WorldEntity) Vec3 {
		if e.Position != nil {
			return *e.Position
		}
		return e.placedAt
	}

	for k := range r.Entities {
		e := &r.Entities[k]
		if e.Placed == nil || e.Position == nil || e.Type == "death marker" {
			continue
		}
		p := where(e)
		// dropped at a death
		for _, d := range deaths {
			if dt := e.Placed.Tick - d.tick; dt >= -ticks(1) && dt <= ticks(1) && length(sub(e.placedAt, d.p)) < 0.5 {
				e.DroppedBy = d.name
			}
		}
		if e.Removed == nil {
			continue
		}
		t := e.Removed.Tick
		// shot
		lo := sort.Search(len(shotEnds), func(i int) bool { return shotEnds[i].tick >= t-ticks(0.6) })
		best := float32(0.6)
		for i := lo; i < len(shotEnds) && shotEnds[i].tick <= t+ticks(0.05); i++ {
			if d := length(sub(shotEnds[i].p, p)); d < best {
				best, e.EndCause, e.EndedBy = d, "shot", shotEnds[i].by
			}
		}
		if e.EndCause != "" {
			continue
		}
		// blast
		bestB := float32(4)
		for _, b := range r.Blasts {
			if dt := b.Tick - t; dt < -ticks(0.6) || dt > ticks(0.1) {
				continue
			}
			if d := length(sub(b.Position, p)); d < bestB {
				bestB, e.EndCause, e.EndedBy = d, b.Gadget, b.Player
				if b.Player != "" && b.Player == e.Owner && (b.Operator == e.Operator || e.Operator == "") {
					e.EndCause = "detonated" // its own blast
				}
			}
		}
		if e.EndCause != "" {
			continue
		}
		// picked up by its owner
		if e.Owner != "" {
			if s, ok := moves.at(e.Owner, t); ok && t-s.Tick <= ticks(1) && length(sub(Vec3{s.X, s.Y, s.Z}, p)) < 2 {
				e.EndCause, e.EndedBy = "pickedUp", e.Owner
			}
		}
	}

	// S.E.L.M.A. steps
	var selma []*WorldEntity
	for k := range r.Entities {
		if e := &r.Entities[k]; (e.Type == "S.E.L.M.A." || e.Operator == "Ace") && e.Placed != nil && len(e.Samples) == 0 {
			selma = append(selma, e)
		}
	}
	for _, b := range selma {
		for _, a := range selma {
			if a == b || a.Owner != b.Owner {
				continue
			}
			dt, pa, pb := b.Placed.Tick-a.Placed.Tick, a.placedAt, b.placedAt
			drop := pa.Z - pb.Z
			if dt >= ticks(0.5) && dt <= ticks(4.5) && drop >= 0.45 && drop <= 0.6 &&
				math.Hypot(float64(pa.X-pb.X), float64(pa.Y-pb.Y)) <= 0.1 {
				b.Follows = a.Entity
			}
		}
	}
}
