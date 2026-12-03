package dissect

// creditKills sets CreditedTo on kill feed rows whose kill the scoreboard credits to another player:
// the one who downed the victim (HealthDown.DownedBy, matched to the scoreboard's kill increments in
// readHealth). A downed player who bled out has a Death row; it gets CreditedTo as well. Run after
// readHealth.
func (r *Reader) creditKills() {
	downer := make(map[string]string)
	for _, ph := range r.Health {
		if len(ph.Downs) == 0 {
			continue
		}
		d := ph.Downs[len(ph.Downs)-1]
		// A player who downed themselves (timeline) is not credited with their own death.
		if (d.End == "finished" || d.End == "bledOut") && d.DownedBy != "" && d.DownedBy != ph.Username {
			downer[ph.Username] = d.DownedBy
		}
	}
	for i := range r.MatchFeedback {
		u := &r.MatchFeedback[i]
		switch {
		case u.Type == Kill && !u.TeamKill:
			if by, ok := downer[u.Target]; ok && by != u.Username {
				u.CreditedTo = by
			}
		case u.Type == Death:
			if by, ok := downer[u.Username]; ok {
				u.CreditedTo = by
			}
		}
	}
}
