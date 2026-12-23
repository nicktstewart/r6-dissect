package dissect

import (
	"encoding/binary"
	"math"
	"sort"
	"strconv"
	"strings"
)

// Weapons in hand are entities of the entity channel whose component chain (the class hash list of
// their spawn record) ends with the weapon component 0xF8017953. An update of such an entity is
//
//	[u32 archetype 0xFE857360][u8 mask][groups]
//
// with mask bit 0x80 for the transform group and bit 1<<(6−i) for the group of chain[i], in chain
// order. Carried weapons have the chain F7D56BD9 (u32 + attachment ref), 24A9CE56 (lists),
// B2133B51 (P packet: the weapon block) and F8017953 (the D group, an event log of tags). The ECS
// dispatch, the group layouts, the D-group tags and the weapon block are from SorrowXXX/r6-rec-reverse
// (MIT; H-212, H-228, H-229, H-236, H-441, H-500; format/movement.go parseTransformGroup,
// skipListsGroup, parsePacketGroup; format/entity.go DecodeBulletRaysInDGroup, DecodeWeaponAttachments;
// cmd/coverage gD266), reimplemented here. The shot events, the weapon block states of Y11S2 and
// Y11S4 and the links to players and loadout slots are this parser's. See docs/format/weapons.md.
const (
	weaponComponent  uint32 = 0xF8017953
	weaponAttachComp uint32 = 0xF7D56BD9
	listsComponent   uint32 = 0x24A9CE56
	packetComponent  uint32 = 0xB2133B51
	updateArchetype  uint32 = 0xFE857360
)

// Value sizes of the D-group tags, from Y11S3 on (wide) and before. Tags 0x02 and 0x0A carry 4 more
// entity refs when bit 0x1000 of their u16 is set, and tag 0x0A 8 more bytes when its sub-code is 8.
var (
	weaponTagSizes     = map[byte]int{0x02: 2, 0x03: 2, 0x04: 6, 0x06: 46, 0x07: 18, 0x08: 6, 0x09: 10, 0x0A: 14}
	weaponTagSizesWide = map[byte]int{0x02: 2, 0x03: 2, 0x04: 6, 0x06: 62, 0x07: 18, 0x08: 6, 0x09: 18, 0x0A: 14}
)

const (
	weaponTagTrace = 0x06 // a trace of the line of fire, written every frame while the weapon fires
	weaponTagCycle = 0x0A // a weapon cycle; sub-code 0 is a shot
)

type weaponTag struct {
	tag     byte
	v, size int // value offset and size
}

// walkWeaponTags reads a D group [u8 n] n × ([u8 tag][value]) at p. It succeeds only when every tag
// is known and the group ends exactly at end (the D group is the last group of an update).
func walkWeaponTags(b []byte, p, end int, wide bool) ([]weaponTag, bool) {
	if p >= end || end > len(b) {
		return nil, false
	}
	sizes := weaponTagSizes
	if wide {
		sizes = weaponTagSizesWide
	}
	le := binary.LittleEndian
	n := int(b[p])
	p++
	tags := make([]weaponTag, 0, n)
	for i := 0; i < n; i++ {
		if p >= end {
			return nil, false
		}
		tag := b[p]
		sz, ok := sizes[tag]
		if !ok {
			return nil, false
		}
		v := p + 1
		if (tag == 0x02 || tag == weaponTagCycle) && v+2 <= end && le.Uint16(b[v:])&0x1000 != 0 {
			sz += 32
		}
		if tag == weaponTagCycle && v+sz-12+4 <= end && le.Uint32(b[v+sz-12:]) == 8 {
			sz += 8
		}
		if v+sz > end {
			return nil, false
		}
		tags = append(tags, weaponTag{tag, v, sz})
		p = v + sz
	}
	return tags, p == end
}

// weaponTrace is one tag 0x06 value: [u16][f32 origin x, y, z][f32 1][f32 unit direction][f32 0]
// [f32 range][f32 distance to the impact][u32]..., 46 bytes, 62 from Y11S3.
type weaponTrace struct {
	origin, dir Vec3
	dist        float32 // to the impact when valid, else the range
}

func decodeWeaponTrace(b []byte, v, size int) (weaponTrace, bool) {
	le := binary.LittleEndian
	if size < 46 || v+size > len(b) || le.Uint32(b[v+14:]) != 0x3F800000 || le.Uint32(b[v+30:]) != 0 {
		return weaponTrace{}, false
	}
	o := Vec3{float32At(b, v+2), float32At(b, v+6), float32At(b, v+10)}
	dx, dy, dz := float64(float32At(b, v+18)), float64(float32At(b, v+22)), float64(float32At(b, v+26))
	far, impact := float32At(b, v+34), float32At(b, v+38)
	mag := math.Sqrt(dx*dx + dy*dy + dz*dz)
	if !finiteWithin(o.X, o.Y, o.Z, 10000) || !(mag >= 0.95 && mag <= 1.05) || !(far > 0.01 && far <= 300) {
		return weaponTrace{}, false
	}
	t := weaponTrace{origin: o, dir: Vec3{float32(dx / mag), float32(dy / mag), float32(dz / mag)}, dist: far}
	if impact > 0 && impact <= 300 {
		t.dist = impact
	}
	return t, true
}

// weaponCycle reads a tag 0x0A value: [u16 flags][4 × u64 when flags & 0x1000][u32 sub-code][u32]
// [f32 cycle time, s]. Sub-code 0 is a shot (one per round fired, see docs/format/weapons.md).
func weaponCycle(b []byte, v, size int) (sub uint32, interval float32) {
	o := v + 2
	if binary.LittleEndian.Uint16(b[v:])&0x1000 != 0 {
		o += 32
	}
	if o+12 > v+size {
		return 0xFFFFFFFF, 0
	}
	return binary.LittleEndian.Uint32(b[o:]), float32At(b, o+8)
}

// skipTransformGroup skips the transform group (mask bit 0x80) at p.
func skipTransformGroup(b []byte, p, end int) (int, bool) {
	if p >= end {
		return 0, false
	}
	sb := b[p]
	p++
	if sb&0xE0 != 0 {
		return 0, false
	}
	for _, f := range [4]struct {
		bit byte
		n   int
	}{{1, 16}, {2, 16}, {4, 1}, {8, 2}} {
		if sb&f.bit != 0 {
			p += f.n
		}
	}
	if sb&0x10 != 0 {
		if p >= end {
			return 0, false
		}
		cnt := int(b[p])
		p++
		for i := 0; i < cnt; i++ {
			if p+4 > end {
				return 0, false
			}
			kind := binary.LittleEndian.Uint32(b[p:])
			p += 4
			switch kind {
			case 0:
				if p+34 > end {
					return 0, false
				}
				long := b[p+32] == 1 && b[p+33] == 0
				p += 34
				if long {
					p += 64
				}
			case 1:
				p += 80
			case 2, 3:
			default:
				return 0, false
			}
		}
	}
	return p, p <= end
}

// Bytes of a list header up to its item count: one more until Y10S2 (r6-rec-reverse H-451 has it for Y9S2).
const (
	listHeader      = 4
	listHeaderOlder = 5
)

// skipLists skips a lists group (component 24A9CE56) at p.
func skipLists(b []byte, p, end, header int) (int, bool) {
	if p >= end {
		return 0, false
	}
	lists := int(b[p])
	p++
	for i := 0; i < lists; i++ {
		if p+header > end {
			return 0, false
		}
		cnt := int(b[p+header-1])
		p += header
		for k := 0; k < cnt; k++ {
			if p+5 > end {
				return 0, false
			}
			var sz int
			switch b[p] {
			case 0x00, 0x04:
				sz = 36
			case 0x03, 0x07:
				sz = 18
			case 0x0B:
				sz = 22
			default:
				return 0, false
			}
			p += 5 + sz
		}
		p += 2
	}
	return p, p <= end
}

// packetGroup reads a P packet (component B2133B51) at p and returns its block [p, p+n) (the hash and
// what follows), n = 0 when it carries none.
func packetGroup(b []byte, p, end int) (block, n, next int, ok bool) {
	if p >= end {
		return 0, 0, 0, false
	}
	sb := b[p]
	p++
	if sb&^0x1F != 0 && sb != 0xFF {
		return 0, 0, 0, false
	}
	if sb&1 != 0 {
		p++
	}
	if sb&2 != 0 {
		if p >= end {
			return 0, 0, 0, false
		}
		p += 1 + 8*int(b[p])
	}
	if sb&4 != 0 {
		if p+2 > end {
			return 0, 0, 0, false
		}
		l := int(binary.LittleEndian.Uint16(b[p:]))
		p += 2
		if l != 0 {
			if l < 4 || p+l > end {
				return 0, 0, 0, false
			}
			block, n = p, l
			p += l
		}
	}
	if sb&8 != 0 {
		if p >= end {
			return 0, 0, 0, false
		}
		k := int(b[p])
		p++
		for i := 0; i < k; i++ {
			if p+12 > end || binary.LittleEndian.Uint32(b[p+4:]) != 1 {
				return 0, 0, 0, false
			}
			p += 12
		}
	}
	if sb&0x10 != 0 {
		if p >= end {
			return 0, 0, 0, false
		}
		p += 1 + 15*int(b[p])
	}
	return block, n, p, p <= end
}

// weaponUpdate is what one update of a weapon entity says: the weapon block's state (−1 when the
// update has no weapon block) and the D group's tags.
type weaponUpdate struct {
	state int
	tags  []weaponTag
}

// isWeaponChain reports whether a spawn's component chain is a carried weapon's: the weapon component
// last, before it only components whose groups this parser can skip.
func isWeaponChain(chain []uint32) bool {
	if len(chain) < 2 || len(chain) > 7 || chain[len(chain)-1] != weaponComponent {
		return false
	}
	for _, c := range chain[:len(chain)-1] {
		if c != weaponAttachComp && c != listsComponent && c != packetComponent {
			return false
		}
	}
	return true
}

// parseWeaponUpdate reads an update record [start, end) (start at the archetype) of an entity with
// the weapon chain. ok is false when a group does not frame or the D group does not end the record.
func parseWeaponUpdate(b []byte, start, end int, chain []uint32) (weaponUpdate, bool) {
	u, ok := parseWeaponUpdateAs(b, start, end, chain, listHeader)
	if !ok {
		u, ok = parseWeaponUpdateAs(b, start, end, chain, listHeaderOlder)
	}
	return u, ok
}

func parseWeaponUpdateAs(b []byte, start, end int, chain []uint32, header int) (weaponUpdate, bool) {
	u := weaponUpdate{state: -1}
	if start+5 > end || end > len(b) || binary.LittleEndian.Uint32(b[start:]) != updateArchetype {
		return u, false
	}
	m := b[start+4]
	valid := byte(0x80 | (((1 << uint(len(chain))) - 1) << uint(7-len(chain))))
	if m&^valid != 0 {
		return u, false
	}
	p, ok := start+5, true
	if m&0x80 != 0 {
		if p, ok = skipTransformGroup(b, p, end); !ok {
			return u, false
		}
	}
	for i, c := range chain {
		if m&(1<<uint(6-i)) == 0 {
			continue
		}
		switch c {
		case weaponAttachComp:
			p += 12
		case listsComponent:
			p, ok = skipLists(b, p, end, header)
		case packetComponent:
			var block, n int
			block, n, p, ok = packetGroup(b, p, end)
			// the weapon block: [u32 hash][u32 0x10 (0x20 in Y11S4)][u32 state][...]
			if ok && n >= 12 {
				if s := binary.LittleEndian.Uint32(b[block+8:]); s < 64 {
					u.state = int(s)
				}
			}
		case weaponComponent:
			// The sizes changed in Y11S3; the D group ends the record, so the right sizes are the ones
			// that read it to the end.
			tags, okWide := walkWeaponTags(b, p, end, true)
			if !okWide {
				var okOld bool
				if tags, okOld = walkWeaponTags(b, p, end, false); !okOld {
					return u, false
				}
			}
			u.tags = tags
			p = end
		}
		if !ok || p > end {
			return u, false
		}
	}
	return u, p == end
}

// walkEntityRecords visits the records of an entity channel payload [p, e): [u16 n] n × ([u64 entity]
// [u32 size][size bytes starting with the u32 archetype 0xFE8573xx]). Nothing is visited when the
// payload does not frame exactly.
func walkEntityRecords(b []byte, p, e int, fn func(entity uint64, arch uint32, start, end int)) bool {
	le := binary.LittleEndian
	if p+2 > e || e > len(b) {
		return false
	}
	n := int(le.Uint16(b[p:]))
	q := p + 2
	for i := 0; i < n; i++ {
		if q+16 > e {
			return false
		}
		size := int(le.Uint32(b[q+8:]))
		if le.Uint32(b[q+12:])&0xFFFFFF00 != 0xFE857300 || size < 4 || q+12+size > e {
			return false
		}
		q += 12 + size
	}
	if q != e {
		return false
	}
	q = p + 2
	for i := 0; i < n; i++ {
		size := int(le.Uint32(b[q+8:]))
		fn(le.Uint64(b[q:]), le.Uint32(b[q+12:]), q+12, q+12+size)
		q += 12 + size
	}
	return true
}

// Weapon attachment and cosmetic slots of a weapon's spawn record (H-114; names probable).
var weaponAttachmentSlots = map[uint32]string{
	0x486B73A0: "sight",
	0x9DCD3281: "barrel",
	0x94C8A274: "grip",
	0x6490DD28: "underbarrel",
	0xCEFA4DB2: "magazine",
	0x02302D3D: "skin",
	0x33E7DDEF: "attachmentSkin",
	0x40FCADEE: "charm",
}

// weaponAttachments reads the slot table of a spawn record (marker at i): after the chain of n
// components and the u64 asset, [u32][u32 m] m × ([u64 item][u32 slot][u32 category]). Empty
// slots (item 0) are left out.
func weaponAttachments(b []byte, i int) map[string]string {
	le := binary.LittleEndian
	if i+57 > len(b) {
		return nil
	}
	n := int(le.Uint32(b[i+53:]))
	q := i + 57 + 4*n
	if n < 0 || n > 16 || q+16 > len(b) {
		return nil
	}
	m := int(le.Uint32(b[q+12:]))
	q += 16
	if m <= 0 || m > 32 || q+16*m > len(b) {
		return nil
	}
	out := make(map[string]string)
	for k := 0; k < m; k++ {
		item := le.Uint64(b[q+16*k:])
		if name, ok := weaponAttachmentSlots[le.Uint32(b[q+16*k+8:])]; ok && item != 0 {
			out[name] = hashHex(item)
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// attachmentNamesOf names the attachment ids of weaponAttachments by Chisel's UID list.
func attachmentNamesOf(ids map[string]string) map[string]string {
	out := map[string]string{}
	for slot, id := range ids {
		uid, err := strconv.ParseUint(strings.TrimPrefix(id, "0x"), 16, 64)
		if err != nil {
			continue
		}
		if n, ok := attachmentNames[uid]; ok && n.slot == slot {
			if strings.HasPrefix(n.name, "NONE") {
				out[slot] = "none"
			} else {
				out[slot] = n.name
			}
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// Weapon block states (the u32 after the block's first word; Y11S2 block 8BFF08F2, Y11S4 3D215B63).
// 4 and 5 alternate shot after shot; 12 and 13 last the weapon's draw and put-away times. The reload
// codes are checked against the HUD reloads (docs/format/weapons.md); the others keep their code.
var weaponStateNames = map[int]string{
	0:  "idle",
	1:  "reloading",
	2:  "reloading",
	3:  "reloading",
	4:  "firing",
	5:  "firing",
	6:  "cycling",
	7:  "reloading",
	8:  "reloading",
	9:  "reloading",
	10: "reloading",
	12: "drawing",
	13: "puttingAway",
	31: "reloading",
}

// WeaponState is a weapon's state from its tick until the next one.
type WeaponState struct {
	EntityTime
	State string `json:"state,omitempty"` // see weaponStateNames; empty for codes without a name
	Code  int    `json:"code"`
}

// PlayerWeapon is a weapon a player carried in the round: the carried weapon entity, the loadout slot
// it was matched to, its attachments and what it did.
type PlayerWeapon struct {
	Username   string      `json:"username"`
	TeamIndex  int         `json:"teamIndex"`
	Entity     uint64      `json:"entity"`
	Slot       LoadoutSlot `json:"slot,omitempty"`
	Weapon     string      `json:"weapon,omitempty"` // item hash of the slot, as in the loadout
	WeaponName string      `json:"weaponName,omitempty"`
	// Class and FireMode are the player's weapon class and fire mode words while firing this weapon
	// (player animation table, Y11S3 and Y11S4): FireMode 0 automatic, 3 semi-automatic or pump.
	Class    *int `json:"class,omitempty"`
	FireMode *int `json:"fireMode,omitempty"`
	// FireInterval is the weapon's cycle time between shots, seconds (60 / rounds per minute).
	FireInterval float32 `json:"fireInterval,omitempty"`
	// Attachments maps sight, barrel, grip, underbarrel, magazine, skin, attachmentSkin and charm to
	// the item ids in the weapon's spawn record.
	Attachments map[string]string `json:"attachments,omitempty"`
	// AttachmentNames gives the game's name of the sight, barrel, grip, underbarrel and magazine ids
	// ("none" for an empty slot) from Chisel's UID list (attachments_generated.go); ids not in it are left
	// out. The list is from 2024: attachments added since have no name.
	AttachmentNames map[string]string `json:"attachmentNames,omitempty"`
	Shots       int               `json:"shots"`
	// AmmoSpent is how many rounds the HUD ammo count of the slot went down by (Slot set).
	AmmoSpent int           `json:"ammoSpent,omitempty"`
	States    []WeaponState `json:"states,omitempty"`
}

// Shot is one round fired: the cycle event of the weapon's D group, with the trace written next.
type Shot struct {
	Username   string      `json:"username"`
	TeamIndex  int         `json:"teamIndex"`
	Slot       LoadoutSlot `json:"slot,omitempty"`
	Weapon     string      `json:"weapon,omitempty"`
	WeaponName string      `json:"weaponName,omitempty"`
	EntityTime
	// Origin and Direction (a unit vector) are the trace's; Range is the distance along it to the
	// impact (the trace's range when it has no impact). Absent when no trace followed the shot.
	Origin    *Vec3   `json:"origin,omitempty"`
	Direction *Vec3   `json:"direction,omitempty"`
	Range     float32 `json:"range,omitempty"`
}

// shotTraceTicks is how long after a shot its trace may come (in a later update of the weapon).
const shotTraceTicks = 16

type weaponShot struct {
	tick     int
	trace    weaponTrace
	hasTrace bool
}

type weaponTrack struct {
	entity      uint64
	player      int
	attachments map[string]string
	states      []WeaponState
	lastState   int
	first, last int // ticks of the first and last update
	shots       []weaponShot
	intervals   map[float32]int
}

// playerBlockReading is what the player animation table says at one update: the latched last hit
// (damage class, side, zone), the held weapon's class and fire mode, and the horizontal speed.
type playerBlockReading struct {
	tick                  int
	hitDamage, hitSide    uint32
	hitZone               uint32
	class, fireMode       int
	hasWeapon, hasHitData bool
}

// playerBlockWeapon gives where the weapon class and fire mode words sit (after the schema hash's
// start) in the tables of animSchemas: +428/+608 after the hash in Y11S3, +428/+612 in Y11S4
// (r6-rec-reverse H-447, format/player_actions*.go).
var playerBlockWeapon = map[uint32][2]int{
	0x2405010A: {432, 612},
	0x1DA01F18: {432, 616},
}

// readWeapons reads the carried weapons, their states and shots from the entity channel, links them to
// their players (holders, entities.go) and loadout slots, and fills Weapons and Shots. owners maps the
// players' bodies to player indexes. It also adds the hit details to the health damage events.
func (r *Reader) readWeapons(clock roundClock, owners map[uint64]int) {
	entries := r.channel(EntityChannel)
	if len(entries) == 0 {
		return
	}
	chains := make(map[uint64][]uint32)
	attachments := make(map[uint64]map[string]string)
	for _, s := range r.readSpawns() {
		if isWeaponChain(s.tags) {
			chains[s.entity] = s.tags
			attachments[s.entity] = weaponAttachments(r.b, s.offset)
		}
	}
	tracks := make(map[uint64]*weaponTrack)
	blocks := make(map[int][]playerBlockReading)
	for _, en := range entries {
		walkEntityRecords(r.b, en.Off, en.Off+en.Len, func(entity uint64, arch uint32, start, end int) {
			if arch != updateArchetype {
				return
			}
			if p, ok := owners[entity]; ok {
				if x, ok := readPlayerBlock(r.b, start, end); ok {
					x.tick = en.Tick
					blocks[p] = append(blocks[p], x)
				}
				return
			}
			chain, ok := chains[entity]
			if !ok {
				return
			}
			u, ok := parseWeaponUpdate(r.b, start, end, chain)
			if !ok {
				return
			}
			t := tracks[entity]
			if t == nil {
				player, held := r.heldBy[entity]
				if !held {
					return
				}
				t = &weaponTrack{entity: entity, player: player, attachments: attachments[entity], lastState: -1,
					intervals: make(map[float32]int)}
				tracks[entity] = t
			}
			if t.first == 0 {
				t.first = en.Tick
			}
			t.last = en.Tick
			t.add(r.b, en.Tick, u, clock)
		})
	}
	for _, readings := range blocks {
		sort.SliceStable(readings, func(i, j int) bool { return readings[i].tick < readings[j].tick })
	}
	r.fillHitDetails(blocks)
	if len(tracks) == 0 {
		return
	}
	entities := make([]uint64, 0, len(tracks))
	for e := range tracks {
		entities = append(entities, e)
	}
	sort.Slice(entities, func(i, j int) bool { return entities[i] < entities[j] })
	slots := r.weaponSlots(tracks)
	for _, e := range entities {
		t := tracks[e]
		if t.player < 0 || t.player >= len(r.Header.Players) {
			continue
		}
		player := r.Header.Players[t.player]
		w := PlayerWeapon{Username: player.Username, TeamIndex: player.TeamIndex, Entity: e,
			Attachments: t.attachments, AttachmentNames: attachmentNamesOf(t.attachments), Shots: len(t.shots), States: t.states}
		if s, ok := slots[e]; ok {
			w.Slot, w.Weapon, w.WeaponName, w.AmmoSpent = s.slot, hashHex(s.item), WeaponName(s.item), s.spent
		}
		best := 0
		for iv, n := range t.intervals {
			if n > best || (n == best && iv < w.FireInterval) {
				w.FireInterval, best = iv, n
			}
		}
		w.Class, w.FireMode = weaponClass(blocks[t.player], t.shots)
		if len(t.shots) == 0 && len(t.states) <= 1 && w.Slot == "" {
			continue // never drawn nor fired: nothing to report
		}
		r.Weapons = append(r.Weapons, w)
		for _, s := range t.shots {
			shot := Shot{Username: w.Username, TeamIndex: w.TeamIndex, Slot: w.Slot, Weapon: w.Weapon,
				WeaponName: w.WeaponName, EntityTime: clock.time(s.tick)}
			if s.hasTrace {
				o, d := s.trace.origin, s.trace.dir
				shot.Origin, shot.Direction, shot.Range = &o, &d, s.trace.dist
			}
			r.Shots = append(r.Shots, shot)
		}
	}
	sort.SliceStable(r.Shots, func(i, j int) bool { return r.Shots[i].Tick < r.Shots[j].Tick })
}

// add records one update of the weapon: a state change, shots (cycle sub-code 0) and the traces that
// follow them.
func (t *weaponTrack) add(b []byte, tick int, u weaponUpdate, clock roundClock) {
	if u.state >= 0 {
		code := u.state
		if code == 5 {
			code = 4 // the two firing codes alternate shot after shot; one state for a burst
		}
		if code != t.lastState {
			t.lastState = code
			t.states = append(t.states, WeaponState{EntityTime: clock.time(tick), State: weaponStateNames[u.state], Code: code})
		}
	}
	for _, tag := range u.tags {
		switch tag.tag {
		case weaponTagCycle:
			if sub, iv := weaponCycle(b, tag.v, tag.size); sub == 0 {
				t.shots = append(t.shots, weaponShot{tick: tick})
				if iv > 0.01 && iv < 5 {
					t.intervals[float32(math.Round(float64(iv)*1000)/1000)]++
				}
			}
		case weaponTagTrace:
			n := len(t.shots)
			if n == 0 || t.shots[n-1].hasTrace || tick-t.shots[n-1].tick > shotTraceTicks {
				continue
			}
			if tr, ok := decodeWeaponTrace(b, tag.v, tag.size); ok {
				t.shots[n-1].trace, t.shots[n-1].hasTrace = tr, true
			}
		}
	}
}

// readPlayerBlock reads the player animation table of a character update [start, end).
func readPlayerBlock(b []byte, start, end int) (playerBlockReading, bool) {
	h, sc := animBlob(b, start, end)
	if h < 0 {
		return playerBlockReading{}, false
	}
	le := binary.LittleEndian
	x := playerBlockReading{}
	if sc.hitDamage > 0 {
		x.hitDamage, x.hitSide, x.hitZone = le.Uint32(b[h+sc.hitDamage:]), le.Uint32(b[h+sc.hitSide:]), le.Uint32(b[h+sc.hitZone:])
		x.hasHitData = true
	}
	if o, ok := playerBlockWeapon[sc.hash]; ok {
		x.class, x.fireMode, x.hasWeapon = int(le.Uint32(b[h+o[0]:])), int(le.Uint32(b[h+o[1]:])), true
	}
	return x, true
}

// weaponClass returns the most frequent (class, fire mode) of the player's table at the
// weapon's shots (the table of the first update at or after the shot).
func weaponClass(readings []playerBlockReading, shots []weaponShot) (*int, *int) {
	votes := make(map[[2]int]int)
	for _, s := range shots {
		k := sort.Search(len(readings), func(i int) bool { return readings[i].tick >= s.tick })
		if k == len(readings) || !readings[k].hasWeapon || readings[k].tick-s.tick > shotTraceTicks {
			continue
		}
		votes[[2]int{readings[k].class, readings[k].fireMode}]++
	}
	var best [2]int
	n := 0
	for v, c := range votes {
		if c > n || (c == n && (v[0] < best[0] || (v[0] == best[0] && v[1] < best[1]))) {
			best, n = v, c
		}
	}
	if n == 0 {
		return nil, nil
	}
	return &best[0], &best[1]
}

type weaponSlot struct {
	slot  LoadoutSlot
	item  uint64
	spent int
}

// ammoMatchTicks is how far apart a shot and the HUD ammo count going down may be.
const ammoMatchTicks = 20

// weaponSlots links each weapon to the loadout slot (primary or secondary) of its player whose HUD
// ammo count goes down at its shots: the slot with the most shots matched to an ammo drop. A weapon
// that never fired takes the slot its player's other weapon did not take.
func (r *Reader) weaponSlots(tracks map[uint64]*weaponTrack) map[uint64]weaponSlot {
	type slotDrops struct {
		obj   uint64
		owner slotOwner
		ticks []int // one per round
	}
	ammo := r.ammoTimeline()
	byPlayer := make(map[int][]slotDrops)
	for obj, so := range r.slotObjects {
		if so.slot != SlotPrimary && so.slot != SlotSecondary {
			continue
		}
		p := r.PlayerIndexByUsername(so.owner)
		if p < 0 {
			continue
		}
		d := slotDrops{obj: obj, owner: so}
		readings := ammo[obj]
		for k := 1; k < len(readings); k++ {
			if readings[k].loaded <= 1 && reloadingAt(r.Reloads, so.owner, so.slot, readings[k].tick) {
				continue // a reload takes the magazine out (down to the chambered round)
			}
			for n := readings[k-1].loaded - readings[k].loaded; n > 0; n-- {
				d.ticks = append(d.ticks, readings[k].tick)
			}
		}
		byPlayer[p] = append(byPlayer[p], d)
	}
	for _, ds := range byPlayer {
		sort.Slice(ds, func(i, j int) bool { return ds[i].obj < ds[j].obj })
	}
	out := make(map[uint64]weaponSlot)
	taken := make(map[int]map[LoadoutSlot]bool)
	var unmatched []uint64
	entities := make([]uint64, 0, len(tracks))
	for e := range tracks {
		entities = append(entities, e)
	}
	sort.Slice(entities, func(i, j int) bool { return entities[i] < entities[j] })
	for _, e := range entities {
		t := tracks[e]
		best, bestN, second := -1, 0, 0
		for k, d := range byPlayer[t.player] {
			n := 0
			for _, s := range t.shots {
				j := sort.SearchInts(d.ticks, s.tick-ammoMatchTicks)
				if j < len(d.ticks) && d.ticks[j] <= s.tick+ammoMatchTicks {
					n++
				}
			}
			if n > bestN {
				best, bestN, second = k, n, bestN
			} else if n > second {
				second = n
			}
		}
		if best < 0 || bestN == second {
			unmatched = append(unmatched, e)
			continue
		}
		d := byPlayer[t.player][best]
		out[e] = weaponSlot{d.owner.slot, d.owner.item, spentDuring(d.ticks, t)}
		if taken[t.player] == nil {
			taken[t.player] = make(map[LoadoutSlot]bool)
		}
		taken[t.player][d.owner.slot] = true
	}
	for _, e := range unmatched {
		t := tracks[e]
		if len(t.shots) > 0 || len(taken[t.player]) != 1 {
			continue
		}
		var left []slotDrops
		for _, d := range byPlayer[t.player] {
			if !taken[t.player][d.owner.slot] {
				left = append(left, d)
			}
		}
		others := 0
		for _, o := range entities {
			if o != e && tracks[o].player == t.player {
				if _, ok := out[o]; !ok {
					others++
				}
			}
		}
		if len(left) == 1 && others == 0 {
			out[e] = weaponSlot{left[0].owner.slot, left[0].owner.item, spentDuring(left[0].ticks, t)}
		}
	}
	return out
}

// Hit zones of the player animation table's last hit (r6-rec-reverse HitZoneRegion, probable): 1 and
// 17 head, 2–7 arms, 8 upper and 9 lower torso, 10 pelvis, 11–16 legs and feet.
func hitRegion(zone int) string {
	switch {
	case zone == 1 || zone == 17:
		return "head"
	case zone >= 2 && zone <= 7:
		return "arm"
	case zone == 8 || zone == 9:
		return "torso"
	case zone == 10:
		return "pelvis"
	case zone >= 11 && zone <= 16:
		return "leg"
	}
	return ""
}

// hitDetailTicks is how long after a damage event the victim's table may first show the hit.
const hitDetailTicks = 32

// fillHitDetails sets the hit fields of each damage event (and the hit region of each death) from the
// victim's table at the first update at or after the event: the table latches the last hit, lethal or
// not.
func (r *Reader) fillHitDetails(blocks map[int][]playerBlockReading) {
	for k := range r.Deaths {
		r.Deaths[k].HitRegion = hitRegion(r.Deaths[k].HitZone)
	}
	for k := range r.Health {
		ph := &r.Health[k]
		readings := blocks[r.PlayerIndexByUsername(ph.Username)]
		for j := range ph.Events {
			e := &ph.Events[j]
			if e.Type != "damage" {
				continue
			}
			i := sort.Search(len(readings), func(i int) bool { return readings[i].tick >= e.Tick })
			if i == len(readings) || readings[i].tick-e.Tick > hitDetailTicks || !readings[i].hasHitData {
				continue
			}
			x := readings[i]
			if x.hitZone == 0 && x.hitSide == 0 {
				continue
			}
			e.HitDamage, e.HitSide = deathHitDamage[x.hitDamage], deathHitSide[x.hitSide]
			e.HitZone, e.HitRegion = int(x.hitZone), hitRegion(int(x.hitZone))
		}
	}
}

// playerBlockSpeed gives where the horizontal speed (f32, m/s) sits in the tables of animSchemas:
// +324 after the hash in Y11S3 and +328 in Y11S4 (r6-rec-reverse H-207 for Y11S1's +0x140, found
// again in Y11S3 and Y11S4; H-237).
var playerBlockSpeed = map[uint32]int{
	0x2405010A: 328,
	0x1DA01F18: 332,
}

// animSpeed reads the horizontal speed of the table at h.
func animSpeed(b []byte, h int, sc animSchema) (float32, bool) {
	o, ok := playerBlockSpeed[sc.hash]
	if !ok || h+o+4 > len(b) {
		return 0, false
	}
	v := float32At(b, h+o)
	if !(v >= 0 && v < 30) { // also rejects NaN
		return 0, false
	}
	return v, true
}

// reloadGraceTicks extends a reload past its end: the HUD ammo count can settle after the flag clears.
const reloadGraceTicks = 10

// reloadingAt reports whether the player's slot reloads at tick (the HUD reloads, reloads.go).
func reloadingAt(reloads []Reload, username string, slot LoadoutSlot, tick int) bool {
	for _, rl := range reloads {
		if rl.Username != username || rl.Slot != slot || tick < rl.Start.Tick {
			continue
		}
		if rl.End == nil || tick <= rl.End.Tick+reloadGraceTicks {
			return true
		}
	}
	return false
}

// spentDuring counts the ammo drops (one tick per round) while the weapon entity exists: in Team
// Deathmatch every life brings new weapon entities on the same loadout slot.
func spentDuring(drops []int, t *weaponTrack) int {
	n := 0
	for _, d := range drops {
		if d >= t.first-ammoMatchTicks && d <= t.last+ammoMatchTicks {
			n++
		}
	}
	return n
}
