# Health, damage and downs

Each player has a health component, a replicated object in the game-events channel linked from the player
object. It gives live health, maximum health, boosts, downs, revives and deaths with exact ticks. It does not say
who dealt a hit. Y11S2+.

Code: `dissect/health.go`. With `-m`, each damage event also gets the hit's damage class, side, zone and body
region from the victim's animation table ([Last hit](weapons.md#player-table-class-fire-mode-speed-last-hit)).

## Records

```
1B [u64 player object] 41 54 DC C4 [u64 health]
23 [u64 health] [u32 hash][u8 n][value] (22 [u32 hash][u8 n][value])*
```

The player object is the scoreboard's ([Scoreboard rows](kill-feed.md#scoreboard-rows-y11s2)). Properties are
sent when they change, so a record holds only what changed.

| Hash | Type | Meaning |
| --- | --- | --- |
| `C9762625` | u32 | current health |
| `72A64911` | u32 | maximum: 100 / 110 / 125 by operator; Rook's armor adds 25 (135 / 150), back on death |
| `DAD23F01` | u32 | boost cap: maximum + 20 |
| `FB9DBF08` | f32 | health / maximum |
| `C9527BDD` | f32 | the fraction before the last change ("trail") |
| `A5F688E7` | u32 | state: 0 healthy, 1 boosted (above the maximum), 2 wounded (≤ 20, e.g. revived), 3 downed, 4 dead |
| `F9995E72` | f32 | bleed-out progress while downed (about 0.007 per 24 ticks) |
| `7BCFAD80` | f32 | boost left / maximum (0.182 = 20 / 110), falls with the boost |
| `38DF5F91` | u8 | down flag; stale outside a down, not used |
| `D961FC99` | u8 | 1 once damaged; sent on change only, not used |

### Opening snapshot

Each round file opens with a snapshot of every component before the entity stream. For defenders it is current.
For attackers it still holds the previous round (dead, wounded, another operator's maximum), and a reset to full
health follows in prep. The spawn health is the last full-health reset (or operator change) before action, else
the snapshot. A few players have only the stale snapshot and no update at all.

## Reading changes

| Change | Classified as |
| --- | --- |
| health drops | damage |
| health drops by 1 while boosted (state 1) | boost decay (about 1 HP per second), not damage |
| health and maximum drop by the same amount | armor lost, not damage |
| health rises while downed, or from 0 to wounded | revive (0 → 20) |
| maximum and health rise together | armor |
| health rises by the amount the maximum rose within 32 ticks before, maximum unchanged | armor sent in two records |
| health rises above the maximum | boost (Finka's Adrenal Surge, Doc's overheal) |
| other rises | heal |

Details:

- **Two hits in one update.** Hits between replication updates arrive as one record. When the trail fraction
  lies between the old and new values, it splits off the last hit.
- **Regeneration.** Heal steps of up to 10 HP that follow within 160 ticks of the last are merged into one heal.
  Thunderbird's Kóna: +20, then +1 per about 10 ticks.
- **Y11S4 Doc heal** (on himself and teammates, also right after a revive): a step every 24–40 ticks (up to about
  140 at the start) that grows from 1 HP to 5–8 HP until full (24 → 125 in 947 ticks; 20 → 110 in 1,472). Seen in
  6 rounds of 3 matches, always on a team with Doc. A pause of about 2 s (465 ticks, seen once) starts a new heal.
- **Y11S4 Doc self-revive** with the E-HEAL Monitor: 0 → 100, then +1 HP steps to the maximum.
- **Y11S4 armor in two records** (one Coastline round): the maximum rises first and the health follows 8 ticks
  later.
- **After death** the component can still report a value (0 → 12 about 18 s after a death, one Y11S4 round). A
  dead player's health stays 0.

## Downs and deaths

- **Down**: state 3, health 0. It ends dead (finished, or bled out when progress ≥ 0.99), revived (health rises),
  or with the round.
- Leaving downed for wounded at 0 health is pending. In finished downs that wounded state lands on the death tick
  and dead follows 4–9 ticks later; a revive raises the health to 20.
- **Death**: state 4, health 0. The record often holds only the state (a headshot). The lethal hit is the damage
  that leaves 0; its amount is the health that was left (overkill is not recorded).
- No down follows a down without a revive. A headshot kills outright: no headshot kill downed its victim.
- A whole team dead for one tick and healthy the next (rounds without kills) is not a death.

## Respawns (Team Deathmatch)

The health component belongs to the player, not the body, so it runs through every life. After a death it does
not go straight back to healthy:

```
death     state 4 (health 0, or only the state)
+20–40    state 5           seen only here; not named
+~400     state 4
          state 2 (wounded) sometimes, at the old health
respawn   state 0 and health = maximum, on the tick the new body is linked; or state 0 first and the health
          28–53 ticks later; or state 0 alone when the player died at full health (one-shot kills send no
          health, so it does not change)
```

Outside Team Deathmatch a dead state that turns back is undone ("not a death", above). In Team Deathmatch the
parser keeps every death and skips the records after it until the first that sets the state healthy (or boosted)
or the health above 0. That record is a `respawn` event (`before` 0, `after` the new health) with a timeline
sample; without the health value the player respawns at full health, and a full-health record within 100 ticks
is folded into the respawn. `deathTick` is cleared at each respawn, so it is set only when the round ended with
the player dead. Lethal hits take their source from the timeline kill of the victim nearest the hit (`sourceBy:
"timeline"`).

On three local rounds every player has one `death` event per timeline death and one `respawn` per death that was
followed by a life, except the player who left and was replaced: the replacement takes over their player object,
so the leaver's health also holds the replacement's 5 deaths and the replacement has none.

## Who dealt the damage

No property names the attacker (all values are scalars), and no record in the events or entity channels
references the victim at a hit. Only lethal hits get a source:

- a kill: the kill feed's killer, weapon and headshot;
- a finished down: the scoreboard's credit at the death (the scoreboard credits the downer). The credit may arrive
  with the feed row up to about 10 ticks after the death, and one update can raise a kill total by 2.
- any down: the [timeline channel](timeline.md) names the downer, also of downs that end in a revive. The parser
  uses it where the scoreboard credit is missing (`downedByFrom: "timeline"`); where both exist they agree for
  217 of 219 downs.

### Causes

Every health change also gets `cause` and `by`, deduced from what was near the player (`dissect/causes.go`), after
the rules of [SorrowXXX/r6-rec-reverse](https://github.com/SorrowXXX/r6-rec-reverse) (MIT,
`cmd/recexport/deduced.go`: `damageCauses`, `healCauses`), rebuilt on this parser's records:

| `cause` | Rule |
| --- | --- |
| `bullet` | gun damage (`hitDamage` of a gun class), `by` the shooter whose shot line passes the victim 0.5 s before to 0.15 s after (the [duel](duels.md) test; enemies before teammates). With no such line, a shot of the same weapon class up to 0.25 s before that passes within twice the distance; else the other rules are tried, since a victim behind a shield can carry a gun's class for fire and blasts |
| a blast's gadget (`Frag Grenade`, `Nitro Cell`, `Impact Grenade`, …) | a damaging blast within 6 m, 0.05 s before to 0.3 s after; `by` the blast's player |
| `gas`, `fire`, `barbed_wire`, `gu`, `trax`, `surya_gate`, `evil_eye` | an enemy gadget or cloud in the world at the time, within its radius, dealing its step damage (15; 12 or 14; 5; 3; 15; 30; 5) |
| `fall` | a blast's side with no body zone, after a drop of 4.5 m or more in 1.2 s. The four seen: 5.2 m took 1, 5.4 m 7, 5.5 m 13, 6.0 m 27 |
| `gu` (poison) | a Gu Mine that went off within 1.5 m, then its steps of up to 12 each 1.8 to 3 s |
| `fire` (steps) | 12 or 14 repeated every 0.15 to 0.5 s. 12 is a gas pipe's jet, seen beside a recording; it has no owner. The last step takes the health that was left |
| `entry_denial_device`, `welcome_mat` | Kapkan's trap gone within 0.15 s and 3 m; Frost's mat within 1.2 m of a lethal hit |
| `thrown_gadget` | 5 HP in zone 17 with an enemy's throw in the 2 s before: the gadget itself hit the player |
| `razorbloom`, `phone` | the shell's burst (effect `7C5B714E`) within 0.12 s and 6 m, or a Razorbloom Shell gone within 0.5 s and 6 m; Dokkaebi's phone gone within 0.7 s and 2 m for a loss of 40 |
| `overheal` | 1 HP while above the maximum (the boost decaying), or all that was above it at once |
| `oryx_dash` | 5 HP to Oryx with nothing else found |
| `explosive` | explosive damage with no source found |
| `bled_out` | on a `death` event: the bleed-out progress reached 1 on the ground. `by` and `weaponName` are the player and gun of the down. The kill feed shows it as an ordinary kill with that gun. Bleeding out only happens to a downed player |
| `revive`, `finka`, `kona`, `doc` | gains: the teammate within 2 m (revive), Finka's boost, a Kóna Station within 2.5 m, else the healer on the team |

For lethal hits `by` is the kill feed's killer. Checked by deducing lethal hits too (`R6_CAUSE_CHECK=1`): `by` equals
the feed's killer for 165 of 167 Y11S4 kills and 419 of 429 pro kills (60 rounds); 99 % of non-lethal damage gets a
cause and 91–93 % a `by`.

On 63 Y11S4 rounds, damage left as `explosive` or with no cause went from 96 events to 6 with the rules for falls, traps,
poison and fire (2026-12-23). They were written on those rounds; 55 others (half of them pro) have 15 left, 8 of them with no
class at all.

Damage per hit has one dominant value per weapon (for example M4 44, MP5 27, Vector 23, TCSG12 75), with lower
values for limbs and range falloff.

Validated on two samples of 420 rounds: every death has a dead state, 95 % at the same tick as the feed death and
the rest within 0.05 s on the precise timer; health is conserved (spawn + gains − damage − decay = final) for
every player.

## Earlier work

Health was first read by other forks from the same property (`C9762625`, `25 26 76 C9` in the file), mapped to
players by guessing the nearest player ID. The component link and the state property came later. A third approach
scanned for `4171D3C3` + f32; those values are not live health. This parser reads the component through the
scoreboard's player object.

## Not decoded

- The source of the few hits left as `explosive` or without a cause (21 in 118 rounds).
- `7BCFAD80` before Y11S2.
- The spawn of players with only a stale snapshot.
