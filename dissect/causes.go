package dissect

import (
	"math"
	"os"
	"sort"
	"strings"
)

// Health causes: who or what each change of health came from (docs/format/health.md#causes). The replay
// names the attacker of the lethal hit only; these rules deduce the rest from shots, blasts, effects and
// gadgets nearby. The rules and most thresholds follow SorrowXXX/r6-rec-reverse (MIT,
// cmd/recexport/deduced.go: damageCauses, healCauses), rebuilt on this parser's records: each damage
// event already has its damage class from the victim's animation table (hitDamage), so gun damage is
// matched to shots and explosive damage to blasts, effects and gadgets.
//
// HealthEvent.Cause is one of: bullet, a blast's gadget (Frag Grenade, Nitro Cell, …), gas, fire,
// barbed_wire, gu, trax, surya_gate, evil_eye, shock_drone, argus_camera, trip_laser, razorbloom, phone,
// hull_charge, thrown_gadget, welcome_mat, entry_denial_device, fall, overheal, oryx_dash, bled_out,
// explosive (explosive damage with no source found); for gains revive and its kinds (revives.go), finka,
// kona, doc. HealthEvent.By is the player it came from, when known.

var gunDamage = map[string]bool{"AR": true, "SMG": true, "LMG": true, "DMR": true, "pistol": true, "shotgun": true, "machine pistol": true}

// causeArea is a gadget or effect that hurts players near it while it is in the world.
type causeArea struct {
	cause   string
	radius  float32
	amounts []int // the damage it deals per step; empty: any
}

var causeAreas = map[string]causeArea{
	"Barbed Wire":              {"barbed_wire", 2, []int{5}},
	"Gu Mine":                  {"gu", 1, []int{3}},
	"Trax Stinger spike":       {"trax", 2, []int{15}},
	"Surya Gate":               {"surya_gate", 2.5, []int{30, 40}},
	"Black Eye":                {"evil_eye", 6, []int{5}},
	"Remote Gas Grenade cloud": {"gas", 4, []int{15}},
	"Volcán fire":              {"fire", 5, []int{12, 14}},
	"Shumikha fire":            {"fire", 5, []int{12, 14}},
	"Capitao effect":           {"fire", 5, []int{12, 14}},
}

func (r *Reader) deduceHealthCauses() {
	if len(r.Health) == 0 {
		return
	}
	whole := r.tickRate()
	tps := whole // while an event is looked at: the rate around it
	ticks := func(s float64) int { return int(math.Round(s * tps)) }
	rateAt := r.tickRateAround(whole)
	team := map[string]int{}
	operator := map[string]string{}
	for _, p := range r.Header.Players {
		team[p.Username], operator[p.Username] = p.TeamIndex, p.Operator.String()
	}
	moves := duelMoves{}
	for _, m := range r.Movement {
		moves[m.Username] = append(moves[m.Username], duelTrack(m, r.views[m.Username])...)
	}
	for name := range moves {
		s := moves[name]
		sort.SliceStable(s, func(a, b int) bool { return s[a].Tick < s[b].Tick })
	}
	shots := make([]Shot, 0, len(r.Shots))
	for _, s := range r.Shots {
		if s.Origin != nil && s.Direction != nil {
			shots = append(shots, s)
		}
	}
	sort.SliceStable(shots, func(a, b int) bool { return shots[a].Tick < shots[b].Tick })
	// where an entity is at a tick, and whether it is in the world then
	entityAt := func(e *WorldEntity, tick int) (Vec3, bool) {
		if e.Placed == nil || e.Position == nil || e.Placed.Tick > tick {
			return Vec3{}, false
		}
		if e.Removed != nil && e.Removed.Tick < tick {
			return Vec3{}, false
		}
		if len(e.Samples) > 0 {
			k := sort.Search(len(e.Samples), func(i int) bool { return e.Samples[i].Tick > tick }) - 1
			if k >= 0 {
				s := e.Samples[k]
				return Vec3{s.X, s.Y, s.Z}, true
			}
		}
		if e.placedAt != (Vec3{}) {
			return e.placedAt, true
		}
		return *e.Position, true
	}
	ownerOf := func(e *WorldEntity) string {
		if e.Owner != "" {
			return e.Owner
		}
		return e.OwnerGuess
	}
	nearestTeammate := func(p string, tick int, within float32) string {
		me, ok := moves.at(p, tick)
		if !ok {
			return ""
		}
		best, bestD := "", within
		for q, t := range team {
			if q == p || t != team[p] {
				continue
			}
			s, ok := moves.at(q, tick)
			if !ok || tick-s.Tick > ticks(1) {
				continue
			}
			if d := length(sub(Vec3{s.X, s.Y, s.Z}, Vec3{me.X, me.Y, me.Z})); d < bestD {
				best, bestD = q, d
			}
		}
		return best
	}
	teamHas := func(p, op string) string {
		for q, t := range team {
			if t == team[p] && operator[q] == op {
				return q
			}
		}
		return ""
	}
	contains := func(xs []int, v int) bool {
		if len(xs) == 0 {
			return true
		}
		for _, x := range xs {
			if x == v {
				return true
			}
		}
		return false
	}

	for hi := range r.Health {
		h := &r.Health[hi]
		v := h.Username
		for ei := range h.Events {
			e := &h.Events[ei]
			tps = rateAt(e.Tick)
			at, ok := moves.at(v, e.Tick)
			if !ok {
				at, ok = moves.at(v, e.Tick+ticks(0.5))
			}
			pos := Vec3{at.X, at.Y, at.Z}
			switch e.Type {
			case "damage":
				scene := &causeScene{r: r, victim: v, moves: moves, pos: pos, events: h.Events, index: ei, team: team, operator: operator, ticks: ticks, ownerOf: ownerOf, entityAt: entityAt}
				r.damageCause(scene, e, v, at, ok, pos, team, operator, shots, ticks, tps, entityAt, ownerOf, contains)
				if os.Getenv("R6_CAUSE_CHECK") != "1" {
					feedCause(e)
				}
			case "revive":
				scene := &causeScene{r: r, victim: v, moves: moves, pos: pos, events: h.Events, index: ei, team: team, operator: operator, ticks: ticks, ownerOf: ownerOf, entityAt: entityAt}
				e.Cause, e.By = scene.revive(nearestTeammate(v, e.Tick, 2))
			case "boost":
				if f := teamHas(v, "Finka"); f != "" {
					e.Cause, e.By = "finka", f
				} else if d := teamHas(v, "Doc"); d != "" {
					e.Cause, e.By = "doc", d
				}
			case "heal":
				for k := range r.Entities {
					x := &r.Entities[k]
					if x.Type != "Kóna Station" || !ok {
						continue
					}
					if p, in := entityAt(x, e.Tick); in && length(sub(p, pos)) < 2.5 {
						e.Cause, e.By = "kona", ownerOf(x)
					}
				}
				if e.Cause == "" {
					if d := teamHas(v, "Doc"); d != "" {
						e.Cause, e.By = "doc", d
					} else if t := teamHas(v, "Thunderbird"); t != "" {
						e.Cause, e.By = "kona", t
					} else if f := teamHas(v, "Finka"); f != "" {
						e.Cause, e.By = "finka", f
					}
				}
			}
		}
	}
	for hi := range r.Health {
		linkDowns(&r.Health[hi], shots, ticks)
	}
}

// feedCauses are the kill feed's names of what the rules call otherwise.
var feedCauses = map[string]string{
	"Razorbloom Shell": "razorbloom", "Entry Denial Device": "entry_denial_device", "Evil Eye": "evil_eye",
	"Remote Gas Grenade": "gas", "Welcome Mat": "welcome_mat", "Barbed Wire": "barbed_wire", "Gu Mine": "gu",
}

// feedCause gives a killing hit the kill feed's own word where the rules say something else. A pipe's fire stays a fire.
func feedCause(e *HealthEvent) {
	if !e.Lethal || e.SourceBy != "feed" || e.WeaponName == "" {
		return
	}
	cause := e.WeaponName
	if WeaponClass(e.WeaponName) != "" {
		cause = "bullet"
	} else if c, ok := feedCauses[e.WeaponName]; ok {
		cause = c
	}
	if e.Cause != cause && !(e.WeaponName == "Gas Pipe" && e.Cause == "fire") {
		e.Cause = cause
	}
}

// linkDowns gives each down what caused it, and a death by bleeding out its whole chain: cause bled_out, with the player
// and the gun of the down. The kill feed has it as an ordinary kill with that gun.
func linkDowns(h *PlayerHealth, shots []Shot, ticks func(float64) int) {
	for di := range h.Downs {
		d := &h.Downs[di]
		var hit, death *HealthEvent
		for ei := range h.Events {
			e := &h.Events[ei]
			switch {
			case e.Type == "damage" && e.Lethal && e.Tick <= d.Tick && d.Tick-e.Tick <= ticks(0.15):
				hit = e
			case e.Type == "death" && e.Tick >= d.Tick && death == nil:
				death = e
			case e.Type == "revive" && d.End == "revived" && absInt(e.Tick-d.EndTick) <= ticks(0.5):
				d.Revive, d.RevivedBy = e.Cause, e.By
			}
		}
		by := d.DownedBy
		if hit != nil {
			d.Cause, d.WeaponName = hit.Cause, hit.WeaponName
			if hit.By != "" {
				by = hit.By
			}
			if hit.Cause == "bullet" {
				for _, s := range shots {
					if s.Username == by && s.Tick >= hit.Tick-ticks(0.5) && s.Tick <= hit.Tick+ticks(duelHitLead) && s.WeaponName != "" {
						d.WeaponName = s.WeaponName
					}
				}
			}
		}
		if d.End == "bledOut" && death != nil {
			death.Cause, death.By, death.WeaponName = "bled_out", by, d.WeaponName
		}
	}
}

func (r *Reader) damageCause(scene *causeScene, e *HealthEvent, v string, at MovementSample, ok bool, pos Vec3, team map[string]int,
	operator map[string]string, shots []Shot, ticks func(float64) int, tps float64,
	entityAt func(*WorldEntity, int) (Vec3, bool), ownerOf func(*WorldEntity) string, contains func([]int, int) bool) {
	source := e.Source
	if os.Getenv("R6_CAUSE_CHECK") == "1" {
		e.Source = "" // deduce lethal hits too, to compare By with the kill feed (research)
		defer func() { e.Source = source }()
	}
	if e.Lethal && e.Source != "" {
		e.By = e.Source
	}
	gun := gunDamage[e.HitDamage]
	explosive := e.HitDamage == "explosive"
	// bullets: the shot whose line passes the victim just before the damage, an enemy first
	if (gun || e.HitDamage == "") && ok {
		lo := sort.Search(len(shots), func(i int) bool { return shots[i].Tick >= e.Tick-ticks(duelHitLag) })
		best, bestScore, bestFriend := "", float32(math.Inf(1)), true
		for k := lo; k < len(shots) && shots[k].Tick <= e.Tick+ticks(duelHitLead); k++ {
			s := shots[k]
			if s.Username == v {
				continue
			}
			miss, along, hit := duelPass(*s.Origin, *s.Direction, at)
			if !hit || !duelReach(miss, along, at) {
				continue
			}
			friend := team[s.Username] == team[v]
			score := miss + float32(math.Abs(float64(e.Tick-s.Tick)))/float32(tps)
			if friend && !bestFriend {
				continue
			}
			if !friend && bestFriend || score < bestScore {
				best, bestScore, bestFriend = s.Username, score, friend
			}
		}
		if best != "" {
			e.Cause = "bullet"
			if e.By == "" {
				e.By = best
			}
			return
		}
		if gun {
			if by := looseShot(shots, e, v, at, team, ticks); by != "" {
				e.Cause = "bullet"
				if e.By == "" {
					e.By = by
				}
				return
			}
			// Behind a shield (Blackbeard, Montagne) a victim's table can still say a gun for fire and blasts.
			defer func() {
				if e.Cause == "" {
					e.Cause = "bullet"
				}
			}()
		}
	}
	if !ok {
		if explosive {
			e.Cause = "explosive"
		}
		return
	}
	// overheal decays 1 a second, and what is left of it can end at once
	if over := e.Before - r.healthMax(v, e.Tick); !e.Lethal && r.healthMax(v, e.Tick) > 0 && over > 0 && e.HitDamage == "" &&
		(e.Amount == 1 || e.Amount == over) {
		e.Cause = "overheal"
		return
	}
	// blasts: 0.3 s before to 0.05 s after, within 6 m
	bestD := float32(6)
	for _, b := range r.Blasts {
		if gun && e.HitSide != "" {
			break // a real bullet beside a blast
		}
		if dt := e.Tick - b.Tick; dt < -ticks(0.05) || dt > ticks(0.3) {
			continue
		}
		if b.Gadget == "Stun Grenade" || b.Gadget == "Candela" || b.Gadget == "Smoke Grenade" {
			continue // they deal no damage
		}
		if d := length(sub(b.Position, pos)); d < bestD {
			bestD = d
			e.Cause, e.By = b.Gadget, b.Player
		}
	}
	if e.Cause != "" {
		if e.Lethal && e.Source != "" {
			e.By = e.Source
		}
		return
	}
	if cause, by := scene.deduce(); cause != "" {
		e.Cause = cause
		if e.By == "" {
			e.By = by
		}
		return
	}
	// gadgets and clouds in the world around the victim, of the other side
	bestD = float32(math.Inf(1))
	for k := range r.Entities {
		x := &r.Entities[k]
		area, known := causeAreas[x.Type]
		if !known || !contains(area.amounts, e.Amount) && !e.Lethal {
			continue
		}
		owner := ownerOf(x)
		if owner != "" && team[owner] == team[v] && owner != v && area.cause != "fire" && area.cause != "gas" {
			continue // fire and gas hurt their own side too
		}
		p, in := entityAt(x, e.Tick)
		if !in {
			continue
		}
		if d := length(sub(p, pos)); d < area.radius && d < bestD {
			bestD, e.Cause = d, area.cause
			if !(e.Lethal && e.Source != "") {
				e.By = owner
			}
		}
	}
	if e.Cause != "" {
		return
	}
	// a gadget that went away just before: Razorbloom (6 m, 0–0.5 s), Dokkaebi's phone (40, 2 m)
	for k := range r.Entities {
		x := &r.Entities[k]
		if x.Removed == nil || x.Position == nil {
			continue
		}
		dt := e.Tick - x.Removed.Tick
		d := length(sub(*x.Position, pos))
		switch {
		case x.Type == "Razorbloom Shell" && dt >= 0 && dt <= ticks(0.5) && d < 6 && team[ownerOf(x)] != team[v]:
			e.Cause = "razorbloom"
		case x.Operator == "Dokkaebi" && e.Amount == 40 && dt >= -ticks(0.7) && dt <= ticks(0.1) && d < 2:
			e.Cause = "phone"
		default:
			continue
		}
		if !(e.Lethal && e.Source != "") {
			e.By = ownerOf(x)
		}
		return
	}
	if e.HitDamage == "" {
		if by := scene.killerShot(); by != "" {
			e.Cause, e.By = "bullet", by
			return
		}
		if by := scene.blindShot(at); by != "" && e.Amount > gasPipeStep {
			e.Cause, e.By = "bullet", by
			return
		}
	}
	// effects of a damaging kind nearby (an explosion with no blast record)
	for _, fx := range r.VisualEffects {
		if fx.Position == nil || fx.Kind != "explosion" {
			continue
		}
		if dt := e.Tick - fx.Tick; dt < -ticks(0.05) || dt > ticks(0.3) {
			continue
		}
		if length(sub(*fx.Position, pos)) < 6 {
			e.Cause = fx.Name
			if strings.EqualFold(fx.Name, "fire") {
				e.Cause = "fire"
			}
			if e.By == "" {
				e.By = fx.Player
			}
			return
		}
	}
	if explosive && e.HitZone == 8 {
		if by := staleShot(shots, e, at, v, team, ticks); by != "" {
			e.Cause = "bullet"
			if e.By == "" {
				e.By = by
			}
			return
		}
	}
	if e.Amount == 5 && operator[v] == "Oryx" {
		e.Cause, e.By = "oryx_dash", v
		return
	}
	if explosive && e.Lethal && e.WeaponName != "" && weaponClasses[e.WeaponName] == "" {
		e.Cause = e.WeaponName // the kill feed's word for it
		return
	}
	if explosive {
		e.Cause = "explosive"
	}
}

// healthMax is a player's maximum health at a tick (0 when unknown).
func (r *Reader) healthMax(player string, tick int) int {
	for _, h := range r.Health {
		if h.Username != player {
			continue
		}
		m := h.Max
		for _, s := range h.Timeline {
			if s.Tick > tick {
				break
			}
			m = s.Max
		}
		return m
	}
	return 0
}
