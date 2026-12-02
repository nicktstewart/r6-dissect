package test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/nicktstewart/r6-dissect/dissect"
)

// TestBansAgainstReplays checks operator bans on real match folders. Replays are not committed;
// point R6_BAN_REPLAYS at a folder that contains match folders (e.g. the game's MatchReplay folder).
//
//	R6_BAN_REPLAYS="C:\...\MatchReplay" go test ./dissect/test -run TestBansAgainstReplays -v
func TestBansAgainstReplays(t *testing.T) {
	root := os.Getenv("R6_BAN_REPLAYS")
	if root == "" {
		t.Skip("R6_BAN_REPLAYS not set")
	}
	entries, err := os.ReadDir(root)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		dir := filepath.Join(root, e.Name())
		if matches, _ := filepath.Glob(filepath.Join(dir, "*.rec")); len(matches) == 0 {
			continue
		}
		t.Run(e.Name(), func(t *testing.T) {
			f, err := os.Open(dir)
			if err != nil {
				t.Fatal(err)
			}
			defer f.Close()
			m, err := dissect.NewMatchReader(f)
			if err != nil {
				t.Fatal(err)
			}
			if err := m.Read(); !dissect.Ok(err) {
				t.Fatal(err)
			}
			raw, err := json.Marshal(m.Data())
			if err != nil {
				t.Fatal(err)
			}
			var out struct {
				Rounds []struct {
					RoundNumber int `json:"roundNumber"`
					Players     []struct {
						Operator struct {
							Name string `json:"name"`
						} `json:"operator"`
					} `json:"players"`
					Bans []struct {
						Operator struct {
							Name string `json:"name"`
						} `json:"operator"`
						TeamIndex    int   `json:"teamIndex"`
						NewThisRound *bool `json:"newThisRound"`
					} `json:"bans"`
				} `json:"rounds"`
			}
			if err := json.Unmarshal(raw, &out); err != nil {
				t.Fatal(err)
			}
			for _, r := range out.Rounds {
				played := make(map[string]bool)
				for _, p := range r.Players {
					played[p.Operator.Name] = true
				}
				for _, b := range r.Bans {
					name := b.Operator.Name
					if name == "Unknown" {
						t.Errorf("round %d: unknown banned operator", r.RoundNumber+1)
					}
					if played[name] {
						t.Errorf("round %d: %s is banned but was played", r.RoundNumber+1, name)
					}
					if b.TeamIndex < 0 {
						t.Errorf("round %d: %s has no banning team", r.RoundNumber+1, name)
					}
					if b.NewThisRound == nil {
						t.Errorf("round %d: %s has no newThisRound", r.RoundNumber+1, name)
					}
				}
			}
		})
	}
}
