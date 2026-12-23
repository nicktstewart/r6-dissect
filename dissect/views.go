package dissect

import (
	"encoding/binary"
	"math"
	"sort"
)

// Views: the camera or drone each player looks through (docs/format/actions.md#which-camera-or-drone).
// The observation view model (readObservation) links to a view model of the tool on screen:
//
//	op 1A/1B on the view model: 10 15 2E DB [u64 tool view model]
//	op 22/23 on the tool view model: 3E AA D3 0A 08 [u64 tool]   the camera's or drone's entity
//	op 22/23 on the tool view model: C7 A4 35 5B 04 [u32 kind]   1 the map's camera, 2 a drone, others gadgets
//
// and the player's entry in the controller channel has where they turn it (controllerLooks). A camera of the
// map stands where its static spawn record says; drones and gadgets are in Entities.
const (
	hudObservedTool uint32 = 0xDB2E1510
	hudToolEntity   uint32 = 0x0AD3AA3E
	hudToolKind     uint32 = 0x5B35A4C7
)

const viewKindCamera = 1

// View is a stretch in which a player looks through one camera or drone.
type View struct {
	Username  string      `json:"username"`
	TeamIndex int         `json:"teamIndex"`
	Start     EntityTime  `json:"start"`
	End       *EntityTime `json:"end,omitempty"`
	Tool      uint64      `json:"tool"`
	Kind      int         `json:"kind"`
	// Position is where a camera of the map stands; other tools are in Entities.
	Position *Vec3 `json:"position,omitempty"`
	// Rest is where a camera points before the player turns it, degrees: heading counterclockwise from +X, and
	// up. Absent for drones, which look along the heading of their samples. RestGuess marks a heading that is
	// not known: a camera lying on a floor.
	Rest      *[2]float64 `json:"rest,omitempty"`
	RestGuess bool        `json:"restGuess,omitempty"`
	// Look is where the player turns it: seconds (EntityTime.Time), then degrees to add to the heading (Rest's or
	// the drone's) and to its tilt. Each entry holds until the next.
	Look [][3]float64 `json:"look,omitempty"`
}

// controllerLook is a player's view angles through a tool, radians.
type controllerLook struct {
	tick       int
	yaw, pitch float32
}

// controllerLooks reads each player's view angles from the controller channel. An entry is
//
//	[u8 count] count × [u64 player ID][u8 type][u8 mask][header rest][fields]
//
// as the player lists of bodies.go; type bit 0x40 puts the u64 entity the player controls before the fields, and
// the mask's 8-byte field (0x04 from Y11S4, 0x10 before) is [f32 yaw][f32 pitch]. The recording player's header
// has no 0xFF at its end.
func (r *Reader) controllerLooks() map[string][]controllerLook {
	names := make(map[uint64]string)
	for _, p := range r.Header.Players {
		if p.ID != 0 && p.ReplacedBy == "" {
			names[p.ID] = p.Username
		}
	}
	out := make(map[string][]controllerLook)
	for _, e := range r.channel(ControllerChannel) {
		b := r.b[e.Off : e.Off+e.Len]
		if len(b) == 0 {
			continue
		}
		p := 1
		for k := 0; k < int(b[0]) && p+10 <= len(b); k++ {
			id := binary.LittleEndian.Uint64(b[p:])
			name, ok := names[id]
			if !ok {
				break
			}
			kind, mask := b[p+8], b[p+9]
			p += 10
			if kind&0x18 == 0x18 {
				p += 2
			}
			if id != r.Header.RecordingPlayerID {
				if p >= len(b) || b[p] != 0xFF {
					break
				}
				p++
			}
			if r.Header.CodeVersion < Y11S4 {
				break // the older mask has fields before this one: not checked
			}
			if kind&0x40 != 0 {
				p += 8
			}
			if mask&0x04 != 0 {
				if p+8 > len(b) {
					break
				}
				yaw, pitch := float32At(b, p), float32At(b, p+4)
				if math.Abs(float64(yaw)) < 7 && math.Abs(float64(pitch)) < 1.6 {
					out[name] = append(out[name], controllerLook{e.Tick, yaw, pitch})
				}
				p += 8
			}
			if mask&0x01 != 0 {
				p += 8
			}
		}
	}
	return out
}

// shownTool is the tool a tool view model stands for.
type shownTool struct {
	id   uint64
	kind int
}

// openingTools reads the tool view models that exist when the recording starts, from the prelude blocks: the
// same writes as the channel's ([0x23][u64 view model][hash][u8 len][value], then 0x22 writes on the same one).
func (r *Reader) openingTools() map[uint64]shownTool {
	out := make(map[uint64]shownTool)
	entity := binary.LittleEndian.AppendUint32(nil, hudToolEntity)
	kind := append(binary.LittleEndian.AppendUint32([]byte{0x22}, hudToolKind), 4)
	for _, e := range preludeBlocks(r.b) {
		b := r.b[e.Off : e.Off+e.Len]
		for i := indexFrom(b, entity, 0); i >= 0; i = indexFrom(b, entity, i+1) {
			if i < 9 || b[i-9] != 0x23 || i+13 > len(b) || b[i+4] != 8 {
				continue
			}
			t := shownTool{id: binary.LittleEndian.Uint64(b[i+5:])}
			if k := indexFrom(b[:min(len(b), i+40)], kind, i+13); k >= 0 && k+10 <= len(b) {
				t.kind = int(binary.LittleEndian.Uint32(b[k+6:]))
			}
			out[binary.LittleEndian.Uint64(b[i-8:])] = t
		}
	}
	return out
}

// toolViews turns the observation ops (tick order) into stretches; owners maps each observation view model to its
// player, tools each tool view model to what it stands for when the recording starts.
func (r *Reader) toolViews(ops []hudOp, owners map[uint64]string, tools map[uint64]shownTool, clock roundClock) []View {
	screen := make(map[string]uint64) // player → the tool view model on their screen
	open := make(map[string]int)      // player → their open stretch in views
	on := make(map[string]bool)
	var views []View
	// show brings a player's stretch up to date with the flag and the tool on their screen.
	show := func(name string, tick int) {
		t := tools[screen[name]]
		if i, ok := open[name]; ok {
			if on[name] && views[i].Tool == t.id {
				views[i].Kind = t.kind
				return
			}
			end := clock.time(tick)
			views[i].End = &end
			delete(open, name)
		}
		if !on[name] || t.id == 0 {
			return
		}
		team := -1
		if p := r.PlayerIndexByUsername(name); p >= 0 {
			team = r.Header.Players[p].TeamIndex
		}
		open[name] = len(views)
		views = append(views, View{Username: name, TeamIndex: team, Start: clock.time(tick), Tool: t.id, Kind: t.kind})
	}
	// The writes of one tick belong together: the flag comes before the tool it is about.
	changed := make(map[string]bool)
	tick := math.MinInt
	settle := func() {
		for name := range changed {
			show(name, tick)
			delete(changed, name)
		}
	}
	for _, op := range ops {
		if op.tick != tick {
			settle()
			tick = op.tick
		}
		if name, ok := owners[op.obj]; ok {
			switch {
			case op.hash == hudObservedTool && (op.code == 0x1A || op.code == 0x1B):
				screen[name], changed[name] = op.ref, true
			case op.hash == hudIsObservingTool && len(op.value) == 1:
				on[name], changed[name] = op.value[0] != 0, true
			}
			continue
		}
		t := tools[op.obj]
		switch {
		case op.hash == hudToolEntity && len(op.value) == 8:
			t.id = binary.LittleEndian.Uint64(op.value)
		case op.hash == hudToolKind && len(op.value) == 4:
			t.kind = int(binary.LittleEndian.Uint32(op.value))
		default:
			continue
		}
		tools[op.obj] = t
		for name, vm := range screen {
			if vm == op.obj {
				changed[name] = true
			}
		}
	}
	settle()
	sort.SliceStable(views, func(a, b int) bool {
		if views[a].Start.Tick != views[b].Start.Tick {
			return views[a].Start.Tick < views[b].Start.Tick
		}
		return views[a].Username < views[b].Username
	})
	return views
}

// restingDirection is where a camera with rotation q points before it is turned (heading, up; degrees). Turning
// adds to the heading and the tilt, about the world's vertical, however the camera is mounted. A camera of the map
// looks along its +Y, a gadget along its +Z, out of the surface it is on. On a ceiling that is straight down and the
// heading is that of its -Y axis; on a floor the heading is not known (guess).
func restingDirection(q [4]float32, mapCamera bool) (rest [2]float64, guess bool) {
	axis := Vec3{Z: 1}
	if mapCamera {
		axis = Vec3{Y: 1}
	}
	f := quatRotate(q, axis)
	rest[1] = math.Asin(math.Max(-1, math.Min(1, float64(f.Z)))) * 180 / math.Pi
	if math.Hypot(float64(f.X), float64(f.Y)) < 0.008 {
		f = quatRotate(q, Vec3{Y: -1})
		guess = rest[1] > 0
	}
	rest[0] = math.Atan2(float64(f.Y), float64(f.X)) * 180 / math.Pi
	return [2]float64{round2(rest[0]), round2(rest[1])}, guess
}

// Tools that drive or fly look along the heading of their samples: drones (2 and 3), Yokai (4), RCE-Ratero (10),
// Kludge (13) and Skopos' other shell (18).
var drivenViewKinds = map[int]bool{2: true, 3: true, 4: true, 10: true, 13: true, 18: true}

func (r *Reader) readViews(clock roundClock) {
	owners := observationOwners(r.b)
	if len(owners) == 0 {
		return
	}
	views := r.toolViews(append(r.openingObservation(owners), r.hudOps()...), owners, r.openingTools(), clock)
	frames, looks := r.staticFrames(), r.controllerLooks()
	turned := make(map[uint64][4]float32)
	for i := range r.Entities {
		if e := &r.Entities[i]; e.lastTurn != [4]float32{} {
			turned[e.Entity] = e.lastTurn
		}
	}
	for i := range views {
		v := &views[i]
		if f, ok := frames[v.Tool]; ok && v.Kind == viewKindCamera {
			rest, guess := restingDirection(f.rot, true)
			v.Position, v.Rest, v.RestGuess = &f.pos, &rest, guess
		} else if q, ok := turned[v.Tool]; ok && !drivenViewKinds[v.Kind] {
			rest, guess := restingDirection(q, false)
			v.Rest, v.RestGuess = &rest, guess
		}
		// only changes are sent: the angles before the first one here are the last ones before it
		list := looks[v.Username]
		until := math.MaxInt
		if v.End != nil {
			until = v.End.Tick
		}
		for k := max(0, sort.Search(len(list), func(k int) bool { return list[k].tick > v.Start.Tick })-1); k < len(list) && list[k].tick < until; k++ {
			l := list[k]
			v.Look = append(v.Look, [3]float64{max(v.Start.Time, clock.time(l.tick).Time), round2(float64(l.yaw) * 180 / math.Pi), round2(float64(l.pitch) * 180 / math.Pi)})
		}
	}
	r.Views = views
}
