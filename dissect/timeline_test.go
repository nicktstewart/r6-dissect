package dissect

import (
	"encoding/binary"
	"math"
	"reflect"
	"testing"
)

type tlBuf struct{ b []byte }

func (w *tlBuf) u8(v byte)    { w.b = append(w.b, v) }
func (w *tlBuf) u32(v uint32) { w.b = binary.LittleEndian.AppendUint32(w.b, v) }
func (w *tlBuf) u64(v uint64) { w.b = binary.LittleEndian.AppendUint64(w.b, v) }
func (w *tlBuf) seat(id uint64, side uint32) {
	w.u64(id)
	w.u64(0x4F10B797)
	w.u32(side)
}

func TestDecodeTimelineY11S3(t *testing.T) {
	var w tlBuf
	w.u32(7)
	w.u8(tlKill) // kill
	w.u32(100)
	w.u64(0x516BCC88)
	w.u64(0xF00B1E13)
	w.seat(11, 3)
	w.seat(22, 4)
	w.u8(1)
	w.u8(tlTeamKill)
	w.u32(110)
	w.u64(0x1234)
	w.u64(0xF0000001)
	w.seat(11, 3)
	w.seat(33, 3)
	w.u8(0)
	w.u8(tlSuicide)
	w.u32(120)
	w.u64(0x43DB0502E3)
	w.u64(0xF0000002)
	w.seat(44, 4)
	w.u8(tlDown)
	w.u32(130)
	w.u64(0xF0000003)
	w.seat(11, 3)
	w.seat(55, 4)
	w.u8(tlRevive)
	w.u32(140)
	w.u64(0xF0000004)
	w.seat(66, 4)
	w.seat(55, 4)
	w.u8(tlPhase)
	w.u32(150)
	w.u32(3)
	w.u8(tlDefuser)
	w.u32(160)
	w.seat(11, 3)
	w.u8(2)
	evs, ok := decodeTimelineY11S3(w.b)
	if !ok || len(evs) != 7 {
		t.Fatalf("decodeTimelineY11S3 = %d events, %v", len(evs), ok)
	}
	k := evs[0]
	if k.Kind != tlKill || k.Tick != 100 || k.Weapon != 0x516BCC88 || k.Actor.PlayerID != 11 || k.Target.PlayerID != 22 ||
		k.Target.Side != 4 || !k.Headshot {
		t.Errorf("kill = %+v", k)
	}
	if evs[1].Kind != tlTeamKill || evs[1].Headshot || evs[1].Target.PlayerID != 33 {
		t.Errorf("team kill = %+v", evs[1])
	}
	if s := evs[2]; s.Kind != tlSuicide || s.Target.PlayerID != 44 || s.Actor.PlayerID != 0 || s.Weapon != 0x43DB0502E3 {
		t.Errorf("suicide = %+v", s)
	}
	if d := evs[3]; d.Kind != tlDown || d.Actor.PlayerID != 11 || d.Target.PlayerID != 55 || d.Source != 0xF0000003 {
		t.Errorf("down = %+v", d)
	}
	if r := evs[4]; r.Kind != tlRevive || r.Actor.PlayerID != 66 || r.Target.PlayerID != 55 {
		t.Errorf("revive = %+v", r)
	}
	if p := evs[5]; p.Kind != tlPhase || p.Phase != 3 || p.Tick != 150 {
		t.Errorf("phase = %+v", p)
	}
	if d := evs[6]; d.Kind != tlDefuser || d.Action != 2 || d.Actor.PlayerID != 11 {
		t.Errorf("defuser = %+v", d)
	}
	// Exact reads only: a trailing byte, a cut payload or an unknown kind fail.
	if _, ok := decodeTimelineY11S3(append(append([]byte{}, w.b...), 0)); ok {
		t.Error("trailing byte accepted")
	}
	if _, ok := decodeTimelineY11S3(w.b[:len(w.b)-1]); ok {
		t.Error("cut payload accepted")
	}
	bad := append([]byte{}, w.b...)
	bad[4] = 4
	if _, ok := decodeTimelineY11S3(bad); ok {
		t.Error("unknown kind accepted")
	}
	if evs, ok := decodeTimelineY11S3([]byte{0, 0, 0, 0}); !ok || len(evs) != 0 {
		t.Error("an empty list must read")
	}
}

func y11s2Timeline(withDefuser bool) []byte {
	var w tlBuf
	w.u32(2) // kills
	for i, kind := range []uint32{1, 3} {
		w.u32(uint32(100 + i))
		w.u32(kind)
		w.seat(11, 4)
		w.seat(uint64(22+i), 3)
		w.u64(0x516BCC88)
		w.u64(0xF00B1E13)
		w.u8(byte(1 - i))
	}
	w.u32(1) // downs
	w.u32(200)
	w.seat(11, 4)
	w.seat(55, 3)
	w.u64(0xF0000003)
	w.u32(1) // revives
	w.u32(300)
	w.seat(66, 3)
	w.seat(55, 3)
	w.u64(0xF0000004)
	w.u32(1) // phases
	w.u32(1320)
	w.u32(3)
	if withDefuser {
		w.u32(1)
		w.u32(400)
		w.u32(1)
		w.u64(0xF009E2E0)
		w.seat(11, 4)
	}
	return w.b
}

func TestDecodeTimelineY11S2(t *testing.T) {
	for _, withDefuser := range []bool{false, true} {
		evs, ok := decodeTimelineY11S2(y11s2Timeline(withDefuser))
		want := 5
		if withDefuser {
			want = 6
		}
		if !ok || len(evs) != want {
			t.Fatalf("defuser list %v: %d events, %v", withDefuser, len(evs), ok)
		}
		if evs[0].Kind != tlKill || !evs[0].Headshot || evs[0].Actor.PlayerID != 11 || evs[0].Target.PlayerID != 22 {
			t.Errorf("kill = %+v", evs[0])
		}
		if evs[1].Kind != tlTeamKill || evs[1].Headshot {
			t.Errorf("team kill = %+v", evs[1])
		}
		if evs[2].Kind != tlDown || evs[2].Target.PlayerID != 55 || evs[3].Kind != tlRevive || evs[3].Actor.PlayerID != 66 {
			t.Errorf("down, revive = %+v, %+v", evs[2], evs[3])
		}
		if evs[4].Kind != tlPhase || evs[4].Tick != 1320 || evs[4].Phase != 3 {
			t.Errorf("phase = %+v", evs[4])
		}
		if withDefuser {
			if d := evs[5]; d.Kind != tlDefuser || d.Tick != 400 || d.Action != 1 || d.Actor.PlayerID != 11 || d.Source != 0xF009E2E0 {
				t.Errorf("defuser = %+v", d)
			}
		}
	}
	// Five empty lists (a Y11S2 entry before anything happened) read; the Y11S3 reader rejects them.
	empty := make([]byte, 20)
	if evs, ok := decodeTimelineY11S2(empty); !ok || len(evs) != 0 {
		t.Error("empty Y11S2 lists must read")
	}
	if _, ok := decodeTimelineY11S3(empty); ok {
		t.Error("empty Y11S2 lists must not read as Y11S3")
	}
	if _, ok := decodeTimelineY11S2(y11s2Timeline(true)[:50]); ok {
		t.Error("cut payload accepted")
	}
	if evs, ok := decodeTimelineEntry(y11s2Timeline(true), Y11S2); !ok || len(evs) != 6 {
		t.Error("decodeTimelineEntry must fall back to the Y11S2 layout")
	}
}

func TestDecodeTimelineY11S1(t *testing.T) {
	for _, stride := range []int{57, 41} {
		var w tlBuf
		w.u32(1)
		w.u32(500)
		w.u32(3)
		w.u64(0xF0000001)
		w.u64(11)
		w.u64(22)
		if stride == 57 {
			w.u64(0)
			w.u64(0)
		}
		w.u64(0x516BCC88)
		w.u8(1)
		evs, ok := decodeTimelineY11S1(w.b)
		if !ok || len(evs) != 1 {
			t.Fatalf("stride %d: %v %v", stride, evs, ok)
		}
		e := evs[0]
		if e.Kind != tlTeamKill || e.Tick != 500 || e.Actor.PlayerID != 11 || e.Target.PlayerID != 22 || e.Weapon != 0x516BCC88 || !e.Headshot {
			t.Errorf("stride %d: %+v", stride, e)
		}
		if _, ok := decodeTimelineY11S1(w.b[:len(w.b)-1]); ok {
			t.Errorf("stride %d: cut payload accepted", stride)
		}
	}
}

func TestDedupeTimeline(t *testing.T) {
	a := timelineEvent{Kind: tlKill, Tick: 200, Actor: timelineSeat{PlayerID: 1}, Target: timelineSeat{PlayerID: 2}}
	b := timelineEvent{Kind: tlDown, Tick: 100, Actor: timelineSeat{PlayerID: 1}, Target: timelineSeat{PlayerID: 3}}
	c := timelineEvent{Kind: tlKill, Tick: 300, Actor: timelineSeat{PlayerID: 3}, Target: timelineSeat{PlayerID: 1}}
	// Entries repeat earlier events, and the next block's first entry repeats the last one.
	got := dedupeTimeline([][]timelineEvent{{b}, {b, a}, {b, a}, {b, a, c}})
	if len(got) != 3 || got[0] != b || got[1] != a || got[2] != c {
		t.Fatalf("dedupeTimeline = %+v", got)
	}
}

func frameTablePrefix(frames []uint32, secs []float64, meta [][2]string) []byte {
	var w tlBuf
	w.b = append(w.b, "dissect\x00"...)
	w.u32(8)
	str := func(s string) {
		w.u64(uint64(len(s)))
		w.b = append(w.b, s...)
	}
	str("UNKNOWN")
	w.u32(frames[0])
	w.u32(frames[len(frames)-1])
	w.u64(uint64(len(meta)))
	for _, kv := range meta {
		str(kv[0])
		str(kv[1])
	}
	w.u64(0x7E8A090068C67C)
	w.u32(uint32(len(frames)))
	for i := range frames {
		w.u32(frames[i])
		w.u64(math.Float64bits(secs[i]))
	}
	w.u32(0)
	return w.b
}

func TestParseFrameTable(t *testing.T) {
	b := frameTablePrefix([]uint32{0, 1, 2, 3}, []float64{0, 0.004, 0.008, 0.013},
		[][2]string{{"version", "Y11S4_Alpha05"}, {"teamscore1", "2"}, {"endtime", "1796229848113"}})
	r := &Reader{}
	r.applyFrameTable(b)
	if s, ok := r.TickSeconds(2); !ok || s != 0.008 {
		t.Errorf("TickSeconds(2) = %v, %v", s, ok)
	}
	if _, ok := r.TickSeconds(4); ok {
		t.Error("a tick after the table must not resolve")
	}
	if r.Header.EndTime == nil || r.Header.EndTime.UnixMilli() != 1796229848113 {
		t.Errorf("EndTime = %v", r.Header.EndTime)
	}
	// Frames with gaps interpolate.
	ft, ok := parseFrameTable(frameTablePrefix([]uint32{10, 20}, []float64{1, 2}, nil))
	if !ok {
		t.Fatal("table with gaps did not read")
	}
	if s, ok := ft.at(15); !ok || s != 1.5 {
		t.Errorf("at(15) = %v, %v", s, ok)
	}
	if _, ok := ft.at(9); ok {
		t.Error("a tick before the table must not resolve")
	}
	// Not a container prefix: the header the string reader reads still works, the table is absent.
	if _, ok := parseFrameTable(b[:40]); ok {
		t.Error("cut prefix accepted")
	}
	bad := append([]byte{}, b...)
	bad[8] = 9
	if _, ok := parseFrameTable(bad); ok {
		t.Error("version 9 accepted")
	}
	r = &Reader{}
	r.applyFrameTable(bad)
	if _, ok := r.TickSeconds(0); ok || r.Header.EndTime != nil {
		t.Error("a rejected prefix must leave no table")
	}
}

// timelineReader is a round with three players for the fill tests.
func timelineReader() *Reader {
	return &Reader{Header: Header{Players: []Player{
		{ID: 11, Username: "a", TeamIndex: 0},
		{ID: 22, Username: "b", TeamIndex: 1},
		{ID: 33, Username: "c", TeamIndex: 1},
	}}}
}

func tlEvent(kind byte, tick, actor, target int, weapon string) TimelineEvent {
	names := []string{"a", "b", "c"}
	t := TimelineEvent{Type: timelineTypes[kind], Tick: tick, actorIdx: actor, targetIdx: target, Weapon: weapon,
		raw: timelineEvent{Kind: kind, Tick: uint32(tick)}}
	if actor >= 0 {
		t.Actor = names[actor]
	}
	if target >= 0 {
		t.Target = names[target]
	}
	return t
}

func TestFillFromTimeline(t *testing.T) {
	r := timelineReader()
	r.Timeline = []TimelineEvent{
		tlEvent(tlDown, 990, 0, 1, ""),
		tlEvent(tlRevive, 1500, 2, 1, ""),
		tlEvent(tlKill, 1995, 0, 1, "516BCC88"),
		tlEvent(tlSuicide, 2995, -1, 2, "43DB0502E3"),
	}
	r.MatchFeedback = []MatchUpdate{
		{Type: Death, Username: "b", Tick: 2000}, // the feed row without killer
		{Type: Death, Username: "c", Tick: 3000}, // a suicide stays a death
	}
	r.Health = []PlayerHealth{{Username: "b", Downs: []HealthDown{{Tick: 1000, End: "revived"}}}}
	r.applyTimeline()
	u := r.MatchFeedback[0]
	if u.Type != Kill || u.Username != "a" || u.Target != "b" || u.From != fromTimeline || u.Weapon != "516BCC88" || u.Headshot == nil {
		t.Errorf("filled row = %+v", u)
	}
	if u := r.MatchFeedback[1]; u.Type != Death || u.Username != "c" || u.From != "" {
		t.Errorf("suicide row = %+v", u)
	}
	if d := r.Health[0].Downs[0]; d.DownedBy != "a" || d.DownedByFrom != fromTimeline {
		t.Errorf("down = %+v", d)
	}
	// A down already credited by the scoreboard keeps its value.
	r.Health[0].Downs[0] = HealthDown{Tick: 1000, End: "finished", DownedBy: "c"}
	r.fillDownedBy()
	if d := r.Health[0].Downs[0]; d.DownedBy != "c" || d.DownedByFrom != "" {
		t.Errorf("credited down = %+v", d)
	}
}

func TestTimelineFeedTeamDeathmatch(t *testing.T) {
	r := timelineReader()
	r.Header.MatchType = TeamDeathmatch
	r.Timeline = []TimelineEvent{
		tlEvent(tlPhase, 36, -1, -1, ""),
		tlEvent(tlKill, 1500, 0, 1, "516BCC88"),
		tlEvent(tlKill, 3000, 0, 1, "516BCC88"), // the same victim again after a respawn
		tlEvent(tlKill, 4000, 1, 0, "1234"),
		tlEvent(tlSuicide, 5000, -1, 2, "43DB0502E3"),
	}
	r.Timeline[1].Clock = 444.63
	r.MatchFeedback = []MatchUpdate{
		{Type: Kill, Username: "a", Target: "b", Tick: 1509},
		{Type: Other, Message: "kept"},
	}
	r.ScoreboardRows = []ScoreboardRow{{Username: "b", DeathTicks: []int{1495, 3004}}}
	r.respawnDeaths() // replaces the feed rows and fills every death
	r.applyTimeline()
	type death struct {
		name, killer string
		tick, board  int
		life         int
	}
	var got []death
	for _, d := range r.Deaths {
		got = append(got, death{d.Username, d.Killer, d.Tick, d.ScoreboardTick, d.Life})
	}
	want := []death{{"b", "a", 1495, 1495, 1}, {"b", "a", 3000, 3004, 2}, {"a", "b", 4000, 0, 1}, {"c", "", 5000, 0, 1}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("deaths = %+v, want %+v", got, want)
	}
	var kills, deaths, other int
	for _, u := range r.MatchFeedback {
		switch u.Type {
		case Kill:
			kills++
			if u.From != fromTimeline {
				t.Errorf("kill without From: %+v", u)
			}
		case Death:
			deaths++
		default:
			other++
		}
	}
	if kills != 3 || deaths != 1 || other != 1 {
		t.Fatalf("feed = %+v", r.MatchFeedback)
	}
	if u := r.MatchFeedback[1]; u.Tick != 1500 || u.Time != "7:24" || u.TimeInSeconds != 444 {
		t.Errorf("first kill = %+v", u)
	}
}

// y9s2Timeline mirrors the measured Y9S2 payload shape (SorrowXXX/r6-rec-reverse, MIT,
// format/timeline_seasons_test.go).
func y9s2Timeline() []byte {
	var w tlBuf
	w.u32(0) // leading word
	w.u32(2) // kills
	w.u32(10343)
	w.u32(1)
	w.u64(0xf062e8fa)
	w.u32(3)
	w.u8(1)
	w.u32(11194)
	w.u32(1)
	w.u64(0xf062e8fa)
	w.u32(3)
	w.u8(2)
	w.u32(3) // phases
	for _, p := range [][2]uint32{{2, 1}, {6462, 2}, {20889, 3}} {
		w.u32(p[0])
		w.u32(p[1])
	}
	return w.b
}

func TestDecodeTimelineY9S2(t *testing.T) {
	evs, ok := decodeTimelineY9S2(y9s2Timeline())
	if !ok || len(evs) != 5 {
		t.Fatalf("decodeTimelineY9S2 = %+v, %v", evs, ok)
	}
	if e := evs[1]; e.Kind != tlKill || e.Tick != 11194 || e.Source != 0xf062e8fa || e.Actor.PlayerID != 0 {
		t.Fatalf("kill = %+v", e)
	}
	if e := evs[4]; e.Kind != tlPhase || e.Tick != 20889 || e.Phase != 3 {
		t.Fatalf("phase = %+v", e)
	}
	if evs, ok := decodeTimelineY9S2(make([]byte, 12)); !ok || len(evs) != 0 {
		t.Fatalf("empty payload = %+v, %v", evs, ok)
	}
	full := y9s2Timeline()
	lead := append([]byte{}, full...)
	lead[0] = 1
	for _, p := range [][]byte{lead, full[:0], full[:4], full[:11], full[:20], full[:len(full)-1], append(append([]byte{}, full...), 0)} {
		if _, ok := decodeTimelineY9S2(p); ok {
			t.Fatalf("accepted %d bytes", len(p))
		}
	}
	// Before Y11S1 an entry is tried as Y9S2 first; from Y11S1 on, not at all.
	if evs, ok := decodeTimelineEntry(full, Y9S2); !ok || len(evs) != 5 {
		t.Fatalf("decodeTimelineEntry(Y9S2) = %+v, %v", evs, ok)
	}
	if _, ok := decodeTimelineEntry(full, Y11S2); ok {
		t.Fatal("a Y11S2 build read a Y9S2 payload")
	}
}

// The season layouts must not read each other's payloads.
func TestTimelineSeasonNegativeControls(t *testing.T) {
	y9s2 := y9s2Timeline()
	y11s2 := y11s2Timeline(true)
	var w tlBuf
	w.u32(1)
	w.u32(500)
	w.u32(1)
	w.u64(101)
	w.u64(202)
	w.u64(303)
	w.b = append(w.b, make([]byte, 16)...)
	w.u64(0x516BCC88)
	w.u8(1)
	y11s1 := w.b
	if len(y11s1) != 4+57 {
		t.Fatalf("Y11S1 payload is %d bytes", len(y11s1))
	}
	for name, p := range map[string][]byte{"Y11S1": y11s1, "Y11S2": y11s2} {
		if _, ok := decodeTimelineY9S2(p); ok {
			t.Errorf("Y9S2 decoder read a %s payload", name)
		}
	}
	if _, ok := decodeTimelineY11S2(y9s2); ok {
		t.Error("Y11S2 decoder read a Y9S2 payload")
	}
	if _, ok := decodeTimelineY11S3(y9s2); ok {
		t.Error("Y11S3 decoder read a Y9S2 payload")
	}
	if _, ok := decodeTimelineY11S1(y9s2); ok {
		t.Error("Y11S1 decoder read a Y9S2 payload")
	}
}
