package dissect

import "math"

// Causes that need more than a gadget's own radius: traps that are gone when they hurt, poison and fire that hurt
// step by step, and the end of extra health (docs/format/health.md#causes). Measured on 64 rounds of Y11S4, the gas
// pipe's jets beside a recording.

const (
	gasPipeStep     = 12 // damage of a gas pipe's jets each quarter second, and of a Gu Mine's poison every 2.4 s
	fxRazorbloom    = "7C5B714E"
	fxEvilEyeLaser  = "5314019A"
	poisonFirstStep = 1.8 // seconds between two steps of a Gu Mine's poison, at least and at most
	poisonLastStep  = 3.0
	fallHurts       = 4.5 // metres; the shortest drop seen to hurt is 5.2 (positions are sampled)
)

// causeScene is what the rules look at around one damage event.
type causeScene struct {
	r        *Reader
	victim   string
	moves    duelMoves
	pos      Vec3
	events   []HealthEvent // the victim's, in order; those before index have their cause
	index    int
	team     map[string]int
	ticks    func(float64) int
	ownerOf  func(*WorldEntity) string
	entityAt func(*WorldEntity, int) (Vec3, bool)
}

func (c *causeScene) foe(player string) bool {
	return player == "" || c.team[player] != c.team[c.victim]
}

// nearest finds the closest entity a rule accepts within a distance, and its owner.
func (c *causeScene) nearest(within float32, ok func(*WorldEntity) bool) (string, bool) {
	owner, found := "", false
	for k := range c.r.Entities {
		x := &c.r.Entities[k]
		if x.Position == nil || x.Placed == nil || !ok(x) {
			continue
		}
		d := length(sub(*x.Position, c.pos))
		if x.placedAt != (Vec3{}) {
			d = min(d, length(sub(x.placedAt, c.pos)))
		}
		if d < within {
			within, owner, found = d, c.ownerOf(x), true
		}
	}
	return owner, found
}

// gone reports whether an entity left the world at most `before` seconds before the damage.
func (c *causeScene) gone(x *WorldEntity, before float64) bool {
	if x.Removed == nil {
		return false
	}
	dt := c.events[c.index].Tick - x.Removed.Tick
	return dt >= 0 && dt <= c.ticks(before)
}

// deduce names the cause of a damage event that no shot explains; "" when nothing fits.
func (c *causeScene) deduce() (cause, by string) {
	e := &c.events[c.index]
	// A fall: a blast's class with no body zone, and the drop itself (5.2 m took 1, 5.4 m 7, 5.5 m 13, 6.0 m 27).
	if e.HitSide == "blast" && e.HitZone == 0 && c.fell() >= fallHurts {
		return "fall", ""
	}
	// A thrown gadget that hits the player on its way takes 5.
	if e.HitZone == 17 && e.Amount == 5 && e.HitSide != "blast" {
		if by := c.thrower(); by != "" {
			return "thrown_gadget", by
		}
	}
	// A trap goes off: it leaves the world a moment before the damage.
	if by, ok := c.nearest(1.5, func(x *WorldEntity) bool {
		return x.Type == "Gu Mine" && c.foe(c.ownerOf(x)) && c.gone(x, 0.06)
	}); ok {
		return "gu", by
	}
	if by, ok := c.nearest(3, func(x *WorldEntity) bool {
		return x.Type == "Entry Denial Device" && c.foe(c.ownerOf(x)) && c.gone(x, 0.15)
	}); ok {
		return "entry_denial_device", by
	}
	if e.Lethal {
		if by, ok := c.nearest(1.2, func(x *WorldEntity) bool {
			_, there := c.entityAt(x, e.Tick)
			return x.Type == "Welcome Mat" && c.foe(c.ownerOf(x)) && (there || c.gone(x, 0.5))
		}); ok {
			return "welcome_mat", by
		}
	}
	for _, fx := range c.r.VisualEffects {
		if fx.Position == nil || fx.Tick > e.Tick+c.ticks(0.05) {
			continue
		}
		age, d := e.Tick-fx.Tick, length(sub(*fx.Position, c.pos))
		switch {
		case fx.Class == fxRazorbloom && age <= c.ticks(0.12) && d < 6:
			by, _ := c.nearest(8, func(x *WorldEntity) bool {
				return x.Type == "Razorbloom Shell" && c.foe(c.ownerOf(x)) && length(sub(*x.Position, *fx.Position)) < 1
			})
			return "razorbloom", by
		case fx.Class == fxEvilEyeLaser && e.Amount == 5 && d < 3 && c.foe(fx.Player) && (fx.End == 0 || e.Tick <= fx.End):
			return "evil_eye", fx.Player
		case fx.Name == "Barbed Wire" && fx.Kind != "impact" && e.Amount == 5 && d < 2.5 && fx.Player != "" && c.foe(fx.Player):
			return "barbed_wire", fx.Player
		case fx.Name == "Remote Gas Grenade" && e.Amount == 15 && d < 5 && age <= c.ticks(12):
			return "gas", fx.Player
		}
	}
	return c.steps()
}

// fell is how far the victim dropped in the 1.2 seconds up to the damage.
func (c *causeScene) fell() float32 {
	hit, ok := c.moves.at(c.victim, c.events[c.index].Tick)
	if !ok {
		return 0
	}
	var top, low float32
	n := 0
	for _, s := range c.moves[c.victim] {
		if s.Time < hit.Time-1.2 || s.Time > hit.Time+0.1 {
			continue
		}
		if n == 0 || s.Z > top {
			top = s.Z
		}
		if n == 0 || s.Z < low {
			low = s.Z
		}
		n++
	}
	return top - low
}

// thrower is the enemy who last started to throw, in the two seconds before; a cloud's gadget counts from its start.
func (c *causeScene) thrower() string {
	t, best, by := c.events[c.index].Tick, 0, ""
	for _, a := range c.r.Actions {
		if a.Action != "throw" || c.team[a.Username] == c.team[c.victim] || a.Start.Tick > t+c.ticks(0.05) || a.Start.Tick < t-c.ticks(2) {
			continue
		}
		if by == "" || a.Start.Tick > best {
			best, by = a.Start.Tick, a.Username
		}
	}
	return by
}

// steps recognises damage by its rhythm: a Gu Mine's poison and standing in fire.
func (c *causeScene) steps() (cause, by string) {
	e := &c.events[c.index]
	same := func(a, b *HealthEvent) bool { return a.Amount == b.Amount || a.Lethal || b.Lethal }
	// Another step of a cause that is already known; the last one takes what health was left.
	for i := c.index - 1; i >= 0; i-- {
		p := &c.events[i]
		if p.Type != "damage" {
			continue
		}
		dt := e.Tick - p.Tick
		if dt > c.ticks(poisonLastStep) {
			break
		}
		if p.Cause == "gu" && e.Amount <= gasPipeStep && (dt >= c.ticks(poisonFirstStep) || dt <= c.ticks(0.1)) {
			return "gu", p.By
		}
		if p.Cause == "fire" && same(p, e) && e.Amount <= p.Amount && dt <= c.ticks(0.5) {
			return "fire", p.By
		}
	}
	if e.Amount != gasPipeStep && e.Amount != 14 {
		return "", ""
	}
	for i := c.index + 1; i < len(c.events); i++ {
		n := &c.events[i]
		if n.Type != "damage" {
			continue
		}
		if dt := n.Tick - e.Tick; dt >= c.ticks(0.15) && dt <= c.ticks(0.5) && same(e, n) && n.Amount <= e.Amount {
			return "fire", c.fireBy()
		}
		break
	}
	return "", ""
}

// fireBy is whose fire burns within 6 m: the owner of the canister that went off, when the replay names one.
func (c *causeScene) fireBy() string {
	t, best, by := c.events[c.index].Tick, float32(6), ""
	for _, fx := range c.r.VisualEffects {
		if fx.Position == nil || fx.Player == "" || fx.Kind != "explosion" || fx.Tick > t || fx.Tick < t-c.ticks(25) {
			continue
		}
		if d := length(sub(*fx.Position, c.pos)); d < best {
			best, by = d, fx.Player
		}
	}
	return by
}

// looseShot is the shot behind gun damage that no shot's line explains: of the damage's weapon class, a quarter second
// before at most, passing within twice the usual distance (a shotgun's pellets spread). Enemies come first.
func looseShot(shots []Shot, e *HealthEvent, v string, at MovementSample, team map[string]int, ticks func(float64) int) string {
	by, best, friend := "", float32(math.Inf(1)), true
	for _, s := range shots {
		if s.Username == v || WeaponClass(s.WeaponName) != e.HitDamage || s.Tick < e.Tick-ticks(0.25) || s.Tick > e.Tick+ticks(duelHitLead) {
			continue
		}
		miss, along, ok := duelPass(*s.Origin, *s.Direction, at)
		if !ok || !duelReach(miss/2, along, at) {
			continue
		}
		f := team[s.Username] == team[v]
		if f && !friend || f == friend && miss >= best {
			continue
		}
		by, best, friend = s.Username, miss, f
	}
	return by
}
