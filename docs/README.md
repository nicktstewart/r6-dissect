# r6-dissect documentation

A reference for the Rainbow Six Siege replay format (`.rec`) as decoded by this parser, and for the map calibration
used by the 2D viewer. The pages describe what is in the file: byte layouts, hashes, meanings, edge cases and season
differences. The code in [`dissect/`](../dissect) is the ground truth; each page names the files that implement it.

Conventions:

- All integers are little-endian. Offsets are into the decompressed data unless a page says otherwise.
- Hex bytes are written as they appear in the file: `1B [slot] 4C 50 91 CE`. A hash written as one word
  (`CE91504C`) is the u32 value, so its bytes in the file are reversed.
- `[u64 entity]`, `[f32 x, y, z]` and similar name fields; `[n bytes]` is a run of undecoded or variable bytes.
- "Y11S2+" means the header's `code` is at least the Y11S2 build ([Code versions](format/header.md#code-versions)).
- "Validated on N rounds" lines report the checks behind a rule. Rules without one are less certain, and pages say
  so where it matters.

## How a replay is structured

A match is a folder of round files (`Match-<date>-<id>-R01.rec`, …). Each round file is:

```
"dissect" magic and version bytes
header: key/value strings (version, map, match type, players, scores)
zstd frames -> body:
    channels of tick blocks [u32 tick][u32 size][u32 0][data]
        game events   replicated objects: timer, kill feed, defuser, scoreboard, loadouts, health
        team status   alive/dead per player
        entities      spawns, state updates (positions, aim, stance), removals
        events        column-oriented events: destruction hits, blasts
        properties    column-oriented property state (mostly undecoded)
```

The parser finds most records by byte pattern rather than by walking the channels; see
[How the parser reads a file](format/overview.md#how-the-parser-reads-a-file).

## Reading order

Start with the container, then the metadata, then whichever topic you need.

1. [File layout and parsing](format/overview.md): magic, header encoding, frame time table, compression, tick blocks,
   shared encodings.
2. [Header and match metadata](format/header.md): header keys, match types, game modes, map IDs, code versions, site.
3. [Players and teams](format/players.md): player records, team roles, which entity each player controls, slot objects.
4. [Entity records and movement](format/entities.md): spawns, state updates, aim, stance, posture, vaults, interactions.
5. [Round clock and timers](format/clock.md): timer signals, phases, plants after 0:00.

Topics:

| Page | Covers |
| --- | --- |
| [Objects and ownership](format/objects.md) | assets, kinds, effect assets, hatch reinforcements, who placed an object, gas pipes |
| [Defuser](format/defuser.md) | plant and disable attempts, completion, carrier |
| [Kill feed, deaths and scoreboard](format/kill-feed.md) | feed rows, unnamed players, legacy feed, team status, scoreboard rows, death tick |
| [Loadouts and weapon names](format/loadouts.md) | inventory records, ammo, weapon hashes, reloads (HUD channel) |
| [Weapons in hand, shots and hits](format/weapons.md) | weapon entities and states (draw, put away, firing, reload), shots with their traces, attachments, weapon class and fire mode, speed, the last hit's side, damage class and body region |
| [Player actions](format/actions.md) | item in hand and its use (throws, deploys, drones, abilities, reinforcing), item ids, observing and spectating |
| [Health, damage and downs](format/health.md) | health component, damage, heals, armor, downs, revives, deduced cause and attacker of each change |
| [Timeline channel](format/timeline.md) | the game's log of kills, downs (with the downer), revives, plants; Team Deathmatch kills |
| [Rappel](format/rappel.md) | rope and hook entities, who is on the rope |
| [Pings](format/pings.md) | marker channel: yellow and smart pings, spotted enemies |
| [Decals](format/decals.md) | decal channel: bullet holes, blood, blood trails |
| [Sounds](format/sounds.md) | sound channel: sound starts and ends, categories, emitters, surfaces |
| [Visual effects](format/effects.md) | FX channel: every effect with its class name, kind, end and player |
| [Events channel](format/events-channel.md) | column layout, event classes |
| [Destruction](format/destruction.md) | materials, damage records, blasts, hole reconstruction, studs, surfaces, charge openings |
| [Duels](format/duels.md) | one player against one enemy: shots and hits between them, view at the start, who shot and hit first, result |
| [Melee](format/melee.md) | animation graph, swings, hammer, targets |
| [Operator bans](format/bans.md) | ban entries, banning team |
| [Property channel](format/property-channel.md) | column layout, what is known |
| [Season changes](format/seasons.md) | what changed per version, Y11S3 → Y11S4 in detail |
| [Hash names](format/hash-names.md) | CRC32 names of the property and class hashes used in these pages |
| [Not yet decoded](format/open-questions.md) | known unknowns and open questions |

Separate from the format:

- [The 3D view](3d.md): what the viewer's 3D mode draws and from which data, its cameras, and loading a map model built from your own game files.
- [Map calibration](calibration.md): `maps/calibration.json`, floor plans, the manual calibration tool, and how to
  collect data for a new map.

## Where the knowledge comes from

Most rules were established by differential analysis of decompressed replays (`r6-dissect --dump`) on local ranked
and custom rounds and on several thousand tier-1 pro rounds of Y11S2 and Y11S3 (August to October 2026), then
checked against independent signals in the same files (kill feed against scoreboard, health against deaths, and so
on). Y11S4 notes come from local matches recorded at the start of that season. The earlier upstream format work is in
[redraskal/r6-dissect](https://github.com/redraskal/r6-dissect). The channel framing, the marker, decal, sound and HUD channel layouts, the
effect names and the animation table are ported from [SorrowXXX/r6-rec-reverse](https://github.com/SorrowXXX/r6-rec-reverse) (MIT,
including its pull request #2, since merged) and checked here against the parser's own signals.
