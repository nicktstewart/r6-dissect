# File layout and parsing

This page covers the container: the file magic, the header, compression, the tick blocks that carry the
replay's channels, and the value encodings shared by the rest of the format. All integers are little-endian.
Offsets on the other pages are into the decompressed data unless a page says otherwise.

Code: `dissect/reader.go`, `dissect/header.go`, `dissect/container.go`, `dissect/movement.go` (`findTickBlocks`,
`tickBefore`).

## Two file forms

A `.rec` file starts with one of two 4-byte magics:

| First bytes | Form | Layout |
| --- | --- | --- |
| `64 69 73 73` (`diss`) | chunked | an uncompressed header, then a series of zstd frames |
| `28 B5 2F FD` | single stream | one zstd stream; the header is at the start of the decompressed data |

The chunked form is container version 8 (Y8S4 and later); every current replay is chunked. Single-stream files
are version 7 (Y8S1 to Y8S3) or 4 (Y6S1).

### Chunked form

```
"dissect" [version bytes] [header properties] [gap] [zstd frame] [gap?] [zstd frame] ...
```

1. The header is read from the raw file (see [Header](#header) below).
2. The rest of the file is scanned byte by byte for the zstd magic `28 B5 2F FD`. Each match starts a frame,
   which is decompressed on its own and appended to the output. Scanning resumes after the bytes the frame
   used.
3. A frame that decompresses some data and then fails with a magic mismatch still counts.

The bytes between frames are not decoded. The decompressed output of all frames is the replay body and holds no
header.

### Single-stream form

The file is a run of zstd frames followed by a frame table and an 8-byte trailer magic (V7
`6D 88 5F E5 B7 9C A3 21`, V4 `49 CC D5 76 F4 05 5A 22`); the parser decompresses the frames as one stream and
stops at the table. The decompressed data starts with the same `"dissect"` prefix ([Frame time
table](#frame-time-table)), followed by stream tables instead of the V8 prelude and blocks:

```
[u32 n] n × 20 bytes                                   auxiliary table
V7 only: [u32 n] n × 24 bytes, [u32 n] n × ([u32 size][u32 id][size bytes])   history
[u32 n] n × [u64 key][u32][u32 hash][u32 first][u32 last][u8 flag][u32 id]   registry: one row per stream
[u32 n] n × ([u32 size][u32 id][size bytes])           openings: [u64 len][len bytes], a stream's opening state
[u64 n] n × ([u32 block key][u32 id])
[u32 n] n × ([u32 size][u32 id][size bytes])           blocks:
    [u32 first tick][u32 last tick][u64 stream count], then per stream
    [u32 id][u32 hash][u64 key][u8 flag][u64 entry count], then entries [u32 tick][u64 len][len bytes]
```

A block holds one stream per channel and key, so a channel can have several streams in a block; the parser
reads each stream as a run of that channel. V4 has no history, and its entities are one stream per entity
(kind `97324344`) instead of an EntityChannel. The tables must read exactly to the end of the data. The layout
was found by Zaesho and nezumi0627 in [SorrowXXX/r6-rec-reverse](https://github.com/SorrowXXX/r6-rec-reverse)
(MIT, `rec/container.go`, PR #17 for V4); code: `dissect/container.go`. On the eight V7 test replays every file
reads, with 7 streams and 7 openings.

### Diagnostics

When a container does not parse (the prefix or frame time table of a known version, the stream tables of a V4 or
V7 file, or the channel framing of a V8 body), the parser sets `Reader.ContainerErr` and logs a warning, then
reads the replay as before: the header, kill feed and scoreboard by pattern, without channels or frame times.

## Frame time table

The uncompressed bytes the header reader treats as strings are a fixed structure (Dissect container versions 4,
7 and 8), which goes on past the header properties to a table of the exact time of every tick:

```
"dissect" 00 [u32 version 7 or 8]
[u64 n][label]                                   "UNKNOWN"
[u32 first frame][u32 last frame]
[u64 count] count × ([u64 n][key][u64 n][value])  the header properties
[u64 opaque]
[u32 count] count × ([u32 frame][f64 seconds])    the frame time table
[u32 count] count × 20 bytes                     an auxiliary table (empty in local rounds)
```

V4 (Y6S1) has no opaque value and stores `[u64 count] count × ([f64 seconds][u32 frame])`; its label is the game
version (`Unofficial_4.4.2`), and its properties end with `id` (the code is in `version`; there are no team
scores), so the header is read up to the property count.

- In chunked files the structure is the start of the raw file; in single-stream files the start of the
  decompressed data. The string reader's "length byte + seven zero bytes" is the low byte of each u64 length.
- Frames are the ticks of the channel entries. On local rounds the table has one row per tick from 0 to the last
  frame, starting at 0.0 s.
- The property count includes keys after `teamscore1`, where the string reader stops: Y11S3+ rounds end with
  `endtime`, Unix milliseconds (about when the round file was closed). Y11S2 rounds have no `endtime`.

The seconds are real time. During the action phase, seconds + the timer's seconds left stays constant: on 132
rounds with timeline events and feed rows to compare (Y11S2 to Y11S4), the spread was 9–143 ms (median 20 ms), and
it drifted 70 ms over the 450 s of a Team Deathmatch round. Two custom rounds differed by 1 s between a timeline
suicide and its feed row 4 ticks later; the difference is in the round clock's reading at the two ticks, not in the
table.

The parser keeps the table (`Reader.TickSeconds`), sets `endTime` in the header and adds `seconds` to kill feed rows,
deaths and [timeline](timeline.md) events. The existing `time` and `clock` values still come from the round timer.
The layout was found by Zaesho in an open pull request to
[SorrowXXX/r6-rec-reverse](https://github.com/SorrowXXX/r6-rec-reverse) (MIT, `rec/container.go`); code:
`dissect/frametime.go`.

## Header

### Magic and version bytes

```
64 69 73 73 65 63 74      "dissect"
[unknown bytes]           ends after the second run of seven 00 bytes
```

The bytes after the magic are a version scheme that has not been decoded. The parser skips them by counting
runs of zero bytes: it stops right after the second run of exactly seven `00` bytes.

### Properties

After that come string pairs, key then value:

```
[u8 length][00 00 00 00 00 00 00][length bytes]       one string
```

The seven zero bytes are a fixed separator; any other value is an error (`ErrInvalidStringSep`). Pairs repeat
until the key `teamscore1` has been read. Keys, value types and IDs are on [Header and match metadata](header.md).

Some keys repeat (`gmsetting`), and the player keys (`playerid`, `playername`, …) repeat once per player:
a player's block starts at `playerid` and ends at the next `playerid`, or at `playlistcategory` or `id`.

## Body: channels of tick blocks

The decompressed body is a set of channels. Each channel is a chain of tick blocks:

```
[u32 tick][u32 size][u32 0][size bytes]
```

Consecutive blocks of a chain are adjacent, sometimes with a 2-byte gap. Channels found in a typical ranked
round (73 MB decompressed):

| Channel | Blocks | Size | Contents | Page |
| --- | --- | --- | --- | --- |
| Team status | ~700 | 76 KB | each player's ID and an alive/dead status byte | [Kill feed](kill-feed.md#team-status) |
| Entities | ~6,400 | 63 MB | entity records: state updates, spawns, removals | [Entities](entities.md) |
| Events | ~3,200 | 1.5 MB | column-oriented events with entity IDs and positions; destruction hits | [Events channel](events-channel.md) |
| Properties | ~6,200 | 7.4 MB | column-oriented property state | [Property channel](property-channel.md) |
| Game events | ~6,200 | 0.8 MB | replicated objects: timer, kill feed, defuser, scoreboard, loadouts, health | several pages |
| Small channels | ~350 | 58 KB | not decoded | |

The events channel starts after the last entity state update (the last `60 73 85 FE` record).

### Channels

The body can also be read front to back, without the block heuristics below. This framing was found by
[SorrowXXX/r6-rec-reverse](https://github.com/SorrowXXX/r6-rec-reverse) (H-300); the multi-block form and the
64-bit fields are from its [PR #2](https://github.com/SorrowXXX/r6-rec-reverse/pull/2). Code:
`dissect/channels.go` (`r.channel(hash)`).

```
prelude: x blocks [u32 len][u32 0][len bytes]           (opening state of each channel)
block:   [u32 first tick][u32 last tick][u64 channel count], then that many channels
channel: [u32 hash][u64 key][u8 flag][u64 entry count], then the entries
entry:   [u32 tick][u64 len][len bytes]
```

Each channel is named by the CRC32 of `"<Name>Channel"`:

| Hash | Name | This page's term |
| --- | --- | --- |
| `E3C4A520` | EntityChannel | entities |
| `0BDD8FA9` | HUDChannel | game events |
| `35C4A4AC` | ControllerChannel | team status, player lists |
| `3D6AEEF5` | FXChannel | events |
| `D354FE63` | SoundChannel | properties |
| `832DE4EE` | TimelineChannel | small channels |
| `6F97875F` | DecalChannel | small channels |
| `C1C2B926` | MarkerChannel | small channels |
| `1C78F6E3` | WorldChannel | small channels |
| `67425EBE` | DeferredChannel | small channels |
| `F43A4E01` | CameraEffectChannel | small channels |

Most rounds have one block. A 10-minute Team Deathmatch round has several, so a channel appears once per block;
there the channel flag is 1, elsewhere 0. Empty channels are left out. Frames 140 of 141 local rounds (Y11S2 to
Y11S4); the exception is a 79 KB Y11S3 round, probably cut short. The Y9S1 test replay frames too. Single-stream
files have the same channels and entries in their [stream tables](#single-stream-form). Most decoders still find their records by
pattern; newer ones read a channel's entries.

### Ticks

- Ticks are not a fixed rate. Between round timer markers they usually advance about 215–255 per second, and
  the rate differs between rounds and between prep and action. Some rounds tick about 30 per second, and some
  tournament rounds 200–430. Convert ticks to time by interpolating the round timer (see
  [Round clock](clock.md)).
- Channels nest smaller blocks inside larger ones. For a record, the innermost block header before it gives
  the precise tick (`tickBefore`), not the outer chain block.

### Finding real block headers

Float data often looks like a block header (`00 80 3F 00` reads as tick 4,161,536). The parser accepts a header
only when all of these hold:

| Check | Rule |
| --- | --- |
| zero field | the third u32 is 0 |
| tick | non-zero, at most the round's last timer marker tick + 5 % + 2,000 (markers above twice their 90th percentile are themselves ignored) |
| size | non-zero, at most 4 MB, inside the file |
| chaining | another valid header follows right after the block, or 2 bytes after it |

A block larger than 64 KB ends its chain, and the parser scans inside it. Real blocks are under about 32 KB, so
a large block is usually a coincidental header that swallowed real ones. When several blocks hold an offset, the
innermost wins.

In some rounds the block holding the opening entity snapshot carries a wrong but plausible tick (for example
18,542 before blocks with ticks 256 and 10). Entity updates arrive in tick order, so a sample whose tick exceeds a
later sample's is dropped.

## Shared encodings

### Replicated objects in the game-events channel

Most decoded game state (kill feed rows, scoreboard rows, defuser interaction, loadouts, health) uses one
record family:

| Lead byte | Form | Meaning |
| --- | --- | --- |
| `23` | `23 [u64 object] [u32 hash][u8 n][n bytes]` | property values of an object; the first property follows the object directly |
| `22` | `22 [u32 hash][u8 n][n bytes]` | another property of the same object |
| `26` | `26 [u32 hash][u32 index][u8 n][n bytes]` | a list element |
| `1B` | `1B [u64 object] [u32 hash] [u64 reference]` | a reference from one object to another |
| `1A` | `1A [u32 hash] [u64 reference]` | a reference whose parent is the object of the record before |

Values are u8, u32, u64, f32 or strings of `n` bytes. Properties are sent when they change, so a record holds
only what changed and the last value holds.

Hashes are written in two ways in these docs. `C845D4EE` is the u32 value; `EE D4 45 C8` is the same value as it
appears in the file (little-endian). Both forms appear in the tables.

### Strings and sized integers

The marker-based readers that predate the object decoding share three primitives (`reader.go`):

| Read | Bytes |
| --- | --- |
| string | `[u8 length][length bytes]` |
| u32 | `[u8 size][u32]` (the size byte is skipped) |
| u64 | `[u8 size][u64]` |

### Coordinates and rotations

- Positions are f32 metres. World +x is east and world +y north (see [Map calibration](../calibration.md)).
  z is height and separates floors.
- Rotations are quaternions `x, y, z, w`. Characters and drones face along their local +Y axis.
- Entity IDs look like `0x00000000F0xxxxxx`. The parser treats a u64 as an entity ID when its high 32 bits are 0
  and its top byte of the low half is `F0`.

## How the parser reads a file

`dissect/reader.go` does not walk the body record by record. It works in two passes:

1. **Pattern listeners.** Each decoder registers a byte pattern with `Listen`. `Read` splits the body among 5
   workers, which find every occurrence of every pattern; the matches are sorted by offset and each listener
   runs with the read position right after its pattern. Listeners cover the player records, bans, operator
   swaps, site names, the timer markers, legacy kill feed messages, the legacy defuser timer and legacy
   scoreboard cells.
2. **Whole-buffer decoders.** After the listeners, decoders that need structure scan the whole buffer: deaths
   and scoreboard rows, loadouts, health, and (with movement enabled) tick blocks, entities, the events channel,
   destruction, rappels and melee.

`ReadPartial` stops the listener pass at the first third of the body, which is enough for the header and the
player list.

The pattern approach means a pattern can match by chance inside unrelated data. Each decoder validates what it
reads (expected size bytes, entity ID shapes, value ranges) and skips matches that fail.
