package dissect

// The FX channel (FXChannel) is the events channel of events_channel.go: each entry is one block of
// visual effect instances. An effect is created by a 0x01 header [u64 asset][u64 entity][u32 instance]
// [u32][u64 instigator][u32] (its class is the asset's low 32 bits), placed by the 0x10 property
// 31B59556 (x, y, z) and ended by a 0x02 entry naming its instance. The end entry and the effect names
// below are from SorrowXXX/r6-rec-reverse (MIT, format/effects.go Effects, format/catalogs.go
// GadgetVFXHashes, EventVFXHashes and the standalone VFX hashes, cmd/recexport/world.go effectKinds;
// H-311, H-338, PR #5), reimplemented here; names measured by this parser (blasts.go, destruction.go)
// take precedence. See docs/format/effects.md.

// VisualEffect is one visual effect the game spawned.
type VisualEffect struct {
	Tick     int    `json:"tick"`
	End      int    `json:"end,omitempty"` // tick of the end; absent when not in the recording
	Class    string `json:"class"`
	Name     string `json:"name,omitempty"`
	Kind     string `json:"kind,omitempty"`
	Operator string `json:"operator,omitempty"` // the operator whose gadget the name belongs to
	Player   string `json:"player,omitempty"`
	Position *Vec3  `json:"position,omitempty"`
	// Points are the points of a cloud (gas, fire, a swarm) as it spreads, each with the tick it first
	// appeared (the 0x40 point lists; r6-rec-reverse effect_points).
	Points []EffectPoint `json:"points,omitempty"`
}

// EffectPoint is one point of a cloud effect.
type EffectPoint struct {
	Tick     int  `json:"tick"`
	Position Vec3 `json:"position"`
}

type fxName struct{ name, kind, operator string }

// readEffects decodes the FX channel. bodies maps character entities to header player indexes.
func (r *Reader) readEffects(bodies map[uint64]int) {
	who := r.emitterOwners(bodies)
	byID := make(map[uint32]*channelEvent)
	var events []*channelEvent
	for _, e := range r.channel(FXChannel) {
		created, ok := parseEventBlock(r.b[e.Off:e.Off+e.Len], e.Tick, byID)
		if ok {
			events = append(events, created...)
		}
	}
	for _, e := range events {
		out := VisualEffect{Tick: e.tick, End: e.end, Class: hex32(e.class), Player: who(e.entity, e.instigator)}
		if n, ok := effectName(e); ok {
			out.Name, out.Kind, out.Operator = n.name, n.kind, n.operator
		}
		if p, ok := e.vecs[propPosition]; ok && isWorldCoordinate(p[0], p[1], p[2]) {
			out.Position = &Vec3{p[0], p[1], p[2]}
		}
		out.Points = e.pointList
		r.VisualEffects = append(r.VisualEffects, out)
	}
}

// effectName names an effect: by its class, else as a destruction hit (it has a size).
func effectName(e *channelEvent) (fxName, bool) {
	if n, ok := effectNames[e.class]; ok {
		return n, true
	}
	if t, ok := hitTargets[hex32(e.class)]; ok {
		return fxName{t, "hit", ""}, true
	}
	if size, ok := e.vecs[propSize]; ok && size[0] > 0 {
		return fxName{"", "impact", ""}, true
	}
	return fxName{}, false
}

// effectNames: explosions, breaches, gadgets and other classes named by r6-rec-reverse, then the classes
// this parser named (events-channel.md, blasts.go).
var effectNames = map[uint32]fxName{}

func init() {
	upstream := map[uint32]fxName{
		// GadgetVFXHashes (deployed gadgets). 0x83C9D8AE is shared by the Grzmot Mine and the Zoto Canister.
		0x434EDA54: {"Signal Disruptor", "gadget", "Mute"},
		0x83C9D8AE: {"Grzmot Mine or Zoto Canister", "gadget", ""},
		0xEE9FF4CF: {"Gu Mine", "gadget", "Lesion"},
		0xFB260188: {"Gu Mine", "gadget", "Lesion"},
		0x2AE233F6: {"Mag-NET", "gadget", "Wamai"},
		0x97EE9EE2: {"Mag-NET", "gadget", "Wamai"},
		0xA4A1A412: {"Black Mirror", "gadget", "Mira"},
		0x38793C95: {"Entry Denial Device", "gadget", "Kapkan"},
		0xCCB38668: {"Entry Denial Device", "gadget", "Kapkan"},
		0x025A4F35: {"Surya Laser Gate", "gadget", "Aruni"},
		0x0B5268D3: {"Surya Laser Gate", "gadget", "Aruni"},
		0xF38A5AAD: {"Surya Laser Gate", "gadget", "Aruni"},
		0xA4B0B8A9: {"Prisma", "gadget", "Alibi"},
		0x5C82B4E1: {"Volcan Canister", "gadget", "Goyo"},
		0x64360A91: {"Dread Mine", "gadget", "Fenrir"},
		0x57FE2815: {"T.R.I.P. Connector", "gadget", "Denari"},
		0x0387E12C: {"Kiba Barrier", "gadget", "Azami"},
		0x65E2FF21: {"Kiba Barrier", "gadget", "Azami"},
		0x36475432: {"Rtila Electroclaw", "gadget", "Kaid"},
		0x36A2345E: {"Rtila Electroclaw", "gadget", "Kaid"},
		0xD03D021F: {"Rtila Electroclaw", "gadget", "Kaid"},
		0xA11FD9D9: {"Active Defense System", "gadget", "Jager"},
		0xA6460AF0: {"Active Defense System", "gadget", "Jager"},
		0x6E9DDD73: {"Kona Station", "gadget", "Thunderbird"},
		0xBE17FE2A: {"Pest Launcher", "gadget", "Mozzie"},
		0x2A98622D: {"Airjab Launcher", "gadget", "Nomad"},
		0x10E74FE6: {"Evil Eye", "gadget", "Maestro"},
		0x58C19058: {"Evil Eye", "gadget", "Maestro"},
		0xB32A7D53: {"Evil Eye", "gadget", "Maestro"},
		0x6ED87150: {"X-KAIROS", "gadget", "Hibana"},
		0xADEDB713: {"Kawan Hive Launcher", "gadget", "Grim"},
		0x027C9DB5: {"Zoto Canister", "gadget", "Tubarao"},
		0xFBF6127A: {"Zoto Canister", "gadget", "Tubarao"},
		0xB7C63519: {"Deployable Shield", "gadget", ""},
		0x403858ED: {"Barbed Wire", "gadget", ""},
		0x405E6F53: {"Proximity Alarm", "gadget", ""},
		0x45C90DD9: {"Proximity Alarm", "gadget", ""},
		0xA8B9D442: {"Observation Blocker", "gadget", ""},
		0x0EB26414: {"Bulletproof Camera", "gadget", ""},
		// EventVFXHashes (explosions, breaches, barricades, smoke and gas, flashes)
		0x4C0C2C86: {"Impact Grenade", "explosion", ""},
		0x2D0283DA: {"Frag Grenade", "explosion", ""},
		0x1057F817: {"Nitro Cell", "explosion", ""},
		0x54389129: {"Nitro Cell", "explosion", ""},
		0x5084B749: {"RCE-RATERO Drone", "explosion", "Flores"},
		0x11A87A99: {"KS79 LIFELINE", "explosion", "Zofia"},
		0x8F84DCB7: {"KS79 LIFELINE", "explosion", "Zofia"},
		0x08FBF45C: {"Shumikha Fire", "explosion", "Tachanka"},
		0x09CC27C9: {"Shumikha Fire", "explosion", "Tachanka"},
		0xFE31FA99: {"Explosive Breach", "breach", ""},
		0x9537CB33: {"Breaching Round", "breach", "Ash"},
		0x953749E8: {"Breaching Round", "breach", "Ash"},
		0xAFF41639: {"S.E.L.M.A. Aqua Breacher", "breach", "Ace"},
		0xAD0C11C3: {"S.E.L.M.A. Aqua Breacher", "breach", "Ace"},
		0xF23CF90B: {"S.E.L.M.A. Aqua Breacher", "breach", "Ace"},
		0x52CE0ABA: {"X-KAIROS", "breach", "Hibana"},
		0x751F0339: {"Hard Breach Charge", "breach", ""},
		0x751F45AF: {"Hard Breach Charge", "breach", ""},
		0x751F4A01: {"Hard Breach Charge", "breach", ""},
		0xA8399847: {"Tactical Breaching Hammer", "breach", "Sledge"},
		0x25AD279E: {"BU-GI Auto Breacher", "breach", "Ram"},
		0x35988592: {"BU-GI Auto Breacher", "breach", "Ram"},
		0x6B0FBE79: {"BU-GI Auto Breacher", "breach", "Ram"},
		0x734A6381: {"Structural Breach", "breach", ""},
		0x734A63AE: {"Structural Breach", "breach", ""},
		0x734A63A5: {"Structural Breach", "breach", ""},
		0x45FEE654: {"Barricade", "barricade", ""},
		0x45C2C14A: {"Barricade", "barricade", ""},
		0x3DA4185E: {"Armor Panel", "barricade", "Castle"},
		0x3DE44DE3: {"Remote Gas Grenade", "smoke", "Smoke"},
		0xB92C6E7F: {"Remote Gas Grenade", "smoke", "Smoke"},
		0x4A0CF417: {"Smoke Grenade", "smoke", ""},
		0x9163F39F: {"Stun Grenade", "flash", ""},
		0xA4CCE0F0: {"Stun Grenade", "flash", ""},
		0x9AB60393: {"Candela", "flash", "Ying"},
		0x6C0E50AC: {"Candela", "flash", "Ying"},
		// standalone hashes
		0x4D55E0E9: {"Reinforcement placed", "reinforcement", ""},
		0x077FD31A: {"Reinforcement locked", "reinforcement", ""},
		// Fixed places of the map that burst when shot (r6-rec-reverse H-1907, 80 and 93 places on 12 maps).
		0x8C5FE994: {"Fire Extinguisher", "smoke", ""},
		0xD909CD59: {"Gas Pipe", "explosion", ""},
		// recexport effectKinds (asset low 32 bits)
		0x5C924FEE: {"Kawan Hive swarm", "smoke", "Grim"},
		0x49DADF5D: {"Laser", "gadget", ""},
	}
	for class, n := range upstream {
		effectNames[class] = n
	}
	// Classes named on docs/format/events-channel.md.
	for class, n := range map[uint32]fxName{
		0x6A351732: {"weapon recoil", "weapon", ""},
		0xEBE56382: {"barricade hit", "hit", ""},
		0xD548767F: {"Breaching Hammer", "breach", "Sledge"},
		0xFE319967: {"Breaching Hammer", "breach", "Sledge"},
		0xE30131DB: {"metal debris", "debris", ""},
		0xB2168A7A: {"metal debris", "debris", ""}, // also Maverick's torch cut points
	} {
		effectNames[class] = n
	}
	// blasts.go names, measured on this parser's replays, replace the names above.
	for class, b := range blastClasses {
		n := effectNames[class]
		n.name = b.gadget
		if n.kind == "" {
			n.kind = "explosion"
			if b.destroys == "hard" {
				n.kind = "breach"
			} else if b.destroys == "none" {
				n.kind = "gadget"
			}
		}
		if op, ok := blastOperators[b.gadget]; ok {
			n.operator = op
		}
		effectNames[class] = n
	}
}
