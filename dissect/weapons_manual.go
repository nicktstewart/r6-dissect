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
		// Alibi's primary in 4 local Y11S4 rounds (Oregon, Coastline; magazine 30, reserve 150; 3 kills) and in
		// older local ranked rounds (Y11S2, Y11S3): of
		// her two primaries the ACS12 is known by another hash (reserve 90), so this is the Mx4 Storm.
		0x1D9C30EE48: {"Mx4 Storm", "weapon"},
		// Alibi's gadget slot in the same 4 rounds: Prisma (her only gadget).
		0x1F1E3978F6: {"Prisma", "gadget"},
		// Brava's secondary in a Y11S4 flex round (magazine 12, reserve 84): of her two secondaries the Super
		// Shorty is known (magazine 3), so this is the USP40.
		0x91D79A2E8: {"USP40", "weapon"},
	} {
		if _, ok := weaponNames[hash]; !ok {
			weaponNames[hash] = info
		}
	}
}
