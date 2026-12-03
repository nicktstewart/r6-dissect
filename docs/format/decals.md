# Decals

The marks the game paints on surfaces (bullet holes, blood) are in `DecalChannel` (CRC32 hash `6F97875F`), read
through the body's channel framing (`dissect/channels.go`).

Code: `dissect/decals.go`. JSON: `decals` (with `--movement`).

The framing and the surface, type and position fields come from the open pull request
[SorrowXXX/r6-rec-reverse#2](https://github.com/SorrowXXX/r6-rec-reverse/pull/2) (MIT, `format/channels.go`,
`DecodeDecalChannel`). This parser reimplements them; the normal and what the types mean were worked out here.

## Entry layout

```
[u32 n][n × 82-byte decal]  then optionally  [u32 m][m zone records]
```

Zone records are 29 bytes (tag byte 1) or 13 bytes (tag 0); the reference reads a position at +13 of the long ones
("freeze zones"). They are not exported. The entry must frame exactly.

| Offset | Field |
| --- | --- |
| +0 | u64 object the decal is painted on: a static map object (IDs above 32 bits) or an entity (characters, gadgets, drones, barricades) |
| +8 | u32, a hash that differs between decals of one type |
| +12 | u32 type |
| +16 | f32 × 4: 1, 1, 1, 1 for bullet holes; other values for other types (sizes, not decoded) |
| +32 | f32 x, y, z |
| +44 | f32 normal x, y, z |
| +56 | 26 bytes, not decoded (bullet holes end with 1, 1, 0.05 and two bytes) |

Entries mostly carry new decals; about 1–2 % of records are sent again unchanged and are listed once.

## Types

Each type was compared with the parser's own events in the same round:

| Type | Exported `type` | Evidence |
| --- | --- | --- |
| 2 | `bullet` | lies within 0.3 m of a [destruction hit](destruction.md) 60 ticks around (most at 0 m); its normal is the hit's normal exactly (dot product 1.00 on 4,334 matched holes) |
| 3 | `blood` | comes within 0.5 s of a player losing health ([health](health.md)), mostly within 4 m of that player |
| 6 | `bloodTrail` | within 1 m of a downed player while they are down (median 0.12 m) |
| 88, 92, 93, 104 | (empty) | not near hits, damage or downs; 92 (`5C`) and 93 (`5D`) repeat at a few fixed spots of a map |

No type follows blasts (1 % within 3 m of one), so explosions leave no decal in this channel.

`surface` is wall, floor or ceiling from the normal (like the destruction hits, `surfaceOfNormal`). `player` is set
when the object is a player's character (bullet holes on players, about 6 % of bullet holes).

## Validation

| Check | Y11S4 (100 rounds) | Y11S3 (26) | Y11S2 (15) |
| --- | --- | --- | --- |
| decals | 54,787 | 16,728 | 10,117 |
| bullet hole within 0.3 m of a destruction hit | 80.1 % of 50,213 | 87.2 % of 15,506 | 83.9 % of 9,184 |
| blood: damage within 0.5 s | 84.2 % of 2,803 | 92.5 % of 612 | 96.4 % of 362 |
| blood: the damaged player within 4 m | 61.0 % | 72.7 % | 74.3 % |
| blood trail within 1 m of a downed player | 91.6 % of 1,119 | 94.7 % of 449 | 97.7 % of 265 |

All decal positions read as finite world coordinates. Why a fifth of the Y11S4 bullet holes have no hit within
0.3 m is open.

## Not decoded

- The four f32 at +16 and the 26 bytes at +56 (blood sizes and orientation).
- Types 88, 92, 93 and 104, and the zone records.
