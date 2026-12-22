# Not yet decoded

What is known to exist in the replay but is not decoded, and the questions still open. Each item links to the page
with the context.

## Container

- The 20-byte rows of the auxiliary table after the frame time table, and the `u64` before the table
  ([Frame time table](overview.md#frame-time-table)).
- In the [timeline](timeline.md): the seat's `image` and `side`, the `source` fields, defuser action 7, and why
  disables have no event.
- Team Deathmatch (respawns): a player who leaves during the round and the player who takes their place share one
  scoreboard row and one health component, both under the leaver's name ([Kill feed](kill-feed.md#team-deathmatch)).
  State 5 of the health component, seen only while waiting to respawn, is not named
  ([Health](health.md#respawns-team-deathmatch)). The other checks that use a player's death (who could have shot,
  melee and rappel spans) take their last death in Team Deathmatch, not the life at the tick.

- The version bytes between the `"dissect"` magic and the header properties ([File layout](overview.md#magic-and-version-bytes)).
- The bytes between zstd frames in chunked files.
- The small channels (about 350 blocks, 58 KB per round).

## Header and players

- `heroname`, `additionaltags` and the `gmsetting` values.
- Whether the 8-byte field in player-list entries (mask `0x10`) holds the view angles through Y11S3 as mask `0x04`
  does in Y11S4 ([Actions](actions.md#which-camera-or-drone)), and mask bit `0x20`
  ([Players](players.md#player-lists-which-entity-a-player-controls)).
- The heading of a camera gadget lying on a floor ([Actions](actions.md#which-camera-or-drone)).
- Whether the scoreboard's player object and the defuser's slot object are the same object (both carry
  `CA8DC027`).
- A numeric site ID; only the localized site name is known ([Header](header.md#site)).

## Entities

- The leading `u16` of each entity record.
- The non-`0x80` update layouts beyond their interaction target (`0x0330`, `0x0530`, `0x0638`, …)
  ([Entities](entities.md#interaction-layouts)).
- Camera block mask bits `0x40`, `0x80`, `0x100000` and others ([Entities](entities.md#aim)).
- Which sign of the [posture](entities.md#posture) lean value is left; the animation table's other variables,
  and its schema in Y11S2 replays.
- The rope's `0x0440` and `0x04C0` layouts ([Rappel](rappel.md#rope-updates)).

## Side channels

- [Pings](pings.md): the flag and channel fields, kind 2, who spotted a spotted enemy, and the 42-byte second list.
- [Decals](decals.md): types 88, 92, 93 and 104, the sizes at +16 and the last 26 bytes, the zone records, and why a
  fifth of the Y11S4 bullet holes match no destruction hit.
- [Reloads](loadouts.md#reloads): the HUD channel's other view models, and the loaded-round rises outside reloads.

## Game-events channel

- The channel field by field, beyond the objects documented here.
- The kill feed's display fields and the team status flags ([Kill feed](kill-feed.md)).
- The scoreboard's `F4F41083` (always 0 in pro rounds).
- The item property `0CEF97B2` (skin or attachment) ([Loadouts](loadouts.md#not-decoded)).

## Health and damage

- The deduced [causes](health.md#causes) are rules, not records; 7 % of non-lethal damage has no `by`.

- The source of non-lethal hits: no property or event names the attacker ([Health](health.md#who-dealt-the-damage)).
- ~~The downer of downs that end in a revive~~: the [timeline channel](timeline.md) names it.
- Health reports a downed state for 2–9 ticks right before some deaths that the timeline records as plain kills;
  the parser still lists them as downs ([Timeline](timeline.md#validation)).
- `7BCFAD80` before Y11S2.

## Destruction

- Exact hole shapes: the replay has no hole geometry; holes are reconstructed from hits ([Destruction](destruction.md)).
- The size of gadget openings: blasts give where, when and what. The current classes are rules, not measurements.
- Blast classes for Ram's BU-GI and Maverick's torch (they have damage records but no blast), and any destructive
  event for Gonne-6, Brava's Kludge and Deimos's gadget.
- Whether low Hard Breach openings are bigger than "crouch-walkable": players often cross them standing.
- Shotgun holes made before a wall was reinforced are not marked closed.
- A single round cannot tell a natural window or doorway from a hole next to it; other rounds of the same map can.

## Melee

- The shield bash (Montagne, Blitz, Clash) is not in the animation graph ([Melee](melee.md#not-decoded)).
- Knife damage with no graph change at all.
- What a swing opens.

## Property channel

- `0x01` entries with sub-lists, and the second ID space (`0x01EB4E8Cxxxx`) ([Property channel](property-channel.md)).
- What the channel's positions and vectors belong to.

## Y11S4

- Pro rounds of Y11S4 have not been checked. The Y11S4 notes come from local matches recorded on the first day of
  the season.
- Whether other records changed layout with the season: so far the player-list mask, the slot record and the
  stance offset are known to have changed ([Season changes](seasons.md)).
- The Healing Patch asset is from one round.
