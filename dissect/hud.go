package dissect

import "encoding/binary"

// The HUD channel (HUDChannel) replicates the view models of the in-game HUD as property operations,
// in the same record family as the game-events objects (docs/format/overview.md#replicated-objects-in-the-game-events-channel).
// An entry is
//
//	[u8 k] k × ([u32 len] lots)
//	lot: 18 [u64 root][u32 class][u32 n] n ops      or      19 [u64 receiver][u64 root][u32 class][u32 n] n ops
//	op:  22 [u32 hash][u8 len][value]                 set a property of the current object
//	     23 [u64 object][u32 hash][u8 len][value]     the same on an explicit object, which becomes current
//	     26 [u32 hash][u32 index][u8 len][value]      list element
//	     1A [u32 hash][u64 ref][u32 class]            reference
//	     1B [u64 object][u32 hash][u64 ref][u32 class]
//	     1E [u32 hash][u32 index][u64 ref][u32 class] list element reference
//
// The current object starts as the lot's root. The framing is from SorrowXXX/r6-rec-reverse#2 (MIT,
// format/hud.go), reimplemented here.

type hudOp struct {
	tick  int
	obj   uint64
	code  byte
	hash  uint32
	value []byte
	ref   uint64
}

// hudReader is a bounds-checked little-endian reader over b[p:e].
type hudReader struct {
	b    []byte
	p, e int
	bad  bool
}

func (c *hudReader) need(n int) bool {
	if c.bad || n < 0 || c.p+n > c.e {
		c.bad = true
		return false
	}
	return true
}

func (c *hudReader) u8() int {
	if !c.need(1) {
		return 0
	}
	c.p++
	return int(c.b[c.p-1])
}

func (c *hudReader) u32() uint32 {
	if !c.need(4) {
		return 0
	}
	c.p += 4
	return binary.LittleEndian.Uint32(c.b[c.p-4:])
}

func (c *hudReader) u64() uint64 {
	if !c.need(8) {
		return 0
	}
	c.p += 8
	return binary.LittleEndian.Uint64(c.b[c.p-8:])
}

func (c *hudReader) bytes(n int) []byte {
	if !c.need(n) {
		return nil
	}
	c.p += n
	return c.b[c.p-n : c.p]
}

// decodeHUD appends the operations of the HUD entry b[p:e] to out. An entry that does not read exactly
// adds nothing.
func decodeHUD(b []byte, p, e, tick int, out []hudOp) []hudOp {
	n0 := len(out)
	c := &hudReader{b: b, p: p, e: e}
	k := c.u8()
	for ch := 0; ch < k && !c.bad; ch++ {
		l := int(c.u32())
		if !c.need(l) {
			break
		}
		end := c.p + l
		for c.p < end && !c.bad {
			out = decodeHUDLot(c, end, tick, out)
		}
		if c.p != end {
			c.bad = true
		}
	}
	if c.bad || c.p != e {
		return out[:n0]
	}
	return out
}

func decodeHUDLot(c *hudReader, end, tick int, out []hudOp) []hudOp {
	saved := c.e
	c.e = end
	defer func() { c.e = saved }()
	switch c.u8() {
	case 0x18:
	case 0x19:
		c.u64()
	default:
		c.bad = true
		return out
	}
	cur := c.u64()
	c.u32()
	n := int(c.u32())
	for i := 0; i < n && !c.bad; i++ {
		op := hudOp{tick: tick, code: byte(c.u8())}
		switch op.code {
		case 0x22:
			op.hash = c.u32()
			op.value = c.bytes(c.u8())
		case 0x23:
			cur = c.u64()
			op.hash = c.u32()
			op.value = c.bytes(c.u8())
		case 0x26:
			op.hash = c.u32()
			c.u32()
			op.value = c.bytes(c.u8())
		case 0x1A:
			op.hash = c.u32()
			op.ref = c.u64()
			c.u32()
		case 0x1B:
			cur = c.u64()
			op.hash = c.u32()
			op.ref = c.u64()
			c.u32()
		case 0x1E:
			op.hash = c.u32()
			c.u32()
			op.ref = c.u64()
			c.u32()
		default:
			c.bad = true
		}
		if c.bad {
			return out
		}
		op.obj = cur
		out = append(out, op)
	}
	return out
}
