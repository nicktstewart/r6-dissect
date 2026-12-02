package dissect

import (
	"bytes"
	"encoding/hex"
	"os"
	"strings"
	"testing"
)

// testdata/loadout_smoke.hex holds three byte ranges of a Y11S3 pro round (APAC North, Dplus KIA v
// Kinotrope, game 3 R01): Aokayu.KN's player name record, the inventory with its slots (defender: the
// slots use the 1A link form) and the primary slot's ammo object.
func TestReadLoadouts(t *testing.T) {
	raw, err := os.ReadFile("testdata/loadout_smoke.hex")
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	for _, line := range strings.Fields(string(raw)) {
		b, err := hex.DecodeString(line)
		if err != nil {
			t.Fatal(err)
		}
		buf.Write(b)
		buf.Write(make([]byte, 16))
	}
	r := &Reader{b: buf.Bytes()}
	r.Header.Players = []Player{{Username: "Aokayu.KN", Operator: Smoke}}
	r.readLoadouts()
	l := r.Header.Players[0].Loadout
	if l == nil {
		t.Fatal("no loadout")
	}
	want := map[string]*LoadoutItem{"primary": l.Primary, "secondary": l.Secondary, "gadget": l.Gadget,
		"secondaryGadget": l.SecondaryGadget}
	hashes := map[string]string{"primary": "516BCDB4", "secondary": "516BCD48", "gadget": "1F1E3979B0",
		"secondaryGadget": "1F1E397D32"}
	for slot, h := range hashes {
		if want[slot] == nil || want[slot].Hash != h {
			t.Errorf("%s = %+v, want %s", slot, want[slot], h)
		}
	}
	if l.Drone != nil {
		t.Errorf("defender drone = %+v", l.Drone)
	}
	if p := l.Primary; p.Name != "M590A1" || p.Magazine != 7 || p.Loaded != 7 || p.Reserve != 43 {
		t.Errorf("primary = %+v, want M590A1 7/7/43", p)
	}
	if l.SlotOf("516BCD48") != SlotSecondary || l.SlotOf("43DB0502E3") != "" {
		t.Error("SlotOf")
	}
	if WeaponName(0x1F1E3979B0) != "Remote Gas Grenade" || WeaponName(0x516BCD48) != "SMG-11" {
		t.Error("WeaponName")
	}
}
