package dissect

import (
	"strings"
	"testing"
)

// spaced decodes hex written with spaces, as the bytes are shown in docs/FORMAT.md.
func spaced(t *testing.T, s string) []byte { return mustHex(t, strings.ReplaceAll(s, " ", "")) }

// Character slot entries after a player ID, as seen in Y11S3 and Y11S4 ranked replays.
func TestCharacterSlotLayouts(t *testing.T) {
	tests := []struct {
		name   string
		entry  string
		layout slotLayout
		want   uint64
		ok     bool
	}{
		{"Y11S3 defender", "39 04 01 01 ff 7f d5 27 f0 00 00 00 00", slotLayoutClassic, 0xF027D57F, true},
		{"Y11S3 attacker", "21 04 ff 69 d7 27 f0 00 00 00 00", slotLayoutClassic, 0xF027D769, true},
		{"Y11S3 drone slot is not a character", "f9 01 04 00 ff 09 04 69 d7 27 f0 00 00 00 00", slotLayoutClassic, 0, false},
		{"Y11S4 defender", "39 01 04 01 ff a9 7b 04 f0 00 00 00 00", slotLayoutY11S4, 0xF0047BA9, true},
		{"Y11S4 attacker", "21 01 ff 4b 7c 04 f0 00 00 00 00", slotLayoutY11S4, 0xF0047C4B, true},
		{"Y11S4 with the 8-byte field", "39 05 00 00 ff ba f4 39 3f 94 80 93 bc af 7c 04 f0 00 00 00 00", slotLayoutY11S4, 0xF0047CAF, true},
		{"Y11S4 mask 00 carries a drone", "79 00 01 00 ff 4b 7c 04 f0 00 00 00 00", slotLayoutY11S4, 0, false},
		{"Y11S4 entry read as Y11S3", "39 01 04 01 ff a9 7b 04 f0 00 00 00 00", slotLayoutClassic, 0, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, ok := characterSlot(spaced(t, tt.entry), 0, tt.layout)
			if ok != tt.ok || got != tt.want {
				t.Fatalf("characterSlot = %#x, %v; want %#x, %v", got, ok, tt.want, tt.ok)
			}
		})
	}
}

// The player slot record that names a player ID: `23 [slot]` through Y11S3, `1B [slot] 4C5091CE ...` in Y11S4.
func TestSlotOfPlayerProp(t *testing.T) {
	y11s3 := spaced(t, "23 21 6c 27 f0 00 00 00 00 ee d4 45 c8 08 2d 96 a9 a3 a1 e6 3e 62")
	if slot, ok := slotOfPlayerProp(y11s3, 9); !ok || slot != 0xF0276C21 {
		t.Fatalf("Y11S3: %#x, %v", slot, ok)
	}
	y11s4 := spaced(t, "1b 66 17 05 f0 00 00 00 00 4c 50 91 ce 00 00 00 00 00 00 00 00 00 00 00 00 22 ee d4 45 c8 08 bc 3b f3 a6 6f e8 29 b9")
	if slot, ok := slotOfPlayerProp(y11s4, 26); !ok || slot != 0xF0051766 {
		t.Fatalf("Y11S4: %#x, %v", slot, ok)
	}
	// A Y11S4 flex record with one more property (5C23374C) before the prefix.
	extra := spaced(t, "1b 73 0e 06 f0 00 00 00 00 4c 37 23 5c 00 00 00 00 00 00 00 00 00 00 00 00 1a 4c 50 91 ce 00 00 00 00 00 00 00 00 00 00 00 00 22 ee d4 45 c8 08 d9 20 82 22 db e5 71 32")
	if slot, ok := slotOfPlayerProp(extra, 43); !ok || slot != 0xF0060E73 {
		t.Fatalf("Y11S4 with an extra property: %#x, %v", slot, ok)
	}
	if _, ok := slotOfPlayerProp(spaced(t, "00 00 00 00 00 00 00 00 00 00 ee d4 45 c8 08 00 00 00 00 00 00 00 00"), 10); ok {
		t.Fatal("matched a player ID property outside a slot record")
	}
}

func TestY11S4Names(t *testing.T) {
	if w := weaponNames[0x68C17C144A]; w.Name != "MBZ-19" {
		t.Fatalf("MBZ-19: %+v", w)
	}
	if w := weaponNames[0x6A7F5AD68A]; w.Name != "E-HEAL Monitor" {
		t.Fatalf("E-HEAL Monitor: %+v", w)
	}
	for hash, name := range map[uint64]string{0x1D9C30EE48: "Mx4 Storm", 0x1F1E3978F6: "Prisma", 0x91D79A2E8: "USP40", 0x31ABCC90A: "SPAS-12", 0x1F1E397950: "Cluster Charge", 0x31ABCC916: "Super 90", 0x271E615D87: "M249 SAW", 0x516BCDD8: "SASG-12"} {
		if weaponNames[hash].Name != name {
			t.Fatalf("%#x: %+v", hash, weaponNames[hash])
		}
	}
	if WeaponClass("Mx4 Storm") != "SMG" || WeaponClass("USP40") != "pistol" {
		t.Fatal("Mx4 Storm / USP40 class")
	}
	if WeaponClass("MBZ-19") != "SMG" {
		t.Fatal("MBZ-19 class")
	}
	if OregonY11.String() != "OregonY11" || KanalY11.String() != "KanalY11" || OutbackY11.String() != "OutbackY11" {
		t.Fatal(OregonY11.String())
	}
	if RankedSoloDuo.String() != "RankedSoloDuo" {
		t.Fatal(RankedSoloDuo.String())
	}
}
