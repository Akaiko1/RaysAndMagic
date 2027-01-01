# Campaign difficulty

Choose a difficulty before assembling the party. Return from the roster
to change the choice without losing the party. Once the campaign starts,
its difficulty follows every save, load and quick restart. Earlier saves
and scores belong to Normal. Switching between real time and turn-based
play keeps the same difficulty.

See [universal monster rules](campaign-bestiary.md) for attack weights,
warnings, promotions and boss tuning, and the [roster](campaign-roster.md)
for each enemy's assignment.

## Campaign rules

| Rule | Normal | Hard | Impossible |
| --- | --- | --- | --- |
| Enemies: elites, the ship's guns and those a boss calls included | Current | +20% HP, +10% attack damage | +35% HP, +25% attack damage |
| Promotions | None | About 1 in 8 from monster level 5 | About 1 in 5 from level 1, plus the three authored elites |
| Bosses | Current | +25% HP, three open with Ground Break after summoning | +50% HP, the same three can repeat Ground Break |
| A hero at 0 HP | Unconscious, out of reach of any harm | Unconscious, but blows, fields, poison and fire still take HP. Dead below -120 HP | As on Hard |
| XP, gold, food and respawn times | Current | Current | Current |
| Ordinary drops | Current | Current; a promoted elite rolls one missed drop again | As on Hard, the authored three included |

Give both bonuses to every independent campaign enemy, elites included: the
promoted ones on both difficulties and the authored three, which hold no rank
on Hard. An enemy a boss calls gets both too, without moves or rank. Scale both ends of the hostile attack band after adventure scaling,
before skill multipliers, so an elite's casts grow with it. True damage and
shields keep their own values. The strongest of regular, Swarm and rank HP
bonuses wins: an elite's larger HP bonus replaces the regular one. Only
promoted spawns receive the running reflection and spiralling lights.
Their flashes follow one color. The faster gold and teal swarm is a
ward that prevents damage.

On Hard and Impossible a fallen hero stays a target like any other. HP
runs below zero, and past the limit the hero is Dead: 0 HP and no other
status. A single blow can carry a standing hero there. Preservation, the
Lich Card and the Old Tally Card answer the fall, never a later blow. The
fallen neither dodge nor absorb spells, and their losses below zero feed
no reflection or leech. Rest and Awaken wake the unconscious only. The
dead need a Revival Potion, Raise Dead or Resurrect, and both spells take
the dead before the unconscious. The limit is `below_hp` of `dead` in
[the status table](../assets/statuses.yaml).

Arrows mark tiles to leave. The near crest rises as you approach a marked
tile. The strip above the party panel shows the pattern only when you
stand in danger and none of that warning's tiles is in view. A round sign under a caster or its allies
marks an action you cannot dodge by leaving the tile. Interrupting a cast
extinguishes the sign. A released strike hits the marked ground even
when you have moved clear. Whoever announces a move neither walks nor
strikes until it lands or is interrupted, in real time and in turns, and
cannot be pushed meanwhile. The same holds for a native marked strike. A
boss's own script, such as a summon or a blink, still comes first. Entangle
strikes when it catches and again if you break the tether, so its caster
keeps walking and fighting. Set each style and color in
`campaign.warning_visuals` in `assets/balance.yaml`. The impact picture
lasts `campaign.release_seconds` and does not delay damage.

Each of these moves has its own badge, `cast_<move>` in
`assets/stack_badges.yaml`. It stands over the caster, over the allies War Cry
strengthens and beside the portrait of every hero the move is aimed at. Its rim
has the color of the marked tiles. What a move leaves behind, such as broken
armor or the healing cut, has a badge of its own.

Each difficulty has a separate top ten. The stash remains shared.
Difficulty affects which relics can drop. Existing equipment and card
rules still apply when withdrawing gear from the collection.

## Campaign rewards

Normal keeps the original loot tables. Hard adds
[five Relic drops](../assets/loots.yaml). Impossible keeps those at the same
chances and adds five more. Each has its own amethyst frame and showcase place.
A credited kill rolls its relic separately from ordinary loot, and the second
chance an elite has at ordinary loot does not reach it. Theft,
shop stock, summoned copies and chest rolls cannot generate these items.
The [item catalog](../assets/items.yaml) defines their equipment effects.

| From | Monster | Drop | Slot | Rarity | Chance |
| --- | --- | --- | --- | --- | ---: |
| Hard | Dire Wolf | [Winterpack Mantle](../assets/sprites/interface/items/icon_item_winterpack_mantle.png) | cloak | Relic | 3% |
| Hard | Desert Dervish | [Noonstill Dial](../assets/sprites/interface/items/icon_item_noonstill_dial.png) | amulet | Relic | 3% |
| Hard | Elf Archer | [Silent Queen's Cameo](../assets/sprites/interface/items/icon_item_silent_queen_cameo.png) | ring | Relic | 4% |
| Hard | Flow Automaton | [Inertia Engine](../assets/sprites/interface/items/icon_item_inertia_engine.png) | belt | Relic | 6% |
| Hard | Elder Red Dragon | [Red Elder's Claws](../assets/sprites/interface/items/icon_item_red_elder_claw.png) | gauntlets | Relic | 8% |
| Impossible | Brood Mother | [Hoardheart Ruby](../assets/sprites/interface/items/icon_item_hoardheart_ruby.png) | ring | Relic | 30% |
| Impossible | Bronze Gatekeeper | [Unblinking Eye](../assets/sprites/interface/items/icon_item_unblinking_eye.png) | offhand | Relic | 8% |
| Impossible | Troll | [Underhill Buckle](../assets/sprites/interface/items/icon_item_underhill_buckle.png) | belt | Relic | 8% |
| Impossible | Elder Black Dragon | [Starless Cloak](../assets/sprites/interface/items/icon_item_starless_scale.png) | cloak | Relic | 8% |
| Impossible | Elder Gold Dragon | [Stormclock Scale](../assets/sprites/interface/items/icon_item_stormclock_scale.png) | amulet | Relic | 8% |

### Playing the relics

A campaign controls which items drop. An earned relic works on any
difficulty through the shared stash. Its cooldown belongs to the party,
so swapping wearers or equipping two rings cannot reset it. Durations
and damage shares come from the item's `relic_power` in the catalog.
Secondary hits face the victim's defenses and cannot trigger more powers.
A fork, ricochet or glancing hit cannot spend a charge. The activated
items briefly appear together on the wearer's portrait. The item's own
tooltip shows the time left on its cooldown. The editor lists a relic
under Hard+ or Impossible in the Drops of its monster. The FX tab shows powers
with their own world or portrait effects. Tear Flame rakes the second
foe when the fire spreads.

Of the relics from Hard, use Winterpack Mantle to finish a target after an ally has spent
their actions. Noonstill Dial rewards opening with a bolt or catching a
warning. Silent Queen's Cameo saves its interrupt for non-boss shooters
and enemies with a heal, a cast or a warned attack. If the weapon's
immediate burst finishes its target, the interrupt stays ready.
Inertia Engine lets a hero pay a deferred hit by striking back before it
comes due. The debt seal separates the amount the belt can return from
the total owed, including any debt from Old Tally.
Red Elder's Claws ignite a foe. Hit it again while it burns to deal
extra Fire damage and spread the flames to the nearest unlit foe in range.

Of those only Impossible gives, Hoardheart Ruby stores excess weapon damage for another
target. Hover over the ruby on the hero to read the amount. Unblinking
Eye guides the party's shots through Perfect Dodge. Underhill Buckle
lets a hero pay the lethal part of an ally's hit as long as both survive.
Starless Cloak turns a stationary shade into an offensive choice. Fire
through a clear line from the shade to spend it, or keep it to intercept
an enemy shot. Stormclock Scale marks the ground for lightning. A
storm badge marks the next victim while the lit edges stay on the tile. If a
hit clears the tile, the power stays ready. If the last enemy leaves
after the mark appears, the strike can miss.

### Achievements

[Achievements](../assets/achievements.yaml) add up across campaigns. Each
difficulty has one victory and four other goals, and a harder campaign
counts for the easier ones too: a win on Hard also earns the win on Normal.

| Campaign | Other goals |
| --- | --- |
| Normal or higher | Five Fewer Monsters, Word Gets Around, Worn Soles, The First Page |
| Hard or higher | Crowd Favorite, The Seal Was Safer, Night Shift, Hard to Come By |
| Impossible | Pick of the Pack, Eight Signatures, Everyone Still Standing, Tipping the Scales |

## Collection benchmarks

Balance Hard for a returning party and Impossible for a deliberately
equipped party. Keep the opening route playable before collection access.
Never inspect equipped items to scale an encounter. Strong equipment should
still win fights faster. Test actual gear and cards together.

The [shared stash](../internal/stash/stash.go) can hold four copies of
each eligible legendary or relic in its showcase and four of each card in its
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
| Hard and Impossible regular wolves | Dead at 91 and 103 HP respectively |
| Impossible elite at first contact | 114 HP and 57 temporary HP. The wolf has 41 HP left, above execute range. A 180 critical kills it outright |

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
2. Compare Normal against Hard and Impossible with and without promotions. Aim for 96 paired fights per encounter, mode and setting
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
