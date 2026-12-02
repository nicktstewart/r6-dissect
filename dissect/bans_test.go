package dissect

import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"testing"
)

// Entries copied from a Y11S2 custom game round (Match-2026-07-06_20-13-55-24040-R01).
const (
	banKaidHex = "22b36f6a4a0100222113a479089efe9c8d2500000022d0c0fa82010022161764d208ffffffffffffffff26161764d2000000000026161764d2010000000100221a3235830800000000000000001a3283b21ac15205f0000000002076eeff23c15205f000000000da6914d50880fe9c8d2500000023ed5205f00000000018ffca5e0402000000222e61a2a90401000000226039d5b504"
	// player record entry (Alibi): same layout, no group property
	playerAlibiHex = "22b36f6a4a0100222113a47908841330421800000022d0c0fa82010022161764d208ffffffffffffffff26161764d2000000000026161764d2010000000100221a3235830800000000000000001a3283b21a117b05f0000000002076eeff23117b05f000000000da6914d50874c132501c0000002366ca04f0000000008074157704060000001a977dec491bca04f000000000ed2c64"
	// attacker operator swap (Twitch): same layout, no group property
	swapTwitchHex = "22b36f6a4a0101222113a4790874d3d17d0600000022d0c0fa82010022161764d208ffffffffffffffff26161764d2000000000026161764d2010000000100221a3235830800000000000000001a3283b21af10805f0000000002076eeff23f10805f000000000da6914d5089fb7104f000000001bb8ca04f000000000b62a2fc75e3705f0000000007882de671b5e3705f000000000"
)

func mustHex(t *testing.T, s string) []byte {
	t.Helper()
	b, err := hex.DecodeString(s)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func readBansFrom(t *testing.T, buf []byte, roles [2]TeamRole) *Reader {
	t.Helper()
	r := &Reader{b: buf}
	r.Header.Teams[0].Role = roles[0]
	r.Header.Teams[1].Role = roles[1]
	for i := 0; ; {
		j := bytes.Index(buf[i:], banIndicator)
		if j < 0 {
			break
		}
		r.offset = i + j + len(banIndicator)
		if err := readBanEntry(r); err != nil {
			t.Fatal(err)
		}
		i += j + 1
	}
	r.finalizeBans()
	return r
}

func TestReadBanEntry(t *testing.T) {
	pad := make([]byte, 64)
	ban := mustHex(t, banKaidHex)
	far := make([]byte, banClusterGap+1)
	var buf []byte
	buf = append(buf, mustHex(t, playerAlibiHex)...)
	buf = append(buf, pad...)
	buf = append(buf, ban...)
	buf = append(buf, pad...)
	buf = append(buf, ban...) // duplicate in the same list
	buf = append(buf, far...)
	buf = append(buf, ban...) // second copy of the list near the end of the file
	buf = append(buf, mustHex(t, swapTwitchHex)...)
	buf = append(buf, pad...)

	r := readBansFrom(t, buf, [2]TeamRole{Attack, Defense})
	if len(r.Bans) != 1 {
		t.Fatalf("expected 1 ban, got %d: %+v", len(r.Bans), r.Bans)
	}
	b := r.Bans[0]
	if b.Operator != Kaid {
		t.Errorf("operator = %v, want Kaid", b.Operator)
	}
	if b.Role != Defense {
		t.Errorf("role = %v, want Defense", b.Role)
	}
	if b.TeamIndex != 0 {
		t.Errorf("teamIndex = %d, want 0 (attacking team bans defenders)", b.TeamIndex)
	}
	if b.PortraitID != 161289666206 {
		t.Errorf("portraitID = %d", b.PortraitID)
	}
}

func TestReadBanEntryIgnoresPlayersAndSwaps(t *testing.T) {
	var buf []byte
	buf = append(buf, mustHex(t, playerAlibiHex)...)
	buf = append(buf, mustHex(t, swapTwitchHex)...)
	buf = append(buf, make([]byte, 64)...)
	r := readBansFrom(t, buf, [2]TeamRole{Attack, Defense})
	if len(r.Bans) != 0 {
		t.Fatalf("expected no bans, got %+v", r.Bans)
	}
}

func TestBanJSON(t *testing.T) {
	isNew := true
	out, err := json.Marshal(Ban{Operator: Kaid, PortraitID: 1, Role: Defense, TeamIndex: 1, NewThisRound: &isNew})
	if err != nil {
		t.Fatal(err)
	}
	want := `{"operator":{"name":"Kaid","id":161289666230},"portraitID":1,"role":"Defense","teamIndex":1,"newThisRound":true}`
	if string(out) != want {
		t.Errorf("got %s\nwant %s", out, want)
	}
	out, _ = json.Marshal(Ban{PortraitID: 2, Role: Defense, TeamIndex: -1})
	if want := `{"operator":{"name":"Unknown","id":0},"portraitID":2,"role":"Defense","teamIndex":-1}`; string(out) != want {
		t.Errorf("got %s\nwant %s", out, want)
	}
}

func TestBanOperatorLookup(t *testing.T) {
	r := &Reader{}
	if op := r.banOperator(Ban{PortraitID: 456757348567}); op != Noor {
		t.Errorf("Noor by portrait = %v", op)
	}
	if op := r.banOperator(Ban{PortraitID: 1, RoleImageID: 448296648641}); op != Noor {
		t.Errorf("Noor by role image = %v", op)
	}
	// a changed portrait id is learned from a player in the round
	r.Header.Players = []Player{{Operator: Kaid, RolePortrait: 999}}
	if op := r.banOperator(Ban{PortraitID: 999}); op != Kaid {
		t.Errorf("header fallback = %v", op)
	}
	if op := (&Reader{}).banOperator(Ban{PortraitID: 999}); op != 0 {
		t.Errorf("unknown id = %v, want 0", op)
	}
}

func roundWithBans(roles [2]TeamRole, bans ...Ban) *Reader {
	r := &Reader{Bans: bans}
	r.Header.Teams[0].Role = roles[0]
	r.Header.Teams[1].Role = roles[1]
	return r
}

func TestMatchBans(t *testing.T) {
	first := [2]TeamRole{Attack, Defense}
	swapped := [2]TeamRole{Defense, Attack}
	kaid := Ban{Operator: Kaid, PortraitID: 1, Role: Defense, TeamIndex: 0}
	mira := Ban{Operator: Mira, PortraitID: 2, Role: Defense, TeamIndex: 0}
	kaidAfterSwap := Ban{Operator: Kaid, PortraitID: 1, Role: Defense, TeamIndex: 1}
	rounds := []*Reader{
		roundWithBans(first, kaid),
		roundWithBans(first, kaid, mira),
		roundWithBans(swapped, kaidAfterSwap),
	}
	got := matchBans(rounds)
	check := func(round, i int, wantNew bool, wantTeam int) {
		t.Helper()
		b := got[round][i]
		if b.NewThisRound == nil || *b.NewThisRound != wantNew || b.TeamIndex != wantTeam {
			t.Errorf("round %d ban %d: new=%v team=%d, want new=%v team=%d", round, i, b.NewThisRound, b.TeamIndex, wantNew, wantTeam)
		}
	}
	check(0, 0, true, 0)
	check(1, 0, false, 0)
	check(1, 1, true, 0)
	check(2, 0, true, 1) // list is rebuilt at the side swap
}
