package dissect

import (
	"encoding/binary"
	"reflect"
	"testing"
)

// animTable returns bytes holding an animation table of schema sc at offset 2 (after its u16 length),
// with the u32 values of fields set at their offsets from the schema hash.
func animTable(sc animSchema, fields map[int]uint32) ([]byte, int) {
	b := make([]byte, 2+int(sc.len1)+8)
	h := 2
	binary.LittleEndian.PutUint16(b, sc.len1)
	binary.LittleEndian.PutUint32(b[h:], sc.hash)
	binary.LittleEndian.PutUint16(b[h+4:], sc.len2)
	for off, v := range fields {
		binary.LittleEndian.PutUint32(b[h+off:], v)
	}
	return b, h
}

func TestReadActionState(t *testing.T) {
	// The reference's offsets count from the end of the hash: Y11S4 category +72, step +84, item +68,
	// pickup +64, observation +100, hands +112, reload +652; Y11S3 +64, +68, +72, +96, +104, +112, +648.
	for _, c := range []struct {
		hash uint32
		offs [7]int
	}{
		{0x1DA01F18, [7]int{72, 84, 68, 64, 100, 112, 652}},
		{0x2405010A, [7]int{64, 68, 72, 96, 104, 112, 648}},
	} {
		sc := animSchemas[c.hash]
		fields := make(map[int]uint32)
		for k, off := range c.offs {
			fields[4+off] = uint32(1000 + k)
		}
		b, h := animTable(sc, fields)
		got, ok := readActionState(b, h, sc)
		want := actionState{category: 1000, step: 1001, item: 1002, pickup: 1003, observe: 1004, hands: 1005, reload: 1006}
		if !ok || got != want {
			t.Errorf("%08X: got %+v (%v), want %+v", c.hash, got, ok, want)
		}
		if _, ok := readActionState(b[:len(b)-12], h, sc); ok {
			t.Errorf("%08X: short table accepted", c.hash)
		}
	}
	if _, ok := readActionState(make([]byte, 800), 2, animSchema{hash: 0x42D554AB, len1: 700}); ok {
		t.Error("schema without a layout accepted")
	}
}

func TestBuildActions(t *testing.T) {
	r := func(tick int, s actionState) actionReading { return actionReading{tick: tick, s: s} }
	list := []actionReading{
		r(10, actionState{}),
		// A Razorbloom Shell throw: take out, hold, release; the kind is cleared before the item id.
		r(20, actionState{category: 1, step: 1, item: 544}),
		r(25, actionState{category: 1, step: 2, item: 544}),
		r(30, actionState{category: 1, step: 3, item: 544}),
		r(32, actionState{category: 0, step: 3, item: 544}),
		r(35, actionState{}),
		// A reinforcement, while looking at nothing; then a reload with rounds left.
		r(40, actionState{category: 8, step: 1, item: 207}),
		r(45, actionState{category: 8, step: 12, item: 207}),
		r(60, actionState{reload: 2, hands: 2}),
		r(70, actionState{}),
		// Looking through a camera, then picking up a drone; still picking it up when the player dies.
		r(80, actionState{observe: 1}),
		r(82, actionState{observe: 2}),
		r(90, actionState{observe: 3}),
		r(95, actionState{pickup: 300}),
	}
	got := buildActions("Alpha", 1, list, map[int]int{0: 100}, roundClock{})
	at := func(tick int) *EntityTime { return &EntityTime{Tick: tick} }
	want := []PlayerAction{
		{Username: "Alpha", TeamIndex: 1, Action: "throw", ItemID: 544, Item: "Razorbloom Shell", Start: EntityTime{Tick: 20}, End: at(35),
			Steps: []ActionStep{{"take_out", 20, 0}, {"hold", 25, 0}, {"release", 30, 0}}, Released: at(30)},
		{Username: "Alpha", TeamIndex: 1, Action: "reinforce", ItemID: 207, Item: "Reinforcement", Start: EntityTime{Tick: 40}, End: at(60),
			Steps: []ActionStep{{"take_out", 40, 0}, {"placing", 45, 0}}},
		{Username: "Alpha", TeamIndex: 1, Action: "reload", Start: EntityTime{Tick: 60}, End: at(70), Steps: []ActionStep{{"partial", 60, 0}}},
		{Username: "Alpha", TeamIndex: 1, Action: "observe", Start: EntityTime{Tick: 82}, End: at(90), Source: actionSourceBody},
		{Username: "Alpha", TeamIndex: 1, Action: "pickup", ItemID: 300, Item: "Drone", Start: EntityTime{Tick: 95}, End: at(100)},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got  %+v\nwant %+v", got, want)
	}

	// Without a death the last action stays open; an unnamed kind is given as its number, and a use that
	// starts without a kind takes the first one set.
	got = buildActions("Bravo", 0, []actionReading{
		r(10, actionState{category: 9, item: 999}),
		r(20, actionState{item: 573}),
		r(21, actionState{category: 11, item: 573, step: 5}),
		r(30, actionState{category: 8, item: 213, step: 12}),
	}, map[int]int{0: 0}, roundClock{})
	if len(got) != 3 || got[0].Action != "9" || got[0].Item != "" || got[1].Action != "ability" ||
		got[1].Steps[0].Step != "5" || got[2].Action != "plant" || got[2].End != nil {
		t.Fatalf("got %+v", got)
	}
}

func TestKeptActionReadings(t *testing.T) {
	list := []actionAt{{tick: 900}, {tick: 10}, {tick: 20}, {tick: 30}, {tick: 40}}
	got, ends := keptActionReadings(&PlayerMovement{DeathTick: 30}, list, false)
	if len(got) != 3 || got[0].tick != 10 || got[2].tick != 30 || ends[0] != 30 {
		t.Fatalf("got %+v, ends %v", got, ends)
	}
	// Team Deathmatch: each body is a life, which ends at its own death.
	track := &PlayerMovement{Lives: []MovementLife{{Life: 1, Entity: 1, DeathTick: 15}, {Life: 2, Entity: 2}}}
	list = []actionAt{{tick: 10, entity: 1}, {tick: 20, entity: 1}, {tick: 30, entity: 2}, {tick: 40, entity: 3}}
	got, ends = keptActionReadings(track, list, false)
	if len(got) != 2 || got[0].life != 1 || got[1].life != 2 || ends[1] != 15 {
		t.Fatalf("lives: got %+v, ends %v", got, ends)
	}
	acts := buildActions("Charlie", 0, []actionReading{
		{tick: 10, s: actionState{category: 1, item: 100}, life: 1},
		{tick: 30, s: actionState{category: 1, item: 100}, life: 2},
	}, ends, roundClock{})
	if len(acts) != 2 || acts[0].End == nil || acts[0].End.Tick != 15 || acts[0].Life != 1 || acts[1].Life != 2 || acts[1].End != nil {
		t.Fatalf("lives: %+v", acts)
	}
}

func TestObservationActions(t *testing.T) {
	put64 := func(b []byte, v uint64) []byte { return binary.LittleEndian.AppendUint64(b, v) }
	var b []byte
	b = append(b, 0x1B)
	b = put64(b, 0xF0000010)
	b = append(b, playerObjectID...)
	b = append(b, playerNameProp...)
	b = append(b, 5, 'D', 'e', 'l', 't', 'a')
	b = append(b, 0x1B)
	b = put64(b, 0xF0000010)
	b = append(b, observationToolsLink...)
	b = put64(b, 0xF0000020)
	b = append(b, 0, 0, 0, 0)
	owners := observationOwners(b)
	if !reflect.DeepEqual(owners, map[uint64]string{0xF0000020: "Delta"}) {
		t.Fatalf("owners %v", owners)
	}
	r := &Reader{}
	r.Header.Players = []Player{{Username: "Delta", TeamIndex: 1}}
	op := func(tick int, hash uint32, v byte) hudOp {
		return hudOp{tick: tick, obj: 0xF0000020, code: 0x23, hash: hash, value: []byte{v}}
	}
	got := r.observationActions([]hudOp{
		op(5, hudIsObservingTool, 0),
		op(10, hudIsObservingTool, 1),
		op(12, hudIsObservingTool, 1),
		op(20, hudIsObservingTool, 0),
		op(30, hudIsObservingPlayer, 1),
		{tick: 31, obj: 0xF0000099, code: 0x23, hash: hudIsObservingPlayer, value: []byte{1}}, // not a player's
	}, owners, roundClock{})
	if len(got) != 2 || got[0].Action != "observe" || got[0].Start.Tick != 10 || got[0].End.Tick != 20 ||
		got[0].TeamIndex != 1 || got[0].Source != actionSourceHUD || got[1].Action != "spectate" || got[1].End != nil {
		t.Fatalf("got %+v", got)
	}
}

func TestApplyLoadoutFlags(t *testing.T) {
	r := &Reader{slotObjects: map[uint64]slotOwner{
		0xF0000001: {owner: "Echo", slot: SlotPrimary, item: 0x516BCDB4},
		0xF0000002: {owner: "Echo", slot: SlotGadget, item: 0x1F1E3979B0},
		0xF0000003: {owner: "Echo", slot: SlotSecondary, item: 0x1234}, // an earlier operator's item
	}}
	r.Header.Players = []Player{{Username: "Echo", Loadout: &Loadout{
		Primary:   newLoadoutItem(0x516BCDB4),
		Gadget:    newLoadoutItem(0x1F1E3979B0),
		Secondary: newLoadoutItem(0x516BCD48),
	}}}
	op := func(obj uint64, hash uint32, v byte) hudOp {
		return hudOp{obj: obj, code: 0x22, hash: hash, value: []byte{v}}
	}
	r.applyLoadoutFlags([]hudOp{
		op(0xF0000001, hudHasOperatorGadgetAttachment, 1),
		op(0xF0000002, hudUseAsEquippedWeapon, 1),
		op(0xF0000002, hudUseAsEquippedWeapon, 0), // the last value counts
		op(0xF0000003, hudHasOperatorGadgetAttachment, 1),
	})
	l := r.Header.Players[0].Loadout
	if !l.Primary.GadgetAttachment || l.Primary.HeldAsWeapon || l.Gadget.HeldAsWeapon || l.Secondary.GadgetAttachment {
		t.Fatalf("primary %+v, gadget %+v, secondary %+v", l.Primary, l.Gadget, l.Secondary)
	}
}

func TestItemNames(t *testing.T) {
	if ItemName(544) != "Razorbloom Shell" || ItemName(207) != "Reinforcement" || ItemName(1) != "" {
		t.Error("ItemName")
	}
	seen := make(map[string]uint32)
	for id, n := range itemNames {
		if n.Name == "" {
			t.Errorf("%d: empty name", id)
		}
		// Only Candela (thrown 123, placed 223) has two ids.
		if other, ok := seen[n.Name]; ok && n.Name != "Candela" {
			t.Errorf("%q is both %d and %d", n.Name, other, id)
		}
		seen[n.Name] = id
	}
}
