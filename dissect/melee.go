package dissect

import (
	"encoding/binary"
	"os"
	"sort"
)

// Melee swings (knife, Aruni's and Skopós's punches, Azami's kunai) leave no event and no destruction hit;
// the replay has them only as the swing animation in the character's animation graph (animgraph.go).
// A swing adds, for a fixed ~0.84 s, one or both of
//
//   - layer "arms": state node 75F94D30 in slot 0x0B (with B675F36C in slot 0x0A), group header 1.0;
//   - layer "body": a group of two blend nodes 75FC5A8B (header 2.1), with state node B675F36C in slot 0x02.
//
// Both start on the same tick when both are present. See docs/FORMAT.md, "Melee".

const (
	animStateArms  = 0x75F94D30
	animBlendMelee = 0x75FC5A8B
	animSlotArms   = 0xFFFFFF0B
)

type MeleeSwing struct {
	Tick     int     `json:"tick"`  // the swing's first animation update
	Hit      int     `json:"hit"`   // tick + the measured delay to the blade's contact
	End      int     `json:"end"`   // the update that drops the animation
	Phase    string  `json:"phase"` // at Hit
	Clock    float64 `json:"clock"`
	Time     float64 `json:"time"`
	Player   string  `json:"player"`
	Operator string  `json:"operator"`
	// Kind: knife, punch (Aruni's arm), skopos (Skopós's punch), kunai (Azami); the swing itself is the same
	// animation for all of them.
	Kind   string `json:"kind"`
	Layers string `json:"layers"` // arms, body or arms+body
	// View at Hit: feet position, eye height from the stance, view heading and pitch.
	Position *Vec3   `json:"position,omitempty"`
	Eye      *Vec3   `json:"eye,omitempty"`
	Yaw      float32 `json:"yaw"`
	Pitch    float32 `json:"pitch"`
	Stance   float32 `json:"stance"`
	// What the swing hit (meleetarget.go).
	Target *MeleeTarget `json:"target,omitempty"`
	// Confirmed: what the replay itself says the swing hit (a melee kill, knife damage on a barricade).
	Confirmed string `json:"confirmed,omitempty"`
	// Views (R6_MELEE_VIEWS=1, research): every view from 0.5 s before the swing to its end: tick, yaw, pitch.
	Views [][3]float32 `json:"views,omitempty"`
}

// meleeHitDelay is the time from the swing's first animation update to the contact, measured on knife
// damage on barricades and melee kills (research/melee/melee_check.py).
var meleeHitDelay = 0.23

func meleeKind(op string) string {
	switch op {
	case "Aruni":
		return "punch"
	case "Skopos":
		return "skopos"
	case "Azami":
		return "kunai"
	}
	return "knife"
}

func meleeFlags(groups []animGroup) (arms, body bool) {
	for _, g := range groups {
		blends := 0
		for _, n := range g.nodes {
			switch {
			case n.tag == 0x07 && n.typ == animStateArms && len(n.data) == 8 && binary.LittleEndian.Uint32(n.data[4:]) == animSlotArms:
				arms = true
			case n.tag == 0x0B && n.typ == animBlendMelee:
				blends++
			}
		}
		if blends >= 2 {
			body = true
		}
	}
	return
}

// readMelee finds melee swings in the character updates of every tracked body (owners: entity → player).
func (r *Reader) readMelee(tickAt func(int) int, clock roundClock, owners map[uint64]int) {
	type state struct {
		on         bool
		start      int
		arms, body bool
	}
	states := make(map[int]*state)
	tps := r.tickRate()
	deathTick := make(map[string]int)
	for _, d := range r.Deaths {
		deathTick[d.Username] = d.Tick
	}
	var swings []MeleeSwing
	emit := func(p int, s *state, end int) {
		if p < 0 || p >= len(r.Header.Players) {
			return
		}
		pl := r.Header.Players[p]
		if dt, dead := deathTick[pl.Username]; dead && s.start > dt {
			return // the body animates on after death
		}
		layers := "arms"
		if s.body {
			layers = "body"
			if s.arms {
				layers = "arms+body"
			}
		}
		op := pl.Operator.String()
		sw := MeleeSwing{Tick: s.start, End: end, Hit: s.start + int(meleeHitDelay*tps+0.5), Player: pl.Username, Operator: op,
			Kind: meleeKind(op), Layers: layers}
		sw.Phase, sw.Clock, sw.Time = clock.at(sw.Hit)
		swings = append(swings, sw)
	}
	for i := indexFrom(r.b, movementMarker, 12); i >= 0; i = indexFrom(r.b, movementMarker, i+1) {
		p, ok := owners[binary.LittleEndian.Uint64(r.b[i-12:])]
		if !ok || i+6 > len(r.b) {
			continue
		}
		tick := tickAt(i)
		if tick < 0 {
			continue
		}
		end := i + int(binary.LittleEndian.Uint32(r.b[i-4:]))
		groups := animGroups(r.b, i+6, end)
		if groups == nil {
			continue // a layout without the graph: the state holds
		}
		arms, body := meleeFlags(groups)
		s := states[p]
		if s == nil {
			s = &state{}
			states[p] = s
		}
		switch {
		case (arms || body) && !s.on:
			*s = state{on: true, start: tick, arms: arms, body: body}
		case (arms || body) && s.on:
			s.arms, s.body = s.arms || arms, s.body || body
		case s.on:
			emit(p, s, tick)
			s.on = false
		}
	}
	for p, s := range states {
		if s.on {
			emit(p, s, s.start)
		}
	}
	sort.Slice(swings, func(a, b int) bool {
		if swings[a].Tick != swings[b].Tick {
			return swings[a].Tick < swings[b].Tick
		}
		return swings[a].Player < swings[b].Player
	})
	for k := range swings {
		sw := &swings[k]
		if v, ok := r.viewAt(sw.Player, sw.Hit); ok {
			pos, eye := v.pos, v.eye()
			sw.Position, sw.Eye = &pos, &eye
			sw.Yaw, sw.Pitch, sw.Stance = v.yaw, v.pitch, v.stance
		}
	}
	if os.Getenv("R6_MELEE_VIEWS") == "1" {
		for k := range swings {
			sw := &swings[k]
			from := sw.Tick - int(0.5*tps)
			for _, v := range r.views[sw.Player] {
				if v.tick >= from && v.tick <= sw.End {
					sw.Views = append(sw.Views, [3]float32{float32(v.tick), v.yaw, v.pitch})
				}
			}
		}
	}
	r.Melee = swings
	r.confirmMelee(tps)
	r.meleeTargets(tps)
	r.meleeHammer(clock)
	r.meleeSpots()
}

// meleeHammer adds Sledge's hammer impacts (blasts.go: the carried hammer's event with the impact point and
// the surface normal). The hammer is a gadget with its own event and no swing animation in the graph.
func (r *Reader) meleeHammer(clock roundClock) {
	for _, b := range r.Blasts {
		if b.Gadget != "Breaching Hammer" {
			continue
		}
		p := b.Position
		sw := MeleeSwing{Tick: b.Tick, Hit: b.Tick, End: b.Tick, Player: b.Player, Operator: b.Operator, Kind: "hammer", Layers: "event"}
		sw.Phase, sw.Clock, sw.Time = clock.at(b.Tick)
		t := &MeleeTarget{Type: "wall", Point: &p, By: "event"}
		if v, ok := r.viewAt(b.Player, b.Tick); ok {
			pos, eye := v.pos, v.eye()
			sw.Position, sw.Eye = &pos, &eye
			sw.Yaw, sw.Pitch, sw.Stance = v.yaw, v.pitch, v.stance
			t.Distance = length(sub(p, eye))
			// the event's orientation is always upright; the height over the feet tells floor from wall
			switch h := p.Z - pos.Z; {
			case h <= 0.1:
				t.Type = "floor"
			case h >= meleeCeiling-0.3:
				t.Type = "ceiling"
			}
			deathTick := map[string]int{}
			t.Ray = r.castMelee(&sw, r.meleePlan(), deathTick, r.tickRate())
		}
		t.Hole = r.meleeHole(p, b.Tick, r.tickRate())
		sw.Target = t
		r.Melee = append(r.Melee, sw)
	}
	sort.SliceStable(r.Melee, func(a, b int) bool { return r.Melee[a].Tick < r.Melee[b].Tick })
}

// meleeSpots clusters wall and floor swings into spots (a melee-opened section): swings on the same kind of
// surface whose points lie within 0.6 m of each other are linked, chains included (any player, any time).
// Spot numbers the cluster and SpotSwings counts its swings.
func (r *Reader) meleeSpots() {
	var idx []int
	for k := range r.Melee {
		if t := r.Melee[k].Target; t != nil && t.Point != nil && (t.Type == "wall" || t.Type == "floor") {
			idx = append(idx, k)
		}
	}
	parent := make([]int, len(idx))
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
	for i := range idx {
		ti := r.Melee[idx[i]].Target
		for j := i + 1; j < len(idx); j++ {
			tj := r.Melee[idx[j]].Target
			if ti.Type == tj.Type && length(sub(*ti.Point, *tj.Point)) <= 0.6 {
				parent[find(j)] = find(i)
			}
		}
	}
	ids := map[int]int{}
	count := map[int]int{}
	for i, k := range idx {
		root := find(i)
		if _, ok := ids[root]; !ok {
			ids[root] = len(ids)
		}
		id := ids[root]
		r.Melee[k].Target.Spot = &id
		count[id]++
	}
	for k := range r.Melee {
		t := r.Melee[k].Target
		if t != nil && t.Spot != nil {
			t.SpotSwings = count[*t.Spot]
		}
		if t != nil && t.Hole != nil && *t.Hole < len(r.Holes) {
			r.Holes[*t.Hole].Melee++
		}
	}
}

// confirmMelee marks swings that the replay confirms: the swing just before a melee kill by the same
// player, or before knife damage the player dealt to a barricade or panel.
func (r *Reader) confirmMelee(tps float64) {
	byPlayer := make(map[string][]int)
	for k, sw := range r.Melee {
		byPlayer[sw.Player] = append(byPlayer[sw.Player], k)
	}
	mark := func(player string, tick int, what string) {
		best := -1
		for _, k := range byPlayer[player] {
			sw := r.Melee[k]
			if sw.Tick <= tick && float64(tick-sw.Tick) <= 1.0*tps && (best < 0 || sw.Tick > r.Melee[best].Tick) {
				best = k
			}
		}
		if best >= 0 && r.Melee[best].Confirmed == "" {
			r.Melee[best].Confirmed = what
		}
	}
	for _, f := range r.MatchFeedback {
		if f.Type == Kill && meleeWeapons[f.Weapon] {
			mark(f.Username, f.Tick, "kill")
		}
	}
	for _, d := range r.Damage {
		if d.DamageType == knifeDamageType && d.SourceOwner != "" {
			mark(d.SourceOwner, d.Tick, "damage:"+d.TargetType)
		}
	}
}

const knifeDamageType = "F1A5C282"

var meleeWeapons = map[string]bool{"B8B88AD5": true, "5814BDE662": true}
