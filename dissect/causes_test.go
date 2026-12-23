package dissect

import "testing"

// A Gu Mine's poison comes every two seconds of the round's clock, whatever the recording's tick rate does, and fire
// burning at the same time does not hide it.
func TestPoisonByTheClock(t *testing.T) {
	ev := func(tick int, clock float64, amount int, cause string) HealthEvent {
		return HealthEvent{Tick: tick, Phase: "action", Clock: clock, Type: "damage", Amount: amount, Cause: cause}
	}
	events := []HealthEvent{ev(28358, 34.95, 3, "gu"), ev(28827, 32.996, 12, ""), ev(28863, 32.852, 12, ""), ev(28908, 32.678, 12, ""), ev(28988, 32.352, 12, ""), ev(29094, 30.88, 12, ""), ev(29153, 28.859, 12, "")}
	events[0].By = "Lesion"
	for i, want := range []string{"gu", "gu", "fire", "fire", "fire", "gu", "gu"} {
		if i == 0 {
			continue
		}
		c := &causeScene{r: &Reader{}, victim: "v", events: events, index: i, ticks: func(s float64) int { return int(s * 240) }}
		cause, by := c.steps()
		if cause != want || want == "gu" && by != "Lesion" {
			t.Errorf("step %d: %q by %q, want %q", i, cause, by, want)
		}
		events[i].Cause, events[i].By = cause, by
	}
}

// The health of a player who joined during the round is theirs, not the one's who left the slot.
func TestJoinedPlayerHoldsSlot(t *testing.T) {
	j := joinedPlayers{list: []joinedPlayer{{"new", 0, 62672}, {"other side", 1, 57000}}, team: map[string]int{"left": 0, "stays": 0}, last: map[string]int{"left": 47000, "stays": 90000}}
	for _, c := range []struct {
		name string
		tick int
		want string
	}{{"left", -1, "left"}, {"left", 50560, ""}, {"left", 56590, "new"}, {"stays", 56590, "stays"}} {
		if got := j.holder(c.name, c.tick); got != c.want {
			t.Errorf("%s at %d: %q, want %q", c.name, c.tick, got, c.want)
		}
	}
}
