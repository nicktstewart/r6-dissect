# Hash names

Hashes in these pages are u32 values (`CE91504C`). Many are the CRC32 of a property or class name in the game's
code, which [SorrowXXX/r6-rec-reverse](https://github.com/SorrowXXX/r6-rec-reverse) recovers by testing candidate
names (`zlib.crc32("PascalCaseName")`). This page lists the hashes used in this documentation that have such a
name, with the name's status in that project (`decoded`, `probable`, `uncertain`). Every name below was checked to
hash to its value; a matching hash is not proof of the name, so read `probable` and `uncertain` as hints.

73 of the 185 hashes in these pages are named. Sources: r6-rec-reverse's `data/hashes.csv`,
its open [PR #2](https://github.com/SorrowXXX/r6-rec-reverse/pull/2), and the additions this fork proposes to it (regenerate with `scripts/hash_names.py`).

| Hash | Name | Status | Source | Pages |
| --- | --- | --- | --- | --- |
| `0A44F556` | `MagazineSize` | probable | r6-rec-reverse | [loadouts](loadouts.md) |
| `0B64ADA5` | `BackgroundCasterColor` | probable | r6-rec-reverse#2 | [kill-feed](kill-feed.md) |
| `0BDD8FA9` | `HUDChannel` | probable | r6-rec-reverse | [loadouts](loadouts.md), [overview](overview.md) |
| `0CEF97B2` | `SmallIcon` | probable | r6-rec-reverse#2 | [loadouts](loadouts.md), [open-questions](open-questions.md) |
| `1C78F6E3` | `WorldChannel` | probable | r6-rec-reverse | [overview](overview.md) |
| `29BDD412` | `HasOperatorGadgetAttachment` | probable | r6-rec-reverse | [actions](actions.md) |
| `29C80A40` | `TotalAmmo` | probable | r6-rec-reverse | [loadouts](loadouts.md) |
| `2BA12793` | `PrimaryWeaponVM` | probable | r6-rec-reverse | [loadouts](loadouts.md) |
| `35C4A4AC` | `ControllerChannel` | probable | r6-rec-reverse | [overview](overview.md) |
| `37BF3E90` | `TickerLogType` | probable | r6-rec-reverse | [kill-feed](kill-feed.md) |
| `3D6AEEF5` | `FXChannel` | probable | r6-rec-reverse | [overview](overview.md) |
| `3E6D5B6D` | `AmmoLeft` | probable | r6-rec-reverse | [loadouts](loadouts.md) |
| `41B24805` | `Index` | probable | r6-rec-reverse | [kill-feed](kill-feed.md) |
| `484CB451` | `InteractionText` | probable | r6-rec-reverse | [defuser](defuser.md) |
| `4A6A6FB3` | `IsAttacker` | probable | r6-rec-reverse | [bans](bans.md) |
| `4EA45BC3` | `IsHeadshot` | decoded | r6-rec-reverse | [kill-feed](kill-feed.md) |
| `4F60D849` | `IsObservingPlayer` | probable | r6-rec-reverse | [actions](actions.md) |
| `507B2E78` | `VictimColor` | probable | r6-rec-reverse | [kill-feed](kill-feed.md) |
| `58988870` | `LeftFoot` | decoded | this fork's proposal | [entities](entities.md) |
| `5BC4BC84` | `TickerItemState` | probable | r6-rec-reverse | [kill-feed](kill-feed.md) |
| `5C23374C` | `EffectsVM` | probable | r6-rec-reverse | [players](players.md) |
| `63236075` | `IsCloseToSurface` | probable | r6-rec-reverse | [actions](actions.md) |
| `65DD6CF8` | `WeaponIcon` | uncertain | r6-rec-reverse | [kill-feed](kill-feed.md), [loadouts](loadouts.md) |
| `67425EBE` | `DeferredChannel` | probable | r6-rec-reverse | [overview](overview.md) |
| `69E42CFB` | `ObservationalToolsVM` | decoded | r6-rec-reverse | [actions](actions.md) |
| `6C463718` | `TimerInMilliseconds` | probable | r6-rec-reverse | [clock](clock.md) |
| `6F97875F` | `DecalChannel` | probable | r6-rec-reverse | [decals](decals.md), [overview](overview.md) |
| `700F19AC` | `VictimName` | decoded | r6-rec-reverse | [kill-feed](kill-feed.md) |
| `70DE98C1` | `KillerColor` | probable | r6-rec-reverse | [kill-feed](kill-feed.md) |
| `725D9CCD` | `MatchDeaths` | probable | r6-rec-reverse | [kill-feed](kill-feed.md) |
| `72A64911` | `MaxHealth` | probable | r6-rec-reverse | [health](health.md) |
| `75F94D30` | `RightHand` | probable | this fork's proposal | [melee](melee.md) |
| `79A41321` | `OperatorPortraitSmall` | probable | this fork's proposal | [bans](bans.md) |
| `7BCFAD80` | `ExtraHealthRatio` | uncertain | r6-rec-reverse | [health](health.md), [open-questions](open-questions.md) |
| `7C2DB2EC` | `Undefined` | probable | r6-rec-reverse | [entities](entities.md) |
| `7F29E296` | `Duration` | probable | r6-rec-reverse | [kill-feed](kill-feed.md) |
| `804FDAEC` | `MatchScore` | probable | r6-rec-reverse | [kill-feed](kill-feed.md) |
| `82175732` | `UseAsEquippedWeapon` | probable | r6-rec-reverse | [actions](actions.md) |
| `832DE4EE` | `TimelineChannel` | probable | r6-rec-reverse | [overview](overview.md), [timeline](timeline.md) |
| `83409903` | `SecondaryWeaponVM` | probable | r6-rec-reverse | [loadouts](loadouts.md) |
| `91EDF2DC` | `IsInPartyChat` | probable | r6-rec-reverse | [actions](actions.md) |
| `9B14362C` | `RightFoot` | decoded | this fork's proposal | [entities](entities.md) |
| `9DB1D21C` | `MatchKills` | probable | r6-rec-reverse | [kill-feed](kill-feed.md) |
| `9E7F734D` | `MatchAssists` | probable | r6-rec-reverse | [kill-feed](kill-feed.md) |
| `A5F688E7` | `PlayerLifeState` | probable | r6-rec-reverse | [health](health.md) |
| `A9A2612E` | `TeamColor` | probable | r6-rec-reverse | [bans](bans.md) |
| `AA4BBC34` | `MagazineCount` | probable | r6-rec-reverse | [loadouts](loadouts.md) |
| `B616D882` | `KillerOperatorIcon` | probable | r6-rec-reverse#2 | [kill-feed](kill-feed.md) |
| `B675F36C` | `LeftHand` | probable | this fork's proposal | [melee](melee.md) |
| `BA3C13D9` | `KillerName` | decoded | r6-rec-reverse | [kill-feed](kill-feed.md) |
| `C1C2B926` | `MarkerChannel` | probable | r6-rec-reverse | [overview](overview.md), [pings](pings.md) |
| `C7A0D64C` | `OperatorAbilityVM` | probable | r6-rec-reverse | [loadouts](loadouts.md) |
| `C845D4EE` | `OnlinePlayerID` | probable | r6-rec-reverse#2 | [defuser](defuser.md), [overview](overview.md), [players](players.md), [seasons](seasons.md) |
| `C9527BDD` | `PreviousHealthRatio` | probable | r6-rec-reverse | [health](health.md) |
| `C9762625` | `Health` | probable | r6-rec-reverse | [health](health.md) |
| `CA8DC027` | `GameModeInteractionVM` | probable | r6-rec-reverse | [defuser](defuser.md), [kill-feed](kill-feed.md), [open-questions](open-questions.md) |
| `CF8F9AB5` | `IsObservingObservationalTool` | probable | r6-rec-reverse | [actions](actions.md) |
| `D354FE63` | `SoundChannel` | probable | r6-rec-reverse | [overview](overview.md) |
| `D51469DA` | `BadgeIcon` | probable | r6-rec-reverse#2 | [bans](bans.md) |
| `D55F88F8` | `IsReloading` | probable | r6-rec-reverse | [loadouts](loadouts.md) |
| `D79D9D41` | `VictimOperatorIcon` | probable | r6-rec-reverse#2 | [kill-feed](kill-feed.md) |
| `D958C8A9` | `DefuserInteractionRemainingTime` | probable | this fork's proposal | [defuser](defuser.md) |
| `D961FC99` | `DamageTakenEvent` | probable | r6-rec-reverse#2 | [health](health.md) |
| `DC9B9407` | `ReplayUserName` | probable | r6-rec-reverse | [players](players.md) |
| `DE96CA77` | `AmmoInWeapon` | probable | r6-rec-reverse#2 | [loadouts](loadouts.md) |
| `E3C4A520` | `EntityChannel` | probable | r6-rec-reverse | [overview](overview.md) |
| `E9068CE5` | `DefuserInteractionType` | probable | r6-rec-reverse | [defuser](defuser.md) |
| `EB7FA3E9` | `DefuserInteractionProgress` | probable | r6-rec-reverse | [defuser](defuser.md) |
| `F43A4E01` | `CameraEffectChannel` | probable | r6-rec-reverse | [overview](overview.md) |
| `F4F41083` | `MatchPlacement` | probable | r6-rec-reverse | [kill-feed](kill-feed.md), [open-questions](open-questions.md) |
| `F7B590D8` | `SecondaryGadgetVM` | probable | r6-rec-reverse | [loadouts](loadouts.md) |
| `F9995E72` | `DBNOProgress` | probable | r6-rec-reverse | [health](health.md) |
| `FB9DBF08` | `HealthRatio` | probable | r6-rec-reverse | [health](health.md) |
