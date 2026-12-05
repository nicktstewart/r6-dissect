package dissect

import (
	"reflect"
	"testing"
)

// A Team Deathmatch slot timeline: the opening body, cleared a few ticks after each death and set to a
// new body at each respawn.
func TestSplitLives(t *testing.T) {
	links := []bodyLink{
		{-1, 0xF0000001}, {1000, 0}, {1500, 0xF0000002}, {1500, 0xF0000002}, {4000, 0}, {4600, 0xF0000003},
	}
	want := []bodyLife{{0xF0000001, 0, 1000}, {0xF0000002, 1500, 4000}, {0xF0000003, 4600, -1}}
	if got := splitLives(links); !reflect.DeepEqual(got, want) {
		t.Fatalf("splitLives = %+v, want %+v", got, want)
	}
	if lifeOf(want, 0xF0000002) != 2 || lifeOf(want, 0xF0000009) != 0 {
		t.Fatal("lifeOf")
	}
	// A body named again after a clear continues its life; a new body without a clear ends the life before.
	links = []bodyLink{{10, 0xF0000001}, {20, 0}, {25, 0xF0000001}, {30, 0xF0000002}, {40, 0}}
	want = []bodyLife{{0xF0000001, 10, 30}, {0xF0000002, 30, 40}}
	if got := splitLives(links); !reflect.DeepEqual(got, want) {
		t.Fatalf("splitLives = %+v, want %+v", got, want)
	}
}

// The recording player's slot entries in Team Deathmatch have no 0xFF in the header.
func TestRecordingSlot(t *testing.T) {
	tests := []struct {
		entry string
		want  uint64
		ok    bool
	}{
		{"07 01 17 c0 06 f0 00 00 00 00", 0xF006C017, true},
		{"02 01 00 00 00 00 00 00 00 00", 0, true},
		{"39 01 00 01 01 85 b0 06 f0 00 00 00 00", 0xF006B085, true},
		{"07 00 fc ff db b8 fa 65 c2 31", 0, false},             // mask 0: another player's ID follows
		{"01 08 01 00 00 00 50 db a6 e8 2c 8d 48 11", 0, false}, // not a slot entry
	}
	for _, tt := range tests {
		got, ok := recordingSlot(spaced(t, tt.entry), 0)
		if ok != tt.ok || got != tt.want {
			t.Errorf("recordingSlot(%s) = %#x, %v; want %#x, %v", tt.entry, got, ok, tt.want, tt.ok)
		}
	}
}

// Every life of a track keeps its samples up to its own death, and each sample is numbered with its life.
func TestTrimLives(t *testing.T) {
	r := &Reader{Deaths: []PlayerDeath{{Username: "a", Tick: 995}, {Username: "a", Tick: 3990}}}
	links := bodies{
		owner: map[uint64]int{0xF0000001: 0, 0xF0000002: 0, 0xF0000003: 0},
		lives: map[int][]bodyLife{0: {{0xF0000001, 0, 1000}, {0xF0000002, 1500, 4000}, {0xF0000003, 4600, -1}}},
	}
	s := func(tick int, entity uint64, x float32) MovementSample {
		return MovementSample{Tick: tick, Entity: entity, X: x, Y: 1}
	}
	track := &PlayerMovement{Username: "a", Entity: 0xF0000001, Samples: []MovementSample{
		s(1, 0xF0000001, 1), s(990, 0xF0000001, 2), s(998, 0xF0000001, 3), // after the first death
		s(1500, 0xF0000002, 40), s(1860, 0xF0000002, 10), s(1868, 0xF0000002, 10.1), s(3995, 0xF0000002, 11),
		s(4600, 0xF0000003, 41), s(4610, 0xF0000003, 41.2),
	}}
	r.trimLives(map[uint64]*PlayerMovement{0xF0000001: track}, links)
	var ticks, lives []int
	for _, x := range track.Samples {
		ticks, lives = append(ticks, x.Tick), append(lives, x.Life)
	}
	if !reflect.DeepEqual(ticks, []int{1, 990, 1500, 1860, 1868, 4600, 4610}) || !reflect.DeepEqual(lives, []int{1, 1, 2, 2, 2, 3, 3}) {
		t.Fatalf("samples %v, lives %v", ticks, lives)
	}
	want := []MovementLife{
		{Life: 1, Entity: 0xF0000001, StartTick: 0, EndTick: 1000, DeathTick: 995, DeployTick: 1},
		{Life: 2, Entity: 0xF0000002, StartTick: 1500, EndTick: 4000, DeathTick: 3990, DeployTick: 1860}, // created, then deployed
		{Life: 3, Entity: 0xF0000003, StartTick: 4600, DeployTick: 4600},                                 // deployed where created
	}
	if !reflect.DeepEqual(track.Lives, want) {
		t.Fatalf("lives %+v", track.Lives)
	}
	if track.DeathTick != 0 {
		t.Fatalf("DeathTick %d: the last life did not end in a death", track.DeathTick)
	}
}

// With respawns a death is kept and the respawn restores the health, also when the respawn record only
// holds the state (a one-shot kill from full health sends no health value).
func TestHealthRespawns(t *testing.T) {
	recs := []healthRecord{
		{snapshot: true, props: map[uint32]float64{healthHP: 100, healthMax: 100, healthState: stateHealthy}},
		{tick: 100, props: map[uint32]float64{healthHP: 40}},
		{tick: 200, props: map[uint32]float64{healthHP: 0, healthState: stateDead}},
		{tick: 230, props: map[uint32]float64{healthState: 5}},
		{tick: 600, props: map[uint32]float64{healthState: stateDead}},
		{tick: 660, props: map[uint32]float64{healthState: stateWounded}},
		{tick: 700, props: map[uint32]float64{healthState: stateHealthy, healthHP: 100}},
		{tick: 900, props: map[uint32]float64{healthState: stateDead}}, // headshot from full health
		{tick: 930, props: map[uint32]float64{healthState: 5}},
		{tick: 1400, props: map[uint32]float64{healthState: stateHealthy}},
		{tick: 1430, props: map[uint32]float64{healthHP: 100, healthMax: 100}},
		{tick: 1500, props: map[uint32]float64{healthHP: 70}},
	}
	ph := buildHealth(recs, 50, noClock, true)
	var got []string
	for _, e := range ph.Events {
		got = append(got, e.Type)
	}
	// A death without the health value still leaves 0 health: a lethal damage event of the health left.
	if want := []string{"damage", "damage", "death", "respawn", "damage", "death", "respawn", "damage"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("events %v, want %v", got, want)
	}
	if e := ph.Events[3]; e.Tick != 700 || e.Before != 0 || e.After != 100 {
		t.Fatalf("first respawn %+v", e)
	}
	if e := ph.Events[6]; e.Tick != 1400 || e.After != 100 {
		t.Fatalf("second respawn %+v", e)
	}
	if ph.DeathTick != 0 || ph.Final != 70 || ph.DamageTaken != 230 || ph.Healed != 0 {
		t.Fatalf("health %+v", ph)
	}
}

// Postures of a track with lives end at each life's death and carry the life.
func TestPostureLives(t *testing.T) {
	stand, dead := posture{gait: 2}, posture{state: postureDead}
	tracks := map[uint64]*PlayerMovement{1: {Lives: []MovementLife{
		{Life: 1, Entity: 1, DeathTick: 50}, {Life: 2, Entity: 2, StartTick: 100},
	}}}
	readings := map[uint64][]postureAt{1: {
		{10, stand, 1}, {50, dead, 1}, {60, dead, 1}, {120, stand, 2}, {130, dead, 2},
	}}
	attachPostures(tracks, readings, roundClock{})
	got := tracks[1].Postures
	if len(got) != 4 || got[0].Life != 1 || got[1].State != "dead" || got[1].Life != 1 || got[2].Life != 2 || got[2].Tick != 120 || got[3].State != "dead" {
		t.Fatalf("postures = %+v", got)
	}
}
