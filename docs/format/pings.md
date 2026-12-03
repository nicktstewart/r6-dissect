# Pings

Tactical pings are in their own channel, `MarkerChannel` (CRC32 hash `C1C2B926`), read through the body's channel
framing (`dissect/channels.go`). Each entry is written at its tick, in the same tick units as the tick blocks.

Code: `dissect/pings.go`. JSON: `pings` (with `--movement`).

The framing and the field positions come from the open pull request
[SorrowXXX/r6-rec-reverse#2](https://github.com/SorrowXXX/r6-rec-reverse/pull/2) (MIT, `format/channels.go`,
`DecodeMarkerChannel`). This parser reimplements them; what the owner and kind fields mean was worked out here.

## Entry layout

```
[u16 n][n × ping][u16 m][m × 42 bytes]
```

A ping is 55 bytes, or 112 bytes with the same fields 48 bytes in; the entry must frame exactly with one of the two
sizes. Only the 55-byte form was seen in the local rounds.

| Offset | Field |
| --- | --- |
| +0 | f32 x, y, z, then f32 1 |
| +16 | u64 owner |
| +32 | u32 flag |
| +36 | u32 channel (3, 4 or 5; not tied to a team) |
| +48 | u32 kind |
| +52 | u8 cleared |

The second list (`m` records of 42 bytes) is rare: `[u32 op][u32 index][u32][u64 entity][u16][f32 x, y, z][u32][u32]`,
with ops 1 to 3 on an indexed list of drones and gadgets (one Nomad Airjab list seen). It is not exported.

## Kinds and owners

| Kind | Exported `kind` | Owner field | Meaning |
| --- | --- | --- | --- |
| 3 | `yellow` | the pinging player's u64 ID (`player`) | a ping on a spot |
| 1 | `smart` | the pinging player's ID | a ping on an object or player: a median 0.22 m from the nearest gadget, drone or player, against 1.7 m for kind 3 |
| 2 | (empty) | the pinging player's ID | rare (44 in 141 rounds), a median 0.8 m from an object; not identified |
| 6 | `spotted` | the spotted player's **character entity** (`target`) | an enemy marked as spotted: the marker sits on that character, a median 0.02 m from its position |

The reference names kind 6 "red", 1 "smart" and the rest "yellow". The owner of kind 6 is not the player who
pinged: it is the character the marker is attached to, which is why the owner looks like a non-player ID when only
player IDs are matched (about half of all records). Skopos's spotted markers name one of her shells.

Kind 1–3 records always carry a player ID, also when the player pings from a drone or camera or while dead: about
half are more than 20° off the pinger's own view.

A spotted marker is removed with a record of kind 6, `cleared` 1, position (0, 0, 0) and usually channel 5. This
happens at the target's death: in Y11S4, 80 % within 0.04 s of the death tick, median 0. Players with many clears
are in modes with respawns. Who spotted the target is not in the record.

## Validation

On the local rounds (100 Y11S4, 26 Y11S3, 15 Y11S2; one Y11S3 round does not frame):

| Check | Y11S4 | Y11S3 | Y11S2 |
| --- | --- | --- | --- |
| pings | 2,836 | 942 | 648 |
| owner resolved to a player | 99.4 % | 100 % | 100 % |
| kind 1–3 named by a player ID | 100 % of 1,421 | 100 % of 528 | 100 % of 431 |
| spotted marker within 0.5 m of the target's track | 99.4 % of 616 | 99.1 % of 221 | 97.3 % of 112 |
| spotted marker cleared within 1 s after the target's death | 79.7 % of 782 | 90.2 % of 193 | 99.0 % of 105 |

## Not decoded

- The flag (0 for player pings; 1 or 2 for spotted markers) and the channel field.
- Kind 2, and who spotted a spotted target.
- The 42-byte second list.
