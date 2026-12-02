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
		// Oryx's primary in a Y11S4 solo/duo round (magazine 7, reserve 43): of his two primaries only the SPAS-12
		// holds 7 shells (the T-5 SMG is a 30-round SMG).
		0x31ABCC90A: {"SPAS-12", "weapon"},
		// Frost's primary in 7 local Y11S2 rounds (magazine 8, reserve 41; 1 kill): her other primary, the 9mm C1,
		// is known, so this shotgun is the Super 90.
		0x31ABCC916: {"Super 90", "weapon"},
		// Gridlock's primary in 3 local Y11S2 rounds (magazine 60, reserve 180; 1 kill): her other primary, the F90
		// (36 rounds), is known, so this is the M249 SAW.
		0x271E615D87: {"M249 SAW", "weapon"},
		// Finka's primary in a solo Y11S4 custom round played with the SASG-12 picked (magazine 10, reserve 50);
		// her Spear .308 and 6P41 are known by other hashes.
		0x516BCDD8: {"SASG-12", "weapon"},
	} {
		if _, ok := weaponNames[hash]; !ok {
			weaponNames[hash] = info
		}
	}
	// Corrections to weapons_generated.go, which guessed these from pro loadouts. Keep them until the
	// generator is fixed, or a regeneration brings the wrong names back.
	for hash, info := range map[uint64]weaponInfo{
		// Fuze's gadget slot: named Ballistic Shield because the generator equated shield loadouts' gadget
		// with the shield, but Fuze carries it with the AK-12 too (5 local Y11S4 rounds). His gadget is the
		// Cluster Charge; the shield is his primary (0x573E569725).
		0x1F1E397950: {"Cluster Charge", "gadget"},
	} {
		weaponNames[hash] = info
	}
}
