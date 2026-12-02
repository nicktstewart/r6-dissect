package dissect

import (
	"encoding/binary"
	"math"
	"testing"
)

type hp = map[uint32]float64

func recAt(tick int, props hp) healthRecord { return healthRecord{tick: tick, props: props} }
func snap(props hp) healthRecord          { return healthRecord{snapshot: true, props: props} }

func noClock(tick int) (string, float64) { return "action", 0 }

func events(ph PlayerHealth) []string {
	var out []string
	for _, e := range ph.Events {
		out = append(out, e.Type)
	}
	return out
}

func TestHealthAttackerStaleSnapshot(t *testing.T) {
	// the attacker's file opens with last round's state (dead), the prep reset follows
	recs := []healthRecord{
		snap(hp{healthHP: 0, healthMax: 110, healthState: stateWounded}),
		recAt(100, hp{healthHP: 125, healthMax: 125, healthState: stateHealthy}),
		recAt(600, hp{healthHP: 89, healthTrail: 1}),
		recAt(610, hp{healthHP: 0, healthState: stateDead}),
	}
	ph := buildPlayerHealth(recs, 500, noClock)
	if ph.Spawn != 125 || ph.Max != 125 || ph.DamageTaken != 125 || ph.DeathTick != 610 {
		t.Fatalf("spawn %d max %d damage %d death %d", ph.Spawn, ph.Max, ph.DamageTaken, ph.DeathTick)
	}
	if ph.Timeline[0].Tick != 100 || ph.Timeline[0].Health != 125 {
		t.Fatalf("first sample %+v", ph.Timeline[0])
	}
	if len(ph.Events) != 3 || !ph.Events[1].Lethal || ph.Events[1].Amount != 89 {
		t.Fatalf("events %+v", ph.Events)
	}
}

func TestHealthHeadshotWithoutValue(t *testing.T) {
	// a headshot record holds only the state
	recs := []healthRecord{snap(hp{healthHP: 110, healthMax: 110}), recAt(700, hp{healthState: stateDead})}
	ph := buildPlayerHealth(recs, 500, noClock)
	if ph.DamageTaken != 110 || ph.Final != 0 || ph.Timeline[len(ph.Timeline)-1].Health != 0 || !ph.Events[0].Lethal {
		t.Fatalf("%+v", ph)
	}
}

func TestHealthTrailSplitsMergedHits(t *testing.T) {
	// 110 -> 66 with trail 0.8: two hits, 110 -> 88 -> 66
	recs := []healthRecord{snap(hp{healthHP: 110, healthMax: 110}), recAt(600, hp{healthHP: 66, healthTrail: 0.8})}
	ph := buildPlayerHealth(recs, 500, noClock)
	if len(ph.Events) != 2 || ph.Events[0].After != 88 || ph.Events[1].Amount != 22 || ph.DamageTaken != 44 {
		t.Fatalf("%+v", ph.Events)
	}
}

func TestHealthBoostDecayIsNotDamage(t *testing.T) {
	recs := []healthRecord{
		snap(hp{healthHP: 110, healthMax: 110}),
		recAt(600, hp{healthHP: 130, healthState: stateBoosted}),
		recAt(630, hp{healthHP: 129}),
		recAt(660, hp{healthHP: 128}),
		recAt(700, hp{healthHP: 95, healthState: stateHealthy, healthTrail: 128.0 / 110}),
	}
	ph := buildPlayerHealth(recs, 500, noClock)
	if ph.DamageTaken != 33 || ph.Healed != 20 {
		t.Fatalf("damage %d healed %d %v", ph.DamageTaken, ph.Healed, events(ph))
	}
}

func TestHealthReviveIsPendingUntilHealthRises(t *testing.T) {
	recs := []healthRecord{
		snap(hp{healthHP: 100, healthMax: 100}),
		recAt(600, hp{healthHP: 0, healthState: stateDowned}),
		recAt(640, hp{healthBleed: 0.1}),
		recAt(800, hp{healthState: stateWounded}), // revive started, health still 0
		recAt(805, hp{healthHP: 20}),
	}
	ph := buildPlayerHealth(recs, 500, noClock)
	if len(ph.Downs) != 1 || ph.Downs[0].End != "revived" || ph.Downs[0].EndTick != 800 || ph.DeathTick != 0 {
		t.Fatalf("%+v", ph.Downs)
	}
	if got := events(ph); len(got) != 3 || got[2] != "revive" {
		t.Fatalf("%v", got)
	}
}

func TestHealthDownFinishedThroughTransientWounded(t *testing.T) {
	// a downed player's state passes through wounded on the kill feed's tick, then dead
	recs := []healthRecord{
		snap(hp{healthHP: 100, healthMax: 100}),
		recAt(600, hp{healthHP: 16, healthState: stateWounded}),
		recAt(610, hp{healthState: stateDowned}),
		recAt(900, hp{healthState: stateWounded}),
		recAt(904, hp{healthState: stateDead}),
	}
	ph := buildPlayerHealth(recs, 500, noClock)
	if len(ph.Downs) != 1 || ph.Downs[0].End != "finished" || ph.Downs[0].EndTick != 900 || ph.DeathTick != 904 {
		t.Fatalf("%+v death %d", ph.Downs, ph.DeathTick)
	}
	if ph.DamageTaken != 100 || !ph.Events[1].Lethal {
		t.Fatalf("%+v", ph.Events)
	}
}

func TestHealthRookArmor(t *testing.T) {
	recs := []healthRecord{
		snap(hp{healthHP: 110, healthMax: 110}),
		recAt(300, hp{healthHP: 135, healthMax: 135}), // armor in prep
		recAt(600, hp{healthHP: 100}),
		recAt(610, hp{healthHP: 0, healthMax: 110, healthState: stateDead}),
	}
	ph := buildPlayerHealth(recs, 500, noClock)
	if ph.Spawn != 135 || ph.Max != 135 || ph.DamageTaken != 135 || events(ph)[0] != "armor" {
		t.Fatalf("spawn %d damage %d %v", ph.Spawn, ph.DamageTaken, events(ph))
	}
}

func TestHealthUndoneDeath(t *testing.T) {
	// the whole team dead for one tick and healthy the next, in a round without kills
	recs := []healthRecord{snap(hp{healthHP: 125, healthMax: 125}), recAt(943, hp{healthState: stateDead}), recAt(944, hp{healthState: stateHealthy})}
	ph := buildPlayerHealth(recs, 500, noClock)
	if ph.DeathTick != 0 || len(ph.Events) != 0 || ph.Final != 125 || ph.DamageTaken != 0 {
		t.Fatalf("%+v", ph)
	}
}

func TestHealthKonaRegenMerged(t *testing.T) {
	recs := []healthRecord{snap(hp{healthHP: 110, healthMax: 110}), recAt(600, hp{healthHP: 70})}
	for i, v := 0, 90; v <= 95; i, v = i+1, v+1 {
		recs = append(recs, recAt(700+10*i, hp{healthHP: float64(v)}))
	}
	ph := buildPlayerHealth(recs, 500, noClock)
	if got := events(ph); len(got) != 2 || ph.Events[1].Amount != 25 || ph.Events[1].EndTick != 750 {
		t.Fatalf("%+v", ph.Events)
	}
}

func TestReadHealthRecords(t *testing.T) {
	put64 := func(b []byte, v uint64) []byte { return binary.LittleEndian.AppendUint64(b, v) }
	put32 := func(b []byte, v uint32) []byte { return binary.LittleEndian.AppendUint32(b, v) }
	var b []byte
	// player object and its name
	b = append(b, 0x1B)
	b = put64(b, 0xF0000010)
	b = append(b, playerObjectID...)
	b = append(b, playerNameProp...)
	b = append(b, 4, 'n', 'i', 'c', 'k')
	// health link
	b = append(b, 0x1B)
	b = put64(b, 0xF0000010)
	b = append(b, healthLink...)
	b = put64(b, 0xF0000020)
	// a tick block holding a record: health 87 and the fraction
	var body []byte
	body = append(body, 0x23)
	body = put64(body, 0xF0000020)
	body = put32(body, healthHP)
	body = append(body, 4)
	body = put32(body, 87)
	body = append(body, 0x22)
	body = put32(body, healthFraction)
	body = append(body, 4)
	body = put32(body, math.Float32bits(0.791))
	body = append(body, 0x00)
	b = put32(b, 4321)
	b = put32(b, uint32(len(body)))
	b = put32(b, 0)
	b = append(b, body...)
	r := &Reader{b: b, Header: Header{Players: []Player{{Username: "nick"}}}}
	recs := r.readHealthRecords()["nick"]
	if len(recs) != 1 || recs[0].tick != 4321 || recs[0].props[healthHP] != 87 || math.Abs(recs[0].props[healthFraction]-0.791) > 1e-6 {
		t.Fatalf("%+v", recs)
	}
}
