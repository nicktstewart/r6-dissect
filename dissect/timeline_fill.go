package dissect

import (
	"fmt"
	"math"
)

// timelineMatchTicks is how far apart (ticks) a timeline event and the kill feed row or health down it
// describes may be. The timeline's tick is 0–9 ticks before the feed row's and the health down's on
// local Y11S4 rounds; the death tick can be the scoreboard's, up to maxDeathLead earlier.
const timelineMatchTicks = 300

// fromTimeline marks values filled from the timeline channel (MatchUpdate.From, HealthDown.DownedByFrom).
const fromTimeline = "timeline"

// applyTimeline uses the timeline to fill what the other signals leave out. Run after readHealth and
// before creditKills:
//   - Team Deathmatch rounds: the kill feed recycles its rows, so the kills and deaths of
//     MatchFeedback are replaced by the timeline's (which match the scoreboard's kill and death totals);
//   - a feed row without killer whose death the timeline gives a killer becomes that kill;
//   - a down without DownedBy (revived, or the scoreboard credit not found) takes the timeline's downer.
//
// It also sets Seconds on feed rows and deaths from the frame time table.
func (r *Reader) applyTimeline() {
	if r.Header.MatchType != TeamDeathmatch {
		r.fillFeedKillers() // in Team Deathmatch respawnDeaths has replaced the kill feed rows (timelineFeed)
	}
	r.fillDownedBy()
	for i := range r.MatchFeedback {
		if u := &r.MatchFeedback[i]; u.Tick > 0 {
			u.Seconds = r.tickSeconds3(u.Tick)
		}
	}
	for i := range r.Deaths {
		r.Deaths[i].Seconds = r.tickSeconds3(r.Deaths[i].Tick)
	}
}

// tickSeconds3 is TickSeconds rounded to milliseconds, 0 when unknown.
func (r *Reader) tickSeconds3(tick int) float64 {
	s, ok := r.TickSeconds(tick)
	if !ok {
		return 0
	}
	return math.Round(s*1000) / 1000
}

// nearestTimeline returns the index of the unused event of one of kinds with target player target
// nearest to tick (within timelineMatchTicks), or -1.
func (r *Reader) nearestTimeline(used []bool, target int, tick int, kinds ...byte) int {
	best, bestD := -1, timelineMatchTicks+1
	for k, t := range r.Timeline {
		if used[k] || t.targetIdx != target {
			continue
		}
		match := false
		for _, kind := range kinds {
			match = match || t.raw.Kind == kind
		}
		if !match {
			continue
		}
		d := t.Tick - tick
		if d < 0 {
			d = -d
		}
		if d < bestD {
			best, bestD = k, d
		}
	}
	return best
}

// killUpdate fills u's killer side from timeline kill t.
func (r *Reader) killUpdate(u *MatchUpdate, t TimelineEvent) {
	headshot := t.Headshot
	u.Type = Kill
	u.Username = t.Actor
	u.Headshot = &headshot
	u.TeamKill = t.raw.Kind == tlTeamKill
	u.Weapon, u.WeaponName, u.WeaponSlot = t.Weapon, t.WeaponName, ""
	if t.actorIdx >= 0 && t.Weapon != "" {
		u.WeaponSlot = r.Header.Players[t.actorIdx].Loadout.SlotOf(t.Weapon)
	}
	u.From = fromTimeline
}

// fillFeedKillers turns a feed Death row (a death without a killer name) into a Kill when the
// timeline names a killer for that death. Suicides stay Death rows.
func (r *Reader) fillFeedKillers() {
	used := make([]bool, len(r.Timeline))
	for i := range r.MatchFeedback {
		u := &r.MatchFeedback[i]
		if u.Type != Death || u.Tick == 0 {
			continue
		}
		victim := r.PlayerIndexByUsername(u.Username)
		if victim < 0 {
			continue
		}
		k := r.nearestTimeline(used, victim, u.Tick, tlKill, tlTeamKill, tlSuicide)
		if k < 0 {
			continue
		}
		used[k] = true
		t := r.Timeline[k]
		if t.raw.Kind == tlSuicide || t.actorIdx < 0 || t.Actor == "" || t.actorIdx == victim {
			continue
		}
		u.Target = u.Username
		r.killUpdate(u, t)
	}
}

// fillDownedBy gives downs without DownedBy the timeline's downer.
func (r *Reader) fillDownedBy() {
	used := make([]bool, len(r.Timeline))
	for i := range r.Health {
		ph := &r.Health[i]
		victim := r.PlayerIndexByUsername(ph.Username)
		if victim < 0 {
			continue
		}
		for j := range ph.Downs {
			d := &ph.Downs[j]
			k := r.nearestTimeline(used, victim, d.Tick, tlDown)
			if k < 0 {
				continue
			}
			used[k] = true
			t := r.Timeline[k]
			if d.DownedBy != "" || t.actorIdx < 0 || t.Actor == "" {
				continue
			}
			d.DownedBy, d.DownedByFrom = t.Actor, fromTimeline
		}
	}
}

// timelineFeed replaces the kill and death rows of a Team Deathmatch round with the timeline's kills
// (Kill rows) and suicides (Death rows). The feed rows are recycled across the 10-minute round, so the
// rule "a kill is the first appearance of a row" finds only a few kills there.
func (r *Reader) timelineFeed() {
	kept := r.MatchFeedback[:0]
	for _, u := range r.MatchFeedback {
		if u.Type != Kill && u.Type != Death {
			kept = append(kept, u)
		}
	}
	r.MatchFeedback = kept
	for _, t := range r.Timeline {
		var u MatchUpdate
		switch t.raw.Kind {
		case tlKill, tlTeamKill:
			if t.targetIdx < 0 {
				continue
			}
			u.Target = t.Target
			r.killUpdate(&u, t)
		case tlSuicide:
			if t.targetIdx < 0 {
				continue
			}
			u = MatchUpdate{Type: Death, Username: t.Target, From: fromTimeline}
		default:
			continue
		}
		u.Tick, u.Phase, u.Clock = t.Tick, t.Phase, t.Clock
		whole := int(t.Clock)
		u.TimeInSeconds = float64(whole)
		u.Time = fmt.Sprintf("%d:%02d", whole/60, whole%60)
		r.MatchFeedback = append(r.MatchFeedback, u)
	}
}
