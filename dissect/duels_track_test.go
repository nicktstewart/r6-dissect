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
