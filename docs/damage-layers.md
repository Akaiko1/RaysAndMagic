# Damage layers of a party hit on a monster

A party hit on a monster passes 16 steps in a fixed order: ten on the attacker's
side, computed once per attack, then six for each victim. A new damage bonus
joins the step that already holds its kind. A card effect that a weapon field
already expresses mirrors that field: the same name with a `card_` prefix, the
same unit and one shared helper.

## Incoming hits and equipment wards

When a monster hits a hero, `mitigateCharacterParts` applies
`scaleCharacterParts` for armor and resistance, then `flatDefense`.
Stone Skin reduces only normal Physical and Body damage. On a mixed hit,
each restricted buff spends its reduction once across matching shares,
then Hour of Power and personal skills reduce the remaining normal damage
across all schools. Flat reductions never apply to true damage or
to the ticks of poison and burning. Burning ground strikes as a hit, so they do
apply to it.

Spell Absorption can cancel a hostile spell hit before mitigation. Its HP
and SP gains each use the full raw hit (normal plus true), scaled by the
respective percentage in `skills.yaml` and rounded down independently.

The Sage's Prediction and Read the Signs cut the monster's normal damage
at its source (`Monster3D.OutgoingDamage`, after Weaken; only the stronger of
the two, `monsterActionScope`), Forewarning lowers the chance of the
monster's on-hit effects on a direct hit of one hero: a swing, a shot or an
aimed ability such as Soul Drain (`directHeroHit`, `applyMonsterHitRiders`),
and Circulation Shield absorbs after the Celestial absorb (`heroHitDefenses`).

For a direct monster hit, `resolveIncomingDamage` calls `blockWithGear`
after `heroHitDefenses` and before Sacrifice, damage sharing and deferred
damage. The ally opener ward absorbs first. The personal heavy-hit ward
checks the remainder. `previewHeroHitDamage` reads the same wards without
spending them. A save captures the fight transition and remaining ward
uses, including the round of rest after the last kill.

`reflectMonsterDamage` calls `bankMeleeDamage` with the HP the wearer
actually lost to a monster's melee blow. A surviving wearer keeps the
strongest Fire charge until they spend it or the encounter expires.

## Terms and abbreviations

| Term | Meaning |
| --- | --- |
| HP | Hit points: what a hit takes from its target. |
| SP | Spell points: what casting costs. |
| YAML | YAML Ain't Markup Language: the text format of the content files. |
| normal part | Damage that armor, flat soak and dodge reduce (`damage.Parts.Normal`). |
| true part | Damage that skips armor, soak and dodge but still meets resistance (`damage.Parts.True`). |
| packet | One hit split by damage school (`monsterDamagePacket`); every school meets its own resistance. |
| relic | An off-hand item with `travel_relic` (Tide Heart, Sky Heart): it strengthens its bearer's damage of one school. |

## Attacker side: once per attack

`newPartyWeaponAttack` and `partyWeaponPacket` (`internal/game/combat_damage.go`)
build one packet that every victim of the attack shares, splash included.

| Step | What | Where | Content fields |
| --- | --- | --- | --- |
| 1 | Base damage: weapon formula plus worn and card base bonus, night multiplier on the base, then stat bonus, Arms Master, Orcish Fury, Field Ink, Flowing Staff | `character.WeaponDamageInDark` | weapon damage fields, `weapon_base_damage_bonus`; skills.yaml `field_ink` |
| 2 | Ranged cards, at launch | `weaponRangedDamageAtLaunch` | `card_ranged_dmg_pct` |
| 3 | Critical hit | `weaponCriticalDamage` | `combat.crit_damage_multiplier` (`assets/balance.yaml`) |
| 4 | True damage sources; a shot's own chance of a true burst is rolled at launch for each shot, never for a bonus bolt | `weaponMasteryStrike`, `cardMeleeTrueDmg`, `createArrowAttackAimed` | `card_melee_true_dmg`, `shot_true_proc` |
| 5 | Flat outgoing buff of the school, normal part only | `combatBuffOutBonusForDamageType` | buff YAML |
| 6 | Weapon's own true share | `weaponTrueShare` | `true_damage_pct` |
| 7 | Physical conversion, fire, then dark, then light; then a two-school weapon gives half of both parts to its second school; an odd point stays in the first, but of two odd parts the second school takes the spare true point | `splitPhysConversions`, `splitWeaponSchools` | `card_phys_to_fire_pct`, `card_phys_to_dark_pct`, `card_phys_to_light_pct`; `split_school` |
| 8 | Per-school percent buffs (not physical) | `elementalBuffPacket` | buff YAML |
| 9 | Fire Aura payload: a share of the whole hit, counted as the bearer's relic will strengthen it at step 13a | `addPersonalSpellPayload` | spell YAML |
| 10 | Critical packet kept for designated victims | `newPartyWeaponAttack` | Designate Target skill |

At contact the hero's dodge charges (Dusk Moth Card) raise a direct weapon hit
that has passed the target's Perfect Dodge, before the critical packet of step 10
is chosen for a designated victim: every part of both packets by the same percent,
the Fire Aura of step 9 included, each part rounded by itself. A dodged blow keeps
the charges, also when some of it gets through (`consumeDodgeCharge`,
`internal/game/combat_reactive_equipment.go`).

Every formula hit of a party spell takes its damage from `spellHit`
(`internal/game/combat_calcs.go`), and a champion's from `spellHitAt`, where a
boss's `critical_chance` replaces the caster's own: the formula total, then
`spellDamageParts` (mastery true split, Strong Magic boost), then the critical
hit its damage class allows (`spells.SpellDefinition.DamageClass`). Destroy
Undead's execution replaces its hit outright (`slayOutright`); on a boss the
sear joins that hit's packet (`withInstakillSear`).

For party spells filed under Fire, Water, Air, Earth, Light or Dark, school
mastery adds the flat step plus `magic_mastery.elemental_stat_pct_per_tier`
per tier above Novice. Apply that percentage once to the sum of the spell's
stat terms, after each stat's division. At Grandmaster the whole mastery
bonus is true damage of the hit's type (physical for Shrapmetal). A spell
divisor divides the total and the true share separately, rounding down.
Self magic, heals, authored damage ladders, novas and enemy spells do not
gain the percentage. Elemental Mastery remains a separate resistance pierce.

| Class | Spells | Critical hit |
| --- | --- | --- |
| regular | bolts, mortar shells, Shrapmetal fragments, Prismatic Light beams, Souldrinker targets | rolled once per bolt, shell, fragment, beam or drain target; a bolt's or shell's splash shares its roll |
| nova | blasts around the party (`party_aoe_radius_tiles`, `map_wide`): Inferno, Earthquake | never |
| special | zone ticks (`zone_radius_tiles`): Firewall, Hot Steam; mechanic kinds with their own rules (`specialDamage` in `spellMechanicRules`): Destroy Undead | never |

The tooltip's crit section and the crit rule texts read the same class. A
party cast's packet then takes, in `spellPartsWithOutgoingBuff`, the buffs of
its resolved damage type (`DamageType()`, which a mechanic can override): the
flat ones for all damage or for that type (Heroism reaches physical
Shrapmetal), then the percent buff of that type, which physical damage never
takes. It enters at step
11 through `newPartyMonsterAttack` with `isSpell` set; steps 2, 4, 6, 7, 9 and
10 are weapon steps and do not apply to it. A champion's cast leaves
`spellHitAt` for the monster bolt path (`spawnMonsterSpellProjectileDamage`).

A damaging Monster Lore page (techniques.yaml kinds `single_hit`, `nova`,
`lane`, `cone`) is built by `newPartyMonsterAttack` without `isSpell` and
without a weapon (`landLoreHits`, `internal/game/sage.go`): its `power` plus
effective Intellect / `lore.intellect_divisor`, in the school of its `damage`
block, with no critical hit. At Grandmaster Bestiary, if the caster studies
the nearest target in the attack, `loreSchool` picks the least-resisted known
element for the whole elemental cast before any hit. This includes attacks
whose original element the target is immune to. The original element stays
if it is tied for best. Each victim resists the chosen element independently. A physical
page (Pounce) takes step 7, every page step 8; it enters at step 11. Steps
14a, 14b and 14d find no weapon and pass it unchanged.

A Crosscut hit (`crosscut`, `internal/game/assassin.go`) enters at step 11 the
same way, without a weapon: the primary hit's regular normal damage (before
its critical multiplier) through steps 5, 7 and 8, scaled by skills.yaml
`crosscut.damage_pct`, with no true part. It takes 14c only. Pick the nearest
other foe within `crosscut.reach_tiles` of the first, including the boundary,
without testing weapon range or cover.

An arrow of a weapon's burst (`hit_burst`, the Nightbriar) is built the same way
in the school of the burst (`landBurstArrow`,
`internal/game/combat_reactive_equipment.go`), at the full regular damage and
with the weapon, so 14a to 14c apply. The hero's hit rolls for the burst once.
Every living fair foe within `hit_burst.radius_tiles` of the target, in a clear
line from it, gets one arrow, the target itself included on the same terms: one the
hit has killed, or one that fights for the party, gets none. An arrow of the burst charges none
of the hit's riders and rolls no new burst. It is still a weapon's blow: a Dark
Elf's may bind its victim instead of hurting it, and its kill is the weapon's.

The second arrow of a `fork_shot` bow (the Windgate Recurve) is a copy of the
main arrow (`releaseFork`, `internal/game/encounter_gear.go`): `damage_pct` of
its normal and true damage after steps 1 to 4, with the same crit. From step 5
on it is a hero's shot like any other and brings every rider of its own, but it
never rings a Second Toll (`secondToll.answeredBy`) and never sets off a relic's
power (`partyMonsterAttack.powerSource`).

## Victim side: once per victim

`applyPartyMonsterAttack` -> `landPartyPacket` -> `applyMonsterDamagePacket`
(`internal/game/combat_damage.go`) -> `Monster3D.TakeDamagePacket`
(`internal/monster/monster.go`).

| Step | What | Where | Content fields |
| --- | --- | --- | --- |
| 11 | Perfect Dodge of a direct hit; a grandmaster hit grazes through with the plain packet, never the designation roll | `monsterPerfectDodges`, `applyDamageThroughDodge` | `perfect_dodge` |
| 12 | Designation roll may swap in the critical packet | `applyPartyMonsterAttack` | |
| 13a | The author's relic on the parts of its school, normal and true | `relicPower` | `travel_relic.damage_pct` |
| 13b | Armor percent, after weapon pierce, then Jeweler's Eye on the rest for a hero's direct hit (each share rounds down in turn), the projectile pierce roll and melted armor | `applyMonsterArmor`, `armorAfterPierce`, `partyMonsterAttack.armorPiercePcts` | `armor_pierce_pct`, `card_armor_pierce_pct`; skills.yaml `jewelers_eye.armor_pierce_pct` |
| 14a | Weapon slayer bonus (not spells) | `weaponBonusMultiplier` | `bonus_vs` |
| 14b | Weapon victim state (not spells): stunned, fresh target, target HP share, hour strike; a strike technique's power and missing-HP bonus on each clean primary blow on its foe (every blow of a pair, the missing HP measured before the first), in one product with the rest | `weaponVictimMultiplier`, `stunnedBonusMultiplier`, `strikeRider.multiplier` | `bonus_vs_stunned`, `fresh_target_*`, `target_hp_damage_pct`, `hour_strike_*`; techniques.yaml `power`, `strike.missing_hp_pct` |
| 14c | Card victim bonus (spells too); a Field Study bonus on its foe for the studying hero's every hit and for a Marginalia carrier's own weapon hits, pages, spells and flasks (one charge per action, on the first normal damage that hurts, a campaign shield included), in one product | `cardVictimMultiplier`, `stunnedBonusMultiplier`, `studyMultiplier`, `landPartyPacket` | `card_bonus_vs`, `card_bonus_vs_stunned`; techniques.yaml study `power`, notes `power` |
| 14d | Melee cards, after armor | `weaponMeleeDamageAfterArmor` | `card_melee_dmg_pct` |
| 14e | Primary weapon hit only. Apply another hero's guard mark once across normal shares, then append the stored Fire as a separate normal share. | `contactBonus.apply` | `expose_guard`, `banked_ember` |
| 15 | Resistance per school with the chip floor, then Tinder Dust on the fire share, then flat soak once across eligible schools | `TakeDamagePacket`, `damage.Parts.Resisted`, `RelicState.TinderPct` | `resistances`, `card_tinder_pct`, Stone Skin |
| 16 | HP loss, encounter effects, vampiric drain and the hit's riders (Crumbling, Tinder stacks, procs, armor shred including Fault Line, Crosscut) | `encounterContact`, `settleVampiricHit`, `settlePartyHit`, `markWeaponHit`, `landStrike` | rider fields; skills.yaml `jewelers_eye.grandmaster_shred_pct` |

Steps 14a to 14d run in `partyMonsterDamageOptions.PostArmorNormal` on the normal
part of each school; each rounds on its own (`applyRoundedMultiplier`). Step 15
scales both parts of the fire share. The chip floor of step 15 is one rule for
monsters and heroes (`damage.Parts.Resisted`): a normal part that entered above
zero leaves resistance at 1 or more unless the resistance is 100; flat soak
comes after and may still bring it to 0.

At step 14e the guard bonus rounds down once across the hit and has a
flat limit. The Fire bonus cannot crit or gain the guard bonus. Its cap
is a percentage of the victim's max HP, rounded down and enforced again
after resistance and Tinder Dust. A zero cap preserves the charge. A
positive Fire share spends it when the hit takes HP.

Hits outside step 14: traps (`internal/game/traps.go`), elemental weapon
releases (`combat_elemental_weapons.go`) and the Second Toll (`ringSecondToll`,
`internal/game/wraith_gear.go`) carry their hero as `Author` but skip 14a to
14d; step 13a reads the same `Author`. The toll is a separate impact after the
blow that rings it: the flat `second_toll` damage of the mark's school through
`elementalWeaponBonus`, as a weapon's release does, so both take the percent
buff of step 8 first and roll no critical hit. A dragon card's breath
(`strikeBreath`, `internal/game/card_breath.go`) has no hero: its flat
`combat.dragon_breath.damage` skips steps 1 to 12, 13a and the whole of 14, and
takes only armor (13b), resistance (15) and HP loss (16), without riders. Monster-on-monster
hits, thorns, the card move burst and reflected bolts have no hero either. The Wildfire burst uses `newPartyMonsterAttack`, so
it takes 14c.

## Weapon fields and their card mirrors

| Effect | Weapon field | Card field | Copies on several cards |
| --- | --- | --- | --- |
| Slayer bonus by monster name, key or type | `bonus_vs` (x multiplier) | `card_bonus_vs` (x multiplier) | multiply |
| Bonus against a stunned monster | `bonus_vs_stunned` (x multiplier) | `card_bonus_vs_stunned` (x multiplier) | multiply |

## Worked examples

Values are illustrative.

**Gladius melee hit on a stunned monster.** The Gladius has `bonus_vs_stunned:
1.5`. The collection holds the Grandfather Clock Card (`card_bonus_vs_stunned:
1.25`) and the Masked Serpent Dancer Card (`card_melee_dmg_pct: 20`). After armor
the hit has 60 physical normal damage.

| Step | Calculation | Normal damage |
| --- | --- | --- |
| 14a | no `bonus_vs` on the Gladius | 60 |
| 14b | round(60 x 1.5) | 90 |
| 14c | round(90 x 1.25) | 113 |
| 14d | 113 x 120 / 100, rounded down | 135 |
| 15 | physical resistance 0, no soak | 135 |

The same hit on a monster that is not stunned lands 60 x 120 / 100 = 72.

**Fire Bolt on a monster with fire resistance 50 and five Tinder stacks.** The
monster has no armor and is stunned; the Grandfather Clock Card is collected;
the caster has no resistance pierce. The spell packet carries 100 fire normal
damage.

| Step | Calculation | Fire damage |
| --- | --- | --- |
| 14a, 14b, 14d | spells skip the weapon and melee steps | 100 |
| 14c | round(100 x 1.25) | 125 |
| 15, resistance | 125 x (100 - 50) / 100, rounded down | 62 |
| 15, Tinder | 62 x (100 + 25) / 100, rounded down | 77 |

A monster immune to fire (resistance 100) takes 0: Tinder multiplies what
resistance lets through.

## Known inconsistencies

This describes the code as it is; changing it moves numbers.

- Steps 14a to 14d round separately: 14a and 14c round to nearest and raise a
  result below 1 to 1, 14b rounds to nearest, 14d rounds down.
