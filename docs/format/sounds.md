# Sounds

The game's audio objects are replicated in `SoundChannel` (CRC32 hash `D354FE63`), read through the body's channel
framing (`dissect/channels.go`). Each entry is written at its tick. This is the channel the
[Property channel](property-channel.md) page describes from its byte layout alone.

Code: `dissect/sounds.go`. JSON: `sounds` (with `--movement`).

The framing, the field positions, the category names and the switch names come from
[SorrowXXX/r6-rec-reverse](https://github.com/SorrowXXX/r6-rec-reverse) (MIT, `format/channels.go`
`DecodeSoundChannel` and `DecodeSoundChannelVersioned`, `format/catalogs.go` `SoundCategories`, `data/hashes.csv`;
its hypotheses H-307, H-330, H-331, H-336, H-408 and H-504, pull requests #2 and #5). This parser reimplements them
and checks them against its own player tracks and ammo counts.

## Entry layout

```
[u16 mask]
for each set bit, in increasing order: [u16 n][n records]
```

| Bit | Record | Contents |
| --- | --- | --- |
| `0x01` | prefix + slots | start of a sound (below) |
| `0x02` | 24 | `[u64 emitter][f32 x, y, z][u32]`: the emitter's position |
| `0x04` | 24 | `[u64 emitter][4 × f32]`: the emitter's forward vector |
| `0x08` | 16 | `[u64 emitter][u32 switch group][u32 switch value]`: a Wwise switch |
| `0x10` | 16 | `[u64 emitter][u32 parameter][f32]`: a Wwise parameter (RTPC) |
| `0x20` | 11 (8 before Y9S4) | not decoded |
| `0x40` | 8 (4 before Y9S4) | not decoded |
| `0x80` | 12 | `[u64 emitter][u16 a][u16 seq]`: end of a sound |

The emitter is an entity: a character, a carried item, a gadget, or a sound object of the map. An entry must frame
exactly; the parser tries the layout of the code version first, then the other two.

### Start of a sound

From Y9S4 the start is a 56-byte prefix and two extension slots:

| Offset | Field |
| --- | --- |
| +0 | u64 emitter |
| +12 | u64 sound id (an asset id; entity references `F0xxxxxx` and values above 2^41 are not ids) |
| +28 | u8 0 and 7 bytes of uninitialized memory (not a position) |
| +36 | u16 a |
| +38 | u16 seq |
| +40 | u64 carrier (often the character that carries the emitter) |
| +48 | u32 category |

Each slot is `[u8 k]` (0 or 1), then if `k` is 1 `[u8 tag]`, then 38 bytes unless the tag is `FF`. The 38 bytes
start with the Wwise event ID (slot 0 third person, slot 1 first person), with f32 max distance squared at +8 and
the authored duration in seconds at +16. About 2 % of sounds carry a slot.

Before Y9S4 the prefix is 53 bytes (Y8S2 to Y9S3) or 37 bytes with one slot and the category at +32 (before Y8S2).
These two layouts are ported but not checked on replays here, and the parser pairs ends with starts only in the
Y9S4+ layout.

An end closes the open start with the same emitter, `a` and `seq`. A start whose end is not in the recording keeps
`end` null.

## Categories

| Code | `category` | Share (Y11S4) |
| --- | --- | --- |
| 4 | `actor` | 65.1 %: footsteps and body noise of characters |
| 10 | `world_impact` | 23.7 % |
| 0 | `entity_emitter` | 8.1 % |
| 1 | `weapon` | 2.0 % |
| 11 | `hit_feedback` | 0.6 % |
| 9 | `gadget_ambient` | 0.4 % |
| 12 | `actor_voice` | 0.1 % |
| 14 | `runtime_spatial` | < 0.1 % |
| 3 | `object_misc` | < 0.1 % |

The names are the reference's. An unknown code is written in decimal.

## Switches

Wwise names switch groups and values by the 32-bit FNV-1 hash of the lowercase name; the parser builds its table
from the names, so each name is checked by its hash. The last value of a group set on an emitter applies to the
emitter's later sounds:

| Group | Hash | Exported as |
| --- | --- | --- |
| `sw_physic_mat` | `1C73C779` | `material`: the surface (`concrete`, `hardwoodfloor`, `carpet`, …, 45 values) |
| `sw_f_nav_weapontype` | `C856C2C9` | first word of `weapon` on weapon sounds: `mg`, `smg`, `handgun`, `shotgun`, `lmg` |
| `sw_w_caliber` | `AB5DF464` | second word of `weapon`: `light`, `med`, `heavy`, `12gauge`, `noshell` |

## JSON

A round holds about 14,000 sounds, so each sound is one array instead of an object:

```
[tick, end, category, id, player, x, y, z, material, weapon, event]
[730, 841, "actor", "61AC2AD20F", "Alpha", -23.73, -32.94, 4.63, "metalhard", "", ""]
```

- `end` is null when the end is not in the recording.
- `id` (sound id) and `event` (Wwise event) are hex; `""` when absent. Neither has names: the reference has no
  catalog of sound ids, and its Wwise event names come from game files it does not publish.
- `player` is the player whose character, carried item or gadget is the emitter or the carrier; `""` otherwise.
- `x`, `y`, `z` are the emitter's last position, rounded to 1 cm; null when it has none.

This adds about 1.1 MB to a 5.5 MB `--movement` export (objects with named fields would add about 3.2 MB).

## Validation

On 167 local Y11S4 rounds (2,317,543 sounds; three Team Deathmatch rounds record almost no sounds):

| Check | Result |
| --- | --- |
| non-empty entries that frame exactly | 837,668 / 837,668 |
| sounds with a category name | 100 % |
| with an end | 99.8 % |
| with a position | 99.9 % |
| with a player | 75.8 % |
| with a material | 91.0 % |
| actor sounds within 1 m (x, y) of their player's track | 99.7 %, median 0.30 m, 0.86 m above the track |
| weapon sounds within 1 m (x, y) of their player's track | 99.7 %, median 0.24 m, 1.14 m above |
| other players' tracks at the same tick | median 19 m |
| weapon sounds starting 0 to 2 ticks before their player's ammo count drops | 47 % (3 % 300 ticks later) |
| first ammo drop of a burst (none for 0.5 s before) with a weapon sound of that player within 3 ticks | 52 % (2 % at the control offset) |

One weapon sound covers a burst, not each shot: its end comes a median 347 ticks after its start. About half of the
bursts have no weapon sound of the shooter at all; which sounds the recording keeps is not understood (possibly
only those audible where the recording was made). 215 Y11S2 and Y11S3 rounds decode too (3.7 million sounds, all
but Team Deathmatch rounds and rounds without player tracks).

Each footstep is three starts on the same tick with consecutive sound ids (`61AC2AD309`, `…0D`, `…0F`).

## Not decoded

- Names of sound ids and Wwise events.
- Bits `0x20` and `0x40`, the forward vectors and the RTPC values (the reference names `gp_f_mobility`,
  `gp_f_characterspeed` and a few more).
- Why some weapon bursts have no sound.
