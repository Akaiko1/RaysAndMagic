# Campaign difficulty

Design proposal. [Universal monster rules](campaign-bestiary.md) owns
the action tables, timing, rank selection and boss tuning. Encounters
below are test cases. No changes to the current game.

## Campaign rules

| Rule | Normal | Hard | Impossible |
| --- | --- | --- | --- |
| Regular enemies | Current | Shared moves or native upgrades by enemy | Stronger variants, higher action limits |
| Elites | Current | No promotions | Authored elites plus separate promotions. Only promoted enemies gain the reflection |
| Bosses | Current | Extra HP, three candidates for a cast | More HP, repeats on the same three |
| XP, gold, food, drops and respawn times | Current | Current | Current |

Choose difficulty when starting a campaign. Keep it in the save and use
Normal for saves predating difficulty. Keep combat mode independent. Track
scores by difficulty and, later, by NG+ cycle. Leave the shared campaign
stash available. Include fresh parties and stash-equipped parties as separate
playtest groups. The roguelike has its own collection.

For the prototype, recognize a first clear with a difficulty record. Review
one-time cosmetic rewards after the fights work. Five starting rations buy
five field rests today. A cost of two or three would cut that to two or one.
At the tavern a rest costs 25 gold and five rations cost 250. Increasing food
costs would reward return trips and waiting for regeneration. Extra rolls on
every kill would favor farming respawns and exporting gear through the stash.

## Collection benchmarks

Balance Hard for a returning party and Impossible for a deliberately
equipped party. Keep the opening route playable before collection access.
Never inspect equipped items to scale an encounter. Strong equipment should
still win fights faster. Test actual gear and cards together.

The [shared stash](../internal/stash/stash.go) can hold four copies of
each eligible legendary in its showcase and four of each card in its
binder. These are storage capacities. Withdraw [collection items](../internal/game/stash_collection.go),
meet equipment requirements and put cards in the party's [eight active slots](../internal/game/cards.go).
Stored cards grant no passive bonus. The following are controlled loadouts
using [card values](../assets/items.yaml) and [weapons](../assets/weapons.yaml),
not a claim about any particular save.

| Party setup | Benchmark | What to check |
| --- | --- | --- |
| Fresh party | Starter weapons and empty card slots | First contact before stash access, risk to a wounded party |
| Returning melee | Wyrmcleaver and four Samurai Cards | 80 additional typed true damage on a melee hit, 108 total in the example below |
| Burst melee | Add four Masked Serpent Dancer Cards | 80% more ordinary melee damage after armor, 130 total or 180 critical |
| Ranged and durable | Tidehunter Compound Bow at 15 Accuracy, four Masked Huntress Cards and four Warlord Idol Cards | 55 becomes 99 at launch and 73 after wolf armor without pierce. Each hero also has 100 extra max HP |
| Magic and control | Repeat with a caster party using area damage, Burning, interrupts and Disintegrate | Kills before contact, interrupted casts, loss of warning time, usefulness of a second target |

### One opening hit

Use a 76 HP wolf with AC 16 and no physical resistance. Assume a legal
novice axe user at 13 effective Might, one landed hit and no other
bonuses. Follow the [live order of damage](damage-layers.md)
and [weapon card stages](../internal/game/combat_damage.go).
The axe deals 34 + 4 = 38. Physical armor removes 26%, leaving 28.
Melee cards multiply that by 1.8 and round down to 50. Samurai adds
80 after armor for 130 total. On a critical, 76 becomes 56, then 100,
plus the same 80. True damage still respects its school.

| Target | Result from a 130 hit |
| --- | --- |
| Normal wolf | Dead |
| Previous elite with 95 HP and half normal damage | 25 + 80 = 105. Dead |
| Double base HP alone | 22 of 152 remain. The axe executes at or below 15% |
| Proposed Impossible elite at first contact | 114 HP and 57 temporary HP. The wolf has 41 HP left, above execute range. A 180 critical kills it outright |

This buys one hit, never a guaranteed turn. The second hero can finish
the elite and cancel its warning. Measure how often focusing it costs
the party an attack on another threat. The same arithmetic does not
guarantee survival against four geared attackers, a long-range opener
or a preemptive spell.

## Design review

The [review of all 111 definitions](campaign-roster.md) replaces the
earlier armor and movement cutoffs. A second review went over the combat
profiles and map counts. Its strongest objection
was the cost of replacing a multi-hit action or an existing area cast.
Aimed fire that uses two actions to do 2.4 hits is a loss on a gun
that would normally shoot eight times. Keep the burst and upgrade one
hit. Keep original odds on later swings. That review also favored one
survivor reacting to a death and limiting the boss warning to three
summoners with enrage. The design retains two active options where both
have legal windows, including the Forest wolves.

Test the finite elite reserve before considering a general first-hit
cap. A cheap area attack can strip every cap, while a high-end weapon
loses its payoff against most individual regulars. An elite killed in
two attacks has already diverted a second hero even if its cast fails.

## Playtest sequence

1. Follow the [Forest and cross-region checks](campaign-bestiary.md#review-and-playtest-order)
   in both combat modes. Include melee, ranged and caster parties, with
   and without healing. Start before storage access. Repeat after fitting
   partial and full loadouts. Compare equivalent parties and seeds.
2. Compare Normal, Hard, Impossible without promotions and Impossible
   with elites. Aim for 96 paired fights per encounter, mode and setting
   before drawing balance conclusions. Separate HP-only and full boss
   trials. Manually check Classic and Fast, an attack followed by a step,
   canceled casts, reloads and mode switches.
3. Record native attack share, available and blocked choices, casts that
   start, resolve, miss or get interrupted, kills before first action,
   attacks spent focusing elites and rounds lost to steps. For groups with new active moves, flag an average
   below one executed move per equipped pack fight. For native upgrades,
   measure eligible rolls and damage or utility gained instead. Separate deliberate
   interrupts from encounters where no move could start. If empty, try
   earlier legal contact moves before adding HP.
4. Check recognition of Sacrifice before attacking in nine of ten trials.
   Compare targeting the tank, spending a cheap shot, using an area spell
   and ignoring it. Reject a link that only lengthens fights. Check single
   and multiple attacks separately. Require a real opportunity to act
   between new hazards and no threat chains from bonus enemy passes.
5. Track wins, timeouts, high-HP knockouts, duration, HP and SP spent,
   extra boss waves and skipped phases. Verify Normal parity, both worlds,
   hostility gates, kill credit and rewards. Keep NG+ and roguelike separate.

### Promotion checks

Compare the [full castle and Lich Nexus counts](campaign-roster.md#impossible-elite-counts-on-first-placement)
before and after saving. Existing elites must keep their rank without
using the promotion quota. Confirm the [reflection](campaign-bestiary.md#difficulty-elite-reflection)
appears only on a promoted instance. Keep the same enemy count and
check the density of simultaneous cast warnings, especially in the castle
at night and during the first Warlord call.

### Guard and boss baseline

The historical trials below used older stat modifiers. None tested the
new moves, elite reserve, boss cast or full collection loadouts.

These 176 staged Normal combats help choose a test scene. A Dancer has
the armor to qualify as a tank, and a Hexer is a ranged caster. The south
gate pair is a good place to observe the same [Sacrifice](campaign-bestiary.md#sacrifice)
that can form anywhere. Test the boss separately with the global HP rule.

| Isolated encounter | Turn-based wins | Real-time wins |
| --- | ---: | ---: |
| Hexer and Dancer at the south gate | 31/32 | 31/32 |
| Huntress and Dancer on the west bank | 32/32 | 22/32 |
| Orc Warlord after the idols, with his own summons | 2/24 | 3/24 |

Each south-gate miss was a timeout. At the Warlord, the automated party
often lost to the existing encounter. Preserve his idol ward and summon
limits. Do not infer a need to change Normal from an automated run.

## What the first combat sample showed

The same six encounters were staged under four sets of numbers. Each row
has 224 turn-based fights and 224 real-time fights. A timeout counts as
unresolved. The final column counts individual hits taking a hero from
at least 80% HP to zero, across both modes.

| Test | Turn-based wins | Real-time wins | Timeouts | Hits from 80% to zero |
| --- | ---: | ---: | ---: | ---: |
| Current game | 176 | 158 | 4 | 0 |
| First Hard proposal | 162 | 135 | 2 | 4 |
| First Impossible proposal | 152 | 116 | 3 | 12 |
| Raise only the minimum hit halfway toward the maximum | 175 | 155 | 3 | 0 |

The first Hard proposal used +15% HP and +10% attack damage for regular
enemies, +10% and +5% for bosses. Impossible used +30% and +20% for regulars,
+20% and +10% for bosses. Only initial enemies changed. Enrage kept its HP
fraction. Fixed true damage, summoned units, AI and rewards were unchanged.
The minimum-only experiment did little to separate the modes. Keep all three
experiments out of the initial rules.

| Encounter | Normal wins TB / RT | First Hard TB / RT | First Impossible TB / RT | Trials per mode and rule |
| --- | ---: | ---: | ---: | ---: |
| Forest, three wolves | 8 / 8 | 8 / 6 | 8 / 3 | 8 |
| Sakura Garden, two Karasu Tengu | 32 / 23 | 31 / 22 | 31 / 20 | 32 |
| Castle, Samurai Warlord and his summons | 23 / 16 | 21 / 16 | 19 / 14 | 32 |
| Church, three Bell Wraiths | 24 / 24 | 19 / 19 | 21 / 19 | 24 |
| Belfry, two Alarm Sentries and one Grandfather Clock | 69 / 61 | 65 / 57 | 55 / 48 | 80 |
| Ship engine room, one engineer and two turrets | 20 / 26 | 18 / 15 | 18 / 12 | 48 |

Use three encounters as stress tests for the shared rules.

- In the church the level 24 and 25 groups each won all 16 fights under
  each rule. The level 28 Monk, Alchemist, Arms Master and Thief won 16 on
  Normal, 6 on the first Hard trial and 8 on the first Impossible trial.
  Eight seeds per mode are too few to rank the last two. This party needs
  a manual test with its own consumables and spell choices. Keep the
  shared warning, 100% physical resistance and Light and Spirit weaknesses.
- On the ridge, replacing one Tengu with a Kitsune left turn-based wins at
  32/32 but raised median winning rounds from 7 to 10. Real-time wins went
  from 23 to 22. Keep the ridge's six authored Tengu and the four kills
  required by Feathers of the False Oath. Preserve the night pack.
- The ship already concentrates four shots per turret action. The Samurai
  can summon a pair with no gunner, and a Firelock already has a 50% chance
  of a two-target armor-piercing shot. A warning that costs two actions can
  make that fight easier. Check the shared rules against these risks.

### Reading the numbers

The sample used the combat loop in [the balance arena](../internal/game/balance_arena_test.go)
with a temporary test setup, the 19 [saved parties](../testdata/real_parties)
and one fresh starting party. The six tests used party labels L21-25 in the
garden and castle, L24-28 in the church, L28-33 in the tower and L33-38 on
the ship. Each eligible party fought eight seeds per mode per rule. The
Kitsune comparison was a separate 64 fights. Counts describe this sample
only. The same party can appear in several encounters.

The main comparison contains 1,792 fights. The ridge substitution and
jungle screening bring the retained total to 2,032. This excludes the
earlier arena trials and a discarded forest setup on a tree tile. The
corrected forest party started at (6,14) on open ground.

The test loaded individual campaign maps with their terrain and elemental
schools, isolated selected enemies on their spawn tiles, and placed the
party nearby. The other rooms were empty. It tested neither the walk in
nor a full floor pull. Parties started prepared at full HP and SP without
pre-cast summons. The saved samples omit the bag. The driver used smart
attacks on the nearest target, healing, quick-slot revival and closing
distance. It did not deliberately dodge warnings or plan a retreat. The
60-round limit in real time was 180 seconds. Manual play is still required.
The driver repeatedly logged an empty weapon lookup on some snapshots.
Review the main-hand checks for unarmed heroes before treating class-level
differences as balance conclusions.

Sources for the design include [monster kits](../assets/monsters.yaml),
[combat rules](../assets/balance.yaml), [turn handoff](../internal/game/game.go),
[target selection](../internal/game/combat.go), [warning resolution](../internal/game/monster_telegraphs.go)
and [quest requirements](../assets/quests.yaml).
