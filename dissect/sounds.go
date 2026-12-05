package dissect

import (
	"encoding/binary"
	"encoding/json"
	"math"
	"strconv"
	"strings"
)

// The sound channel (SoundChannel) drives the game's Wwise audio objects. An entry is
//
//	[u16 mask] then, for each set bit in increasing order, [u16 n][n records]
//	bit 0 start of a sound: a fixed prefix, then 1 or 2 extension slots [u8 k] k × ([u8 tag][38 bytes,
//	      absent when tag is FF])
//	bit 1 24 bytes [u64 emitter][f32 x, y, z][u32]       emitter position
//	bit 2 24 bytes [u64 emitter][4 × f32]                forward vector
//	bit 3 16 bytes [u64 emitter][u32 switch group][u32 switch value]
//	bit 4 16 bytes [u64 emitter][u32 parameter][f32]
//	bit 5 11 bytes, bit 6 8 bytes (4 and 4 before Y9S4)
//	bit 7 12 bytes [u64 emitter][u16 a][u16 seq]         end of a sound
//
// The prefix of a start is 56 bytes from Y9S4 (37 with one slot before Y8S2, 53 in between):
//
//	+0  u64 emitter    +12 u64 sound id    +36 u16 a    +38 u16 seq    +40 u64 carrier    +48 u32 category
//
// An end closes the start with the same emitter, a and seq. A slot starts with the Wwise event ID
// (slot 0 third person, slot 1 first person), then f32 max distance squared at +8 and the authored
// duration in seconds at +16. The framing, field positions, categories and switch names are from
// SorrowXXX/r6-rec-reverse (MIT, format/channels.go DecodeSoundChannel and DecodeSoundChannelVersioned,
// format/catalogs.go SoundCategories, data/hashes.csv; H-307, H-330, H-331, H-336, H-408, H-504),
// reimplemented here. See docs/format/sounds.md.

type soundLayout struct {
	prefix, slots, category int
	l5, l6                  int // record sizes of bits 5 and 6
	full                    bool
}

var (
	soundLayoutY9S4 = soundLayout{prefix: 56, slots: 2, category: 48, l5: 11, l6: 8, full: true}
	soundLayoutY8S2 = soundLayout{prefix: 53, slots: 2, category: 48, l5: 8, l6: 4}
	soundLayoutY8S1 = soundLayout{prefix: 37, slots: 1, category: 32, l5: 8, l6: 4}
)

// soundLayoutFor returns the layout of a code version, most likely first.
func soundLayoutFor(codeVersion int) []soundLayout {
	switch {
	case codeVersion >= Y9S4 || codeVersion == 0:
		return []soundLayout{soundLayoutY9S4, soundLayoutY8S2, soundLayoutY8S1}
	case codeVersion >= Y8S2:
		return []soundLayout{soundLayoutY8S2, soundLayoutY9S4, soundLayoutY8S1}
	default:
		return []soundLayout{soundLayoutY8S1, soundLayoutY8S2, soundLayoutY9S4}
	}
}

type soundStart struct {
	emitter  uint64
	id       uint64 // 0 before Y8S2
	a, seq   uint16 // Y9S4+
	carrier  uint64 // Y9S4+
	category uint32
	event    uint32 // Wwise event, slot 0 (third person)
	event1P  uint32 // slot 1 (first person)
	duration float32
}

type soundKey struct {
	emitter uint64
	a, seq  uint16
}

type soundSwitch struct {
	emitter      uint64
	group, value uint32
}

type soundFrame struct {
	starts    []soundStart
	positions map[uint64]Vec3
	switches  []soundSwitch
	ends      []soundKey
}

// decodeSounds decodes one sound channel payload with the first layout that frames it exactly.
func decodeSounds(b []byte, layouts []soundLayout) (soundFrame, bool) {
	for _, l := range layouts {
		if f, ok := decodeSoundsWith(b, l); ok {
			return f, true
		}
	}
	return soundFrame{}, false
}

func decodeSoundsWith(b []byte, l soundLayout) (f soundFrame, ok bool) {
	le := binary.LittleEndian
	if len(b) < 2 {
		return f, false
	}
	mask := le.Uint16(b)
	if mask&0xFF00 != 0 {
		return f, false
	}
	p := 2
	count := func() int {
		if p+2 > len(b) {
			return -1
		}
		n := int(le.Uint16(b[p:]))
		p += 2
		return n
	}
	sizes := [8]int{0, 24, 24, 16, 16, l.l5, l.l6, 12}
	for bit := 0; bit < 8; bit++ {
		if mask&(1<<bit) == 0 {
			continue
		}
		n := count()
		if n < 0 {
			return f, false
		}
		if bit == 0 {
			for i := 0; i < n; i++ {
				if p+l.prefix > len(b) {
					return f, false
				}
				s := soundStart{emitter: le.Uint64(b[p:]), category: le.Uint32(b[p+l.category:])}
				if l.prefix >= 53 {
					s.id = le.Uint64(b[p+12:])
				}
				if l.full {
					s.a, s.seq, s.carrier = le.Uint16(b[p+36:]), le.Uint16(b[p+38:]), le.Uint64(b[p+40:])
				}
				p += l.prefix
				for slot := 0; slot < l.slots; slot++ {
					if p >= len(b) || b[p] > 1 {
						return f, false
					}
					k := b[p]
					p++
					if k == 0 {
						continue
					}
					if p >= len(b) {
						return f, false
					}
					tag := b[p]
					p++
					if tag == 0xFF {
						continue
					}
					if p+38 > len(b) {
						return f, false
					}
					if slot == 0 {
						s.event = le.Uint32(b[p:])
						if d := float32At(b, p+16); d > 0 && d < 1e6 && !math.IsInf(float64(d), 0) {
							s.duration = d
						}
					} else {
						s.event1P = le.Uint32(b[p:])
					}
					p += 38
				}
				f.starts = append(f.starts, s)
			}
			continue
		}
		size := sizes[bit]
		if p+n*size > len(b) {
			return f, false
		}
		for i := 0; i < n; i++ {
			r := b[p+i*size:]
			switch bit {
			case 1:
				x, y, z := float32At(r, 8), float32At(r, 12), float32At(r, 16)
				if isWorldCoordinate(x, y, z) {
					if f.positions == nil {
						f.positions = make(map[uint64]Vec3)
					}
					f.positions[le.Uint64(r)] = Vec3{x, y, z}
				}
			case 3:
				f.switches = append(f.switches, soundSwitch{le.Uint64(r), le.Uint32(r[8:]), le.Uint32(r[12:])})
			case 7:
				if l.full {
					f.ends = append(f.ends, soundKey{le.Uint64(r), le.Uint16(r[8:]), le.Uint16(r[10:])})
				}
			}
		}
		p += n * size
	}
	return f, p == len(b)
}

// Sound is one sound the game played, from its start to its end. Rounds hold about 14 000 sounds, so a
// sound is written as one JSON array (soundColumns):
//
//	[tick, end, category, id, player, x, y, z, material, weapon, event]
//
// end is null when the end is not in the recording; id, player, material, weapon and event are "" when
// absent; x, y and z are null without a position. See docs/format/sounds.md.
type Sound struct {
	Tick int
	End  int // 0 when the end is not in the recording
	// Category names the sound's category code (soundCategories), else holds the code in decimal.
	Category string
	ID       uint64 // the sound asset id (0 when the record holds none)
	Player   string // the player whose character, carried item or gadget emits the sound
	Position *Vec3  // the emitter's last position, rounded to 1 cm in JSON
	// Material is the surface switch (sw_physic_mat) last set on the emitter: what a footstep lands on.
	Material string
	// Weapon is the weapon family and caliber switches of a weapon sound, such as "smg med".
	Weapon string
	Event  uint32 // the Wwise event (third person); only in about 2 % of sounds
}

var soundColumns = []string{"tick", "end", "category", "id", "player", "x", "y", "z", "material", "weapon", "event"}

func (s Sound) MarshalJSON() ([]byte, error) {
	row := make([]any, 0, len(soundColumns))
	row = append(row, s.Tick, nil, s.Category, "", s.Player)
	if s.End > 0 {
		row[1] = s.End
	}
	if s.ID != 0 {
		row[3] = hashHex(s.ID)
	}
	if p := s.Position; p != nil {
		for _, v := range [3]float32{p.X, p.Y, p.Z} {
			row = append(row, math.Round(float64(v)*100)/100)
		}
	} else {
		row = append(row, nil, nil, nil)
	}
	event := ""
	if s.Event != 0 {
		event = hashHex(uint64(s.Event))
	}
	return json.Marshal(append(row, s.Material, s.Weapon, event))
}

// readSounds decodes the sound channel. bodies maps character entities to header player indexes.
func (r *Reader) readSounds(bodies map[uint64]int) {
	layouts := soundLayoutFor(r.Header.CodeVersion)
	where := make(map[uint64]Vec3)              // emitter -> last position (bit 1)
	state := make(map[uint64]map[uint32]uint32) // emitter -> switch group -> value (bit 3)
	open := make(map[soundKey]int)              // a started sound -> its index in r.Sounds
	who := r.emitterOwners(bodies)
	for _, e := range r.channel(SoundChannel) {
		f, ok := decodeSounds(r.b[e.Off:e.Off+e.Len], layouts)
		if !ok {
			continue
		}
		for k, v := range f.positions {
			where[k] = v
		}
		for _, s := range f.switches {
			if state[s.emitter] == nil {
				state[s.emitter] = make(map[uint32]uint32)
			}
			state[s.emitter][s.group] = s.value
		}
		for _, s := range f.starts {
			out := Sound{Tick: e.Tick, Category: soundCategory(s.category), Player: who(s.emitter, s.carrier), Event: s.event}
			// Entity references (F0xxxxxx) and values above 2^41 are not asset ids (r6-rec-reverse recexport).
			if s.id < 1<<41 && s.id>>24 != 0xF0 {
				out.ID = s.id
			}
			if p, ok := where[s.emitter]; ok {
				out.Position = &p
			}
			st := state[s.emitter]
			out.Material = soundSwitchNames[st[swPhysicMat]]
			if s.category == soundCategoryWeapon {
				out.Weapon = strings.TrimSpace(soundSwitchNames[st[swWeaponType]] + " " + soundSwitchNames[st[swCaliber]])
			}
			if s.a != 0 || s.seq != 0 {
				open[soundKey{s.emitter, s.a, s.seq}] = len(r.Sounds)
			}
			r.Sounds = append(r.Sounds, out)
		}
		for _, k := range f.ends {
			if i, ok := open[k]; ok {
				r.Sounds[i].End = e.Tick
				delete(open, k)
			}
		}
	}
}

// emitterOwners returns a lookup from sound or effect emitters to the player they belong to: a
// character, an item a player carries, or a gadget with a known owner.
func (r *Reader) emitterOwners(bodies map[uint64]int) func(refs ...uint64) string {
	gadgets := make(map[uint64]string)
	for _, e := range r.Entities {
		if e.Owner != "" {
			gadgets[e.Entity] = e.Owner
		}
	}
	return func(refs ...uint64) string {
		for _, ref := range refs {
			if ref == 0 {
				continue
			}
			if i, ok := bodies[ref]; ok && i >= 0 && i < len(r.Header.Players) {
				return r.Header.Players[i].Username
			}
			if i, ok := r.heldBy[ref]; ok && i >= 0 && i < len(r.Header.Players) {
				return r.Header.Players[i].Username
			}
			if u, ok := gadgets[ref]; ok {
				return u
			}
		}
		return ""
	}
}

func soundCategory(code uint32) string {
	if n, ok := soundCategories[code]; ok {
		return n
	}
	return strconv.FormatUint(uint64(code), 10)
}

const soundCategoryWeapon = 0x01

// soundCategories names the category codes (r6-rec-reverse format/catalogs.go SoundCategories). Checked
// here on 164 Y11S4 rounds (docs/format/sounds.md): actor sounds sit a median 0.30 m (horizontally) from
// their player and weapon sounds 0.24 m; 47 % of weapon sounds start 0 to 2 ticks before their player's
// ammo count drops.
var soundCategories = map[uint32]string{
	0x00: "entity_emitter",
	0x01: "weapon",
	0x03: "object_misc",
	0x04: "actor",
	0x09: "gadget_ambient",
	0x0A: "world_impact",
	0x0B: "hit_feedback",
	0x0C: "actor_voice",
	0x0E: "runtime_spatial",
}

// Wwise names switch groups and values by the 32-bit FNV-1 hash of the lowercase name. The names are from
// SorrowXXX/r6-rec-reverse (data/hashes.csv, H-504); each is checked here by hashing it.
const (
	swPhysicMat  = 0x1C73C779 // sw_physic_mat: the surface under the emitter
	swWeaponType = 0xC856C2C9 // sw_f_nav_weapontype
	swCaliber    = 0xAB5DF464 // sw_w_caliber
)

var soundSwitchNames = wwiseValueNames(map[string][]string{
	"sw_physic_mat_": {
		"concrete_nb", "hardwoodfloor_nb", "wood_gen_nb", "metalhard_nb", "metalthin_nb", "tiles_nb", "stone_nb",
		"carpet_nb", "snowlight_nb", "woodhard_nb", "rubber_nb", "gravel_nb", "brick_nb", "plasticthin_nb",
		"gypsum_nb", "grass_nb", "bodyflesh_b", "fabric_nb", "leaves_nb", "paper_nb", "glass_nb", "mud_nb",
		"glassproof_nb", "metalgrill_nb", "snowdeep_nb", "metalpipe_b", "piano_nb", "metalroofing", "cartonbox_b",
		"ceramics_nb", "metalshelf_b", "metalgrid_nb", "woodtree_b", "car_nb", "glassbottle_b", "plasticthick_nb",
		"dirt_nb", "metalfence_b", "metalsheet_nb", "metalcan", "plasticbin_b", "metalshield_b", "metalobject_b",
		"woodthin_nb", "glasstv_b",
	},
	"sw_f_nav_weapon_": {"mg", "smg", "handgun", "shotgun", "lmg"},
	"sw_w_caliber_":    {"12gauge", "light", "heavy", "med", "noshell"},
})

// wwiseValueNames maps the hash of prefix+value to value, without the _nb / _b suffix.
func wwiseValueNames(groups map[string][]string) map[uint32]string {
	out := make(map[uint32]string)
	for prefix, values := range groups {
		for _, v := range values {
			out[fnv1(prefix+v)] = strings.TrimSuffix(strings.TrimSuffix(v, "_nb"), "_b")
		}
	}
	return out
}

// fnv1 is the 32-bit FNV-1 hash Wwise uses for names (of the lowercase name).
func fnv1(s string) uint32 {
	h := uint32(2166136261)
	for i := 0; i < len(s); i++ {
		h *= 16777619
		h ^= uint32(s[i])
	}
	return h
}
