package dissect

type PlayerRoundStats struct {
	Username           string  `json:"username"`
	TeamIndex          int     `json:"-"`
	Score              int     `json:"score"`
	Operator           string  `json:"-"`
	Kills              int     `json:"kills"`
	Died               bool    `json:"died"`
	Assists            int     `json:"assists"`
	Headshots          int     `json:"headshots"`
	HeadshotPercentage float64 `json:"headshotPercentage"`
	OneVx              int     `json:"1vX,omitempty"`
}

type PlayerMatchStats struct {
	Username           string  `json:"username"`
	TeamIndex          int     `json:"-"`
	Rounds             int     `json:"rounds"`
	Kills              int     `json:"kills"`
	Deaths             int     `json:"deaths"`
	Assists            int     `json:"assists"`
	Headshots          int     `json:"headshots"`
	HeadshotPercentage float64 `json:"headshotPercentage"`
}

// OpeningKill returns the first player to kill.
func (r *Reader) OpeningKill() MatchUpdate {
	for _, a := range r.MatchFeedback {
		if a.Type == Kill {
			return a
		}
	}
	return MatchUpdate{}
}

// OpeningDeath returns the first player to die (KILL or DEATH activity).
func (r *Reader) OpeningDeath() MatchUpdate {
	for _, a := range r.MatchFeedback {
		if a.Type == Kill || a.Type == Death {
			return a
		}
	}
	return MatchUpdate{}
}

// Trades returns KILL Activity pairs of trades.
func (r *Reader) Trades() [][]MatchUpdate {
	trades := make([][]MatchUpdate, 0)
	var previous = MatchUpdate{}
	for _, a := range r.MatchFeedback {
		var samePlayers = (previous.Target == a.Username || previous.Username == a.Target)
		var withinThreshold = (previous.TimeInSeconds - a.TimeInSeconds) <= 3
		if a.Type == Kill && samePlayers && withinThreshold {
			trades = append(trades, []MatchUpdate{previous, a})
		}
		previous = a
	}
	return trades
}

func (r *Reader) KillsAndDeaths() []MatchUpdate {
	MatchFeedback := make([]MatchUpdate, 0)
	for _, a := range r.MatchFeedback {
		if a.Type == Kill || a.Type == Death {
			MatchFeedback = append(MatchFeedback, a)
		}
	}
	return MatchFeedback
}

func (r *Reader) NumPlayers(team int) int {
	n := 0
	for _, p := range r.Header.Players {
		if p.TeamIndex == team {
			n++
		}
	}
	return n
}

func (r *Reader) PlayerStats() []PlayerRoundStats {
	stats := make([]PlayerRoundStats, 0)
	index := make(map[string]int)
	winningTeamIndex := 0
	if r.Header.Teams[1].Won {
		winningTeamIndex = 1
	}
	for i, p := range r.Header.Players {
		scorePlayer := ScoreboardPlayer{}
		if i < len(r.Scoreboard.Players) {
			scorePlayer = r.Scoreboard.Players[i]
		}
		stats = append(stats, PlayerRoundStats{
			Username:  p.Username,
			TeamIndex: p.TeamIndex,
			Operator:  p.Operator.Name(),
			Assists:   int(scorePlayer.AssistsFromRound),
			Score:     int(scorePlayer.Score),
		})
		index[p.Username] = i
	}
	// Decoded scoreboard rows (Y11S2+) replace the marker-based values: the round's assists are the
	// change in the row, the score is the match total shown in game.
	for _, row := range r.ScoreboardRows {
		if i, ok := index[row.Username]; ok {
			stats[i].Assists = row.Round().Assists
			stats[i].Score = row.End.Score
		}
	}
	// credited returns the index of the player the scoreboard credits with the kill (or fallback).
	credited := func(a MatchUpdate, fallback int) int {
		if c, ok := index[a.CreditedTo]; ok && a.CreditedTo != "" {
			return c
		}
		return fallback
	}
	lastDeath := -1
	for _, a := range r.MatchFeedback {
		i, ok := index[a.Username]
		if !ok {
			continue
		}
		if a.Type == Kill && a.TeamKill {
			if targetIndex, ok := index[a.Target]; ok {
				stats[targetIndex].Died = true
				lastDeath = targetIndex
			}
		} else if a.Type == Kill {
			// Kills as on the in-game scoreboard: credited to the player who downed the victim.
			// The headshot goes with the credited kill, so the percentage stays within 100.
			killer := credited(a, i)
			stats[killer].Kills += 1
			if a.Headshot != nil && *a.Headshot {
				stats[killer].Headshots += 1
			}
			stats[killer].HeadshotPercentage = headshotPercentage(stats[killer].Headshots, stats[killer].Kills)
			if targetIndex, ok := index[a.Target]; ok {
				stats[targetIndex].Died = true
				lastDeath = targetIndex
			}
		} else if a.Type == Death {
			stats[i].Died = true
			lastDeath = i
			if a.CreditedTo != "" {
				if killer := credited(a, -1); killer >= 0 {
					stats[killer].Kills += 1
					stats[killer].HeadshotPercentage = headshotPercentage(stats[killer].Headshots, stats[killer].Kills)
				}
			}
		}
	}
	// Calculates 1vX
	winnersLeftAlive := make([]int, 0)
	lastDeathWasWinner := false
	for i, p := range r.Header.Players {
		if p.TeamIndex != winningTeamIndex {
			continue
		}
		if !stats[i].Died {
			winnersLeftAlive = append(winnersLeftAlive, i)
		}
		if i == lastDeath {
			lastDeathWasWinner = true
		}
	}
	nWinnersLeftAlive := len(winnersLeftAlive)
	lastWinnerStanding := -1
	if nWinnersLeftAlive == 1 {
		lastWinnerStanding = winnersLeftAlive[0]
	} else if nWinnersLeftAlive == 0 && lastDeathWasWinner {
		lastWinnerStanding = lastDeath
	}
	if lastWinnerStanding > -1 {
		username := stats[lastWinnerStanding].Username
		teamLeft := r.NumPlayers(winningTeamIndex)
		oneVx := 0
		for _, a := range r.MatchFeedback {
			if a.Type == Kill {
				if targetIndex, ok := index[a.Target]; ok && stats[targetIndex].TeamIndex == winningTeamIndex {
					teamLeft--
				}
			} else if a.Type == Death || a.Type == PlayerLeave {
				if playerIndex, ok := index[a.Username]; ok && stats[playerIndex].TeamIndex == winningTeamIndex {
					teamLeft--
				}
			}
			if a.Username != username {
				continue
			}
			if a.Type == Kill && teamLeft < 2 {
				oneVx++
			}
		}
		for _, s := range stats {
			if s.TeamIndex != winningTeamIndex && !s.Died {
				oneVx++
			}
		}
		stats[lastWinnerStanding].OneVx = oneVx
	}
	return stats
}

func (m *MatchReader) PlayerStats() []PlayerMatchStats {
	stats := make([]PlayerMatchStats, 0)
	index := make(map[string]int)
	for _, r := range m.rounds {
		for _, p := range r.PlayerStats() {
			i, found := index[p.Username]
			if !found {
				stats = append(stats, PlayerMatchStats{
					Username:  p.Username,
					TeamIndex: p.TeamIndex,
				})
				i = len(stats) - 1
				index[p.Username] = i
			}
			stats[i].Rounds += 1
			stats[i].Kills += p.Kills
			if p.Died {
				stats[i].Deaths += 1
			}
			stats[i].Assists += p.Assists
			stats[i].Headshots += p.Headshots
			stats[i].HeadshotPercentage = headshotPercentage(stats[i].Headshots, stats[i].Kills)
		}
	}
	return stats
}

func headshotPercentage(headshots, kills int) float64 {
	if kills == 0 {
		return 0
	}
	return float64(headshots) / float64(kills) * 100
}
