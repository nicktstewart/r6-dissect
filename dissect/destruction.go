package dissect

import (
	"encoding/binary"
	"math"
	"os"
	"sort"
	"strconv"
	"strings"
)

// Destruction sources (docs/FORMAT.md, "Destruction sources").
//
// A destruction hit is a projectile impact: bullets, pellets and slugs. Its class and size name the
// surface material (the same spot gives the same class in every round; 97 % of hits in a 0.3 m cell
// share one), not the weapon, and its header has no instigator (except hits on characters, whose
// instigator is the character hit). Melee (the knife, Aruni's arm, Skopós), Sledge's hammer and
// every explosive write no destruction hits: they are blasts (blasts.go). Each hit is attributed here,
// in this order:
//
//   - shot: a decrease of a player's loaded rounds up to 0.4 s after the hit (the hit is written up to
//     12 ticks at 30/s before the ammo update), with the hit point within the weapon's cone around
//     that player's view between 0.125 s before the hit and the ammo update (10°, shotguns 16°, or
//     0.6 m off the line at short range). The nearest view, relative to the cone, wins.
//   - entity: a gadget removed within 0.2 s before to 1.25 s after the hit and 3.5 m of it, or
//     sitting within 1.5 m (mostly shots at the gadget whose ammo update was not matched).
//   - near: no shot matched; the player whose eyes are within 2.2 m of the hit and who looks at it
//     (within 50°). Mostly shotgun pellets of the first shot of a round (no ammo update before it).
//
// Windows are in seconds because rounds tick at 30 to 400 per second. Hits on targets that are not
// surfaces (characters, shields, Kiba Barrier foam, Mira's windows, Castle's panels, Rauora's panels)
// are marked by Target and left out of holes.

// HitSource says who and what made a destruction hit.
type HitSource struct {
	Player    string  `json:"player,omitempty"`
	Operator  string  `json:"operator,omitempty"`
	Kind      string  `json:"kind"`                // gun, gadget, unknown
	Item      string  `json:"item,omitempty"`      // weapon or entity type
	ItemClass string  `json:"itemClass,omitempty"` // AR, SMG, DMR, LMG, pistol, machine pistol, hand cannon, shotgun, slug shotgun, sniper, gadget
	By        string  `json:"by"`                  // shot, entity, near
	Angle     float32 `json:"angle,omitempty"`     // degrees between the view and the hit (shot, near)
	Range     float32 `json:"range,omitempty"`     // metres from the eye (shot, near) or the gadget (entity)
	Delay     int     `json:"delay,omitempty"`     // ticks from the hit to the ammo update or the removal
}

// hitTargets are hit classes on things that are not walls or floors.
var hitTargets = map[string]string{
	"58416DD5": "character", // instigator: the character hit (a median 0.38 m from its centre)
	"58416DB5": "character",
	"A79268B0": "character",
	"069992C1": "character", // entity: a character; floors only, strength 0
	"9F6C89FE": "shield",
	"9B309C6A": "Kiba Barrier", // 97 % within 1.2 m of a Kiba Barrier
	"C528937A": "Black Mirror",
	"0364833E": "Armor Panel",
	"3DA77D01": "D.O.M. Panel",
}

// weaponClasses gives the in-game class of named weapons (research/destruction/destruction_weapons.py).
var weaponClasses = map[string]string{}

func init() {
	for class, names := range map[string][]string{
		"AR": {"416-C Carbine", "AK-12", "AUG A2", "F2", "G36C", "AR33", "L85A2", "R4-C", "552 Commando", "556xi", "ARX200",
			"C7E", "C8-SFW", "Commando 9", "F90", "M4", "M762", "Type-89", "AK-74M", "PCX-33", "POF9", "Spear .308", "V308",
			"SC3000K", "Mk17 CQB", "AUG A3", "PARA-308", "XK23"},
		"SMG": {"MP5", "MP5K", "MP5SD", "MP7", "MPX", "P90", "UMP45", "9x19VSN", "Vector .45 ACP", "T-5 SMG", "PDW9",
			"Scorpion EVO 3 A1", "FMG-9", "K1A", "P10 RONI", "UZK50Gi", "9mm C1", "M12", "MBZ-19", "Mx4 Storm"},
		"machine pistol": {"SMG-11", "SMG-12", "Bearing 9", "C75 Auto", "SPSMG9"},
		"pistol": {"5.7 USG", "LFP586", "GSh-18", "M45 MEUSOC", "P226 Mk 25", "P229", "P9", "P12", "PMM", "PRB92", "Q-929", "RG15",
			"SDP 9mm", "Mk1 9mm", "1911 TACOPS", ".44 Mag Semi-Auto", "Keratos .357", "P-10C", "Luison", "TACIT .45", "Reaper MK2", "USP40"},
		"hand cannon": {"D-50", ".44 Vendetta"},
		"DMR":         {"417", "Mk 14 EBR", "OTs-03", "CAMRS", "SR-25", "AR-15.50", "PMR90A2"},
		"sniper":      {"CSRX 300"},
		"LMG":         {"6P41", "G8A1", "M249", "LMG-E", "T-95 LSW", "DP27", "ALDA 5.56", "M249 SAW"},
		"shotgun": {"ACS12", "M590A1", "M870", "M1014", "SG-CQB", "SPAS-15", "SuperNova", "FO-12", "Super Shorty", "ITA12L", "ITA12S", "SIX12", "SIX12 SD", "Bailiff 410", "Skeleton Key",
			"SPAS-12", "SASG-12", "Super 90"},
		"slug shotgun": {"BOSG.12.2", "TCSG12", "Glaive-12"},
	} {
		for _, n := range names {
			weaponClasses[n] = class
		}
	}
}

// WeaponClass returns the class of a named weapon, or "".
func WeaponClass(name string) string { return weaponClasses[name] }

type shotEvent struct {
	tick   int
	player int
	slot   LoadoutSlot
	item   uint64
	rounds int
}

// readShotEvents lists the decreases of each loadout slot's loaded count (ammo updates, loadout.go):
// shots for weapons, uses for gadgets with a count.
func (r *Reader) readShotEvents() []shotEvent {
	if r.slotObjects == nil {
		return nil
	}
	b := r.b
	slotOf := ammoSlotObjects(b)
	last := map[uint64]int{}
	var out []shotEvent
	type rec struct {
		tick, loaded int
		so           slotOwner
		object       uint64
	}
	var recs []rec
	for i := indexFrom(b, ammoLoaded, 9); i >= 0; i = indexFrom(b, ammoLoaded, i+1) {
		if b[i-9] != 0x23 || i+9 > len(b) {
			continue
		}
		object := slotOf[binary.LittleEndian.Uint64(b[i-8:])]
		so, ok := r.slotObjects[object]
		if !ok {
			continue
		}
		tick := tickBefore(b, i)
		if tick < 0 {
			continue
		}
		recs = append(recs, rec{tick, int(binary.LittleEndian.Uint32(b[i+5:])), so, object})
	}
	sort.SliceStable(recs, func(x, y int) bool { return recs[x].tick < recs[y].tick })
	full := map[uint64]int{}
	for _, c := range recs {
		full[c.object] = max(full[c.object], c.loaded)
	}
	for _, c := range recs {
		prev, ok := last[c.object]
		if !ok && c.tick > 0 {
			// The first update arrives with the first shot when the round's opening snapshot has none.
			prev, ok = full[c.object], true
		}
		if ok && c.loaded < prev {
			if p := r.PlayerIndexByUsername(c.so.owner); p >= 0 {
				out = append(out, shotEvent{c.tick, p, c.so.slot, c.so.item, prev - c.loaded})
			}
		}
		last[c.object] = c.loaded
	}
	return out
}

func (r *Reader) viewAt(player string, tick int) (viewSample, bool) {
	v := r.views[player]
	k := sort.Search(len(v), func(i int) bool { return v[i].tick > tick }) - 1
	if k < 0 {
		return viewSample{}, false
	}
	return v[k], true
}

// bestView is the smallest angle between a player's view and p over the views in [from, to] (and the
// one held at from), with the distance at that view.
func (r *Reader) bestView(player string, from, to int, p Vec3) (float32, float32, bool) {
	v := r.views[player]
	k := sort.Search(len(v), func(i int) bool { return v[i].tick > from }) - 1
	if k < 0 {
		k = 0
	}
	best, dist, ok := float32(math.Inf(1)), float32(0), false
	for ; k < len(v) && v[k].tick <= to; k++ {
		a, d := v[k].viewAngle(p)
		if a < best {
			best, dist, ok = a, d, true
		}
	}
	return best, dist, ok
}

func (v viewSample) eye() Vec3 { return Vec3{v.pos.X, v.pos.Y, v.pos.Z + eyeHeight(v.stance)} }

func (v viewSample) dir() Vec3 {
	yaw, pitch := float64(v.yaw)*math.Pi/180, float64(v.pitch)*math.Pi/180
	return Vec3{float32(math.Cos(pitch) * math.Cos(yaw)), float32(math.Cos(pitch) * math.Sin(yaw)), float32(math.Sin(pitch))}
}

// viewAngle is the angle (degrees) between the view and the direction to p, and the distance to p.
func (v viewSample) viewAngle(p Vec3) (float32, float32) {
	d := sub(p, v.eye())
	l := length(d)
	if l == 0 {
		return 0, 0
	}
	c := float64(dot(d, v.dir()) / l)
	return float32(math.Acos(math.Max(-1, math.Min(1, c))) * 180 / math.Pi), l
}

var (
	shotLagMax     = 0.4   // seconds from a hit to the ammo update of its shot
	shotViewBefore = 0.125 // seconds before the hit from which views count
	shotCone       = 10.0  // degrees
	shotgunCone    = 16.0  // degrees
	shotMiss       = 0.6   // metres off the view line accepted at short range
	meleeReach     = float32(2.2)
	meleeCone      = float32(50)
	entityReach    = float32(3.5)
	entityNear     = float32(1.5)
	entityLagStart = -0.2 // seconds from the hit to the gadget's removal
	entityLagEnd   = 1.25
	meleeViewAge   = 2.0 // seconds a held view counts for melee
)

// R6_ATTRIB="shotLagMax=0.4,shotCone=10,…" overrides the constants above (research sweeps).
func init() {
	for _, kv := range strings.Split(os.Getenv("R6_ATTRIB"), ",") {
		k, v, ok := strings.Cut(kv, "=")
		if !ok {
			continue
		}
		f, err := strconv.ParseFloat(v, 64)
		if err != nil {
			continue
		}
		switch k {
		case "shotLagMax":
			shotLagMax = f
		case "shotViewBefore":
			shotViewBefore = f
		case "shotCone":
			shotCone = f
		case "shotgunCone":
			shotgunCone = f
		case "shotMiss":
			shotMiss = f
		case "meleeReach":
			meleeReach = float32(f)
		case "meleeCone":
			meleeCone = float32(f)
		case "entityReach":
			entityReach = float32(f)
		case "entityNear":
			entityNear = float32(f)
		case "entityLagStart":
			entityLagStart = f
		case "entityLagEnd":
			entityLagEnd = f
		}
	}
}

// mapEntityTypes are entities that never cause destruction hits.
var mapEntityTypes = map[string]bool{"barricade": true, "reinforcement": true, "hatch cover": true, "defuser": true,
	"dropped weapon": true, "death marker": true, "drone": true, "drone (action)": true, "Armor Panel": true}

// attributeHits sets each destruction hit's Source and Target.
func (r *Reader) attributeHits() {
	if len(r.DestructionHits) == 0 {
		return
	}
	shots := r.readShotEvents()
	sort.Slice(shots, func(a, b int) bool { return shots[a].tick < shots[b].tick })
	deaths := map[string]int{}
	for _, d := range r.Deaths {
		deaths[d.Username] = d.Tick
	}
	alive := func(p string, tick int) bool {
		t, ok := deaths[p]
		return !ok || tick <= t
	}
	op := func(p int) string { return r.Header.Players[p].Operator.String() }
	// Windows are in seconds: rounds tick at 30 to 400 per second.
	tps := r.tickRate()
	ticks := func(seconds float64) int { return int(math.Round(seconds * tps)) }
	characters := make(map[uint64]int, len(r.Movement))
	for _, m := range r.Movement {
		if p := r.PlayerIndexByUsername(m.Username); p >= 0 {
			characters[m.Entity] = p
			for _, b := range m.Bodies {
				characters[b] = p
			}
		}
	}
	var gadgets []*WorldEntity
	for k := range r.Entities {
		e := &r.Entities[k]
		if e.Position != nil && e.Placed != nil && !mapEntityTypes[e.Type] {
			gadgets = append(gadgets, e)
		}
	}
	for k := range r.DestructionHits {
		h := &r.DestructionHits[k]
		h.Target = hitTargets[h.Class]
		victim, hasVictim := characters[h.instigator]
		// shots
		lo := sort.Search(len(shots), func(i int) bool { return shots[i].tick >= h.Tick-ticks(0.04) })
		var best *HitSource
		bestScore := float32(math.Inf(1))
		for _, s := range shots[lo:] {
			if s.tick > h.Tick+ticks(shotLagMax) {
				break
			}
			if s.slot != SlotPrimary && s.slot != SlotSecondary && WeaponName(s.item) != "Skeleton Key" {
				continue
			}
			if hasVictim && s.player == victim {
				continue // nobody shoots themselves
			}
			name := r.Header.Players[s.player].Username
			ang, dist, ok := r.bestView(name, h.Tick-ticks(shotViewBefore), max(h.Tick, s.tick), h.Position)
			if !ok {
				continue
			}
			item := WeaponName(s.item)
			class := WeaponClass(item)
			cone := float32(shotCone)
			if class == "shotgun" {
				cone = float32(shotgunCone)
			}
			if dist > 0 {
				cone = max32(cone, float32(math.Atan(shotMiss/float64(dist))*180/math.Pi))
			}
			if ang > cone || ang/cone >= bestScore {
				continue
			}
			bestScore = ang / cone
			best = &HitSource{Player: name, Operator: op(s.player), Kind: "gun", Item: item, ItemClass: class, By: "shot",
				Angle: round3(ang), Range: round3(dist), Delay: s.tick - h.Tick}
		}
		if best == nil {
			// gadgets: removed (exploded) around the hit, or sitting on it
			bestD := float32(math.Inf(1))
			for _, e := range gadgets {
				if e.Placed.Tick > h.Tick+ticks(0.06) {
					continue
				}
				d := length(sub(*e.Position, h.Position))
				removedNear := e.Removed != nil && e.Removed.Tick-h.Tick >= ticks(entityLagStart) && e.Removed.Tick-h.Tick <= ticks(entityLagEnd)
				sitting := (e.Removed == nil || e.Removed.Tick >= h.Tick) && d < entityNear
				if !(removedNear && d < entityReach) && !sitting {
					continue
				}
				score := d
				if !removedNear {
					score += 1
				}
				if score >= bestD {
					continue
				}
				bestD = score
				owner := e.Owner
				best = &HitSource{Player: owner, Kind: "gadget", Item: e.Type, ItemClass: "gadget", By: "entity", Range: round3(d)}
				if e.Removed != nil {
					best.Delay = e.Removed.Tick - h.Tick
				}
				if p := r.PlayerIndexByUsername(owner); p >= 0 {
					best.Operator = op(p)
				}
			}
		}
		if best == nil {
			bestScore = float32(math.Inf(1))
			for p, pl := range r.Header.Players {
				if !alive(pl.Username, h.Tick) {
					continue
				}
				v, ok := r.viewAt(pl.Username, h.Tick)
				if !ok || h.Tick-v.tick > ticks(meleeViewAge) {
					continue
				}
				ang, dist := v.viewAngle(h.Position)
				if dist > meleeReach || ang > meleeCone {
					continue
				}
				score := dist/meleeReach + ang/meleeCone
				if score >= bestScore {
					continue
				}
				bestScore = score
				best = &HitSource{Player: pl.Username, Operator: op(p), Kind: "unknown", By: "near",
					Angle: round3(ang), Range: round3(dist)}
			}
		}
		h.Source = best
	}
}

// tickRateAround gives the ticks per second around a tick, from the players' samples in the two seconds to either side: a
// recording's rate can change several times within a round. `whole` where there are too few.
func (r *Reader) tickRateAround(whole float64) func(int) float64 {
	at := make(map[int]float64)
	for _, m := range r.Movement {
		for _, s := range m.Samples {
			at[s.Tick] = s.Time
		}
	}
	list := make([]int, 0, len(at))
	for t := range at {
		list = append(list, t)
	}
	sort.Ints(list)
	return func(tick int) float64 {
		k := sort.SearchInts(list, tick)
		if k >= len(list) {
			k = len(list) - 1
		}
		if k < 0 {
			return whole
		}
		lo, hi, mid := k, k, at[list[k]]
		for lo > 0 && mid-at[list[lo-1]] <= 2 {
			lo--
		}
		for hi < len(list)-1 && at[list[hi+1]]-mid <= 2 {
			hi++
		}
		if dt := at[list[hi]] - at[list[lo]]; dt > 0.5 {
			return float64(list[hi]-list[lo]) / dt
		}
		return whole
	}
}

// tickRate is ticks per second of round time, from the destruction hits' times (default 32).
func (r *Reader) tickRate() float64 {
	// A player's track is there in every round and spans most of it; hits may be few or none.
	best := 10.0
	rate := 0.0
	for _, m := range r.Movement {
		if n := len(m.Samples); n > 1 {
			a, b := m.Samples[0], m.Samples[n-1]
			if d := b.Time - a.Time; d > best && b.Tick > a.Tick {
				best, rate = d, float64(b.Tick-a.Tick)/d
			}
		}
	}
	if rate > 0 {
		return rate
	}
	h := r.DestructionHits
	if len(h) >= 2 {
		a, b := h[0], h[len(h)-1]
		if b.Time-a.Time > 10 && b.Tick > a.Tick {
			return float64(b.Tick-a.Tick) / (b.Time - a.Time)
		}
	}
	return 32
}
