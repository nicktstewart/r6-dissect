package dissect

import (
	"bytes"
	"encoding/binary"
	"math"
	"os"
)

// Character updates carry the character's animation variables as one table (the "animation blob"):
//
//	[u16 len1][u32 schema][u16 len2][variables …]
//
// The schema hash names the layout, which changes every season. Offsets below count from the schema hash.
// The table, the schemas and the field offsets are from SorrowXXX/r6-rec-reverse#2 (MIT, format/entity.go:
// AnimSchemas, DecodeActorPosture, DecodeY11S3DeathReaction), reimplemented here. That code finds the table
// only after the marker 0C B2 B9 4C, which precedes it in under 1 % of updates; the same table without the
// marker is in 99.7 % of character updates, and the stance marker (stanceMarker) sits inside it, 188
// bytes after the schema hash in Y11S3 and Y11S4. See docs/format/entities.md#posture.
type animSchema struct {
	hash       uint32
	len1, len2 uint16
	stance     int // where the stance marker starts
	pitch      int // f32 ground aim pitch, degrees (valid on the ground)
	state      int // u32 movement state (postureStates)
	lean       int // f32 lean target: −90, 0, +90 (left and right in the reference; not verified)
	adsBlend   int // f32 aim-down-sights blend 0..1
	adsBool    int // u32 aiming down sights
	gait       int // u32 gait 0 idle … 4 sprint, 5 airborne or dead
	standing   int // f32 1 standing, 0 crouched, −1 prone, in the older schemas (0: characterStance reads it)
	// The hit that killed the character, set when the state turns dead (deathHit*).
	hitDamage, hitSide, hitZone int
}

// animSchemas lists the schemas this parser decodes: Y11S3 and Y11S4, validated on local rounds. The
// reference lists seven earlier ones (Y8S1–Y11S2); no Y11S2 table was found in local Y11S2 rounds.
var animSchemas = map[uint32]animSchema{
	0x2405010A: {hash: 0x2405010A, len1: 722, len2: 694, stance: 188, pitch: 224, state: 64, lean: 136, adsBlend: 484, adsBool: 348, gait: 144,
		hitDamage: 44, hitSide: 56, hitZone: 60},
	0x1DA01F18: {hash: 0x1DA01F18, len1: 726, len2: 698, stance: 188, pitch: 232, state: 100, lean: 152, adsBlend: 468, adsBool: 352, gait: 156,
		hitDamage: 48, hitSide: 60, hitZone: 64},
}

// olderSchemas are the tables of Y10S2 to Y11S1, found by their length and hash: the stance marker is elsewhere in them
// or split. Offsets are from r6-rec-reverse's AnimSchemas (H-401, H-453), checked on local rounds of Y10S2 to Y11S1
// (every field keeps to its few values); Y10S2's own table, which that list lacks, was found by the same values. Where the
// killing hit sits in them is not known.
var olderSchemas = []animSchema{
	{hash: 0x42D554AB, len1: 721, len2: 693, standing: 236, pitch: 216, state: 104, lean: 180, adsBlend: 476, adsBool: 344, gait: 184}, // Y10S4 to Y11S1
	{hash: 0x33F3D4A0, len1: 709, len2: 681, standing: 240, pitch: 216, state: 100, lean: 132, adsBlend: 460, adsBool: 336, gait: 128}, // Y10S3 to Y10S4, no local round
	{hash: 0x37D9254C, len1: 705, len2: 677, standing: 240, pitch: 216, state: 96, lean: 172, adsBlend: 476, adsBool: 336, gait: 176},  // Y10S3
	{hash: 0xD93BBC7D, len1: 698, len2: 670, standing: 240, pitch: 216, state: 92, lean: 192, adsBlend: 468, adsBool: 336, gait: 184},  // Y10S2
}

// olderBlob is animBlob for olderSchemas.
func olderBlob(b []byte, start, end int) (int, animSchema) {
	var key [6]byte
	for _, sc := range olderSchemas {
		binary.LittleEndian.PutUint16(key[:], sc.len1)
		binary.LittleEndian.PutUint32(key[2:], sc.hash)
		if k := bytes.Index(b[start:end], key[:]); k >= 0 {
			if h := start + k + 2; h+int(sc.len1) <= end && binary.LittleEndian.Uint16(b[h+4:]) == sc.len2 {
				return h, sc
			}
		}
	}
	return -1, animSchema{}
}

// blobStance reads the posture (characterStance) from a table of olderSchemas.
func blobStance(b []byte, h int, sc animSchema) (float32, bool) {
	v := float32At(b, h+sc.standing)
	return v, v >= -1.01 && v <= 1.01
}

// postureStates names the movement state values, checked on Y11S3 and Y11S4 rounds (docs/format/entities.md#posture).
// The reference names 6 "interact" and has no 1; here 6 is read after every death and 1 during every
// defuser disable and short gadget interactions.
var postureStates = map[uint32]string{
	1:  "interact",
	2:  "ladder",
	4:  "vault",
	5:  "phone",
	6:  "dead",
	7:  "downed",
	12: "rappel",
	14: "revive",
}

type posture struct {
	state    uint32
	gait     uint32
	lean     int // −1 left, 0, +1 right
	ads      bool
	adsBlend float32
	pitch    float32
	hasPitch bool
}

// animBlob returns the offset of the schema hash of the animation table in the character update bytes
// [start, end), found through the stance marker, or −1.
func animBlob(b []byte, start, end int) (int, animSchema) {
	if end > len(b) {
		end = len(b)
	}
	if start >= end {
		return -1, animSchema{}
	}
	k := bytes.Index(b[start:end], stanceMarker)
	if k < 0 {
		return olderBlob(b, start, end)
	}
	s := start + k
	for _, sc := range animSchemas {
		h := s - sc.stance
		if h-2 < start || h+int(sc.len1) > end {
			continue
		}
		if binary.LittleEndian.Uint32(b[h:]) == sc.hash && binary.LittleEndian.Uint16(b[h-2:]) == sc.len1 &&
			binary.LittleEndian.Uint16(b[h+4:]) == sc.len2 {
			return h, sc
		}
	}
	return olderBlob(b, start, end)
}

// decodePosture reads the posture variables of the table at h (the schema hash).
func decodePosture(b []byte, h int, sc animSchema) posture {
	le := binary.LittleEndian
	p := posture{state: le.Uint32(b[h+sc.state:]), gait: le.Uint32(b[h+sc.gait:])}
	if ln := float64(float32At(b, h+sc.lean)); ln <= -45 {
		p.lean = -1
	} else if ln >= 45 {
		p.lean = 1
	}
	if a := float32At(b, h+sc.adsBlend); a >= -0.05 && a <= 1.05 {
		p.adsBlend = float32(math.Max(0, math.Min(1, float64(a))))
	}
	p.ads = le.Uint32(b[h+sc.adsBool:]) != 0
	if v := float32At(b, h+sc.pitch); p.state == 0 && v >= -90.5 && v <= 90.5 {
		p.pitch, p.hasPitch = v, true
	}
	return p
}

// postureDead is the movement state of a dead character (every death in 141 Y11S4 rounds).
const postureDead = 6

// PostureChange is a character's posture from Tick until the next change: State the movement state
// when not plainly on foot (ladder, vault, phone: using a drone or camera, interact, rappel, revive,
// downed, dead), Gait 0 idle (omitted), 1 slow, 2 walk, 3 run, 4 sprint, 5 airborne or dead, Lean −1 or
// +1 while leaning (left and right in the reference's naming; the direction is not verified) and ADS
// while aiming down sights.
type PostureChange struct {
	EntityTime
	State string `json:"state,omitempty"`
	Gait  int    `json:"gait,omitempty"`
	Lean  int    `json:"lean,omitempty"`
	ADS   bool   `json:"ads,omitempty"`
	Life  int    `json:"life,omitempty"` // the life (PlayerMovement.Lives), Team Deathmatch only
}

type postureAt struct {
	tick   int
	p      posture
	entity uint64 // the body read
}

// attachPostures turns each track's posture readings into changes: readings whose tick exceeds a later
// one's are dropped (the opening snapshot's wrong ticks, as for samples), and with a death tick the list
// ends there. A track with lives (Team Deathmatch) numbers each change with its body's life, and each
// life's changes end at its death.
func attachPostures(tracks map[uint64]*PlayerMovement, readings map[uint64][]postureAt, clock roundClock) {
	trim := os.Getenv("R6_KEEP_AFTER_DEATH") != "1"
	for key, track := range tracks {
		list := readings[key]
		keep := make([]bool, len(list))
		least := int(^uint(0) >> 1)
		for k := len(list) - 1; k >= 0; k-- {
			keep[k] = list[k].tick <= least
			least = min(least, list[k].tick)
		}
		var last PostureChange
		for k, x := range list {
			if !keep[k] {
				continue
			}
			life := 0
			if track.Lives != nil {
				for _, l := range track.Lives {
					if l.Entity == x.entity {
						life = l.Life
						if trim && l.DeathTick > 0 && x.tick > l.DeathTick {
							life = -1
						}
					}
				}
				if life < 0 {
					continue
				}
			} else if trim && track.DeathTick > 0 && x.tick > track.DeathTick {
				continue
			}
			c := PostureChange{State: postureStates[x.p.state], Gait: int(x.p.gait), Lean: x.p.lean, ADS: x.p.ads, Life: life}
			if len(track.Postures) > 0 && c == last {
				continue
			}
			last = c
			c.EntityTime = clock.time(x.tick)
			track.Postures = append(track.Postures, c)
		}
	}
}

// The dead character's table holds the hit that killed it. Damage type and hit zone are from the
// reference's Y11S3 decoder (DecodeY11S3DeathReaction; Y11S4 has them 4 bytes later); the side codes
// differ from its notes (2 left, 3 back): 2 is back and 3 left, checked against the killer's position.
var deathHitDamage = map[uint32]string{0: "AR", 1: "SMG", 2: "LMG", 3: "DMR", 4: "pistol", 5: "shotgun", 6: "machine pistol", 9: "explosive"}

var deathHitSide = map[uint32]string{1: "front", 2: "back", 3: "left", 4: "right", 6: "blast"}

// applyDeathReaction fills the death's hit fields from the dead character's table at h, read at tick.
// It only accepts a table from 1 s before to 3 s after the death tick.
func applyDeathReaction(d *PlayerDeath, b []byte, h int, sc animSchema, tick int, clock roundClock) bool {
	dt := clock.time(tick).Time - clock.time(d.Tick).Time
	if sc.hitDamage == 0 || dt < -1 || dt > 3 {
		return false
	}
	le := binary.LittleEndian
	d.HitDamage = deathHitDamage[le.Uint32(b[h+sc.hitDamage:])]
	d.HitSide = deathHitSide[le.Uint32(b[h+sc.hitSide:])]
	d.HitZone = int(le.Uint32(b[h+sc.hitZone:]))
	d.HitHead = d.HitZone == 1 || d.HitZone == 17
	return true
}
