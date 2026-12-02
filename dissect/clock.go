package dissect

import (
	"math"
	"sort"
)

// newPreciseClock builds the round clock from the millisecond timer (property 0x6C463718), which is
// written on nearly every tick across prep, action and the defuser timer. The whole-second markers
// are sent when the precise timer is just under N+1 s, so interpolating them reads about 1 s low, and
// elapsed time from one tick rate drifts because the tick rate changes within a phase. Here the clock
// interpolates the precise readings, and elapsed time is the action length minus the timer (plus the
// action time before the plant in the planted phase).
func (r *Reader) newPreciseClock(plant int, plantFrames []defuserFrame) (roundClock, bool) {
	raw := r.readTimerMs()
	// One reading per tick, the lowest.
	var pts []clockPoint
	for _, p := range raw {
		v := float64(p.ms) / 1000
		if n := len(pts); n > 0 && pts[n-1].tick == p.tick {
			pts[n-1].clock = math.Min(pts[n-1].clock, v)
			continue
		}
		pts = append(pts, clockPoint{p.tick, v})
	}
	// Countdowns restart when the timer jumps up (prep to action), jumps down (a plant switches the
	// action timer to the 45 s defuser timer) or at the plant tick (a plant completing near 45 s).
	var segments [][]clockPoint
	for k, p := range pts {
		if k > 0 {
			prev := pts[k-1]
			afterPlant := plant > 0 && prev.tick <= plant && p.tick > plant
			if p.clock > prev.clock+5 || p.clock < prev.clock-3 || afterPlant {
				segments = append(segments, nil)
			}
		} else {
			segments = append(segments, nil)
		}
		seg := &segments[len(segments)-1]
		// Within a countdown keep only readings that do not go up (stray readings).
		if n := len(*seg); n > 0 && p.clock > (*seg)[n-1].clock+0.05 {
			continue
		}
		*seg = append(*seg, p)
	}
	// A countdown split by stray readings (fewer than 3, e.g. one 44.836 s reading inside the action
	// countdown at a wrong tick) continues where it stopped: the next countdown picks up at or just below
	// the last reading, with no plant in between. Without this the rest of the action countdown became a
	// "planted" phase whose length (its first reading rounded up) put every later time up to 1 s off.
	counted := segments[:0]
	for _, s := range segments {
		if len(s) < 3 {
			continue
		}
		if n := len(counted); n > 0 {
			last, first := counted[n-1][len(counted[n-1])-1], s[0]
			drop, gap := last.clock-first.clock, float64(first.tick-last.tick)
			if drop >= 0 && drop <= gap/20+0.5 && !(plant > last.tick && plant <= first.tick) {
				counted[n-1] = append(counted[n-1], s...)
				continue
			}
		}
		counted = append(counted, s)
	}
	if len(counted) == 0 {
		return roundClock{}, false
	}
	action := 0
	for k, s := range counted {
		if s[0].clock > counted[action][0].clock {
			action = k
		}
	}
	if counted[action][0].clock < 60 {
		return roundClock{}, false // no action countdown
	}
	rc := roundClock{precise: true, actionStart: counted[action][0].tick}
	for k, s := range counted {
		name := ""
		switch k {
		case action - 1:
			name = "prep"
		case action:
			name = "action"
		case action + 1:
			name = "planted"
		}
		if name == "" {
			continue
		}
		rc.phases = append(rc.phases, clockPhase{name: name, points: s, length: math.Ceil(s[0].clock - 0.001)})
		if name == "action" {
			rc.actionLength = rc.phases[len(rc.phases)-1].length
		}
	}
	// The action timer stops at 0:00 while a plant started before then is still running (the readings
	// stop at about 0.03 s; 0 readings are not kept), and the defuser timer starts when the plant
	// completes, up to a few seconds later. Elapsed time keeps running through that window: the plant's
	// own progress (seconds left, counting down in real time) gives the tick rate across it, else the
	// timer's rate on both sides. The planted phase then starts at the plant tick's real time.
	for k, ph := range rc.phases {
		if ph.name != "action" {
			continue
		}
		last := ph.points[len(ph.points)-1]
		rc.plantElapsed = rc.actionLength - last.clock
		if k+1 == len(rc.phases) || plant <= last.tick || plant >= rc.phases[k+1].points[0].tick {
			continue
		}
		rc.plantTick = plant
		rate := progressRate(plantFrames, last.tick, plant)
		if rate == 0 {
			rate = endRate(ph.points)
			if r2 := startRate(rc.phases[k+1].points); rate > 0 && r2 > 0 {
				rate = (rate + r2) / 2
			} else if rate == 0 {
				rate = r2
			}
		}
		if rate > 0 {
			rc.phases[k].endRate = rate
			rc.plantElapsed += float64(plant-last.tick) / rate
		}
	}
	// Ticks per second over the whole countdowns, for extrapolating beyond the readings.
	var ticks, seconds float64
	for _, ph := range rc.phases {
		a, b := ph.points[0], ph.points[len(ph.points)-1]
		ticks += float64(b.tick - a.tick)
		seconds += a.clock - b.clock
	}
	if seconds > 0 && ticks > 0 {
		rc.ticksPerSecond = ticks / seconds
	} else {
		rc.ticksPerSecond = 30
	}
	return rc, true
}

// endRate and startRate are the tick rates (ticks per second) over the last and first readings of a
// countdown (about 2 s), 0 when they cannot be measured.
func endRate(pts []clockPoint) float64 {
	return countdownRate(pts[max(0, len(pts)-1-rateWindow)], pts[len(pts)-1])
}

func startRate(pts []clockPoint) float64 {
	return countdownRate(pts[0], pts[min(rateWindow, len(pts)-1)])
}

// progressRate is the tick rate from tick from to tick to measured on a plant's progress (seconds
// left): 0 when the plant did not run over the whole span or ran less than 0.1 s of it.
func progressRate(frames []defuserFrame, from, to int) float64 {
	var pts []clockPoint
	for _, f := range frames {
		if f.text && f.left >= 0 {
			pts = append(pts, clockPoint{f.tick, f.left})
		}
	}
	if len(pts) < 2 || pts[0].tick > from || pts[len(pts)-1].tick < to {
		return 0
	}
	leftAt := func(tick int) float64 {
		k := sort.Search(len(pts), func(i int) bool { return pts[i].tick >= tick })
		if k == 0 || pts[k].tick == tick {
			return pts[k].clock
		}
		a, b := pts[k-1], pts[k]
		return a.clock + (b.clock-a.clock)*float64(tick-a.tick)/float64(b.tick-a.tick)
	}
	if seconds := leftAt(from) - leftAt(to); seconds >= 0.1 {
		return float64(to-from) / seconds
	}
	return 0
}

func countdownRate(a, b clockPoint) float64 {
	if b.tick > a.tick && a.clock > b.clock {
		return float64(b.tick-a.tick) / (a.clock - b.clock)
	}
	return 0
}

const rateWindow = 60 // readings, about 1–2 s

// preciseAt interpolates the precise readings; outside them it extrapolates with the local tick rate.
// The clock it returns can be negative past the end of a countdown (at() shows 0); elapsed keeps
// running.
func (rc roundClock) preciseAt(ph clockPhase, tick int) (clock, elapsed float64) {
	pts := ph.points
	rate := func(from, to int) float64 {
		a, b := pts[from], pts[to]
		if b.tick > a.tick && a.clock > b.clock {
			return float64(b.tick-a.tick) / (a.clock - b.clock)
		}
		return rc.ticksPerSecond
	}
	const window = rateWindow
	k := sort.Search(len(pts), func(i int) bool { return pts[i].tick >= tick })
	switch {
	case k == 0:
		clock = pts[0].clock + float64(pts[0].tick-tick)/rate(0, min(window, len(pts)-1))
	case k == len(pts) && ph.endRate > 0:
		clock = pts[k-1].clock - float64(tick-pts[k-1].tick)/ph.endRate
	case k == len(pts):
		clock = pts[k-1].clock - float64(tick-pts[k-1].tick)/rate(max(0, k-1-window), k-1)
	default:
		a, b := pts[k-1], pts[k]
		clock = a.clock + (b.clock-a.clock)*float64(tick-a.tick)/float64(b.tick-a.tick)
	}
	return clock, rc.elapsedOf(ph, clock)
}

// elapsedOf is the seconds since the action phase began when ph's timer reads clock; clockOf inverts it.
func (rc roundClock) elapsedOf(ph clockPhase, clock float64) float64 {
	switch ph.name {
	case "action":
		return rc.actionLength - clock
	case "planted":
		return rc.plantElapsed + ph.length - clock
	}
	return -clock // prep
}

func (rc roundClock) clockOf(ph clockPhase, elapsed float64) float64 {
	return rc.elapsedOf(ph, 0) - elapsed
}

// preciseBetween is the clock between two countdowns, after prev's last reading (or the plant tick)
// and before next's first one: elapsed time runs linearly from one to the other, so it never steps
// back where the two extrapolations disagree by a few hundredths (prep to action). The phase is the
// one whose timer that time falls on (the prep timer before the action began).
func (rc roundClock) preciseBetween(prev, next clockPhase, end, tick int) (phase string, clock, elapsed float64) {
	_, e0 := rc.preciseAt(prev, end)
	first := next.points[0]
	e1 := rc.elapsedOf(next, first.clock)
	elapsed = e0
	if first.tick > end {
		elapsed = e0 + (e1-e0)*float64(tick-end)/float64(first.tick-end)
	}
	if next.name == "action" && elapsed < 0 {
		return prev.name, rc.clockOf(prev, elapsed), elapsed
	}
	return next.name, rc.clockOf(next, elapsed), elapsed
}
