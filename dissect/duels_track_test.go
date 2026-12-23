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
