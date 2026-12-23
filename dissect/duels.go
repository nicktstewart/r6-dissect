package dissect

import (
	"math"
	"sort"
)

// Duels: one player against one enemy, for aim and gunfight numbers. There is no line of sight in the
// replay, so a duel starts at the first shot by either at the other, or the first hit or kill between
// them, and ends at a kill between them or after duelGap seconds in which neither shot at or hit the
// other. Each duel is stored once, with one side per player. See docs/format/duels.md.
//
// Shots are the weapons' rounds fired (weapons.go), each with its own trace. A shot is aimed at the enemy
// whose body passes closest to its line (duelMiss); a shot without a trace uses the view held at the shot.
// A hit is a damage event of the victim (health.go) that is not explosive, matched to the enemy shot just
// before it whose line passes the victim; its zone is the victim's hit zone (hitRegion).

// DuelSide is one player's part of a duel.
type DuelSide struct {
	Username    string `json:"username"`
	Operator    string `json:"operator,omitempty"`
	Weapon      string `json:"weapon,omitempty"` // the weapon of this side's first shot in the duel
	WeaponClass string `json:"weaponClass,omitempty"`
	// Result: won (killed the enemy), lost (killed by the enemy), traded (one of them died to a third
	// player during the duel, or both killed each other), open (both alive at the end).
	Result string `json:"result"`
	// State at the start.
	Health int     `json:"health,omitempty"`
	Stance float32 `json:"stance"`
	ADS    bool    `json:"ads,omitempty"`
	Lean   int     `json:"lean,omitempty"`
	Speed  float32 `json:"speed"` // m/s
	// The view against the enemy's head at the start: the angle, and its signed parts (yaw positive when
	// the view is counterclockwise of the head, pitch positive when above it). Absent with no view.
	ViewError *float32 `json:"viewError,omitempty"`
	ViewYaw   float32  `json:"viewYaw,omitempty"`
	ViewPitch float32  `json:"viewPitch,omitempty"`
	// PreAim is the view's angle to the enemy's head duelPreAim seconds before this side's first shot.
	PreAim *float32 `json:"preAim,omitempty"`
	// Shooting in the duel.
	Shots     int      `json:"shots"`              // rounds fired at the enemy
	Hits      int      `json:"hits"`               // damaging hits on the enemy
	HeadHits  int      `json:"headHits,omitempty"` // hits in the head zone, or the kill feed's headshot
	Headshot  bool     `json:"headshot,omitempty"` // killed the enemy with a headshot (kill feed)
	Damage    int      `json:"damage,omitempty"`   // health the enemy lost to this side's hits
	FirstShot *float32 `json:"firstShot,omitempty"`
	FirstHit  *float32 `json:"firstHit,omitempty"` // seconds from the start
	// FirstBullet: this side's first shot in the duel hit the enemy.
	FirstBullet bool `json:"firstBullet,omitempty"`
	ShotFirst   bool `json:"shotFirst,omitempty"`
	HitFirst    bool `json:"hitFirst,omitempty"`
	// Others is the number of this player's other fights (duels with a hit or a kill) overlapping this
	// one, within duelOverlap.
	Others int `json:"others,omitempty"`
	// Alive is the number of this side's team alive at the start, this player included.
	Alive int `json:"alive"`
}

// Duel is one player against one enemy (see the top of this file).
type Duel struct {
	Start    EntityTime  `json:"start"`
	End      EntityTime  `json:"end"`
	OpenedBy string      `json:"openedBy"` // shot, hit or kill
	Distance float32     `json:"distance"` // between the eyes at the start (m)
	Sides    [2]DuelSide `json:"sides"`
}

const (
	duelGap      = 2.0  // seconds without a shot or hit between the two that end a duel
	duelOverlap  = 1.0  // seconds between two duels of a player that still count as at once
	duelRange    = 80.0 // metres: enemies further away are not shot at
	duelMiss     = 0.8  // metres a shot's line may pass from the enemy's body and still be at them
	duelMissGrow = 0.03 // more metres per metre of distance (about 1.7°)
	duelMissLie  = 0.6  // more metres for a body lying down, which reaches about a metre from its position either way
	duelPreAim   = 0.5  // seconds before the first shot for PreAim
	duelHitLag   = 0.5  // seconds a shot may precede the damage event it caused
	duelHitLead  = 0.15 // seconds a damage event may precede its shot (weapons far from the recorder update in batches)
	duelHitLate  = 1.0  // the same for a shot of the damage's own weapon class, when there is none within duelHitLag
	duelStale    = 0.5  // seconds after a player's last movement sample that they still count as present
)

type duelEvent struct {
	tick     int
	from, to int // player indexes
	kind     byte
	weapon   string
	head     bool
	damage   int
	shot     int // index into the duel shots, -1 for none
	headshot bool
}

const (
	duelShot byte = iota
	duelHit
	duelKill
)

type duelMoves map[string][]MovementSample

// duelTrack is a player's samples together with the updates between them that bring only a view, at the last
// position: a body that stands still sends no position, but it is there, and it turns.
func duelTrack(m PlayerMovement, views []viewSample) []MovementSample {
	if len(m.Samples) == 0 {
		return nil
	}
	alive := func(tick int) bool {
		if len(m.Lives) == 0 {
			return m.DeathTick == 0 || tick <= m.DeathTick
		}
		for _, l := range m.Lives {
			end := l.DeathTick
			if end == 0 {
				end = l.EndTick
			}
			if tick >= l.StartTick && (end == 0 || tick <= end) {
				return true
			}
		}
		return false
	}
	out := make([]MovementSample, 0, max(len(m.Samples), len(views)))
	k := 0
	for i, s := range m.Samples {
		out = append(out, s)
		next := math.MaxInt
		if i+1 < len(m.Samples) {
			next = m.Samples[i+1].Tick
		}
		for k < len(views) && views[k].tick <= s.Tick {
			k++
		}
		last := s.Tick
		for ; k < len(views) && views[k].tick < next; k++ {
			v := views[k]
			if v.tick <= last || !alive(v.tick) || v.pos != (Vec3{s.X, s.Y, s.Z}) {
				continue
			}
			last = v.tick
			q := s
			q.Tick, q.AimYaw, q.AimPitch, q.Stance = v.tick, v.yaw, v.pitch, v.stance
			out = append(out, q)
		}
	}
	return out
}

func (m duelMoves) at(player string, tick int) (MovementSample, bool) {
	s := m[player]
	k := sort.Search(len(s), func(i int) bool { return s[i].Tick > tick }) - 1
	if k < 0 {
		return MovementSample{}, false
	}
	return s[k], true
}

func duelHead(s MovementSample) Vec3 { return Vec3{s.X, s.Y, s.Z + eyeHeight(s.Stance)} }

func duelAimDir(yaw, pitch float32) Vec3 {
	y, p := float64(yaw)*math.Pi/180, float64(pitch)*math.Pi/180
	return Vec3{float32(math.Cos(p) * math.Cos(y)), float32(math.Cos(p) * math.Sin(y)), float32(math.Sin(p))}
}

func duelAngle(d, to Vec3) float32 {
	l := length(to)
	if l == 0 {
		return 0
	}
	c := float64(dot(d, to) / l / max32(length(d), 1e-6))
	return float32(math.Acos(math.Max(-1, math.Min(1, c))) * 180 / math.Pi)
}

// duelViewParts gives the angle from a view to a point and its signed heading and pitch parts.
func duelViewParts(yaw, pitch float32, eye, p Vec3) (total, dyaw, dpitch float32) {
	d := sub(p, eye)
	total = duelAngle(duelAimDir(yaw, pitch), d)
	toYaw := float32(math.Atan2(float64(d.Y), float64(d.X)) * 180 / math.Pi)
	toPitch := float32(math.Atan2(float64(d.Z), math.Hypot(float64(d.X), float64(d.Y))) * 180 / math.Pi)
	return total, float32(math.Remainder(float64(yaw-toYaw), 360)), pitch - toPitch
}

// duelPass is how close a line (origin o, unit direction d) passes a standing, crouched or prone body at s:
// the smallest distance to points from 0.3 m above the feet to the eye, and the distance along the line.
func duelPass(o, d Vec3, s MovementSample) (miss, along float32, ok bool) {
	eye := eyeHeight(s.Stance)
	miss = float32(math.Inf(1))
	for _, h := range []float32{0.3, (0.3 + eye) / 2, eye} {
		q := Vec3{s.X, s.Y, s.Z + h}
		t := dot(sub(q, o), d)
		if t <= 0 {
			continue
		}
		p := Vec3{o.X + d.X*t, o.Y + d.Y*t, o.Z + d.Z*t}
		if m := length(sub(q, p)); m < miss {
			miss, along, ok = m, t, true
		}
	}
	return
}

// duelReach reports whether a line that passes the body at s by miss metres, along metres away, is at it.
func duelReach(miss, along float32, s MovementSample) bool {
	most := float32(duelMiss + duelMissGrow*along)
	if s.Stance < -0.5 {
		most += duelMissLie
	}
	return along <= duelRange && miss <= most
}

// duelPosture is the posture change in force at a tick.
func duelPosture(ps []PostureChange, tick int) (PostureChange, bool) {
	k := sort.Search(len(ps), func(i int) bool { return ps[i].Tick > tick }) - 1
	if k < 0 {
		return PostureChange{}, false
	}
	return ps[k], true
}

func (r *Reader) buildDuels(clock roundClock) {
	r.Duels = nil
	players := r.Header.Players
	if len(players) == 0 || len(r.Movement) == 0 || len(r.Shots) == 0 {
		return
	}
	tps := r.tickRate()
	ticks := func(seconds float64) int { return int(math.Round(seconds * tps)) }
	timeOf := func(tick int) EntityTime {
		phase, timer, elapsed := clock.at(tick)
		return EntityTime{Tick: tick, Phase: phase, Clock: timer, Time: elapsed}
	}
	moves := duelMoves{}
	postures := map[string][]PostureChange{}
	for _, m := range r.Movement {
		moves[m.Username] = append(moves[m.Username], duelTrack(m, r.views[m.Username])...)
		postures[m.Username] = append(postures[m.Username], m.Postures...)
	}
	for name := range moves {
		s := moves[name]
		sort.SliceStable(s, func(a, b int) bool { return s[a].Tick < s[b].Tick })
		p := postures[name]
		sort.SliceStable(p, func(a, b int) bool { return p[a].Tick < p[b].Tick })
	}
	index := map[string]int{}
	for i, p := range players {
		index[p.Username] = i
	}
	enemies := func(a, b int) bool { return a != b && players[a].TeamIndex != players[b].TeamIndex }
	// present: a recent movement sample (tracks end at each death)
	present := func(p, tick int) (MovementSample, bool) {
		s, ok := moves.at(players[p].Username, tick)
		return s, ok && tick-s.Tick <= ticks(duelStale)
	}

	// Shots of primaries and secondaries, with their line (trace, else the view).
	type duelShotRec struct {
		player int
		tick   int
		weapon string
		origin Vec3
		dir    Vec3
		line   bool
		loose  bool // the weapon's slot is not known (it may be a gadget): only for a hit named as this player's
		target int
		hit    bool
	}
	var shots []duelShotRec
	for _, s := range r.Shots {
		if s.Slot != SlotPrimary && s.Slot != SlotSecondary && s.Slot != "" {
			continue
		}
		p, ok := index[s.Username]
		if !ok {
			continue
		}
		rec := duelShotRec{player: p, tick: s.Tick, weapon: s.WeaponName, loose: s.Slot == "", target: -1}
		if s.Origin != nil && s.Direction != nil {
			rec.origin, rec.dir, rec.line = *s.Origin, *s.Direction, true
		} else if me, ok := present(p, s.Tick); ok {
			rec.origin, rec.dir, rec.line = duelHead(me), duelAimDir(me.AimYaw, me.AimPitch), true
		}
		shots = append(shots, rec)
	}
	sort.SliceStable(shots, func(a, b int) bool { return shots[a].tick < shots[b].tick })
	missOf := func(k, e int) (float32, bool) {
		s := shots[k]
		if !s.line {
			return 0, false
		}
		them, ok := present(e, s.tick)
		if !ok {
			return 0, false
		}
		miss, along, ok := duelPass(s.origin, s.dir, them)
		if !ok || !duelReach(miss, along, them) {
			return 0, false
		}
		return miss, true
	}

	// Hits: each damaging, non-explosive event takes the closest enemy shot just before it, of the player the
	// event names when it names one (causes.go; a teammate's bullet is no duel).
	type hitRec struct {
		tick, shooter, victim, shot, damage int
		head                                bool
	}
	var hits []hitRec
	var both [][2]int // a shot and another player it also hit (a shotgun's pellets, a bullet through someone)
	for _, h := range r.Health {
		v, ok := index[h.Username]
		if !ok {
			continue
		}
		for _, e := range h.Events {
			if e.Type != "damage" || e.HitDamage == "explosive" || e.Cause != "" && e.Cause != "bullet" {
				continue
			}
			by, named := index[e.By]
			if named && !enemies(by, v) {
				continue
			}
			best, bestScore := -1, float32(math.Inf(1))
			for _, lag := range []float64{duelHitLag, duelHitLate} {
				k := sort.Search(len(shots), func(i int) bool { return shots[i].tick >= e.Tick-ticks(lag) })
				for ; k < len(shots) && shots[k].tick <= e.Tick+ticks(duelHitLead); k++ {
					s := shots[k]
					if !enemies(s.player, v) || named && s.player != by || s.loose && !named {
						continue
					}
					if lag == duelHitLate && (e.HitDamage == "" || WeaponClass(s.weapon) != e.HitDamage) {
						continue
					}
					miss, ok := missOf(k, v)
					if !ok {
						continue
					}
					dt := float32(math.Abs(float64(e.Tick-s.tick))) / float32(tps)
					if score := miss + dt; score < bestScore {
						best, bestScore = k, score
					}
				}
				if best >= 0 {
					break
				}
			}
			if best < 0 {
				continue
			}
			if shots[best].hit && shots[best].target != v {
				both = append(both, [2]int{best, v})
			} else {
				shots[best].target, shots[best].hit = v, true
			}
			head := e.HitRegion == "head" || e.Lethal && e.Headshot
			hits = append(hits, hitRec{e.Tick, shots[best].player, v, best, e.Amount, head})
		}
	}
	// died: a death in the last duelStale seconds before a tick: bullets still in the air are at a body.
	died := func(p, tick int) bool {
		for _, d := range r.Deaths {
			if d.Username == players[p].Username && d.Tick < tick && tick-d.Tick <= ticks(duelStale) {
				return true
			}
		}
		return false
	}
	// Other shots: the enemy whose body the line passes closest.
	for k := range shots {
		if shots[k].target >= 0 || shots[k].loose {
			continue
		}
		best, bestMiss := -1, float32(math.Inf(1))
		for e := range players {
			if !enemies(shots[k].player, e) || died(e, shots[k].tick) {
				continue
			}
			if miss, ok := missOf(k, e); ok && miss < bestMiss {
				best, bestMiss = e, miss
			}
		}
		shots[k].target = best
	}

	firstHits := func(shot, player int) bool {
		for _, h := range hits {
			if h.shot == shot && h.victim == player {
				return true
			}
		}
		return false
	}
	var events []duelEvent
	for k, s := range shots {
		if s.target >= 0 {
			events = append(events, duelEvent{tick: s.tick, from: s.player, to: s.target, kind: duelShot, weapon: s.weapon, shot: k})
		}
	}
	for _, b := range both {
		s := shots[b[0]]
		events = append(events, duelEvent{tick: s.tick, from: s.player, to: b[1], kind: duelShot, weapon: s.weapon, shot: b[0]})
	}
	for _, h := range hits {
		events = append(events, duelEvent{tick: h.tick, from: h.shooter, to: h.victim, kind: duelHit, shot: h.shot,
			weapon: shots[h.shot].weapon, head: h.head, damage: h.damage})
	}
	killer := map[int]int{}
	deathTick := map[int]int{}
	for _, u := range r.MatchFeedback {
		if u.Type != Kill || u.TeamKill {
			continue
		}
		a, okA := index[u.Username]
		v, okV := index[u.Target]
		if !okA || !okV {
			continue
		}
		killer[v], deathTick[v] = a, u.Tick
		if enemies(a, v) {
			hs := u.Headshot != nil && *u.Headshot
			events = append(events, duelEvent{tick: u.Tick, from: a, to: v, kind: duelKill, shot: -1, headshot: hs})
		}
	}
	for _, d := range r.Deaths {
		if p, ok := index[d.Username]; ok {
			if _, seen := deathTick[p]; !seen {
				deathTick[p] = d.Tick
			}
		}
	}
	sort.SliceStable(events, func(a, b int) bool { return events[a].tick < events[b].tick })

	// Downs, with the enemy whose hit it was. The fight is won there: the kill that follows, by a finishing shot or by
	// bleeding out (49 s in the one seen), belongs to it, and shots at the player on the ground are no fight.
	type downRec struct{ tick, until, by int }
	downs := map[int][]downRec{}
	for _, h := range r.Health {
		v, ok := index[h.Username]
		if !ok {
			continue
		}
		by := -1
		for _, e := range h.Events {
			switch e.Type {
			case "damage":
				by = -1
				if a, ok := index[e.By]; ok && e.Lethal && e.Cause == "bullet" && enemies(a, v) {
					by = a
				}
			case "down":
				if by >= 0 {
					downs[v] = append(downs[v], downRec{e.Tick, math.MaxInt, by})
				}
			case "revive", "death":
				if n := len(downs[v]); n > 0 && downs[v][n-1].until == math.MaxInt {
					downs[v][n-1].until = e.Tick
				}
			}
		}
	}
	downedBy := func(v, tick int) (downRec, bool) {
		for _, d := range downs[v] {
			if tick > d.tick+ticks(duelHitLead) && tick <= d.until+ticks(duelHitLead) {
				return d, true
			}
		}
		return downRec{}, false
	}

	// Group per pair.
	type building struct {
		a, b        int
		first, last int
		evs         []duelEvent
		closed      bool
		kill        int // tick of the kill that closed it
	}
	open := map[[2]int]*building{}
	var all []*building
	for _, ev := range events {
		a, b := ev.from, ev.to
		if a > b {
			a, b = b, a
		}
		cur := open[[2]int{a, b}]
		if d, down := downedBy(ev.to, ev.tick); down && d.by == ev.from {
			if ev.kind == duelShot {
				continue
			}
			if ev.kind == duelKill && cur != nil && !cur.closed && cur.first <= d.tick+ticks(duelHitLead) && cur.last >= d.tick-ticks(duelHitLag) {
				cur.evs = append(cur.evs, ev)
				cur.closed, cur.kill = true, ev.tick
				continue
			}
		}
		// Of the same moment as the kill: both killed each other, or the shot or the damage behind the kill, which the
		// replay often has a tick or more after it.
		same := cur != nil && cur.closed && (ev.tick == cur.kill || ev.kind != duelKill && ev.tick-cur.kill <= ticks(duelHitLead))
		if cur == nil || cur.closed && !same || ev.tick-cur.last > ticks(duelGap) {
			cur = &building{a: a, b: b, first: ev.tick}
			open[[2]int{a, b}] = cur
			all = append(all, cur)
		}
		cur.evs = append(cur.evs, ev)
		cur.last = max(cur.last, ev.tick)
		if ev.kind == duelKill {
			cur.closed, cur.kill = true, ev.tick
		}
	}

	duels := make([]Duel, 0, len(all))
	for _, d := range all {
		start, end := d.first, d.last
		pl := [2]int{d.a, d.b}
		duel := Duel{Start: timeOf(start), End: timeOf(end)}
		switch d.evs[0].kind {
		case duelShot:
			duel.OpenedBy = "shot"
		case duelHit:
			duel.OpenedBy = "hit"
		default:
			duel.OpenedBy = "kill"
		}
		var state [2]MovementSample
		var have [2]bool
		for i, p := range pl {
			state[i], have[i] = moves.at(players[p].Username, start)
		}
		if have[0] && have[1] {
			duel.Distance = round3(length(sub(duelHead(state[0]), duelHead(state[1]))))
		}
		firstShot, firstHit, firstShotIdx := [2]int{-1, -1}, [2]int{-1, -1}, [2]int{-1, -1}
		var killed, headshot [2]bool
		for i, p := range pl {
			side := &duel.Sides[i]
			side.Username = players[p].Username
			side.Operator = players[p].Operator.String()
			if have[i] {
				s := state[i]
				side.Stance, side.Speed = s.Stance, round3(s.Speed)
				if pc, ok := duelPosture(postures[side.Username], start); ok {
					side.ADS, side.Lean = pc.ADS, pc.Lean
				}
				if have[1-i] {
					a, y, pt := duelViewParts(s.AimYaw, s.AimPitch, duelHead(s), duelHead(state[1-i]))
					a = round3(a)
					side.ViewError, side.ViewYaw, side.ViewPitch = &a, round3(y), round3(pt)
				}
			}
			side.Health = r.duelHealthAt(side.Username, start)
			for q := range players {
				if players[q].TeamIndex == players[p].TeamIndex {
					if t, dead := deathTick[q]; !dead || t > start {
						side.Alive++
					}
				}
			}
		}
		for _, ev := range d.evs {
			i := 0
			if ev.from == pl[1] {
				i = 1
			}
			side := &duel.Sides[i]
			switch ev.kind {
			case duelShot:
				side.Shots++
				if firstShot[i] < 0 {
					firstShot[i], firstShotIdx[i] = ev.tick, ev.shot
					side.Weapon, side.WeaponClass = ev.weapon, WeaponClass(ev.weapon)
				}
			case duelHit:
				side.Hits++
				if ev.head {
					side.HeadHits++
				}
				side.Damage += ev.damage
				if firstHit[i] < 0 {
					firstHit[i] = ev.tick
				}
			case duelKill:
				killed[i], headshot[i] = true, ev.headshot
			}
		}
		for i := range pl {
			o := 1 - i
			side := &duel.Sides[i]
			if firstShot[i] >= 0 {
				t := round3(float32(firstShot[i]-start) / float32(tps))
				side.FirstShot = &t
				side.FirstBullet = firstHits(firstShotIdx[i], pl[o])
				before, ok1 := moves.at(side.Username, firstShot[i]-ticks(duelPreAim))
				them, ok2 := moves.at(players[pl[o]].Username, firstShot[i]-ticks(duelPreAim))
				if ok1 && ok2 {
					a, _, _ := duelViewParts(before.AimYaw, before.AimPitch, duelHead(before), duelHead(them))
					a = round3(a)
					side.PreAim = &a
				}
			}
			if firstHit[i] >= 0 {
				t := round3(float32(firstHit[i]-start) / float32(tps))
				side.FirstHit = &t
			}
			side.ShotFirst = firstShot[i] >= 0 && (firstShot[o] < 0 || firstShot[i] < firstShot[o])
			side.HitFirst = firstHit[i] >= 0 && (firstHit[o] < 0 || firstHit[i] < firstHit[o])
			side.Headshot = killed[i] && headshot[i]
			if side.Headshot && side.HeadHits == 0 {
				side.HeadHits = 1 // a headshot kill is a head hit even when its damage event was not matched
			}
			switch {
			case killed[i] && killed[o]:
				side.Result = "traded"
			case killed[i]:
				side.Result = "won"
			case killed[o]:
				side.Result = "lost"
			default:
				side.Result = "open"
				for _, q := range pl {
					if t, ok := deathTick[q]; ok && t >= start && t <= end+ticks(duelGap) {
						side.Result = "traded" // one of them died to a third player
					}
				}
			}
		}
		duels = append(duels, duel)
	}
	sort.SliceStable(duels, func(a, b int) bool { return duels[a].Start.Tick < duels[b].Start.Tick })
	// Others counts fights only: duels in which one of the two hit or killed the other.
	fight := func(d Duel) bool {
		for _, s := range d.Sides {
			if s.Hits > 0 || s.Result == "won" || s.Result == "lost" {
				return true
			}
		}
		return false
	}
	for a := range duels {
		for i := range duels[a].Sides {
			name := duels[a].Sides[i].Username
			for b := range duels {
				if a == b || !fight(duels[b]) || duels[b].Start.Tick > duels[a].End.Tick+ticks(duelOverlap) ||
					duels[a].Start.Tick > duels[b].End.Tick+ticks(duelOverlap) {
					continue
				}
				if duels[b].Sides[0].Username == name || duels[b].Sides[1].Username == name {
					duels[a].Sides[i].Others++
				}
			}
		}
	}
	r.Duels = duels
}

// duelHealthAt is a player's health at a tick (0 when unknown).
func (r *Reader) duelHealthAt(player string, tick int) int {
	for _, h := range r.Health {
		if h.Username != player {
			continue
		}
		hp := h.Spawn
		for _, s := range h.Timeline {
			if s.Tick > tick {
				break
			}
			hp = s.Health
		}
		return hp
	}
	return 0
}
