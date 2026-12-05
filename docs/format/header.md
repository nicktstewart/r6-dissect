# Header and match metadata

The header is a list of string key/value pairs (encoding on [File layout](overview.md#header)). Every value is
text; numbers are decimal strings.

Code: `dissect/header.go`, `dissect/version.go`, `dissect/site.go`, `dissect/operator_fallback.go`.

## Match keys

| Key | Value | Notes |
| --- | --- | --- |
| `version` | game version string | e.g. `Y11S3_Alpha04`, `Y11S4_Alpha05`; names the season |
| `code` | build number (integer) | the parser's version checks use this; see [Code versions](#code-versions) |
| `datetime` | `YYYY-MM-DD-hh-mm-ss` | recording time |
| `matchtype` | integer | [Match types](#match-types) |
| `worldid` | integer | [Map IDs](#map-ids) |
| `gamemodeid` | integer | [Game modes](#game-modes) |
| `recordingplayerid` | u64 | player ID of the recording client's player |
| `recordingprofileid` | text | Ubisoft profile ID of that player; absent in old versions |
| `additionaltags` | text | not interpreted |
| `roundspermatch`, `roundspermatchovertime` | integer | |
| `roundnumber`, `overtimeroundnumber` | integer | |
| `teamname0`, `teamname1` | text | |
| `teamscore0`, `teamscore1` | integer | scores at the end of this round; `teamscore1` is the last key read |
| `startingteamscore0`, `startingteamscore1` | integer | scores at the start of this round (Y9S4+) |
| `playlistcategory` | integer | optional |
| `id` | text | match ID, shared by every round of a match |
| `gmsetting` | integer, repeated | game mode settings, kept as a list; not interpreted |

The winner of a round (Y9S4+) is the team whose score rose: team 0 won when `startingteamscore0 <
teamscore0`. When neither score rose the recording ended before the result (the recording client dropped),
and no team is marked the winner.

### A match in several folders

A client that drops and reconnects saves the rest of the match in new `Match-<date>-<id>` folders, one per
reconnect. One local ranked match: rounds 1 to 4 in the first folder, round 5 and round 6 in a folder each,
started 17 and 21 minutes after the first. Every round's header has the same `id` and its own
`roundnumber`, and the round in progress at each drop ends early with unchanged scores.

Given a match folder, the CLI's match mode (`dissect/match_split.go`) also reads the round files of sibling
folders started up to 3 hours later whose first round has the same `id`, orders all rounds by
`roundnumber`, and gives a round without result the one implied by the next round's starting scores
(`resultInferred` in the round's JSON). `ReadHeader` reads a header without decompressing the body, so
checking siblings is cheap.

How it won (`winCondition`) is not in the header. The parser derives it: `DisabledDefuser` and `DefusedBomb` from
the [defuser](defuser.md); otherwise, from Y11S2 where deaths are exact, `KilledOpponents` when every player of the
losing team died and `Time` when the defenders won a Bomb round with attackers alive. It stays empty for Team
Deathmatch, objectives that are not decoded (Hostage, Secure Area captures) and rounds lost to an abandon. On 100
local Y11S4 rounds: 66 eliminations, 15 defuser explosions, 10 time-outs, 4 disables, 4 TDM or abandon left empty.

## Player keys

Each player's block starts with `playerid`:

| Key | Value | Notes |
| --- | --- | --- |
| `playerid` | u64 | the player ID used throughout the body (player lists, slot records) |
| `playername` | text | username; empty for some players (see [Unnamed players](kill-feed.md#unnamed-players)) |
| `team` | 0 or 1 | team index |
| `heroname` | integer | not used to name the operator |
| `alliance` | integer | 3 attack, 4 defense, 0 not recorded |
| `roleimage` | integer | operator icon ID; the kill feed's operator icon fields carry the same value |
| `rolename` | text | operator display name; Y11S2+ resolves the operator from it |
| `roleportrait` | integer | operator portrait ID; also used by [operator bans](bans.md) |

The header gives the operator a player ended prep with. The player records in the body can hold an older
operator (an attacker's pick before a prep swap), so the header's operator wins when both exist.

Some headers list only one team (one pro round listed only team 0). Players missing from the header are added
from the body's player records ([Players and teams](players.md)).

## Match types

| ID | Name in the parser | Seasons |
| --- | --- | --- |
| 1 | `QuickMatch` | |
| 2 | `Ranked` | through Y11S3 the one ranked playlist; from Y11S4, Ranked Flex |
| 3 | `CustomGameLocal` | |
| 4 | `CustomGameOnline` | |
| 7 | `UnrankedY11S4` | Y11S4 onward: Unranked |
| 8 | `Standard` | Y8S3 to Y10S1 |
| 9 | `Unranked` | Y10S2 to Y11S3 |
| 13 | `TeamDeathmatch` | Y11S4 onward: Team Deathmatch |
| 22 | `RankedSoloDuo` | Y11S4 onward: Ranked Solo/Duo |

The Y11S4 meanings come from local matches of 2026-12-02 and 2026-12-03 whose playlist the player confirmed: 2
(two flex matches), 22 (eleven solo/duo matches), 7 (one unranked Bomb match) and 13 (one Team Deathmatch).

## Game modes

| ID | Name |
| --- | --- |
| 327933806 | `Bomb` |
| 1983085217 | `SecureArea` |
| 2838806006 | `Hostage` |
| 32905809967 | `TeamDeathmatchMode` (Y11S4) |
| 400168582901 | `QuickMatchBomb` |
| 400321940654 | `QuickMatchSecureArea` (Y11S4) |

A Team Deathmatch round is one 10-minute round (about 200 MB decompressed, in several blocks). Either team picks
attackers and defenders alike, so the parser leaves team roles unset.

## Map IDs

A reworked map gets a new world ID; the parser names it with a season suffix. Current competitive maps are the
`Y10` and `Y11` IDs.

| ID | Name | Notes |
| --- | --- | --- |
| 837214085 | `ClubHouse` | |
| 1378191338 | `KafeDostoyevsky` | |
| 1460220617 | `Kanal` | older Kanal |
| 1767965020 | `Yacht` | |
| 2609218856 | `PresidentialPlane` | |
| 2609221242 | `ConsulateY7` | |
| 2697268122 | `BartlettU` | |
| 42090092951 | `Coastline` | |
| 53627213396 | `Tower` | |
| 88107330328 | `Villa` | |
| 126196841359 | `Fortress` | |
| 127951053400 | `HerefordBase` | |
| 199824623654 | `ThemePark` | |
| 231702797556 | `Oregon` | older Oregon |
| 237873412352 | `House` | |
| 259816839773 | `Chalet` | |
| 270063334510 | `StadiumBravo` | |
| 276279025182 | `Skyscraper` | |
| 305979357167 | `Border` | |
| 329867321446 | `Favela` | |
| 355496559878 | `Bank` | |
| 362605108559 | `Outback` | older Outback |
| 365284490964 | `EmeraldPlains` | |
| 378595635123 | `NighthavenLabs` | |
| 379218689149 | `Consulate` | |
| 388073319671 | `Lair` | |
| 398899676157 | `FortressY10` | |
| 405306299908 | `Stadium2020` | |
| 407193663917 | `ClubHouseY10` | |
| 407558616688 | `ChaletY10` | |
| 407987100456 | `BorderY10` | |
| 409325881472 | `VillaY10` | |
| 413779563590 | `BankY10` | |
| 413845419788 | `KafeDostoyevskyY10` | |
| 417890697769 | `LairY10` | |
| 418119057546 | `NighthavenLabsY10` | |
| 418126004176 | `ConsulateY10` | |
| 419965653950 | `CalypsoCasino` | Y11S2 |
| 434715462383 | `OregonY11` | in ranked since at least Y11S2, and in Y11S4 |
| 436375283234 | `CoastlineY10` | |
| 441408792952 | `KanalY11` | seen in a Y11S4 custom game |
| 441825219764 | `OutbackY11` | seen in a Y11S4 custom game and an unranked match |
| 441842102525 | `EmeraldPlainsY11` | seen in a Y11S4 Team Deathmatch; named by r6-rec-reverse#2 |

These world IDs come from the catalog in [SorrowXXX/r6-rec-reverse#2](https://github.com/SorrowXXX/r6-rec-reverse/pull/2)
(`format/catalogs.go`) and have not been seen in a replay checked here. The names are theirs; the season suffix
follows where the ID falls among the IDs seen in replays.

| ID | Name |
| --- | --- |
| 376550097074 | `CloseQuarter` |
| 423767322185 | `SkyscraperY10` |
| 430788891316 | `ThemeParkY11` |
| 439976373310 | `PresidentialPlaneY11` |
| 446546313105 | `HouseY11` |
| 446929267545 | `ShootingRange` |
| 447442858240 | `StadiumBravoY11` |
| 447445273533 | `StadiumAlpha` |
| 453996545976 | `FavelaY11` |
| 454245490351 | `TowerY11` |
| 454336658645 | `YachtY11` |

An ID without a name prints as `Map(<id>)`.

## Code versions

`code` is compared against these constants (`dissect/version.go`). A check like "Y11S2+" means `code >=
9718747`.

| Constant | Code | Constant | Code |
| --- | --- | --- | --- |
| `Y7S1` | 6884476 | `Y10S2_1` | 9034019 |
| `Y7S2` | 7040830 | `Y10S2_1_1` | 9058361 |
| `Y7S4` | 7338571 | `Y10S2_2` | 9077538 |
| `Y8S1` | 7408213 | `Y10S2_3` | 9098584 |
| `Y8S2` | 7601998 | `Y10S2_4` | 9124272 |
| `Y8S3` | 7762708 | `Y10S2_5` | 9158643 |
| `Y8S4` | 7921866 | `Y10S3` | 9199003 |
| `Y9S1` | 8111697 | `Y10S3_1` | 9211553 |
| `Y9S1Update3` | 8211379 | `Y10S4` | 9394857 |
| `Y9S2` | 8303162 | `Y11S1` | 9540659 |
| `Y9S3` | 8506016 | `Y11S2` | 9718747 |
| `Y9S4` | 8673114 | `Y11S2_1` | 9734089 |
| `Y10S1` | 8825661 | `Y11S4` | 10050079 |
| `Y10S1_1` | 8863180 | | |
| `Y10S1_2` | 8882422 | | |
| `Y10S1_3` | 8908078 | | |

There is no Y11S3 constant: Y11S3 builds read like Y11S2. The last Y11S3 build seen is 10048442; 10050079
(`Y11S4_Alpha05`) is the first Y11S4 build seen. What changes at each version is on
[Season changes](seasons.md).

## Site

The defenders' site is not a header key. It is read from the body (`dissect/site.go`):

```
AF 98 99 CA [u8 n][site name] [150 bytes] [5 bytes]
```

- A name containing `<br/>` is a site, written `floor<br/>room` (for example `2F<br/>Bedroom`). The parser
  replaces the first `<br/>` with `, `.
- Several site names appear. The current one is followed, 150 bytes after the name, by `FC C6 A8 60 01`;
  the first site name is kept when no such pattern is found.
- The name is in the recording client's language (Chinese in Chinese-league rounds). No numeric site ID was
  found: the bytes after the name are the same for every site.

The same `AF 98 99 CA` pattern carries attackers' spawn names inside player records ([Players](players.md)).
