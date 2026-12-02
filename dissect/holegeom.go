package dissect

import (
	"fmt"
	"math"
)

// Geometric hole classes: what an opening allows, whether or not anyone used it (docs/FORMAT.md,
// "Hole geometry"). The opening is the union of the hole's discs (holes.go), rastered at 5 cm, with
// heights above the floor beside the hole (evidence floorZ, the higher side). Body sizes come from the
// replay: eye heights 1.6 m standing, 1.1 m crouched (aim.go); the crossings of 952 pro rounds
// (research/destruction/destruction_geometry.py) put the feet a median 0.0 m over the floor when walking through
// (p90 0.17 m) and vault sills at 0.83–1.27 m (p5–p90) with a median 1.24 m of opening above the sill.
//
//   - walkable: open from at most holeStep above the floor to holeStandBody, holeBodyWidth wide;
//   - crouchWalkable: the same up to holeCrouchBody only;
//   - vaultable: a sill between holeSillMin and holeSillMax with holeVaultClear open above it,
//     holeBodyWidth wide;
//   - head, crouch, foot: none of those, but an opening at least holeSightSize across in the band
//     players look through standing (holeCrouchBody–holeStandBody), crouched (holeFootTop–holeCrouchBody) or
//     prone (up to 0.6 m); the highest band wins;
//   - none: nothing a body or a sightline fits through.
//
// Studs: soft walls hold wooden studs. The author's answers (research/founder_destruction_answers.md,
// 2026-10-29) set which sources break them: all shotguns, slugs included, when close enough (#7); DMRs
// and LMGs never break wall studs but do break hatch studs, a DMR in about 3 or 4 shots and an LMG in many
// more (#8); the knife never, except Aruni's and Skopós's punches (#9), which the replay does not record;
// Sledge's hammer always on walls, never on floors (VOD review). The replay has no stud event, so the
// distance comes from the crossings of 520 pro rounds (research/destruction/destruction_studs.py): of wall
// holes at least 0.6 m², 0.6 m wide and 1 m high, those holding shotgun pellets fired from within 1, 2, 3,
// 4, 5 and 6 m of the eye were crossed 79, 67, 47, 22, 5 and 1 %, slugs (TCSG12, Glaive-12) 53, 48, 33, 31,
// 21 and 7 %; bullets only 0.6 % (43 of 7,014). The crossing rate falls off between 3 and 5 m for both, so
// shotStudRange is 4 m for every shotgun. A hole with studs left is never walkable, crouch-walkable or
// vaultable: its class drops to the sightline band (Fits keeps the body-sized class). Floors are never
// passable by any source because floor joists are metal, except hatches (floorGeometry). Openings made by
// melee and gadgets have no hits (destruction.go): gadget openings are added from blasts (charges.go,
// gadgets.go).
const (
	holeCell       = 0.05
	holeStep       = 0.3  // highest bottom of a walk-through opening, above the floor
	holeStandBody  = 1.75 // standing body: eye 1.6 m + head
	holeCrouchBody = 1.25 // crouched body: eye 1.1 m + head
	holeBodyWidth  = 0.45
	holeSillMin    = 0.3
	holeSillMax    = 1.35
	holeVaultClear = 0.75
	holeSightSize  = 0.10
)

// shotStudRange: shotguns (pellets and slugs) break studs when fired from within this many metres.
const shotStudRange = 4

// studRange is the range (metres from the eye) within which a hole source breaks wall studs, or 0.
func studRange(s HoleSource) float32 {
	if s.ItemClass == "shotgun" || s.ItemClass == "slug shotgun" {
		return shotStudRange
	}
	return 0
}

// Hatch studs (author #8): DMRs open a hatch in about 3 or 4 shots, LMGs in many more; shotguns from
// within shotStudRange.
const (
	dmrHatchShots = 3
	lmgHatchShots = 12
)

// HoleGeometry is a wall hole's opening and what it allows.
type HoleGeometry struct {
	Class       string   `json:"class"`          // walls: walkable, crouchWalkable, vaultable, head, crouch, foot, none; floors: floor, hatch, hatchOpen
	Fits        string   `json:"fits,omitempty"` // the class from the opening alone, before studs
	Bottom      float32  `json:"bottom"`         // lowest open point above the floor
	Top         float32  `json:"top"`            // highest open point above the floor
	Width       float32  `json:"width"`          // widest open row
	Sill        *float32 `json:"sill,omitempty"` // vaultable: the sill height
	Clear       float32  `json:"clear"`          // body class: the clear width at body height
	StudsBroken *bool    `json:"studsBroken,omitempty"`
	StudsBy     string   `json:"studsBy,omitempty"` // the source that broke them, or why they stand
	ClassBy     string   `json:"classBy,omitempty"` // author rule (charges.go); empty: from the opening
	Note        string   `json:"note,omitempty"`
	// ChargeHeight: a charge opening's charge centre above the floor below it (charges.go).
	ChargeHeight *float32 `json:"chargeHeight,omitempty"`
}

// wallHammers are the impacts of Sledge's hammer on walls (blasts.go, surface.go: by height).
func (r *Reader) wallHammers() []Blast {
	var out []Blast
	for _, b := range r.Blasts {
		if b.Gadget == "Breaching Hammer" && b.Surface == "wall" {
			out = append(out, b)
		}
	}
	return out
}

// hammerReach is how far around its impact a hammer swing breaks a wall's studs (metres along the
// wall); the hole is the bullet discs, so a swing counts when it lands on or beside them.
const hammerReach = 0.75

// floorGeometry: floors are never passable, whatever hits them, because their joists are metal; hatches
// are the exception (wooden studs) and open when the hatch cover is removed. Author's rule from VOD
// (2026-10-29): "never studs in floors (other than hatches), since floor studs are metal".
func (r *Reader) floorGeometry(h *Hole) *HoleGeometry {
	no := false
	g := &HoleGeometry{Class: "floor", Fits: "floor", StudsBroken: &no, StudsBy: "floor joists are metal"}
	near := func(p Vec3) bool {
		for _, d := range h.Discs {
			c := add(h.Origin, add(scale(h.U, d[0]), scale(h.V, d[1])))
			if math.Hypot(float64(c.X-p.X), float64(c.Y-p.Y)) < 0.9 && abs32(c.Z-p.Z) < 0.6 {
				return true
			}
		}
		return false
	}
	// this round's hatch covers (removed: broken open), then the map's hatch table (a round lists a
	// cover only when it changes)
	for _, e := range r.Entities {
		if e.Type == "hatch cover" && e.Position != nil && near(*e.Position) {
			g.Fits, g.Class, g.StudsBy = "hatch", "hatch", "hatch: wooden studs, passable once broken open"
			if e.Removed != nil {
				yes := true
				g.Class, g.StudsBroken = "hatchOpen", &yes
			}
			return g
		}
	}
	for _, p := range mapHatches[r.Header.Map.String()] {
		if near(p) {
			g.Fits, g.Class, g.StudsBy = "hatch", "hatch", "hatch: wooden studs, passable once broken open"
			hatchStuds(g, h, r.hatchReinforced(p, h.Last.Tick))
			return g
		}
	}
	return g
}

// hatchStuds opens an unreinforced hatch whose hits break its studs (author #7, #8).
func hatchStuds(g *HoleGeometry, h *Hole, reinforced bool) {
	if reinforced {
		return
	}
	for _, s := range h.Sources {
		var by string
		switch {
		case studRange(s) > 0 && s.MinRange > 0 && s.MinRange <= studRange(s):
			by = fmt.Sprintf("%s within %g m", s.Item, studRange(s))
		case s.ItemClass == "DMR" && s.Shots >= dmrHatchShots:
			by = fmt.Sprintf("%s, %d shots", s.Item, s.Shots)
		case s.ItemClass == "LMG" && s.Shots >= lmgHatchShots:
			by = fmt.Sprintf("%s, %d shots", s.Item, s.Shots)
		}
		if by != "" {
			yes := true
			g.Class, g.StudsBroken, g.StudsBy = "hatchOpen", &yes, "hatch studs broken by "+by
			return
		}
	}
}

func (h *Hole) geometry(hammers []Blast) *HoleGeometry {
	if h.Surface != "wall" || h.Evidence == nil || h.Evidence.FloorZ == nil || len(h.Discs) == 0 {
		return nil
	}
	umin, umax, vmin, vmax := h.extent()
	nu, nv := int((umax-umin)/holeCell)+1, int((vmax-vmin)/holeCell)+1
	if nu*nv > 400*400 {
		return nil
	}
	floor := *h.Evidence.FloorZ - h.Origin.Z // floor in v
	open := make([][]bool, nu)
	g := &HoleGeometry{Bottom: float32(math.Inf(1)), Top: float32(math.Inf(-1))}
	for i := range open {
		open[i] = make([]bool, nv)
		for j := range open[i] {
			u, v := umin+(float32(i)+0.5)*holeCell, vmin+(float32(j)+0.5)*holeCell
			open[i][j] = h.inside(u, v, 0)
			if open[i][j] {
				g.Bottom, g.Top = min32(g.Bottom, v-floor-holeCell/2), max32(g.Top, v-floor+holeCell/2)
			}
		}
	}
	for j := 0; j < nv; j++ {
		run := 0
		for i := 0; i < nu; i++ {
			if open[i][j] {
				run++
				g.Width = max32(g.Width, float32(run)*holeCell)
			} else {
				run = 0
			}
		}
	}
	row := func(z float32) int { return int((z + floor - vmin) / holeCell) }
	// clear width of the band [a, b] above the floor: the longest run of columns open over all of it
	band := func(a, b float32) float32 {
		ja, jb := max(row(a), 0), row(b)
		if jb >= nv || ja > jb {
			return 0
		}
		best, run := float32(0), 0
		for i := 0; i < nu; i++ {
			ok := true
			for j := ja; j <= jb && ok; j++ {
				ok = open[i][j]
			}
			if ok {
				run++
				best = max32(best, float32(run)*holeCell)
			} else {
				run = 0
			}
		}
		return best
	}
	g.Bottom, g.Top, g.Width = round3(g.Bottom), round3(g.Top), round3(g.Width)
	switch {
	case g.Bottom <= holeStep && band(holeStep, holeStandBody) >= holeBodyWidth:
		g.Fits, g.Clear = "walkable", band(holeStep, holeStandBody)
	case g.Bottom <= holeStep && band(holeStep, holeCrouchBody) >= holeBodyWidth:
		g.Fits, g.Clear = "crouchWalkable", band(holeStep, holeCrouchBody)
	}
	if g.Fits == "" {
		// vault: the lowest sill with a clear opening above it
		for s := float32(holeSillMin); s <= holeSillMax; s += holeCell {
			if w := band(s, s+holeVaultClear); w >= holeBodyWidth {
				sill := round3(s)
				g.Fits, g.Sill, g.Clear = "vaultable", &sill, w
				break
			}
		}
	}
	sight := ""
	for _, b := range []struct {
		name string
		a, b float32
	}{{"head", holeCrouchBody, holeStandBody}, {"crouch", 0.6, holeCrouchBody}, {"foot", 0.05, 0.6}} {
		ja, jb := max(row(b.a), 0), min(row(b.b), nv-1)
		for j := ja; j <= jb && sight == ""; j++ {
			for i := 0; i < nu; i++ {
				// an opening holeSightSize across: a 2×2 block of cells
				k := int(holeSightSize / holeCell)
				if i+k > nu || j+k > nv {
					continue
				}
				ok := true
				for di := 0; di < k && ok; di++ {
					for dj := 0; dj < k && ok; dj++ {
						ok = open[i+di][j+dj]
					}
				}
				if ok {
					sight = b.name
					break
				}
			}
		}
		if sight != "" {
			break
		}
	}
	if g.Fits == "" {
		g.Fits = sight
		if g.Fits == "" {
			g.Fits = "none"
		}
	}
	g.Clear = round3(g.Clear)
	// studs
	broken, by := false, "bullets only"
	for _, s := range h.Sources {
		if r := studRange(s); s.MinRange > 0 && s.MinRange <= r {
			broken, by = true, fmt.Sprintf("%s within %g m", s.Item, r)
			break
		}
	}
	if !broken {
		// Sledge's hammer always breaks wall studs (author, VOD 2026-10-29)
		for _, b := range hammers {
			s, u, v := h.wallFrame(b.Position)
			if abs32(s) < 0.5 && h.inside(u, v, hammerReach) {
				broken, by = true, "Breaching Hammer ("+b.Player+")"
				break
			}
		}
	}
	if !broken {
		for _, s := range h.Sources {
			if studRange(s) > 0 {
				by = "stud-breaking weapons only from farther"
			}
		}
		if by == "bullets only" && (len(h.Sources) == 0 || h.Sources[0].Kind != "gun") {
			by = "no gun source"
		}
	}
	g.StudsBroken, g.StudsBy = &broken, by
	g.Class = g.Fits
	if !broken && (g.Fits == "walkable" || g.Fits == "crouchWalkable" || g.Fits == "vaultable") {
		g.Class = sight
		if g.Class == "" {
			g.Class = "none"
		}
	}
	// Buck's Skeleton Key (author #6): with good placement 1 shell crouch or vault, 2 walk. Pros are near
	// perfect, so the shell count sets the class when the shells came from within the stud range.
	for _, s := range h.Sources {
		if s.Item == "Skeleton Key" && s.MinRange > 0 && s.MinRange <= shotStudRange && s.Shots > 0 {
			cls := crouchOrVault(h.Origin.Z - *h.Evidence.FloorZ)
			if s.Shots >= 2 {
				cls = "walkable"
			}
			if rank(cls) > rank(g.Class) {
				g.Class, g.ClassBy = cls, fmt.Sprintf("author rule: Skeleton Key, %d shells", s.Shots)
			}
		}
	}
	return g
}

// rank orders classes by what a body can do through them.
func rank(c string) int {
	switch c {
	case "walkable":
		return 4
	case "crouchWalkable", "vaultable":
		return 3
	case "head", "crouch", "foot":
		return 1
	}
	return 0
}
