package dissect

import (
	"math"
	"strings"
)

// Causes that need more than a gadget's own radius: traps that are gone when they hurt, poison and fire that hurt
// step by step, and the end of extra health (docs/format/health.md#causes). Measured on 64 rounds of Y11S4, the gas
// pipe's jets beside a recording.

const (
	gasPipeStep     = 12 // damage of a gas pipe's jets each quarter second, and of a Gu Mine's poison every 2 s
	fxRazorbloom    = "7C5B714E"
	fxEvilEyeLaser  = "5314019A"
	fxShock         = "24C90029" // on a player hit by a camera's or drone's laser: Evil Eye, Shock Drone, Argus Camera
	fxTripLaser     = "29D02DBB" // on a player who crosses a T.R.I.P. laser
	fxSpikes        = "02133F8E" // on a player hurt by barbed wire or Trax Stingers
	fxAirjab        = "68CD1D11" // on a player an Airjab or Oryx's dash throws off balance
	fxBurnt         = "4217A544" // on a player hurt by fire, and the next
	fxBurntToo      = "28273544"
	fxDroneUse      = "094F632C" // an attacker uses a gadget; Twitch: her drone fires
	fxFire          = "09CC27C9"
	fxHullCharge    = "CD0BB23A" // Blackbeard running someone down with his H.U.L.L. shield
	gonneProjectile = "52EDBB2D" // the GONNE-6's round
	poisonStep      = 2.0 // seconds between two steps of a Gu Mine's poison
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
	operator map[string]string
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
	if e.HitDamage == "" && e.HitSide == "" && e.Amount < 40 && c.fell() >= fallHurts {
		return "fall", "" // seasons whose table does not say what hit
	}
	// A gadget that hits the player on its way takes 5, thrown or from a launcher.
	if e.HitZone == 17 && (e.Amount == 5 || e.Lethal && e.Amount < 5) && e.HitSide != "blast" {
		if by := c.thrower(); by != "" {
			return "thrown_gadget", by
		}
		if by := c.launcher(); by != "" {
			return "thrown_gadget", by
		}
	}
	if e.HitZone == 17 && e.Amount >= 50 && c.operator[c.launcher()] == "Noor" {
		return "Horus Lance", c.launcher()
	}
	if e.Lethal && e.HitZone == 17 && e.HitDamage == "explosive" && e.Source != "" {
		if p, ok := c.moves.at(e.Source, e.Tick); ok && length(sub(Vec3{p.X, p.Y, p.Z}, c.pos)) < 2.5 {
			return "Melee", e.Source
		}
	}
	if e.Lethal {
		if by, ok := c.mat(e.Tick); ok {
			return "welcome_mat", by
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
	for _, fx := range c.r.VisualEffects {
		if fx.Position == nil || fx.Tick > e.Tick+c.ticks(0.05) {
			continue
		}
		age, d := e.Tick-fx.Tick, length(sub(*fx.Position, c.pos))
		switch {
		case fx.Class == fxRazorbloom && age <= c.ticks(0.2) && d < 6:
			by, _ := c.nearest(8, func(x *WorldEntity) bool {
				return x.Type == "Razorbloom Shell" && c.foe(c.ownerOf(x)) && length(sub(*x.Position, *fx.Position)) < 1
			})
			return "razorbloom", by
		case fx.Class == fxEvilEyeLaser && (e.Amount == 5 || e.Lethal && e.Amount < 5) && d < 8 && c.foe(fx.Player) && (fx.End == 0 || e.Tick <= fx.End):
			return "evil_eye", fx.Player
		case fx.Name == "Barbed Wire" && fx.Kind != "impact" && e.Amount == 5 && d < 2.5 && fx.Player != "" && c.foe(fx.Player):
			return "barbed_wire", fx.Player
		case fx.Name == "Remote Gas Grenade" && e.Amount == 15 && d < 5 && age <= c.ticks(12):
			return "gas", fx.Player
		case fx.Class == fxTripLaser && fx.Player == c.victim && (age <= c.ticks(0.1) || age <= c.ticks(1) && (e.Amount == 20 || e.Amount == 22)):
			return "trip_laser", c.enemy("Denari")
		case fx.Class == fxHullCharge && e.Amount == 20 && d < 3 && age <= c.ticks(1) && c.foe(fx.Player):
			return "hull_charge", fx.Player
		}
	}
	for _, fx := range c.r.VisualEffects {
		if fx.Class == fxShock && fx.Player == c.victim && absInt(e.Tick-fx.Tick) <= c.ticks(0.1) {
			if cause, by := c.shock(); cause != "" {
				return cause, by
			}
		}
	}
	// What the game shows on whom it hurts tells the kind: spikes, fire, an Airjab.
	for _, fx := range c.r.VisualEffects {
		if fx.Player != c.victim || absInt(e.Tick-fx.Tick) > c.ticks(0.1) {
			continue
		}
		switch {
		case fx.Class == fxSpikes && (e.Amount == 5 || e.Lethal && e.Amount < 5):
			if by, ok := c.nearest(8, func(x *WorldEntity) bool { return x.Type == "Barbed Wire" && c.foe(c.ownerOf(x)) }); ok {
				return "barbed_wire", by
			}
			return "barbed_wire", c.wire()
		case fx.Class == fxAirjab && e.Amount == 5:
			if c.operator[c.victim] == "Oryx" { // his own dash through a wall does the same
				return "oryx_dash", c.victim
			}
			if by := c.enemy("Nomad"); by != "" {
				return "Airjab Launcher", by
			}
			return "oryx_dash", c.enemy("Oryx")
		case (fx.Class == fxBurnt || fx.Class == fxBurntToo) && (e.Amount == gasPipeStep || e.Amount == 14 || e.Lethal && e.Amount < 14):
			if by, ok := c.flames(); ok {
				return "fire", by
			}
			if by, ok := c.lance(); ok {
				return "fire", by
			}
			return "fire", ""
		}
	}
	// A Shock Drone's hit without the victim's effect: the drone fires (its owner's effect) and is within reach.
	if t := c.enemy("Twitch"); t != "" && e.Amount == 5 && e.HitDamage == "" {
		for _, fx := range c.r.VisualEffects {
			if fx.Class != fxDroneUse || fx.Player != t || absInt(e.Tick-fx.Tick) > c.ticks(0.15) {
				continue
			}
			if _, ok := c.nearest(12, func(x *WorldEntity) bool {
				_, there := c.entityAt(x, e.Tick)
				return there && c.ownerOf(x) == t && strings.HasPrefix(x.Type, "drone")
			}); ok {
				return "shock_drone", t
			}
		}
	}
	if by, ok := c.nearest(3, func(x *WorldEntity) bool { return x.Asset == gonneProjectile && c.foe(c.ownerOf(x)) && c.gone(x, 0.15) }); ok {
		return "GONNE-6", by
	}
	if e.Amount == 5 && e.HitSide != "blast" {
		// Ram's Auto Breacher rolls into players of either side, every half second.
		if e.HitZone == 8 && e.HitDamage == "explosive" {
			if by := c.breacher(); by != "" {
				return "BU-GI Auto Breacher", by
			}
		}
		// something of the other side that left their hands moments ago and is next to the victim
		if by, ok := c.nearest(2.5, func(x *WorldEntity) bool {
			owner := c.ownerOf(x)
			age := e.Tick - x.Placed.Tick
			return owner != "" && c.foe(owner) && (x.Kind == 110 || x.Kind == 114 || x.Kind == 142 || x.Kind == 146) && age >= -c.ticks(0.1) && (age <= c.ticks(2) || c.flies(x))
		}); ok {
			return "thrown_gadget", by
		}
	}
	return c.steps()
}

// breacher is the Ram whose Auto Breacher is near the victim, or left their hands in the two seconds before.
func (c *causeScene) breacher() string {
	if by, ok := c.nearest(8, func(x *WorldEntity) bool {
		_, there := c.entityAt(x, c.events[c.index].Tick)
		return there && x.Type == "BU-GI Auto Breacher"
	}); ok {
		return by
	}
	t := c.events[c.index].Tick
	for _, a := range c.r.Actions {
		if a.Action == "throw" && c.operator[a.Username] == "Ram" && a.Start.Tick <= t && a.Start.Tick >= t-c.ticks(2) {
			return a.Username
		}
	}
	return ""
}

// mat is the enemy Welcome Mat under the victim.
func (c *causeScene) mat(tick int) (string, bool) {
	return c.nearest(1.2, func(x *WorldEntity) bool {
		_, there := c.entityAt(x, tick)
		return x.Type == "Welcome Mat" && c.foe(c.ownerOf(x)) && (there || c.gone(x, 0.5))
	})
}

// enemy is the player of the other side with an operator, "" if there is none.
func (c *causeScene) enemy(operator string) string {
	for p, op := range c.operator {
		if op == operator && c.team[p] != c.team[c.victim] {
			return p
		}
	}
	return ""
}

// shock tells whose laser hit the victim: all of them leave the same effect. An Evil Eye's own laser is a separate
// effect; a Shock Drone is near; a Shock Drone that Mozzie took is his.
func (c *causeScene) shock() (cause, by string) {
	e := &c.events[c.index]
	for _, fx := range c.r.VisualEffects {
		if fx.Class == fxEvilEyeLaser && c.foe(fx.Player) && absInt(e.Tick-fx.Tick) <= c.ticks(2) {
			return "evil_eye", fx.Player
		}
	}
	twitch, zero, maestro := c.enemy("Twitch"), c.enemy("Zero"), c.enemy("Maestro")
	if twitch != "" && zero != "" { // both can be there: the drone is close to whom it hits
		if _, ok := c.nearest(12, func(x *WorldEntity) bool { return x.Operator == "Twitch" && c.ownerOf(x) == twitch }); !ok {
			twitch = ""
		}
	}
	switch {
	case twitch != "":
		return "shock_drone", twitch
	case zero != "":
		return "argus_camera", zero
	case maestro != "":
		return "evil_eye", maestro
	}
	if m := c.enemy("Mozzie"); m != "" {
		return "shock_drone", m
	}
	return "", ""
}

// launcher is the enemy whose gadget launcher (no gun class) fired in the second before.
func (c *causeScene) launcher() string {
	t, by := c.events[c.index].Tick, ""
	for _, s := range c.r.Shots {
		if dt := t - s.Tick; dt >= 0 && dt <= c.ticks(1) && c.team[s.Username] != c.team[c.victim] && WeaponClass(s.WeaponName) == "" {
			by = s.Username
		}
	}
	return by
}

// killerShot is the player who killed the victim within the next half second and fires their gun now: a burst whose
// hits the victim's table does not describe (the first second of a round).
func (c *causeScene) killerShot() string {
	e := &c.events[c.index]
	for i := c.index; i < len(c.events) && c.events[i].Tick <= e.Tick+c.ticks(0.5); i++ {
		k := &c.events[i]
		if k.Type != "damage" || !k.Lethal || k.Source == "" {
			continue
		}
		for _, s := range c.r.Shots {
			if dt := e.Tick - s.Tick; s.Username == k.Source && WeaponClass(s.WeaponName) != "" && dt >= -c.ticks(0.05) && dt <= c.ticks(0.15) {
				return k.Source
			}
		}
	}
	return ""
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

// apart is the seconds between two events: by the round's clock, which stays right where the recording's tick rate
// falls from 240 to 30 within a round, or by ticks when the phase changed between them.
func (c *causeScene) apart(a, b *HealthEvent) float64 {
	if a.Phase == b.Phase && a.Clock > 0 && b.Clock > 0 {
		return math.Abs(a.Clock - b.Clock)
	}
	return float64(b.Tick-a.Tick) / float64(max(1, c.ticks(1)))
}

// steps recognises damage by its rhythm: a Gu Mine's poison and standing in fire.
func (c *causeScene) steps() (cause, by string) {
	e := &c.events[c.index]
	same := func(a, b *HealthEvent) bool { return a.Amount == b.Amount || a.Lethal || b.Lethal }
	// Another step of a cause that is already known; the last one takes what health was left.
	stepped := false
	for i := c.index - 1; i >= 0; i-- {
		p := &c.events[i]
		if p.Type != "damage" {
			continue
		}
		gap := c.apart(p, e)
		if gap > 6.2 {
			break
		}
		if p.Cause == "evil_eye" && e.Amount == 5 && e.HitZone != 17 && gap <= 5 {
			return "evil_eye", p.By
		}
		if p.Cause == "gu" && gap > 0.12 && gap < 1 {
			stepped = true // the poison has just had its step: this is something else
		}
		if p.Cause == "gu" && e.Amount <= gasPipeStep && !stepped {
			if off := math.Abs(gap - poisonStep*math.Round(gap/poisonStep)); off <= 0.12 { // also after a step that did nothing
				return "gu", p.By
			}
		}
		if p.Cause == "phone" && (e.Amount == gasPipeStep || e.Amount == 14 || e.Lethal && e.Amount < 14) && gap <= 5.5 {
			return "fire", p.By // the phone burns for five seconds
		}
		if p.Cause == "fire" && same(p, e) && e.Amount <= p.Amount && gap <= 0.5 {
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
		if gap := c.apart(e, n); gap >= 0.1 && gap <= 0.5 && same(e, n) && n.Amount <= e.Amount {
			return "fire", c.fireBy()
		}
		break
	}
	// One step alone: in the flames, beside Dokkaebi's burning phone, a lance of Noor's or a gas pipe that burns.
	if by, ok := c.flames(); ok {
		return "fire", by
	}
	if by, ok := c.nearest(2, func(x *WorldEntity) bool {
		_, there := c.entityAt(x, e.Tick)
		return there && x.Operator == "Dokkaebi" && x.Kind == 122
	}); ok {
		return "fire", by
	}
	if by, ok := c.lance(); ok {
		return "fire", by
	}
	if _, ok := c.nearest(4.5, func(x *WorldEntity) bool {
		return x.Type == "gas pipe" && x.Removed != nil && x.Removed.Tick >= e.Tick-c.ticks(5) && x.Removed.Tick <= e.Tick+c.ticks(15)
	}); ok {
		return "fire", ""
	}
	return "", ""
}

// lance is a lance of Noor's beside the victim, fired in the 12 seconds before (longer ago it has burnt out).
func (c *causeScene) lance() (string, bool) {
	t := c.events[c.index].Tick
	return c.nearest(3, func(x *WorldEntity) bool {
		return x.Operator == "Noor" && x.Kind == 114 && x.Placed.Tick <= t && (x.Placed.Tick >= t-c.ticks(12) || x.Removed != nil && x.Removed.Tick >= t && x.Placed.Tick >= t-c.ticks(25))
	})
}

// wire is whose barbed wire the victim stepped in last, by its effects within 8 m.
func (c *causeScene) wire() string {
	t, best, by := c.events[c.index].Tick, float32(8), ""
	for _, fx := range c.r.VisualEffects {
		if fx.Name != "Barbed Wire" || fx.Player == "" || !c.foe(fx.Player) || fx.Position == nil || fx.Tick > t+c.ticks(0.1) {
			continue
		}
		if d := length(sub(*fx.Position, c.pos)); d < best {
			best, by = d, fx.Player
		}
	}
	return by
}

// flies tells whether an entity moves through the air now: a grenade held for a while is placed long before it hits.
func (c *causeScene) flies(x *WorldEntity) bool {
	t := c.events[c.index].Tick
	a, was := c.entityAt(x, t-c.ticks(0.2))
	b, is := c.entityAt(x, t+c.ticks(0.1))
	return was && is && length(sub(a, b)) > 1
}

// flames tells whether the victim stands in a fire that burns now: within 1.5 m of a point it has spread to.
func (c *causeScene) flames() (by string, ok bool) {
	t := c.events[c.index].Tick
	for _, fx := range c.r.VisualEffects {
		if fx.Class != fxFire || fx.Position == nil || fx.Tick > t || fx.End != 0 && fx.End < t {
			continue
		}
		in := length(sub(*fx.Position, c.pos)) < 1.5
		for _, p := range fx.Points {
			in = in || p.Tick <= t && length(sub(p.Position, c.pos)) < 1.5
		}
		if !in {
			continue
		}
		if fx.Player != "" {
			return fx.Player, true
		}
		for k := range c.r.Entities { // what was fired or set down where the fire began
			x := &c.r.Entities[k]
			if x.Position != nil && x.Kind == 122 && absInt(x.Placed.Tick-fx.Tick) <= c.ticks(0.5) && length(sub(*x.Position, *fx.Position)) < 1.5 {
				return c.ownerOf(x), true
			}
		}
		return "", true
	}
	return "", false
}

// blindShot is the enemy who fires a gun now whose line, walls and floors aside, passes the victim: a hit through
// a surface can come without the victim's table describing it.
func (c *causeScene) blindShot(at MovementSample) string {
	t, by, best := c.events[c.index].Tick, "", float32(math.Inf(1))
	for _, s := range c.r.Shots {
		if s.Origin == nil || s.Direction == nil || !c.foe(s.Username) || WeaponClass(s.WeaponName) == "" || t-s.Tick > c.ticks(0.15) || s.Tick-t > c.ticks(0.05) {
			continue
		}
		if miss, along, ok := duelPass(*s.Origin, *s.Direction, at); ok && along < 12 && duelReach(miss/2, along, at) && miss < best {
			by, best = s.Username, miss
		}
	}
	return by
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

// staleShot is the enemy whose bullet passes the victim now: right after a blast or gas the victim's table can still
// describe that instead of the bullet.
func staleShot(shots []Shot, e *HealthEvent, at MovementSample, v string, team map[string]int, ticks func(float64) int) string {
	by, best := "", float32(math.Inf(1))
	for _, s := range shots {
		if team[s.Username] == team[v] || WeaponClass(s.WeaponName) == "" || s.Tick < e.Tick-ticks(0.25) || s.Tick > e.Tick+ticks(duelHitLead) {
			continue
		}
		if miss, along, ok := duelPass(*s.Origin, *s.Direction, at); ok && duelReach(miss, along, at) && miss < best {
			by, best = s.Username, miss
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
