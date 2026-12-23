package dissect

import "testing"

// A player stops at tick 100, turns at 150 and 300 while standing still, and dies at 400.
func TestDuelTrack(t *testing.T) {
	m := PlayerMovement{DeathTick: 400, Samples: []MovementSample{{Tick: 90, X: 1, AimYaw: 5}, {Tick: 100, X: 2, AimYaw: 6}}}
	at := Vec3{X: 2}
	views := []viewSample{{90, Vec3{X: 1}, 5, 0, 1}, {100, at, 6, 0, 1}, {150, at, 40, 1, 1}, {300, at, 80, 2, 0}, {410, at, 0, 0, 0}}
	got := duelMoves{"a": duelTrack(m, views)}
	for _, c := range []struct {
		tick, last int
		yaw        float32
	}{{95, 90, 5}, {120, 100, 6}, {200, 150, 40}, {350, 300, 80}, {500, 300, 80}} {
		s, ok := got.at("a", c.tick)
		if !ok || s.Tick != c.last || s.AimYaw != c.yaw {
			t.Errorf("at %d: got tick %d yaw %v, want %d %v", c.tick, s.Tick, s.AimYaw, c.last, c.yaw)
		}
	}
	if s, _ := got.at("a", 350); s.X != 2 || s.Stance != 0 {
		t.Errorf("standing still: position and stance %v %v", s.X, s.Stance)
	}
}

// A kill, its shot a tick later, and a bullet still in the air: one duel, with the shot that killed and not the last one.
func TestDuelKillBeforeShot(t *testing.T) {
	at := func(x float32) *Vec3 { return &Vec3{X: x, Z: 1.5} }
	yes := true
	r := &Reader{}
	r.Header.Players = []Player{{Username: "a", TeamIndex: 0}, {Username: "b", TeamIndex: 1}}
	r.Movement = []PlayerMovement{
		{Username: "a", Samples: []MovementSample{{Tick: 1, Stance: 1}, {Tick: 2000, Stance: 1}}},
		{Username: "b", DeathTick: 1000, Samples: []MovementSample{{Tick: 990, X: 5, Stance: 1}}},
	}
	dir := &Vec3{X: 1}
	r.Shots = []Shot{
		{Username: "a", Slot: SlotPrimary, WeaponName: "F2", EntityTime: EntityTime{Tick: 1001}, Origin: at(0), Direction: dir},
		{Username: "a", Slot: SlotPrimary, WeaponName: "F2", EntityTime: EntityTime{Tick: 1012}, Origin: at(0), Direction: dir},
	}
	r.Health = []PlayerHealth{{Username: "b", Events: []HealthEvent{{Type: "damage", Tick: 1000, Amount: 100, Lethal: true, HitDamage: "AR", By: "a"}}}}
	r.Deaths = []PlayerDeath{{Username: "b", Tick: 1000}}
	r.MatchFeedback = []MatchUpdate{{Type: Kill, Username: "a", Target: "b", Tick: 1000, Headshot: &yes}}
	r.buildDuels(roundClock{})
	if len(r.Duels) != 1 {
		t.Fatalf("got %d duels, want 1: %+v", len(r.Duels), r.Duels)
	}
	if s := r.Duels[0].Sides[0]; s.Result != "won" || s.Shots != 1 || s.Hits != 1 {
		t.Errorf("got %+v", s)
	}
}

// b is downed by a's shot and bleeds out much later: one duel, won by a, and no second one for the kill.
func TestDuelBleedOut(t *testing.T) {
	r := &Reader{}
	r.Header.Players = []Player{{Username: "a", TeamIndex: 0}, {Username: "b", TeamIndex: 1}}
	r.Movement = []PlayerMovement{
		{Username: "a", Samples: []MovementSample{{Tick: 1, Stance: 1}, {Tick: 9000, Stance: 1}}},
		{Username: "b", DeathTick: 8000, Samples: []MovementSample{{Tick: 990, X: 5, Stance: 1}, {Tick: 7990, X: 5, Stance: -1}}},
	}
	shot := func(tick int) Shot {
		return Shot{Username: "a", Slot: SlotPrimary, WeaponName: "F2", EntityTime: EntityTime{Tick: tick}, Origin: &Vec3{Z: 1.2}, Direction: &Vec3{X: 1}}
	}
	r.Shots = []Shot{shot(1000)}
	r.Health = []PlayerHealth{{Username: "b", Events: []HealthEvent{
		{Type: "damage", Tick: 1000, Amount: 100, Lethal: true, HitDamage: "AR", Cause: "bullet", By: "a"},
		{Type: "down", Tick: 1000}, {Type: "death", Tick: 8000},
	}}}
	r.Deaths = []PlayerDeath{{Username: "b", Tick: 8000}}
	r.MatchFeedback = []MatchUpdate{{Type: Kill, Username: "a", Target: "b", Tick: 8000}}
	r.buildDuels(roundClock{})
	if len(r.Duels) != 1 || r.Duels[0].Sides[0].Result != "won" || r.Duels[0].Sides[0].Shots != 1 || r.Duels[0].Sides[1].Result != "lost" {
		t.Fatalf("got %+v", r.Duels)
	}
}

// A victim's steps of damage and what they must come to.
func TestCauseSteps(t *testing.T) {
	ticks := func(s float64) int { return int(s * 200) }
	jets := []HealthEvent{{Type: "damage", Tick: 100, Amount: 12}, {Type: "damage", Tick: 150, Amount: 12}, {Type: "damage", Tick: 200, Amount: 4, Lethal: true}}
	poison := []HealthEvent{{Type: "damage", Tick: 100, Amount: 3, Cause: "gu", By: "lesion"}, {Type: "damage", Tick: 500, Amount: 12}}
	lone := []HealthEvent{{Type: "damage", Tick: 100, Amount: 12}}
	for _, c := range []struct {
		events []HealthEvent
		from   int
		want   string
	}{{jets, 0, "fire"}, {poison, 1, "gu"}, {lone, 0, ""}} {
		s := causeScene{r: &Reader{}, victim: "v", events: c.events, ticks: ticks}
		for i := c.from; i < len(c.events); i++ {
			s.index = i
			c.events[i].Cause, c.events[i].By = s.steps()
			if c.events[i].Cause != c.want {
				t.Errorf("step %d: got %q, want %q", i, c.events[i].Cause, c.want)
			}
		}
	}
}

// How a downed player got up, by who the timeline names and what is near.
func TestRevive(t *testing.T) {
	ticks := func(s float64) int { return int(s * 200) }
	at := func(e *WorldEntity, _ int) (Vec3, bool) { return *e.Position, true }
	placed := &EntityTime{Tick: 1}
	thing := func(name, owner string) []WorldEntity {
		return []WorldEntity{{Type: name, Owner: owner, Position: &Vec3{}, Placed: placed}}
	}
	for _, c := range []struct {
		name, actor, near string
		after             int
		world             []WorldEntity
		cause, by         string
	}{
		{"teammate", "mate", "mate", 20, nil, "revive", "mate"},
		{"patch", "doc", "", 100, nil, "healing_patch", "doc"},
		{"mat", "v", "", 20, thing("Welcome Mat", "foe"), "welcome_mat", "v"},
		{"station", "v", "mate", 20, thing("Kóna Station", "mate"), "kona", "mate"},
		{"alone", "v", "", 20, nil, "self", "v"},
	} {
		r := &Reader{Entities: c.world, Timeline: []TimelineEvent{{Target: "v", Actor: c.actor, Tick: 1000, raw: timelineEvent{Kind: tlRevive}}}}
		s := causeScene{r: r, victim: "v", ticks: ticks, entityAt: at, ownerOf: func(e *WorldEntity) string { return e.Owner }, index: 1,
			team: map[string]int{"v": 0, "mate": 0, "doc": 0, "foe": 1}, operator: map[string]string{"doc": "Doc"},
			events: []HealthEvent{{Type: "down", Tick: 200}, {Type: "revive", Tick: 1000, After: c.after}}}
		if cause, by := s.revive(c.near); cause != c.cause || by != c.by {
			t.Errorf("%s: got %s by %s, want %s by %s", c.name, cause, by, c.cause, c.by)
		}
	}
}

// Downed by a gun and left to bleed out: the death says so, with who and what downed them; a finished one does not.
func TestBledOutChain(t *testing.T) {
	ticks := func(s float64) int { return int(s * 200) }
	shots := []Shot{{Username: "a", WeaponName: "F2", EntityTime: EntityTime{Tick: 998}}, {Username: "c", WeaponName: "MP5", EntityTime: EntityTime{Tick: 999}}}
	for _, c := range []struct{ end, cause, by, gun string }{{"bledOut", "bled_out", "a", "F2"}, {"finished", "", "", ""}} {
		h := PlayerHealth{Username: "b", Downs: []HealthDown{{Tick: 1000, End: c.end}}, Events: []HealthEvent{
			{Type: "damage", Tick: 1000, Lethal: true, Cause: "bullet", By: "a"}, {Type: "down", Tick: 1000}, {Type: "death", Tick: 9000}}}
		linkDowns(&h, shots, ticks)
		if d := h.Downs[0]; d.Cause != "bullet" || d.WeaponName != "F2" {
			t.Errorf("%s: down %+v", c.end, d)
		}
		if e := h.Events[2]; e.Cause != c.cause || e.By != c.by || e.WeaponName != c.gun {
			t.Errorf("%s: death %+v", c.end, e)
		}
	}
}
