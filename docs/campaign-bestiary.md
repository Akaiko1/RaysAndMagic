# Hard and Impossible monster rules

Normal keeps its existing combat rules. The [campaign roster](campaign-roster.md)
lists each enemy's moves, native constraints, placement and effect in both
modes. This page defines each shared move once. Use the same assignment
for every independent hostile appearance of that monster. Health, armor,
speed or a name alone cannot determine whether a monster can protect,
shoot, leap or heal.

- **43** independent enemy types use at least one new attack or cast.
- **32** use upgrades to existing actions alone.
- **3** combine a native upgrade with a reaction or band bonus.
- **15 bosses** have a separate HP rule. Three also test a shared cast.
- **18 other definitions** have no independent campaign change.

The design gives an equipped party reasons to prioritize a target. A
hunter leaps before contact. A Revenant protects a Lich. A marked tile
offers a choice between moving and finishing the caster. An enemy with
an existing jump, attack sequence or warning keeps that sequence.

## Terms and abbreviations

| Term | Meaning |
| --- | --- |
| AC | Armor class: an actor's armor rating. |
| AI | Artificial intelligence: the code that picks a monster's next action. |
| FX | Effects: what an action draws. |
| HP | Hit points. |
| ID | Identifier: the key that names one actor. |
| pp | Percentage points: 25% raised by 10 pp is 35%. |
| XP | Experience points. |

## Choosing an action

**A monster keeps its own decisions. Difficulty can spend only the
share that would normally produce a basic attack or a normal approach.**
Use named actions and a fixed percentage for each group. Within a group,
split that percentage by relative weight. A third or fourth move needs
no new slot, priority branch or reroll. Normal keeps the current order,
timing, fallback behavior and random draws.

### What can compete

| Event | Treatment | Current examples |
| --- | --- | --- |
| Script, ongoing warning or forced action | Keep the current owner and timing. No difficulty roll on that event. | Boss waves, summon, phase shift, telegraph start or release, native pounce |
| Whole attack | Respect the native commitment and number of swings it costs. | [Boss spellbook](../internal/game/boss_spellbook.go), jams |
| Companion effect | Keep its own trigger, never buy another action with it. | [Party root and rear blink](../internal/game/monster_party_abilities.go), [Judgment and Toll](../internal/game/boss_accounts.go) |
| Strike replacement | Resolve in the native order. Only an open basic result can take a difficulty replacement. | Ally heal, Death Knell, Soul Drain, breath, Piercing Shot |
| Quick or Cast | Compete inside the difficulty move group. | Rend, Arc, Take Aim |
| Native upgrade | Change a named property of the existing move at its own trigger. No new ticket. | Surge, Venom, Mending, Deep Toll |
| Passive, reaction or on-hit effect | Keep its event, including the original target and defense checks. | Swarm, Sacrifice, Avenge, poison, dispel |

Judgment can accompany a blow. Toll can spend it. Neither belongs in
the random list. A committed native action, including a real blink or
root, precludes a new difficulty move on that action. Leave its other
native effects intact. Excluded actors and attacks against other monsters
keep the existing rules.

### Weights

Read the percentages **inside the open basic share**. Apply the
[elite opener](#opening-and-pressure-limits) separately. The signature
is the one chosen at birth, never a new draw among all eight spells.

| Profile | Keep basic | Shared moves | Signature |
| --- | ---: | ---: | ---: |
| Normal | 100% | 0% | 0% |
| Hard | 60% | 40% | 0% |
| Impossible | 40% | 60% | 0% |
| Hard elite with a ready signature after its opener | 45% | 40% | 15% |
| Impossible elite with a ready signature after its opener | 30% | 45% | 25% |

Before the opener, during signature recovery and on approach decisions,
an elite uses the regular profile of its difficulty. This keeps its ordinary
moves as frequent as a regular's during recovery. A ready signature that fails
a range, target, warning or team limit gives its share to basic. Never
change profiles after drawing. With no shared moves, their entire budget
stays basic. With native upgrades alone, the split between basic and
signature is 85/15 on Hard and 75/25 on Impossible.

A move's absolute probability is the product of the open share, the
group share and its weight divided by the group's total weight.
Weights belong to named references, independent of list position. The
starting pairs below reproduce the original two-move proposals. The
first name in each pair uses the lead profile, the second the support
profile. A sole move takes its entire group. Future assignments may
specify any positive integer weight per profile.

| Weight reference | Hard (including elite) | Impossible | Impossible elite ready |
| --- | ---: | ---: | ---: |
| Lead | 5 | 7 | 5 |
| Support | 3 | 5 | 4 |

| Lead move | Paired support moves in the initial roster |
| --- | --- |
| Pounce | Hunting Cry or Rend |
| Entangle | Rend or Crushing Blow |
| Split Shot | Take Aim |
| Arc | Take Aim or Life Tap |
| Shield Breaker | Shockwave or Follow Through |
| Volley | Rend |

**A future third move.** An injured Lich at legal casting range with
two targets can use Arc and Life Tap. Adding a hypothetical third spell
with weight 3 in the Impossible profile gives the following results.
The signature is outside this group. The example grants no new spell.

| Situation | Basic | Arc | Life Tap | Third spell | Signature |
| --- | ---: | ---: | ---: | ---: | ---: |
| Hard, weights 5 and 3 | 60% | 25% | 15% | 0% | 0% |
| Impossible, weights 7 and 5 | 40% | 35% | 25% | 0% | 0% |
| Impossible, weights 7, 5 and 3 | 40% | 28% | 20% | 12% | 0% |
| Same three, Lich at full HP | 60% | 28% | 0% | 12% | 0% |
| Elite ready, weights 5, 4 and 3 | 30% | 18.75% | 15% | 11.25% | 25% |

### What happens on a roll

1. Check life, allegiance, legal targets, line of attack, action readiness,
   jam, scripts and a pending release at their current boundaries. An
   opening announcement cannot displace a native action. An announced cast
   comes first in its turn: its caster starts no native telegraph until the
   cast is released or lost. An interrupted or missed release never opens
   another roll.
2. At a real decision, distinguish a normal approach from a strike.
   A voluntary approach within a move's reach can substitute Pounce,
   Hunting Cry, Volley, Entangle or Shockwave if assigned.
   No roll on patrol, pathfinding ticks, forced movement or a walk
   outside every assigned approach range. Restrict repeat signatures
   to attack choices. An unavailable approach option becomes normal
   movement. Apply the same pool weights in both contexts. A melee-only
   move on approach yields movement, retaining the other moves' odds.
3. Use the first committed attack's **first strike only** or the first
   qualifying approach, whichever comes first. Spend the opportunity
   even if a native special wins or a selected option is blocked.
   Later swings keep every native roll. A second enemy pass, closing
   to melee within the same round and a mode switch never grant another
   chance. A full party round is three real-time seconds for this limit.
4. Preserve the current [per-strike resolution](../internal/game/combat.go).
   A successful heal spends the strike. With no legal patient its
   existing check falls through. A Bell action that selected an unavailable
   spell ends in a **locked** Dark Whisper. A naturally selected Dark
   Whisper is **open**. Keep this distinction until the action is committed.
5. On an open result make one weighted difficulty choice, including basic.
   Assign shares before checking individual move cooldowns, targets,
   ranges and team limits. Redirect
   a blocked share directly to the corresponding basic behavior. Never
   normalize the survivors or repeat a native roll. A stunned caster
   or vanished target cannot create an illegal fallback hit.
6. Commit once. Quick spends one swing or one approach. Cast spends the
   whole attack to warn and another to release
   ([telegraphs and turns](telegraphs.md)). Never start a full cast
   midway through a burst. Keep the [attack ledger](../internal/game/monster_attack_commit.go),
   fractional swing credit, real-time recovery and reactions. Pay
   personal cooldowns at commitment, including canceled casts. Quick
   takes two rounds, Cast three and signature four. One-use moves stay
   spent. Impacts, secondary targets and field ticks open no decisions.
   Never multiply a roll by attack speed. For a new whole-action cast
   on a fast actor, pay the attacks that action would have consumed in
   both modes, using the [spellbook precedent](../internal/game/boss_spellbook.go).
   A hit bonus never pays a whole action.

### Native compatibility

- Keep the [ordered attack checks](../internal/game/monster_party_attacks.go)
  for existing content. Two successive independent chances of 30% and
  20% would yield 30%, 14% and 56% basic when both are legal. Raising
  the first to 40% would cut the second to 12%. Report that impact
  whenever tuning a legacy chain. Preserve the original random
  sequence on Normal. Never evaluate a native attack twice for the preview
  and the live hit.
- Give new native skills a named trigger and an explicit funding source.
  A fixed native chance reserves a specified percentage of the full
  choice, taken from the open basic share. Reject an overdraw.
  A weighted native group instead divides a fixed reserve among its
  members. For example a 30% native reserve with weights 2 and 1 gives
  20% and 10%. Adding weight 3 gives 10%, 5% and 15%. In both versions
  the open 70% still funds the same difficulty choices. No automatic
  dilution of fixed native chances. Ordered legacy checks remain explicit.
- Choose one applicable HP or phase profile before drawing. Do not merge
  overlapping profiles. A general [telegraph](../internal/game/monster_telegraphs.go)
  already starts when eligible. A [Bell telegraph](../internal/game/bell_wraith.go)
  starts from the attack table. Give each move a single owner. The
  current Bell profile excludes ally healing and attack-triggered party
  hits. A combined future profile must explicitly replace that ownership.
- Apply native upgrades once at their named trigger. Increase chances
  in percentage points, capped at 100%. Keep later swings at base odds.
  A first eligible poison roll is an impact event, separate from the
  first-strike decision. Preserve the [shared warning cooldown](../internal/game/shared_telegraph.go).
  Scripted or native moves never lose their chance to a difficulty cap.

### Damage and attached effects

Use the source attack band before defenses. Keep delivery, immunity,
dodge and resistance checks. New moves do not gain extra true damage,
critical rolls, random elemental conversion or chained attacks.
Keep native payloads on native upgrades. A move's legality follows the
current [delivery rules](../internal/monster/monster_ai.go). An
adjacent knife thrower uses melee. A point-blank ship guard can shoot.
A silenced actor makes none of these moves and loses its warning. Silence
leaves a native leap, root or blink behind the party alone, as on Normal.
Round new amounts to nearest, halves up. When two new bonuses compete on a
hit, use the larger and consume the applicable charges. Duplicate marks,
links and tethers never stack. A reaction may arm once per actor per round.

A replacement defaults to no inherited effects. Permit a named on-hit
effect on the original primary target only when replacing a legal hit
of the corresponding delivery. Pick that target before spreading damage.
Keep normal proc order, Forewarning, immunity and hit requirements.
Never transfer a missed primary roll to another hero. The current
exceptions use the same rule for any matching ability pair.

| Replacement | Allowed native effect | Excluded |
| --- | --- | --- |
| Shield Breaker in melee | Poison | The later attack benefiting from the armor break gains no poison from it |
| Shockwave replacing a contact swing | Poison on one primary hero | Other heroes and a wave used while approaching |
| Arc replacing a projectile | Dispel on one primary hero | The bounce |

Against a Troll in contact on Impossible a wave has 60% weight and
the first Venom roll has 48% chance. If only ordinary hits could poison,
the chance before defenses would be 0.40 x 0.48 = 19.2%, below the
original 33%. With the primary rule the chance stays 48% assuming a
qualifying hit. A two-tile wave cannot poison from outside contact.

### Checks against current enemies

An elite's row is a decision after its opener, with the signature ready again.

| Decision, all indicated moves ready | Expected result |
| --- | --- |
| Elite Bell Wraith at exactly 50% HP | 40% Death Knell, 45% Dark Whisper, 15% signature |
| Same elite below half | 30% Knell, 30% Soul Drain, 30% Whisper, 10% signature |
| Same low HP, Knell blocked | 30% Drain, 60% Whisper, 10% signature. The locked 30% never enters the elite pool |
| Impossible Masked Hexer with a patient and two ranged targets | 25% heal, 45% Arc, 30% basic. No patient gives 60% Arc and 40% basic |
| Elite Vengeful Ningyo with a patient | First swing 15% heal, 38.25% Follow Through, 21.25% signature, 25.5% basic. The second swing if still owed uses only the native heal and attack checks |
| Impossible Green Dragon with two swings | First eligible breath roll 43%, second 33%. No extra roll for Surge |
| Ship Turret | Four shots in a full turn-based action. First Strike modifies one basic attack. No random promotion or extra attacks |
| Impossible Bandit at contact | Both ranged moves are blocked. The ordinary action is a melee swing |

Three ordinary wolves at three tiles each have a 25% Hard or 35%
Impossible Pounce share. With a clear approach and no prior pressure,
the chance of at least one leap is 57.8% or 72.5%. An unavailable
Hunting Cry stays movement. The estimate assumes all three can act.

### Authoring and validation

For implementation, put shared group percentages and weight presets in
[balance](../assets/balance.yaml). Reference moves by stable ID in
[monster definitions](../assets/monsters.yaml). Keep each existing
ability's native chance, school, cooldown, target and clock in its
current definition. A new reference declares the trigger, group,
weights by profile, cost, target predicate, blocked outcome, shared
lock and any inherited primary effect. Use one resolved distribution
for combat, inspection, encounter analysis and the editor. Expose both
conditional and total chances, including why a share is blocked.

Require one basic outcome per decision. Reject duplicate IDs, missing
references, conflicting owners, overlapping phases, impossible delivery
or cost combinations, incompatible effects, incomplete percentages,
nonpositive weights and an empty group with no fallback. Resolve ties
and intervals by stable ID. Calculate with unrounded weights and round
only the display. Reordering references must leave every outcome stable.
Snapshot the committed action, its cost, trigger, chosen target and
remaining timers through mode changes and restoration. Never reroll a
pending cast. Check the same choices with a third and fourth move before
shipping the first two.

## Shared moves

Counts include only independent combat definitions. Distances are tiles.
The roster names the recipients. The live values come from the campaign section of [balance.yaml](../assets/balance.yaml).

| Move | Type | Hard | Impossible | Use and response | Types |
| --- | --- | --- | --- | --- | ---: |
| Pounce | Quick | 2-3 tiles, one 100% melee hit | 2-3 tiles, one 125% melee hit | Clear path to legal contact. Spend the approach. Block the landing. Once per life. Never give to a native leaper. | 5 |
| Hunting Cry | Quick | Mark for one 150% basic hit | Mark for two 150% basic hits | Requires another engaged hunter in contact. Within 3 tiles mark a hero for 2 rounds. Hunters focus that hero when legal. Break contact or shield that hero. | 4 |
| Avenge | Reaction | Next basic hit at 140% | Next basic hit at 170% | An engaged ally dies within 3 tiles. Only the closest eligible survivor gets a charge for 2 rounds, once per round across the fight. Control it or finish the pack together. | 6 |
| Swarm | Passive | 25% HP per partner, cap 25% | 25% HP per partner, cap 50% | Only a real calm band counts. Lock the largest pre-contact count through scatter and deaths. Engage before they gather. | 6 |
| Volley | Quick | 100% + 25% per partner | 100% + 40% per partner | Within 3 tiles throw a knife (`campaign.volley_weapon`) at one hero. Count at most two other engaged Volley users within 2 tiles. Thin the cluster or step aside. | 3 |
| Sacrifice | Reaction | One direct hit within 3 tiles | One direct hit within 4 tiles | Link once per life to a ranged ally for 2 rounds. See the cover rule. Use an area attack, control or a cheap hit. | 4 |
| Shield Breaker | Quick | 120% then ignore 35% of AC | 135% then ignore 50% of AC | Melee. Retain native poison on this hit. On HP loss the next physical hit on that hero within 2 rounds uses reduced AC. | 7 |
| Rend | Quick | 135% or 165% if wounded | 150% or 190% if wounded | Melee on the usual target. Wounded means below half HP. Heal out of range of the bonus. | 7 |
| Shockwave | Quick | 40% per hero | 50% per hero | Physical burst within 2 tiles. Only a replaced melee swing can pass poison to its primary target. Use protection or distance. | 2 |
| Entangle | Quick | 70% exit hit | 110% exit hit | From up to 3 tiles tether one hero for 1 round. Deal 70% physical now. Voluntarily stepping costs the exit hit, then breaks the tether. Stay or disable the source. No root. | 6 |
| Crushing Blow | Cast | 220% physical | 260% physical | Melee. From contact, mark the party tile and announce one hero. The next attack lands on that hero if the party still stands there. Never starts on approach. Step off the tile or interrupt. | 1 |
| Take Aim | Cast | 220% shot | 240% shot | Announce a hero and tile. One hit at normal firing range, in its native school. Step, interrupt or break sight. | 6 |
| Split Shot | Quick | Two hits of 75% | Two hits of 85% | Requires two distinct heroes and legal ranged weapon delivery. No extra riders. Get into melee when possible. | 3 |
| Arc | Quick | 115% primary, 45% secondary | 125% primary, 55% secondary | Two living heroes in legal projectile delivery. Keep native dispel on the primary only. Use school resistance or interrupt. | 11 |
| Life Tap | Quick | 120% damage, return 50% | 140% damage, return 65% | Only while hurt at legal projectile range. Deal Dark to one hero and regain the stated share of actual HP lost. Guard or resist Dark. | 3 |
| Follow Through | Quick | 125% one hit | 150% one hit | Enhance one ordinary hit in its school. Later swings keep their native rolls. Break contact. | 4 |
| Ambush | Native | Landing hit at 120% | Landing hit at 140% | Only the first native landing hit. Keep cooldowns and swing counts. Block the landing. | 3 |
| Venom | Native | Poison chance +8 pp | Poison chance +15 pp | Only on the first eligible native poison roll each round. Duration and immunity stay intact. Use poison protection. | 5 |
| Surge | Native | Attack spell chance +5 pp | Attack spell chance +10 pp | First eligible attack-triggered group spell roll per round. Keep the native element, resist pierce, damage and riders. Prepare the matching resistance. | 9 |
| Sharpshooter | Native | Piercing Shot chance +7 pp | Piercing Shot chance +15 pp | First eligible native two-target shot roll each round. No third target or bonus damage. Use cover. | 2 |
| Channel | Native | Initial damage x1.10 | Initial damage x1.20 | Strengthen only the initial normal damage of the existing warning. Keep timing, control and field ticks. Evade its actual shape. | 15 |
| Reinforce | Native | Flat soak per hit x1.25 | Flat soak per hit x1.50 | Affects only the existing shield on a legal ally. No second shield. Separate them or interrupt. | 1 |
| Mending | Native | First ally heal x1.25 | First ally heal x1.50 | First successful native heal per round on another independent regular. No larger self or boss heal. Interrupt or separate. | 2 |
| Deep Toll | Native | Drain 135%, Whisper 110% | Drain 150%, Whisper 120% | Normal damage only on the drain and fallback bolt in a Bell Actions profile. Keep the original weights, healing fraction and shared warning. Resist Dark or dodge the mark. | 1 |
| First Strike | Native | First basic attack x1.35 | First basic attack x1.60 | One enhanced basic attack per round, spent on a dodge too. Same number of attacks, control and true damage rolls. Interrupt the burst. | 4 |
| Lock On | Reaction | Next basic hit +35% | Next basic hit +60% | After a basic shot, mark the party tile. After a full round there in sight, enhance the next basic shot. Clear on movement or broken sight. Skip during a root or on a blink action. Once per round. | 5 |
| Ground Break | Boss cast | One opener at 80% per hero | 80% per hero, repeat after 4 rounds | Physical hit on the party tile within 5 tiles after the mandatory summon. Step away. A repeat uses an action to warn and one to release. | 3 |

## Sacrifice

When already engaged, protect the nearest engaged regular with a
projectile in range and clear sight. Use stable spawn identity for ties.
A bodyguard and its partner can each form one link per life. Show it
before any attack is redirected. Intercept the next direct single-target
damaging hit at impact, even on a dodge. Resolve defenses, execute and
kill credit on the actual recipient once. No chains or reverse cover.
Area attacks, ongoing damage and pure control bypass the link. Cancel
when range, sight, allegiance or ability to act is lost. A boss, summon,
neutral, objective or party-controlled actor cannot join a link.
Keep hero Sacrifice intact.

## Regular enemies and Swarm

Enemies gain 20% HP and 10% attack damage on Hard or 35% HP and 25%
attack damage on Impossible, elites and the ship's guns included.
Round each end of the current encounter's damage band to the nearest
integer, halves up. Keep the original damage when fighting for the party.
Shields and separate true damage retain their own rules. Enemies a boss
calls, scripted waves included, gain the same HP and attack, but no moves
and no rank. The party's own summons gain nothing. Bosses use the separate
HP curve below.

Use the largest HP bonus once. Two calm 50 HP goblins on Impossible
keep 68 HP each because Swarm offers only 25%. With three the 50%
Swarm bonus wins and each has 75 HP.

Count only actual [calm band](../internal/game/monster_banding.go)
partners for Swarm. Use the highest size before first damage, contact
or scatter, including the opening hit. Keep the HP through deaths and
scatter. Rejoining never adds HP or heals. Three 50 HP goblins each
have 63 on Hard and 75 on Impossible. Volley counts live nearby throwers
instead. A named trial pair has shared aggro but receives no Swarm.

For Hunting Cry, other Cry users in legal contact are partners, including
different species. A wall, stun or transit excludes an attacker. Never
wait to assemble a group. All pounces share the existing clear-path,
landing and attack-post rules. A new Pounce grants one hit. A native
landing uses [its turn action](../internal/game/combat_turnbased.go)
or [real-time strike](../internal/game/monster_attack_commit.go). Only
the first hit gets Ambush.

## Opening and pressure limits

- When an engaged elite or eligible boss first sees the party
  within 5 tiles, announce its signature or boss opener, if legal. Respect
  hostility, combat activation, scripted phases and the shared limits.
  No detection through walls, hidden casting or free hit on aggro. An
  opening warning waits for no attack roll and spends no swings. In turn-based
  play it comes before the enemies act, and the caster stands that turn out.
  Its release replaces the whole next turn, as with any
  [telegraph](telegraphs.md). Spend the opener on announcement,
  even if canceled. If blocked, keep fighting normally and defer the opener.
  Until announced, an elite uses ordinary weights for its difficulty.
- Give a full player turn after control returns, or `combat.telegraph_seconds`
  of `assets/balance.yaml` in real time, to answer any new warning. Every
  native marked strike uses the same length. Freeze the target or marked cells
  on announcement.
  The caster neither walks nor strikes until the release; a tether binds only
  its hero.
  Recheck life, hostility, range, sight and cast legality at release.
  Disable, interrupt, kill or convert the caster to cancel. No retarget,
  catch-up shot or fresh attack on a missed release. Cancel if the caster
  cannot release on its next eligible action after the warning.
  In the Classic turn style a release and a move on the approach show their
  swing first, as every attack does. An enemy that falls in the swing does
  not strike.
- Across all enemies fighting this party, allow **two new moves on Hard
  or three on Impossible per round**, with at most one or two respectively
  using the same new move. Charge on commitment, including openings, never on
  release. Signature and boss casts use only the overall limit. Normal attacks
  and native skills keep their own action limits. Each native area or
  control action reduces remaining room for new moves by one, down to
  zero, regardless of hits or targets. Mixed packs and extra enemy
  passes share these budgets. Use stable action order for ties.
- Allow one new offensive warning or tether at a time across species.
  Leave one complete round free of new warnings and tethers after it ends.
  Give the boss priority over elites, then regulars. Reserve the next
  opening for the highest pending priority. Losing the caster immediately
  frees the slot but keeps the recovery round. No new pressure warning
  or tether during a native ground warning or persistent danger on the
  party tile. An incoming native danger cancels a conflicting new effect.
  Keep native timing intact. Count Quick, Cast, signature and boss starts
  against the budget. Reactions and passive effects never add an action.
- Never force a step into blocked terrain. If no legal safe tile exists,
  do not start a tile warning. Cancel a new tile warning if native
  control removes all opportunity to step before it releases. A hero
  mark travels with the hero. A tile
  mark stays on its original cells. The four heroes occupy one tile and
  stepping can end the entire turn. An attack followed by a step can grant
  enemies an extra pass, which must not skip the response window.

## Elites

There are two sources of elite rank on Impossible. An authored elite
has the existing definition flag. A difficulty elite is an ordinary
spawn selected for promotion. Save the source with the individual
monster. Both get the combat package once. Only a promoted monster
gets the [color-matched reflection](#difficulty-elite-reflection).

Keep the base name, monster key, faction, quest credit, original AI,
XP and loot table. Show the rank and signature on inspection. No extra bodies.

**Loot.** Roll every line of the table as for any enemy. Then pick one line
that gave nothing at random and roll it once more at its own chance
(`rank.loot_rerolls`). A certain drop never comes twice and a relic keeps its
one roll. Theft from an elite follows the same rule.

| Setting | Normal | Hard | Impossible |
| --- | --- | --- | --- |
| Authored elite | Current behavior | Regular HP and attack bonus, native traits and shared moves, no rank | Guaranteed elite, outside the promotion pool |
| Difficulty elite | None | One in eight from monster level 5 | One in five from level 1 |
| Combat package | None | +25% base HP, +10% attack damage, 25% reserve and one signature | +50% base HP, +25% attack damage, 50% reserve and one signature |
| Reflection and circling lights | None | Promoted individuals only | Promoted individuals only |

**Selection.** Resolve rank at birth, before combat. A batch is the actual
new population of a home region or dungeon, a real respawn, a phase pack
or one other spawn event. Use the same rule for split and stitched worlds.
Count only new mobile, independent campaign enemies without the elite
flag. A quest or encounter can supply such enemies. Exclude bosses,
stationary weapons, objectives, noncombatants, champions, summons and
scripted waves. Keep the original hostility gates.

For each full quota of ordinary candidates, promote one. The remainder
adds one promotion with probability equal to the remainder divided by
the quota. Use the current encounter level after adventure scaling.
Authored elites neither consume a slot nor receive another roll. Use a
stable campaign seed and spawn identities to select without replacement.
Prefer placements farther from both authored elites and earlier selections.
Never move a spawn to spread the ranks. Do not reroll on a pull, a merged
fight or a reload. Keep the existing shared limit on dangerous warnings.

On Hard the castle's 23 eligible regulars yield two promotions and an
87.5% chance of a third. On Impossible the same group gets four promotions
and a 60% chance of a fifth, in addition to eight authored elites. See the
[first-placement counts](campaign-roster.md#impossible-elite-counts-on-first-placement)
for all 28 maps.

**Opening reserve.** Take the larger of Swarm and elite HP bonuses. Add
temporary HP equal to the tier fraction of resulting max HP, rounded half up, once
at spawn. The game calls it a shield and shows it before the first hit. Damage after existing defenses,
including typed true damage, spends temporary HP first. Excess reaches
red HP. This is extra health, with no new resistance, hit cap, immunity
or reset. Only red HP loss counts for healing from damage and thresholds.
No change to direct kills, the eligibility of Disintegrate, execute or
Burning. The first actual attack, on the party or on a creature, the first
quick skill or spell release removes any remainder. A step, warning, interruption or retreat never consumes
or refreshes the reserve.

**One signature per elite.** Draw once at spawn with equal probability
(12.5% each). All are casts. All use clear sight within 5 tiles. If a
signature needs a line that cannot fit, keep the same signature and
continue ordinary behavior until legal. Save the selection. A focused
kill before release is a successful answer.

The table gives Impossible power. On Hard use 85% of each damage value,
rounding halves up. War Cry scales only the bonus above 100%. Control
durations, healing reduction and armor penetration keep their own values.

| Signature | Warning and release | Response |
| --- | --- | --- |
| Rupture | Mark the party tile. Deal 105% Earth to each hero on it. | Step once or use Earth resistance. |
| Blood Tithe | Mark one hero. Deal 170% Dark and restore 100% of actual HP lost to the caster. | Break sight or shield that hero. A step in sight is insufficient. |
| Crossfire | Mark the party tile and adjacent tiles along the dominant attack axis. Each hero there takes 90% Air once. | Sidestep, break sight or defend. Require an open side tile. |
| Sunder | Mark one hero. Deal 180% physical. On HP loss, ignore half that hero's armor for the next two physical hits within 2 rounds. | Guard that hero or interrupt before the breach. |
| Reprisal | Mark one hero. Deal 100% Fire to that hero plus 45% for each direct attack action against the elite during the warning, up to three. | Commit to the kill, use control or switch targets. Count a volley once. |
| Blackout | Mark the party tile. Each hero there takes 65% Mind. Each hero losing HP receives half healing for 2 rounds. | Heal before impact or vacate the tile. |
| Soul Chain | Mark up to two different heroes for 135% Spirit each. A lost target's share vanishes. | Protect the marked heroes, break sight or interrupt. |
| War Cry | Mark the caster and up to two nearest engaged regular allies within 3 tiles. Their next basic attacks within 2 rounds deal 175%. | Interrupt or disable the marked attackers. Spent or expired charges never transfer. |

## Difficulty elite reflection

**Visual target.** The highlight moves like the one on the Golden Thief
Bug. An elite retains its painted colors. Within its dominant color the
midtones darken into a soft trough and rise into a narrow metallic crest
tinted by the same pigment. Preserve the painted folds, darkest shadows
and silhouette. Feather the transition on the pigment side of every seam.
Lights of one hue spiral up the body, flash at different times and
vanish on death. A ward dims them and keeps its own sparks in front.

- Use the [existing travel, strike and camera phase](../internal/game/render_gold_sprite.go)
  and the band, side light and crest from the [metal material](../internal/shaders/gold_reflection.kageinc).
  Keep the Bug's gold ramp and red-eye exclusion intact. Gold reflection
  is a rendering effect and has no role in combat damage.
- Give each promotable appearance one reviewed color family covering
  its shadow, midtone and light paint. Keep it fixed across the animation.
  Choose it in the sprite's original colors, before scene lighting, hit
  flashes and other statuses. For torn fur or broken highlights, set
  `reflection_reach` beside `reflection_color` to widen the range and
  follow the surrounding paint. Compare moving frames at both distances.
- Gate the entire reflection, including the dark band, by color match
  and sprite coverage. Outside the chosen paint return the original
  pixel exactly. List nearby skin, trim or equipment colors under
  `graphics.elite_reflection.keep` in `config.yaml` to protect them.
  Keep alpha unchanged. Filter the selection with the frame at a distance
  so a bright edge cannot bleed onto other colors.
- Apply the effect per spawned monster. The same artwork can appear
  beside an ordinary copy in the same frame. Restore its promotion on
  load. The reflection lasts beyond the opening reserve and never jumps
  to a summon, a second copy or a corpse using the same art.

| Castle reference | Reflective paint | Leave untouched |
| --- | --- | --- |
| [Ashigaru Arquebusier](../assets/sprites/mobs/ashigaru_firelock_walking_r.png) | Graphite plates on chest, shoulders and shins, with a cool steel glint | Bone, red skirt, gold trim, rope, wood and muzzle flash |
| [Miyabi Ningyo](../assets/sprites/mobs/ningyo_walking_r.png) | Warm ivory kimono panels, with a pale champagne glint | Skin, hair, red leaves, lining, belt and fan |

**Visual checks.** Preview through the production renderer
on the editor's FX page, under "Monsters - Glow". Each
appearance is searchable there. Compare ordinary and promoted copies,
authored elites and the [Golden Thief Bug](../assets/sprites/mobs/golden_thief_bug_walking_l.png).
Check walk, [firing](../assets/sprites/mobs/ashigaru_firelock_attacking_r.png),
[fan movement](../assets/sprites/mobs/ningyo_attacking_r.png), camera turns,
idle, status overlays, pause, replay, death and reload at near and far
range. Compare the sprite and standee paths. Before the lights are drawn,
the reflection must leave every pixel outside the selected paint untouched,
including face, pupils, hands, transparent holes and frame edges.

## Boss health

Apply **+25% on Hard and +50% on Impossible** to all 15 bosses once after
normal level and visit scaling, rounding halves up. Scale absolute enrage
and teleport thresholds in proportion. Percent-based mechanics continue
to use the resulting max HP. No elite rank, ordinary moves, damage multiplier
or new summons. Keep scripted protections, transitions and native skills.

| Example | Normal | Hard | Impossible |
| --- | ---: | ---: | ---: |
| Golden Thief Bug | 1200 | 1500 | 1800 |
| Samurai Warlord | 1920 | 2400 | 2880 |
| Orc Warlord | 2870 | 3588 | 4305 |
| Captain Oruun | 9600 | 12000 | 14400 |

**Ground Break.** Test only on bosses with both a guaranteed first
summon and a damage enrage. These are Samurai Warlord, Jorogumo and
Orc Warlord. Wait until the gate, ward and mandatory call have resolved.
Announce the party tile at first legal contact after that point. Release
one 80% physical attack against each hero remaining there. Moving or
interrupting prevents it. On Hard, once per
life. On Impossible, repeat after 4 rounds from release or cancellation
if legal. This count is its own: other casts count from commitment. Repeats cost both a warning action and a release action. Native
phases and defenses take priority. Measure the HP change separately
before enabling this cast in trials.

A controlled example with 400 actual damage per party turn and a 15%
execute on the finishing hit takes 5, 6 and 7 turns against the Samurai
Warlord. At the previous +15% Hard setting it still took 5. This ignores
healing, missed actions and summons. An opening kill is still possible.

## Shared timing and persistence

Restore remaining time, HP fraction, locked Swarm size, rank, spent abilities and
guard links on load. Save temporary HP, cooldowns, pressure budgets,
warning ownership, frozen targets and the remaining response window.
Never reroll on disengagement, map return, mode change or control.
Suppress hostile abilities and links on allegiance change.
Genuine replacements use the same population rule. Preserve all existing
quest counts and respawn times.

Each monster names its shared moves under `challenge` in
[monsters](../assets/monsters.yaml): `fixed` for a trait or a native
upgrade, `lead` or `support` for a move that joins the roll. Write
`challenge: {}` for an enemy that gets none: on a map it keeps its Normal
HP and attack as well. The loader refuses a missing entry, an elite without
moves, an unknown move and a move the monster cannot deliver. `reflection_color` is required exactly for the enemies that can
be promoted. Tuning lives in the `campaign` section of
[balance](../assets/balance.yaml). Combat, inspection, the editor and
save restoration read the same resolved results.

## Review and playtest order

1. Forest first. Separate fresh, returning and [fully equipped parties](campaign-difficulty.md#collection-benchmarks).
   Test the wolf trio, scattered and intact goblins, one Bear, both
   Trolls, short-range knives, Fireburst and both night replacements.
2. Verify the same cover distance on a Revenant, a Dancer and the trial
   pair. Test a neutral guard, a party summon and boss wave exclusions.
   Compare both pounce modes on a Puma, an Ocelot and a Karasu Tengu.
3. Compare a four-hit Octopus and a four-shot Ship Turret. Audit native
   chances per swing, Bell actions, occupied warnings, alarm chains and
   joined fights. Save during a warning, then switch combat modes.
4. Measure all boss HP changes alone. Add the three candidate openers
   separately, then test ranks. See the [earlier trials and protocol](campaign-difficulty.md#playtest-sequence).
   The numbers on this page come from staged fights, not from a full
   playthrough.
