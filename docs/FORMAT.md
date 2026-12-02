# Replay format notes

These notes moved to a set of topic pages. Start at [docs/README.md](README.md).

Comments in `dissect/*.go` cite this file by section name. The table maps each old section to its new place.

| Old section in FORMAT.md | New page |
| --- | --- |
| File map | [format/overview.md](format/overview.md#body-channels-of-tick-blocks) |
| Entity records, State updates | [format/entities.md](format/entities.md) |
| Aim | [format/entities.md#aim](format/entities.md#aim) |
| Stance | [format/entities.md#stance](format/entities.md#stance) |
| Vaults | [format/entities.md#vaults](format/entities.md#vaults) |
| Objects and 3D from movement | [format/entities.md#map-shape-from-movement](format/entities.md#map-shape-from-movement) |
| Spawns | [format/entities.md#spawns](format/entities.md#spawns), assets in [format/objects.md#assets](format/objects.md#assets) |
| Ownership | [format/objects.md#ownership](format/objects.md#ownership) |
| Hatch reinforcements | [format/objects.md#hatch-reinforcements](format/objects.md#hatch-reinforcements) |
| Team roles | [format/players.md#team-roles](format/players.md#team-roles) |
| Player ↔ entity, Players without a track | [format/players.md#player-lists-which-entity-a-player-controls](format/players.md#player-lists-which-entity-a-player-controls) |
| Round clock, Timer | [format/clock.md](format/clock.md) |
| Plants that complete after 0:00 | [format/clock.md#plants-that-complete-after-000](format/clock.md#plants-that-complete-after-000) |
| Defuser | [format/defuser.md](format/defuser.md) |
| Deaths, kill feed and scoreboard; Deaths and the kill feed; Kill feed rows | [format/kill-feed.md](format/kill-feed.md) |
| Team status | [format/kill-feed.md#team-status](format/kill-feed.md#team-status) |
| Scoreboard, Scoreboard rows | [format/kill-feed.md#scoreboard-rows-y11s2](format/kill-feed.md#scoreboard-rows-y11s2) |
| Death tick | [format/kill-feed.md#death-tick](format/kill-feed.md#death-tick) |
| Loadouts and weapon names, Loadout records, Naming | [format/loadouts.md](format/loadouts.md) |
| Rappel | [format/rappel.md](format/rappel.md) |
| Health, Health, damage and downs | [format/health.md](format/health.md) |
| Events channel and destruction | [format/events-channel.md](format/events-channel.md) and [format/destruction.md](format/destruction.md) |
| Hole shapes, Hole shapes and classes | [format/destruction.md#holes-from-hits](format/destruction.md#holes-from-hits) |
| Destruction sources, What the replay records | [format/destruction.md#what-the-replay-records](format/destruction.md#what-the-replay-records) |
| Attribution of hits, Destruction per source | [format/destruction.md#attribution-of-hits](format/destruction.md#attribution-of-hits) |
| Studs | [format/destruction.md#studs](format/destruction.md#studs) |
| Surfaces | [format/destruction.md#surfaces](format/destruction.md#surfaces) |
| Charge openings | [format/destruction.md#charge-and-gadget-openings](format/destruction.md#charge-and-gadget-openings) |
| Geometric classes, Hole geometry | [format/destruction.md#geometric-classes](format/destruction.md#geometric-classes) |
| Melee, Target | [format/melee.md](format/melee.md) |
| Property channel | [format/property-channel.md](format/property-channel.md) |
| Operator bans | [format/bans.md](format/bans.md) |
| Pro replays and site names | [format/header.md#site](format/header.md#site) |
| Not yet decoded | [format/open-questions.md](format/open-questions.md) |
| Map calibration | [calibration.md](calibration.md) |
| Y11S4 notes in any section | [format/seasons.md](format/seasons.md) |
