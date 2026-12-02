package dissect

import "testing"

func TestRoundEndDoesNotCompleteInterruptedDisable(t *testing.T) {
	r := &Reader{
		Header: Header{
			CodeVersion: Y11S2,
			Teams: [2]Team{
				{StartingScore: 2, Score: 3, Role: Attack},
				{StartingScore: 2, Score: 2, Role: Defense},
			},
			Players: []Player{
				{Username: "planter", TeamIndex: 0},
				{Username: "disabler", TeamIndex: 1},
			},
		},
		MatchFeedback: []MatchUpdate{
			{Type: DefuserPlantComplete, Username: "planter", Time: "0:03", TimeInSeconds: 3},
			{Type: DefuserDisableStart, Username: "disabler", Time: "0:18", TimeInSeconds: 18},
		},
		lastReplayDisablingPlayerIndex: -1,
	}

	r.roundEnd()

	if _, ok := latestMatchUpdate(r.MatchFeedback, DefuserDisableComplete); ok {
		t.Fatal("interrupted disable was recorded as complete")
	}
	if !r.Header.Teams[0].Won || r.Header.Teams[1].Won {
		t.Fatalf("winner = attack:%t defense:%t, want attack", r.Header.Teams[0].Won, r.Header.Teams[1].Won)
	}
	if got := r.Header.Teams[0].WinCondition; got != DefusedBomb {
		t.Fatalf("attack win condition = %q, want %q", got, DefusedBomb)
	}
}

func TestRoundEndRetainsLegacyDisableFallback(t *testing.T) {
	r := &Reader{
		Header: Header{
			CodeVersion: Y9S3,
			Teams: [2]Team{
				{Role: Attack},
				{Role: Defense},
			},
			Players: []Player{
				{Username: "planter", TeamIndex: 0},
				{Username: "disabler", TeamIndex: 1},
			},
		},
		MatchFeedback: []MatchUpdate{
			{Type: DefuserPlantComplete, Username: "planter", Time: "0:03", TimeInSeconds: 3},
			{Type: DefuserDisableStart, Username: "disabler", Time: "0:18", TimeInSeconds: 18},
		},
		lastReplayDisablingPlayerIndex: -1,
	}

	r.roundEnd()

	disable, ok := latestMatchUpdate(r.MatchFeedback, DefuserDisableComplete)
	if !ok {
		t.Fatal("legacy disable fallback was not recorded")
	}
	if disable.Username != "disabler" {
		t.Fatalf("legacy disabler = %q, want disabler", disable.Username)
	}
}
