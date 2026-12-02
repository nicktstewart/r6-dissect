package dissect

import (
	"math"
	"sort"
)

// Blasts are destruction the replay does not write as destruction hits (docs/FORMAT.md,
// "Destruction sources"): explosives, Sledge's hammer and other gadgets leave an effect event at the
// spot, [class][31B59556 position][3318D90A 3 or 4][66B0F313 team colour] (Sledge's hammer: an event of
// the carried hammer with the impact point and surface). The game rebuilds their destruction from the
// gadget; the replay gives where, when and what, not the hole. The classes are named by the operator
// present in every round where they occur and, for general gadgets, by the general gadget every owner of
// the gadget removed at the spot carries (research/destruction/destruction_blasts.py, 952 pro rounds).
//
// Destroys is from the operator and gadget guides (Ubisoft) and the wiki, not from the replay:
// "soft" breaks soft walls, floors and unreinforced hatches; "hard" also reinforced surfaces; "none"
// makes no holes (flashes, smoke, fire, EMP); "gadgets" destroys gadgets only through walls.
type Blast struct {
	Tick     int     `json:"tick"`
	Phase    string  `json:"phase"`
	Clock    float64 `json:"clock"`
	Class    string  `json:"class"`
	Gadget   string  `json:"gadget"`
	Destroys string  `json:"destroys"`
	Position Vec3    `json:"position"`
	Normal   *Vec3   `json:"normal,omitempty"`
	Player   string  `json:"player,omitempty"`   // the owner of the gadget removed there (Mag-net: of the caught projectile), the operator's player, or the hammer's holder
	Operator string  `json:"operator,omitempty"` // that player's operator
	Team     string  `json:"team,omitempty"`     // the effect colour: orange or blue
	// Surface: wall, floor, ceiling or unknown (surface.go); SurfaceBy: rotation, height, height+actor.
	// Normal above is the effect's orientation, which does not follow the surface.
	Surface   string `json:"surface"`
	SurfaceBy string `json:"surfaceBy,omitempty"`

	charge *WorldEntity // the gadget removed at the spot
}

type blastKind struct{ gadget, destroys string }

var blastClasses = map[uint32]blastKind{
	0x9163E1EC: {"Breach Charge", "soft"},
	0x71FE3FBF: {"Hard Breach Charge", "hard"},
	0x2D0283DA: {"Frag Grenade", "soft"},
	0x4C0C2C86: {"Impact Grenade", "soft"},
	0x4C0C2A68: {"Claymore", "soft"},
	0x54389129: {"Nitro Cell", "soft"},
	0x1057F817: {"Nitro Cell", "soft"},
	0xF23CF90B: {"S.E.L.M.A. Aqua Breacher", "hard"},
	0x52CE0ABA: {"X-Kairos", "hard"},
	0xB37E9D9D: {"Exothermic Charge", "hard"},
	0x3497E57E: {"Cluster Charge", "soft"},
	0x953749E8: {"Breaching Round", "soft"},
	0x2A406A06: {"LV Explosive Lance", "gadgets"},
	0x8F84DCB7: {"KS79 Lifeline", "soft"},
	0x09BEE76A: {"Mag-net System", "soft"},
	0x91F9544B: {"RCE-Ratero Charge", "soft"},
	0xD3EECB5C: {"Volcán Canister", "soft"},
	0x9163F39F: {"Stun Grenade", "none"}, // also Zofia's concussion, Nomad's Airjab, Ela's Grzmot
	0x4A0CF417: {"Smoke Grenade", "none"},
	0xFE22F693: {"Impact EMP Grenade", "none"},
	0x08FBF45C: {"Shumikha Launcher", "none"},
	0x09CC27C9: {"fire", "none"}, // Volcán and Shumikha fire
	0xFF9550EA: {"Tactical Crossbow", "none"},
	0x61BAC58A: {"Airjab Launcher", "none"},
	0x6C0E50AC: {"Candela", "none"},
	0x510F03BD: {"Candela", "none"},
}

// blastOperators are the unique gadgets among blastClasses: their operator owns the blast when no gadget
// removed at the spot names an owner.
var blastOperators = map[string]string{
	"S.E.L.M.A. Aqua Breacher": "Ace", "X-Kairos": "Hibana", "Exothermic Charge": "Thermite", "Cluster Charge": "Fuze",
	"Breaching Round": "Ash", "LV Explosive Lance": "Kali", "KS79 Lifeline": "Zofia",
	"RCE-Ratero Charge": "Flores", "Volcán Canister": "Goyo", "Shumikha Launcher": "Tachanka", "Tactical Crossbow": "Capitao",
	"Airjab Launcher": "Nomad", "Candela": "Ying",
}

// hammerImpacts are events of Sledge's carried hammer (kind 142) with the impact point.
var hammerImpacts = map[uint32]bool{0xA8399847: true, 0xD548767F: true, 0xFE319967: true}

const propTeamColour = 0x66B0F313

func (r *Reader) readBlasts(events []*channelEvent, clock roundClock, lastTick int) {
	removed := []*WorldEntity{}
	for k := range r.Entities {
		if e := &r.Entities[k]; e.Removed != nil && e.Position != nil {
			removed = append(removed, e)
		}
	}
	tps := r.tickRate()
	for _, e := range events {
		pos, ok := e.vecs[propPosition]
		if !ok || e.tick > lastTick || !isWorldCoordinate(pos[0], pos[1], pos[2]) {
			continue
		}
		p := Vec3{pos[0], pos[1], pos[2]}
		var b Blast
		if hammerImpacts[e.class] {
			h, held := r.heldItems[e.entity]
			if !held {
				continue
			}
			b = Blast{Class: hex32(e.class), Gadget: "Breaching Hammer", Destroys: "soft"}
			if h.player >= 0 && h.player < len(r.Header.Players) {
				b.Player = r.Header.Players[h.player].Username
			}
		} else {
			kind, known := blastClasses[e.class]
			if !known {
				continue
			}
			if _, ok := e.ints[0x3318D90A]; !ok {
				continue
			}
			b = Blast{Class: hex32(e.class), Gadget: kind.gadget, Destroys: kind.destroys}
			if c, ok := e.vecs[propTeamColour]; ok {
				b.Team = "blue"
				if math.Abs(float64(c[0])-1) < 0.01 {
					b.Team = "orange"
				}
			}
			// the owner of a gadget removed there
			best := float32(1.5)
			for _, g := range removed {
				if d := length(sub(*g.Position, p)); d < best && math.Abs(float64(g.Removed.Tick-e.tick)) <= 0.5*tps && g.Owner != "" {
					best, b.Player, b.charge = d, g.Owner, g
				}
			}
		}
		if q, ok := e.vecs[propOrientation]; ok {
			n := quatZ(q)
			b.Normal = &n
		}
		if b.Player == "" {
			// a unique gadget whose operator only one player plays
			if op, ok := blastOperators[b.Gadget]; ok {
				for _, pl := range r.Header.Players {
					if pl.Operator.String() == op {
						if b.Player != "" {
							b.Player = ""
							break
						}
						b.Player = pl.Username
					}
				}
			}
		}
		b.Tick, b.Position = e.tick, p
		b.Phase, b.Clock, _ = clock.at(e.tick)
		if k := r.PlayerIndexByUsername(b.Player); k >= 0 {
			b.Operator = r.Header.Players[k].Operator.String()
		}
		r.Blasts = append(r.Blasts, b)
	}
	sort.SliceStable(r.Blasts, func(a, b int) bool { return r.Blasts[a].Tick < r.Blasts[b].Tick })
	r.blastSurfaces()
}
