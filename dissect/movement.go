package dissect

import (
	"bytes"
	"encoding/binary"
	"math"
	"os"
	"sort"

	"github.com/rs/zerolog/log"
)

// The decompressed replay is a series of tick blocks: [u32 tick][u32 size][u32 0] followed by size bytes.
// Entity state updates inside a block are [u64 entity][u32 length][movementMarker][u16 flags][fields...].
// See docs/FORMAT.md for how this was established.
var movementMarker = []byte{0x60, 0x73, 0x85, 0xFE}

// clockMarker is followed by 0x04 and the round timer in whole seconds as a u32.
var clockMarker = []byte{0x1F, 0x07, 0xEF, 0xC9}

const (
	movementFlagPosition = 0x180 // xyz (3×f32) + 4 bytes
	movementFlagRotation = 0x280 // quaternion (4×f32), after the position when both are present
	movementFlagDrone    = 0x40  // set on drone updates, never on character updates
	maxTickBlockSize     = 4 << 20
	maxTick              = 10_000_000
	clockJumpTicks       = 800      // about 3 s of ticks
	maxTrustedBlock      = 64 << 10 // larger blocks are scanned inside (see findTickBlocks)
)

type MovementSample struct {
	Tick  int     `json:"tick"`
	Phase string  `json:"phase"` // prep, action or planted
	Clock float64 `json:"clock"` // seconds left on the timer shown in game
	Time  float64 `json:"time"`  // seconds since the action phase began (negative during prep)
	X     float32 `json:"x"`
	Y     float32 `json:"y"`
	Z     float32 `json:"z"`
	Yaw   float32 `json:"yaw"` // body facing, degrees counterclockwise from +X (east)
	// Aim: heading and pitch (degrees, up positive) of the view, from the camera block (aim.go).
	AimYaw   float32 `json:"aimYaw"`
	AimPitch float32 `json:"aimPitch"`
	// Stance is the posture (aim.go): 1 standing, 0 crouched, −1 prone or downed (health tells which),
	// in between while changing.
	Stance float32 `json:"stance"`
	// Speed is the horizontal speed in m/s from the animation table (weapons.go: animSpeed, Y11S3 and
	// Y11S4), the last value at the sample; absent when 0 or unknown.
	Speed float32 `json:"speed,omitempty"`
	// Entity is the body this sample comes from, set only for players with several bodies (Skopos, and
	// every player who respawned in Team Deathmatch).
	Entity uint64 `json:"entity,omitempty"`
	// Life is the player's life this sample belongs to (PlayerMovement.Lives), Team Deathmatch only.
	Life int `json:"life,omitempty"`
}

// MovementLife is one life of a player in Team Deathmatch, where players respawn: each respawn spawns
// a new body, which the player's character slot names (bodies.go: splitLives). A track holds the
// samples of every life; a trail should break where Life changes.
type MovementLife struct {
	Life      int    `json:"life"`      // counted from 1; samples, postures and deaths[].life of this life carry it
	Entity    uint64 `json:"entity"`    // the body
	StartTick int    `json:"startTick"` // the slot names the body (0: in the opening snapshot)
	// DeployTick is the life's first sample the player controls. A respawned body (or the body of a
	// player who joined during the round) sends one position where it is created (near the team's
	// starting spawn) and then usually nothing until the player deploys at the chosen spawn point
	// 300–550 ticks later, often tens of metres away; DeployTick is then the second sample's tick
	// (deployGapTicks, deployJump). Otherwise, and for a body in the opening snapshot, it is the first
	// sample's. 0 when the life has no samples.
	DeployTick int `json:"deployTick,omitempty"`
	// EndTick is when the slot is cleared (0–10 ticks after the death) or names another body; 0 when the
	// body is still controlled at the end of the recording.
	EndTick int `json:"endTick,omitempty"`
	// DeathTick is the tick of the death that ended the life (deaths[].tick); its samples end there.
	DeathTick int `json:"deathTick,omitempty"`
}

type PlayerMovement struct {
	Username  string `json:"username"`
	TeamIndex int    `json:"teamIndex"`
	Entity    uint64 `json:"entity"`
	// Bodies lists every body of a player who switches between several (Skopos' two shells), in the
	// order first controlled; each sample then names its body.
	Bodies []uint64 `json:"bodies,omitempty"`
	// Static is set when the body never sent a position update; the one sample is its spawn position.
	Static bool `json:"static,omitempty"`
	// DeathTick: the track ends here (see trimAfterDeath). In Team Deathmatch it is set only when the
	// last life ended in a death; Lives has each life's.
	DeathTick int `json:"deathTick,omitempty"`
	// Lives lists the player's lives in Team Deathmatch (every track there, also with one life).
	Lives   []MovementLife   `json:"lives,omitempty"`
	Samples []MovementSample `json:"samples"`
	// Look is the view where it changed between the samples: seconds (EntityTime.Time), then heading and pitch as in
	// AimYaw and AimPitch. A body that stands still sends no position, so its turns are only here. The view is sent
	// about 25 times a second; where it held still before a change, the last moment of the old view is listed too.
	// Together with the samples' aims, in time order, it can be interpolated.
	Look [][3]float64 `json:"look,omitempty"`
	// Postures lists the character's posture each time it changes (posture.go, Y11S3 and Y11S4, with
	// movement), also while the body does not move; each entry holds until the next one.
	Postures []PostureChange `json:"postures,omitempty"`
}

// lookTrack collects PlayerMovement.Look for one track.
type lookTrack struct {
	aim        [2]float32
	seen, sent int // ticks of the last update, and of the last one listed (here or as a sample)
	at         []lookAt
}

type lookAt struct {
	tick int
	aim  [2]float32
}

// update takes a character update's view; sampled: the update has a position, so the view is in Samples.
func (l *lookTrack) update(tick int, aim [2]float32, sampled bool) {
	if tick < l.seen {
		return
	}
	changed := aim != l.aim
	if changed && l.seen > l.sent && l.aim != [2]float32{} { // (none yet: a body's first update may lack it)
		l.at = append(l.at, lookAt{l.seen, l.aim})
		l.sent = l.seen
	}
	if changed && !sampled {
		l.at = append(l.at, lookAt{tick, aim})
	}
	if changed || sampled {
		l.sent = tick
	}
	l.aim, l.seen = aim, tick
}

type tickBlock struct {
	start, end, tick int
}

// readMovement decodes player positions and facing for every player in the header.
func (r *Reader) readMovement() {
	stanceOffset := stanceOffsetFor(r.Header.CodeVersion)
	readAim := cameraAim
	if indexFrom(r.b, cameraMarker, 0) < 0 {
		readAim = olderAim
	}
	blocks := findTickBlocks(r.b, r.tickLimit())
	if len(blocks) == 0 {
		log.Debug().Msg("movement: no tick blocks")
		return
	}
	// The prelude has no ticks, but bytes in it can look like a tick block's header.
	preludeEnd := 0
	for _, e := range preludeBlocks(r.b) {
		preludeEnd = max(preludeEnd, e.Off+e.Len)
	}
	tickAt := func(offset int) int {
		if offset < preludeEnd {
			return -1
		}
		k := sort.Search(len(blocks), func(i int) bool { return blocks[i].start > offset }) - 1
		// Blocks found inside a large block come after it; take the innermost one holding offset.
		for steps := 0; k >= 0 && offset >= blocks[k].end && steps < 64; steps++ {
			k--
		}
		if k < 0 || offset >= blocks[k].end {
			return -1
		}
		return blocks[k].tick
	}
	frames := r.readDefuserFrames()
	clock := r.newRoundClock(completedPlant(frames))
	links := r.linkBodies(r.positionCounts())
	owners := links.owner
	if len(owners) == 0 {
		log.Debug().Msg("movement: no player entities")
		return
	}
	tracks := make(map[uint64]*PlayerMovement, len(owners))
	yaw := make(map[uint64]float32, len(owners))
	aim := make(map[uint64][2]float32, len(owners))
	stance := make(map[uint64]float32, len(owners))
	speed := make(map[uint64]float32, len(owners))
	for entity := range owners {
		stance[entity] = 1 // standing until the first posture value
	}
	postures := make(map[uint64][]postureAt, len(owners))
	actionReads := make(map[uint64][]actionAt, len(owners))
	deathTicks := make(map[int]int, len(r.Deaths))
	for k, d := range r.Deaths {
		if p := r.PlayerIndexByUsername(d.Username); p >= 0 {
			deathTicks[p] = k
		}
	}
	reacted := make(map[int]bool)
	deathsOf := make(map[int][]int) // Team Deathmatch: every death of each player
	reactedDeath := make(map[int]bool)
	if links.lives != nil {
		for k, d := range r.Deaths {
			if p := r.PlayerIndexByUsername(d.Username); p >= 0 {
				deathsOf[p] = append(deathsOf[p], k)
			}
		}
	}
	aimSamples := os.Getenv("R6_AIM_SAMPLES") == "1"
	views := make(map[string][]viewSample, len(owners))
	looks := make(map[*PlayerMovement]*lookTrack, len(owners))
	for i := indexFrom(r.b, movementMarker, 12); i >= 0; i = indexFrom(r.b, movementMarker, i+1) {
		entity := binary.LittleEndian.Uint64(r.b[i-12:])
		playerIndex, ok := owners[entity]
		if !ok || i+6+32 > len(r.b) {
			continue
		}
		control, multi := links.control[playerIndex]
		flags := binary.LittleEndian.Uint16(r.b[i+4:])
		body := i + 6
		hasPosition := flags&movementFlagPosition == movementFlagPosition
		if flags&movementFlagRotation == movementFlagRotation {
			rot := body
			if hasPosition {
				rot += 16
			}
			qz, qw := float32At(r.b, rot+8), float32At(r.b, rot+12)
			if isUnitish(qz, qw) {
				yaw[entity] = facing(2 * math.Atan2(float64(qz), float64(qw)))
			}
		}
		end := i + int(binary.LittleEndian.Uint32(r.b[i-4:]))
		if a, ok := readAim(r.b, body, end); ok {
			aim[entity] = a
		}
		h, sc := animBlob(r.b, body, end)
		if h >= 0 && sc.standing > 0 {
			if s, ok := blobStance(r.b, h, sc); ok {
				stance[entity] = s
			}
		} else if s, ok := characterStance(r.b, body, end, stanceOffset); ok {
			stance[entity] = s
		}
		if h >= 0 {
			if v, ok := animSpeed(r.b, h, sc); ok {
				speed[entity] = v
			}
			if tick := tickAt(i); tick >= 0 {
				p := decodePosture(r.b, h, sc)
				if key := entity; !multi || controlled(control, tick) == entity {
					if multi {
						key = multiBodyKey(control)
					}
					postures[key] = append(postures[key], postureAt{tick: tick, p: p, entity: entity})
					if st, ok := readActionState(r.b, h, sc); ok {
						actionReads[key] = append(actionReads[key], actionAt{tick: tick, s: st, entity: entity})
					}
				}
				if lives, respawns := links.lives[playerIndex]; respawns {
					// Each death takes the dead table of the body of the life it ended.
					if p.state == postureDead {
						life := lifeOf(lives, entity)
						for _, k := range deathsOf[playerIndex] {
							if !reactedDeath[k] && r.Deaths[k].Life == life && applyDeathReaction(&r.Deaths[k], r.b, h, sc, tick, clock) {
								reactedDeath[k] = true
								break
							}
						}
					}
				} else if k, ok := deathTicks[playerIndex]; ok && p.state == postureDead && !reacted[playerIndex] &&
					applyDeathReaction(&r.Deaths[k], r.b, h, sc, tick, clock) {
					reacted[playerIndex] = true
				}
			}
		}
		if !hasPosition {
			// Every view change goes to the view timeline (destruction.go: who shot where), also when the
			// body does not move.
			key := entity
			if multi {
				key = multiBodyKey(control)
			}
			if track := tracks[key]; track != nil && len(track.Samples) > 0 && (!multi || controlled(control, tickAt(i)) == entity) {
				if tick := tickAt(i); tick >= 0 {
					s := track.Samples[len(track.Samples)-1]
					views[track.Username] = append(views[track.Username], viewSample{tick, Vec3{s.X, s.Y, s.Z}, aim[entity][0], aim[entity][1], stance[entity]})
					looks[track].update(tick, aim[entity], false)
				}
			}
			// R6_AIM_SAMPLES=1 (research): also sample updates that only turn the body or head, at the
			// last position, so the aim at a given tick is not stale.
			if aimSamples {
				if track := tracks[entity]; track != nil && len(track.Samples) > 0 {
					if tick := tickAt(i); tick >= 0 {
						s := track.Samples[len(track.Samples)-1]
						s.Tick, s.Yaw, s.AimYaw, s.AimPitch, s.Stance = tick, yaw[entity], aim[entity][0], aim[entity][1], stance[entity]
						s.Phase, s.Clock, s.Time = clock.at(tick)
						track.Samples = append(track.Samples, s)
					}
				}
			}
			continue
		}
		x, y, z := float32At(r.b, body), float32At(r.b, body+4), float32At(r.b, body+8)
		if !isWorldCoordinate(x, y, z) {
			continue
		}
		tick := tickAt(i)
		if tick < 0 {
			continue
		}
		key := entity
		if multi {
			// A player with several bodies is tracked through the one they control at the time.
			if controlled(control, tick) != entity {
				continue
			}
			key = multiBodyKey(control)
		}
		track := tracks[key]
		if track == nil {
			player := r.Header.Players[playerIndex]
			track = &PlayerMovement{Username: player.Username, TeamIndex: player.TeamIndex, Entity: key}
			if multi {
				track.Bodies = multiBodies(control)
			}
			tracks[key] = track
			looks[track] = &lookTrack{aim: aim[entity], seen: tick, sent: tick}
		}
		looks[track].update(tick, aim[entity], true)
		phase, timer, elapsed := clock.at(tick)
		sample := MovementSample{
			Tick: tick, Phase: phase, Clock: timer, Time: elapsed, X: x, Y: y, Z: z, Yaw: yaw[entity],
			AimYaw: aim[entity][0], AimPitch: aim[entity][1], Stance: stance[entity], Speed: speed[entity],
		}
		if multi {
			sample.Entity = entity
		}
		track.Samples = append(track.Samples, sample)
		views[track.Username] = append(views[track.Username], viewSample{tick, Vec3{x, y, z}, sample.AimYaw, sample.AimPitch, sample.Stance})
	}
	r.views = views
	dropOutOfOrder(tracks)
	r.addStaticBodies(tracks, links, tickAt, clock)
	if links.lives != nil {
		r.trimLives(tracks, links)
	} else {
		r.trimAfterDeath(tracks)
	}
	attachPostures(tracks, postures, clock)
	attachLooks(looks, clock)
	r.Movement = make([]PlayerMovement, 0, len(tracks))
	for _, player := range r.Header.Players {
		for _, track := range tracks {
			if track.Username == player.Username {
				r.Movement = append(r.Movement, *track)
			}
		}
	}
	log.Debug().Int("players", len(r.Movement)).Int("blocks", len(blocks)).Msg("movement")
	characters := make(map[uint64]int, len(owners))
	for entity, playerIndex := range owners {
		if _, multi := links.control[playerIndex]; !multi {
			characters[entity] = playerIndex // Skopos' shells stay listed as entities too
		}
	}
	// The opening snapshot holds stray markers with ticks far past the round's end (a 30-minute custom game had
	// its map barricades placed after 37 minutes): what sits there was there from the start.
	last := 0
	for _, m := range r.Movement {
		if n := len(m.Samples); n > 0 && m.Samples[n-1].Tick > last {
			last = m.Samples[n-1].Tick
		}
	}
	r.readEntities(func(offset int) int {
		if tick := tickAt(offset); last == 0 || tick <= last+roundEndSlack {
			return tick
		}
		return 0
	}, clock, characters, owners)
	r.readDefuserActions(frames, clock, tickAt)
	r.readDestruction(blocks, clock, blocks[len(blocks)-1].tick)
	r.attributeHits()
	r.readDamage(tickAt, clock)
	r.buildHoles(clock)
	r.readRappels(tickAt, clock)
	r.buildChargeOpenings(clock)
	r.readMelee(tickAt, clock, owners)
	r.readPings(clock, owners)
	r.readDecals(clock, owners)
	r.readSounds(owners)
	r.readEffects(owners)
	r.readReloads(clock)
	r.readWeapons(clock, owners)
	r.readCuts(clock)
	r.readMapStates(clock)
	r.readActions(tracks, actionReads, clock)
	r.readViews(clock)
	r.deduceHealthCauses()
	r.deduceEntityEnds()
	r.buildDuels(clock)
}

// roundEndSlack is how many ticks objects may still change after the last recorded movement (about a minute).
const roundEndSlack = 5000

// lifeDeathSlack is how many ticks a death may come after its life's end (the slot cleared) and still
// end that life; the slot is cleared 0–10 ticks after the death tick.
const lifeDeathSlack = 30

// trimLives is trimAfterDeath for Team Deathmatch, where a track holds every life of a player
// (links.lives). Each life takes the player's first unassigned death from its start to its end (plus
// lifeDeathSlack); its samples after that death are dropped, and every sample is numbered with its
// life. A track without lives (a player linked by the fallback heuristic) ends at the first death.
// R6_KEEP_AFTER_DEATH=1 keeps the samples after each death.
func (r *Reader) trimLives(tracks map[uint64]*PlayerMovement, links bodies) {
	keep := os.Getenv("R6_KEEP_AFTER_DEATH") == "1"
	deaths := make(map[string][]int) // death ticks per player, in tick order
	for _, d := range r.Deaths {
		deaths[d.Username] = append(deaths[d.Username], d.Tick)
	}
	for _, track := range tracks {
		playerIndex, ok := links.owner[track.Entity]
		lives := links.lives[playerIndex]
		if !ok || len(lives) == 0 {
			if ds := deaths[track.Username]; len(ds) > 0 {
				track.DeathTick = ds[0]
				if !keep {
					k := sort.Search(len(track.Samples), func(i int) bool { return track.Samples[i].Tick > ds[0] })
					track.Samples = track.Samples[:k]
				}
			}
			continue
		}
		track.Lives = make([]MovementLife, len(lives))
		next := 0
		for k, l := range lives {
			ml := MovementLife{Life: k + 1, Entity: l.entity, StartTick: l.start}
			if l.end >= 0 {
				ml.EndTick = l.end
			}
			ds := deaths[track.Username]
			for next < len(ds) && ds[next] < l.start {
				next++ // a death before this life began (no body linked for it)
			}
			if next < len(ds) && (l.end < 0 || ds[next] <= l.end+lifeDeathSlack) {
				ml.DeathTick = ds[next]
				next++
			}
			track.Lives[k] = ml
		}
		track.DeathTick = track.Lives[len(lives)-1].DeathTick
		out := track.Samples[:0]
		for _, s := range track.Samples {
			entity := track.Entity
			if s.Entity != 0 {
				entity = s.Entity
			}
			s.Life = lifeOf(lives, entity)
			if s.Life > 0 && !keep {
				if d := track.Lives[s.Life-1].DeathTick; d > 0 && s.Tick > d {
					continue
				}
			}
			out = append(out, s)
		}
		track.Samples = out
		// A respawned body first sends one position where it was created (near the team's starting spawn),
		// then nothing until the player deploys at the chosen spawn point 300–550 ticks later.
		for k := range track.Samples {
			s := track.Samples[k]
			if s.Life <= 0 || (k > 0 && track.Samples[k-1].Life == s.Life) {
				continue
			}
			l := &track.Lives[s.Life-1]
			l.DeployTick = s.Tick
			if l.StartTick == 0 || k+1 >= len(track.Samples) || track.Samples[k+1].Life != s.Life {
				continue // the opening snapshot: the body is at its spawn
			}
			n := track.Samples[k+1]
			dx, dy, dz := float64(n.X-s.X), float64(n.Y-s.Y), float64(n.Z-s.Z)
			if n.Tick-s.Tick > deployGapTicks || dx*dx+dy*dy+dz*dz > deployJump*deployJump {
				l.DeployTick = n.Tick
			}
		}
	}
}

// A life's first sample is where the body was created, before the player deployed (trimLives), when
// the next sample comes more than deployGapTicks later or more than deployJump metres away (a respawn
// 81 ticks after the death deployed 39 ticks after its creation, 32 m away).
const (
	deployGapTicks = 150
	deployJump     = 5
)

// trimAfterDeath drops a body's position updates after its death; the body keeps updating for
// seconds afterwards. With the exact death tick (Y11S2+: the kill feed row's tick, else the team
// status flip; see resolveDeaths) the track ends at that tick and DeathTick is set. Older formats only
// have the feed's whole-second time, so up to a second of updates after death can remain; after a
// plant the feed shows the defuser timer, and a kill is placed there when the player was still alive
// after the plant.
// R6_KEEP_AFTER_DEATH=1 keeps the updates after death (research/validate/validate_deaths.py checks them).
func (r *Reader) trimAfterDeath(tracks map[uint64]*PlayerMovement) {
	if len(r.Deaths) > 0 {
		keep := os.Getenv("R6_KEEP_AFTER_DEATH") == "1"
		deathTicks := make(map[string]int, len(r.Deaths))
		for _, d := range r.Deaths {
			deathTicks[d.Username] = d.Tick
		}
		for _, track := range tracks {
			tick, ok := deathTicks[track.Username]
			if !ok {
				continue
			}
			track.DeathTick = tick
			if keep {
				continue
			}
			k := sort.Search(len(track.Samples), func(i int) bool { return track.Samples[i].Tick > tick })
			track.Samples = track.Samples[:k]
		}
		return
	}
	deaths := make(map[string]float64)
	for _, u := range r.MatchFeedback {
		if u.Type == Kill && u.Target != "" {
			deaths[u.Target] = u.TimeInSeconds
		}
	}
	cut := func(samples []MovementSample, phase string, death float64) int {
		for k, s := range samples {
			if s.Phase == phase && s.Clock < death {
				return k
			}
		}
		return -1
	}
	for _, track := range tracks {
		death, ok := deaths[track.Username]
		if !ok {
			continue
		}
		k := cut(track.Samples, "planted", death)
		if k < 0 {
			k = cut(track.Samples, "action", death)
		}
		if k >= 0 {
			track.Samples = track.Samples[:k]
		}
	}
}

// attachLooks writes each track's views between samples, up to the death that ended the track.
func attachLooks(looks map[*PlayerMovement]*lookTrack, clock roundClock) {
	keep := os.Getenv("R6_KEEP_AFTER_DEATH") == "1"
	for track, l := range looks {
		for _, a := range l.at {
			if !keep && track.DeathTick > 0 && a.tick > track.DeathTick {
				break
			}
			_, _, elapsed := clock.at(a.tick)
			track.Look = append(track.Look, [3]float64{elapsed, round2(float64(a.aim[0])), round2(float64(a.aim[1]))})
		}
	}
}

// findTickBlocks chains tick block headers. A header only counts when the next header follows
// directly after its data (allowing a 2-byte gap), which rules out coincidental matches. Headers with a
// tick above limit are coincidental too: float data such as 00 80 3F 00 reads as tick 4,161,536, and
// the last block of a chain is not confirmed by a following header, so one such block (4 MB) swallowed
// the start of the entity stream in 1,245 pro rounds (most on Clubhouse) and the death trim then
// removed whole tracks.
func findTickBlocks(b []byte, limit int) []tickBlock {
	header := func(o int) (tick, size int, ok bool) {
		if o < 0 || o+12 > len(b) {
			return 0, 0, false
		}
		t := binary.LittleEndian.Uint32(b[o:])
		s := binary.LittleEndian.Uint32(b[o+4:])
		if binary.LittleEndian.Uint32(b[o+8:]) != 0 || t == 0 || int(t) > limit || s == 0 || s > maxTickBlockSize || o+12+int(s) > len(b) {
			return 0, 0, false
		}
		return int(t), int(s), true
	}
	next := func(o, size int) int {
		n := o + 12 + size
		if _, _, ok := header(n); ok {
			return n
		}
		if _, _, ok := header(n + 2); ok {
			return n + 2
		}
		return -1
	}
	blocks := make([]tickBlock, 0, 8192)
	for o := 0; o+12 <= len(b); {
		tick, size, ok := header(o)
		if !ok {
			o++
			continue
		}
		n := next(o, size)
		if n < 0 {
			o++
			continue
		}
		// A large block is suspect even when a header follows it: a coincidental header (tick 61,492 and
		// 3.9 MB in a round that ends at tick 57,536, or tick 4,369,100 and 4 MB) chains to a header-like
		// pattern behind it and hides the real blocks inside. Record it, end the chain and scan inside;
		// tickAt prefers the innermost block. Real blocks are under ~32 KB.
		for {
			blocks = append(blocks, tickBlock{start: o, end: o + 12 + size, tick: tick})
			if size > maxTrustedBlock {
				o += 12
				break
			}
			if n < 0 {
				o += 12 + size
				break
			}
			o = n
			tick, size, _ = header(o)
			n = next(o, size)
		}
	}
	return blocks
}

// movementOwners is the fallback for players without a decoded character slot (see linkBodies); it
// skips the players in skip and never picks an entity in taken.
// It maps each player's character entity to their header player index. The replay keeps
// player lists of [u64 player ID][slot header, 2–7 bytes][optional 8-byte field][u64 entity], where the
// entity is [u32 0xF0xxxxxx][u32 0]. Those lists sit before the movement stream; the same pairing occurs
// by chance inside other records later, so early links win. Among a player's candidates the character
// is the one with the most character position updates.
func (r *Reader) movementOwners(positions map[uint64]int, skip []bool, taken map[uint64]int) map[uint64]int {
	type candidate struct {
		entity    uint64
		early     bool
		positions int
	}
	ids := make(map[uint64]bool, len(r.Header.Players))
	for _, player := range r.Header.Players {
		ids[player.ID] = true
	}
	streamStart := indexFrom(r.b, movementMarker, 0)
	candidates := make([][]candidate, len(r.Header.Players))
	for playerIndex, player := range r.Header.Players {
		if player.ID == 0 || player.ReplacedBy != "" || skip[playerIndex] {
			continue
		}
		id := make([]byte, 8)
		binary.LittleEndian.PutUint64(id, player.ID)
		seen := make(map[uint64]int)
		for i := indexFrom(r.b, id, 0); i >= 0; i = indexFrom(r.b, id, i+1) {
			for gap := 1; gap <= 16; gap++ {
				o := i + 8 + gap
				if o+8 > len(r.b) {
					break
				}
				value := binary.LittleEndian.Uint64(r.b[o:])
				if ids[value] {
					break // the next player's entry
				}
				if value>>32 != 0 || value>>24 != 0xF0 {
					continue
				}
				if _, ok := taken[value]; ok {
					// another player's listed body, or not a character: skip the entity
					gap += 7
					continue
				}
				if positions[value] == 0 {
					// Another slot of the same entry, such as the prep drone listed before the character
					// in [0x61][0x05][0xFF][u8][u64 drone][u64 character]. Skip the entity.
					gap += 7
					continue
				}
				early := i < streamStart
				if k, ok := seen[value]; ok {
					candidates[playerIndex][k].early = candidates[playerIndex][k].early || early
				} else {
					seen[value] = len(candidates[playerIndex])
					candidates[playerIndex] = append(candidates[playerIndex], candidate{value, early, positions[value]})
				}
				break
			}
		}
		sort.Slice(candidates[playerIndex], func(a, b int) bool {
			ca, cb := candidates[playerIndex][a], candidates[playerIndex][b]
			if ca.early != cb.early {
				return ca.early
			}
			return ca.positions > cb.positions
		})
	}
	// Assign one entity per player. On a conflict the player whose candidate ranks higher keeps it and
	// the other moves to their next candidate.
	choice := make([]int, len(candidates))
	owner := make(map[uint64]int)
	better := func(a, b candidate) bool {
		if a.early != b.early {
			return a.early
		}
		return a.positions > b.positions
	}
	queue := make([]int, 0, len(candidates))
	for playerIndex := range candidates {
		queue = append(queue, playerIndex)
	}
	for len(queue) > 0 {
		playerIndex := queue[0]
		queue = queue[1:]
		for choice[playerIndex] < len(candidates[playerIndex]) {
			c := candidates[playerIndex][choice[playerIndex]]
			other, taken := owner[c.entity]
			if !taken {
				owner[c.entity] = playerIndex
				break
			}
			if better(c, candidates[other][choice[other]]) {
				owner[c.entity] = playerIndex
				choice[other]++
				queue = append(queue, other)
				break
			}
			choice[playerIndex]++
		}
		if choice[playerIndex] >= len(candidates[playerIndex]) && !skip[playerIndex] && r.Header.Players[playerIndex].ID != 0 {
			log.Debug().Str("player", r.Header.Players[playerIndex].Username).Msg("movement: no character entity")
		}
	}
	return owner
}

// positionCounts counts character position updates per entity. Drone updates also carry 0x40.
func (r *Reader) positionCounts() map[uint64]int {
	counts := make(map[uint64]int)
	for i := indexFrom(r.b, movementMarker, 12); i >= 0; i = indexFrom(r.b, movementMarker, i+1) {
		if i+6 > len(r.b) {
			break
		}
		flags := binary.LittleEndian.Uint16(r.b[i+4:])
		if flags&movementFlagPosition == movementFlagPosition && flags&movementFlagDrone == 0 {
			counts[binary.LittleEndian.Uint64(r.b[i-12:])]++
		}
	}
	return counts
}

// roundClock converts ticks to the round timer by interpolating between timer markers. Tick blocks
// do not advance at a fixed rate (about 215–255 per second has been seen), so one straight line drifts.
type roundClock struct {
	phases         []clockPhase
	ticksPerSecond float64
	actionStart    int // tick at which the prep countdown reached 0
	// From the millisecond timer (newPreciseClock): elapsed time is exact.
	precise      bool
	actionLength float64 // seconds on the action timer at its start
	plantElapsed float64 // seconds of action before the plant
	plantTick    int     // the completed plant, when the action timer's readings end before it (else 0)
	// The frame time table, for replays with no timer at all (custom games): elapsed is then the
	// recording's own time since its first frame, with no phase or timer reading.
	frames *frameTable
}

type clockPhase struct {
	name   string
	points []clockPoint
	length float64 // seconds on the timer at the phase's start (precise clock only)
	// ticks per second past the last reading, when measured around a stall (precise clock only; 0: the
	// rate of the last readings)
	endRate float64
}

type clockPoint struct {
	tick  int
	clock float64
}

// newRoundClock builds the round clock from the millisecond timer when the replay has it, else from
// every whole-second timer marker. Countdowns restart at prep, action and after a plant (plantFrames:
// the completed plant's defuser frames, completedPlant).
func (r *Reader) newRoundClock(plantFrames []defuserFrame) roundClock {
	plant := 0
	if len(plantFrames) > 0 {
		plant = plantFrames[len(plantFrames)-1].tick
	}
	if rc, ok := r.newPreciseClock(plant, plantFrames); ok {
		return rc
	}
	// A countdown restarts when the timer jumps up (prep to action) or jumps down within a few seconds
	// (a plant switches the action timer to the 45 s defuser timer).
	var raw [][]clockPoint
	last, lastTick := -1.0, 0
	for i := indexFrom(r.b, clockMarker, 0); i >= 0; i = indexFrom(r.b, clockMarker, i+1) {
		if i+9 > len(r.b) || r.b[i+4] != 0x04 {
			continue
		}
		clock := float64(binary.LittleEndian.Uint32(r.b[i+5:]))
		tick := tickBefore(r.b, i)
		if tick < 0 || clock > maxTimerSeconds {
			continue
		}
		jumpedDown := last-clock > 5 && tick-lastTick < clockJumpTicks
		// A plant that completes near 44 s on the action timer shows no jump, so split at the plant too.
		afterPlant := plant > 0 && lastTick <= plant && tick > plant && len(raw) > 0
		if len(raw) == 0 || clock > last+5 || jumpedDown || afterPlant {
			raw = append(raw, nil)
		}
		raw[len(raw)-1] = append(raw[len(raw)-1], clockPoint{tick, clock})
		last, lastTick = clock, tick
	}
	// A lone marker (a 0 at the start of the file) is not a countdown.
	counted := raw[:0]
	for _, pts := range raw {
		if len(pts) >= 3 {
			counted = append(counted, pts)
		}
	}
	rc := roundClock{}
	rates := make([]float64, 0, 256)
	for _, pts := range counted {
		for k := 1; k < len(pts); k++ {
			if pts[k-1].clock-pts[k].clock == 1 && pts[k].tick > pts[k-1].tick {
				rates = append(rates, float64(pts[k].tick-pts[k-1].tick))
			}
		}
	}
	if len(rates) == 0 {
		if len(r.frames.seconds) > 0 {
			rc.frames = &r.frames
		}
		return rc
	}
	sort.Float64s(rates)
	rc.ticksPerSecond = rates[len(rates)/2]
	// The action countdown starts highest; prep comes before it and the defuser countdown after.
	action := 0
	for k, pts := range counted {
		if pts[0].clock > counted[action][0].clock {
			action = k
		}
	}
	names := make([]string, len(counted))
	for k := range counted {
		switch {
		case k == action:
			names[k] = "action"
		case k == action-1:
			names[k] = "prep"
		case k == action+1:
			names[k] = "planted"
		}
	}
	for k, pts := range counted {
		if names[k] == "" {
			continue
		}
		// A marker in the file header can get a wrong tick, so keep the longest run of increasing ticks.
		pts = longestTickRun(pts)
		// The timer drops straight to 0 when a round ends early; keep only steady countdown steps.
		clean := []clockPoint{pts[0]}
		for _, p := range pts[1:] {
			prev := clean[len(clean)-1]
			if p.tick <= prev.tick || p.clock >= prev.clock {
				continue
			}
			if float64(p.tick-prev.tick) < 0.5*rc.ticksPerSecond*(prev.clock-p.clock) {
				continue
			}
			clean = append(clean, p)
		}
		rc.phases = append(rc.phases, clockPhase{name: names[k], points: clean})
		log.Debug().Str("phase", names[k]).Int("markers", len(clean)).Float64("ticksPerSecond", rc.ticksPerSecond).Msg("round clock")
	}
	rc.actionStart = -1
	for k, ph := range rc.phases {
		if ph.name == "action" && k > 0 && rc.phases[k-1].name == "prep" {
			prep := rc.phases[k-1].points
			rc.actionStart = prep[len(prep)-1].tick
		}
	}
	return rc
}

// longestTickRun returns the longest subsequence of countdown points whose ticks increase.
func longestTickRun(pts []clockPoint) []clockPoint {
	length := make([]int, len(pts))
	prev := make([]int, len(pts))
	best := 0
	for i := range pts {
		length[i], prev[i] = 1, -1
		for j := 0; j < i; j++ {
			if pts[j].tick < pts[i].tick && pts[j].clock > pts[i].clock && length[j]+1 > length[i] {
				length[i], prev[i] = length[j]+1, j
			}
		}
		if length[i] > length[best] {
			best = i
		}
	}
	run := make([]clockPoint, length[best])
	for i, k := best, length[best]-1; i >= 0; i, k = prev[i], k-1 {
		run[k] = pts[i]
	}
	return run
}

// at returns the phase, the timer reading and the seconds since the action phase began.
func (rc roundClock) at(tick int) (phase string, clock, elapsed float64) {
	if len(rc.phases) == 0 {
		if rc.frames == nil {
			return "", 0, 0
		}
		return "", 0, round2(rc.frames.since(tick))
	}
	ph, end, idx := rc.phases[0], 0, 0
	for k := 1; k < len(rc.phases); k++ {
		prev := rc.phases[k-1].points
		e := prev[len(prev)-1].tick
		if rc.phases[k].name == "planted" && rc.plantTick > 0 {
			e = rc.plantTick // the action continues at 0:00 until the plant completes
		}
		if tick > e {
			ph, end, idx = rc.phases[k], e, k
		}
	}
	if rc.precise {
		phase = ph.name
		if idx > 0 && tick < ph.points[0].tick {
			phase, clock, elapsed = rc.preciseBetween(rc.phases[idx-1], ph, end, tick)
		} else {
			clock, elapsed = rc.preciseAt(ph, tick)
		}
		// The game shows 0:00 once a countdown runs out (a plant still running, the round's end).
		return phase, round2(math.Max(clock, 0)), round2(elapsed)
	}
	pts := ph.points
	k := sort.Search(len(pts), func(i int) bool { return pts[i].tick >= tick })
	switch {
	case k == 0:
		clock = pts[0].clock + float64(pts[0].tick-tick)/rc.ticksPerSecond
	case k == len(pts):
		clock = pts[k-1].clock - float64(tick-pts[k-1].tick)/rc.ticksPerSecond
	default:
		a, b := pts[k-1], pts[k]
		clock = a.clock + (b.clock-a.clock)*float64(tick-a.tick)/float64(b.tick-a.tick)
	}
	if rc.actionStart >= 0 {
		elapsed = float64(tick-rc.actionStart) / rc.ticksPerSecond
	}
	return ph.name, round2(clock), round2(elapsed)
}

// tickLimit bounds real ticks from the round timer markers. A marker's tick comes from the innermost
// block header before it, which can itself be coincidental (512,003 or 4,915,200 where the round ends
// near 50,000), so markers above twice the 90th percentile are dropped. Entity updates run at most about
// 3% past the last marker (25 rounds checked); the limit allows 5% and 2,000 ticks.
func (r *Reader) tickLimit() int {
	var ticks []int
	for i := indexFrom(r.b, clockMarker, 0); i >= 0; i = indexFrom(r.b, clockMarker, i+1) {
		if i+9 > len(r.b) || r.b[i+4] != 0x04 || binary.LittleEndian.Uint32(r.b[i+5:]) > 600 {
			continue
		}
		if t := tickBefore(r.b, i); t > 0 {
			ticks = append(ticks, t)
		}
	}
	if len(ticks) == 0 {
		return maxTick
	}
	sort.Ints(ticks)
	p90 := ticks[len(ticks)*9/10]
	last := 0
	for _, t := range ticks {
		if t <= 2*p90 {
			last = t
		}
	}
	return min(maxTick, last+last/20+2000)
}

// tickBefore returns the tick of the innermost block header just before offset. Event data nests
// smaller tick blocks inside larger ones, so the nearest header is more precise than the outer chain.
func tickBefore(b []byte, offset int) int {
	for o := offset - 12; o >= 0 && o > offset-4096; o-- {
		t := binary.LittleEndian.Uint32(b[o:])
		s := binary.LittleEndian.Uint32(b[o+4:])
		if t == 0 || t > maxTick || s == 0 || s >= 100_000 || binary.LittleEndian.Uint32(b[o+8:]) != 0 {
			continue
		}
		if o+12+int(s) >= offset {
			return int(t)
		}
	}
	return -1
}

func round2(v float64) float64 {
	return math.Round(v*100) / 100
}

func indexFrom(b, sep []byte, from int) int {
	if from >= len(b) {
		return -1
	}
	i := bytes.Index(b[from:], sep)
	if i < 0 {
		return -1
	}
	return from + i
}

func float32At(b []byte, o int) float32 {
	return math.Float32frombits(binary.LittleEndian.Uint32(b[o:]))
}

func isWorldCoordinate(x, y, z float32) bool {
	for _, v := range []float32{x, y, z} {
		if v != v || v > 1000 || v < -1000 {
			return false
		}
	}
	return x != 0 || y != 0
}

func isUnitish(qz, qw float32) bool {
	n := qz*qz + qw*qw
	return n > 0.98 && n < 1.02
}

// headMarker starts the first of two animation bones in character updates: [headMarker][f32 offset
// x, y, z][f32 1][quaternion][f32 1]. Their rotations do not follow the view (see aim.go); the trace
// (trace.go) still reads them.
var headMarker = []byte{0x02, 0x00, 0x70, 0x88, 0x98, 0x58}

// facing converts a rotation angle about Z (radians) to a heading in degrees counterclockwise from +X.
// Characters face along their local +Y axis, so the heading is the rotation plus 90°; checked against
// the direction of travel (median 16° off for the aim while moving, 85° without the offset).
func facing(rad float64) float32 {
	deg := math.Mod(rad*180/math.Pi+90+540, 360) - 180
	return float32(deg)
}

// time returns the tick with its phase, timer and elapsed time.
func (rc roundClock) time(tick int) EntityTime {
	phase, clock, elapsed := rc.at(tick)
	return EntityTime{Tick: tick, Phase: phase, Clock: clock, Time: elapsed}
}
