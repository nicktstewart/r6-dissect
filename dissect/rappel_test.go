package dissect

import (
	"math"
	"testing"
)

// axisAngle builds a quaternion [x, y, z, w] rotating by angle (radians) about a unit axis.
func axisAngle(ax, ay, az, angle float64) [4]float32 {
	s, c := math.Sin(angle/2), math.Cos(angle/2)
	return [4]float32{float32(ax * s), float32(ay * s), float32(az * s), float32(c)}
}

func TestWallFrames(t *testing.T) {
	upright := axisAngle(0, 0, 1, 0.3)                 // turned about Z only
	onWall := [4]float32{0.5, 0.5, 0.5, 0.5}           // up axis (+Z) out of the wall (+X), forward (+Y) up
	onWallHeadDown := [4]float32{-0.5, 0.5, -0.5, 0.5} // up axis +X, forward down
	if z := 2 * (onWallHeadDown[1]*onWallHeadDown[2] + onWallHeadDown[0]*onWallHeadDown[3]); z > -0.5 {
		t.Fatalf("test quaternion: forward z %.2f, want down", z)
	}
	qs := []tickQuat{
		{100, upright},
		{110, onWall},
		{120, onWallHeadDown},
		{150, onWall},
		{170, upright},
		{200, onWall},
	}
	spans := wallFrames(qs, 300)
	if len(spans) != 2 {
		t.Fatalf("got %d spans, want 2: %+v", len(spans), spans)
	}
	if s := spans[0]; s.from != 110 || s.to != 170 || s.open || len(s.inverted) != 1 || s.inverted[0] != [2]int{120, 150} {
		t.Errorf("first span %+v, want 110-170 inverted 120-150", s)
	}
	if s := spans[1]; s.from != 200 || s.to != 300 || !s.open {
		t.Errorf("second span %+v, want 200-300 open", s)
	}
}

func TestWallNormal(t *testing.T) {
	// The hook leans 45° out over a wall facing -Y (local +Z rotated about X by +45° points to -Y, up).
	lean := axisAngle(1, 0, 0, math.Pi/4)
	trail := []ropeEvent{{tick: 1, pos: &Vec3{0, 5, 10}}, {tick: 2, pos: &Vec3{2, 5, 10}}}
	x, y, ok := wallNormal([][4]float32{lean}, trail)
	if !ok || math.Abs(float64(x)) > 1e-6 || math.Abs(float64(y)+1) > 1e-6 {
		t.Errorf("normal (%.3f, %.3f), want (0, -1)", x, y)
	}
	if s := compassSide(x, y); s != "S" {
		t.Errorf("side %s, want S", s)
	}
	// Without lateral movement the lean alone, snapped to 45°.
	x, y, _ = wallNormal([][4]float32{axisAngle(0.995, 0.0998, 0, math.Pi/4)}, trail[:1])
	if math.Abs(float64(x)) > 1e-6 || math.Abs(float64(y)+1) > 1e-6 {
		t.Errorf("snapped normal (%.3f, %.3f), want (0, -1)", x, y)
	}
}
