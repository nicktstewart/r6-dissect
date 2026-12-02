package dissect

import (
	"encoding/binary"
	"testing"
)

// animRecord builds a character-update tail: the two bones, two lead bytes and the given groups.
func animRecord(groups ...[]byte) []byte {
	b := []byte{0x02}
	bone := func(hash uint32) []byte {
		x := make([]byte, 41)
		binary.LittleEndian.PutUint32(x[1:], hash)
		return x
	}
	b = append(b, bone(0x58988870)...)
	b = append(b, bone(0x9B14362C)...)
	b = append(b, 0x01, 0x01)
	for _, g := range groups {
		b = append(b, g...)
		b = append(b, 0, 0)
	}
	return append(b, 0, 0, 0, 0)
}

func animGroupBytes(a uint16, bb byte, nodes ...[]byte) []byte {
	g := []byte{byte(a), byte(a >> 8), bb, byte(len(nodes))}
	for _, n := range nodes {
		g = append(g, n...)
	}
	return g
}

func stateNode(typ uint32, id uint16, slot uint32) []byte {
	n := make([]byte, 23)
	n[0] = 0x07
	binary.LittleEndian.PutUint32(n[1:], typ)
	binary.LittleEndian.PutUint16(n[5:], id)
	binary.LittleEndian.PutUint32(n[7:], 0xF00F1D3E)
	binary.LittleEndian.PutUint32(n[19:], slot)
	return n
}

func blendNode(typ uint32, id uint16) []byte {
	n := make([]byte, 27)
	n[0] = 0x0B
	binary.LittleEndian.PutUint32(n[1:], typ)
	binary.LittleEndian.PutUint16(n[5:], id)
	binary.LittleEndian.PutUint32(n[7:], 0xF00F1D3E)
	return n
}

func TestMeleeFlags(t *testing.T) {
	idle := animRecord(
		animGroupBytes(0, 1, blendNode(0x6FA387E3, 0xE6), blendNode(0xFB24C4BB, 0xE6)),
		animGroupBytes(1, 0, stateNode(0xB675F36C, 2, 0xFFFFFF01), stateNode(0x75F94D30, 2, 0xFFFFFF04)),
	)
	g := animGroups(idle, 0, len(idle))
	if len(g) != 2 {
		t.Fatalf("idle: %d groups", len(g))
	}
	if arms, body := meleeFlags(g); arms || body {
		t.Errorf("idle read as a swing: arms %v body %v", arms, body)
	}
	swing := animRecord(
		animGroupBytes(0, 1, blendNode(0x6FA387E3, 0xE6), blendNode(0xFB24C4BB, 0xE6)),
		animGroupBytes(1, 0, stateNode(0x75F94D30, 1, 0xFFFFFF0B)),
		animGroupBytes(1, 0, stateNode(0xB675F36C, 3, 0xFFFFFF0A)),
		animGroupBytes(3, 0, stateNode(0xB675F36C, 0x120, 0xFFFFFF02)),
		animGroupBytes(2, 1, blendNode(0x75FC5A8B, 0xE0), blendNode(0x75FC5A8B, 0xB2)),
	)
	if arms, body := meleeFlags(animGroups(swing, 0, len(swing))); !arms || !body {
		t.Errorf("swing: arms %v body %v", arms, body)
	}
	// a coincidental bone marker earlier in the update: the graph after the real one is read
	early := append(append([]byte{0x02, 0x00, 0x70, 0x88, 0x98, 0x58, 0xFF}, make([]byte, 120)...), swing...)
	if arms, _ := meleeFlags(animGroups(early, 0, len(early))); !arms {
		t.Error("graph after a coincidental bone marker not read")
	}
}
