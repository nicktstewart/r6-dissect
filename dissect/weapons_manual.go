package dissect

// Items added by hand from local replays, until the next regeneration of weapons_generated.go (which
// counts pro rounds) covers them. Each was read from the loadout of the operators who carry it.
func init() {
	for hash, info := range map[uint64]weaponInfo{
		// Y11S4: new SMG for Jäger, Warden and Thunderbird (magazine 64, reserve 127); seen as their primary
		// and in their kill feed rows in a local Y11S4 ranked match on Border.
		0x68C17C144A: {"MBZ-19", "weapon"},
		// Y11S4: Doc's rework replaced the Stim Pistol with the E-HEAL Monitor (remote heals and revives).
		0x6A7F5AD68A: {"E-HEAL Monitor", "gadget"},
	} {
		if _, ok := weaponNames[hash]; !ok {
			weaponNames[hash] = info
		}
	}
}
