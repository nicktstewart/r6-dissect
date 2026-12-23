# Season changes

What changes between game versions, as far as the parser knows. Versions are compared by the header's `code`
(constants on [Header](header.md#code-versions)). Seasons not listed read like the season before.

## Y11S3 → Y11S4 (December 2026)

First Y11S4 build seen: code 10050079 (`Y11S4_Alpha05`). Last Y11S3 build seen: 10048442. Based on 100 local
rounds from 22 matches recorded on 2026-12-02 and 12-03 (ranked flex, solo/duo, unranked, Quick Match, Team
Deathmatch and custom games); pro rounds of Y11S4 have not been checked yet.

| Area | Through Y11S3 | Y11S4 | Page |
| --- | --- | --- | --- |
| Player-list mask | `0x04` character slot, `0x10` 8-byte field, `0x01` drone slot | `0x01` character slot, `0x04` 8-byte field before it; mask `0x00` entries carry a drone | [Players](players.md#y11s4) |
| Recording player's list entries | normal header | `01 01 [character]`, no header | [Players](players.md#y11s4) |
| Slot record naming the player | `23 [slot] EE D4 45 C8 08 [u64 player ID]` | `1B [slot] 4C 50 91 CE [12 bytes] 22 EE D4 45 C8 08 [u64 player ID]`, sometimes with other 16-byte properties before `CE91504C` | [Players](players.md#slot-objects-in-the-game-events-channel) |
| Match type 2 | Ranked (the one ranked playlist) | Ranked Flex | [Header](header.md#match-types) |
| Match type 22 | not seen | Ranked Solo/Duo | [Header](header.md#match-types) |
| Match types 7 and 13 | 9 was Unranked | 7 Unranked, 13 Team Deathmatch; game modes Team Deathmatch and Quick Match Secure Area | [Header](header.md#match-types) |
| Maps | | new IDs `KanalY11` 441408792952, `OutbackY11` 441825219764, `EmeraldPlainsY11` 441842102525; `OregonY11` 434715462383 (already in Y11S2 ranked) | [Header](header.md#map-ids) |
| Ranked bans | (pro play) 4, then 6 from round 4 | 2, 4, 6 in a half's first three rounds | [Bans](bans.md#how-the-list-behaves) |
| Channel framing | one block | Team Deathmatch rounds hold several blocks; channel flag 1 | [File layout](overview.md) |
| Doc | Stim Pistol | E-HEAL Monitor (`6A7F5AD68A`); Healing Patch objects (asset `D76AE941`, kind 122, one per teammate at prep start); ramping heals; self-revive 0 → 100 | [Health](health.md#reading-changes), [Objects](objects.md#assets) |
| New weapon | | MBZ-19 (`68C17C144A`, carried asset `C17C147F`, kind 102) for Jäger, Warden and Thunderbird | [Loadouts](loadouts.md#added-by-hand-y11s2y11s4) |
| Armor | maximum and health rise in one record | can arrive in two records 8 ticks apart | [Health](health.md#reading-changes) |
| Stance | posture f32 60 bytes after `7C2DB2EC 7C2DB2EC` | 76 bytes after it | [Entities](entities.md#stance) |
| Animation table | schema `2405010A` (722 bytes) | schema `1DA01F18` (726 bytes): movement state, lean, gait and the death hit at new offsets | [Entities](entities.md#posture) |
| Solo custom games | | a team without players never gets the defuser handle and no plant completion row is written | [Defuser](defuser.md#reading-an-attempt) |

The parser reads the version's slot layout first and falls back to the other only if it links more players, so
builds between the versions seen still read. Y11S3 rounds read byte-identically before and after the Y11S4 changes
(41 rounds checked).

## Y11S3

- The decoders read Y11S3 like Y11S2 (there is no Y11S3 code constant). Two changes the parser handles without a
  version check: the [timeline channel](timeline.md) switched from five fixed lists to tagged events (each entry is
  tried in both layouts; the first Y11S3 build seen with tagged events is 9867974), and the container's properties
  gained `endtime` ([Frame time table](overview.md#frame-time-table)).
- Some players have an empty `playername` everywhere ([Kill feed](kill-feed.md#unnamed-players)).
- Weapon balance shows in the ammo: SMG-12 magazine 32 → 22, CSRX 300 reserve 30 → 45.
- The Villa basement was reworked (relevant to floor plans, not the format).

## Y11S2 (code 9718747)

The parser's modern decoders start here:

- kill feed rows as replicated objects (`59 34 E5 8B 04` + properties), with headshots, weapons and team kills;
- scoreboard rows, loadouts, ammo and the health component;
- the header's operator from `rolename`;
- player IDs in player records from the `C845D4EE` property;
- the camera block (aim) in character updates.
- the [timeline channel](timeline.md) as five counted lists (kills, downs, revives, phases, defuser).

Y11S2_1 (code 9734089) used a new dissect-ID marker in player records, `8C 61 1A 75 23`. Later Y11S2 builds and Y11S3
use the old `33 D8 3D 4F 23` again; the parser accepts both from Y11S2_1 on.

Calypso Casino (419965653950) appears in Y11S2 custom games.

## Y6S1 to Y11S1: containers, entity records and the timeline

The kill feed rows, deaths, health and loadouts are read from Y10S2 (9124272) on. Movement, view, posture, shots
and duels read from Y10S2 on too; what differs there:

- **No controller channel before Y10S4**, so no character slots. Each body's first full update names its player
  ([Players](players.md#bodies-before-y10s4)).
- **View (Y10S2, Y10S3):** no `A5F3B2A5` block. The view quaternion is sent twice in a row after the field mask
  (bits `0x2` and `0x4`).
- **Posture (Y10S2 to Y11S1):** the animation tables have other hashes and offsets (`olderSchemas` in `posture.go`).
  Where the killing hit sits in them is not known, so deaths have no `hitZone`.
- **Lists group (Y10S2):** its list headers have one more byte.
- Item use (`actions` of throws, deploys, drones) needs the Y11S3 or Y11S4 table.

Checked on 45 rounds of Y10S2 and Y10S3 and 14 of Y11S1: all ten tracks (one player had no body), the killer looks within
15° of the victim at 81 to 86 % of gun kills (Y11S1: 85 %), 1.8 hits per won duel as in Y11S4.

Parts of the format reach further back. What the parser reads per
generation, from the reference implementation's measurements and the nine public test replays in
`dissect/test/data` (Y8S1 and Y8S2 in V7 containers, Y9S1 in a V8 container):

| Builds | Container | Entity records | Timeline |
| --- | --- | --- | --- |
| Y6S1 (6185636) | V4, single stream | one stream per entity; not read | none |
| Y8S1 to Y8S3 | V7, single stream | u16 size field | none |
| Y8S4 to Y9S1 | V8, chunked | u16 size field | none |
| Y9S2 (8365666) | V8 | not measured (u16 or u32) | the Y9S2 layout: kills (tick only) and phases |
| Y10S3 (9319182), Y11S1 | V8 | u32 size field, as today | the Y11S1 layout |

- **V4 (Y6S1)**: the header is read from the container's properties. They end with `id` (no team scores), the
  label is the game version (`Unofficial_4.4.2`) and the `version` property holds the code. The frame time table
  stores (seconds, frame) pairs after a u64 count. Entities are one stream per entity (stream kind `97324344`)
  whose opening is the spawn record and whose entries are bare packets; nothing links them to players, so they
  are not exported. No Y6S1 replay was available; this is checked on synthetic files only.
- **V4 and V7** files hold stream tables instead of the prelude + blocks body. The parser reads them
  ([File layout](overview.md#single-stream-form)), so channels and the frame time table work on these files.
- **Entity records before Y10S3** have a u16 size field ([Entities](entities.md#before-y10s3)). With `-m`, the
  parser rewrites them into the modern layout and runs the modern decoders. All ten players of the nine
  test replays have a track and a view ([Bodies before Y10S4](players.md#bodies-before-y10s4)). Checked against the
  kill feed: 52 of 60 victims stop sending positions within 1.2 s of the kill, most within 0.03 s, and the killer
  looks within 15° of the victim in 36 of 60 kills. In 23 rounds of Y9S4 and Y10S1 (one match
  each) every player has a track too, 158 of 168 victims stop within 1.2 s of the kill, and the killer looks within 15° in
  78 of 150. Stance is not read there (every sample says standing), and tracks are
  not marked with the death. `entities`
  is left out because the spawn records have another layout (they read as assets 0 to 5). Pings, decals,
  damage, and in the Y9S1 round destruction hits and holes, come out of the modern decoders unchecked.
- **Timeline**: read from Y9S2 on ([Timeline](timeline.md#y9s2)); not checked on replays.
- A container that does not parse is reported on `Reader.ContainerErr` and in the log, and the replay reads as
  before ([File layout](overview.md#diagnostics)).

The header, kill feed and scoreboard of these builds read as before: the exports of the nine test replays are
unchanged apart from the added fields.

## Older versions

| Version | Change |
| --- | --- |
| Y9S4 (8673114) | `startingteamscore0/1` in the header; the round winner is the team whose score rose |
| Y9S3 (8506016) | player records carry a UI ID (`38 DF EE 88`, skip 13, `[u8][u64]`); operator swaps name the player by it after skipping 402 bytes |
| Y9S1Update3 (8211379) | legacy feed messages: skip 38 bytes after the marker |
| Y9S1 (8111697) | legacy feed messages: skip 9, `04`, skip 24; non-kill messages are no longer read |
| Y8S4 (7921866) | chunked compression (uncompressed header + zstd frames), per the parser's log label |
| Y8S3 to Y10S1 | match type 8 is `Standard`; from Y10S2, 9 is `Unranked` |
| Y8S2 (7601998) | player records are matched to header players by the 4-byte dissect ID |
| Y8S1 (7408213) | timer marker `1F 07 EF C9 04 [u32 seconds]`; before, `1E F1 11 AB` with a text timer |
| Y7S4 (7338571) | the operator in player records follows `40 F2 15 04`; before, `22 A9 26 0B E4` |
| Y7S2 (7040830) and earlier | dissect-ID marker `E6 F9 7D 86`; usernames matched by prefix |
| Y6S1 (6185636) | Dissect container V4; the header ends with `id` and the code is in `version` (see above) |
