# Operator bans

Each round file carries the list of banned operators. Entries use the same object layout as a player's operator
entry, plus a group property that player entries lack. The file does not say which team banned an operator.

Code: `dissect/bans.go`, `dissect/operator_portrait.go`.

## Entry layout

```
22 B3 6F 6A 4A 01 [u8 role]            role: 0 = defender operator, 1 = attacker operator
22 21 13 A4 79 08 [u64 role portrait]
...
DA 69 14 D5 08 [u64 role image]        within 160 bytes after the portrait
23 [obj] 18 FF CA 5E 04 [u32] 22 2E 61 A2 A9 04 [u32 group]    group within 48 bytes after the role image
```

| Property | Value |
| --- | --- |
| `4A6A6FB3` | role byte |
| `79A41321` | role portrait ID (the header's `roleportrait`) |
| `D51469DA` | role image ID (the header's `roleimage`) |
| `A9A2612E` | group; only ban entries have it |

- Player entries and attacker swaps have the same first fields but no group property after the role image. That is
  what tells a ban apart.
- The ban list appears right after the player records and again near the end of the file. The parser uses the
  first list: entries no more than 4 KB apart, each portrait once.
- Portrait IDs resolve to operators through the `operatorByPortrait` table, then the role image, then a player of
  the round with the same IDs (for IDs that changed with a rework). An operator nobody plays in the round is only
  known from the table.

## Banning team

`teamIndex` is set by rule: the team on the other side of the banned operator's role in that round (attackers ban
defenders, defenders ban attackers). This matches Ubisoft's ban rule. Across a match, a ban keeps the banning team
of the round it first appeared in, and carries over only between rounds with the same team roles.

## How the list behaves

From 499 pro games:

- 4 bans in a half's first three rounds, 6 from its fourth round: 2 per team before round 1 and 1 per team before
  round 4, the same before rounds 7 and 10.
- At the side swap the list is replaced by the second half's bans.
- Overtime adds no bans: each overtime round carries the 6-ban set of the regulation half with the same attacker.
- In an original recording each team's bans form one block (team 0 first), and its phase-2 ban is the third of its
  block. A rehosted game's new folder keeps the set but reorders the list.
- Rounds without bans are rare (2 of 5,404).

Y11S4 ranked (flex and solo/duo) and unranked matches ban differently from pro play: one ban per team before each
of a half's first three rounds, so the list holds 2, 4 and 6 entries in rounds 1 to 3, starts again at 2 after the
side swap, and stays at 6 in overtime. Seen in all 14 such matches recorded locally (2026-12-02 and 12-03). Quick
Match and Team Deathmatch have no bans.

Validated against Ubisoft's official match data on 465 games: all 5,280 official bans found with the same banning
team, none extra, and 5,276 first listed in the round Ubisoft gives.
