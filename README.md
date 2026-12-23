# r6-dissect

Replay parser, CLI and 2D/3D round viewer for Rainbow Six Siege match replays (`.rec`, the Dissect format).

**Try the viewer: [nicktstewart.github.io/r6-dissect](https://nicktstewart.github.io/r6-dissect/)**. Drop a match folder or a round's `.rec` onto the map.

This fork of [redraskal/r6-dissect](https://github.com/redraskal/r6-dissect) reads far more of the replay
than the header and kill feed: every player's position, facing, camera aim and stance on every update, exact
deaths, health and damage, loadouts, the scoreboard, plant and disable attribution, gadgets and their owners,
rappels, melee, wall destruction, the game's own event timeline, pings, bullet and blood decals, sounds, visual effects,
postures (lean, aim down sights), reloads and player actions (gadget throws and deploys, drones, abilities,
reinforcing, observing). It is checked against 5,404 tier-1 pro rounds (August to October 2026)
and current for Y11S4 (Operation Vital Signal, December 2026).

- **CLI**: `r6-dissect -m round.rec -o round.json`
- **Go library**: `github.com/nicktstewart/r6-dissect/dissect`
- **Browser**: the [viewer](https://nicktstewart.github.io/r6-dissect/) parses a `.rec` in the browser with WebAssembly and plays the round
  back on the floor plans. Nothing is uploaded.
- **Format reference**: [docs/](docs/README.md) documents the `.rec` byte format topic by topic, including
  [season changes](docs/format/seasons.md), and [map calibration](docs/calibration.md).

**Built with it**:

- [R6 Replay](https://r6replay.com) ([source](https://github.com/nicktstewart/r6replay), AGPL-3.0): a free,
  open-source desktop and web app on this parser's JSON: match stats, CSV and Excel exports, coaching, and its own
  2D and 3D round viewer. Start there if you want an app rather than a parser.
- [CCLAN 2026 stats on R6 Replay Stats](https://www.r6replaystats.com/competition/cclan-2026), tournament
  statistics aggregated from every match replay of the event, made with an earlier version of this parser.

## Quick start

```bash
go install github.com/nicktstewart/r6-dissect@latest
r6-dissect -m Match-2026-10-03_14-42-43-44668-R01.rec -o round.json   # one round, with movement
r6-dissect Match-2026-10-03_14-42-43-44668 -o match.json              # whole match (header, feed, stats)
r6-dissect Match-2026-10-03_14-42-43-44668 -o match.xlsx              # Excel
r6-dissect --info Match-2026-10-03_14-42-43-44668-R01.rec             # header only
```

`-m` reads movement and everything built on it (deaths, health, rappels, destruction, entities). Without it
the output is the upstream r6-dissect JSON (header, players, kill feed and stats) plus, from Y11S2, the game's
`timeline` (kills, downs with the downer, revives, plants), Team Deathmatch kills from it, `seconds` on kill feed
rows and the header's `endTime`.

Older replays: Y7S1 to Y11S1 give the header, kill feed and scoreboard as before, and Y6S1 files (container V4)
now open with their header. The game's timeline is read from Y9S2, and `-m` gives every player's
movement and view from Y8S1 on. Posture, shots, duels, deaths, health and loadouts are read from Y10S2 on. Y9S2 and
Y9S3 have not been tried on replays (see [season changes](docs/format/seasons.md#y6s1-to-y11s1-containers-entity-records-and-the-timeline)).

## What `-m` adds

| Field | Contents |
| --- | --- |
| `movement` | Per player: position, facing, camera aim (yaw, pitch), stance (standing, crouched, prone) on every update, the exact death tick. `look`: where the view changed while the body stood still. `postures`: changes of state, gait, lean and aiming down sights (Y11S3+). Skopos follows whichever shell she controls. In Team Deathmatch a track follows every life (`lives`, `life` on each sample). |
| `deaths` | Exact death tick per player, from the kill-feed row, scoreboard and team status; `seconds` from the replay's frame time table; the killing hit's damage class, side and body zone (Y11S3+). Every death of a Team Deathmatch round, with killer and life. |
| `matchFeedback` | Kill feed read from its records: killer, victim, headshot, team kills, weapon hash and name, the loadout slot it came from, exact tick and clock. Plants and disables rebuilt from the replay. |
| `scoreboard` | Per player: kills, deaths, assists, plants, score, totals before and after the round, score change ticks. |
| `players[].loadout`, `players[].role` | Exact loadout (primary, secondary, gadgets, drone) with magazine and reserve; attack or defense side. |
| `health` | Health over time, damage taken per hit, heals, boosts, downs (who downed, who finished, bleed-out), revives. |
| `defuserActions`, `defuserCarriers` | Every plant and disable attempt with the acting player, completion and timing; who carried the defuser when, and how each carry ended. |
| `entities` | Drones, gadgets, reinforcements, barricades, dropped weapons, rappel ropes, gas pipes: placement, owner (with the method), removal. |
| `rappels` | Every stretch on a rappel rope, its wall and floor, how it ended, time upside down; kills flag `killerOnRappel` / `victimOnRappel`. |
| `destructionHits`, `holes`, `blasts`, `damage` | Bullet and pellet wall hits attributed to shooter and weapon; holes with their sources, size, usage class and geometric class (walkable, vaultable, head, crouch, foot); gadget blasts; damage to placed objects. |
| `melee` | Every melee swing (knife, Aruni's and Skopós's punches, Azami's kunai) from the character's animation graph, plus Sledge's hammer impacts: tick, player, kind, view, what it hit (player, barricade, panel, gadget, wall, floor, ceiling or air, with the point), the hole it lies on and clusters of swings on one wall spot. |
| `pings` | Yellow and smart pings with the pinger, position and lifetime; spotted enemies (Y11S2+). |
| `decals` | Bullet holes, blood and blood trails with position, surface normal and wall, floor or ceiling (Y11S2+). |
| `sounds` | Every sound the game played: start and end tick, category (footsteps, weapons, impacts…), sound id, emitting player, position, the surface underfoot and the weapon family; one compact array per sound (Y11S2+). |
| `effects` | Every visual effect: tick, end, class, name and kind (explosion, breach, gadget, smoke…), player and position (Y11S2+). |
| `reloads` | Every reload per player and weapon, with the magazine before and after (Y11S2+). |
| `duels` | One player against one enemy, from the first shot or hit between them to a kill or 2 s without one: per side the weapon, result, state and view at the start, rounds fired, hits, head hits, damage, who shot and hit first ([Duels](docs/format/duels.md), Y11S2+). |
| `weapons`, `shots` | Per player and weapon: loadout slot, attachment and skin ids, class and fire mode (Y11S3+), cycle time, states (drawing, putting away, firing, reloading) and shots fired; every shot with its tick, origin, direction and range ([Weapons](docs/format/weapons.md), Y11S2+). Damage events in `health` and deaths also get the hit's side, damage class and body region; movement samples get the speed (Y11S3+). |
| `actions` | What each player does with an item: throws, deploys, drone launches, abilities, reinforcing, planting, pickups and reloads, with the item name and each step (taken out, held, released, placing, put away); looking through drones and cameras, and spectating after death (Y11S3+). See [docs/format/actions.md](docs/format/actions.md). |

### Movement

`movement` holds one track per player (`username`, `teamIndex`, `entity`) with samples
`{tick, phase, clock, time, x, y, z, yaw, aimYaw, aimPitch, stance}`. Positions are in metres. `clock` is
the in-game timer, `time` the seconds since the action phase began (negative in prep). Angles are in
degrees, yaw counterclockwise from +X. `stance` is 1 standing, 0 crouched, -1 prone. Samples are sent on
change, so hold the last one through gaps. Tracks stop at the exact death tick. In Team Deathmatch a track
holds every life: `lives` lists each life's body, start, end, death and deploy ticks, and each sample's `life`
says where to break the trail ([Lives](docs/format/entities.md#lives-team-deathmatch)).

## Accuracy

Full export of all 5,404 tier-1 pro rounds (all regional leagues' Stage 2 and the Esports World Cup, 2026):

| Data | Result |
| --- | --- |
| Players with a movement track | 53,850 / 54,005 (99.71 %). The other 155 have no body in the file: recordings that end in prep, attackers who never spawned before the recording stopped, one corrupt round. |
| Player side (attack / defense) | 54,005 / 54,005 |
| Killed players' tracks ending at the death tick | 37,251 / 37,251 |
| Kills with an exact tick | 37,226 / 37,226 |
| Kills with a named weapon or cause | 37,220 / 37,226 (99.98 %) |
| Killer on the other team (121 team kills flagged separately) | 37,105 / 37,105 |
| Deaths matched by the health record | 37,251 / 37,251; 99.98 % within about 0.1 s of the death tick |
| Plant and disable attempts attributed from the replay | 3,213 / 3,213, all on the right side |
| Rappels by attackers | 27,075 / 27,075 (hand check: 0 false, 0 missed of 76) |
| Entity owners | 82 % read from the replay (placer record, operator, holder, weapon, rope, twin, source); the rest are map objects (default barricades, gas pipes, the defuser) and no guesses. |

Checked on samples rather than the full set: round clock within 1 s of the millisecond timer for 95 % of
deaths (420 rounds); killer's camera aim a median 1.3° off the victim at the kill (480 rounds); loadout
contains the kill weapon for 99.55 % of kills (2,400 rounds); bullet and pellet wall hits attributed to the
shooter for 97.3 % of 1.66 M hits, about 95 % correct where checkable (952 rounds); hole usage class right
on 42 of 48 decidable hand-checked holes; geometric hole class passable for 84.5 % of walked-through holes,
at most 7.8 % false passable (750 rounds). Melee swings found before 89 % of knife damage on barricades by non-shield
operators and 72 of 80 melee kills, 2 of 1,066 swings during gunfire; the swing's target is the barricade for 84 % of
knife damage and the victim for 77 % of melee kills (232 rounds).

## Viewer (2D and 3D)

Open it at **[nicktstewart.github.io/r6-dissect](https://nicktstewart.github.io/r6-dissect/)**. To run it locally instead: [viewer/](viewer/) is a
static page with no build step and no dependencies.

```bash
sh scripts/build-wasm.sh          # builds viewer/r6-dissect.wasm and copies wasm_exec.js
python -m http.server 8000        # from the repository root
# open http://localhost:8000/viewer/ and drop a match folder, .rec files or JSON exports onto the map
```

Open a whole match folder (`Match-...` with its `-R01.rec`, `-R02.rec`, ...) with **Open match folder**
or by dropping it on the map. The first round opens as soon as it is parsed (a few seconds) while the rest
parse in the background in Web Workers, and a round strip shows each round's score and winning side. `[`
and `]` (or Page Up and Page Down) step between rounds, keeping the zoom.

Rounds are grouped by match ID, so a match a reconnect split across several folders plays as one match, and
dropping a folder of many matches gives a match picker. A round whose recording ended before its result takes
the result from the next round's score (dashed) or is marked cut. **Match stats** shows per-player kills,
deaths, assists, headshot share, opening kills and deaths, and KOST across the parsed rounds, plus each round's
winner, how they won, site and opening kill.

It draws each player with team colour, aim line (longer while aiming down sights, with a tick on the leaning
side), stance (dot size), health ring, reload arc, downed and dead markers, name and operator, with 5-second
trails. Map layers add kill lines from killer to victim, shot traces, explosions and breaches, pings, gadgets and moving drones with their owners,
plant and disable spots, blood, and optionally bullet holes, reinforcements, sound ripples (footsteps, gunfire, hits) and a whole-round heatmap (of the
followed player, or everyone); hover any of them for details.
The side panel shows the round (mode, site, winner and how they won, bans), each player's health, state and
kills so far, a card for the followed player (loadout, what they have in hand or are watching, shots, damage taken, reloads,
gadget uses, kills, how they died) and an
event feed of kills (weapon, headshot, team kill), downs, revives and defuser completions, also marked on the
timeline, and optionally gadget throws, deploys, drone launches, abilities and reinforcements. Space plays and pauses, arrow keys step one second, `,` and `.` a tenth, 1 to 9 switch floors, the
wheel zooms and dragging pans. Click a player (in the list or on the map) to follow their floor, or an event
to jump to it. Team Deathmatch rounds follow every life: players respawn, and their trails break between lives.
**3D** (top right of the map) shows the same round in 3D, built from the replay and the floor plans:
- walls extruded from the floor plan's wall lines;
- the replay's wall holes as they open, and reinforcements and barricades as placed;
- players with their stance and aim, and shots, explosions and breaches.

The cameras are free orbit, follow, eyes (the followed player's view along their aim) and top. Floors above the one you pick are cut away. The r6replay desktop app
can also draw a level built from your own game install ([r6-maps](https://github.com/nicktstewart/r6-maps)); the web
viewer never loads game files. See [docs/3d.md](docs/3d.md).
Without the WebAssembly build it still opens JSON exports from the CLI. `?round=<url>`
opens a hosted export. The [Pages workflow](.github/workflows/pages.yaml) publishes the viewer with the
WebAssembly build.

### Map calibration

[maps/calibration.json](maps/calibration.json) maps replay world coordinates (metres) onto floor-plan
pixels for each map and floor, and picks the floor from `z`. Calibrated: Bank, Border, Calypso Casino, Chalet, Clubhouse, Coastline,
Consulate, Fortress, Kafe Dostoyevsky, Kanal, Lair, Nighthaven Labs, Oregon (Tier 3 is drawn on the top floor),
Outback and Villa. Check or adjust a calibration by eye with [viewer/calibrate.html](viewer/calibrate.html):
it draws the round exports' movement over each floor plan and lets you drag either layer into place. The floor plans are not in this repository:
the viewer loads them from [nicktstewart/siegemaps](https://github.com/nicktstewart/siegemaps)
(`assets/map-sources`), based on Sternab's map collection.
Rounds on a map without a calibration still open: the viewer draws all floors on a plain 5 m grid.
[docs/calibration.md](docs/calibration.md) describes the file format, the tool and how to collect data for a new map.

```text
px = matrix[0][0]*x + matrix[0][1]*y + offset[0]
py = matrix[1][0]*x + matrix[1][1]*y + offset[1]
```

## CLI Usage
Print a match overview by specifying a match folder or .rec file:
```bash
r6-dissect --info Match-2023-03-13_23-23-58-199
# or
r6-dissect --info Match-2023-03-13_23-23-58-199-R01.rec
```
```
5:20PM INF Version:          Y8S1/7422506
5:20PM INF Recording Player: redraskal [1f63af29-7ebe-48e7-b570-e820632d9565]
5:20PM INF Match ID:         d74d2685-193f-4fee-831f-41f8c7792250
5:20PM INF Timestamp:        2023-03-13 13:00:08 -0500 CDT
5:20PM INF Match Type:       QuickMatch
5:20PM INF Game Mode:        Bomb
5:20PM INF Map:              House
```
You can export round stats to a JSON file:
```bash
r6-dissect Match-2023-03-13_23-23-58-199-R01.rec -o round.json
```
Example:
```json
{
  "gameVersion": "Y8S1",
  "codeVersion": 7422506,
  "timestamp": "2023-03-13T23:25:46Z",
  "matchType": {
    "name": "Ranked",
    "id": 2
  },
  "map": {
    "name": "Villa",
    "id": 88107330328
  },
  "site": "2F Aviator Room, 2F Games Room",
  "recordingPlayerID": 15451868541914624436,
  "recordingProfileID": "1f63af29-7ebe-48e7-b570-e820632d9565",
  "additionalTags": "423855620",
  "gamemode": {
    "name": "Bomb",
    "id": 327933806
  },
...
  "teams": [
    {
      "name": "YOUR TEAM",
      "score": 1,
      "won": true,
      "winCondition": "KilledOpponents",
      "role": "Attack"
    },
    {
      "name": "OPPONENTS",
      "score": 0,
      "won": false,
      "role": "Defense"
    }
  ],
  "players": [
    {
      "id": 1830934665040226621,
      "profileID": "f33396d4-714b-442d-b110-9237e291cc71",
      "username": "IanFiftyForty",
      "teamIndex": 1,
      "operator": {
        "name": "Oryx",
        "id": 104189664155
      },
      "heroName": 243632506966,
      "alliance": 0,
      "roleImage": 104189664090,
      "roleName": "ORYX",
      "rolePortrait": 258649622576
    },
...
  "matchFeedback": [
    {
      "type": "Other",
      "time": "2:59",
      "timeInSeconds": 179,
      "message": "Friendly Fire is now active"
    },
    {
      "type": "Kill",
      "username": "ReithYT",
      "target": "Ambatakum.",
      "headshot": false,
      "time": "1:51",
      "timeInSeconds": 111
    },
...
```
Or the entire match:
```bash
r6-dissect Match-2023-03-13_23-23-58-199 -o match.json
```
Export an Excel spreadsheet by swapping .json with .xlsx.
```bash
r6-dissect Match-2023-03-13_23-23-58-199-R01 -o match.xlsx
```
Output JSON to the console (stdout) with the following syntax:
```bash
# entire match
r6-dissect Match-2023-03-13_23-23-58-199-R01
# or single round
r6-dissect Match-2023-03-13_23-23-58-199-R01/Match-2023-03-13_23-23-58-199-R01.rec
```

See example outputs in [/examples](examples/).

## Importing a .rec file
```go
package main

import (
	"log"
	"os"

	"github.com/nicktstewart/r6-dissect/dissect"
)

func main() {
	f, err := os.Open("Match-2023-03-13_23-23-58-199-R01.rec")
	if err != nil {
		log.Fatal(err)
	}
	defer f.Close()
	r, err := dissect.NewReader(f)
	if err != nil {
		log.Fatal(err)
	}
	// Use r.ReadPartial() for faster reads with less data (designed to fill in data gaps in the header)
	// dissect.Ok(err) returns true if the error only pertains to EOF (read was successful)
	if err := r.Read(); !dissect.Ok(err) {
		log.Fatal(err)
	}
	print(r.Header.GameVersion) // Y8S1
}
```

### WebAssembly

`cmd/wasm` registers `r6dissect.parse(bytes: Uint8Array, movement = true)`, which returns the same JSON as
`r6-dissect -m` as a string. See [viewer/viewer.js](viewer/viewer.js) for loading it.

## Tests

`go test ./...`. `Test_operatorsMissing` and `Test_operatorsRedundant` call Ubisoft's online operator API and
fail offline. Tests that need replays not in the repository skip themselves.

## Credits

Built on [r6-dissect](https://github.com/redraskal/r6-dissect) by Benjamin Ryan
([redraskal](https://github.com/redraskal)), with work by [stnokott](https://github.com/stnokott) and other
contributors, and reverse engineering by [draguve](https://github.com/draguve) and contributors at
[draguve/R6-Replays](https://github.com/draguve/R6-Replays). The channel framing, timeline, frame time table, pings, decals,
sounds, visual effect names, postures, reloads, weapon states, shots, attachments and the game's destruction cuts (RealBlast) follow [SorrowXXX/r6-rec-reverse](https://github.com/SorrowXXX/r6-rec-reverse) and its PR #2. Movement, aim, health, destruction, the format
notes, the map calibration and the viewer are by Nick Stewart ([nicktstewart](https://github.com/nicktstewart)).
Floor plans: [siegemaps](https://github.com/nicktstewart/siegemaps), based on Sternab's collection. The 3D view
uses [three.js](https://threejs.org/) (MIT, [viewer/vendor/three-LICENSE](viewer/vendor/three-LICENSE)).

MIT licence: see [LICENSE](LICENSE).
