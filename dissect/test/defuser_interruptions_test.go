package test

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/nicktstewart/r6-dissect/dissect"
)

func TestPlantReplayOutcomes(t *testing.T) {
	root := filepath.Join("..", "..", "test-files", "mori replay")
	if _, err := os.Stat(root); os.IsNotExist(err) {
		t.Skip("local plant replay fixtures are not available")
	} else if err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name            string
		match           string
		round           int
		winner          dissect.TeamRole
		disableComplete bool
	}{
		{name: "bank interrupted disable", match: "Match-2026-07-11_19-37-38-27912", round: 8, winner: dissect.Attack},
		{name: "chalet interrupted plant", match: "Match-2026-07-11_20-23-09-27912", round: 1, winner: dissect.Defense},
		{name: "chalet interrupted disable", match: "Match-2026-07-11_20-23-09-27912", round: 2, winner: dissect.Attack},
		{name: "chalet planted without disable", match: "Match-2026-07-11_20-23-09-27912", round: 8, winner: dissect.Attack},
		{name: "chalet second interrupted plant", match: "Match-2026-07-11_20-23-09-27912", round: 9, winner: dissect.Attack},
		{name: "chalet planted without disable start", match: "Match-2026-07-11_20-23-09-27912", round: 10, winner: dissect.Attack},
		{name: "consulate planted without disable", match: "Match-2026-07-11_21-14-24-29752", round: 6, winner: dissect.Attack},
		{name: "consulate second plant without disable", match: "Match-2026-07-11_21-14-24-29752", round: 7, winner: dissect.Attack},
		{name: "consulate interrupted disable", match: "Match-2026-07-11_21-14-24-29752", round: 10, winner: dissect.Attack},
		{name: "lair completed disable", match: "Match-2026-07-11_22-26-09-33064", round: 4, winner: dissect.Defense, disableComplete: true},
		{name: "lair disable runs out of time", match: "Match-2026-07-11_22-26-09-33064", round: 6, winner: dissect.Attack},
		{name: "lair planted without disable", match: "Match-2026-07-11_22-26-09-33064", round: 7, winner: dissect.Attack},
		{name: "labs completed disable", match: "Match-2026-07-11_23-11-27-33064", round: 3, winner: dissect.Defense, disableComplete: true},
		{name: "labs planted without disable", match: "Match-2026-07-11_23-11-27-33064", round: 8, winner: dissect.Attack},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			filename := fmt.Sprintf("%s-R%02d.rec", tt.match, tt.round)
			f, err := os.Open(filepath.Join(root, tt.match, filename))
			if err != nil {
				t.Fatal(err)
			}
			defer f.Close()

			r, err := dissect.NewReader(f)
			if err != nil {
				t.Fatal(err)
			}
			if err := r.Read(); !dissect.Ok(err) {
				t.Fatal(err)
			}

			_, gotDisableComplete := findUpdateByType(r, dissect.DefuserDisableComplete)
			if gotDisableComplete != tt.disableComplete {
				t.Fatalf("disable complete = %t, want %t", gotDisableComplete, tt.disableComplete)
			}
			foundWinner := false
			for _, team := range r.Header.Teams {
				if team.Won {
					foundWinner = true
				}
				if team.Won && team.Role != tt.winner {
					t.Fatalf("winning role = %s, want %s", team.Role, tt.winner)
				}
			}
			if !foundWinner {
				t.Fatal("no winning team")
			}
		})
	}
}
