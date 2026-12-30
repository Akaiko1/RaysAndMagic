# Hard and Impossible monster rules

Design draft. Normal stays unchanged. The [campaign roster](campaign-roster.md)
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

## Choosing an action

Use the [Bell Wraith decision](../internal/game/bell_wraith.go) for
**Quick** and **Cast** moves. Read them in roster order, ignoring all
other types. These are shares of the first eligible ordinary action per
round. A quick move replaces one ordinary strike. A warned cast takes
an action to warn and another to release. The [opening rule](#opening-and-pressure-limits)
is the sole exception.

| State | If two active moves, A / B | If one, A | Signature | Ordinary when active moves exist |
| --- | ---: | ---: | ---: | ---: |
| Hard | 25% / 15% | 40% | 0% | 60% |
| Impossible | 35% / 25% | 60% | 0% | 40% |
| Impossible elite after opening | 25% / 20% | 45% | 25% | 30% |

- With no active replacement, ordinary actions stay ordinary. After
  its opener such an elite puts 25% into its signature and keeps 75%.
  A blocked move gives its entire share to ordinary behavior. Never
  reroll. On approach, ordinary behavior is the usual movement.
- Respect scripted phases and a pending release first. Keep the native
  [attack selection](../internal/game/combat.go), including native heals,
  pounces, telegraphs and specials. A committed native move and its
  fallback cannot turn into a second special. If a native chance simply
  misses, the ordinary branch may be divided as above. Preserve jammed
  actions, remaining attacks, fractional swing credit and summon turns.
- Once per round means one full party round or 3 real-time seconds.
  Quick moves have a two-round personal cooldown, casts three rounds
  and signatures four, from commitment. A one-use move stays spent.
  Extra passes and individual projectiles give no additional new rolls.
  An approach choice and a subsequent contact choice share that limit.
- A percentage hit uses the attacker's own normal damage band before
  defenses. Unless specified, keep the delivery and school of the
  replaced hit. No bonus crit, true component, riders, chained procs
  or random elemental conversion on new moves. A native upgrade edits
  only its named property, keeping original delivery, riders, true
  component and per-target defense resolution. Round new amounts to
  nearest, halves up. A change in pp adds percentage points, capped at
  100%. Never stack two new damage bonuses on one hit. Use the larger
  and consume both applicable charges.
- A projectile move requires legal projectile delivery at that moment.
  A knife thrower in adjacent melee loses its ranged options. A ship
  guard can still shoot at close range. [Native strike selection](../internal/monster/monster_ai.go)
  and line of attack apply. A caster who is silenced cannot gain a
  replacement spell. Keep the hero, tile, range and school visible.
- Native improvements apply only to the first qualifying opportunity
  each round unless tied to a specific release. A native area or
  control action counts against available new pressure for the round
  but is never denied by a full budget. A reaction can arm once per
  actor per round. Duplicate marks, tethers or links never stack.

**Church check.** At or above half HP the Wraith still rolls 40% Death
Knell and 60% Dark Whisper. Below half, it rolls 30% Death Knell, 30%
Soul Drain and 40% Dark Whisper. Deep Toll adjusts damage only. An elite
with its opener spent can take 10 points of that last 40 for a ready
signature. A failed Knell always returns its whole share to Whisper.
Keep the existing [shared field and recovery](../internal/game/shared_telegraph.go).

**Forest check.** Three non-elite wolves, each at three tiles with a
clear approach, ready Pounce and no existing pressure, have a 57.8%
chance on Hard and 72.5% on Impossible of at least one leap. This is
one minus the probability all three miss A. It assumes all three can
act. A preemptive kill changes that calculation.

## Shared moves

Counts include only independent combat definitions. Distances are tiles.
The roster names the recipients. These values are proposed tuning.

| Move | Type | Hard | Impossible | Use and response | Types |
| --- | --- | --- | --- | --- | ---: |
| Pounce | Quick | 2-3 tiles, one 100% melee hit | 2-3 tiles, one 125% melee hit | Clear path to legal contact. Spend the approach. Block the landing. Once per life. Never give to a native leaper. | 5 |
| Hunting Cry | Quick | Mark for one 150% basic hit | Mark for two 150% basic hits | Requires another engaged hunter in contact. Within 3 tiles mark a hero for 2 rounds. Hunters focus that hero when legal. Break contact or shield that hero. | 4 |
| Avenge | Reaction | Next basic hit at 140% | Next basic hit at 170% | An engaged ally dies within 3 tiles. Only the closest eligible survivor gets a charge for 2 rounds, once per round across the fight. Control it or finish the pack together. | 6 |
| Swarm | Passive | 25% HP per partner, cap 25% | 25% HP per partner, cap 50% | Only a real calm band counts. Lock the largest pre-contact count through scatter and deaths. Engage before they gather. | 6 |
| Volley | Quick | 100% + 25% per partner | 100% + 40% per partner | Within 3 tiles throw at one hero. Count at most two other engaged Volley users within 2 tiles. Thin the cluster. | 3 |
| Sacrifice | Reaction | One direct hit within 3 tiles | One direct hit within 4 tiles | Link once per life to a ranged ally for 2 rounds. See the cover rule. Use an area attack, control or a cheap hit. | 4 |
| Shield Breaker | Quick | 120% then ignore 35% of AC | 135% then ignore 50% of AC | Strike in melee. On HP loss the next physical hit on that hero within 2 rounds uses reduced AC. Protect the exposed hero. | 7 |
| Rend | Quick | 135% or 165% if wounded | 150% or 190% if wounded | Melee on the usual target. Wounded means below half HP. Heal out of range of the bonus. | 7 |
| Shockwave | Quick | 40% per hero | 50% per hero | Physical burst within 2 tiles. Use physical protection or distance. No status rolls. | 2 |
| Entangle | Quick | 70% exit hit | 110% exit hit | From up to 3 tiles tether one hero for 1 round. Deal 70% physical now. Voluntarily stepping costs the exit hit, then breaks the tether. Stay or disable the source. No root. | 6 |
| Crushing Blow | Cast | 220% physical | 260% physical | Mark the party tile within 3 tiles. Hit one announced hero there. Move or interrupt. | 1 |
| Take Aim | Cast | 220% shot | 240% shot | Announce a hero and tile. One hit at normal firing range, in its native school. Step, interrupt or break sight. | 6 |
| Split Shot | Quick | Two hits of 75% | Two hits of 85% | Requires two distinct heroes and legal ranged weapon delivery. No extra riders. Get into melee when possible. | 3 |
| Arc | Quick | 115% primary, 45% secondary | 125% primary, 55% secondary | Spell in the shooter's school with two distinct living targets. Only at legal projectile range. Use school resistance, cover or interrupt. | 11 |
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
| Sustained Fire | Native | First basic hit x1.35 | First basic hit x1.60 | One enhanced basic hit per round. Same number of attacks, control and true damage rolls. Interrupt the burst. | 4 |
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

## Pack movement and Swarm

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
  opening warning is free to announce. Its release replaces the first
  eligible attack after the response window. Spend the opener on announcement,
  even if canceled. If blocked, keep fighting normally and defer the opener.
  Until announced, an elite uses ordinary Impossible weights.
- Give a full player turn after control returns or 3 seconds in real time
  to answer any new warning. Freeze the target or marked cells on announcement.
  Recheck life, hostility, range, sight and cast legality at release.
  Disable, interrupt, kill or convert the caster to cancel. No retarget,
  catch-up shot or fresh attack on a missed release. Cancel if the caster
  cannot release on its next eligible action after the warning.
- Across all enemies fighting this party, allow **two new moves on Hard
  or three on Impossible per round**, with at most one or two respectively
  using the same new move. Charge on commitment, including openings, never on
  release. Signature and boss casts use only the overall limit. Normal attacks
  and native skills keep their action limits. Mixed packs and extra enemy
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
  control removes all opportunity to step before it releases. A hero mark travels with the hero. A tile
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
XP and loot. Show the rank and signature on inspection. No extra bodies.

| Setting | Normal | Hard | Impossible |
| --- | --- | --- | --- |
| Authored elite | Current behavior | Regular Hard rule | Guaranteed elite, outside the promotion pool |
| Difficulty elite | None | None | One promotion per five eligible ordinary spawns on average |
| Combat package | None | None | +50% base HP, temporary reserve and one signature |
| New reflection | None | None | Promoted individuals only |

**Selection.** Resolve rank at birth, before combat. A batch is the actual
new population of a home region or dungeon, a real respawn, a phase pack
or one other spawn event. Use the same rule for split and stitched worlds.
Count only new mobile, independent campaign enemies without the elite
flag. A quest or encounter can supply such enemies. Exclude bosses,
stationary weapons, objectives, noncombatants, champions, summons and
scripted waves. Keep the original hostility gates.

For each full five ordinary candidates, promote one. The remainder adds
one promotion with probability equal to the remainder divided by five.
Authored elites neither consume a slot nor receive another roll. Use a
stable campaign seed and spawn identities to select without replacement.
Prefer placements farther from both authored elites and earlier selections.
Never move a spawn to spread the ranks. Do not reroll on a pull, a merged
fight or a reload. Keep the existing shared limit on dangerous warnings.

A group with eight authored elites and 23 ordinary candidates gets four
additional elites and a 60% chance of a fifth. See the
[first-placement counts](campaign-roster.md#impossible-elite-counts-on-first-placement)
for all 28 maps.

**Opening reserve.** Take the larger of Swarm and elite HP bonuses. Add
temporary HP equal to half the resulting max HP, rounded half up, once
at spawn. Show it before the first hit. Damage after existing defenses,
including typed true damage, spends temporary HP first. Excess reaches
red HP. This is extra health, with no new resistance, hit cap, immunity
or reset. Only red HP loss counts for healing from damage and thresholds.
No change to direct kills, the eligibility of Disintegrate, execute or
Burning. Remove any remainder after the first actual attack, quick skill
or spell release. A step, warning, interruption or retreat never consumes
or refreshes the reserve.

**One signature per elite.** Draw once at spawn with equal probability
(12.5% each). All are casts. All use clear sight within 5 tiles. If a
signature needs a line that cannot fit, keep the same signature and
continue ordinary behavior until legal. Save the selection. A focused
kill before release is a successful answer.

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
and silhouette. No full-body tint, outline, aura or independent pulse.

- Use the [existing travel, strike and camera phase](../internal/game/render_gold_sprite.go)
  and the band, side light and crest from the [metal material](../internal/shaders/gold_reflection.kageinc).
  Keep the Bug's gold ramp and red-eye exclusion intact. Gold reflection
  is a rendering effect and has no role in combat damage.
- Give each promotable appearance one reviewed color family covering
  its shadow, midtone and light paint. Keep it fixed across the animation.
  Choose it in the sprite's original colors, before scene lighting, hit
  flashes and other statuses. Use a tight neutral range for gray or
  near-black materials. Avoid choosing a different color on each frame.
- Gate the entire reflection, including the dark band, by color match
  and sprite coverage. Outside the chosen paint return the original
  pixel exactly. Where skin, bone or equipment shares the same palette,
  restrict the match to the intended surface with an exclusion mask.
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

**Acceptance when implemented.** Preview through the production renderer
in the existing FX monster group. Make "Elite Reflection" and each
appearance searchable there. Compare ordinary and promoted copies,
authored elites and the [Golden Thief Bug](../assets/sprites/mobs/golden_thief_bug_walking_l.png).
Check walk, [firing](../assets/sprites/mobs/ashigaru_firelock_attacking_r.png),
[fan movement](../assets/sprites/mobs/ningyo_attacking_r.png), camera turns,
idle, status overlays, pause, replay, death and reload at near and far
range. Compare the sprite and standee paths. With the same pose and
lighting, every pixel outside the selection must match the ordinary
copy, including face, pupils, hands, transparent holes and frame edges.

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
if legal. Repeats cost both a warning action and a release action. Native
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

If implemented, let each monster reference shared moves in its definition.
Require delivery and trigger compatibility at load time. Put tuning in
one validated campaign difficulty section of
[balance](../assets/balance.yaml). Use the same resolved results in combat,
inspection, editor previews and save restoration. This draft and the
catalog export are for review only.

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
   These recommendations have not been playtested.
