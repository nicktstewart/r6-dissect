package dissect

import "testing"

func TestMarkSubstitutes(t *testing.T) {
	h := Header{Players: []Player{
		{ID: 1, Username: "a"},
		{ID: 2, Username: "left"},
		{ID: 3, Username: "c"},
		{ID: 2, Username: "sub"},
	}}
	h.markSubstitutes()
	if h.Players[1].ReplacedBy != "sub" {
		t.Fatalf("player who left: ReplacedBy = %q, want sub", h.Players[1].ReplacedBy)
	}
	for _, i := range []int{0, 2, 3} {
		if h.Players[i].ReplacedBy != "" {
			t.Fatalf("player %d: ReplacedBy = %q, want empty", i, h.Players[i].ReplacedBy)
		}
	}
	r := &Reader{Header: h, MatchFeedback: []MatchUpdate{{Type: Kill, Username: "left", Target: "a"}}}
	r.resolveSubstitutes()
	if u := r.MatchFeedback[0]; u.Username != "sub" || u.Target != "a" {
		t.Fatalf("feed row = %s > %s, want sub > a", u.Username, u.Target)
	}
}

func TestInferRoundResults(t *testing.T) {
	round := func(s0, e0, s1, e1 int, won0, won1 bool) *Reader {
		r := &Reader{}
		r.Header.CodeVersion = Y11S4
		r.Header.Teams[0] = Team{StartingScore: s0, Score: e0, Won: won0}
		r.Header.Teams[1] = Team{StartingScore: s1, Score: e1, Won: won1}
		return r
	}
	rounds := []*Reader{
		round(1, 1, 2, 2, false, false), // cut short; the next round starts 2-2
		round(2, 2, 2, 2, false, false), // cut short; the next round starts 3-2
		round(3, 3, 2, 2, false, false), // last: unknown
	}
	inferRoundResults(rounds)
	for i, want := range []bool{true, true, false} {
		h := rounds[i].Header
		if h.Teams[0].Won != want || h.ResultInferred != want || h.Teams[1].Won {
			t.Fatalf("round %d: team 0 won %v, inferred %v, team 1 won %v; want %v", i, h.Teams[0].Won, h.ResultInferred, h.Teams[1].Won, want)
		}
	}
	if rounds[0].Header.Teams[0].Score != 2 {
		t.Fatalf("round 0 score = %d, want 2", rounds[0].Header.Teams[0].Score)
	}
}

func TestMatchFolderTime(t *testing.T) {
	a, ok := matchFolderTime("Match-2026-12-04_18-35-55-22424")
	b, ok2 := matchFolderTime("Match-2026-12-04_18-53-14-22424")
	if !ok || !ok2 || b.Sub(a).Minutes() < 17 || b.Sub(a).Minutes() > 18 {
		t.Fatalf("parsed %v %v (%v %v)", a, b, ok, ok2)
	}
	if _, ok := matchFolderTime("notes"); ok {
		t.Fatal("parsed a name that is not a match folder")
	}
}
