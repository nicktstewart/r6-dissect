package dissect

// Spawn asset hashes named by correlating them with the operators in 104 local Y11S3 rounds: an asset is
// an operator's when that operator was in every round it appeared in (3+ rounds) and it was placed next
// to them. research/generate/name_assets.py regenerates the evidence; every entry here also matched the operator
// of the players who placed it over 3,147 pro rounds. assets_generated.go attributes the rest by placer.
// Drone kind 154 assets vary by skin.

type assetInfo struct {
	name     string
	operator string
}

var operatorAssets = map[uint32]assetInfo{
	0x17D2F8F3: {"Shock Wire", "Bandit"},
	0x802D1E3A: {"Signal Disruptor", "Mute"},
	0x80BC9622: {"Entry Denial Device", "Kapkan"},
	0xA4F06DF2: {"Barbed Wire", "Thorn"},      // Thorn's wire: one per Barbed Wire deploy (docs/format/actions.md)
	0x192E34C1: {"Razorbloom Shell", "Thorn"}, // one per shell throw
	0x668B10BB: {"Kiba Barrier", "Azami"},
	0xEC57FCA8: {"Kiba Barrier kunai", "Azami"},
	0x3C4F01B6: {"Banshee", "Melusi"},
	0x206C5FDC: {"Armor Panel", "Castle"},
	0x206C5FDF: {"Armor Panel", "Castle"},
	0x206C5FE2: {"Armor Panel", "Castle"},
	0x206C5FE5: {"Armor Panel", "Castle"},
	0x802D20B9: {"Exothermic Charge", "Thermite"},
	0x802D1AAB: {"Welcome Mat", "Frost"},
	0x74FC72B3: {"Volcán Canister", "Goyo"},
	0x802D1C4F: {"Active Defense System", "Jager"},
	0xC519D19E: {"Jager gadget", "Jager"},
	0x802D1719: {"Mag-NET", "Wamai"},
	0x2B6EFE33: {"Gu Mine", "Lesion"},
	0x668B0FC3: {"Gu Mine", "Lesion"},
	0x2B6F1306: {"Prisma", "Alibi"},
	0x2B6F2027: {"Prisma", "Alibi"},
	0x0C11C6AB: {"Evil Eye", "Maestro"},
	0x802D1D5C: {"Evil Eye", "Maestro"},
	0x802D213D: {"Black Eye", "Valkyrie"},
	0x802D1A46: {"Grzmot Mine", "Ela"},
	0xA0D3BC7D: {"Ela gadget", "Ela"},
	0x802D1C97: {"Rtila Electroclaw", "Kaid"},
	0x0C40BA39: {"Kaid gadget", "Kaid"},
	0xBFAA483F: {"T-Bar", "Denari"},
	0xBFAA47FD: {"Denari gadget", "Denari"},
	0x38C98220: {"Pest", "Mozzie"},
	0x38C96BB1: {"X-KAIROS pellet", "Hibana"},
	0x802D1AE8: {"Cluster Charge", "Fuze"},
	0x0377EAA5: {"Cluster Charge bomblet", "Fuze"},
	0x97532D75: {"KS79 Lifeline grenade", "Zofia"},
	0x38C8BCAF: {"Breaching Round", "Ash"},
	0x78FF54C0: {"EMP Grenade", "Thatcher"},
	0x4220A13A: {"S.E.L.M.A.", "Ace"},
	0x6B9CE245: {"Ace gadget", "Ace"},
	0x684BE3F9: {"Dokkaebi gadget", "Dokkaebi"},
	0x2A0CC9B9: {"Kóna Station", "Thunderbird"},
	0xA42DDF84: {"F-NATT Dread Mine", "Fenrir"},
	0x7E412A05: {"Surya Gate", "Aruni"},
	0xBDCE5F3C: {"Surya Gate", "Aruni"},
	0x9F2F26F0: {"BU-GI Auto Breacher", "Ram"},
	0x9F2FB152: {"Ram gadget", "Ram"},
	0xDC2F215A: {"Talon-8 Shield", "Osa"},
	0x802D1FFA: {"Remote Gas Grenade", "Smoke"},
	0x285AFA98: {"Smoke gadget", "Smoke"},
	0xBAEE9BC1: {"Wamai gadget", "Wamai"},
	0x5B61C856: {deathMarker, "SolidSnake"},
	0xF98524CE: {"SolidSnake gadget", "SolidSnake"},
	0xCA74F230: {"Deimos gadget", "Deimos"},
	0x5B092B1D: {"Blackbeard gadget", "Blackbeard"},
	0xF059B412: {"Blackbeard gadget", "Blackbeard"},
	0x3DE4CFC9: {"Ace gadget", "Ace"},
	0x54962046: {"Lion gadget", "Lion"},
	0x802D1B2C: {"Glaz gadget", "Glaz"},
	0x802D1DE8: {"Montagne gadget", "Montagne"},
	0x802D1DE5: {"Montagne gadget", "Montagne"},
	0x802D1E74: {"Airjab", "Nomad"},
	0x802D20BC: {"Thermite gadget", "Thermite"},
	0x38C9928C: {"Zero gadget", "Zero"},
	0xC42A301D: {"Zofia gadget", "Zofia"},
	0x802D1CFA: {"Lesion gadget", "Lesion"},
	0x802D1AAD: {"Frost gadget", "Frost"},
	0x3FBE5216: {"Vigil gadget", "Vigil"},
	0x802D21B4: {"Warden gadget", "Warden"},
	0xE87D47A5: {"Kapkan gadget", "Kapkan"},
	0xD06C8DF6: {"Kapkan gadget", "Kapkan"},
	0x802D1C50: {"Jager gadget", "Jager"},
	0x802D1903: {"Castle gadget", "Castle"},
	0x0C40BB20: {"Doc gadget", "Doc"},
	// Y11S4: four objects (kind 122) created at the start of prep by the defenders' spawn, only in the round
	// with Doc, one per teammate: the Healing Patches of his E-HEAL Monitor (one local round so far).
	0xD76AE941: {"Healing Patch", "Doc"},
	0xBDCE53D1: {"Aruni gadget", "Aruni"},
	0x802D1BDB: {"IQ gadget", "IQ"},
	0x802D1B7C: {"Trax Stingers", "Gridlock"},
	0xE97A116D: {"Nomad gadget", "Nomad"},
	0x802D170A: {"Kali gadget", "Kali"},
	0xE978FB6C: {"Buck gadget", "Buck"},
	0xC519D219: {"Alibi gadget", "Alibi"},
	0x363A2832: {"Solis gadget", "Solis"},
	0x048D31C6: {"Zoto Canister", "Tubarao"},
	// Effects (clouds, fire, spikes): in the pro corpus (tmp/pro.jsonl.gz) each asset appears only
	// in rounds with that operator, and over 433 pro rounds every effect starting bit-exactly at a
	// gadget's position (ownerSource) was that operator's (Lion, Skopos and Buck: association only).
	0x3DD052F0: {"F-NATT Dread Mine gas", "Fenrir"},
	0x50FB7BA8: {"Trax Stinger spike", "Gridlock"},
	0xE0382770: {"Sens effect", "Sens"},
	0xA6BEE65B: {"Kawan Hive swarm", "Grim"},
	0x0FF3F201: {"Volcán fire", "Goyo"},
	0x3D84699E: {"Shumikha fire", "Tachanka"},
	0xCB4038CF: {"Mira effect", "Mira"},
	0x160A8450: {"Remote Gas Grenade cloud", "Smoke"},
	0x3D8472E8: {"Capitao effect", "Capitao"},
	0x3DE66209: {"Dokkaebi effect", "Dokkaebi"},
	0x4ADB4F87: {"Rauora effect", "Rauora"},
	0x8DB0C343: {"Rauora effect", "Rauora"},
	0xE7D38DF9: {"Lion effect", "Lion"},
	0x4AE7772E: {"Skopos effect", "Skopos"},
	0x1DE0BEB4: {"Buck effect", "Buck"},
}

const (
	assetDefuser = 0x9933C177
	// assetGasPipe is a map gas pipe bursting (kill-feed weapon 1050EF458E, "Gas Pipe"): a pool of five
	// created in the opening snapshot, each placed at one of a few fixed spots per map 6–11 ticks after
	// weapon hits there and removed about 100–400 ticks later; gas-pipe kills fall within ±50 ticks and
	// 1.4–4 m of one.
	assetGasPipe = 0xF8AE4EE0
	gasPipe      = "gas pipe"
	// weaponGasPipe is the kill-feed weapon hash of a gas pipe's explosion or fire.
	weaponGasPipe = "1050EF458E"
	// deathMarker appears where each player dies, but only in rounds with Solid Snake.
	deathMarker = "death marker"
)

// carriedKinds are weapons, attachments and held launchers that follow a player; they are not
// placements and are left out of the entity list.
var carriedKinds = map[int]bool{94: true, 98: true, 262: true, 266: true}

// carriedAssets are carried items whose spawn kind is used by nothing else seen yet, so they are matched
// by asset rather than by kind.
var carriedAssets = map[uint32]bool{
	0xC17C147F: true, // Y11S4 MBZ-19 (kind 102), held by Jäger, Warden and Thunderbird
}

func isCarried(s spawnRecord) bool { return carriedKinds[s.kind] || carriedAssets[s.asset] }

// classify names an entity from its spawn record.
func classify(kind int, asset uint32) (name, operator string) {
	if a, ok := operatorAssets[asset]; ok {
		return a.name, a.operator
	}
	if kind != spawnKindDrone && kind != 162 {
		if op, ok := generatedAssets[asset]; ok {
			return op + " gadget", op
		}
	}
	switch {
	case asset == assetDefuser:
		return "defuser", ""
	case asset == assetGasPipe:
		return gasPipe, ""
	case kind == spawnKindDrone:
		return "drone", ""
	case kind == 162 && asset == 0x802D20F9:
		return "drone (action)", ""
	case kind == 250:
		return "dropped weapon", ""
	case kind == 130 && asset == 0x8C09105A:
		return "hatch cover", "" // the only kind-130 asset placed flat: a defender's hatch reinforcement (FORMAT.md "Hatch reinforcements")
	case kind == 130 && asset>>16 == 0x8C09:
		return "barricade", ""
	case kind == 130 && asset>>16 == 0x4D70:
		return "reinforcement", "" // wall; every placement seen stands upright
	case kind == 134:
		return "breach", ""
	}
	return "", ""
}
