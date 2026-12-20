package dissect

// Substitutes. When a player leaves a match and another player takes the slot, the header of the
// following rounds lists both players under one player ID: the one who left first, the substitute
// last. Everything keyed by the player ID (body links, team status, player lists, the timeline)
// belongs to the substitute, the only one of the two on the scoreboard. The kill feed still prints the
// name of the player who left, so feed names are mapped to the substitute.
//
// Seen on local Y11S4 ranked rounds: 5 rounds of 2 matches; in each the substitute is the last header
// player with that ID, has the scoreboard row and the timeline's kills, and the feed names the player
// who left. See docs/format/players.md#substitutes.

// markSubstitutes sets ReplacedBy on a header player whose player ID exactly one later header player of the
// same team shares. Older replays (Y8S2) give several players one ID, often a whole team's: an ID shared by
// more than two players, or across teams, is not a substitution.
func (h *Header) markSubstitutes() {
	last := make(map[uint64]int, len(h.Players))
	count := make(map[uint64]int, len(h.Players))
	for i, p := range h.Players {
		if p.ID != 0 {
			last[p.ID] = i
			count[p.ID]++
		}
	}
	for i := range h.Players {
		p := &h.Players[i]
		if p.ID == 0 || count[p.ID] != 2 {
			continue
		}
		if j := last[p.ID]; j != i && h.Players[j].Username != p.Username && h.Players[j].TeamIndex == p.TeamIndex {
			p.ReplacedBy = h.Players[j].Username
		}
	}
}

// substituteName maps the name of a player who left (as the kill feed prints it) to the substitute who
// took their slot; other names are returned unchanged.
func (r *Reader) substituteName(name string) string {
	if name == "" {
		return name
	}
	for _, p := range r.Header.Players {
		if p.ReplacedBy != "" && p.Username == name {
			return p.ReplacedBy
		}
	}
	return name
}

// resolveSubstitutes marks the players who left (the header and the body's player records are both
// read by now) and moves the kill feed rows that name them to their substitutes.
func (r *Reader) resolveSubstitutes() {
	r.Header.markSubstitutes()
	for i := range r.MatchFeedback {
		u := &r.MatchFeedback[i]
		u.Username = r.substituteName(u.Username)
		u.Target = r.substituteName(u.Target)
	}
}
