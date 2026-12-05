# Loadouts and weapon names

Each player's inventory is a tree of replicated objects in the game-events channel: player object → inventory
→ five slots → item, with ammo hanging off each slot. The item type is the same u64 hash the kill feed's weapon
field (`65DD6CF8`) carries. Y11S2+.

Code: `dissect/loadout.go`, `dissect/weapons_generated.go`, `dissect/weapons_manual.go`, `dissect/reloads.go`.

## Loadout records

```
1B [u64 player object] E8 D1 E5 39 [u64 inventory] [u32]
1B [u64 inventory] [u32 slot][u64 slot object] [u32]        or, right after a 1B [inventory] record,
1A [u32 slot][u64 slot object] [u32]                          (the parent is the record before; defenders)
23 [u64 slot object] 3B D7 3F C1 01 xx 1A D1 9C 57 16 [u64 holder] [u32]
1B [u64 holder] A5 7A AA 29 [u64 item] [u32]
23 [u64 item] 0E 9E BE 88 08 [u64 item hash] 22 B2 97 EF 0C 08 [u64]
```

The player object is the scoreboard's (`27 C0 8D CA` … `22 07 94 9B DC [name]`, see
[Scoreboard rows](kill-feed.md#scoreboard-rows-y11s2)).

| Slot hash | Slot |
| --- | --- |
| `BCACE5ED` | drone (attackers: `3A06A685ED` for every attacker; defenders' slot object is 0) |
| `2BA12793` | primary (shield operators: the shield, the same item as the gadget slot) |
| `83409903` | secondary (Blackbeard: his rifle; his primary is the shield) |
| `C7A0D64C` | unique gadget (Sentry and Striker: their second general gadget) |
| `F7B590D8` | general gadget |

Inventories are sent near the start of the file and again when a player changes operator or loadout. Attackers'
first inventory is often a default kit replaced later, so **the last record of each slot wins**.

On 2,400 pro rounds every player has a loadout, and the kill's weapon is one of the killer's items for 99.55 % of
kills. The rest are melee, Goyo's Volcán Canister set off by someone else, the gas pipe and Azami's kunai.

## Ammo

```
1B [u64 slot object] A5 7A AA 29 [u64] 5F 85 CC 85        (or the 1A form after 23 [slot object] 3B D7 3F C1 01 xx)
1A 1E D1 7F D6 [u64 ammo]
23 [u64 ammo] 77 CA 96 DE 04 [u32 loaded] (22 [hash] 04 [u32])*
```

| Hash | Value |
| --- | --- |
| `DE96CA77` | loaded rounds |
| `3E6D5B6D` | reserve |
| `0A44F556` | magazine size |
| `AA4BBC34` | magazines |
| `29C80A40` | total |

- Loaded is magazine + 1 for closed-bolt guns (a round chambered) and equals the magazine for shotguns and LMGs.
- Later `DE96CA77` updates count shots: one round per 2–3 ticks for automatic guns, 4 or more for
  semi-automatic DMRs and pump shotguns. Gadgets with a count drop the same way when used.
- Balance changes show in the ammo. With Y11S3 the SMG-12 went from 32 rounds (August 2026 rounds) to 22 (from
  September), and the CSRX 300's reserve went from 30 to 45.

## Reloads

Code: `dissect/hud.go`, `dissect/reloads.go`. JSON: `reloads` (with `--movement`).

The HUD channel (`HUDChannel`, CRC32 hash `0BDD8FA9`, read through `dissect/channels.go`) replicates the HUD's view
models with the same operations as the game-events objects:

```
[u8 k] k × ([u32 len] lots)
lot: 18 [u64 root][u32 class][u32 n] n ops,  or  19 [u64 receiver][u64 root][u32 class][u32 n] n ops
op:  22 [u32 hash][u8 len][value] | 23 [u64 object][u32 hash][u8 len][value] | 26 [u32 hash][u32 index][u8 len][value]
     1A [u32 hash][u64 ref][u32 class] | 1B [u64 object][u32 hash][u64 ref][u32 class] | 1E [u32 hash][u32 index][u64 ref][u32 class]
```

The current object starts as the lot's root and changes with each `23` and `1B`. The framing and the property name
`IsReloading` (`D55F88F8`, a u8 set to 1 while reloading) are from the pull request
[SorrowXXX/r6-rec-reverse#2](https://github.com/SorrowXXX/r6-rec-reverse/pull/2) (MIT, `format/hud.go`,
`format/hud_state.go`). Every HUD entry of the local rounds reads exactly.

The object of `IsReloading` is the weapon's **slot object** from the loadout records above (131 of 131 objects in 10
rounds: 87 primary, 36 secondary, 8 gadget slots), so the record names the player, the slot and the item, for all
ten players and not only the recording one. A reload runs from the flag's rise to its fall; `end` is absent when the
flag is still set at the end of the recording (a player who died reloading).

`before` and `after` are the slot's loaded rounds (`DE96CA77`) at the start and 0.3 s after the end (−1 when
unknown), and `refilled` is set when they rose in between. Reloads cancelled by sprinting or switching weapons are
not refilled.

| Check | Y11S4 (100 rounds) | Y11S3 (26) | Y11S2 (15) |
| --- | --- | --- | --- |
| reloads | 3,306 | 1,237 | 655 |
| ended reloads that refilled the magazine | 86.2 % of 3,235 | 86.8 % of 1,207 | 89.9 % of 641 |
| rises of a gun's loaded rounds inside a reload of that slot | 97.0 % of 3,408 | 99.9 % of 1,457 | 100 % of 763 |

Reloads last a median 2.0 s (p10 0.5 s, p90 3.9 s). Shotguns refill one shell at a time, so one reload covers
several rises. Over all 141 rounds, 249 rises fell outside any reload: 112 on gadget slots, 132 on primaries and 5
on secondaries; their cause is open.

The weapon entities themselves (states, shots, attachments) are in [Weapons in hand, shots and hits](weapons.md);
each is matched to its slot through this ammo count.
The character's animation table also has a reload field, with the reload kind (empty magazine, rounds left, shell by
shell); it is exported as `reload` [actions](actions.md), which overlap 98 % of these reloads.

Two HUD flags of the slot objects, `UseAsEquippedWeapon` and `HasOperatorGadgetAttachment`, are copied to the
loadout items as `heldAsWeapon` and `gadgetAttachment`; see [Player actions](actions.md#loadout-flags).

## Weapon names

Items are named from the slot they sit in, the operators carrying them there and the magazine size, against the
operators' published loadouts:

- primary and secondary: the weapon of that slot all carriers share; ties broken by weapons already given to
  another hash of the same carriers, then by magazine size;
- unique gadget: the carrier's unique ability (the shield for shield operators);
- general gadget: the one general gadget all carriers have.

A few players' header operator is wrong: their whole kit is another operator's (7 of 24,000 players). The unique
gadget names the operator, so these players are relabeled first.

201 hashes are named; they cover 99.91 % of feed kills on 2,400 pro rounds. Hashes outside the loadout and
special cases:

| Hash | Name | Notes |
| --- | --- | --- |
| `B8B88AD5` | melee | no loadout slot; both sides; never a headshot; killer 0.7–1.4 m from the victim |
| `5814BDE662` | Azami's kunai | her melee, replacing the knife |
| `1050EF458E` | Gas Pipe | a map gas pipe's explosion and fire, credited to whoever set it off |
| `2EEBC1BDF4` | Volcán Canister (Goyo) | credited to whoever set it off, any operator |
| `31ABCC4BE` / `5A2F13BB5C` | CAMRS | same gun, two hashes (Buck / Brava) |
| `516BCD54` / `3D3EE2B4A4` | 5.7 USG | same gun, two hashes (Ash, Fenrir, Nøkk / Zero) |
| `28B79886B` | Mk17 CQB | Blackbeard; fires a round per 3 ticks like an automatic, so not the SR-25 |
| `31ABCC922` | SR-25 | Striker |
| `569241315F` | Thorn's Razorbloom Shell | kills can come after Thorn died |
| `43DB0502E3` | Tachanka's Shumikha fire | kills can come after Tachanka died |

A kill credited after the killer's death with their gun is consistent with a downed victim bleeding out,
credited to the downer.

### Added by hand (Y11S2–Y11S4)

`dissect/weapons_manual.go` names items seen in local rounds before the generated table covers them:

| Hash | Name | Seen as |
| --- | --- | --- |
| `68C17C144A` | MBZ-19 | Y11S4 SMG for Jäger, Warden and Thunderbird (magazine 64, reserve 127) |
| `6A7F5AD68A` | E-HEAL Monitor | Y11S4 Doc gadget, replacing the Stim Pistol (remote heals and revives) |
| `1D9C30EE48` | Mx4 Storm | Alibi's primary (magazine 30, reserve 150) |
| `1F1E3978F6` | Prisma | Alibi's gadget |
| `91D79A2E8` | USP40 | Brava's secondary (magazine 12, reserve 84) |
| `31ABCC90A` | SPAS-12 | Oryx's primary (magazine 7, reserve 43) |
| `31ABCC916` | Super 90 | Frost's primary (magazine 8, reserve 41) |
| `271E615D87` | M249 SAW | Gridlock's primary (magazine 60, reserve 180) |
| `516BCDD8` | SASG-12 | Finka's primary (magazine 10, reserve 50) |

Correction: `1F1E397950` is Fuze's Cluster Charge (his gadget slot), not a shield. The generator had equated
shield loadouts' gadget with the shield, but Fuze carries it with the AK-12 too.

The confidence of these names rests on the magazine and reserve matching only one of the operator's options.

## Not decoded

- The item property `0CEF97B2` (u64; skin or attachment).
- Whether the ammo updates' tick spacing can tell apart guns that share an operator set and magazine.
