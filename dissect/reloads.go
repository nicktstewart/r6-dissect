package dissect

import (
	"encoding/binary"
	"sort"
)

// hudIsReloading is the HUD property set to 1 while a weapon reloads and back to 0 when the reload ends
// or is cancelled. Its object is the loadout slot object of the weapon (readLoadouts), which names the
// player and the item. The property name is from SorrowXXX/r6-rec-reverse#2 (MIT, format/hud_state.go,
// ReloadEvents); the link to the slot objects and the ammo check are this parser's. See
// docs/format/loadouts.md#reloads.
const hudIsReloading uint32 = 0xD55F88F8

// Reload is one reload of a weapon: the IsReloading flag of its slot from 1 back to 0.
type Reload struct {
	Username   string      `json:"username"`
	TeamIndex  int         `json:"teamIndex"`
	Slot       LoadoutSlot `json:"slot"`
	Weapon     string      `json:"weapon"` // item hash, as in the loadout and the kill feed
	WeaponName string      `json:"weaponName,omitempty"`
	Start      EntityTime  `json:"start"`
	End        *EntityTime `json:"end,omitempty"` // absent when the flag is still set when the recording ends
	// Loaded rounds before the reload and when it ended (+0.3 s), from the slot's ammo (DE96CA77).
	// Refilled is set when they went up meanwhile; a reload cancelled before the magazine went in
	// (sprinting, switching weapons) is not refilled.
	Before   int  `json:"before"`
	After    int  `json:"after"`
	Refilled bool `json:"refilled"`
}

type ammoReading struct{ tick, loaded int }

// ammoTimeline returns every loaded-rounds reading of each loadout slot object, in tick order.
func (r *Reader) ammoTimeline() map[uint64][]ammoReading {
	b := r.b
	slotOf := ammoSlotObjects(b)
	out := make(map[uint64][]ammoReading)
	for i := indexFrom(b, ammoLoaded, 9); i >= 0; i = indexFrom(b, ammoLoaded, i+1) {
		if b[i-9] != 0x23 || i+9 > len(b) {
			continue
		}
		object := slotOf[binary.LittleEndian.Uint64(b[i-8:])]
		if _, ok := r.slotObjects[object]; !ok {
			continue
		}
		tick := tickBefore(b, i)
		if tick < 0 {
			continue
		}
		out[object] = append(out[object], ammoReading{tick, int(binary.LittleEndian.Uint32(b[i+5:]))})
	}
	for k := range out {
		readings := out[k]
		sort.SliceStable(readings, func(x, y int) bool { return readings[x].tick < readings[y].tick })
	}
	return out
}

// readReloads lists reloads from the HUD channel.
func (r *Reader) readReloads(clock roundClock) {
	if len(r.slotObjects) == 0 {
		return
	}
	var ops []hudOp
	for _, e := range r.channel(HUDChannel) {
		ops = decodeHUD(r.b, e.Off, e.Off+e.Len, e.Tick, ops)
	}
	type interval struct {
		obj        uint64
		start, end int
	}
	var reloads []interval
	reloading := make(map[uint64]int) // slot object -> index in reloads while the flag is set
	for _, op := range ops {
		if op.hash != hudIsReloading || len(op.value) != 1 || (op.code != 0x22 && op.code != 0x23) {
			continue
		}
		if _, ok := r.slotObjects[op.obj]; !ok {
			continue
		}
		k, on := reloading[op.obj]
		switch {
		case op.value[0] != 0 && !on:
			reloading[op.obj] = len(reloads)
			reloads = append(reloads, interval{op.obj, op.tick, -1})
		case op.value[0] == 0 && on:
			reloads[k].end = op.tick
			delete(reloading, op.obj)
		}
	}
	if len(reloads) == 0 {
		return
	}
	ammo := r.ammoTimeline()
	grace := int(0.3 * r.tickRate())
	for _, iv := range reloads {
		so := r.slotObjects[iv.obj]
		p := r.PlayerIndexByUsername(so.owner)
		if p < 0 {
			continue
		}
		out := Reload{
			Username: so.owner, TeamIndex: r.Header.Players[p].TeamIndex, Slot: so.slot,
			Weapon: hashHex(so.item), WeaponName: WeaponName(so.item), Start: clock.time(iv.start),
			Before: -1, After: -1,
		}
		until := iv.end
		if iv.end >= 0 {
			end := clock.time(iv.end)
			out.End = &end
		} else {
			until = int(^uint(0) >> 2)
		}
		prev := -1
		for _, a := range ammo[iv.obj] {
			if a.tick > until+grace {
				break
			}
			if a.tick <= iv.start {
				out.Before = a.loaded
			} else if prev >= 0 && a.loaded > prev {
				out.Refilled = true
			}
			out.After = a.loaded
			prev = a.loaded
		}
		r.Reloads = append(r.Reloads, out)
	}
}
