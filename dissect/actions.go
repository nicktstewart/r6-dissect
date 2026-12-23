package dissect

import (
	"encoding/binary"
	"os"
	"sort"
	"strconv"
)

// The character's animation table (posture.go: animBlob) also says what the player does with an item:
// the item in hand (a gadget, the operator's ability, the drone, the reinforcement or the defuser), what
// kind of use it is (throw, deploy, drone launch, ability), how far the use has gone (taking it out,
// holding, released, placing, putting it away), an item being picked up, and whether the player is
// looking through a drone or a camera. Offsets below count from the schema hash, as in animSchemas.
//
// The field positions and the item names are from SorrowXXX/r6-rec-reverse (MIT, format/player_actions.go,
// DecodeY11S3PlayerActions; format/player_actions_y11s4.go, DecodeY11S4PlayerActions; format/items.go,
// ItemNames; data/HYPOTHESES.md H-420 to H-437 and H-447, H-448), reimplemented here. That code counts
// offsets from the end of the hash; the ones here are 4 more. See docs/format/actions.md.
type actionLayout struct {
	category int // u32 kind of use: actionKinds
	step     int // u32 how far the use has gone: actionSteps
	item     int // u32 item id (itemNames), 0 when no item is handled
	pickup   int // u32 item id of an object being picked up
	observe  int // u32 2 while looking through a drone or a camera, 1 raising the phone, 3 lowering it
	hands    int // u32 2 while reloading, 11 with something other than a firearm in hand
	reload   int // u32 reload kind, 0 when not reloading
}

var actionLayouts = map[uint32]actionLayout{
	0x2405010A: {category: 68, step: 72, item: 76, pickup: 100, observe: 108, hands: 116, reload: 652}, // Y11S3
	0x1DA01F18: {category: 76, step: 88, item: 72, pickup: 68, observe: 104, hands: 116, reload: 656},  // Y11S4
}

// actionState is the item fields of one animation table.
type actionState struct {
	category, step, item, pickup, observe, hands, reload uint32
}

// readActionState reads the item fields of the table at h (the schema hash). ok is false for a schema
// without a known layout.
func readActionState(b []byte, h int, sc animSchema) (actionState, bool) {
	l, ok := actionLayouts[sc.hash]
	if !ok || h+int(sc.len1) > len(b) {
		return actionState{}, false
	}
	u := func(off int) uint32 { return binary.LittleEndian.Uint32(b[h+off:]) }
	return actionState{
		category: u(l.category), step: u(l.step), item: u(l.item), pickup: u(l.pickup),
		observe: u(l.observe), hands: u(l.hands), reload: u(l.reload),
	}, true
}

// Item ids with a role of their own (H-420, H-423, H-427).
const (
	itemReinforcement uint32 = 207
	itemDefuser       uint32 = 213
)

// actionKinds names the kind-of-use values (H-422, H-447). 11 is an operator ability used from the hand
// (Doc's E-HEAL Monitor, Lion's EE-ONE-D, IQ's detector, Dokkaebi's payload, Blackbeard's shield). 9 is
// used by Blitz, Finka, Oryx, Glaz, Fuze and Blackbeard, 10 by Sledge's hammer; both are left as numbers.
var actionKinds = map[uint32]string{1: "throw", 7: "drone", 8: "deploy", 11: "ability"}

// actionSteps names the step values (H-422). 3 is validated for throws and drone launches; the others
// are probable.
var actionSteps = map[uint32]string{1: "take_out", 2: "hold", 3: "release", 12: "placing", 13: "put_away"}

// reloadSteps names the reload kind values (H-424; empty and shell_end are probable names).
var reloadSteps = map[uint32]string{1: "empty", 2: "partial", 3: "shell", 5: "shell_end"}

const (
	stepRelease = 3
	observeView = 2 // looking through a drone or a camera
)

// ItemInfo names an item id: the gadget or ability, and the operator when only one operator carries it.
type ItemInfo struct {
	Name     string
	Operator string
}

// itemNames names the item ids (r6-rec-reverse H-448, probable; the ids are shared by Y11S3 and Y11S4).
// Operator-only ids were each used by one operator; shared grenades are named by the effect that follows
// the throw, shared deployables by their HUD icon and the side that uses them. Names follow the loadout
// names (weapons_generated.go) where the game has renamed a gadget; each id below was checked against the
// loadouts of the players who use it.
var itemNames = map[uint32]ItemInfo{
	100: {"Frag Grenade", ""},
	101: {"Stun Grenade", ""},
	102: {"Smoke Grenade", ""},
	104: {"Nitro Cell", ""},
	112: {"Black Eye", "Valkyrie"},
	115: {"Grzmot Mine", "Ela"},
	116: {"Impact Grenade", ""},
	121: {"Gu Mine", "Lesion"},
	122: {"EE-ONE-D", "Lion"},
	128: {"Proximity Alarm", ""},
	129: {"Rtila Electroclaw", "Kaid"},
	132: {"Mag-NET", "Wamai"},
	200: {"Breach Charge", ""},
	201: {"Deployable Shield", ""},
	203: {"Signal Disruptor", "Mute"},
	204: {"Claymore", ""},
	205: {"Exothermic Charge", "Thermite"},
	206: {"Barbed Wire", ""},
	207: {"Reinforcement", ""},
	209: {"Shock Wire", "Bandit"},
	211: {"Entry Denial Device", "Kapkan"},
	212: {"Active Defense System", "Jager"},
	213: {"Defuser", ""},
	215: {"Welcome Mat", "Frost"},
	219: {"Black Mirror", "Mira"},
	226: {"Bulletproof Camera", ""},
	230: {"Volcan Canister", "Goyo"},
	231: {"Observation Blocker", ""},
	300: {"Drone", ""},
	301: {"Shock Drone", "Twitch"},
	502: {"Rifle-mounted gadget", ""},     // Nomad's Airjab Launcher, Buck's Skeleton Key, Kali's LV Explosive Lance
	504: {"G52-Tactical Shield", "Blitz"}, // the reference's "Flash Shield"
	506: {"Electronics Detector", "IQ"},
	520: {"Jegeo Payload", "Dokkaebi"}, // the reference's "Logic Bomb"
	526: {"Glance Smart Glasses", "Warden"},
	533: {"Banshee", "Melusi"},
	535: {"S.E.L.M.A. Aqua Breacher", "Ace"},
	541: {"Kona Station", "Thunderbird"},
	543: {"Talon-8 Clear Shield", "Osa"},
	544: {"Razorbloom Shell", "Thorn"},
	545: {"Kiba Barrier", "Azami"},
	554: {"R.O.U. Projector System", "Sens"},
	562: {"BU-GI Auto Breacher", "Ram"},
	565: {"DeathMARK Tracker", "Deimos"},
	568: {"V10 Pantheon Shells", "Skopos"},
	569: {"H.U.L.L. Adaptable Shield", "Blackbeard"},
	573: {"E-HEAL Monitor", "Doc"}, // the reference's "Stim Pistol"
	576: {"T.R.I.P. Connector", "Denari"},
	578: {"Soliton Radar MK III", "Solid Snake"},

	// Named by this parser on 167 Y11S4 rounds (probable): every use of each id is by a player whose
	// loadout (readLoadouts) holds the named gadget, and the operator-only ids by one operator. 123 and
	// 223 share one HUD icon in the reference's ItemIcons: Ying's Candela thrown and stuck to a surface.
	106: {"Remote Gas Grenade", "Smoke"},
	109: {"Cluster Charge", "Fuze"},
	123: {"Candela", "Ying"}, // thrown
	127: {"Prisma", "Alibi"},
	131: {"Trax Stingers", "Gridlock"},
	133: {"Impact EMP Grenade", ""},
	135: {"F-NATT Dread Mine", "Fenrir"},
	202: {"Armor Pack", "Rook"},
	222: {"Evil Eye", "Maestro"},
	223: {"Candela", "Ying"}, // placed
	228: {"Surya Gate", "Aruni"},
	229: {"Hard Breach Charge", ""},
	302: {"Yokai", "Echo"},
	303: {"RCE-Ratero Charge", "Flores"},
	304: {"Kludge Drone", "Brava"},
	400: {"Breaching Hammer", "Sledge"},
	501: {"Cardiac Sensor", "Pulse"},
	503: {"Flip Sight", "Glaz"},
	505: {"Le Roc Shield", "Montagne"},
	514: {"Eyenox Model III", "Jackal"},
	517: {"Adrenal Surge", "Finka"},
	522: {"CCE Shield MK2", "Clash"},
	524: {"Pest Launcher", "Mozzie"}, // seen only as a pickup
	525: {"HEL Presence Reduction", "Nokk"},
	531: {"Remah Dash", "Oryx"},
	532: {"Gemini Replicator", "Iana"},
	555: {"SPEC-IO Electro-Sensor", "Solis"},
	563: {"Zoto Canister", "Tubarao"},
}

// ItemName returns the name of an item id, or "" when it has none.
func ItemName(id int) string { return itemNames[uint32(id)].Name }

// PlayerAction is one use of an item, an item being picked up, or a stretch of looking through a drone
// or a camera or watching another player.
//
// Action is "throw", "deploy", "drone" (taking out or launching a drone), "ability", "reinforce" (a
// deploy of the reinforcement), "plant" (a deploy of the defuser), "equip" (an item in hand with no kind
// of use), "pickup", "reload", "observe" (looking through a drone or a camera) or "spectate" (watching
// another player, usually after death); a kind-of-use value without a name is given as its number. ItemID and Item name the item handled (pickup: picked up).
// Steps lists how far the use went, with when each step began; Released is the first "release" step.
// End is absent when the action is still going on at the end of the player's readings.
type PlayerAction struct {
	Username  string       `json:"username"`
	TeamIndex int          `json:"teamIndex"`
	Action    string       `json:"action"`
	ItemID    int          `json:"itemId,omitempty"`
	Item      string       `json:"item,omitempty"`
	Start     EntityTime   `json:"start"`
	End       *EntityTime  `json:"end,omitempty"`
	Steps     []ActionStep `json:"steps,omitempty"`
	Released  *EntityTime  `json:"released,omitempty"`
	Source    string       `json:"source,omitempty"` // observe and spectate: "hud" or "body" (actionSource*)
	Life      int          `json:"life,omitempty"`   // the life (PlayerMovement.Lives), Team Deathmatch only
}

// ActionStep is one step of an item use: Step is an actionSteps name, or the value as a number.
type ActionStep struct {
	Step string  `json:"step"`
	Tick int     `json:"tick"`
	Time float64 `json:"time"`
}

const (
	actionSourceHUD  = "hud"  // the player's observation view model (readObservation)
	actionSourceBody = "body" // the animation table's observation field
)

type actionAt struct {
	tick   int
	s      actionState
	entity uint64
}

// actionReading is one table reading kept for the action list, with the player's life (Team Deathmatch).
type actionReading struct {
	tick int
	s    actionState
	life int
}

// keptActionReadings drops a track's readings whose tick exceeds a later one's (the opening snapshot's
// wrong ticks) and those after the death of their life, as attachPostures does. ends maps each kept life
// to its death tick (0: none).
func keptActionReadings(track *PlayerMovement, list []actionAt, keepAfterDeath bool) (out []actionReading, ends map[int]int) {
	ends = make(map[int]int)
	keep := make([]bool, len(list))
	least := int(^uint(0) >> 1)
	for k := len(list) - 1; k >= 0; k-- {
		keep[k] = list[k].tick <= least
		least = min(least, list[k].tick)
	}
	for k, x := range list {
		if !keep[k] {
			continue
		}
		life, death := 0, track.DeathTick
		if track.Lives != nil {
			life, death = -1, 0
			for _, l := range track.Lives {
				if l.Entity == x.entity {
					life, death = l.Life, l.DeathTick
				}
			}
			if life < 0 {
				continue
			}
		}
		ends[life] = death
		if !keepAfterDeath && death > 0 && x.tick > death {
			continue
		}
		out = append(out, actionReading{x.tick, x.s, life})
	}
	return out, ends
}

// actionName is the Action of an item use.
func actionName(s actionState) string {
	switch {
	case s.category == 8 && s.item == itemReinforcement:
		return "reinforce"
	case s.category == 8 && s.item == itemDefuser:
		return "plant"
	}
	if n, ok := actionKinds[s.category]; ok {
		return n
	}
	if s.category == 0 {
		return "equip"
	}
	return strconv.Itoa(int(s.category))
}

func stepName(v uint32) string {
	if n, ok := actionSteps[v]; ok {
		return n
	}
	return strconv.Itoa(int(v))
}

// buildActions turns one player's readings into actions: item uses (a change of kind or item starts a
// new one), pickups and stretches of looking through a drone or a camera. An action still open at the
// death of its life ends there; one still open at the end of the readings has no End.
func buildActions(username string, team int, list []actionReading, ends map[int]int, clock roundClock) []PlayerAction {
	var out []PlayerAction
	type open struct {
		k    int // index in out, −1 when closed
		key  [2]uint32
		step uint32
	}
	use, pick, view, load := open{k: -1}, open{k: -1}, open{k: -1}, open{k: -1}
	life := 0
	closeAt := func(o *open, tick int) {
		if o.k >= 0 {
			t := clock.time(tick)
			out[o.k].End = &t
			o.k = -1
		}
	}
	start := func(action string, item uint32, tick int) int {
		a := PlayerAction{Username: username, TeamIndex: team, Action: action, Start: clock.time(tick), Life: life}
		if item != 0 {
			a.ItemID, a.Item = int(item), itemNames[item].Name
		}
		out = append(out, a)
		return len(out) - 1
	}
	for k, x := range list {
		if k > 0 && x.life != life {
			// A new life: whatever was open ended with the previous one.
			end := ends[life]
			if end == 0 {
				end = list[k-1].tick
			}
			closeAt(&use, end)
			closeAt(&pick, end)
			closeAt(&view, end)
			closeAt(&load, end)
		}
		life = x.life
		s := x.s
		// Item use.
		// One use is one item id; the kind of use is often cleared a few blocks before the item id, and
		// set a few blocks after it.
		key := [2]uint32{s.item, 0}
		if s.item == 0 {
			key[1] = s.category
		}
		if use.k >= 0 && key != use.key {
			closeAt(&use, x.tick)
		}
		if use.k < 0 && (s.category != 0 || s.item != 0) {
			use = open{k: start(actionName(s), s.item, x.tick), key: key}
		}
		if use.k >= 0 && s.category != 0 && out[use.k].Action == "equip" {
			out[use.k].Action = actionName(s)
		}
		if use.k >= 0 && s.step != 0 && s.step != use.step {
			a := &out[use.k]
			t := clock.time(x.tick)
			a.Steps = append(a.Steps, ActionStep{Step: stepName(s.step), Tick: x.tick, Time: t.Time})
			if s.step == stepRelease && a.Released == nil {
				a.Released = &t
			}
		}
		if use.k >= 0 {
			use.step = s.step
		}
		// Pickup.
		if pick.k >= 0 && s.pickup != pick.key[1] {
			closeAt(&pick, x.tick)
		}
		if pick.k < 0 && s.pickup != 0 {
			pick = open{k: start("pickup", s.pickup, x.tick), key: [2]uint32{0, s.pickup}}
		}
		// Looking through a drone or a camera.
		if view.k >= 0 && s.observe != observeView {
			closeAt(&view, x.tick)
		}
		if view.k < 0 && s.observe == observeView {
			view = open{k: start("observe", 0, x.tick)}
			out[view.k].Source = actionSourceBody
		}
		// Reloading.
		if load.k >= 0 && s.reload == 0 {
			closeAt(&load, x.tick)
		}
		if load.k < 0 && s.reload != 0 {
			load = open{k: start("reload", 0, x.tick)}
		}
		if load.k >= 0 && s.reload != load.step {
			name, ok := reloadSteps[s.reload]
			if !ok {
				name = strconv.Itoa(int(s.reload))
			}
			out[load.k].Steps = append(out[load.k].Steps, ActionStep{Step: name, Tick: x.tick, Time: clock.time(x.tick).Time})
			load.step = s.reload
		}
	}
	if n := len(list); n > 0 {
		if end := ends[life]; end > 0 {
			closeAt(&use, end)
			closeAt(&pick, end)
			closeAt(&view, end)
			closeAt(&load, end)
		}
	}
	return out
}

// readActions fills Actions from the table readings of each track (keyed as postures are) and the HUD.
func (r *Reader) readActions(tracks map[uint64]*PlayerMovement, readings map[uint64][]actionAt, clock roundClock) {
	keepAfterDeath := os.Getenv("R6_KEEP_AFTER_DEATH") == "1"
	r.Actions = r.Actions[:0]
	for key, track := range tracks {
		list, ends := keptActionReadings(track, readings[key], keepAfterDeath)
		r.Actions = append(r.Actions, buildActions(track.Username, track.TeamIndex, list, ends, clock)...)
	}
	r.Actions = append(r.Actions, r.readObservation(clock)...)
	sort.SliceStable(r.Actions, func(i, j int) bool {
		a, b := r.Actions[i], r.Actions[j]
		if a.Start.Tick != b.Start.Tick {
			return a.Start.Tick < b.Start.Tick
		}
		if a.Username != b.Username {
			return a.Username < b.Username
		}
		return a.Action < b.Action
	})
}

// Each player object links to the player's observation view model, which the HUD channel updates:
//
//	1B [u64 player object] FB 2C E4 69 [u64 view model] [u32]     ObservationalToolsVM
//	op 22/23 B5 9A 8F CF 01 [u8]   IsObservingObservationalTool: 1 while looking through a drone or camera
//	op 22/23 49 D8 60 4F 01 [u8]   IsObservingPlayer: 1 while watching another player
//
// The names and the view model are from SorrowXXX/r6-rec-reverse (MIT, data/HYPOTHESES.md H-450,
// format/catalogs.go); the link to the player object is this parser's.
var observationToolsLink = []byte{0xFB, 0x2C, 0xE4, 0x69}

const (
	hudIsObservingTool   uint32 = 0xCF8F9AB5
	hudIsObservingPlayer uint32 = 0x4F60D849
)

// observationOwners maps each observation view model to the username of its player object.
func observationOwners(b []byte) map[uint64]string {
	names := playerObjectNames(b)
	out := make(map[uint64]string)
	for i := indexFrom(b, observationToolsLink, 9); i >= 0; i = indexFrom(b, observationToolsLink, i+1) {
		if b[i-9] != 0x1B || i+12 > len(b) {
			continue
		}
		name, ok := names[binary.LittleEndian.Uint64(b[i-8:])]
		vm := binary.LittleEndian.Uint64(b[i+4:])
		if ok && isEntity(vm) {
			if _, seen := out[vm]; !seen {
				out[vm] = name
			}
		}
	}
	return out
}

// hudOps decodes every entry of the HUD channel, in tick order.
func (r *Reader) hudOps() []hudOp {
	var ops []hudOp
	for _, e := range r.channel(HUDChannel) {
		ops = decodeHUD(r.b, e.Off, e.Off+e.Len, e.Tick, ops)
	}
	sort.SliceStable(ops, func(i, j int) bool { return ops[i].tick < ops[j].tick })
	return ops
}

// openingObservation is what each observation view model says when the recording starts, as writes at tick 0: in the
// preparation phase the attackers are on their drones already, and only changes are sent after that. The prelude has a
// view model as [23][u64 view model] and its first property, then the others: [22][u32 hash][u8 len][value] and, for
// links, [1A][u32 hash][u64 view model][u32].
func (r *Reader) openingObservation(owners map[uint64]string) []hudOp {
	return openingObservationIn(preludeBlocks(r.b), r.b, owners)
}

func openingObservationIn(prelude []ChannelEntry, body []byte, owners map[uint64]string) []hudOp {
	const reach = 400 // bytes: the properties read here are the view model's first ones
	flags := map[uint32][]byte{}
	for _, h := range []uint32{hudIsObservingTool, hudIsObservingPlayer} {
		flags[h] = append(binary.LittleEndian.AppendUint32([]byte{0x22}, h), 1)
	}
	link := binary.LittleEndian.AppendUint32([]byte{0x1A}, hudObservedTool)
	var out []hudOp
	for _, e := range prelude {
		b := body[e.Off : e.Off+e.Len]
		for i := 0; i+9 <= len(b); i++ {
			if b[i] != 0x23 {
				continue
			}
			vm := binary.LittleEndian.Uint64(b[i+1:])
			if _, ok := owners[vm]; !ok {
				continue
			}
			w := b[i+9 : min(len(b), i+9+reach)]
			// up to the next view model
			for k := 0; k+9 <= len(w); k++ {
				if w[k] == 0x23 && isEntity(binary.LittleEndian.Uint64(w[k+1:])) {
					w = w[:k]
					break
				}
			}
			for h, pattern := range flags {
				if k := indexFrom(w, pattern, 0); k >= 0 && k+7 <= len(w) {
					out = append(out, hudOp{obj: vm, code: 0x22, hash: h, value: w[k+6 : k+7]})
				}
			}
			if k := indexFrom(w, link, 0); k >= 0 && k+13 <= len(w) {
				if ref := binary.LittleEndian.Uint64(w[k+5:]); ref != 0 {
					out = append(out, hudOp{obj: vm, code: 0x1A, hash: hudObservedTool, ref: ref})
				}
			}
		}
	}
	return out
}

// readObservation lists the stretches each player's observation view model reports looking through a
// drone or a camera ("observe") or watching another player ("spectate"). Dead players are included.
func (r *Reader) readObservation(clock roundClock) []PlayerAction {
	owners := observationOwners(r.b)
	if len(owners) == 0 {
		return nil
	}
	return r.observationActions(append(r.openingObservation(owners), r.hudOps()...), owners, clock)
}

// observationActions turns the observation flags in ops (tick order) into actions; owners maps each
// observation view model to its player's username.
func (r *Reader) observationActions(ops []hudOp, owners map[uint64]string, clock roundClock) []PlayerAction {
	type key struct {
		vm   uint64
		hash uint32
	}
	open := make(map[key]int) // index in out while the flag is set
	var out []PlayerAction
	for _, op := range ops {
		if op.hash != hudIsObservingTool && op.hash != hudIsObservingPlayer {
			continue
		}
		name, ok := owners[op.obj]
		if !ok || len(op.value) != 1 || (op.code != 0x22 && op.code != 0x23) {
			continue
		}
		k := key{op.obj, op.hash}
		i, isOpen := open[k]
		switch {
		case op.value[0] != 0 && !isOpen:
			action := "observe"
			if op.hash == hudIsObservingPlayer {
				action = "spectate"
			}
			team := -1
			if p := r.PlayerIndexByUsername(name); p >= 0 {
				team = r.Header.Players[p].TeamIndex
			}
			open[k] = len(out)
			out = append(out, PlayerAction{Username: name, TeamIndex: team, Action: action, Start: clock.time(op.tick), Source: actionSourceHUD})
		case op.value[0] == 0 && isOpen:
			t := clock.time(op.tick)
			out[i].End = &t
			delete(open, k)
		}
	}
	return out
}

// Two booleans of the loadout slot view models (HUD channel, on the slot object of readLoadouts), named in
// SorrowXXX/r6-rec-reverse (MIT, data/HYPOTHESES.md H-450):
const (
	hudUseAsEquippedWeapon         uint32 = 0x82175732 // the gadget is held in the weapon slot (the shields)
	hudHasOperatorGadgetAttachment uint32 = 0x29BDD412 // the weapon carries the operator's gadget (Nomad's, Buck's, Kali's, Glaz's guns)
)

// readLoadoutFlags sets HeldAsWeapon and GadgetAttachment on the loadout items whose slot object has the
// flag set to 1 (the last value written for the slot's item).
func (r *Reader) readLoadoutFlags() {
	if len(r.slotObjects) == 0 {
		return
	}
	r.applyLoadoutFlags(r.hudOps())
}

// applyLoadoutFlags sets the loadout flags from the HUD operations ops (tick order).
func (r *Reader) applyLoadoutFlags(ops []hudOp) {
	type flag struct {
		obj  uint64
		hash uint32
	}
	set := make(map[flag]bool)
	for _, op := range ops {
		if (op.hash == hudUseAsEquippedWeapon || op.hash == hudHasOperatorGadgetAttachment) && len(op.value) == 1 &&
			(op.code == 0x22 || op.code == 0x23) {
			if _, ok := r.slotObjects[op.obj]; ok {
				set[flag{op.obj, op.hash}] = op.value[0] != 0
			}
		}
	}
	for f, on := range set {
		if !on {
			continue
		}
		s := r.slotObjects[f.obj]
		p := r.PlayerIndexByUsername(s.owner)
		if p < 0 || r.Header.Players[p].Loadout == nil {
			continue
		}
		item := r.Header.Players[p].Loadout.item(s.slot)
		if item == nil || item.Hash != hashHex(s.item) {
			continue
		}
		if f.hash == hudUseAsEquippedWeapon {
			item.HeldAsWeapon = true
		} else {
			item.GadgetAttachment = true
		}
	}
}
