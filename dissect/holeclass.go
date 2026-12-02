package dissect

import (
	"math"
	"sort"
)

// Hole classes from how players use a wall hole (docs/FORMAT.md, "Hole shapes and classes"):
//
//   - rotate: a player's track passes through it at floor level;
//   - vaultRotate: crossed only with a vault, the feet rising onto the remaining wall (the sill);
//   - foot, crouch, head: never crossed, but players look through it from within 2.5 m for at least a
//     second, or a kill line passes through it; the class comes from the time-weighted median height
//     above the user's floor at which those view and kill lines pass through the hole: under 0.6 m
//     foot, under 1.3 m crouch, else head (a low hole used standing, or right beside a doorway
//     players walk through, is other);
//   - other: none of that (most bullet and pellet holes); floor holes are other with basis floor.
//
// A crossing counts only when the body passes through the discs (a 0.3 m wide column from 0.15 m
// above the feet, or the sill, up to 1.0 m or, standing, 1.5 m, at least 90 % inside). It is natural,
// and ignored, beside a barricade or Castle panel, or when a track crossed the plane at the same place
// (within 0.45 m along the wall and 0.6 m in height) more than holeHitLag before the hole opened.
const (
	holeVaultBump   = 0.25 // feet rising more than this above the floor at a crossing: a vault
	holePeekSeconds = 1.0
	holePeekRange   = 2.5
	holeFootTop     = 0.6
	holeCrouchTop   = 1.3
	// Views and kills count only once the hole has existed a while: a player spraying through a wall
	// makes the holes the view and the kill line then pass through.
	holeSettle     = 2.0 // s after the first hit for views
	holeKillSettle = 3.0 // s after the first hit for kill lines
	// Destruction hits reach the events channel in batches (up to 60 hits on one tick, flushed about
	// every 0.7 s), so a hole's first hit can be stamped late: a crossing counts as made before the hole
	// only when it is this much earlier.
	holeHitLag = 3.0
)

// HoleEvidence holds what the class rests on. Heights are metres above FloorZ, the floor next to the
// hole (the most common feet height of players within 3 m of it, the higher of its two sides).
type HoleEvidence struct {
	FloorZ      *float32       `json:"floorZ,omitempty"`
	Bottom      *float32       `json:"bottom,omitempty"`
	Top         *float32       `json:"top,omitempty"`
	Crossings   []HoleCrossing `json:"crossings,omitempty"`
	Sill        *float32       `json:"sill,omitempty"` // median vault height (vaultRotate)
	PeekSeconds float32        `json:"peekSeconds,omitempty"`
	Peekers     []string       `json:"peekers,omitempty"`
	Kills       []HoleKill     `json:"kills,omitempty"`
	UseHeight   *float32       `json:"useHeight,omitempty"` // median height of the view and kill lines through it
	UseStance   *float32       `json:"useStance,omitempty"` // median stance of the peeks (1 stand, 0 crouch, −1 prone)
}

type HoleCrossing struct {
	Username string  `json:"username"`
	Tick     int     `json:"tick"`
	Phase    string  `json:"phase"`
	Clock    float64 `json:"clock"`
	Vault    bool    `json:"vault,omitempty"`
	Rise     float32 `json:"rise"` // highest feet height at the wall above the floor before the crossing
	Stance   float32 `json:"stance"`
}

type HoleKill struct {
	Killer string  `json:"killer"`
	Victim string  `json:"victim"`
	Tick   int     `json:"tick"`
	Clock  float64 `json:"clock"`
	Height float32 `json:"height"` // where the line passes the wall, above the killer's floor
}

func eyeHeight(stance float32) float32 {
	if stance >= 0 {
		return 1.1 + 0.5*stance
	}
	return 1.1 + 0.75*stance
}

// wallFrame gives a point's signed distance from the hole's plane and its u, v coordinates.
func (h *Hole) wallFrame(p Vec3) (s, u, v float32) {
	d := sub(p, h.Origin)
	return dot(d, h.Normal), dot(d, h.U), dot(d, h.V)
}

func (h *Hole) extent() (umin, umax, vmin, vmax float32) {
	umin, umax, vmin, vmax = float32(math.Inf(1)), float32(math.Inf(-1)), float32(math.Inf(1)), float32(math.Inf(-1))
	for _, d := range h.Discs {
		umin, umax = min32(umin, d[0]-d[2]), max32(umax, d[0]+d[2])
		vmin, vmax = min32(vmin, d[1]-d[2]), max32(vmax, d[1]+d[2])
	}
	return
}

type holeCross struct {
	user string
	k    int // sample index before the plane
	u, z float32
	tick int
	m    *PlayerMovement
}

func (r *Reader) classifyHoles(doors []Vec3) {
	for k := range r.Holes {
		h := &r.Holes[k]
		if h.Surface != "wall" {
			h.Class, h.Basis = "other", "floor"
			h.Geometry = r.floorGeometry(h)
			continue
		}
		r.classifyHole(h, doors)
	}
	// A crossing next to several holes (fragments of one opening) belongs to the hole whose discs hold
	// the body best.
	type key struct {
		user string
		tick int
	}
	best := map[key]int{}
	score := map[key]float32{}
	for k := range r.Holes {
		h := &r.Holes[k]
		if h.Evidence == nil {
			continue
		}
		for i, c := range h.Evidence.Crossings {
			kk := key{c.Username, c.Tick}
			if s, ok := score[kk]; !ok || h.crossScore[i] < s {
				best[kk], score[kk] = k, h.crossScore[i]
			}
		}
	}
	for k := range r.Holes {
		h := &r.Holes[k]
		if h.Evidence == nil {
			continue
		}
		kept := h.Evidence.Crossings[:0]
		for _, c := range h.Evidence.Crossings {
			if best[key{c.Username, c.Tick}] == k {
				kept = append(kept, c)
			}
		}
		h.Evidence.Crossings = kept
		h.decide()
		h.Geometry = h.geometry(r.wallHammers())
	}
}

func (r *Reader) classifyHole(h *Hole, doors []Vec3) {
	umin, umax, vmin, vmax := h.extent()
	ev := &HoleEvidence{}
	h.Evidence = ev
	zbot := h.Origin.Z + vmin
	// floor on each side: most common feet height (5 cm bins) near the hole
	var floors [2]float64
	for side := 0; side < 2; side++ {
		bins := map[int]int{}
		for mi := range r.Movement {
			for _, s := range r.Movement[mi].Samples {
				p := Vec3{s.X, s.Y, s.Z}
				d, u, _ := h.wallFrame(p)
				if (side == 0) != (d < 0) || abs32(d) < 0.4 || abs32(d) > 3 || u < umin-1 || u > umax+1 || s.Z < zbot-2.6 || s.Z > zbot+0.5 {
					continue
				}
				bins[int(math.Round(float64(s.Z)/0.05))]++
			}
		}
		best, n, total := 0, 0, 0
		for b, c := range bins {
			total += c
			if c > n || (c == n && b < best) {
				best, n = b, c
			}
		}
		floors[side] = math.NaN()
		if total >= 5 {
			floors[side] = float64(best) * 0.05
		}
	}
	floorZ := math.NaN()
	for _, f := range floors {
		if !math.IsNaN(f) && (math.IsNaN(floorZ) || f > floorZ) {
			floorZ = f
		}
	}
	if !math.IsNaN(floorZ) {
		fz := float32(floorZ)
		b, t := round3(h.Origin.Z+vmin-fz), round3(h.Origin.Z+vmax-fz)
		ev.FloorZ, ev.Bottom, ev.Top = &fz, &b, &t
	}
	sideFloor := func(d float32) float64 {
		if d < 0 {
			return floors[0]
		}
		return floors[1]
	}
	// crossings of the plane near the hole
	var all []holeCross
	for mi := range r.Movement {
		m := &r.Movement[mi]
		S := m.Samples
		for k := 0; k+1 < len(S); k++ {
			if S[k+1].Time-S[k].Time > 0.35 || S[k+1].Time <= S[k].Time {
				continue
			}
			s0, u0, _ := h.wallFrame(Vec3{S[k].X, S[k].Y, S[k].Z})
			s1, u1, _ := h.wallFrame(Vec3{S[k+1].X, S[k+1].Y, S[k+1].Z})
			if s0*s1 >= 0 {
				continue
			}
			a := s0 / (s0 - s1)
			uc := u0 + a*(u1-u0)
			zc := S[k].Z + a*(S[k+1].Z-S[k].Z)
			if uc < umin-0.8 || uc > umax+0.8 || abs32(zc-h.Origin.Z) > 3.2 {
				continue
			}
			all = append(all, holeCross{m.Username, k, uc, zc, S[k].Tick, m})
		}
	}
	for _, c := range all {
		if c.u > umin-0.3 && c.u < umax+0.3 && !math.IsNaN(floorZ) && abs32(c.z-float32(floorZ)) < 0.3 {
			h.walkedPast = true // someone walks across the plane at floor level within 0.3 m of the hole
		}
	}
	for _, c := range all {
		if c.m.Samples[c.k].Time < h.Opened.Time-holeHitLag || (h.Closed != nil && c.tick > h.Closed.Tick) {
			continue
		}
		// natural opening: crossed at the same place before the hole opened, or a barricaded doorway
		natural := false
		for _, o := range all {
			if o.m.Samples[o.k].Time < h.Opened.Time-holeHitLag && abs32(o.u-c.u) < 0.45 && abs32(o.z-c.z) < 0.6 {
				natural = true
				break
			}
		}
		at := add(h.Origin, add(scale(h.U, c.u), Vec3{0, 0, c.z - h.Origin.Z + 1}))
		if natural || nearDoorway(doors, at) {
			continue
		}
		// highest feet height at the wall within 1.2 s, over the floor
		S := c.m.Samples
		tc := S[c.k].Time
		peak, zfirst, zlast := float32(math.Inf(-1)), float32(math.NaN()), float32(math.NaN())
		for j := c.k; j >= 0 && tc-S[j].Time <= 1.2; j-- {
			zfirst = S[j].Z
			if d, _, _ := h.wallFrame(Vec3{S[j].X, S[j].Y, S[j].Z}); abs32(d) < 0.9 {
				peak = max32(peak, S[j].Z)
			}
		}
		for j := c.k + 1; j < len(S) && S[j].Time-tc <= 1.2; j++ {
			zlast = S[j].Z
			if d, _, _ := h.wallFrame(Vec3{S[j].X, S[j].Y, S[j].Z}); abs32(d) < 0.9 {
				peak = max32(peak, S[j].Z)
			}
		}
		// The floor is the higher of the two sides' floors (stepping down beyond a rotate is not a
		// vault), else the higher end of the window.
		fz := max32(zfirst, zlast)
		if !math.IsNaN(floorZ) {
			fz = float32(floorZ)
		}
		rise := peak - fz
		if math.IsNaN(float64(rise)) || math.IsInf(float64(rise), 0) || rise > 1.8 {
			continue
		}
		st := S[c.k].Stance
		for j := c.k - 4; j <= c.k+4; j++ {
			if j >= 0 && j < len(S) && S[j].Stance < st {
				st = S[j].Stance
			}
		}
		// The body must pass through the discs: a column 0.3 m wide from 0.15 m above the feet (above
		// the sill when vaulting) to 1.0 m (vaulting, crouched or prone) or 1.5 m (standing), at least
		// 90 % inside. Crossings beside a hole (a doorway next to bullet holes) fail it.
		base := fz + max32(rise, 0) - h.Origin.Z
		top := float32(1.5)
		if rise >= holeVaultBump || st < 0.5 {
			top = 1.0
		}
		in, n := 0, 0
		for du := float32(-0.15); du <= 0.151; du += 0.15 {
			for dv := float32(0.15); dv <= top+0.01; dv += 0.15 {
				n++
				if h.inside(c.u+du, base+dv, 0.05) {
					in++
				}
			}
		}
		if float32(in) < 0.9*float32(n) {
			continue
		}
		ev.Crossings = append(ev.Crossings, HoleCrossing{Username: c.user, Tick: S[c.k].Tick, Phase: S[c.k].Phase,
			Clock: S[c.k].Clock, Vault: rise >= holeVaultBump, Rise: round3(rise), Stance: round3(st)})
		h.crossScore = append(h.crossScore, h.depth(c.u, base+0.5))
	}
	// peeks: within 2.5 m of the wall, the view ray through the hole
	var heights, stances, weights []float64
	perUser := map[string]float64{}
	for mi := range r.Movement {
		m := &r.Movement[mi]
		S := m.Samples
		for k, s := range S {
			if s.Time < h.Opened.Time+holeSettle || (h.Closed != nil && s.Tick > h.Closed.Tick) {
				continue
			}
			eye := Vec3{s.X, s.Y, s.Z + eyeHeight(s.Stance)}
			d, u, v := h.wallFrame(eye)
			if abs32(d) < 0.15 || abs32(d) > holePeekRange || u < umin-1.5 || u > umax+1.5 || v < vmin-1 || v > vmax+1 {
				continue
			}
			yaw, pitch := float64(s.AimYaw)*math.Pi/180, float64(s.AimPitch)*math.Pi/180
			dir := Vec3{float32(math.Cos(pitch) * math.Cos(yaw)), float32(math.Cos(pitch) * math.Sin(yaw)), float32(math.Sin(pitch))}
			dn := dot(dir, h.Normal)
			if dn == 0 || (dn > 0) == (d > 0) {
				continue // looking away from the wall
			}
			t := -d / dn
			ui, vi := u+t*dot(dir, h.U), v+t*dir.Z
			if !h.inside(ui, vi, 0.05) {
				continue
			}
			f := sideFloor(d)
			if math.IsNaN(f) {
				continue
			}
			dt := 0.05
			if k+1 < len(S) {
				dt = math.Min(math.Max(S[k+1].Time-s.Time, 0), 0.2)
			}
			perUser[m.Username] += dt
			heights = append(heights, float64(h.Origin.Z+vi)-f)
			stances = append(stances, float64(s.Stance))
			weights = append(weights, dt)
		}
	}
	var peekers []string
	for u, sec := range perUser {
		if sec >= holePeekSeconds {
			peekers = append(peekers, u)
		}
		if float32(sec) > ev.PeekSeconds {
			ev.PeekSeconds = round3(float32(sec))
		}
	}
	sort.Strings(peekers)
	ev.Peekers = peekers
	// kill lines: killer's eye to the victim's upper body through the hole
	track := map[string]*PlayerMovement{}
	for mi := range r.Movement {
		track[r.Movement[mi].Username] = &r.Movement[mi]
	}
	at := func(m *PlayerMovement, tick int) *MovementSample {
		k := sort.Search(len(m.Samples), func(i int) bool { return m.Samples[i].Tick > tick }) - 1
		if k < 0 {
			return nil
		}
		return &m.Samples[k]
	}
	var killHeights []float64
	for _, f := range r.MatchFeedback {
		if f.Type != Kill || f.Tick < h.Opened.Tick || track[f.Username] == nil || track[f.Target] == nil {
			continue
		}
		a, b := at(track[f.Username], f.Tick), at(track[f.Target], f.Tick)
		if a == nil || b == nil || a.Time < h.Opened.Time+holeKillSettle {
			continue
		}
		pa := Vec3{a.X, a.Y, a.Z + eyeHeight(a.Stance)}
		pb := Vec3{b.X, b.Y, b.Z + eyeHeight(b.Stance) - 0.25}
		sa, ua, va := h.wallFrame(pa)
		sb, ub, vb := h.wallFrame(pb)
		if sa*sb >= 0 {
			continue
		}
		t := sa / (sa - sb)
		ui, vi := ua+t*(ub-ua), va+t*(vb-va)
		f0 := sideFloor(sa)
		if !h.inside(ui, vi, 0.05) || math.IsNaN(f0) {
			continue
		}
		ht := float64(h.Origin.Z+vi) - f0
		killHeights = append(killHeights, ht)
		ev.Kills = append(ev.Kills, HoleKill{Killer: f.Username, Victim: f.Target, Tick: f.Tick, Clock: f.Clock, Height: round3(float32(ht))})
	}
	h.useHeights, h.useStances, h.useWeights, h.killHeights = heights, stances, weights, killHeights
}

// depth is the smallest distance from (u, v) to a disc centre relative to that disc's radius.
func (h *Hole) depth(u, v float32) float32 {
	best := float32(math.Inf(1))
	for _, d := range h.Discs {
		if d[2] > 0 {
			best = min32(best, float32(math.Hypot(float64(u-d[0]), float64(v-d[1])))/d[2])
		}
	}
	return best
}

// decide sets the class from the evidence.
func (h *Hole) decide() {
	ev := h.Evidence
	heights, stances, weights, killHeights := h.useHeights, h.useStances, h.useWeights, h.killHeights
	peekers := ev.Peekers
	var walks int
	var sills []float64
	for _, c := range ev.Crossings {
		if c.Vault {
			sills = append(sills, float64(c.Rise))
		} else {
			walks++
		}
	}
	switch {
	case walks > 0:
		h.Class, h.Basis = "rotate", "crossed"
		return
	case len(sills) > 0:
		sort.Float64s(sills)
		s := round3(float32(sills[len(sills)/2]))
		ev.Sill = &s
		h.Class, h.Basis = "vaultRotate", "vaulted"
		return
	case len(peekers) == 0 && len(killHeights) == 0:
		h.Class, h.Basis = "other", "unused"
		return
	}
	// usage height: peeks weighted by time, a kill as half a second
	for _, kh := range killHeights {
		heights = append(heights, kh)
		weights = append(weights, 0.5)
		stances = append(stances, math.NaN())
	}
	use := weightedMedian(heights, weights)
	u32 := round3(float32(use))
	ev.UseHeight = &u32
	var st, sw []float64
	for i := range stances {
		if !math.IsNaN(stances[i]) {
			st, sw = append(st, stances[i]), append(sw, weights[i])
		}
	}
	if len(st) > 0 {
		s := round3(float32(weightedMedian(st, sw)))
		ev.UseStance = &s
	}
	h.Basis = "shot"
	if len(peekers) > 0 {
		h.Basis = "peeked"
	}
	switch {
	case use < holeFootTop && ev.UseStance != nil && *ev.UseStance >= 0.5:
		// standing players looking down through a low hole watch the floor beyond it (often a
		// doorway next to it), not a foothole, which is used crouched or prone
		h.Class = "other"
	case use < holeFootTop && h.walkedPast:
		// players walk across the plane right there: a low hole at the edge of a doorway
		h.Class = "other"
	case use < holeFootTop:
		h.Class = "foot"
	case use < holeCrouchTop:
		h.Class = "crouch"
	default:
		h.Class = "head"
	}
}

func weightedMedian(v, w []float64) float64 {
	idx := make([]int, len(v))
	total := 0.0
	for i := range idx {
		idx[i] = i
		total += w[i]
	}
	sort.Slice(idx, func(a, b int) bool { return v[idx[a]] < v[idx[b]] })
	acc := 0.0
	for _, i := range idx {
		acc += w[i]
		if acc >= total/2 {
			return v[i]
		}
	}
	return math.NaN()
}
