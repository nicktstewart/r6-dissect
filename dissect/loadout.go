package dissect

import (
	"bytes"
	"encoding/binary"
	"sort"
)

// Each player's loadout (Y11S2+) is a tree of replicated objects under the player object:
//
//	1B [u64 player object] E8 D1 E5 39 [u64 inventory]
//	1B [u64 inventory] [u32 slot][u64 slot object] [u32]   or, right after a 1B [inventory] record,
//	1A [u32 slot][u64 slot object] [u32]
//	23 [u64 slot object] 3B D7 3F C1 01 xx 1A D1 9C 57 16 [u64 holder] [u32]
//	1B [u64 holder] A5 7A AA 29 [u64 item] [u32]
//	23 [u64 item] 0E 9E BE 88 08 [u64 item hash]
//
//	the slot's ammo, linked from the slot object (in either link form) to an ammo object:
//	1B [u64 slot object] A5 7A AA 29 [u64] 5F 85 CC 85 ... 1A 1E D1 7F D6 [u64 ammo]
//	23 [u64 ammo] 77 CA 96 DE 04 [u32 loaded] 22 6D 5B 6D 3E 04 [u32 reserve] ... 22 56 F5 44 0A 04 [u32 magazine]
//
// The item hash is the same hash the kill feed's weapon property (feedWeapon) carries. An inventory
// is sent again when a player changes operator, so the last record of each slot is the loadout. See
// docs/FORMAT.md, "Loadouts and weapon names".
var (
	inventoryLink = []byte{0xE8, 0xD1, 0xE5, 0x39}
	holderLink    = []byte{0x1A, 0xD1, 0x9C, 0x57, 0x16}
	holderPrefix  = []byte{0x3B, 0xD7, 0x3F, 0xC1}
	itemLink      = []byte{0xA5, 0x7A, 0xAA, 0x29}
	itemType      = []byte{0x0E, 0x9E, 0xBE, 0x88, 0x08}
	ammoLink      = []byte{0x1A, 0x1E, 0xD1, 0x7F, 0xD6}
	ammoLoaded    = []byte{0x77, 0xCA, 0x96, 0xDE, 0x04}
)

const (
	ammoReserve  uint32 = 0x3E6D5B6D
	ammoMagazine uint32 = 0x0A44F556
)

// LoadoutSlot is an inventory slot.
type LoadoutSlot string

const (
	SlotDrone           LoadoutSlot = "drone"
	SlotPrimary         LoadoutSlot = "primary"
	SlotSecondary       LoadoutSlot = "secondary"
	SlotGadget          LoadoutSlot = "gadget"          // the operator's unique gadget
	SlotSecondaryGadget LoadoutSlot = "secondaryGadget" // the chosen general gadget
)

var loadoutSlots = map[uint32]LoadoutSlot{
	0xBCACE5ED: SlotDrone, // attackers only; defenders have an empty slot
	0x2BA12793: SlotPrimary,
	0x83409903: SlotSecondary,
	0xC7A0D64C: SlotGadget,
	0xF7B590D8: SlotSecondaryGadget,
}

// LoadoutItem is one item of a player's loadout.
type LoadoutItem struct {
	Hash string `json:"hash"`           // as in the kill feed's weapon (hex)
	Name string `json:"name,omitempty"` // from weapons_generated.go
	// The slot's ammo when the item was issued: magazine size (gadgets: count), rounds loaded
	// (magazine + 1 with a round chambered) and reserve.
	Magazine int `json:"magazine,omitempty"`
	Loaded   int `json:"loaded,omitempty"`
	Reserve  int `json:"reserve,omitempty"`
	// HUD flags of the slot (actions.go: readLoadoutFlags): the gadget is held in the weapon slot (the
	// shields), and the weapon carries the operator's gadget (Nomad's, Buck's, Kali's and Glaz's guns).
	HeldAsWeapon     bool `json:"heldAsWeapon,omitempty"`
	GadgetAttachment bool `json:"gadgetAttachment,omitempty"`
}

type ammoState struct{ magazine, loaded, reserve int }

// ammoSlotObjects maps each ammo object to its slot object (either link form, see above).
func ammoSlotObjects(b []byte) map[uint64]uint64 {
	u64 := func(i int) uint64 { return binary.LittleEndian.Uint64(b[i:]) }
	slotOf := make(map[uint64]uint64)
	for i := indexFrom(b, ammoLink, 80); i >= 0; i = indexFrom(b, ammoLink, i+1) {
		if i+13 > len(b) {
			break
		}
		ammo := u64(i + 5)
		if !isEntity(ammo) {
			continue
		}
		j := bytes.LastIndex(b[i-80:i], itemLink)
		if j < 0 {
			continue
		}
		j += i - 80
		switch {
		case j >= 9 && b[j-9] == 0x1B:
			slotOf[ammo] = u64(j - 8)
		case j >= 16 && b[j-1] == 0x1A && b[j-16] == 0x23 && bytes.Equal(b[j-7:j-3], holderPrefix):
			slotOf[ammo] = u64(j - 15)
		}
	}
	return slotOf
}

// readAmmo returns each slot object's first ammo record.
func readAmmo(b []byte) map[uint64]ammoState {
	u64 := func(i int) uint64 { return binary.LittleEndian.Uint64(b[i:]) }
	slotOf := ammoSlotObjects(b) // ammo object -> slot object
	out := make(map[uint64]ammoState)
	for i := indexFrom(b, ammoLoaded, 9); i >= 0; i = indexFrom(b, ammoLoaded, i+1) {
		if b[i-9] != 0x23 || i+9 > len(b) {
			continue
		}
		slot, ok := slotOf[u64(i-8)]
		if !ok {
			continue
		}
		if _, seen := out[slot]; seen {
			continue
		}
		a := ammoState{loaded: int(binary.LittleEndian.Uint32(b[i+5:]))}
		for o := i + 9; o+10 <= len(b) && b[o] == 0x22 && b[o+5] == 4; o += 10 {
			v := int(binary.LittleEndian.Uint32(b[o+6:]))
			switch binary.LittleEndian.Uint32(b[o+1:]) {
			case ammoReserve:
				a.reserve = v
			case ammoMagazine:
				a.magazine = v
			}
		}
		out[slot] = a
	}
	return out
}

// Loadout is a player's inventory at the end of the round's file.
type Loadout struct {
	Primary         *LoadoutItem `json:"primary,omitempty"`
	Secondary       *LoadoutItem `json:"secondary,omitempty"`
	Gadget          *LoadoutItem `json:"gadget,omitempty"`
	SecondaryGadget *LoadoutItem `json:"secondaryGadget,omitempty"`
	Drone           *LoadoutItem `json:"drone,omitempty"`
}

// item returns the item in slot, or nil.
func (l *Loadout) item(slot LoadoutSlot) *LoadoutItem {
	switch slot {
	case SlotPrimary:
		return l.Primary
	case SlotSecondary:
		return l.Secondary
	case SlotGadget:
		return l.Gadget
	case SlotSecondaryGadget:
		return l.SecondaryGadget
	case SlotDrone:
		return l.Drone
	}
	return nil
}

func (l *Loadout) set(slot LoadoutSlot, item *LoadoutItem) {
	switch slot {
	case SlotPrimary:
		l.Primary = item
	case SlotSecondary:
		l.Secondary = item
	case SlotGadget:
		l.Gadget = item
	case SlotSecondaryGadget:
		l.SecondaryGadget = item
	case SlotDrone:
		l.Drone = item
	}
}

// SlotOf returns the slot holding the item hash (hex), or "" when the loadout does not have it.
func (l *Loadout) SlotOf(hash string) LoadoutSlot {
	if l == nil {
		return ""
	}
	for _, s := range []struct {
		slot LoadoutSlot
		item *LoadoutItem
	}{{SlotPrimary, l.Primary}, {SlotSecondary, l.Secondary}, {SlotGadget, l.Gadget},
		{SlotSecondaryGadget, l.SecondaryGadget}, {SlotDrone, l.Drone}} {
		if s.item != nil && s.item.Hash == hash {
			return s.slot
		}
	}
	return ""
}

// playerObjectNames maps player objects to usernames:
// 1B [u64 player object] 27 C0 8D CA ... 22 07 94 9B DC [n][username] within 256 bytes.
func playerObjectNames(b []byte) map[uint64]string {
	names := make(map[uint64]string)
	for i := indexFrom(b, playerNameProp, 0); i >= 0; i = indexFrom(b, playerNameProp, i+1) {
		n := i + len(playerNameProp)
		if n >= len(b) || n+1+int(b[n]) > len(b) {
			continue
		}
		name := string(b[n+1 : n+1+int(b[n])])
		from := i - 256
		if from < 0 {
			from = 0
		}
		j := bytes.LastIndex(b[from:i], playerObjectID)
		if j < 0 || from+j < 9 || b[from+j-9] != 0x1B {
			continue
		}
		object := binary.LittleEndian.Uint64(b[from+j-8:])
		if _, ok := names[object]; !ok {
			names[object] = name
		}
	}
	return names
}

func isEntity(v uint64) bool { return v>>24 == 0xF0 }

// readLoadouts decodes each player's loadout into Header.Players[i].Loadout.
func (r *Reader) readLoadouts() {
	b := r.b
	u64 := func(i int) uint64 {
		if i < 0 || i+8 > len(b) {
			return 0
		}
		return binary.LittleEndian.Uint64(b[i:])
	}
	names := playerObjectNames(b)
	owners := make(map[uint64]string) // inventory -> username
	for i := indexFrom(b, inventoryLink, 9); i >= 0; i = indexFrom(b, inventoryLink, i+1) {
		if b[i-9] != 0x1B {
			continue
		}
		if name, ok := names[u64(i-8)]; ok && isEntity(u64(i+4)) {
			owners[u64(i+4)] = name
		}
	}
	if len(owners) == 0 {
		return
	}
	type slotRecord struct {
		offset int
		owner  string
		slot   LoadoutSlot
		object uint64
	}
	var slots []slotRecord
	prop := make([]byte, 4)
	for hash, slot := range loadoutSlots {
		binary.LittleEndian.PutUint32(prop, hash)
		for i := indexFrom(b, prop, 9); i >= 0; i = indexFrom(b, prop, i+1) {
			object := u64(i + 4)
			if !isEntity(object) {
				continue
			}
			// found, not a non-empty owner: an unnamed player's name is "" (kill-feed.md#unnamed-players)
			owner, found := "", false
			if b[i-9] == 0x1B {
				owner, found = owners[u64(i-8)]
			} else if b[i-1] == 0x1A {
				// The parent is the object of the 1B [inventory] record just before.
				for j := i - 2; j >= 0 && j > i-600; j-- {
					if b[j] == 0x1B {
						if name, ok := owners[u64(j+1)]; ok {
							owner, found = name, true
							break
						}
					}
				}
			}
			if found {
				slots = append(slots, slotRecord{i, owner, slot, object})
			}
		}
	}
	if len(slots) == 0 {
		return
	}
	holders := make(map[uint64]uint64) // slot object -> holder
	for i := indexFrom(b, holderLink, 15); i >= 0; i = indexFrom(b, holderLink, i+1) {
		if b[i-15] == 0x23 && bytes.Equal(b[i-6:i-2], holderPrefix) {
			if _, ok := holders[u64(i-14)]; !ok {
				holders[u64(i-14)] = u64(i + 5)
			}
		}
	}
	items := make(map[uint64]uint64) // holder -> item
	for i := indexFrom(b, itemLink, 9); i >= 0; i = indexFrom(b, itemLink, i+1) {
		if b[i-9] == 0x1B {
			if _, ok := items[u64(i-8)]; !ok {
				items[u64(i-8)] = u64(i + 4)
			}
		}
	}
	types := make(map[uint64]uint64) // item -> item hash
	for i := indexFrom(b, itemType, 9); i >= 0; i = indexFrom(b, itemType, i+1) {
		if b[i-9] == 0x23 {
			if v := u64(i + 5); v != 0 {
				if _, ok := types[u64(i-8)]; !ok {
					types[u64(i-8)] = v
				}
			}
		}
	}
	ammo := readAmmo(b)
	sort.Slice(slots, func(a, c int) bool { return slots[a].offset < slots[c].offset })
	loadouts := make(map[string]*Loadout)
	r.slotObjects = make(map[uint64]slotOwner)
	for _, s := range slots {
		hash := types[items[holders[s.object]]]
		if hash == 0 {
			continue
		}
		r.slotObjects[s.object] = slotOwner{s.owner, s.slot, hash}
		l := loadouts[s.owner]
		if l == nil {
			l = &Loadout{}
			loadouts[s.owner] = l
		}
		item := newLoadoutItem(hash)
		if a, ok := ammo[s.object]; ok {
			item.Magazine, item.Loaded, item.Reserve = a.magazine, a.loaded, a.reserve
		}
		l.set(s.slot, item)
	}
	for i, p := range r.Header.Players {
		if l, ok := loadouts[p.Username]; ok {
			r.Header.Players[i].Loadout = l
		}
	}
	r.readLoadoutFlags()
}

func newLoadoutItem(hash uint64) *LoadoutItem {
	return &LoadoutItem{Hash: hashHex(hash), Name: WeaponName(hash)}
}

func hashHex(hash uint64) string {
	const digits = "0123456789ABCDEF"
	if hash == 0 {
		return "0"
	}
	var buf [16]byte
	i := len(buf)
	for hash > 0 {
		i--
		buf[i] = digits[hash&0xF]
		hash >>= 4
	}
	return string(buf[i:])
}

// WeaponName names a kill feed weapon or loadout item hash, or returns "" when it is unknown.
func WeaponName(hash uint64) string {
	if w, ok := weaponNames[hash]; ok {
		return w.Name
	}
	return ""
}

// nameKillWeapons names each kill's weapon and finds it in the killer's loadout.
func (r *Reader) nameKillWeapons() {
	for i := range r.MatchFeedback {
		u := &r.MatchFeedback[i]
		if u.Type != Kill || u.Weapon == "" {
			continue
		}
		var hash uint64
		for _, c := range u.Weapon {
			hash <<= 4
			switch {
			case c >= '0' && c <= '9':
				hash |= uint64(c - '0')
			case c >= 'A' && c <= 'F':
				hash |= uint64(c-'A') + 10
			}
		}
		u.WeaponName = WeaponName(hash)
		if k := r.PlayerIndexByUsername(u.Username); k >= 0 {
			u.WeaponSlot = r.Header.Players[k].Loadout.SlotOf(u.Weapon)
		}
	}
}
