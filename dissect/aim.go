package dissect

import (
	"bytes"
	"encoding/binary"
	"math"
)

// cameraMarker starts the view (camera) block of a character update (Y11S2+):
//
//	01 A5 F3 B2 A5 01 00 00 00 [f32] [u32 mask] [fields by mask]
//
// Mask bit 0x2 puts the view rotation first: a full quaternion x, y, z, w whose local +Y axis is where
// the player looks (heading and pitch). Bit 0x8 adds an f32 after it, bits 0x40000 and 0x80000 lists
// and a property after that. The block is sent when the view changes (in about half of the updates),
// so the last value holds. See docs/FORMAT.md, "Aim".
//
// It replaces the head bone (headMarker): its two bones are animation bones whose rotations do not
// track the view; over 2,900 gun kills the head bone's heading was a median 15° from the victim (30%
// over 30°) where the body's was 1°, and its pitch was not correlated with the victim's height.
var cameraMarker = []byte{0x01, 0xA5, 0xF3, 0xB2, 0xA5, 0x01, 0x00, 0x00, 0x00}

const cameraMaskRotation = 0x2

// cameraAim reads the view rotation in the character update bytes [start, end) and returns its
// heading (degrees counterclockwise from +X) and pitch (degrees, up positive).
func cameraAim(b []byte, start, end int) ([2]float32, bool) {
	if end > len(b) {
		end = len(b)
	}
	if start >= end {
		return [2]float32{}, false
	}
	k := bytes.Index(b[start:end], cameraMarker)
	if k < 0 {
		return [2]float32{}, false
	}
	o := start + k + len(cameraMarker) + 4
	if o+4+16 > end || binary.LittleEndian.Uint32(b[o:])&cameraMaskRotation == 0 {
		return [2]float32{}, false
	}
	return aimOf(b, o+4)
}

// olderAim reads the view rotation of builds without cameraMarker (Y10S2 and Y10S3), from the same group of fields:
//
//	[u32 mask] [view quaternion, bit 0x2] [the same quaternion again, bit 0x4] [more fields]
//
// The second copy (r6-rec-reverse H-451) left the format by Y11S1; two equal unit quaternions after a mask with both
// bits are found without reading the groups before them.
func olderAim(b []byte, start, end int) ([2]float32, bool) {
	if end > len(b) {
		end = len(b)
	}
	for o := start; o+36 <= end; o++ {
		if b[o]&0x06 != 0x06 || b[o+3] != 0 || b[o+2] > 0x1F {
			continue
		}
		same := true
		for k := 0; k < 4 && same; k++ {
			p, q := float32At(b, o+4+4*k), float32At(b, o+20+4*k)
			same = p >= -1.01 && p <= 1.01 && p-q < 0.001 && q-p < 0.001 // also rejects NaN
		}
		if !same {
			continue
		}
		if a, ok := aimOf(b, o+4); ok {
			return a, true
		}
	}
	return earlyAim(b, start, end)
}

// earlyViewEnd follows the view in Y8S1 and Y8S2 movement updates, which send it once: [02 00][view quaternion] and
// this, in the first 100 bytes (after the position and the body's heading when the update has them).
var earlyViewEnd = []byte{0x01, 0xFF, 0xC4, 0x03, 0x42, 0x3C, 0x0F, 0x1A}

func earlyAim(b []byte, start, end int) ([2]float32, bool) {
	if start < 0 || start >= end {
		return [2]float32{}, false
	}
	k := bytes.Index(b[start:min(end, start+100)], earlyViewEnd)
	if k < 18 || b[start+k-18] != 2 || b[start+k-17] != 0 {
		return [2]float32{}, false
	}
	return aimOf(b, start+k-16)
}

// aimOf turns the quaternion at o into the heading and pitch of its +Y axis.
func aimOf(b []byte, o int) ([2]float32, bool) {
	x, y, z, w := float64(float32At(b, o)), float64(float32At(b, o+4)), float64(float32At(b, o+8)), float64(float32At(b, o+12))
	if n := x*x + y*y + z*z + w*w; !(n >= 0.98 && n <= 1.02) { // also rejects NaN
		return [2]float32{}, false
	}
	// second column of the rotation matrix: the rotated +Y axis
	fx, fy, fz := 2*(x*y-z*w), 1-2*(x*x+z*z), 2*(y*z+x*w)
	return [2]float32{
		float32(math.Atan2(fy, fx) * 180 / math.Pi),
		float32(math.Asin(math.Max(-1, math.Min(1, fz))) * 180 / math.Pi),
	}, true
}

// stanceMarker precedes the posture value in character updates: the hash 7C2DB2EC twice, and 60 bytes
// after its start (76 from Y11S4, see stanceOffsetFor) an f32 posture: 1 standing, 0 crouched, −1 prone (also a downed player, whose
// health state tells the two apart; see health.go), values in between while changing. Found and checked on pro rounds
// (docs/FORMAT.md, "Stance"): with the posture held, healthy players at −1 move at most 0.8 m/s
// (prone crawl), downed ones 0.6 m/s, at 0 at most 3.6 m/s, at 1 at most 4.8 m/s; at headshot kills the
// killer's eye height implied by the exact view pitch is a median 1.12 m when crouched against 1.58 m
// when both stand.
var stanceMarker = []byte{0xEC, 0xB2, 0x2D, 0x7C, 0xEC, 0xB2, 0x2D, 0x7C}

// stanceOffsetFor returns where the posture sits after the marker's start: 60 bytes through Y11S3, 76 from
// Y11S4. Of the f32 fields after the marker, these are the only ones that always read within ±1 with mostly
// exact 1, 0 or −1 (Y11S3 pro round: 31 733 updates, 77 % 1, 14 % 0, 3 % −1; Y11S4 ranked round: 42 849
// updates, 71 % 1, 22 % 0, 2 % −1).
func stanceOffsetFor(code int) int {
	if code >= Y11S4 {
		return 76
	}
	return 60
}

// characterStance reads the posture in the character update bytes [start, end), offset bytes after the
// marker's start (stanceOffsetFor).
func characterStance(b []byte, start, end, offset int) (float32, bool) {
	if end > len(b) {
		end = len(b)
	}
	if start >= end {
		return 0, false
	}
	k := bytes.Index(b[start:end], stanceMarker)
	if k < 0 || start+k+offset+4 > end {
		return 0, false
	}
	v := float32At(b, start+k+offset)
	if !(v >= -1.01 && v <= 1.01) { // also rejects NaN
		return 0, false
	}
	return v, true
}
