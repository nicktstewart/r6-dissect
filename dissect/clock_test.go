package dissect

import (
	"encoding/binary"
	"math"
	"testing"
)

// timerReplay writes one millisecond timer reading per tick, each in its own tick block, as the
// replay does: [u32 tick][u32 size][u32 0] 22 18 37 46 6C 04 [u32 ms].
func timerReplay(readings []timerPoint) *Reader {
	var b []byte
	for _, p := range readings {
		b = binary.LittleEndian.AppendUint32(b, uint32(p.tick))
		b = binary.LittleEndian.AppendUint32(b, 10)
		b = binary.LittleEndian.AppendUint32(b, 0)
		b = append(b, 0x22)
		b = append(b, timerMsMarker...)
		b = binary.LittleEndian.AppendUint32(b, uint32(p.ms))
	}
	return &Reader{b: b}
}

// countdown appends readings from seconds down to (not including) 0 at rate ticks per second,
// starting at tick; it returns the tick after the last reading. Readings of 0 are not written (the
// replay's 0 readings are dropped by readTimerMs anyway).
func countdown(pts []timerPoint, tick int, seconds, rate float64) ([]timerPoint, int) {
	for k := 0; ; k++ {
		ms := int(math.Round((seconds - float64(k)/rate) * 1000))
		if ms <= 0 {
			return pts, tick + k
		}
		pts = append(pts, timerPoint{tick + k, ms})
	}
}

// plantProgress is a plant's defuser frames: seconds left from 7 at start to 0 at end.
func plantProgress(start, end int) []defuserFrame {
	var frames []defuserFrame
	for t := start; t <= end; t++ {
		frames = append(frames, defuserFrame{tick: t, text: true, left: 7 * float64(end-t) / float64(end-start), kind: -1})
	}
	return frames
}

func checkMonotonic(t *testing.T, rc roundClock, from, to int) {
	t.Helper()
	prev := math.Inf(-1)
	for tick := from; tick <= to; tick++ {
		_, clock, elapsed := rc.at(tick)
		if elapsed < prev {
			t.Fatalf("time goes back at tick %d: %.2f after %.2f", tick, elapsed, prev)
		}
		if clock < 0 {
			t.Fatalf("clock %.2f < 0 at tick %d", clock, tick)
		}
		prev = elapsed
	}
}

func near(t *testing.T, what string, got, want, tol float64) {
	t.Helper()
	if math.Abs(got-want) > tol {
		t.Errorf("%s = %.3f, want %.3f ± %.2f", what, got, want, tol)
	}
}

// A plant started at 0:05 completes 2 s after the action timer ran out. The timer's readings stop at
// 0:00 and the defuser timer starts at the plant: time must keep running through the stall, and the
// planted phase must start at 182 s, not 180 s.
func TestClockPlantCompletesAfterZero(t *testing.T) {
	const rate = 30.0
	pts, tick := countdown(nil, 1, 45, rate) // prep
	pts, tick = countdown(pts, tick, 180, rate)
	actionEnd := tick                // first tick at 0:00
	plant := actionEnd + int(2*rate) // the plant completes 2 s later
	pts, _ = countdown(pts, plant+1, 45-1/rate, rate)
	frames := plantProgress(plant-int(7*rate), plant)

	rc := timerReplay(pts).newRoundClock(frames)
	if !rc.precise {
		t.Fatal("no precise clock")
	}
	checkMonotonic(t, rc, 1, plant+int(45*rate)+100)

	phase, clock, elapsed := rc.at(plant - int(rate))
	if phase != "action" || clock != 0 {
		t.Errorf("1 s before the plant: %s %.2f, want action 0:00", phase, clock)
	}
	near(t, "time 1 s before the plant", elapsed, 181, 0.05)
	_, _, elapsed = rc.at(plant)
	near(t, "time at the plant", elapsed, 182, 0.05)
	_, _, elapsed = rc.at(plant - int(7*rate))
	near(t, "time at the plant's start", elapsed, 175, 0.05)
	phase, clock, elapsed = rc.at(plant + int(3*rate))
	if phase != "planted" {
		t.Errorf("3 s after the plant: phase %s", phase)
	}
	near(t, "defuser timer 3 s after the plant", clock, 42, 0.05)
	near(t, "time 3 s after the plant", elapsed, 185, 0.05)
}

// The tick rate changes during the stall (as it does within phases): the plant's own progress gives
// the stall's length, not the timer's rate before or after it.
func TestClockStallUsesPlantProgress(t *testing.T) {
	pts, tick := countdown(nil, 1, 45, 30)
	pts, tick = countdown(pts, tick, 180, 30)
	actionEnd := tick
	plant := actionEnd + 3*45 // 3 s at 45 ticks/s
	pts, _ = countdown(pts, plant+1, 45-1.0/30, 30)
	// 4 s of the plant at 30 ticks/s before 0:00, then 3 s at 45 ticks/s.
	var frames []defuserFrame
	for tk := actionEnd - 4*30; tk <= plant; tk++ {
		left := 3 * float64(plant-tk) / float64(plant-actionEnd)
		if tk < actionEnd {
			left = 3 + float64(actionEnd-tk)/30
		}
		frames = append(frames, defuserFrame{tick: tk, text: true, left: left, kind: -1})
	}
	rc := timerReplay(pts).newRoundClock(frames)
	checkMonotonic(t, rc, 1, plant+1500)
	_, _, elapsed := rc.at(plant)
	near(t, "time at the plant", elapsed, 183, 0.05)
	_, clock, elapsed := rc.at(plant + 90)
	near(t, "defuser timer 3 s after the plant", clock, 42, 0.05)
	near(t, "time 3 s after the plant", elapsed, 186, 0.05)
}

// A plant that completes before 0:00 (the action timer jumps to the defuser timer) is unchanged, and
// the action timer stopping at 0:00 at the round's end (time out, or a plant cut short) reads 0:00
// while time keeps running.
func TestClockNormalPlantAndTimeOut(t *testing.T) {
	pts, tick := countdown(nil, 1, 45, 30)
	start := tick
	pts, tick = countdown(pts, tick, 180, 30)
	end := tick
	rc := timerReplay(pts).newRoundClock(nil)
	checkMonotonic(t, rc, 1, end+300)
	phase, clock, elapsed := rc.at(end + 60)
	if phase != "action" || clock != 0 {
		t.Errorf("2 s after time ran out: %s %.2f, want action 0:00", phase, clock)
	}
	near(t, "time 2 s after time ran out", elapsed, 182, 0.05)

	pts, _ = countdown(nil, 1, 45, 30)
	pts, tick = countdown(pts, start, 180, 30)
	plant := start + 100*30 // completes at 80 s left
	var action []timerPoint
	for _, p := range pts {
		if p.tick <= plant {
			action = append(action, p)
		}
	}
	action, _ = countdown(action, plant+1, 45-1.0/30, 30)
	rc = timerReplay(action).newRoundClock(plantProgress(plant-210, plant))
	checkMonotonic(t, rc, 1, plant+1500)
	if rc.plantTick != 0 {
		t.Errorf("plantTick = %d for a plant before 0:00", rc.plantTick)
	}
	_, _, elapsed = rc.at(plant)
	near(t, "time at the plant", elapsed, 100, 0.05)
	_, clock, elapsed = rc.at(plant + 300)
	near(t, "defuser timer 10 s after the plant", clock, 35, 0.05)
	near(t, "time 10 s after the plant", elapsed, 110, 0.05)
}

// Between prep's last reading and action's first, time runs from one to the other without stepping
// back, even when the two countdowns' extrapolations disagree.
func TestClockPrepToActionBridge(t *testing.T) {
	pts, tick := countdown(nil, 1, 45, 30)
	// Action's first reading comes 10 ticks later and reads 179.80 (its own extrapolation puts the
	// action start a few hundredths later than prep's end).
	pts, _ = countdown(pts, tick+10, 179.80, 30)
	rc := timerReplay(pts).newRoundClock(nil)
	checkMonotonic(t, rc, 1, tick+600)
	phase, _, elapsed := rc.at(tick + 9)
	if phase != "action" || elapsed > 0.2 || elapsed < 0 {
		t.Errorf("just before action's first reading: %s %.2f", phase, elapsed)
	}
}

// A stray reading inside the action countdown (one 44.836 s reading at a wrong tick, seen in about 1 %
// of rounds) does not split it: the countdown continues, with no planted phase and no offset after it.
func TestClockStrayReadingDoesNotSplitAction(t *testing.T) {
	pts, tick := countdown(nil, 1, 45, 30)
	start := tick
	pts, _ = countdown(pts, tick, 180, 30)
	stray := start + 150 // 5 s into the action
	var with []timerPoint
	for _, p := range pts {
		if p.tick == stray {
			with = append(with, timerPoint{p.tick, 44836})
			continue
		}
		with = append(with, p)
	}
	rc := timerReplay(with).newRoundClock(nil)
	checkMonotonic(t, rc, 1, start+180*30+100)
	for _, ph := range rc.phases {
		if ph.name == "planted" {
			t.Fatal("stray reading made a planted phase")
		}
	}
	phase, clock, elapsed := rc.at(start + 100*30)
	if phase != "action" {
		t.Errorf("phase %s at 100 s", phase)
	}
	near(t, "clock at 100 s", clock, 80, 0.05)
	near(t, "time at 100 s", elapsed, 100, 0.05)
}

// A custom game's action phase can run 30 minutes.
func TestClockLongCustomRound(t *testing.T) {
	pts, tick := countdown(nil, 1, 45, 30)
	pts, _ = countdown(pts, tick+1, 1800, 1500)
	rc := timerReplay(pts).newRoundClock(nil)
	phase, _, elapsed := rc.at(tick + 1)
	if phase != "action" || elapsed > 0.2 {
		t.Errorf("start of a 30-minute action phase: %s %.2f", phase, elapsed)
	}
}
