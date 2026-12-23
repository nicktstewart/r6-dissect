package dissect

import (
	"encoding/binary"
	"math"
	"os"
	"sort"
)

// Player health (Y11S2+; prestonwillis10/r6-dissect reads the same component from Y10S4). Each player
// object owns a health component:
//
//	1B [u64 player object] 41 54 DC C4 [u64 health]
//	23 [u64 health] [u32 hash][u8 n][value] (22 [u32 hash][u8 n][value])*
//
// The player object is the scoreboard's (27 C0 8D CA ... 22 07 94 9B DC [name]). Properties are sent
// when they change, so each record holds only what changed. The component was found by
// lumina-r6/siege-dissect (3c2298a, current health) and prestonwillis10/r6-dissect (becc28b: link and
// state; d8a0d4d: damage taken). See docs/FORMAT.md, "Health".
const (
	healthHP       uint32 = 0xC9762625 // u32 current health
	healthMax      uint32 = 0x72A64911 // u32 maximum health: 100/110/125, +25 with Rook armor
	healthCap      uint32 = 0xDAD23F01 // u32 maximum with boost: max + 20
	healthFraction uint32 = 0xFB9DBF08 // f32 health / max
	healthTrail    uint32 = 0xC9527BDD // f32 the fraction before the last change
	healthState    uint32 = 0xA5F688E7 // u32 0 healthy, 1 boosted, 2 wounded (<= 20), 3 downed, 4 dead
	healthBleed    uint32 = 0xF9995E72 // f32 bleed-out progress while downed, 0 to 1
	healthDowned   uint32 = 0x38DF5F91 // u8 down flag (stale outside a down; not used)
	healthHit      uint32 = 0xD961FC99 // u8 1 once damaged (sent on change only, so not every hit)
	healthBoost    uint32 = 0x7BCFAD80 // f32 boost health left / max, decays with the boost
)

var healthLink = []byte{0x41, 0x54, 0xDC, 0xC4}

var healthFloatProps = map[uint32]bool{healthFraction: true, healthTrail: true, healthBleed: true, healthBoost: true}

// Health states.
const (
	stateHealthy = 0
	stateBoosted = 1
	stateWounded = 2
	stateDowned  = 3
	stateDead    = 4
)

var healthStateNames = []string{"healthy", "boosted", "wounded", "downed", "dead"}

func healthStateName(s int) string {
	if s >= 0 && s < len(healthStateNames) {
		return healthStateNames[s]
	}
	return ""
}

// healthRecord is one update of a health component.
type healthRecord struct {
	offset   int
	tick     int
	snapshot bool // in the state dump at the start of the file (before the entity stream)
	props    map[uint32]float64
}

func (h healthRecord) get(hash uint32) (float64, bool) { v, ok := h.props[hash]; return v, ok }

// joinTicks is how far a newcomer's health link can come before their first body: they still load and pick (about 35 s).
const joinTicks = 8000

// joinedPlayer is a player who took over a slot during the round.
type joinedPlayer struct {
	name string
	team int
	tick int // their first body
}

type joinedPlayers struct {
	list []joinedPlayer
	team map[string]int
	last map[string]int // the last tick a player's slot named a body
}

// joinedPlayers lists the header players no player object is named after: they joined during the round (Team
// Deathmatch fills the place of a player who left). The object they take over keeps the first player's name; its
// health link is cleared, and then names the newcomer's health.
func (r *Reader) joinedPlayers(names map[uint64]string) joinedPlayers {
	named := make(map[string]bool, len(names))
	for _, n := range names {
		named[n] = true
	}
	j := joinedPlayers{team: make(map[string]int), last: make(map[string]int)}
	fresh := false
	for _, p := range r.Header.Players {
		j.team[p.Username] = p.TeamIndex
		fresh = fresh || !named[p.Username] && p.ID != 0 && p.ReplacedBy == ""
	}
	if !fresh || r.Header.MatchType != TeamDeathmatch {
		return j
	}
	for i, links := range r.bodyLinks(indexFrom(r.b, movementMarker, 0)) {
		first, last := -1, -1
		for _, l := range links {
			if l.entity != 0 {
				if first < 0 {
					first = l.tick
				}
				last = l.tick
			}
		}
		p := r.Header.Players[i]
		j.last[p.Username] = last
		if first > 0 && !named[p.Username] {
			j.list = append(j.list, joinedPlayer{p.Username, p.TeamIndex, first})
		}
	}
	return j
}

// holder is who holds a named slot at tick: the player it is named after, or the one who took it over since. A health
// link comes with the newcomer's first body. "": somebody who is not in the header (they left again).
func (j joinedPlayers) holder(name string, tick int) string {
	best, bestD, taken := name, 0, false
	for _, p := range j.list {
		if p.team != j.team[name] || tick <= j.last[name] {
			continue
		}
		taken = true
		if d := absInt(p.tick - tick); d <= joinTicks && (best == name || d < bestD) {
			best, bestD = p.name, d
		}
	}
	if taken && best == name {
		return ""
	}
	return best
}

// readHealthRecords returns each player's health component updates in file order, keyed by username.
func (r *Reader) readHealthRecords() map[string][]healthRecord {
	b := r.b
	names := playerObjectNames(b)
	owner := make(map[uint64]string)
	joined := r.joinedPlayers(names)
	for i := indexFrom(b, healthLink, 9); i >= 0; i = indexFrom(b, healthLink, i+1) {
		if b[i-9] != 0x1B || i+12 > len(b) {
			continue
		}
		health := binary.LittleEndian.Uint64(b[i+4:])
		if !isEntity(health) || owner[health] != "" {
			continue
		}
		if name, ok := names[binary.LittleEndian.Uint64(b[i-8:])]; ok {
			if name = joined.holder(name, tickBefore(b, i)); name != "" {
				owner[health] = name
			}
		}
	}
	streamStart := indexFrom(b, movementMarker, 0)
	out := make(map[string][]healthRecord)
	key := make([]byte, 9)
	key[0] = 0x23
	var blocks []tickBlock
	for health, name := range owner {
		if r.PlayerIndexByUsername(name) < 0 {
			continue
		}
		binary.LittleEndian.PutUint64(key[1:], health)
		for i := indexFrom(b, key, 0); i >= 0; i = indexFrom(b, key, i+1) {
			rec := healthRecord{offset: i, props: make(map[uint32]float64)}
			for o := i + 9; o+5 <= len(b); {
				hash := binary.LittleEndian.Uint32(b[o:])
				n := int(b[o+4])
				if o+5+n > len(b) {
					break
				}
				switch n {
				case 1:
					rec.props[hash] = float64(b[o+5])
				case 4:
					v := binary.LittleEndian.Uint32(b[o+5:])
					if healthFloatProps[hash] {
						rec.props[hash] = float64(math.Float32frombits(v))
					} else {
						rec.props[hash] = float64(v)
					}
				}
				o += 5 + n
				if o >= len(b) || b[o] != 0x22 {
					break
				}
				o++
			}
			if len(rec.props) == 0 {
				continue
			}
			rec.snapshot = streamStart >= 0 && i < streamStart
			if !rec.snapshot {
				rec.tick = tickBefore(b, i)
				if rec.tick < 0 {
					// inside a block larger than tickBefore searches: use the chained block headers
					if blocks == nil {
						blocks = findTickBlocks(b, r.tickLimit())
					}
					k := sort.Search(len(blocks), func(j int) bool { return blocks[j].start > i }) - 1
					if k >= 0 && i < blocks[k].end {
						rec.tick = blocks[k].tick
					}
				}
				if rec.tick < 0 || (r.lastTick > 0 && rec.tick > r.lastTick) {
					continue
				}
			}
			out[name] = append(out[name], rec)
		}
	}
	for name := range out {
		recs := out[name]
		sort.Slice(recs, func(a, c int) bool { return recs[a].offset < recs[c].offset })
	}
	return out
}

// HealthSample is the player's health after an update that changed it.
type HealthSample struct {
	Tick   int     `json:"tick"`
	Phase  string  `json:"phase,omitempty"`
	Clock  float64 `json:"clock"`
	Health int     `json:"health"`
	Max    int     `json:"max"`
	State  string  `json:"state"`
	Bleed  float64 `json:"bleed,omitempty"` // bleed-out progress while downed
}

// HealthEvent is a change of a player's health.
//
// Types: damage (health lost), heal (health gained below the maximum: Doc, Finka, Thunderbird),
// boost (health above the maximum: Finka's Adrenal Surge, Doc's overheal; it then decays 1 HP per
// second, which is not an event), armor (Rook armor raises the maximum), revive, down, death.
type HealthEvent struct {
	Tick   int     `json:"tick"`
	Phase  string  `json:"phase,omitempty"`
	Clock  float64 `json:"clock"`
	Type   string  `json:"type"`
	Amount int     `json:"amount,omitempty"`
	Before int     `json:"before"`
	After  int     `json:"after"`
	// Lethal marks the hit that downed or killed the player. The replay records health only down to 0,
	// so its Amount is the health that was left, not the weapon's damage.
	Lethal bool `json:"lethal,omitempty"`
	// Source is known only for the lethal hit: the kill feed's killer for a kill, the player the
	// scoreboard credits with the kill for a down that was finished (see HealthDown).
	Source     string `json:"source,omitempty"`
	SourceBy   string `json:"sourceBy,omitempty"` // "feed" or "scoreboard"
	Weapon     string `json:"weapon,omitempty"`
	WeaponName string `json:"weaponName,omitempty"`
	Headshot   bool   `json:"headshot,omitempty"`
	EndTick    int    `json:"endTick,omitempty"` // merged regeneration (Thunderbird's Kona heals 1 HP per step)
	// The hit from the victim's animation table (weapons.go: fillHitDetails, damage events, Y11S3 and
	// Y11S4, with movement), as for deaths: damage class, side, zone code and region.
	HitDamage string `json:"hitDamage,omitempty"`
	HitSide   string `json:"hitSide,omitempty"`
	HitZone   int    `json:"hitZone,omitempty"`
	HitRegion string `json:"hitRegion,omitempty"`
	// Cause and By: what the change came from and the player behind it, deduced from shots, blasts,
	// effects and gadgets nearby (causes.go; docs/format/health.md#causes).
	Cause string `json:"cause,omitempty"`
	By    string `json:"by,omitempty"`
}

// HealthDown is a down (DBNO): the player's state entering downed.
type HealthDown struct {
	Tick  int     `json:"tick"`
	Phase string  `json:"phase,omitempty"`
	Clock float64 `json:"clock"`
	// DownedBy is the player the scoreboard credits with the victim's kill (it credits the downer, the
	// kill feed names the finisher). Downs the scoreboard does not resolve (revived, survived the round)
	// take the timeline's downer, with DownedByFrom "timeline" (timeline_fill.go).
	DownedBy     string `json:"downedBy,omitempty"`
	DownedByFrom string `json:"downedByFrom,omitempty"`
	// Cause and WeaponName: what downed them, as the damage event's cause, and the gun when it was a bullet.
	Cause      string `json:"cause,omitempty"`
	WeaponName string `json:"weaponName,omitempty"`
	// End: finished (killed while down), bledOut (bleed-out progress reached 1), revived, or roundEnd.
	End        string  `json:"end"`
	EndTick    int     `json:"endTick,omitempty"`
	EndClock   float64 `json:"endClock,omitempty"`
	FinishedBy string  `json:"finishedBy,omitempty"` // the kill feed's killer
	RevivedBy  string  `json:"revivedBy,omitempty"`  // the player themselves when they got up alone
	Revive     string  `json:"revive,omitempty"`     // how, as the revive event's cause (revives.go)
	Bleed      float64 `json:"bleed"`                // bleed-out progress at the end
}

// PlayerHealth is one player's health over the round.
type PlayerHealth struct {
	Username  string `json:"username"`
	TeamIndex int    `json:"teamIndex"`
	Spawn     int    `json:"spawn"` // health when the action phase starts
	Max       int    `json:"max"`   // maximum health when the action phase starts
	Final     int    `json:"final"`
	// DamageTaken sums the damage events: health lost from any source (enemies, teammates, self, falls),
	// counting a lethal hit as the health that was left.
	DamageTaken int `json:"damageTaken"`
	Healed      int `json:"healed"` // heal and boost events (not revives or armor)
	// DeathTick is the tick the state becomes dead; Deaths' tick is usually the same, sometimes 1 later.
	DeathTick int            `json:"deathTick,omitempty"`
	Timeline  []HealthSample `json:"timeline"`
	Events    []HealthEvent  `json:"events,omitempty"`
	Downs     []HealthDown   `json:"downs,omitempty"`
	Raw       []HealthRaw    `json:"raw,omitempty"`
}

// HealthRaw is a raw health component update (R6_HEALTH_RAW=1, research).
type HealthRaw struct {
	Tick     int                `json:"tick"`
	Offset   int                `json:"offset"`
	Snapshot bool               `json:"snapshot,omitempty"`
	Props    map[string]float64 `json:"props"`
}

// healthFold is the component's state: properties carry over until they change.
type healthFold struct {
	hp, max, state int
	bleed          float64
	known          bool // a health value has been seen
}

func (f *healthFold) apply(rec healthRecord) {
	if v, ok := rec.get(healthHP); ok {
		f.hp, f.known = int(v), true
	}
	if v, ok := rec.get(healthMax); ok {
		f.max = int(v)
	}
	if v, ok := rec.get(healthState); ok {
		f.state = int(v)
	}
	if v, ok := rec.get(healthBleed); ok {
		f.bleed = v
	}
}

// clockAt gives a tick's phase and timer reading.
type clockAt func(tick int) (phase string, clock float64)

// buildPlayerHealth turns a player's records into a timeline, events and downs. actionStart is the
// first tick of the action phase (-1 when unknown).
//
// Each round's file opens with a snapshot of every component; for the attackers it still holds the
// previous round's values, and a reset to full health follows in prep. So the state before action is
// folded from the snapshot and prep records, and events are read from the last full reset on (for
// defenders, whose snapshot is current, from the snapshot).
func buildPlayerHealth(recs []healthRecord, actionStart int, at clockAt) PlayerHealth {
	return buildHealth(recs, actionStart, at, false)
}

// respawnHealthTicks is how long after a respawn without the health value the full health may come and
// still be part of the respawn (28–53 ticks on local rounds).
const respawnHealthTicks = 100

// buildHealth is buildPlayerHealth, for a mode with respawns (Team Deathmatch) when respawns is set.
// There a death is never undone. While the player waits to respawn the state goes dead, 5, dead, and
// sometimes wounded; those records are skipped. The respawn is the first record after the death that
// sets the state healthy (or boosted) or the health above 0. With the health it is on the tick the
// new body is linked (bodies.go); a state alone comes 28–53 ticks before the health, which is then
// folded into the respawn, or alone when the player died at full health. It adds a "respawn" event
// (Before 0, After the new health) and a timeline sample, and clears DeathTick, which then holds only
// a death the round ended in.
func buildHealth(recs []healthRecord, actionStart int, at clockAt, respawns bool) PlayerHealth {
	var ph PlayerHealth
	// The spawn is the last record before action that resets health to the maximum, or the snapshot.
	spawn := -1
	var f healthFold
	for k, rec := range recs {
		if !rec.snapshot && actionStart >= 0 && rec.tick >= actionStart {
			break
		}
		prev := f
		f.apply(rec)
		_, hasHP := rec.get(healthHP)
		// a reset to full health, or an operator change (a new maximum) at full health
		if rec.snapshot || (hasHP && f.hp == f.max && f.state == stateHealthy && (f.hp > prev.hp || f.max != prev.max) && !isArmor(prev, f)) {
			spawn = k
		}
	}
	f = healthFold{}
	for k := 0; k <= spawn; k++ {
		f.apply(recs[k])
	}
	start := f
	sample := func(tick int, f healthFold) HealthSample {
		phase, clock := at(tick)
		s := HealthSample{Tick: tick, Phase: phase, Clock: clock, Health: f.hp, Max: f.max, State: healthStateName(f.state)}
		if f.state == stateDowned {
			s.Bleed = healthRound(f.bleed)
		}
		return s
	}
	event := func(tick int, typ string, before, after int) HealthEvent {
		phase, clock := at(tick)
		e := HealthEvent{Tick: tick, Phase: phase, Clock: clock, Type: typ, Before: before, After: after}
		if after != before {
			e.Amount = absInt(after - before)
		}
		return e
	}
	// The first sample is the spawn: the reset's tick, or 0 for the snapshot at the start of the file.
	if spawn >= 0 && start.known {
		tick := 0
		if !recs[spawn].snapshot {
			tick = recs[spawn].tick
		}
		ph.Timeline = append(ph.Timeline, sample(tick, start))
	}
	atAction, actionSeen := start, false
	deathStart, deathSample := -1, -1 // the death's first event and its timeline sample
	var beforeDeath healthFold
	maxRise, maxRiseTick := 0, -1 // the last rise of the maximum without the health (armor in two records)
	respawnTick := -1             // a respawn whose record had no health (respawns only)
	for k := spawn + 1; k < len(recs); k++ {
		rec := recs[k]
		if rec.snapshot {
			continue
		}
		if !actionSeen && actionStart >= 0 && rec.tick >= actionStart {
			atAction, actionSeen = f, true
		}
		prev := f
		if respawns && f.state == stateDead {
			hp, hasHP := rec.get(healthHP)
			state, hasState := rec.get(healthState)
			if !(hasHP && hp > 0) && !(hasState && (int(state) == stateHealthy || int(state) == stateBoosted)) {
				continue
			}
			f.apply(rec)
			if f.state == stateDead || f.state == stateDowned {
				f.state = stateHealthy
			}
			if !hasHP {
				// The full health comes in a record 28–53 ticks later, or never when the player died at full
				// health (a one-shot kill sends no health) and so it did not change.
				f.hp = f.max
			}
			ph.Timeline = append(ph.Timeline, sample(rec.tick, f))
			ph.Events = append(ph.Events, event(rec.tick, "respawn", 0, f.hp))
			ph.DeathTick, deathStart = 0, -1
			respawnTick = -1
			if !hasHP {
				respawnTick = rec.tick
			}
			continue
		}
		if respawnTick >= 0 {
			// A respawn without the health: the next record, when it sets full health soon after, is part of it.
			g := f
			g.apply(rec)
			_, hasHP := rec.get(healthHP)
			if hasHP && g.hp == g.max && g.state == f.state && rec.tick-respawnTick <= respawnHealthTicks {
				f = g
				ph.Timeline[len(ph.Timeline)-1].Health, ph.Timeline[len(ph.Timeline)-1].Max = f.hp, f.max
				e := &ph.Events[len(ph.Events)-1]
				e.After, e.Amount = f.hp, f.hp
				respawnTick = -1
				continue
			}
			respawnTick = -1
		}
		f.apply(rec)
		if (f.state == stateDowned || f.state == stateDead) && f.state != prev.state {
			// a down or death leaves 0 health; the record often holds only the state (a headshot)
			f.hp = 0
		}
		if prev.state == stateDead && f.state == stateDead {
			f.hp = prev.hp // a dead player's health component can still report a value (seen once in Y11S4): not a heal
		}
		if f.hp == prev.hp && f.max == prev.max && f.state == prev.state && !(f.state == stateDowned && f.bleed != prev.bleed) {
			continue
		}
		ph.Timeline = append(ph.Timeline, sample(rec.tick, f))
		if f.max > prev.max && f.hp == prev.hp && prev.max > 0 {
			maxRise, maxRiseTick = f.max-prev.max, rec.tick
		}
		switch {
		case f.hp < prev.hp:
			if prev.state == stateBoosted && prev.hp-f.hp == 1 {
				break // boost health decays 1 HP per second
			}
			if f.max < prev.max && prev.hp-f.hp == prev.max-f.max {
				break // armor lost with the maximum (the record of a death)
			}
			// Hits between two replication updates arrive as one; the trail (the fraction before the
			// last change) then lies between the two values and splits off the last hit.
			if v, ok := rec.get(healthTrail); ok && prev.max > 0 {
				if mid := int(math.Round(v * float64(prev.max))); mid < prev.hp && mid > f.hp {
					ph.Events = append(ph.Events, event(rec.tick, "damage", prev.hp, mid))
					prev.hp = mid
				}
			}
			ph.Events = append(ph.Events, event(rec.tick, "damage", prev.hp, f.hp))
		case f.hp > prev.hp:
			typ := "heal"
			switch {
			case prev.state == stateDowned || (prev.hp == 0 && f.state == stateWounded):
				typ = "revive"
			case isArmor(prev, f), f.max == prev.max && maxRiseTick >= 0 && rec.tick-maxRiseTick <= 32 && f.hp-prev.hp == maxRise:
				typ = "armor"
			case f.hp > f.max:
				typ = "boost"
			}
			if n := len(ph.Events); typ == "heal" && n > 0 {
				// Regeneration: merge steps of up to 10 HP that follow within 160 ticks into the heal before
				// them (Kona: +1 HP every ~10 ticks; Y11S4 Doc's heal: a step every 24-40 ticks that grows from
				// 1 to 8 HP until full). A longer pause starts a new heal.
				last := &ph.Events[n-1]
				end := last.Tick
				if last.EndTick > 0 {
					end = last.EndTick
				}
				step := f.hp - prev.hp
				if last.Type == "heal" && last.After == prev.hp && step <= 10 && rec.tick-end <= 160 {
					last.After, last.Amount = f.hp, f.hp-last.Before
					last.EndTick = rec.tick
					break
				}
			}
			ph.Events = append(ph.Events, event(rec.tick, typ, prev.hp, f.hp))
		}
		var down *HealthDown
		if n := len(ph.Downs); n > 0 && ph.Downs[n-1].End == "roundEnd" {
			down = &ph.Downs[n-1]
		}
		// A down leaving the downed state for wounded at 0 health is pending: a revive raises the health
		// to 20 next, a death (a transient wounded state on the kill feed's tick) sets dead.
		if down != nil && down.EndTick > 0 && f.hp > 0 {
			down.End = "revived"
		}
		if f.state != prev.state {
			switch f.state {
			case stateDowned:
				ph.Events = append(ph.Events, event(rec.tick, "down", 0, 0))
				phase, clock := at(rec.tick)
				ph.Downs = append(ph.Downs, HealthDown{Tick: rec.tick, Phase: phase, Clock: clock, End: "roundEnd"})
			case stateDead:
				deathStart = len(ph.Events)
				deathSample = len(ph.Timeline) - 1
				beforeDeath = prev
				ph.Events = append(ph.Events, event(rec.tick, "death", 0, 0))
				ph.DeathTick = rec.tick
				if down != nil {
					if down.EndTick == 0 {
						down.EndTick, down.Bleed = rec.tick, healthRound(prev.bleed)
						_, down.EndClock = at(rec.tick)
					}
					down.End = "finished"
					if down.Bleed >= 0.99 {
						down.End = "bledOut"
					}
				}
			}
			if prev.state == stateDowned && down != nil {
				down.EndTick, down.Bleed = rec.tick, healthRound(prev.bleed)
				_, down.EndClock = at(rec.tick)
				if f.hp > 0 {
					down.End = "revived"
				}
			}
			if prev.state == stateDead && deathStart >= 0 {
				// A dead state undone (the whole team at once, in rounds without kills): not a death.
				ph.Events = ph.Events[:deathStart]
				if deathStart > 0 && ph.Events[deathStart-1].Tick == ph.DeathTick && ph.Events[deathStart-1].After == 0 {
					ph.Events = ph.Events[:deathStart-1]
				}
				ph.Timeline = append(ph.Timeline[:deathSample], ph.Timeline[deathSample+1:]...)
				ph.DeathTick, deathStart = 0, -1
				f.hp = beforeDeath.hp
				ph.Timeline[len(ph.Timeline)-1].Health = f.hp
			}
		}
	}
	if n := len(ph.Downs); n > 0 && ph.Downs[n-1].End == "roundEnd" {
		ph.Downs[n-1].Bleed = healthRound(f.bleed)
	}
	if !actionSeen && actionStart >= 0 {
		atAction = f // no record in action: the state before it holds
	}
	ph.Spawn, ph.Max, ph.Final = atAction.hp, atAction.max, f.hp
	if f.state == stateDead {
		ph.Final = 0
	}
	// A death without the health value (a headshot, or the record holding only the state) sets the
	// health to 0 in the timeline.
	for k := range ph.Timeline {
		if ph.Timeline[k].State == "dead" {
			ph.Timeline[k].Health = 0
		}
	}
	// The hit that downed or killed is the one that left 0 health.
	for k := range ph.Events {
		if e := &ph.Events[k]; e.Type == "damage" && e.After == 0 {
			e.Lethal = true
		}
	}
	for _, e := range ph.Events {
		switch e.Type {
		case "damage":
			ph.DamageTaken += e.Amount
		case "heal", "boost":
			ph.Healed += e.Amount
		}
	}
	return ph
}

// isArmor reports a Rook armor pickup: the maximum and the health rise by the same amount.
func isArmor(prev, f healthFold) bool {
	return f.max > prev.max && prev.max > 0 && prev.hp > 0 && f.hp-prev.hp == f.max-prev.max
}

func healthRound(v float64) float64 { return math.Round(v*1000) / 1000 }

func absInt(v int) int {
	if v < 0 {
		return -v
	}
	return v
}

// readHealth decodes every player's health into r.Health and credits the lethal hits and downs from
// the kill feed and the scoreboard. Runs after resolveDeaths and nameKillWeapons.
func (r *Reader) readHealth() {
	recs := r.readHealthRecords()
	if len(recs) == 0 {
		return
	}
	clock := r.newRoundClock(completedPlant(r.readDefuserFrames()))
	timer := r.readTimerMs()
	at := func(tick int) (string, float64) {
		var phase string
		var seconds float64
		if len(clock.phases) > 0 {
			phase, seconds, _ = clock.at(tick)
		}
		if precise, ok := timerAt(timer, tick); ok {
			seconds = precise
		}
		return phase, seconds
	}
	raw := os.Getenv("R6_HEALTH_RAW") == "1"
	r.Health = r.Health[:0]
	for _, p := range r.Header.Players {
		rs, ok := recs[p.Username]
		if !ok {
			continue
		}
		ph := buildHealth(rs, clock.actionStart, at, r.Header.MatchType == TeamDeathmatch)
		ph.Username, ph.TeamIndex = p.Username, p.TeamIndex
		if raw {
			for _, x := range rs {
				hr := HealthRaw{Tick: x.tick, Offset: x.offset, Snapshot: x.snapshot, Props: make(map[string]float64)}
				for h, v := range x.props {
					hr.Props[hex32(h)] = v
				}
				ph.Raw = append(ph.Raw, hr)
			}
		}
		r.Health = append(r.Health, ph)
	}
	if r.Header.MatchType == TeamDeathmatch {
		r.creditRespawnHealth()
		return
	}
	r.creditHealth()
}

// creditRespawnHealth names the source of each lethal hit in Team Deathmatch: the killer, weapon and
// headshot flag of the timeline kill (respawnDeaths: matchFeedback's rows come from the timeline) of the
// same victim nearest the hit, within timelineMatchTicks. SourceBy is "timeline".
func (r *Reader) creditRespawnHealth() {
	used := make([]bool, len(r.MatchFeedback))
	for i := range r.Health {
		ph := &r.Health[i]
		for k := range ph.Events {
			e := &ph.Events[k]
			if e.Type != "damage" || !e.Lethal {
				continue
			}
			best, bestD := -1, timelineMatchTicks+1
			for j, u := range r.MatchFeedback {
				if used[j] || (u.Type != Kill && u.Type != Death) || u.Tick == 0 {
					continue
				}
				if victim := u.Target; (u.Type == Kill && victim != ph.Username) || (u.Type == Death && u.Username != ph.Username) {
					continue
				}
				if d := absInt(u.Tick - e.Tick); d < bestD {
					best, bestD = j, d
				}
			}
			if best < 0 {
				continue
			}
			used[best] = true
			if u := r.MatchFeedback[best]; u.Type == Kill {
				e.Source, e.SourceBy = u.Username, fromTimeline
				e.Weapon, e.WeaponName = u.Weapon, u.WeaponName
				e.Headshot = u.Headshot != nil && *u.Headshot
			}
		}
	}
}

// downedDeath reports a player who died while downed.
func downedDeath(ph PlayerHealth) bool {
	n := len(ph.Downs)
	return n > 0 && (ph.Downs[n-1].End == "finished" || ph.Downs[n-1].End == "bledOut")
}

// healthCreditWindow is how far (ticks) a scoreboard kill may be before the death or after the later of
// the death and the feed row and still credit it.
const healthCreditWindow = 3

// creditHealth names the source of each lethal hit and the downer of each finished down. A kill's
// lethal hit is the kill feed's killer's (with the weapon and headshot flag). For a player downed and
// then killed, the scoreboard credits the kill to the downer at the death tick; that player dealt the
// hit that downed.
func (r *Reader) creditHealth() {
	team := make(map[string]int, len(r.Header.Players))
	for _, p := range r.Header.Players {
		team[p.Username] = p.TeamIndex
	}
	feed := make(map[string]MatchUpdate)
	for _, u := range r.MatchFeedback {
		switch u.Type {
		case Kill:
			feed[u.Target] = u
		case Death:
			feed[u.Username] = u
		}
	}
	deathTick := make(map[string]int)
	lateTick := make(map[string]int) // the latest death signal: the credit can come with the feed row
	for _, d := range r.Deaths {
		deathTick[d.Username] = d.Tick
		lateTick[d.Username] = max(d.Tick, d.FeedTick)
	}
	// scoreboard kill increments, each crediting one death
	type credit struct {
		username string
		tick     int
		used     bool
	}
	var credits []credit
	// An update can raise a kill total by 2 (two kills on one tick) and is then one tick in KillTicks.
	extra := make(map[string]int)
	for _, row := range r.ScoreboardRows {
		for _, t := range row.KillTicks {
			credits = append(credits, credit{username: row.Username, tick: t})
		}
		if n := row.Round().Kills - len(row.KillTicks); n > 0 {
			extra[row.Username] = n
		}
	}
	creditFor := func(victim string, tick int, prefer string, onlyPrefer bool) string {
		best := -1
		better := func(k int) bool {
			if best < 0 {
				return true
			}
			a, b := credits[k], credits[best]
			if (a.username == prefer) != (b.username == prefer) {
				return a.username == prefer
			}
			if a.used != b.used {
				return !a.used
			}
			return absInt(a.tick-tick) < absInt(b.tick-tick)
		}
		for k, c := range credits {
			if c.tick < tick-healthCreditWindow || c.tick > max(tick, lateTick[victim])+healthCreditWindow || team[c.username] == team[victim] {
				continue
			}
			if (c.used && extra[c.username] == 0) || (onlyPrefer && c.username != prefer) {
				continue
			}
			if better(k) {
				best = k
			}
		}
		if best < 0 {
			return ""
		}
		if credits[best].used {
			extra[credits[best].username]--
		}
		credits[best].used = true
		return credits[best].username
	}
	// Deaths not preceded by a down first: their kill credit is the feed killer's.
	for i := range r.Health {
		ph := &r.Health[i]
		u, ok := feed[ph.Username]
		if !ok || downedDeath(*ph) {
			continue
		}
		if u.Type == Kill {
			creditFor(ph.Username, deathTick[ph.Username], u.Username, true)
		}
		for k := len(ph.Events) - 1; k >= 0; k-- {
			e := &ph.Events[k]
			if e.Type == "damage" && e.Lethal {
				if u.Type == Kill {
					e.Source, e.SourceBy = u.Username, "feed"
					e.Weapon, e.WeaponName = u.Weapon, u.WeaponName
					e.Headshot = u.Headshot != nil && *u.Headshot
				}
				break
			}
		}
	}
	for i := range r.Health {
		ph := &r.Health[i]
		if len(ph.Downs) == 0 {
			continue
		}
		d := &ph.Downs[len(ph.Downs)-1]
		if d.End != "finished" && d.End != "bledOut" {
			continue
		}
		u, ok := feed[ph.Username]
		if ok && u.Type == Kill {
			d.FinishedBy = u.Username
		}
		tick, ok := deathTick[ph.Username]
		if !ok {
			tick = d.EndTick
		}
		d.DownedBy = creditFor(ph.Username, tick, d.FinishedBy, false)
		if d.DownedBy == "" {
			continue
		}
		for k := len(ph.Events) - 1; k >= 0; k-- {
			e := &ph.Events[k]
			if e.Type == "damage" && e.Lethal && e.Tick <= d.Tick {
				e.Source, e.SourceBy = d.DownedBy, "scoreboard"
				break
			}
		}
	}
}
