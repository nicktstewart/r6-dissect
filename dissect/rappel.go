package dissect

import (
	"encoding/binary"
	"math"
	"os"
	"sort"

	"github.com/rs/zerolog/log"
)

// Rappel ropes (docs/FORMAT.md, "Rappel"). Every attacker gets a rope when the action phase starts:
// a pair of entities spawned in the action-start snapshot at (0, 0, -100) (some rounds (0, 0, 0)), a
// rope (kind 126, asset 2312A2FC) and its hook (kind 122, asset 23121FFD, entity ID = rope + 4).
// Neither names a player.
//
// Hook updates ([u16 flags], low byte 0x80): high-byte bit 0x01 position (f32 x, y, z + 4 bytes), 0x02
// quaternion (4 f32), 0x04 a u8 state: 1 while someone hangs on the rope, 0 when it is put away. The
// position is the top of the rope on the roof edge or wall top; it slides along the edge after the
// player. The snapshot sets state 1 at the hidden position, so a use starts when a live hook gets a
// world position and ends at state 0.
// Rope updates: 0x01 the anchor (same layout; low byte 0x80 on the first placement, 0x40 later), and
// with low byte 0x40, 0x02 [3 bytes][point A][point B], each f32 x, y, z, w: A (w = 1) just outside the
// anchor, B (w = 3) the end that hangs with the player. The anchor is set when the attach animation
// starts, about 0.7 s before the hook goes live.
//
// The character's own state: on a rope the body is turned so that its up axis (local +Z) points out of
// the wall, horizontal, with its forward axis (local +Y) up, or down when hanging upside down; on the
// ground the body only turns about Z. That "wall frame" names the rappeller without geometry and
// bounds the time on the rope: it starts as the hook goes live and ends when the body is upright again
// (over the top, through a window, or let go), 0.4–2.5 s before the rope is put away.
const (
	ropeAsset   = 0x2312A2FC
	hookAsset   = 0x23121FFD
	ropeKind    = 126
	hookKind    = 122
	hookStateOn = 1
)

// Rappel is one stretch a player spent on a rope.
type Rappel struct {
	Username  string   `json:"username"`
	TeamIndex int      `json:"teamIndex"`
	Role      TeamRole `json:"role,omitempty"`
	Rope      uint64   `json:"rope"` // the hook entity
	// From and To bound the time on the rope: the character's wall frame (StateBy "frame"), else the
	// hook's live state (StateBy "rope"). To is also cut at the player's death.
	From    EntityTime `json:"from"`
	To      EntityTime `json:"to"`
	StateBy string     `json:"stateBy"`
	EndedBy string     `json:"endedBy"` // upright, death, released (rope only), end (recording ended)
	// The rope's own times: the anchor set (attach animation starts), the hook live, the hook put away
	// (absent when the recording ends first).
	AnchorSet EntityTime  `json:"anchorSet"`
	Attached  EntityTime  `json:"attached"`
	Released  *EntityTime `json:"released,omitempty"`
	Anchor    Vec3        `json:"anchor"` // top of the rope when it went live
	// Outward is the wall's horizontal outward normal; Side names it by compass with world +y as north.
	Outward  *Vec3   `json:"outward,omitempty"`
	Side     string  `json:"side,omitempty"`
	Position Vec3    `json:"position"` // the player's median position on the rope
	Floor    string  `json:"floor,omitempty"`
	Spot     string  `json:"spot,omitempty"` // "<floor> <side> wall"
	MinZ     float32 `json:"minZ"`
	MaxZ     float32 `json:"maxZ"`
	// Entered is how the rappel ended, from the first position half a metre off the wall plane within 2 s:
	// window (inside, more than 1.5 m below the edge: through a window or an opening at the foot of the
	// wall), top (inside, level with the edge: over the top), dropped (outside: let go), died, end
	// (recording ended), unknown.
	Entered         string  `json:"entered"`
	InvertedSeconds float64 `json:"invertedSeconds,omitempty"` // time upside down
	// Distance is the player's median horizontal distance from the hook while it was live; Second is the
	// next closest player's. PlayerBy: frame (the character's wall frame started with the use), track
	// (the nearest track), frame+track (both agree), rope (the rope's other uses).
	Distance float32 `json:"distance"`
	Second   float32 `json:"second,omitempty"`
	PlayerBy string  `json:"playerBy"`
}

// RappelFrame is a research export (R6_RAPPEL_FRAMES=1): a stretch in which a character's body was in
// the wall frame, found from the character's rotation alone.
type RappelFrame struct {
	Username        string     `json:"username"`
	From            EntityTime `json:"from"`
	To              EntityTime `json:"to"`
	InvertedSeconds float64    `json:"invertedSeconds,omitempty"`
	Rope            bool       `json:"rope"` // matched to a rope use
}

type ropeEvent struct {
	tick  int
	pos   *Vec3
	state int // -1 when absent
	quat  *[4]float32
}

type ropeUse struct {
	hook                  uint64
	anchorSet, attach, to int // to: the release, -1 when the recording ends first
	anchor                Vec3
	quats                 [][4]float32 // the hook's orientation while live
	hookTrail             []ropeEvent  // hook positions while live
	playerIndex           int
	trackPlayer           int
	distance, second      float32
	by                    string
	frame                 *wallSpan
	framePlayer           int
}

func (r *Reader) readRappels(tickAt func(int) int, clock roundClock) {
	hooks := make(map[uint64]bool)
	ropes := make(map[uint64]bool)
	for _, s := range r.readSpawns() {
		switch {
		case s.kind == hookKind && s.asset == hookAsset:
			hooks[s.entity] = true
		case s.kind == ropeKind && s.asset == ropeAsset:
			ropes[s.entity] = true
		}
	}
	if len(hooks) == 0 {
		return
	}
	hookEvents := make(map[uint64][]ropeEvent)
	anchors := make(map[uint64][]int) // by hook (rope + 4): ticks the rope's anchor was placed
	for i := indexFrom(r.b, movementMarker, 12); i >= 0; i = indexFrom(r.b, movementMarker, i+1) {
		entity := binary.LittleEndian.Uint64(r.b[i-12:])
		isHook, isRope := hooks[entity], ropes[entity]
		if !isHook && !isRope {
			continue
		}
		end := i + int(binary.LittleEndian.Uint32(r.b[i-4:]))
		if end > len(r.b) || i+6 > end {
			continue
		}
		tick := tickAt(i)
		if tick < 0 {
			continue
		}
		flags := binary.LittleEndian.Uint16(r.b[i+4:])
		lo, hi := flags&0xFF, flags>>8
		o := i + 6
		if isHook {
			if lo != 0x80 {
				continue
			}
			ev := ropeEvent{tick: tick, state: -1}
			if hi&0x01 != 0 && o+16 <= end {
				p := Vec3{float32At(r.b, o), float32At(r.b, o+4), float32At(r.b, o+8)}
				ev.pos = &p
				o += 16
			}
			if hi&0x02 != 0 && o+16 <= end {
				q := [4]float32{float32At(r.b, o), float32At(r.b, o+4), float32At(r.b, o+8), float32At(r.b, o+12)}
				ev.quat = &q
				o += 16
			}
			if hi&0x04 != 0 && o+1 <= end {
				ev.state = int(r.b[o])
			}
			hookEvents[entity] = append(hookEvents[entity], ev)
			continue
		}
		if (lo != 0x40 && lo != 0x80) || hi&0x01 == 0 || o+16 > end {
			continue
		}
		x, y, z := float32At(r.b, o), float32At(r.b, o+4), float32At(r.b, o+8)
		if z > hiddenZ && isWorldCoordinate(x, y, z) {
			anchors[entity+4] = append(anchors[entity+4], tick)
		}
	}
	lastTick := 0
	for _, m := range r.Movement {
		if n := len(m.Samples); n > 0 && m.Samples[n-1].Tick > lastTick {
			lastTick = m.Samples[n-1].Tick
		}
	}
	var uses []*ropeUse
	for hook, events := range hookEvents {
		// File order: the snapshot record that creates the hook can sit in a block with a bogus tick.
		// The snapshot sets the state to 1, so a hook is live from its first world position.
		state := hookStateOn
		var pos *Vec3
		var cur *ropeUse
		prevEnd := -1
		for _, ev := range events {
			if ev.pos != nil {
				p := *ev.pos
				pos = &p
			}
			if ev.state >= 0 {
				state = ev.state
			}
			live := state == hookStateOn && pos != nil && pos.Z > hiddenZ && isWorldCoordinate(pos.X, pos.Y, pos.Z)
			switch {
			case live && cur == nil:
				cur = &ropeUse{hook: hook, anchorSet: ev.tick, attach: ev.tick, anchor: *pos}
				for _, t := range anchors[hook] {
					if t > prevEnd && t <= ev.tick {
						cur.anchorSet = t
						break
					}
				}
				fallthrough
			case live:
				if ev.pos != nil || len(cur.hookTrail) == 0 {
					cur.hookTrail = append(cur.hookTrail, ropeEvent{tick: ev.tick, pos: pos})
				}
				if ev.quat != nil {
					cur.quats = append(cur.quats, *ev.quat)
				}
			case cur != nil:
				cur.to = ev.tick
				uses = append(uses, cur)
				prevEnd = ev.tick
				cur = nil
			}
		}
		if cur != nil {
			cur.to = -1
			uses = append(uses, cur)
		}
	}
	research := os.Getenv("R6_RAPPEL_FRAMES") == "1"
	if research {
		r.RappelRopes = len(hooks)
	}
	if len(uses) == 0 && !research {
		return
	}
	timeOf := func(tick int) EntityTime {
		phase, timer, elapsed := clock.at(tick)
		return EntityTime{Tick: tick, Phase: phase, Clock: timer, Time: elapsed}
	}
	deathTick := make(map[string]int, len(r.Deaths))
	for _, d := range r.Deaths {
		deathTick[d.Username] = d.Tick
	}
	quats := r.bodyQuaternions(tickAt)
	frames := make(map[int][]wallSpan)
	for _, m := range r.Movement {
		pi := r.PlayerIndexByUsername(m.Username)
		if pi < 0 {
			continue
		}
		spans := wallFrames(quats[m.Entity], lastTick)
		if dt, ok := deathTick[m.Username]; ok {
			kept := spans[:0]
			for _, s := range spans {
				if s.from >= dt {
					continue
				}
				if s.to > dt {
					s.to, s.died = dt, true
				}
				kept = append(kept, s)
			}
			spans = kept
		}
		frames[pi] = spans
	}
	for _, u := range uses {
		r.nearestTrack(u)
	}
	matchFrames(uses, frames, clock)
	r.assignRopeOwners(uses)

	r.Rappels = r.Rappels[:0]
	for _, u := range uses {
		if u.playerIndex < 0 {
			log.Debug().Uint64("hook", u.hook).Int("tick", u.attach).Msg("rappel: no player")
			continue
		}
		p := r.Header.Players[u.playerIndex]
		rp := Rappel{
			Username: p.Username, TeamIndex: p.TeamIndex, Role: p.Role, Rope: u.hook,
			AnchorSet: timeOf(u.anchorSet), Attached: timeOf(u.attach), Anchor: u.anchor,
			Distance: round3(u.distance), Second: round3(u.second), PlayerBy: u.by,
		}
		if u.to >= 0 {
			t := timeOf(u.to)
			rp.Released = &t
		}
		track := r.trackOf(p.Username)
		release := u.to
		if release < 0 {
			release = lastTick
		}
		// On the rope from the body's turn into the wall frame (else the hook going live) to the last
		// position next to the hook (else the frame's end, else the release).
		from, to := u.attach, -1
		rp.StateBy = "rope"
		if u.frame != nil && u.framePlayer == u.playerIndex {
			rp.StateBy = "frame"
			from = u.frame.from
			if !u.frame.open {
				to = u.frame.to
			}
		}
		if last := lastOnHook(track, u, from, release); last > to {
			to = last
		}
		rp.EndedBy = "left"
		if to < 0 {
			to = release
			if u.to < 0 {
				rp.EndedBy = "end"
			}
		}
		to = min(to, release)
		if dt, died := deathTick[p.Username]; died && dt >= from && dt <= release && (dt <= to || lastSampleBefore(track, dt) == to) {
			// Killed on the rope: the last position before the death is still at the hook.
			to, rp.EndedBy = dt, "death"
		}
		rp.From, rp.To = timeOf(from), timeOf(to)
		if dx, dy, ok := wallNormal(u.quats, u.hookTrail); ok {
			rp.Outward = &Vec3{round3(dx), round3(dy), 0}
			rp.Side = compassSide(dx, dy)
		}
		var xs, ys, zs []float32
		if track != nil {
			for _, s := range track.Samples {
				if s.Tick >= rp.From.Tick && s.Tick <= rp.To.Tick {
					xs, ys, zs = append(xs, s.X), append(ys, s.Y), append(zs, s.Z)
				}
			}
		}
		if len(zs) > 0 {
			rp.Position = Vec3{median32(xs), median32(ys), median32(zs)}
			rp.MinZ, rp.MaxZ = minMax32(zs)
		} else {
			rp.Position = u.anchor
			rp.MinZ, rp.MaxZ = u.anchor.Z, u.anchor.Z
		}
		rp.Floor = r.floorAt(rp.Position.Z)
		rp.Spot = spotLabel(rp.Floor, rp.Side)
		rp.Entered = rappelExit(rp, track, r.nextRappelTick(uses, u))
		rp.InvertedSeconds = invertedSeconds(frames[u.playerIndex], rp.From.Tick, rp.To.Tick, clock)
		r.Rappels = append(r.Rappels, rp)
	}
	sort.Slice(r.Rappels, func(a, b int) bool {
		if r.Rappels[a].From.Tick != r.Rappels[b].From.Tick {
			return r.Rappels[a].From.Tick < r.Rappels[b].From.Tick
		}
		return r.Rappels[a].Username < r.Rappels[b].Username
	})
	r.flagRappelEvents()
	r.ownRopes(uses)
	if research {
		matched := make(map[*wallSpan]bool)
		for _, u := range uses {
			if u.frame != nil {
				matched[u.frame] = true
			}
		}
		r.RappelFrames = r.RappelFrames[:0]
		for pi, spans := range frames {
			for k := range spans {
				s := &spans[k]
				r.RappelFrames = append(r.RappelFrames, RappelFrame{
					Username: r.Header.Players[pi].Username, From: timeOf(s.from), To: timeOf(s.to),
					InvertedSeconds: invertedSeconds([]wallSpan{*s}, s.from, s.to, clock), Rope: matched[s],
				})
			}
		}
		sort.Slice(r.RappelFrames, func(a, b int) bool { return r.RappelFrames[a].From.Tick < r.RappelFrames[b].From.Tick })
	}
	log.Debug().Int("ropes", len(hooks)).Int("rappels", len(r.Rappels)).Msg("rappel")
}

// nearestTrack finds the player whose track stays closest (median horizontal distance) to the hook
// while it is live. The hook slides along the edge after the player, so the rappeller stays within
// about a metre of it while anyone else is metres away.
func (r *Reader) nearestTrack(u *ropeUse) {
	u.playerIndex, u.trackPlayer, u.framePlayer, u.distance, u.second = -1, -1, -1, -1, -1
	to := u.to
	if to < 0 {
		to = math.MaxInt
	}
	type score struct {
		player int
		d      float32
	}
	var scores []score
	for _, m := range r.Movement {
		var ds []float32
		k := 0
		for _, s := range m.Samples {
			if s.Tick < u.attach || s.Tick > to {
				continue
			}
			for k+1 < len(u.hookTrail) && u.hookTrail[k+1].tick <= s.Tick {
				k++
			}
			h := u.hookTrail[k].pos
			ds = append(ds, float32(math.Hypot(float64(s.X-h.X), float64(s.Y-h.Y))))
		}
		if len(ds) < 3 {
			continue
		}
		scores = append(scores, score{r.PlayerIndexByUsername(m.Username), median32(ds)})
	}
	sort.Slice(scores, func(a, b int) bool { return scores[a].d < scores[b].d })
	if len(scores) == 0 {
		return
	}
	u.distance = scores[0].d
	if len(scores) > 1 {
		u.second = scores[1].d
	}
	if scores[0].d < 1.5 && scores[0].player >= 0 {
		u.trackPlayer = scores[0].player
	}
}

// matchFrames pairs each rope use with the wall-frame span that starts with it: the body tilts in the
// last 0.3 s before the hook goes live. Pairs are taken closest first, one span per use.
func matchFrames(uses []*ropeUse, frames map[int][]wallSpan, clock roundClock) {
	type pair struct {
		u   *ropeUse
		pi  int
		s   *wallSpan
		gap float64
	}
	var pairs []pair
	for _, u := range uses {
		_, _, ta := clock.at(u.attach)
		for pi, spans := range frames {
			for k := range spans {
				_, _, tf := clock.at(spans[k].from)
				if gap := tf - ta; gap >= -1.0 && gap <= 0.5 {
					pairs = append(pairs, pair{u, pi, &spans[k], math.Abs(gap + 0.1)})
				}
			}
		}
	}
	// Two players attaching within a few ticks are told apart by their tracks: pairs whose player is the
	// nearest track go first.
	disagree := func(p pair) bool { return p.u.trackPlayer >= 0 && p.u.trackPlayer != p.pi }
	sort.SliceStable(pairs, func(a, b int) bool {
		if da, db := disagree(pairs[a]), disagree(pairs[b]); da != db {
			return db
		}
		return pairs[a].gap < pairs[b].gap
	})
	used := make(map[*wallSpan]bool)
	for _, p := range pairs {
		if p.u.frame != nil || used[p.s] {
			continue
		}
		p.u.frame, p.u.framePlayer = p.s, p.pi
		used[p.s] = true
	}
	for _, u := range uses {
		switch {
		case u.framePlayer >= 0 && u.framePlayer == u.trackPlayer:
			u.playerIndex, u.by = u.framePlayer, "frame+track"
		case u.framePlayer >= 0:
			u.playerIndex, u.by = u.framePlayer, "frame"
		case u.trackPlayer >= 0:
			u.playerIndex, u.by = u.trackPlayer, "track"
		}
	}
}

// ownRopes names the player of each rope and hook entity whose uses all belong to one player
// (OwnerBy "rappel").
func (r *Reader) ownRopes(uses []*ropeUse) {
	owner := make(map[uint64]int)
	for _, u := range uses {
		if u.playerIndex < 0 {
			continue
		}
		if o, ok := owner[u.hook]; ok && o != u.playerIndex {
			owner[u.hook] = -1
			continue
		}
		owner[u.hook] = u.playerIndex
	}
	// A rope's first world update is its anchor, which is bit for bit the first world position of its
	// hook (the hook is often rope + 4, but as often rope − 4 or further away).
	hookAt := make(map[Vec3][]uint64)
	for _, e := range r.Entities {
		if e.Asset == hex32(hookAsset) && e.Placed != nil {
			hookAt[e.placedAt] = append(hookAt[e.placedAt], e.Entity)
		}
	}
	for k := range r.Entities {
		e := &r.Entities[k]
		if e.Owner != "" || (e.Asset != hex32(hookAsset) && e.Asset != hex32(ropeAsset)) {
			continue
		}
		hook := e.Entity
		if e.Asset == hex32(ropeAsset) {
			h := hookAt[e.placedAt]
			if e.Placed == nil || len(h) != 1 {
				continue
			}
			hook = h[0]
		}
		if pi, ok := owner[hook]; ok && pi >= 0 {
			e.Owner, e.OwnerBy, e.OwnerGuess, e.OwnerGuessBy = r.Header.Players[pi].Username, ownerRappel, "", ""
		}
	}
}

// assignRopeOwners gives uses without a player the rope's player when its other uses agree on one: a
// rope belongs to one attacker for the whole round.
func (r *Reader) assignRopeOwners(uses []*ropeUse) {
	owner := make(map[uint64]int)
	conflict := make(map[uint64]bool)
	for _, u := range uses {
		if u.playerIndex < 0 {
			continue
		}
		if o, ok := owner[u.hook]; ok && o != u.playerIndex {
			conflict[u.hook] = true
		}
		owner[u.hook] = u.playerIndex
	}
	for _, u := range uses {
		if u.playerIndex < 0 && !conflict[u.hook] {
			if o, ok := owner[u.hook]; ok {
				u.playerIndex, u.by = o, "rope"
			}
		}
	}
}

// lastOnHook is the last tick in [from, to] at which the player stood next to the hook (horizontally
// within 0.8 m of its position then, and not above the edge): still hanging on the rope.
func lastOnHook(track *PlayerMovement, u *ropeUse, from, to int) int {
	last := -1
	if track == nil || len(u.hookTrail) == 0 {
		return last
	}
	k := 0
	for _, s := range track.Samples {
		if s.Tick < from || s.Tick > to {
			continue
		}
		for k+1 < len(u.hookTrail) && u.hookTrail[k+1].tick <= s.Tick {
			k++
		}
		h := u.hookTrail[k].pos
		if math.Hypot(float64(s.X-h.X), float64(s.Y-h.Y)) <= 0.8 && s.Z <= h.Z+0.2 {
			last = s.Tick
		}
	}
	return last
}

// lastSampleBefore is the tick of the player's last position at or before tick (-1 when none).
func lastSampleBefore(track *PlayerMovement, tick int) int {
	if track == nil {
		return -1
	}
	k := sort.Search(len(track.Samples), func(i int) bool { return track.Samples[i].Tick > tick }) - 1
	if k < 0 {
		return -1
	}
	return track.Samples[k].Tick
}

// nextRappelTick is when the player's next rope use starts (math.MaxInt when none).
func (r *Reader) nextRappelTick(uses []*ropeUse, u *ropeUse) int {
	next := math.MaxInt
	for _, o := range uses {
		if o != u && o.playerIndex == u.playerIndex && o.attach > u.attach {
			start := o.attach
			if o.frame != nil && o.framePlayer == o.playerIndex {
				start = min(start, o.frame.from)
			}
			next = min(next, start)
		}
	}
	return next
}

// rappelExit classifies how a rappel ended from the player's track in the 2 s after it (and before
// the player's next rappel).
func rappelExit(rp Rappel, track *PlayerMovement, next int) string {
	switch rp.EndedBy {
	case "death":
		return "died"
	case "end":
		return "end"
	}
	if track == nil || rp.Outward == nil {
		return "unknown"
	}
	var after []MovementSample
	for _, s := range track.Samples {
		if s.Tick > rp.To.Tick && s.Tick < next && s.Time-rp.To.Time <= 2 {
			after = append(after, s)
		}
	}
	if len(after) == 0 {
		if track.DeathTick > rp.To.Tick {
			return "died"
		}
		return "unknown"
	}
	// The first position half a metre off the wall plane says which way the player went: in (through a
	// window, or over the top when level with the edge) or out (let go).
	for _, s := range after {
		in := -((s.X-rp.Anchor.X)*rp.Outward.X + (s.Y-rp.Anchor.Y)*rp.Outward.Y)
		switch {
		case in > 0.5 && s.Z < rp.Anchor.Z-1.5:
			return "window"
		case in > 0.5:
			return "top"
		case in < -0.5:
			return "dropped"
		}
	}
	if last := after[len(after)-1]; last.Z >= rp.Anchor.Z-0.8 {
		return "top"
	}
	return "unknown"
}

func (r *Reader) trackOf(username string) *PlayerMovement {
	for k := range r.Movement {
		if r.Movement[k].Username == username {
			return &r.Movement[k]
		}
	}
	return nil
}

type tickQuat struct {
	tick int
	q    [4]float32
}

// bodyQuaternions collects every tracked character's body quaternions (updates carrying a rotation).
func (r *Reader) bodyQuaternions(tickAt func(int) int) map[uint64][]tickQuat {
	want := make(map[uint64]bool, len(r.Movement))
	for _, m := range r.Movement {
		want[m.Entity] = true
	}
	out := make(map[uint64][]tickQuat)
	for i := indexFrom(r.b, movementMarker, 12); i >= 0; i = indexFrom(r.b, movementMarker, i+1) {
		entity := binary.LittleEndian.Uint64(r.b[i-12:])
		if !want[entity] || i+6+32 > len(r.b) {
			continue
		}
		flags := binary.LittleEndian.Uint16(r.b[i+4:])
		if flags&movementFlagRotation != movementFlagRotation {
			continue
		}
		o := i + 6
		if flags&movementFlagPosition == movementFlagPosition {
			o += 16
		}
		q := [4]float32{float32At(r.b, o), float32At(r.b, o+4), float32At(r.b, o+8), float32At(r.b, o+12)}
		if n := q[0]*q[0] + q[1]*q[1] + q[2]*q[2] + q[3]*q[3]; n < 0.98 || n > 1.02 {
			continue
		}
		if tick := tickAt(i); tick >= 0 {
			out[entity] = append(out[entity], tickQuat{tick, q})
		}
	}
	return out
}

// wallSpan is a stretch in which a character's body is in the wall frame.
type wallSpan struct {
	from, to int
	inverted [][2]int
	open     bool // never turned upright again before the recording ended
	died     bool // cut at the player's death
}

// wallFrames finds the wall-frame spans in a character's quaternions. Rotations are sent on change, so
// a state holds until the next rotation; a span starts when the up axis is within 17° of horizontal
// and ends when it is back within 45° of vertical. Upside down, the forward axis points down.
func wallFrames(qs []tickQuat, lastTick int) []wallSpan {
	var spans []wallSpan
	var cur *wallSpan
	invFrom := -1
	closeInverted := func(tick int) {
		if invFrom >= 0 {
			cur.inverted = append(cur.inverted, [2]int{invFrom, tick})
			invFrom = -1
		}
	}
	for _, s := range qs {
		x, y, z, w := s.q[0], s.q[1], s.q[2], s.q[3]
		upZ := 1 - 2*(x*x+y*y)
		forwardZ := 2 * (y*z + x*w)
		if cur == nil && abs32(upZ) < 0.3 {
			cur = &wallSpan{from: s.tick}
		}
		if cur == nil {
			continue
		}
		if forwardZ < -0.5 && abs32(upZ) < 0.7 {
			if invFrom < 0 {
				invFrom = s.tick
			}
		} else {
			closeInverted(s.tick)
		}
		if abs32(upZ) > 0.7 {
			closeInverted(s.tick)
			cur.to = s.tick
			spans = append(spans, *cur)
			cur = nil
		}
	}
	if cur != nil {
		closeInverted(lastTick)
		cur.to, cur.open = lastTick, true
		spans = append(spans, *cur)
	}
	return spans
}

// invertedSeconds is the time spent upside down within [from, to].
func invertedSeconds(spans []wallSpan, from, to int, clock roundClock) float64 {
	total := 0.0
	for _, s := range spans {
		for _, iv := range s.inverted {
			a, b := max(iv[0], from), min(iv[1], to)
			if b <= a {
				continue
			}
			_, _, ta := clock.at(a)
			_, _, tb := clock.at(b)
			if tb > ta {
				total += tb - ta
			}
		}
	}
	return round2(total)
}

// hookOutward is the horizontal part of the hook's local +Z axis, which leans 45° out from the wall
// and swings with the player, averaged over the hook's orientations.
func hookOutward(qs [][4]float32) (float32, float32, bool) {
	var sx, sy float64
	for _, q := range qs {
		x, y, z, w := float64(q[0]), float64(q[1]), float64(q[2]), float64(q[3])
		sx += 2 * (x*z + y*w)
		sy += 2 * (y*z - x*w)
	}
	n := math.Hypot(sx, sy)
	if len(qs) == 0 || n == 0 {
		return 0, 0, false
	}
	return float32(sx / n), float32(sy / n), true
}

// wallNormal is the outward normal of the wall the rope hangs on. The hook slides exactly along the
// edge (one coordinate keeps its float bits on an axis-aligned edge), so when it moved the edge's
// direction gives the normal and the hook's lean picks the sign. Otherwise the lean alone is used,
// snapped to the nearest 45° when within 15° (walls are drawn on that grid).
func wallNormal(qs [][4]float32, trail []ropeEvent) (float32, float32, bool) {
	ox, oy, ok := hookOutward(qs)
	if !ok {
		return 0, 0, false
	}
	var best, ex, ey float64
	if len(trail) > 1 {
		a := trail[0].pos
		for _, t := range trail[1:] {
			dx, dy := float64(t.pos.X-a.X), float64(t.pos.Y-a.Y)
			if d := math.Hypot(dx, dy); d > best {
				best, ex, ey = d, dx/d, dy/d
			}
		}
	}
	if best > 0.3 {
		nx, ny := -ey, ex
		if nx*float64(ox)+ny*float64(oy) < 0 {
			nx, ny = -nx, -ny
		}
		return float32(nx), float32(ny), true
	}
	angle := math.Atan2(float64(oy), float64(ox))
	snap := math.Round(angle/(math.Pi/4)) * (math.Pi / 4)
	if math.Abs(angle-snap) < 15*math.Pi/180 {
		angle = snap
	}
	return float32(math.Cos(angle)), float32(math.Sin(angle)), true
}

func compassSide(dx, dy float32) string {
	a := math.Atan2(float64(dy), float64(dx)) * 180 / math.Pi
	switch {
	case a >= -45 && a < 45:
		return "E"
	case a >= 45 && a < 135:
		return "N"
	case a >= -135 && a < -45:
		return "S"
	}
	return "W"
}

func spotLabel(floor, side string) string {
	switch {
	case floor != "" && side != "":
		return floor + " " + side + " wall"
	case side != "":
		return side + " wall"
	}
	return floor
}

// mapFloors are the floor bands of research/data/map_calibration.json: the upper z bound of every floor but
// the last.
var mapFloors = map[string]struct {
	names  []string
	splits []float32
}{
	"ChaletY10":          {[]string{"B", "1F", "2F"}, []float32{-1.5, 2.5}},
	"VillaY10":           {[]string{"B", "1F", "2F"}, []float32{8.0, 12.3}},
	"NighthavenLabsY10":  {[]string{"B", "1F", "2F"}, []float32{29.75, 34.25}},
	"KafeDostoyevskyY10": {[]string{"1F", "2F", "3F"}, []float32{2.0, 6.3}},
	"BankY10":            {[]string{"B", "1F", "2F"}, []float32{-2.0, 2.0}},
	"ConsulateY10":       {[]string{"B", "1F", "2F"}, []float32{1.5, 5.5}},
	"BorderY10":          {[]string{"1F", "2F"}, []float32{1.75}},
	"ClubHouseY10":       {[]string{"B", "1F", "2F"}, []float32{-2.5, 2.2}},
	"FortressY10":        {[]string{"1F", "2F"}, []float32{24.75}},
	"CoastlineY10":       {[]string{"1F", "2F"}, []float32{4.5}},
	"LairY10":            {[]string{"B", "1F", "2F"}, []float32{29.1, 33.2}},
}

func (r *Reader) floorAt(z float32) string {
	f, ok := mapFloors[r.Header.Map.String()]
	if !ok {
		return ""
	}
	for k, s := range f.splits {
		if z < s {
			return f.names[k]
		}
	}
	return f.names[len(f.names)-1]
}

// onRappel returns the rappel a player was on at tick, if any.
func (r *Reader) onRappel(username string, tick int) *Rappel {
	for k := range r.Rappels {
		rp := &r.Rappels[k]
		if rp.Username == username && tick >= rp.From.Tick && tick <= rp.To.Tick {
			return rp
		}
	}
	return nil
}

// flagRappelEvents marks kills, deaths and damage dealt by players with whether the killer, victim or
// source was on a rope at that tick.
func (r *Reader) flagRappelEvents() {
	killer := make(map[string]string)
	for k := range r.MatchFeedback {
		u := &r.MatchFeedback[k]
		if u.Type != Kill || u.Tick == 0 {
			continue
		}
		u.KillerOnRappel = u.Username != "" && r.onRappel(u.Username, u.Tick) != nil
		u.VictimOnRappel = u.Target != "" && r.onRappel(u.Target, u.Tick) != nil
		if u.Target != "" {
			killer[u.Target] = u.Username
		}
	}
	for k := range r.Deaths {
		d := &r.Deaths[k]
		d.VictimOnRappel = r.onRappel(d.Username, d.Tick) != nil
		name := killer[d.Username]
		if d.Killer != "" {
			name = d.Killer // Team Deathmatch: each death names its killer
		}
		if name != "" {
			d.KillerOnRappel = r.onRappel(name, d.Tick) != nil
		}
	}
	for k := range r.Damage {
		d := &r.Damage[k]
		if d.SourceType == "player" && d.SourceOwner != "" {
			d.SourceOnRappel = r.onRappel(d.SourceOwner, d.Tick) != nil
		}
	}
}

func median32(v []float32) float32 {
	s := append([]float32(nil), v...)
	sort.Slice(s, func(a, b int) bool { return s[a] < s[b] })
	return s[len(s)/2]
}

func minMax32(v []float32) (float32, float32) {
	lo, hi := v[0], v[0]
	for _, x := range v[1:] {
		lo, hi = min(lo, x), max(hi, x)
	}
	return lo, hi
}
