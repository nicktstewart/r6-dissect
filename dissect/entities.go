package dissect

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"math"
	"sort"
	"strings"

	"github.com/rs/zerolog/log"
)

// spawnMarker starts the record that creates an entity:
// [u64 entity][u32 length][spawnMarker][u64 entity][u32 0][f32 x, y, z][8 bytes][f32 qz, qw][u8]
// [u64 sibling entity][u32 n][n × u32 tag][u32 asset][u8]...
// Entities created in an inventory sit at (0, 0, -100) until deployed.
var spawnMarker = []byte{0x61, 0x73, 0x85, 0xFE}

// removeMarker ends an entity (destroyed, picked up or expired): [u64 entity][u32 4][removeMarker][u32 tick].
var removeMarker = []byte{0x63, 0x73, 0x85, 0xFE}

const (
	spawnKindCharacter = 478
	spawnKindDrone     = 154
	hiddenZ            = -50 // below this an entity is in an inventory, not in the world
)

type Vec3 struct {
	X float32 `json:"x"`
	Y float32 `json:"y"`
	Z float32 `json:"z"`
}

type EntityTime struct {
	Tick  int     `json:"tick"`
	Phase string  `json:"phase"`
	Clock float64 `json:"clock"`
	Time  float64 `json:"time"`
}

// WorldEntity is a spawned object that appeared in the world: a drone, gadget or other deployable.
type WorldEntity struct {
	Entity   uint64   `json:"entity"`
	Kind     int      `json:"kind"`  // spawn record length; groups entity classes
	Asset    string   `json:"asset"` // u32 type hash, hex
	Tags     []string `json:"tags"`
	Type     string   `json:"type,omitempty"`
	Operator string   `json:"operator,omitempty"` // operator whose gadget this asset is
	Owner    string   `json:"owner,omitempty"`
	OwnerBy  string   `json:"ownerBy,omitempty"` // how the replay names Owner; see the owner* constants
	// OwnerGuess is a candidate placer when the replay names none, never an owner: the closest player
	// within 3 m when it was placed (OwnerGuessBy "nearest").
	OwnerGuess   string           `json:"ownerGuess,omitempty"`
	OwnerGuessBy string           `json:"ownerGuessBy,omitempty"`
	Spawned      EntityTime       `json:"spawned"`
	Placed       *EntityTime      `json:"placed,omitempty"` // first update in the world
	Position     *Vec3            `json:"position,omitempty"`
	Rotation     *[4]float32      `json:"rotation,omitempty"` // quaternion x, y, z, w when placed
	LastSeen     *EntityTime      `json:"lastSeen,omitempty"`
	Removed      *EntityTime      `json:"removed,omitempty"`
	Samples      []MovementSample `json:"samples,omitempty"` // only for entities that move
	// Owners are the later updates that name another player than the placer, in order: a drone Mozzie
	// captured, a weapon or gadget picked up (r6-rec-reverse owners.csv).
	Owners []OwnerChange `json:"owners,omitempty"`
	// Width is a doorway or window barricade's width, metres (barricadeWidths).
	Width float32 `json:"width,omitempty"`
	// Deduced (entity_ends.go): what ended it and who, the player who dropped it at their death, and the
	// S.E.L.M.A. step it follows.
	EndCause  string `json:"endCause,omitempty"`
	EndedBy   string `json:"endedBy,omitempty"`
	DroppedBy string `json:"droppedBy,omitempty"`
	Follows   uint64 `json:"follows,omitempty"`
	spawnTick int
	placer    string
	placedAt  Vec3 // position when placed (Position ends as the last one)
	lastTurn  [4]float32 // the last rotation: how a thrown camera sits where it landed
	yawKnown  bool // a rotation has given the facing; later updates without one keep it
}

// OwnerChange is a player an entity's update names, from that update on.
type OwnerChange struct {
	EntityTime
	Player string `json:"player"`
}

type spawnRecord struct {
	offset int
	entity uint64
	kind   int
	asset  uint32
	tags   []uint32
	pos    Vec3
}

func (r *Reader) readSpawns() []spawnRecord {
	spawns := make([]spawnRecord, 0, 1024)
	for i := indexFrom(r.b, spawnMarker, 12); i >= 0; i = indexFrom(r.b, spawnMarker, i+1) {
		if i+64 > len(r.b) {
			break
		}
		entity := binary.LittleEndian.Uint64(r.b[i-12:])
		if entity>>32 != 0 || binary.LittleEndian.Uint64(r.b[i+4:]) != entity {
			continue
		}
		s := spawnRecord{
			offset: i,
			entity: entity,
			kind:   int(binary.LittleEndian.Uint32(r.b[i-4:])),
			pos:    Vec3{float32At(r.b, i+16), float32At(r.b, i+20), float32At(r.b, i+24)},
		}
		n := int(binary.LittleEndian.Uint32(r.b[i+53:]))
		if n >= 0 && n <= 16 && i+57+4*n+4 <= len(r.b) {
			for k := 0; k < n; k++ {
				s.tags = append(s.tags, binary.LittleEndian.Uint32(r.b[i+57+4*k:]))
			}
			s.asset = binary.LittleEndian.Uint32(r.b[i+57+4*n:])
		}
		spawns = append(spawns, s)
	}
	return spawns
}

// readEntities collects every spawned entity that was ever in the world, with where and when it was
// placed and, for movers such as drones, its path.
// bodies maps every body (Skopos' shells included) to its player; carried items attach to them.
func (r *Reader) readEntities(tickAt func(int) int, clock roundClock, characters map[uint64]int, bodies map[uint64]int) {
	spawns := r.readSpawns()
	byEntity := make(map[uint64]*WorldEntity, len(spawns))
	timeOf := func(tick int) EntityTime {
		phase, timer, elapsed := clock.at(tick)
		return EntityTime{Tick: tick, Phase: phase, Clock: timer, Time: elapsed}
	}
	for _, s := range spawns {
		if _, isCharacter := characters[s.entity]; isCharacter || s.kind == spawnKindCharacter || isCarried(s) {
			continue
		}
		tick := tickAt(s.offset)
		if tick < 0 {
			tick = 0 // created in the opening snapshot
		}
		e := &WorldEntity{
			Entity: s.entity, Kind: s.kind, Asset: fmt.Sprintf("%08X", s.asset),
			Spawned: timeOf(tick), spawnTick: tick,
		}
		for _, t := range s.tags {
			e.Tags = append(e.Tags, fmt.Sprintf("%08X", t))
		}
		e.Type, e.Operator = classify(s.kind, s.asset)
		if e.Type == "barricade" {
			e.Width = barricadeWidths[s.asset]
		}
		if s.pos.Z > hiddenZ && (s.pos.X != 0 || s.pos.Y != 0) {
			p := s.pos
			e.Position = &p
			e.placedAt = p
			placed := e.Spawned
			e.Placed = &placed
		}
		byEntity[s.entity] = e
	}
	playerIDs := make(map[uint64]string, len(r.Header.Players))
	for _, p := range r.Header.Players {
		if p.ID != 0 {
			playerIDs[p.ID] = p.Username
		}
	}
	for i := indexFrom(r.b, movementMarker, 12); i >= 0; i = indexFrom(r.b, movementMarker, i+1) {
		if i+6+16 > len(r.b) {
			break
		}
		e := byEntity[binary.LittleEndian.Uint64(r.b[i-12:])]
		if e == nil {
			continue
		}
		if id := findPlayerID(r.b, i+4, i+int(binary.LittleEndian.Uint32(r.b[i-4:])), playerIDs); id != "" {
			if e.placer == "" {
				e.placer = id
			}
			if n := len(e.Owners); (n == 0 && id != e.placer) || (n > 0 && e.Owners[n-1].Player != id) {
				if tick := tickAt(i); tick >= 0 {
					e.Owners = append(e.Owners, OwnerChange{EntityTime: timeOf(tick), Player: id})
				}
			}
		}
		flags := binary.LittleEndian.Uint16(r.b[i+4:])
		if flags&movementFlagPosition != movementFlagPosition {
			// a drone turning on the spot sends its rotation alone
			if flags&movementFlagRotation == movementFlagRotation && len(e.Samples) > 0 && strings.HasPrefix(e.Type, "drone") {
				if q, ok := unitQuatAt(r.b, i+6); ok && isUnitish(q[2], q[3]) {
					if tick := tickAt(i); tick >= 0 {
						s, t := e.Samples[len(e.Samples)-1], timeOf(tick)
						s.Tick, s.Phase, s.Clock, s.Time = tick, t.Phase, t.Clock, t.Time
						s.Yaw = facing(2 * math.Atan2(float64(q[2]), float64(q[3])))
						e.Samples = append(e.Samples, s)
						e.yawKnown = true
					}
				}
			}
			continue
		}
		x, y, z := float32At(r.b, i+6), float32At(r.b, i+10), float32At(r.b, i+14)
		if !isWorldCoordinate(x, y, z) || z < hiddenZ {
			continue
		}
		tick := tickAt(i)
		if tick < 0 {
			continue
		}
		t := timeOf(tick)
		if e.Placed == nil {
			e.Placed = &t
			e.placedAt = Vec3{x, y, z}
		}
		e.Position = &Vec3{x, y, z}
		e.LastSeen = &t
		var yaw float32
		turned := false
		if flags&movementFlagRotation == movementFlagRotation {
			q := [4]float32{float32At(r.b, i+6+16), float32At(r.b, i+6+20), float32At(r.b, i+6+24), float32At(r.b, i+6+28)}
			if n := q[0]*q[0] + q[1]*q[1] + q[2]*q[2] + q[3]*q[3]; n > 0.98 && n < 1.02 {
				if e.Rotation == nil {
					e.Rotation = &q
				}
				e.lastTurn = q
				if isUnitish(q[2], q[3]) {
					yaw = facing(2 * math.Atan2(float64(q[2]), float64(q[3])))
					if !e.yawKnown {
						// the updates before the first turn faced the same way
						for k := range e.Samples {
							e.Samples[k].Yaw = yaw
						}
						e.yawKnown = true
					}
					turned = true
				}
			}
		}
		if !turned && e.yawKnown && len(e.Samples) > 0 {
			yaw = e.Samples[len(e.Samples)-1].Yaw // an update without a rotation keeps the last facing
		}
		e.Samples = append(e.Samples, MovementSample{
			Tick: tick, Phase: t.Phase, Clock: t.Clock, Time: t.Time, X: x, Y: y, Z: z, Yaw: yaw,
		})
	}
	for i := indexFrom(r.b, removeMarker, 12); i >= 0; i = indexFrom(r.b, removeMarker, i+1) {
		e := byEntity[binary.LittleEndian.Uint64(r.b[i-12:])]
		if e == nil || i+8 > len(r.b) {
			continue
		}
		// The record is the archetype alone (length 4); the removal time is its tick block's.
		tick := tickAt(i)
		if tick < 0 {
			continue
		}
		t := timeOf(tick)
		e.Removed = &t
	}
	holders, heldTicks := r.holders(spawns, bodies, tickAt)
	r.heldBy = holders
	r.heldItems = make(map[uint64]heldItem, len(holders))
	for _, s := range spawns {
		if p, ok := holders[s.entity]; ok {
			r.heldItems[s.entity] = heldItem{player: p, asset: s.asset, kind: s.kind}
		}
	}
	r.assignOwners(byEntity, holders, heldTicks, spawns)
	r.Entities = r.Entities[:0]
	for _, e := range byEntity {
		if e.Placed == nil {
			continue
		}
		if !moved(e.Samples) {
			e.Samples = nil
		}
		r.Entities = append(r.Entities, *e)
	}
	sort.Slice(r.Entities, func(a, b int) bool {
		if r.Entities[a].Placed.Tick != r.Entities[b].Placed.Tick {
			return r.Entities[a].Placed.Tick < r.Entities[b].Placed.Tick
		}
		return r.Entities[a].Entity < r.Entities[b].Entity
	})
	log.Debug().Int("spawns", len(spawns)).Int("placed", len(r.Entities)).Msg("entities")
}

// moved reports whether a sample list covers more than a metre, which separates drones and thrown
// objects from gadgets that stay where they were placed.
func moved(samples []MovementSample) bool {
	if len(samples) < 2 {
		return false
	}
	x0, y0, z0 := samples[0].X, samples[0].Y, samples[0].Z
	for _, s := range samples[1:] {
		dx, dy, dz := s.X-x0, s.Y-y0, s.Z-z0
		if dx*dx+dy*dy+dz*dz > 1 {
			return true
		}
	}
	return false
}

// Owner sources: each names the owner from the replay. Where none applies the entity has no owner and
// at most an OwnerGuess.
const (
	ownerRecord     = "record"     // the placer's player ID in the placement update
	ownerHolder     = "holder"     // carried and attached to the player's character (shields, hammers, …)
	ownerOperator   = "operator"   // an operator's gadget, and one player plays that operator
	ownerPlayerList = "playerList" // the player list pairs the player with the drone
	ownerWeapon     = "weapon"     // a dropped weapon: its carried twin is held by this player only, or it fell with one that is
	ownerTwin       = "twin"       // an object of the same asset is held by this player only (dropped gadgets, …)
	ownerSource     = "source"     // an effect starting where a player's gadget is (bit-exact, or x, y within 5 cm)
	ownerCloud      = "cloud"      // a cell of a gas, smoke or fire cloud whose other cells start at one player's gadget
	ownerRappel     = "rappel"     // a rappel rope or hook: the player who hung on it (rappel.go)

	guessNearest = "nearest" // OwnerGuessBy: the closest player within 3 m when placed
	guessImpact  = "impact"  // OwnerGuessBy: the player whose weapon hit that spot just before (guessImpacts)
	guessKill    = "kill"    // OwnerGuessBy: a gas pipe's burst: the player credited with a Gas Pipe kill then
)

// mapObject reports entities that belong to the map or the round rather than to a player: default
// barricades and hatch covers, the defuser, Solid Snake's death markers, prep's default reinforcements.
func mapObject(e *WorldEntity) bool {
	return e.Type == "barricade" || e.Type == "hatch cover" || e.Type == "defuser" || e.Type == deathMarker || e.Type == gasPipe ||
		e.Type == "reinforcement" && e.Placed.Tick == 0
}

// assignOwners sets who placed (or carried) each entity wherever the replay says so, and otherwise
// leaves Owner empty with the nearest player as OwnerGuess.
func (r *Reader) assignOwners(entities map[uint64]*WorldEntity, holders map[uint64]int, heldTicks map[uint64][]int, spawns []spawnRecord) {
	links := r.playerLinks()
	byOperator := make(map[string]string)
	for _, p := range r.Header.Players {
		byOperator[p.Operator.String()] = p.Username
	}
	held := heldAssets(spawns, holders)
	carriedByAsset := make(map[string][]uint64) // asset -> carried entities with a holder
	for _, s := range spawns {
		if _, ok := holders[s.entity]; ok && isCarried(s) {
			a := fmt.Sprintf("%08X", s.asset)
			carriedByAsset[a] = append(carriedByAsset[a], s.entity)
		}
	}
	weaponCandidates := make(map[*WorldEntity]map[int]bool)
	for _, e := range entities {
		if e.Placed == nil || e.Position == nil {
			continue
		}
		if e.placer != "" && e.Type != "defuser" {
			e.Owner, e.OwnerBy = e.placer, ownerRecord
			continue
		}
		if e.Type == "defuser" {
			continue // carried by whoever picks it up; the planter is in the defuser actions
		}
		if playerIndex, ok := holders[e.Entity]; ok && e.Type != deathMarker {
			e.Owner, e.OwnerBy = r.Header.Players[playerIndex].Username, ownerHolder
			continue
		}
		if e.Operator != "" && e.Type != deathMarker {
			if u, ok := byOperator[e.Operator]; ok {
				e.Owner, e.OwnerBy = u, ownerOperator
				continue
			}
		}
		if playerIndex, ok := links[e.Entity]; ok {
			e.Owner, e.OwnerBy = r.Header.Players[playerIndex].Username, ownerPlayerList
			continue
		}
		if mapObject(e) {
			continue
		}
		by := ownerTwin
		if e.Type == "dropped weapon" {
			by = ownerWeapon
		}
		if c := held[e.Asset]; len(c) == 1 {
			for playerIndex := range c {
				e.Owner, e.OwnerBy = r.Header.Players[playerIndex].Username, by
			}
		} else if len(c) > 1 {
			// Several players carry this asset: the one whose carried twin is updated in the tick the
			// drop appears (a thrown or dropped item and the carried one change together).
			if playerIndex, ok := twinAtTick(carriedByAsset[e.Asset], holders, heldTicks, e.Placed.Tick); ok {
				e.Owner, e.OwnerBy = r.Header.Players[playerIndex].Username, by
				continue
			}
			weaponCandidates[e] = c
		}
	}
	r.ownDroppedPairs(entities, weaponCandidates)
	linkSources(entities)
	linkClouds(entities)
	for _, e := range entities {
		if e.Owner != "" || e.Placed == nil || e.Position == nil || mapObject(e) {
			continue
		}
		candidates := weaponCandidates[e] // nil: anyone
		best, bestDist := "", float32(3*3)
		for _, track := range r.Movement {
			if candidates != nil && !candidates[r.PlayerIndexByUsername(track.Username)] {
				continue
			}
			k := sort.Search(len(track.Samples), func(i int) bool { return track.Samples[i].Tick > e.Placed.Tick }) - 1
			if k < 0 {
				continue
			}
			s := track.Samples[k]
			if d := dist2(s.X, s.Y, s.Z, e.placedAt); d < bestDist {
				best, bestDist = track.Username, d
			}
		}
		if best != "" {
			e.OwnerGuess, e.OwnerGuessBy = best, guessNearest
		}
	}
}

func dist2(x, y, z float32, p Vec3) float32 {
	dx, dy, dz := x-p.X, y-p.Y, z-p.Z
	return dx*dx + dy*dy + dz*dz
}

// ownDroppedPairs settles dropped weapons whose asset two players carry: a player's weapons fall
// together at their death (same tick), so a weapon that falls with one whose owner is known and is
// among its candidates belongs to that owner.
func (r *Reader) ownDroppedPairs(entities map[uint64]*WorldEntity, candidates map[*WorldEntity]map[int]bool) {
	for e, c := range candidates {
		owner := ""
		for _, o := range entities {
			if o == e || o.Type != "dropped weapon" || o.OwnerBy != ownerWeapon || o.Placed.Tick != e.Placed.Tick {
				continue
			}
			if i := r.PlayerIndexByUsername(o.Owner); i >= 0 && c[i] {
				if owner != "" && owner != o.Owner {
					owner = ""
					break
				}
				owner = o.Owner
			}
		}
		if owner != "" {
			e.Owner, e.OwnerBy = owner, ownerWeapon
		}
	}
}

// linkSources gives an unowned effect the owner of the gadget it comes from: the effect's first
// position equals, bit for bit, a position of an owned gadget (Smoke's canister, Gridlock's Trax), or
// its x, y lie within 5 cm (z within 1.5 m) of where an owned gadget rests when the effect appears
// (a Fenrir mine's gas, Tachanka's fire where the canister landed). Two different owners leave it
// unowned.
func linkSources(entities map[uint64]*WorldEntity) {
	type xy struct{ x, y float32 }
	exactAt := make(map[xy]map[string]bool)
	var emitters []*WorldEntity
	for _, o := range entities {
		if o.Owner == "" || o.Placed == nil {
			continue
		}
		emitters = append(emitters, o)
		add := func(x, y float32) {
			k := xy{x, y}
			if exactAt[k] == nil {
				exactAt[k] = make(map[string]bool)
			}
			exactAt[k][o.Owner] = true
		}
		add(o.placedAt.X, o.placedAt.Y)
		for _, s := range o.Samples {
			add(s.X, s.Y)
		}
	}
	for _, e := range entities {
		if e.Owner != "" || e.Placed == nil || mapObject(e) || e.Type == "dropped weapon" {
			continue
		}
		owners := make(map[string]bool)
		for u := range exactAt[xy{e.placedAt.X, e.placedAt.Y}] {
			owners[u] = true
		}
		t := e.Placed.Tick
		for _, o := range emitters {
			p, tick := o.placedAt, o.Placed.Tick
			if k := sort.Search(len(o.Samples), func(i int) bool { return o.Samples[i].Tick > t }) - 1; k >= 0 {
				s := o.Samples[k]
				p, tick = Vec3{s.X, s.Y, s.Z}, s.Tick
			}
			dx, dy, dz := p.X-e.placedAt.X, p.Y-e.placedAt.Y, p.Z-e.placedAt.Z
			if tick <= t && dx*dx+dy*dy <= 0.05*0.05 && dz <= 1.5 && dz >= -1.5 {
				owners[o.Owner] = true
			}
		}
		if len(owners) == 1 {
			for u := range owners {
				e.Owner, e.OwnerBy = u, ownerSource
			}
		}
	}
}

// linkClouds spreads a source owner to the other cells of the same cloud: unnamed effects of one asset
// placed within 64 ticks and 2.1 m of each other (clouds grow on a 1.4 m grid) form a cloud, and a
// cloud with one owner among its cells gives it to all of them.
func linkClouds(entities map[uint64]*WorldEntity) {
	var cells []*WorldEntity
	for _, e := range entities {
		if e.Placed != nil && e.Type == "" && (e.Owner == "" || e.OwnerBy == ownerSource) {
			cells = append(cells, e)
		}
	}
	sort.Slice(cells, func(a, b int) bool {
		if cells[a].Placed.Tick != cells[b].Placed.Tick {
			return cells[a].Placed.Tick < cells[b].Placed.Tick
		}
		return cells[a].Entity < cells[b].Entity
	})
	parent := make([]int, len(cells))
	for i := range parent {
		parent[i] = i
	}
	find := func(i int) int {
		for parent[i] != i {
			parent[i] = parent[parent[i]]
			i = parent[i]
		}
		return i
	}
	for i, a := range cells {
		for j := i + 1; j < len(cells) && cells[j].Placed.Tick-a.Placed.Tick <= 64; j++ {
			b := cells[j]
			if a.Asset == b.Asset && dist2(a.placedAt.X, a.placedAt.Y, a.placedAt.Z, b.placedAt) <= 2.1*2.1 {
				parent[find(i)] = find(j)
			}
		}
	}
	owners := make(map[int]map[string]bool)
	for i, e := range cells {
		if e.Owner != "" {
			root := find(i)
			if owners[root] == nil {
				owners[root] = make(map[string]bool)
			}
			owners[root][e.Owner] = true
		}
	}
	for i, e := range cells {
		if e.Owner != "" {
			continue
		}
		if o := owners[find(i)]; len(o) == 1 {
			for u := range o {
				e.Owner, e.OwnerBy = u, ownerCloud
			}
		}
	}
}

// twinAtTick returns the holder of the one carried entity among carried that has an update within 2
// ticks of tick, when the holders of all such entities agree.
func twinAtTick(carried []uint64, holders map[uint64]int, heldTicks map[uint64][]int, tick int) (int, bool) {
	found := -1
	for _, c := range carried {
		ticks := heldTicks[c]
		k := sort.SearchInts(ticks, tick-2)
		if k >= len(ticks) || ticks[k] > tick+2 {
			continue
		}
		if found >= 0 && found != holders[c] {
			return -1, false
		}
		found = holders[c]
	}
	return found, found >= 0
}

// holders maps carried entities to the player whose character carries them. A carried item's updates
// hold [u64 character entity][u64 own entity]: weapons, shields, hammers and other equipment while
// they are held. The first character an item is attached to is its holder. It also returns the ticks
// of every update of carried-kind entities (sorted), for twinAtTick.
func (r *Reader) holders(spawns []spawnRecord, characters map[uint64]int, tickAt func(int) int) (map[uint64]int, map[uint64][]int) {
	spawned := make(map[uint64]bool, len(spawns))
	carried := make(map[uint64]bool)
	for _, s := range spawns {
		spawned[s.entity] = true
		if isCarried(s) {
			carried[s.entity] = true
		}
	}
	holder := make(map[uint64]int)
	ticks := make(map[uint64][]int)
	self := make([]byte, 8)
	for i := indexFrom(r.b, movementMarker, 12); i >= 0; i = indexFrom(r.b, movementMarker, i+1) {
		entity := binary.LittleEndian.Uint64(r.b[i-12:])
		if !spawned[entity] {
			continue
		}
		if carried[entity] {
			if t := tickAt(i); t >= 0 {
				ticks[entity] = append(ticks[entity], t)
			}
		}
		if _, done := holder[entity]; done {
			continue
		}
		end := i + int(binary.LittleEndian.Uint32(r.b[i-4:]))
		if end > len(r.b) || end-i > 400 {
			continue
		}
		binary.LittleEndian.PutUint64(self, entity)
		body := r.b[i+4 : end]
		for k := bytes.Index(body, self); k >= 0; {
			if k >= 8 {
				if playerIndex, ok := characters[binary.LittleEndian.Uint64(body[k-8:])]; ok {
					holder[entity] = playerIndex
					break
				}
			}
			next := bytes.Index(body[k+1:], self)
			if next < 0 {
				break
			}
			k += 1 + next
		}
	}
	for _, t := range ticks {
		sort.Ints(t)
	}
	return holder, ticks
}

// heldAssets maps an asset (hex) to the players holding an object of that asset. A player's weapons
// exist twice from the start of the round: the carried weapon (kind 266, attached to the character)
// and the dropped weapon (kind 250) that falls where the player dies, with the same asset; carried
// gadgets (kind 94) have dropped twins (kind 90) the same way.
func heldAssets(spawns []spawnRecord, holders map[uint64]int) map[string]map[int]bool {
	out := make(map[string]map[int]bool)
	for _, s := range spawns {
		playerIndex, ok := holders[s.entity]
		if !ok {
			continue
		}
		asset := fmt.Sprintf("%08X", s.asset)
		if out[asset] == nil {
			out[asset] = make(map[int]bool)
		}
		out[asset][playerIndex] = true
	}
	return out
}

// playerLinks maps drones to their players. Fields after a player's ID start with a type byte: 0xF9
// entries pair each attacker with their prep drone and 0xE1 entries with a drone deployed later. Other
// types relate players to entities they did not place (seen or interacted with), so they are ignored.
func (r *Reader) playerLinks() map[uint64]int {
	ids := make(map[uint64]bool, len(r.Header.Players))
	for _, player := range r.Header.Players {
		ids[player.ID] = true
	}
	owner := make(map[uint64]int)
	conflict := make(map[uint64]bool)
	for playerIndex, player := range r.Header.Players {
		if player.ID == 0 || player.ReplacedBy != "" {
			continue
		}
		id := make([]byte, 8)
		binary.LittleEndian.PutUint64(id, player.ID)
		for i := indexFrom(r.b, id, 0); i >= 0 && i+8+16+8 <= len(r.b); i = indexFrom(r.b, id, i+1) {
			if t := r.b[i+8]; t != 0xF9 && t != 0xE1 {
				continue
			}
			for gap := 1; gap <= 16; gap++ {
				value := binary.LittleEndian.Uint64(r.b[i+8+gap:])
				if ids[value] {
					break
				}
				if value>>32 != 0 || value>>24 != 0xF0 {
					continue
				}
				if other, ok := owner[value]; ok && other != playerIndex {
					conflict[value] = true
				}
				owner[value] = playerIndex
				break
			}
		}
	}
	for entity := range conflict {
		delete(owner, entity)
	}
	return owner
}

// findPlayerID returns the first header player whose u64 ID appears in b[start:end]. Placement updates
// carry the placing player's ID (after the quaternion in 0x03C0 updates, elsewhere in other layouts).
func findPlayerID(b []byte, start, end int, ids map[uint64]string) string {
	if end > len(b) {
		end = len(b)
	}
	if end-start > 400 {
		return ""
	}
	for k := start; k+8 <= end; k++ {
		if u, ok := ids[binary.LittleEndian.Uint64(b[k:])]; ok {
			return u
		}
	}
	return ""
}

// guessImpacts gives unowned objects that appear where weapon hits just landed the shooter as
// OwnerGuess ("impact"): destruction hits within 0.6 m in the 40 ticks before the object is placed,
// and in each hit's tick an event of exactly one player's carried item (a weapon firing). A gas pipe
// bursting (F8AE4EE0) appears this way 6–11 ticks after shotgun pellets, bullets or
// melee hit it: the map's gas pipes, whose burst kills are credited to a player. The hit and the shot
// share only the tick, so this stays a guess.
func (r *Reader) guessImpacts(weaponTicks map[int]map[int]bool) {
	for k := range r.Entities {
		e := &r.Entities[k]
		if e.Owner != "" || e.Placed == nil || mapObject(e) && e.Type != gasPipe {
			continue
		}
		t, p := e.Placed.Tick, e.placedAt
		lo := sort.Search(len(r.DestructionHits), func(i int) bool { return r.DestructionHits[i].Tick >= t-40 })
		shooters := make(map[int]bool)
		for _, h := range r.DestructionHits[lo:] {
			if h.Tick >= t {
				break
			}
			if dist2(h.Position.X, h.Position.Y, h.Position.Z, p) > 0.6*0.6 {
				continue
			}
			if w := weaponTicks[h.Tick]; len(w) == 1 {
				for playerIndex := range w {
					shooters[playerIndex] = true
				}
			}
		}
		if len(shooters) == 1 {
			for playerIndex := range shooters {
				e.OwnerGuess, e.OwnerGuessBy = r.Header.Players[playerIndex].Username, guessImpact
			}
		}
		if e.Type == gasPipe {
			if killer := gasPipeKiller(r.MatchFeedback, t); killer != "" {
				e.OwnerGuess, e.OwnerGuessBy = killer, guessKill
			}
		}
	}
}

// gasPipeKiller returns the player the kill feed credits for Gas Pipe kills within 60 ticks of tick,
// when all such kills name one player. The feed credits the last attacker of the victim, not
// necessarily who set the pipe off.
func gasPipeKiller(feed []MatchUpdate, tick int) string {
	killer := ""
	for _, u := range feed {
		if u.Type != Kill || u.Weapon != weaponGasPipe || u.Tick == 0 || u.Tick < tick-60 || u.Tick > tick+60 {
			continue
		}
		if killer != "" && killer != u.Username {
			return ""
		}
		killer = u.Username
	}
	return killer
}

// barricadeWidths are the nominal widths of barricade assets: SorrowXXX/r6-rec-reverse (MIT,
// format/catalogs.go BarricadeArchetypeWidths; the asset is the low 32 bits of its archetype UID).
var barricadeWidths = map[uint32]float32{
	0x8C09106C: 1.183, // single doorway
	0x8C09106A: 1.412, // window
	0x8C09106B: 2.183, // double doorway
	0x8C091069: 2.603, // wide double doorway or window
}
