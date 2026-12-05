package dissect

import "encoding/binary"

// The decompressed body is a prelude of blocks followed by channels ("sections"), each named by the
// CRC32 of "<Name>Channel". This framing was found by SorrowXXX/r6-rec-reverse (MIT, H-300 and H-110,
// format/stream.go); it is reimplemented here so decoders can read one channel's entries instead of
// scanning the whole body for byte patterns. See docs/format/overview.md#channels.
//
//	prelude: x blocks [u32 len][u32 0][len bytes]
//	block:   [u32 first tick][u32 last tick][u64 channel count], then that many channels
//	channel: [u32 hash][u64 key][u8 flag][u64 count], then count entries (flag 1 seen in TDM)
//	entry:   [u32 tick][u64 len][len bytes]
//
// Long rounds hold several blocks, so a channel hash can appear more than once (the block and 64-bit
// field reading is from SorrowXXX/r6-rec-reverse#2); empty channels are left out. Checked on 100 Y11S4
// rounds and 41 Y11S2/Y11S3 rounds.
const (
	EntityChannel       uint32 = 0xE3C4A520
	SoundChannel        uint32 = 0xD354FE63
	HUDChannel          uint32 = 0x0BDD8FA9
	FXChannel           uint32 = 0x3D6AEEF5
	ControllerChannel   uint32 = 0x35C4A4AC
	DecalChannel        uint32 = 0x6F97875F
	TimelineChannel     uint32 = 0x832DE4EE
	MarkerChannel       uint32 = 0xC1C2B926
	WorldChannel        uint32 = 0x1C78F6E3
	DeferredChannel     uint32 = 0x67425EBE
	CameraEffectChannel uint32 = 0xF43A4E01
)

// ChannelEntry is one entry of a channel: its payload is b[Off:Off+Len], written at Tick.
type ChannelEntry struct {
	Tick, Off, Len int
}

// channelSection is one run of a channel in the body.
type channelSection struct {
	Hash     uint32
	Off, End int
	Entries  []ChannelEntry
}

// frameChannels reads the prelude and the channels of a decompressed body. ok is false when the body
// does not follow the model exactly (older versions, a cut file).
func frameChannels(b []byte) (secs []channelSection, ok bool) {
	n := len(b)
	u32 := func(i int) uint32 { return binary.LittleEndian.Uint32(b[i:]) }
	p := 0
	for x := 1; x <= 64; x++ {
		if p+8 > n || u32(p+4) != 0 {
			return nil, false
		}
		l := int(u32(p))
		if l < 0 || p+8+l > n {
			return nil, false
		}
		p += 8 + l
		if secs, ok = walkBlocks(b, p); ok {
			return secs, true
		}
	}
	return nil, false
}

// walkBlocks reads blocks [u32 first tick][u32 last tick][u64 channel count] + channels to the end of b.
// Most rounds have one block; long ones (a 10-minute TDM round) have several.
func walkBlocks(b []byte, p int) ([]channelSection, bool) {
	n := len(b)
	u32 := func(i int) uint32 { return binary.LittleEndian.Uint32(b[i:]) }
	var secs []channelSection
	for p < n {
		if p+16 > n || u32(p+12) != 0 {
			return nil, false
		}
		cnt := int(u32(p + 8))
		if cnt < 1 || cnt > 64 {
			return nil, false
		}
		s, q, ok := walkChannels(b, p+16, cnt)
		if !ok {
			return nil, false
		}
		secs = append(secs, s...)
		p = q
	}
	return secs, len(secs) > 0
}

func walkChannels(b []byte, p, count int) ([]channelSection, int, bool) {
	n := len(b)
	u32 := func(i int) uint32 { return binary.LittleEndian.Uint32(b[i:]) }
	var secs []channelSection
	for k := 0; k < count; k++ {
		if p+21 > n || b[p+12] > 1 || u32(p+17) != 0 {
			return nil, 0, false
		}
		cnt := int(u32(p + 13))
		sc := channelSection{Hash: u32(p), Off: p}
		q := p + 21
		for i := 0; i < cnt; i++ {
			if q+12 > n {
				return nil, 0, false
			}
			l := int(u32(q + 4))
			if l < 0 || q+12+l > n || u32(q+8) != 0 {
				return nil, 0, false
			}
			sc.Entries = append(sc.Entries, ChannelEntry{Tick: int(u32(q)), Off: q + 12, Len: l})
			q += 12 + l
		}
		sc.End = q
		secs = append(secs, sc)
		p = q
	}
	return secs, p, true
}

// channel returns every entry of the channel with hash h, in file order (empty when the body does not
// frame or the channel is absent). The framing is computed once per reader.
func (r *Reader) channel(h uint32) []ChannelEntry {
	if !r.channelsFramed {
		r.channelsFramed = true
		var ok bool
		if r.channels, ok = frameChannels(r.b); !ok && r.container.version == 8 {
			r.setContainerErr(containerErr("the body does not frame as prelude and channel blocks"))
		}
	}
	var out []ChannelEntry
	for _, s := range r.channels {
		if s.Hash == h {
			out = append(out, s.Entries...)
		}
	}
	return out
}
