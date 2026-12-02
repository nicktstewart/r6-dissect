package dissect

import (
	"encoding/binary"
	"fmt"
	"strings"
)

// Character updates carry the state of the character's animation graph after the two animation bones
// (headMarker): groups of nodes,
//
//	[u16 a][u8 b][u8 n] then n nodes, then 00 00
//
// and each node is
//
//	0B [u32 type][u16 id][u64 graph handle][f32 × 3]   blend node (weights)
//	07 [u32 type][u16 id][u64 graph handle][u32][i32]  state node
//	04 [u32 type][36 bytes]
//
// The type hash names the node class (blend, state machine, …) and the id is the node in the operator's
// graph, so ids differ between operators. Melee swings are a group holding two blend nodes of type
// 75FC5A8B (see melee.go and docs/FORMAT.md, "Melee").

type animNode struct {
	tag  byte
	typ  uint32
	id   uint16
	data []byte // the payload after the handle (0B: 12 bytes, 07: 8 bytes, 04: 36 bytes)
}

type animGroup struct {
	a     uint16
	b     byte
	nodes []animNode
}

var animNodeSize = map[byte]int{0x0B: 27, 0x07: 23, 0x04: 41}

// animGroups parses the animation graph in the character update bytes [start, end). It returns nil
// when the update has no bones (short layouts) or the first group does not parse.
func animGroups(b []byte, start, end int) []animGroup {
	if end > len(b) {
		end = len(b)
	}
	// The bone marker can also occur earlier in the update (another bone list); the graph follows the
	// occurrence after which the groups parse.
	for k := indexIn(b, headMarker, start, end); k >= 0; k = indexIn(b, headMarker, k+1, end) {
		if g := animGroupsAt(b, k+1+41+41+2, end); g != nil {
			return g
		}
	}
	return nil
}

// animGroupsAt parses groups from p (after the two bones and two lead bytes).
func animGroupsAt(b []byte, p, end int) []animGroup {
	var groups []animGroup
	for p+4 <= end {
		n := int(b[p+3])
		if n == 0 {
			break
		}
		g := animGroup{a: binary.LittleEndian.Uint16(b[p:]), b: b[p+2]}
		q := p + 4
		ok := true
		for i := 0; i < n; i++ {
			if q >= end {
				ok = false
				break
			}
			size, known := animNodeSize[b[q]]
			if !known || q+size > end {
				ok = false
				break
			}
			nd := animNode{tag: b[q], typ: binary.LittleEndian.Uint32(b[q+1:])}
			if b[q] == 0x04 {
				nd.data = b[q+5 : q+size]
			} else {
				nd.id = binary.LittleEndian.Uint16(b[q+5:])
				nd.data = b[q+15 : q+size]
			}
			g.nodes = append(g.nodes, nd)
			q += size
		}
		if !ok {
			break
		}
		groups = append(groups, g)
		if q+2 > end || b[q] != 0 || b[q+1] != 0 {
			break
		}
		p = q + 2
	}
	return groups
}

func indexIn(b, sep []byte, start, end int) int {
	if start < 0 {
		start = 0
	}
	for i := start; i+len(sep) <= end; i++ {
		if b[i] == sep[0] && string(b[i:i+len(sep)]) == string(sep) {
			return i
		}
	}
	return -1
}

// animString writes the groups compactly for the research trace: groups "a.b:" separated by "|",
// nodes "tag:type:id" separated by ",", with the state nodes' i32 slot after a "/".
func animString(groups []animGroup) string {
	var sb strings.Builder
	for gi, g := range groups {
		if gi > 0 {
			sb.WriteByte('|')
		}
		fmt.Fprintf(&sb, "%d.%d:", g.a, g.b)
		for ni, nd := range g.nodes {
			if ni > 0 {
				sb.WriteByte(',')
			}
			fmt.Fprintf(&sb, "%X:%08X:%X", nd.tag, nd.typ, nd.id)
			if nd.tag == 0x07 && len(nd.data) == 8 {
				fmt.Fprintf(&sb, "/%d.%d", binary.LittleEndian.Uint32(nd.data), int32(binary.LittleEndian.Uint32(nd.data[4:])))
			}
		}
	}
	return sb.String()
}
