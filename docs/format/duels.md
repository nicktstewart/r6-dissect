# Duels

A duel is one player against one enemy: the unit for aim and gunfight numbers. The replay has no line of sight,
so a duel starts at the first shot by either at the other, or the first hit or kill between them. It ends at a
kill between them, or after 2 s in which neither shot at or hit the other. When both kill each other at the same
tick, that is one duel. Y11S2+ with `-m` (it needs the [shots](weapons.md)).

Code: `dissect/duels.go`. JSON: `duels`.

## Shots, hits and kills

- **Shots** are the rounds fired by primaries and secondaries (`shots`), each with its own trace. A shot is at
  the enemy whose body passes closest to its line, if within 0.8 m plus 0.03 m per metre of distance (about
  1.7°) and 80 m. The body is three points: 0.3 m above the feet, the eye, and half way. A shot without a trace
  uses the view held at the shot. A shot is counted only while the enemy has a character update in the last
  0.5 s, since updates end at deaths. Updates that bring only a view count (a body that stands still sends no
  position), and so do their views. Bullets still in the air at someone who just died are not counted. A body lying
  down reaches further from its position, so 0.6 m more is allowed.
- **Hits** are the victim's `damage` events in `health`, except explosive ones. Each takes the enemy shot,
  0.5 s before to 0.15 s after it, whose line passes the victim, scored by the miss distance plus the time
  apart. When `health` names who did it (`by`), only their shots count, and a teammate's bullet is no hit. With no
  such shot, one up to 1 s before of the damage's own weapon class is taken. A hit is in the head when its `hitRegion` is `head`, or when it is the lethal hit of a kill-feed
  headshot.
- **Kills** come from the kill feed (team kills left out). The replay often has the shot or the damage behind a kill a
  tick or more after it: within 0.15 s they belong to the kill's duel.
- **Downs.** A fight is won at the down. The kill of a player on the ground by the enemy who downed them belongs to the
  duel of the down, however much later: a finishing shot, or bleeding out (rare: 1 of 109 downed players who died, after
  41.9 s). That enemy's shots at them on the ground are no fight.
- One shot can hit two players (pellets, or a bullet through someone): it then counts in both duels.

## Fields

`start`, `end`, `openedBy` (`shot`, `hit` or `kill`), `distance` (eye to eye at the start) and two `sides`.
Each side has:

| Field | Meaning |
| --- | --- |
| `username`, `operator` | |
| `weapon`, `weaponClass` | the weapon of the side's first shot in the duel |
| `result` | `won` (killed the enemy), `lost`, `traded` (one of them died to a third player during the duel, or both killed each other), `open` |
| `health`, `stance`, `ads`, `lean`, `speed` | at the start (`ads` and `lean` from the postures, Y11S3+) |
| `viewError`, `viewYaw`, `viewPitch` | the view's angle to the enemy's head at the start, and its signed heading and pitch parts |
| `preAim` | the view's angle to the enemy's head 0.5 s before the side's first shot |
| `shots`, `hits`, `headHits`, `damage` | rounds fired at the enemy, damaging hits, hits in the head, health taken |
| `headshot` | killed the enemy with a headshot (kill feed) |
| `firstShot`, `firstHit` | seconds from the start |
| `firstBullet`, `shotFirst`, `hitFirst` | the first shot hit; fired first; hit first |
| `others` | the side's other fights (duels with a hit or a kill) overlapping this one within 1 s |
| `alive` | the side's team alive at the start, the player included |

## Checks

(Before still players counted.) On 49 Y11S4 rounds of one player (no deathmatch) (2026-12-02 to 12-10) and 121 pro rounds (every 45th of
5,404):

| Check | Y11S4 | Pro |
| --- | --- | --- |
| duels per round | 18.8 | 25.1 |
| kills that are the `won` or `traded` side of a duel | 287 / 287 | 848 / 848 |
| non-explosive damage events matched to a shot | 766 / 843 (91 %) | 2,147 / 2,321 (93 %) |
| headshot kills flagged on the winning side | 156 / 156 | 419 / 419 |
| duels with no hit and no kill | 53 % | 61 % |

After still players counted, `by` was used and shots just after a kill were kept with it (2026-12-23), on Y11S4 rounds:

| Check | 24 rounds worked on | 40 other rounds |
| --- | --- | --- |
| kills with a gun that have a shot | 115 / 115 | 292 / 292 |
| gun damage by enemies with no shot found | 1 | 1, and 2 in a deathmatch |
| duels per round | 13.9 | 20.2 |

Damage by falls, fire, traps and blasts is no duel, whatever class the victim's table gives it: behind a shield it can
say a gun.

About half the duels have no hit: shots through walls and pre-fire at an enemy look like duels without line of
sight. Count only duels with a hit or a kill as fights.

**The recording player is timed like everyone else.** Shot ticks come from the weapons' cycle entries, not the
HUD ammo count. Damage minus shot time has the same median for the recording player and the others (−0.004 s
on both sets), and the spacing of shots in bursts is the same (0.073 s median).
