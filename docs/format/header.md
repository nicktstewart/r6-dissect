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
teamscore0`.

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
| 8 | `Standard` | Y8S3 to Y10S1 |
| 9 | `Unranked` | Y10S2 onward |
| 22 | `RankedSoloDuo` | Y11S4 onward: Ranked Solo/Duo |

The Y11S4 meanings of 2 and 22 come from one flex match and one solo/duo match recorded on 2026-12-02.

## Game modes

| ID | Name |
| --- | --- |
| 327933806 | `Bomb` |
| 1983085217 | `SecureArea` |
| 2838806006 | `Hostage` |
| 400168582901 | `QuickMatchBomb` |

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
| 441825219764 | `OutbackY11` | seen in a Y11S4 custom game |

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
