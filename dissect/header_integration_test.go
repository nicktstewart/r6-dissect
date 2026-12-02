package dissect

import (
	"encoding/binary"
	"os"
	"path/filepath"
	"testing"
)

func TestY11S2HeaderPlayersFromReplayHeader(t *testing.T) {
	matches, err := filepath.Glob(filepath.Join("..", "test-files", "Match-2026-07-06_*", "*.rec"))
	if err != nil {
		t.Fatal(err)
	}
	if len(matches) == 0 {
		t.Skip("no Match-2026-07-06 replay files in ../test-files (local replays, not in the repository)")
	}

	for _, replay := range matches {
		t.Run(filepath.Base(replay), func(t *testing.T) {
			f, err := os.Open(replay)
			if err != nil {
				t.Fatal(err)
			}
			defer f.Close()

			r, err := NewReader(f)
			if !Ok(err) {
				t.Fatalf("NewReader() error = %v", err)
			}
			if r == nil {
				t.Fatal("NewReader() returned nil reader")
			}
			if got, want := len(r.Header.Players), 10; got != want {
				t.Fatalf("header player count = %d, want %d", got, want)
			}
			for i, player := range r.Header.Players {
				if player.Username == "" {
					t.Fatalf("Header.Players[%d].Username is empty", i)
				}
				if player.RoleName != "" && player.Operator == 0 {
					t.Fatalf("Header.Players[%d].Operator is zero for roleName %q", i, player.RoleName)
				}
			}
		})
	}
}

func TestY11S2HeaderOperatorsFromRoleMarkers(t *testing.T) {
	replay := filepath.Join("..", "test-files", "Match-2026-07-06_20-13-55-24040", "Match-2026-07-06_20-13-55-24040-R01.rec")
	skipWithoutLocalReplay(t, replay)
	f, err := os.Open(replay)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()

	r, err := NewReader(f)
	if !Ok(err) {
		t.Fatalf("NewReader() error = %v", err)
	}

	want := map[string]Operator{
		"Ch4inon":         Azami,
		"H031PON":         Valkyrie,
		"smoking_man_T.K": Smoke,
		"Kyou.TARO":       Alibi,
		"AziStyle":        Ela,
		"Mori.CU":         Ace,
		"yoshiko.BME":     Twitch,
		"shiro_the_neko":  Blackbeard,
		"Otyakururu_":     Flores,
		"NotS.ujufdn.LV":  Nomad,
	}
	for _, player := range r.Header.Players {
		if got, ok := want[player.Username]; ok && player.Operator != got {
			t.Fatalf("%s operator = %v, want %v", player.Username, player.Operator, got)
		}
	}

	if err := r.Read(); !Ok(err) {
		t.Fatalf("Read() error = %v", err)
	}
	for _, player := range r.Header.Players {
		if got, ok := want[player.Username]; ok && player.Operator != got {
			t.Fatalf("%s operator after Read() = %v, want %v", player.Username, player.Operator, got)
		}
	}
}

func TestY11S2MatchFeedbackFromReplayEvents(t *testing.T) {
	replay := filepath.Join("..", "test-files", "Match-2026-07-06_20-13-55-24040", "Match-2026-07-06_20-13-55-24040-R01.rec")
	skipWithoutLocalReplay(t, replay)
	f, err := os.Open(replay)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()

	r, err := NewReader(f)
	if !Ok(err) {
		t.Fatalf("NewReader() error = %v", err)
	}
	if err := r.Read(); !Ok(err) {
		t.Fatalf("Read() error = %v", err)
	}
	if got, want := len(r.Header.Players), 10; got != want {
		t.Fatalf("player count after Read() = %d, want %d", got, want)
	}

	kills := r.KillsAndDeaths()
	if len(kills) == 0 {
		t.Fatal("expected Y11S2 kill/death match feedback, got none")
	}
	if len(kills) > 10 {
		t.Fatalf("Y11S2 kill/death feedback count = %d, want plausible 5v5 count", len(kills))
	}
	for _, update := range kills {
		if update.Type != Kill {
			t.Fatalf("unexpected feedback type %v in kill/death list", update.Type)
		}
		killerIdx := r.PlayerIndexByUsername(update.Username)
		targetIdx := r.PlayerIndexByUsername(update.Target)
		if killerIdx < 0 || targetIdx < 0 {
			t.Fatalf("unresolved kill pair: %q -> %q", update.Username, update.Target)
		}
		if r.Header.Players[killerIdx].TeamIndex == r.Header.Players[targetIdx].TeamIndex {
			t.Fatalf("same-team kill pair parsed: %q -> %q", update.Username, update.Target)
		}
	}
}

// feedRowBytes builds a Y11S2 kill feed row: 0x23 [u64 row entity] marker [u32 0] then the killer and
// victim name properties and the headshot flag.
func feedRowBytes(entity uint64, killer, victim string, headshot byte) []byte {
	b := []byte{0x23}
	b = binary.LittleEndian.AppendUint64(b, entity)
	b = append(b, feedRowMarker...)
	b = append(b, 0, 0, 0, 0)
	prop := func(hash uint32, v []byte) {
		b = append(b, 0x22)
		b = binary.LittleEndian.AppendUint32(b, hash)
		b = append(b, byte(len(v)))
		b = append(b, v...)
	}
	prop(feedKiller, []byte(killer))
	prop(feedVictim, []byte(victim))
	prop(feedHeadshot, []byte{headshot})
	return append(b, 0, 0, 0, 0)
}

func readFeedRowAt(r *Reader, row []byte) error {
	start := len(r.b)
	r.b = append(r.b, row...)
	r.offset = start + 9 + len(feedRowMarker)
	return readY11S2FeedRow(r)
}

func TestY11S2FeedRowRecordsDeathWithoutKiller(t *testing.T) {
	r := &Reader{
		time:    42,
		timeRaw: "0:42",
		Header: Header{
			CodeVersion: Y11S2,
			Players: []Player{
				{Username: "target-player", TeamIndex: 0},
				{Username: "other-player", TeamIndex: 1},
			},
		},
	}
	if err := readFeedRowAt(r, feedRowBytes(0xF0000001, "", "target-player", 0)); err != nil {
		t.Fatal(err)
	}
	if got, want := len(r.MatchFeedback), 1; got != want {
		t.Fatalf("match feedback count = %d, want %d", got, want)
	}
	update := r.MatchFeedback[0]
	if update.Type != Death || update.Username != "target-player" || update.Target != "" {
		t.Fatalf("death-only update = %#v", update)
	}
}

func TestY11S2FeedRowKillHeadshotAndRepeats(t *testing.T) {
	r := &Reader{
		Header: Header{
			CodeVersion: Y11S2,
			Players: []Player{
				{Username: "killer-player", TeamIndex: 0},
				{Username: "target-player", TeamIndex: 1},
			},
		},
	}
	row := feedRowBytes(0xF0000002, "killer-player", "target-player", 1)
	// The row is sent again when its display fields change; that is not a second kill.
	for i := 0; i < 2; i++ {
		if err := readFeedRowAt(r, row); err != nil {
			t.Fatal(err)
		}
	}
	if got, want := len(r.MatchFeedback), 1; got != want {
		t.Fatalf("match feedback count = %d, want %d", got, want)
	}
	u := r.MatchFeedback[0]
	if u.Type != Kill || u.Username != "killer-player" || u.Target != "target-player" || u.Headshot == nil || !*u.Headshot {
		t.Fatalf("kill update = %#v", u)
	}
	if u.offset != 9 {
		t.Fatalf("row offset = %d, want 9 (the marker)", u.offset)
	}
}

// feedRowWithTeams is feedRowBytes with the killer and victim team properties (side as the recording
// player sees it, 1 or 2; 0 for no killer) before the headshot flag's terminator.
func feedRowWithTeams(entity uint64, killer string, killerTeam byte, victim string, victimTeam byte) []byte {
	b := feedRowBytes(entity, killer, victim, 0)
	b = b[:len(b)-4]
	for _, p := range []struct {
		hash uint32
		team byte
	}{{feedKillerTeam, killerTeam}, {feedVictimTeam, victimTeam}} {
		b = append(b, 0x22)
		b = binary.LittleEndian.AppendUint32(b, p.hash)
		b = append(b, 4, p.team, 0, 0, 0)
	}
	return append(b, 0, 0, 0, 0)
}

// Players with an empty playername in the header (Match-2026-11-10_22-43-35-22064) have empty names in
// the feed too; the team on their side of the row tells their kills and deaths from rows that are not
// kills and from deaths without killer.
func TestY11S2FeedRowUnnamedPlayer(t *testing.T) {
	players := []Player{
		{Username: "", TeamIndex: 1},
		{Username: "named-player", TeamIndex: 0},
	}
	r := &Reader{Header: Header{CodeVersion: Y11S2, Players: players}}
	for i, row := range [][]byte{
		feedRowWithTeams(0xF0000010, "", 2, "named-player", 1), // the unnamed player's kill
		feedRowWithTeams(0xF0000011, "", 0, "", 0),             // not a kill (e.g. bomb found)
	} {
		if err := readFeedRowAt(r, row); err != nil {
			t.Fatalf("row %d: %v", i, err)
		}
	}
	if got, want := len(r.MatchFeedback), 1; got != want {
		t.Fatalf("match feedback count = %d, want %d: %#v", got, want, r.MatchFeedback)
	}
	if u := r.MatchFeedback[0]; u.Type != Kill || u.Username != "" || u.Target != "named-player" {
		t.Fatalf("unnamed kill = %#v", u)
	}

	r = &Reader{Header: Header{CodeVersion: Y11S2, Players: players}}
	if err := readFeedRowAt(r, feedRowWithTeams(0xF0000012, "named-player", 1, "", 2)); err != nil {
		t.Fatal(err)
	}
	if len(r.MatchFeedback) != 1 || r.MatchFeedback[0].Type != Kill || r.MatchFeedback[0].Target != "" {
		t.Fatalf("unnamed death = %#v", r.MatchFeedback)
	}
	stats := r.PlayerStats()
	if !stats[0].Died || stats[1].Kills != 1 {
		t.Fatalf("stats = %#v", stats)
	}

	// Without an unnamed player an empty victim is still not a kill.
	r = &Reader{Header: Header{CodeVersion: Y11S2, Players: []Player{{Username: "named-player"}}}}
	if err := readFeedRowAt(r, feedRowWithTeams(0xF0000013, "named-player", 1, "", 2)); err != nil {
		t.Fatal(err)
	}
	if len(r.MatchFeedback) != 0 {
		t.Fatalf("match feedback = %#v, want none", r.MatchFeedback)
	}
}

func TestY11S2DefuserAttributionFromTimerRefs(t *testing.T) {
	tests := []struct {
		name  string
		match string
		round int
		want  []MatchUpdate
	}{
		{
			name:  "round 4 plant and disable",
			match: "Match-2026-07-06_20-13-55-24040",
			round: 3,
			want: []MatchUpdate{
				{Type: DefuserPlantStart, Username: "Mori.CU"},
				{Type: DefuserPlantComplete, Username: "Mori.CU"},
				{Type: DefuserDisableStart, Username: "H031PON"},
				{Type: DefuserDisableComplete, Username: "H031PON"},
			},
		},
		{
			name:  "round 8 interrupted plant",
			match: "Match-2026-07-06_20-13-55-24040",
			round: 7,
			want: []MatchUpdate{
				{Type: DefuserPlantStart, Username: "AziStyle"},
			},
		},
		{
			name:  "round 9 interrupted then completed plant",
			match: "Match-2026-07-06_20-13-55-24040",
			round: 8,
			want: []MatchUpdate{
				{Type: DefuserPlantStart, Username: "smoking_man_T.K"},
				{Type: DefuserPlantStart, Username: "Kyou.TARO"},
				{Type: DefuserPlantComplete, Username: "Kyou.TARO"},
			},
		},
		{
			name:  "round 12 repeated interrupted plants",
			match: "Match-2026-07-06_20-13-55-24040",
			round: 11,
			want: []MatchUpdate{
				{Type: DefuserPlantStart, Username: "H031PON"},
				{Type: DefuserPlantStart, Username: "H031PON"},
				{Type: DefuserPlantStart, Username: "H031PON"},
			},
		},
		{
			name:  "clubhouse round 9 defuser pickup before plant complete",
			match: "Match-2026-07-06_22-15-05-24040",
			round: 8,
			// AziStyle let go after a second (5.84 s left) and restarted three seconds later: two
			// attempts, each opened by its own plant kind record on AziStyle's interaction object.
			want: []MatchUpdate{
				{Type: DefuserPlantStart, Username: "Ch4inon"},
				{Type: DefuserPlantStart, Username: "AziStyle"},
				{Type: DefuserPlantStart, Username: "AziStyle"},
				{Type: DefuserPlantComplete, Username: "AziStyle"},
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f, err := openLocalReplay(t, filepath.Join("..", "test-files", tt.match))
			if err != nil {
				t.Fatal(err)
			}
			defer f.Close()

			m, err := NewMatchReader(f)
			if err != nil {
				t.Fatal(err)
			}
			if err := m.Read(); !Ok(err) {
				t.Fatal(err)
			}

			r, err := m.RoundAt(tt.round)
			if err != nil {
				t.Fatal(err)
			}
			got := make([]MatchUpdate, 0)
			for _, update := range r.MatchFeedback {
				if update.Type == DefuserPlantStart ||
					update.Type == DefuserPlantComplete ||
					update.Type == DefuserDisableStart ||
					update.Type == DefuserDisableComplete {
					got = append(got, MatchUpdate{Type: update.Type, Username: update.Username})
				}
			}
			if len(got) != len(tt.want) {
				t.Fatalf("defuser updates = %#v, want %#v", got, tt.want)
			}
			for i := range tt.want {
				if got[i].Type != tt.want[i].Type || got[i].Username != tt.want[i].Username {
					t.Fatalf("defuser update %d = %#v, want %#v", i, got[i], tt.want[i])
				}
			}
		})
	}
}

func TestMatchReaderContinuesAfterRoundTrailerEOF(t *testing.T) {
	f, err := openLocalReplay(t, filepath.Join("..", "test-files", "Match-2026-07-06_20-13-55-24040"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()

	m, err := NewMatchReader(f)
	if err != nil {
		t.Fatal(err)
	}
	if err := m.Read(); err != nil {
		t.Fatalf("Read() error = %v", err)
	}
	if len(m.rounds) == 0 {
		t.Fatal("Read() returned zero rounds")
	}
	for i, round := range m.rounds {
		if round == nil {
			t.Fatalf("round %d was not read", i)
		}
		if got, want := len(round.Header.Players), 10; got != want {
			t.Fatalf("round %d player count = %d, want %d", i, got, want)
		}
	}
}

func TestMatchReaderKeepsSingleRoundMatch(t *testing.T) {
	f, err := openLocalReplay(t, filepath.Join("..", "test-files", "Match-2026-07-06_21-16-49-24040"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()

	m, err := NewMatchReader(f)
	if err != nil {
		t.Fatal(err)
	}
	if err := m.Read(); err != nil {
		t.Fatalf("Read() error = %v", err)
	}
	if got, want := len(m.rounds), 1; got != want {
		t.Fatalf("round count = %d, want %d", got, want)
	}
	if got, want := len(m.rounds[0].Header.Players), 10; got != want {
		t.Fatalf("player count = %d, want %d", got, want)
	}
}

// The tests above read replays from ../test-files, which stay on the author's machine (they are not in
// the repository). They skip when those files are absent.
func skipWithoutLocalReplay(t *testing.T, path string) {
	t.Helper()
	if _, err := os.Stat(path); err != nil {
		t.Skipf("local replay %s not present", path)
	}
}

func openLocalReplay(t *testing.T, path string) (*os.File, error) {
	t.Helper()
	skipWithoutLocalReplay(t, path)
	return os.Open(path)
}
