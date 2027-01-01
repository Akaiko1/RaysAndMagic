# Campaign roster by encounter

Start with the Forest. Each row explains an assignment
against existing behavior. Use the [shared rules](campaign-bestiary.md)
for move timing, chances, rank and pressure limits. Read Hard and
Impossible independently. The columns describe moves before rank
selection. Every enemy but bosses receives +20% HP and
+10% attack damage on Hard, +35% HP and +25% attack damage on Impossible,
those a boss calls included. The largest HP bonus wins. Hard promotes about one in eight eligible level 5+
monsters and Impossible about one in five from level 1. The three authored elites are labeled. A boss HP value is at
base level, before adventure scaling.

The inventory covers all 111 definitions and 548 fixed placements
across 28 maps. A placement is a map marker, including explicit monster
bindings. Phase packs, returning encounters, ecology, quests, statues,
encounter rolls, summons and scripted waves are separate. A mobile
opponent can change position. Distances here are straight lines between
authored cells, before movement, visibility checks or aggro.

- 78 regular types have independent campaign sources. 74 are mobile candidates
  for promotion, three have an authored elite flag and the fixed gun
  stays outside the promotion pool.
- 15 are bosses. Four have quest spawns outside the static roster.
- 18 get no moves. There are eight ambient actors,
  four arena champions, two objectives, three summon-only templates and
  one Orc definition without a campaign placement in the sources checked.
- Apply an assignment to independent enemies only. An ordinary Huntress
  and a Huntress a boss calls share a definition. The called one gets the
  HP and attack but no moves or rank. Passive actors retain their existing hostility gates.

## How to check the inventory

Resolve [map markers](../internal/world/map_loader.go) with their
[biome before universal letters](../internal/monster/monster_config.go).
For example, the same lowercase o is an Octopus on Water and an
Ocelot in Deep Jungle. Compare [definitions](../assets/monsters.yaml),
[map settings](../assets/map_configs.yaml), [phase packs](../config.yaml),
[ecology](../assets/ecology.yaml), [quests](../assets/quests.yaml),
[encounters and statues](../assets/npcs.yaml), [hero summons](../assets/spells.yaml),
[arena tiers](../assets/champions.yaml) and [boss switches](../assets/boss_mechanics.yaml).
A shared skill is tuned in the rulebook. The rows below show its resolved
values for review. Native attacks omitted from the columns stay intact.

## Impossible elite counts on first placement

Count the two sources of elite rank separately. Each row assumes one
initial population with all base markers present. Passive fighters
remain passive until their normal trigger. The ordinary pool excludes
the authored elites. Only the extra promotions get the
[difficulty reflection](campaign-bestiary.md#difficulty-elite-reflection).
The percentage in parentheses is the chance of the higher number. Rolls
for later packs, encounters and actual respawns use their own batches.

**Japanese Castle.** Keep three Ronin Marksmen and five Vengeful Ningyo.
The 14 Ashigaru Arquebusiers and nine Miyabi Ningyo form a pool of 23.
Four promotions are guaranteed. A fifth has a 60% chance. The result is
12 or 13 elites among 31 regular enemies, plus the Samurai Warlord.
The castle still has 32 placed enemies. The Warlord's summoned guards
never enter the pool. If the whole night pack finds space, its four
ordinary Ningyo give an 80% chance of one more promoted Ningyo alongside
the night pack's own Vengeful Ningyo.

**Lich Nexus.** The Lich King keeps his rank. Nine Revenants and three
Liches supply two promotions and a 40% chance of a third. The same rule
keeps the culverts at 14 or 15 promotions and the church at three or
four on each complete population. Returning Wraiths replace the cleared
skeletons. A population total is separate from the size of one fight.

| Map | Markers | Bosses | Other excluded | Ordinary pool | Authored | Promoted | All elites |
| --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| solstice_fire | 19 | 1 | 0 | 18 | 0 | 3 or 4 (60%) | 3 or 4 |
| solstice_water | 19 | 1 | 0 | 18 | 0 | 3 or 4 (60%) | 3 or 4 |
| solstice_earth | 19 | 1 | 0 | 18 | 0 | 3 or 4 (60%) | 3 or 4 |
| solstice_air | 19 | 1 | 0 | 18 | 0 | 3 or 4 (60%) | 3 or 4 |
| solstice_approach | 8 | 0 | 0 | 8 | 0 | 1 or 2 (60%) | 1 or 2 |
| solstice_vestibule | 0 | 0 | 0 | 0 | 0 | 0 | 0 |
| forest | 57 | 0 | 0 | 57 | 0 | 11 or 12 (40%) | 11 or 12 |
| desert | 12 | 0 | 0 | 12 | 0 | 2 or 3 (40%) | 2 or 3 |
| water | 17 | 0 | 0 | 17 | 0 | 3 or 4 (40%) | 3 or 4 |
| church | 16 | 0 | 0 | 16 | 0 | 3 or 4 (20%) | 3 or 4 |
| clock_tower_1 | 18 | 0 | 0 | 18 | 0 | 3 or 4 (60%) | 3 or 4 |
| clock_tower_2 | 33 | 0 | 0 | 33 | 0 | 6 or 7 (60%) | 6 or 7 |
| clock_tower_3 | 38 | 1 | 0 | 37 | 0 | 7 or 8 (40%) | 7 or 8 |
| oruun_ship | 14 | 1 | 4 | 9 | 0 | 1 or 2 (80%) | 1 or 2 |
| arena | 0 | 0 | 0 | 0 | 0 | 0 | 0 |
| pyramid_1 | 9 | 0 | 0 | 9 | 0 | 1 or 2 (80%) | 1 or 2 |
| pyramid_2 | 15 | 0 | 0 | 15 | 0 | 3 | 3 |
| pyramid_3 | 11 | 0 | 0 | 11 | 0 | 2 or 3 (20%) | 2 or 3 |
| lich_nexus | 13 | 0 | 0 | 12 | 1 | 2 or 3 (40%) | 3 or 4 |
| culverts | 73 | 1 | 0 | 72 | 0 | 14 or 15 (40%) | 14 or 15 |
| japanese_castle | 32 | 1 | 0 | 23 | 8 | 4 or 5 (60%) | 12 or 13 |
| sakura_garden | 26 | 1 | 0 | 25 | 0 | 5 | 5 |
| city | 0 | 0 | 0 | 0 | 0 | 0 | 0 |
| elf_city | 0 | 0 | 0 | 0 | 0 | 0 | 0 |
| nomad_city | 0 | 0 | 0 | 0 | 0 | 0 | 0 |
| highlands | 33 | 0 | 0 | 33 | 0 | 6 or 7 (60%) | 6 or 7 |
| dragon_cliffs | 16 | 0 | 0 | 16 | 0 | 3 or 4 (20%) | 3 or 4 |
| deep_jungle | 31 | 2 | 4 | 25 | 0 | 5 | 5 |

## Forest and its day and night packs

| Monster | Sources | Hard | Impossible before rank | Why |
| --- | --- | --- | --- | --- |
| Goblin | forest x11 | Swarm (25% HP per partner, cap 25%) / Volley (100% + 25% per partner) / Avenge (Next basic hit at 140%) | Swarm (25% HP per partner, cap 50%) / Volley (100% + 40% per partner) / Avenge (Next basic hit at 170%) | Eleven placements include two tight lines of three near Wenna. A surviving thrower can punish a single kill. Nearby tiles alone grant no HP. |
| Wolf | forest x21 / forest day up to 8 | Pounce (2-3 tiles, 100%) / Hunting Cry (Mark for one 150% basic hit) | Pounce (2-3 tiles, 125%) / Hunting Cry (Mark for two 150% basic hits) | Twenty-one placements include trios at (9-11,14) and (6-8,24). A leap gives the second wolf a partner. A lone wolf cannot call a focus. |
| Forest Orc | forest x6 | Swarm (25% HP per partner, cap 25%) / Volley (100% + 25% per partner) / Avenge (Next basic hit at 140%) | Swarm (25% HP per partner, cap 50%) / Volley (100% + 40% per partner) / Avenge (Next basic hit at 170%) | Two isolated trios. At (25,23-25) the nearest placed bandit is over 27 tiles away. Give the group its own ranged opener to use before contact. |
| Bear | forest x3 | Pounce (2-3 tiles, 100%) / Rend (135% or 165% if wounded) | Pounce (2-3 tiles, 125%) / Rend (150% or 190% if wounded) | Three bears at y=36 are two tiles apart but lack banding. A short leap and a wound finisher work even after a split pull. |
| Troll | forest x2 | Venom (41% first roll) / Shockwave (40% per hero) | Venom (48% first roll) / Shockwave (50% per hero) | The pair at (19,5-6) has 33% poison and -50 Fire. The nearest placed shooter is over 43 tiles away. A short shockwave works without a beneficiary. |
| Treant | forest x7 | Entangle (70% exit hit) / Crushing Blow (220% physical) | Entangle (110% exit hit) / Crushing Blow (260% physical) | Seven slow walkers line x=1. Entangle threatens three tiles without a chase. The heavy blow needs contact, so it punishes a party that stands and trades hits. The tether must expire before its warning can start. Keep -25 Fire. |
| Bandit | forest x3 / desert x10 / forest shipwreck_bandit_camp 2-5 | Split Shot (Two hits of 75%) / Take Aim (220% shot) | Split Shot (Two hits of 85%) / Take Aim (240% shot) | Three fixed knives plus a separate 2-5 bandit camp. Range 2 leaves one short firing window. Moving into contact shuts down both shots. |
| Pixie | forest x4 | Surge (Fireburst 38% first roll) | Surge (Fireburst 43% first roll) | Four flyers near the southwest edge already hit every hero with Fireburst for 12 each before defenses. Raise that roll and leave their dodge alone. |
| Dire Wolf | forest day L20+ 20% replacement roll | Pounce (2-3 tiles, 100%) / Rend (135% or 165% if wounded) | Pounce (2-3 tiles, 125%) / Rend (150% or 190% if wounded) | A level 20 day replacement has speed 3 and AC 30, with no banding. It needs a way to reach the party alone. |
| Spider | forest night L1+ 2% replacement roll | Entangle (70% exit hit) / Rend (135% or 165% if wounded) | Entangle (110% exit hit) / Rend (150% or 190% if wounded) | The 2% night replacement hits for only 3-5. Tax an early retreat without an unavoidable root. It lacks the other spiders' thicket override. |
| Forest Spider | forest night up to 8 | Entangle (70% exit hit) / Rend (135% or 165% if wounded) | Entangle (110% exit hit) / Rend (150% or 190% if wounded) | The usual night hunter can cross thickets. Keep line of attack checks even where it can walk, so trees never grant a free hit. |
| Giant Spider | forest night L20+ 20% replacement roll | Entangle (70% exit hit) / Rend (135% or 165% if wounded) | Entangle (110% exit hit) / Rend (150% or 190% if wounded) | The level 20 night replacement already hits for 32-46 and crosses thickets. Keep the same counterplay and avoid extra control. |

## Church, culverts and the sea

| Monster | Sources | Hard | Impossible before rank | Why |
| --- | --- | --- | --- | --- |
| Skeleton | desert x2 / church x16 | Swarm (25% HP per partner, cap 25%) / Shield Breaker (120% then ignore 35% of AC) / Avenge (Next basic hit at 140%) | Swarm (25% HP per partner, cap 50%) / Shield Breaker (135% then ignore 50% of AC) / Avenge (Next basic hit at 170%) | The church has 16 and the desert has two. A shield break benefits another skeleton even without ranged support. Preserve the Light weakness. |
| Bell Wraith | church cleared L23+ x16 every 3d | Deep Toll (Drain 135%, Whisper 110%) | Deep Toll (Drain 150%, Whisper 120%) | The replacement pack has 16 potential casters. Its three-way attack roll and shared field already compete for space. Enhance the other two attacks, keep physical immunity. |
| Sewer Rat | culverts x19 | Pounce (2-3 tiles, 100%) / Avenge (Next basic hit at 140%) | Pounce (2-3 tiles, 125%) / Avenge (Next basic hit at 170%) | Nineteen sewer rats can attack in clusters. An opening leap gives contact, then only one survivor profits from a death. |
| Cave Bat | culverts x25 | Pounce (2-3 tiles, 100%) / Rend (135% or 165% if wounded) | Pounce (2-3 tiles, 125%) / Rend (150% or 190% if wounded) | Twenty-five flyers can already dodge 18% of hits and do not band. A wounded target faces a bite. No extra dodge. |
| Thief Bug | culverts x28 | Swarm (25% HP per partner, cap 25%) / Venom (20% first roll) | Swarm (25% HP per partner, cap 50%) / Venom (27% first roll) | Twenty-eight banders with physical resistance and a long poison. Upgrade the initial roll, never extend its 27 seconds. Do not add another leaper to the culverts. |
| Golden Thief Bug (boss) | culverts x1 | 1500 HP | 1800 HP | The valve gate, armor melt, Inferno and low-HP escape already shape this fight. Check the 300 HP escape point and Inferno exposure over a longer fight. |
| Jellyfish | water x8 | Arc (115% primary, 45% secondary) | Arc (125% primary, 55% secondary) | Eight passive flyers with lightning at range 4. A second target fits the spell. No link, promotion or warning may provoke a neutral. |
| Octopus | water x3 | First Strike (First basic attack x1.35) | First Strike (First basic attack x1.60) | Three units can already land four 17-23 hits per action. Strengthen only the first tentacle. Preserve the other three and the Air weakness. |
| Alien | water x6 | Arc (115% primary, 45% secondary) / Life Tap (120% damage, return 50%) | Arc (125% primary, 55% secondary) / Life Tap (140% damage, return 65%) | Six Dark shooters take 50% extra physical damage. A shielded hero can deny healing. Closing to melee denies the spell options. |
| Alien Enforcer (boss) | water water_purge complete on entry | 7913 HP | 9495 HP | Quest boss with global aggro, double swings, stun, teleport and reinforcements. Measure additional stun exposure after enrage. Keep its escorts basic. |

## Highlands, Lich Nexus and the trial

| Monster | Sources | Hard | Impossible before rank | Why |
| --- | --- | --- | --- | --- |
| Puma | highlands x10 / highlands day up to 5 | Ambush (Landing hit at 120%) / Hunting Cry (Mark for one 150% basic hit) | Ambush (Landing hit at 140%) / Hunting Cry (Mark for two 150% basic hits) | Ten placements plus day reinforcements. The native four-tile jump already has a four-second real-time cooldown. Strengthen the landing hit without another jump. |
| Elf Archer | highlands x10 | Split Shot (Two hits of 75%) / Take Aim (220% shot) | Split Shot (Two hits of 85%) / Take Aim (240% shot) | Ten bow users can band and have five-tile reach and dodge. Give shooters a choice between spread damage and committing a shot. |
| Elf Swordsman | highlands x4 / highlands prison x2 | Shield Breaker (120% then ignore 35% of AC) / Sacrifice (One direct hit within 3 tiles) | Shield Breaker (135% then ignore 50% of AC) / Sacrifice (One direct hit within 4 tiles) | Four passive patrols and the prison pair can fight alone. Cover becomes available only with an engaged shooter. Shield Breaker remains useful in the prison. |
| Mountain Troll | highlands x4 / dragon_cliffs x4 / highlands night up to 5 | Shield Breaker (120% then ignore 35% of AC) / Shockwave (40% per hero) | Shield Breaker (135% then ignore 50% of AC) / Shockwave (50% per hero) | On two maps and in night packs. Four highland placements are all over 15 tiles from the nearest active shooter. Use a solo breaker, with no extra poison. |
| Archmage | highlands x2 / dragon_cliffs x3 | Arc (115% primary, 45% secondary) / Take Aim (220% shot) | Arc (125% primary, 55% secondary) / Take Aim (240% shot) | A passive Fireball user in both regions. Telegraph its own element only when hostile. Check adjacent melee and long sight lines. |
| Lich | lich_nexus x3 / highlands x3 | Arc (115% primary, 45% secondary) / Life Tap (120% damage, return 50%) | Arc (125% primary, 55% secondary) / Life Tap (140% damage, return 65%) | On the highlands and in the nexus. It can benefit from a Revenant without sharing banding. Dark resistance denies recovery. Keep the Light weakness. |
| Revenant | lich_nexus x9 | Sacrifice (One direct hit within 3 tiles) / Shield Breaker (120% then ignore 35% of AC) | Sacrifice (One direct hit within 4 tiles) / Shield Breaker (135% then ignore 50% of AC) | Two Revenants start exactly three tiles from the Lich King, a third three from a Lich. Check sight before linking. Alone they still threaten armor. |
| Lich King (elite) | lich_nexus x1 | Arc (115% primary, 45% secondary) / Life Tap (120% damage, return 50%) | Arc (125% primary, 55% secondary) / Life Tap (140% damage, return 65%) | An authored elite with 52 AC and range 6. Use the same Dark moves as a Lich. Keep its rank outside the promotion pool and allow one cover link at most. |
| Bronze Gatekeeper | highlands unbroken_mountain accept | Sacrifice (One direct hit within 3 tiles) / Shield Breaker (120% then ignore 35% of AC) | Sacrifice (One direct hit within 4 tiles) / Shield Breaker (135% then ignore 50% of AC) | Quest partner of Gale Novice. Its 7% party root stays native. A live guard link should break when the Novice blinks beyond reach. |
| Gale Novice | highlands unbroken_mountain accept | Arc (115% primary, 45% secondary) / Lock On (Next basic hit +35%) | Arc (125% primary, 55% secondary) / Lock On (Next basic hit +60%) | The 7% rear blink already takes care of position. A blink uses its own native attack sequence. Skip extra locks on the blink action or during a root. |

## Desert, pyramids and Dragon Cliffs

| Monster | Sources | Hard | Impossible before rank | Why |
| --- | --- | --- | --- | --- |
| Desert Dervish | desert day L20+ up to 5 | Split Shot (Two hits of 75%) / Take Aim (220% shot) | Split Shot (Two hits of 85%) / Take Aim (240% shot) | A fast two-tile knife user with 20% dodge. Keep dune traversal and the level 20 day gate. Use the same knife rule as the Bandit. |
| Mummy | pyramid_1 x9 / desert night up to 5 | Venom (28% first roll) / Shield Breaker (120% then ignore 35% of AC) | Venom (35% first roll) / Shield Breaker (135% then ignore 50% of AC) | Nine on the first pyramid floor, with no ranged beneficiary there. Existing 21-second poison and a physical breach work in a melee-only room. |
| Minotaur | pyramid_2 x15 / pyramid_3 x3 | Shield Breaker (120% then ignore 35% of AC) / Follow Through (125% one hit) | Shield Breaker (135% then ignore 50% of AC) / Follow Through (150% one hit) | Fifteen stand on the second floor without shooters. On the third, the three nearest Isis distances are at least five tiles. Preserve both attacks. |
| Isis | pyramid_3 x7 | Arc (115% primary, 45% secondary) / Take Aim (220% shot) | Arc (125% primary, 55% secondary) / Take Aim (240% shot) | Seven lightning attackers at range 5. A charged shot rewards a planned response. Keep their existing dodge and Air resistance. |
| Sekhat the Weigher (boss) | desert weigher_of_the_dunes accept | 10250 HP | 12300 HP | A quest spawn next to an entrance. Larger HP changes the cost of triggering Judgment at 7% and 5%. Compare both bands and preserve approach lanes. |
| Ancient God of Death (boss) | pyramid_3 dragon_slayer complete | 6663 HP | 7995 HP | The quest boss already stuns, melts armor, blinks and summons mummies. Test -80 Light bursts against both absolute HP triggers after scaling. |
| Black Dragon | pyramid_3 x1 / dragon_cliffs night after clear up to 5 / dragon_brood_mother summon | Surge (Dragon Breath 38% first roll) | Surge (Dragon Breath 43% first roll) | A placed Black Dragon in pyramid 3 and possible night dragons after clearing the cliffs. Its Fire breath can recur. A Brood Mother summon gets the HP and attack and keeps base odds. |
| Red Dragon | dragon_cliffs dragon_cliffs_ember_lair x1 | Surge (Dragon Breath 38% first roll) | Surge (Dragon Breath 43% first roll) | The Ember-Heart encounter adds a Dark breath with ignition. Keep the 30% ignition chance and its 30-second duration. |
| Green Dragon | dragon_cliffs x6 / dragon_cliffs dragon_cliffs_bone_lair x1 | Surge (Dragon Breath 38% first roll) | Surge (Dragon Breath 43% first roll) | Six on the cliffs plus Bone-Maw. Earth breath is rolled even without a projectile. Fractional melee cadence and poison preclude a second roll boost. |
| Gold Dragon | dragon_cliffs x3 | Surge (Dragon Breath 38% first roll) | Surge (Dragon Breath 43% first roll) | Three Air dragons. Extra attack frequency and a six-second stun already interact. Never raise the stun roll. |
| Elder Black Dragon | desert dragon_statue_black | Surge (Dragon Breath 38% first roll) | Surge (Dragon Breath 43% first roll) | The black statue encounter has Fire immunity, 33% resistance pierce and 18 true damage. Keep all three values fixed. |
| Elder Red Dragon | desert dragon_statue_red | Surge (Dragon Breath 38% first roll) | Surge (Dragon Breath 43% first roll) | The red statue combines Dark immunity and 42-second ignition. Increase the first breath chance only. |
| Elder Green Dragon | desert dragon_statue_green | Surge (Dragon Breath 38% first roll) | Surge (Dragon Breath 43% first roll) | The green statue combines near-double attacks, Earth immunity and a 60-second poison. The second swing stays at base chance. |
| Elder Gold Dragon | desert dragon_statue_gold | Surge (Dragon Breath 38% first roll) | Surge (Dragon Breath 43% first roll) | The gold statue already pierces resistance and stuns. Keep the Water weakness and existing cadence. The Elder label alone grants no rank. |
| Brood Mother (boss) | dragon_cliffs broodmother_nests complete | 7988 HP | 9585 HP | A stationary, initially passive encounter with 11-tile range, a 20-trap volley, Inferno, adds and enrage. Do not layer another ground hazard. |

## Sakura Garden and the castle

| Monster | Sources | Hard | Impossible before rank | Why |
| --- | --- | --- | --- | --- |
| Kappa | sakura_garden x6 | Swarm (25% HP per partner, cap 25%) / Entangle (70% exit hit) / Avenge (Next basic hit at 140%) | Swarm (25% HP per partner, cap 50%) / Entangle (110% exit hit) / Avenge (Next basic hit at 170%) | Six river fighters with Water resistance, far from the foxes. Slow a withdrawal without adding hard control or counting an entire pond as a band. |
| Kasa Obake | sakura_garden x9 / sakura_garden night up to 3 | Follow Through (125% one hit) | Follow Through (150% one hit) | The umbrella already dodges 30% of hits and swings twice. Enhance one hit. Sacrifice would let its dodge erase attacks meant for a fox. |
| Karasu Tengu | sakura_garden x6 / sakura_garden day up to 4 | Ambush (Landing hit at 120%) / Hunting Cry (Mark for one 150% basic hit) | Ambush (Landing hit at 140%) / Hunting Cry (Mark for two 150% basic hits) | Ridge pairs already leap four tiles and swing twice in turn-based combat. Strengthen just the first landing hit. Never start a second jump. |
| Kitsune Onmyoji | sakura_garden x4 / sakura_garden night up to 2 / sakura_jorogumo summon | Mending (125 to an ally) / Arc (115% primary, 45% secondary) | Mending (150 to an ally) / Arc (125% primary, 55% secondary) | A fast Fire caster with a 20% chance to heal 100 within 4 tiles and 10% dispel. Raise ally healing without changing dispel or boss-escort behavior. |
| Sakura Jorogumo (boss) | sakura_garden x1 | 3288 HP / Ground Break (once) | 3945 HP / Ground Break (repeat after 4 rounds) | Her first pair of foxes, long poison and late enrage remain. Only arm the new spell after the guaranteed call. Check healing during enrage. |
| Ashigaru Arquebusier | japanese_castle x14 / old_samurai summon | Sharpshooter (Piercing Shot 57% first roll) | Sharpshooter (Piercing Shot 65% first roll) | Fourteen gunners already bypass armor on two heroes at 50%. In the Samurai fight the same key can be an add and must retain 50%. |
| Ronin Marksman (elite) | japanese_castle x3 | Sharpshooter (Piercing Shot 32% first roll) | Sharpshooter (Piercing Shot 40% first roll) | The authored elite shoots one tile farther and harder than an Ashigaru, with a lower 25% pierce trigger. Keep the difference between them. |
| Miyabi Ningyo | japanese_castle x9 / japanese_castle night up to 4 / old_samurai summon | Follow Through (125% one hit) | Follow Through (150% one hit) | A 200 heal is 40% of its own HP. Two swing opportunities already support healing. Use one stronger ordinary strike and leave healing intact. |
| Vengeful Ningyo (elite) | japanese_castle x5 / japanese_castle night up to 1 | Follow Through (125% one hit) | Follow Through (150% one hit) | The marked elite shares the two heal attempts but has 740 HP and 20% dodge. Both placed and night forms keep their rank outside the promotion pool. |
| Samurai Warlord (boss) | japanese_castle x1 | 2400 HP / Ground Break (once) | 2880 HP / Ground Break (repeat after 4 rounds) | The armory gate and first call of gunners and healers take priority. Recheck the 580 HP enrage threshold after scaling and the extra shooting time. |

## Deep Jungle

| Monster | Sources | Hard | Impossible before rank | Why |
| --- | --- | --- | --- | --- |
| Jungle Goblin | deep_jungle x6 | Volley (100% + 25% per partner) / Rend (135% or 165% if wounded) | Volley (100% + 40% per partner) / Rend (150% or 190% if wounded) | Six independent ambushers without banding. A short throw works alone and can benefit from a second thrower. No inherited Forest Swarm. |
| Ocelot | deep_jungle x6 / deep_jungle day up to 5 | Ambush (Landing hit at 120%) / Hunting Cry (Mark for one 150% basic hit) | Ambush (Landing hit at 140%) / Hunting Cry (Mark for two 150% basic hits) | Six base hunters plus day packs. The four-tile leap already has a five-second real-time timer. Preserve both native swings on a turn-based landing. |
| Masked Huntress | deep_jungle x5 / deep_jungle night up to 5 / gorilla_titan summon / orc_hero_boss summon | Venom (38% first roll) / Lock On (Next basic hit +35%) | Venom (45% first roll) / Lock On (Next basic hit +60%) | Blowgun shots have 10 true damage and 60-second poison. Improve one poison opportunity and the ordinary share of a later shot. Do not clone the payload. |
| Masked Serpent Dancer | deep_jungle x3 | Sacrifice (One direct hit within 3 tiles) / Venom (48% first roll) | Sacrifice (One direct hit within 4 tiles) / Venom (55% first roll) | The Dancers at (34,11) and (30,18) each have a Hexer one tile away. A single interception fits that escort. Do not give their double strikes another attack. |
| Masked Hexer | deep_jungle x5 / orc_hero_boss summon | Mending (100 to an ally) / Arc (115% primary, 45% secondary) | Mending (120 to an ally) / Arc (125% primary, 55% secondary) | A 25% chance to heal 80 within 5 tiles is small beside the Dancer's 760 HP. More useful ally heals and a Dark arc make breaking the pair valuable. |
| Gorilla Titan (boss) | deep_jungle x1 | 2475 HP | 2970 HP | Already jumps, calls two Huntresses and casts Fireburst. Preserve its initial pressure and check whether the escorts outlive the first burst. |
| Orc Warlord (boss) | deep_jungle x1 | 3588 HP / Ground Break (once) | 4305 HP / Ground Break (repeat after 4 rounds) | Keep all four idols, the first wave, the four-add ceiling and the death rally. Only test Ground Break after the ward and guaranteed call. The old trials were already difficult. |
| Warlord Idol | deep_jungle x4 | Unchanged | Unchanged | A 500 HP destructible ward with no attack. Increasing it alongside the Warlord would charge twice for the same gate. |

## Clock Tower

| Monster | Sources | Hard | Impossible before rank | Why |
| --- | --- | --- | --- | --- |
| Dust Slime | clock_tower_1 x18 / clock_tower_2 x16 | Swarm (25% HP per partner, cap 25%) / Entangle (70% exit hit) / Avenge (Next basic hit at 140%) | Swarm (25% HP per partner, cap 50%) / Entangle (110% exit hit) / Avenge (Next basic hit at 170%) | The workshop has 18 of these and no ranged allies. The same kit also works around Tomes on floor two. Keep 1.2-tile native contact. |
| Possessed Tome | clock_tower_2 x5 / clock_tower_3 x24 | Take Aim (220% shot) / Lock On (Next basic hit +35%) | Take Aim (240% shot) / Lock On (Next basic hit +60%) | Its four-tile projectile comes from an oak staff. With 24 on the top floor, use the shared cap and never multiply the alarm's targets. |
| Alarm Sentry | clock_tower_3 x11 | First Strike (First basic attack x1.35) | First Strike (First basic attack x1.60) | A sentry has two swings and can wake four others within 15 tiles once. Do not add cover or another rally. Count already engaged rooms as one fight. |
| Grandfather Clock | clock_tower_2 x12 / clock_tower_3 x2 | First Strike (First basic attack x1.35) | First Strike (First basic attack x1.60) | Two 15% stun opportunities give 27.75% for at least one successful roll before defense. Keep that chance, contact reach and the number of hits. |
| Old Tally (boss) | clock_tower_3 x1 | 9000 HP | 10800 HP | A longer fight already allows more tolls and up to six chimes. Check the Air ring, occupied cells and the 2160 HP enrage point. |
| Owed Chime | old_tally toll | +20% HP | +35% HP | An inert, destructible part of the toll. No mandatory opener, promotion or cover. |

## Oruun's ship

| Monster | Sources | Hard | Impossible before rank | Why |
| --- | --- | --- | --- | --- |
| Ship Guard | oruun_ship x6 | Arc (115% primary, 45% secondary) / Lock On (Next basic hit +35%) | Arc (125% primary, 55% secondary) / Lock On (Next basic hit +60%) | Six Dark shooters keep shooting at contact and hit for 90-136. Moving clears the firing lock. Never assign a 240% aimed burst to this damage band. |
| Ship Engineer | oruun_ship x3 / captain_oruun waves | Arc (115% primary, 45% secondary) / Lock On (Next basic hit +35%) | Arc (125% primary, 55% secondary) / Lock On (Next basic hit +60%) | Three independent engineers use the same point-blank delivery as Guards. The eight in the captain's scripted waves get the HP and attack and keep the base kit. |
| Ship Turret | oruun_ship x4 / captain_oruun waves | First Strike (First basic attack x1.35) | First Strike (First basic attack x1.60) | Four emplacements on the map. Four 46-68 shots per action already average 228 before defense. They take the regular HP and attack bonus but no rank. Keep silence and the Air weakness. The captain's wave copies get the same bonus without First Strike. |
| Captain Oruun (boss) | oruun_ship x1 | 12000 HP | 14400 HP | Eight guns then eight engineers precede the captain's own spellbook and two shots. Increase the captain's HP alone. Preserve the order and counts of all waves. |

## Solstice Approach and chambers

| Monster | Sources | Hard | Impossible before rank | Why |
| --- | --- | --- | --- | --- |
| Sunscarab | solstice_approach x2 / solstice_approach ecology day pool 7 | Channel (Solar Burst x1.10 impact) | Channel (Solar Burst x1.20 impact) | Solar Burst already covers a two-tile area. Boost its single impact in fixed spawns and the shared dawn pool. |
| Rain Serpent | solstice_approach x2 / solstice_approach ecology day pool 7 | Channel (Coldwater Spit x1.10 impact) | Channel (Coldwater Spit x1.20 impact) | Coldwater Spit marks one tile and slows for nine seconds. Keep the slow and its three-round recharge. |
| Dusk Moth | solstice_approach x2 / solstice_approach ecology day pool 7 | Channel (Receding Spark x1.10 impact) | Channel (Receding Spark x1.20 impact) | Receding Spark already retreats after the cast. Preserve its escape line and do not add another reposition. |
| Rootbound Sentinel | solstice_approach x2 | Channel (Binding Roots x1.10 impact) | Channel (Binding Roots x1.20 impact) | Binding Roots lasts six seconds. Preserve the duration and leave the party able to attack from the rooted tile. This species is outside the dawn pool. |
| Ember Elemental | solstice_fire x6 / solstice_aureth summon | Channel (Burning Strip x1.10 impact) | Channel (Burning Strip x1.20 impact) | Burning Strip lasts six seconds. Strengthen the initial lane hit only. The 17% ticks are already a second threat. |
| Cinder Hound | solstice_fire x6 | Channel (Cinder Charge x1.10 impact) | Channel (Cinder Charge x1.20 impact) | Cinder Charge is a three-tile lane attack. Phase Shift handles gaps separately. No extra leap. |
| Kiln Automaton | solstice_fire x6 | Channel (Heat Discharge x1.10 impact) | Channel (Heat Discharge x1.20 impact) | Heat Discharge covers two tiles around a slow armored body. Keep the burst local and preserve its Water weakness. |
| Tide Elemental | solstice_water x6 / solstice_neressa summon | Channel (Slowing Wave x1.10 impact) | Channel (Slowing Wave x1.20 impact) | Slowing Wave covers a five-tile cone. Its nine-second slow needs no extension or extra control roll. |
| Cistern Eel | solstice_water x6 | Channel (Coiled Frost x1.10 impact) | Channel (Coiled Frost x1.20 impact) | Coiled Frost combines a close burst with slow and a quick approach. Enhance the burst only. |
| Flow Automaton | solstice_water x6 | Reinforce (28 soak per hit at base) | Reinforce (33 soak per hit at base) | Circulation Shield grants an ally flat soak per hit for six seconds. Base soak is 22 before visit scaling. It never heals the target. |
| Jade Elemental | solstice_earth x6 / solstice_talura summon | Channel (Anchor Roots x1.10 impact) | Channel (Anchor Roots x1.20 impact) | Anchor Roots already locks the party for six seconds at range five. No added movement penalty or new overlapping warning. |
| Shardback Burrower | solstice_earth x6 | Channel (Shard Cone x1.10 impact) | Channel (Shard Cone x1.20 impact) | Shard Cone covers three tiles. The armor is for reaching cone range. No mandatory cover link. |
| Anchor Automaton | solstice_earth x6 | Channel (Ground Shock x1.10 impact) | Channel (Ground Shock x1.20 impact) | Ground Shock is a two-tile Earth burst. Keep the phase shift and four-round cooldown. |
| Gale Elemental | solstice_air x6 / solstice_vaelith summon | Channel (Pressure Front x1.10 impact) | Channel (Pressure Front x1.20 impact) | Pressure Front pushes a party along a five-tile lane. No new tether penalty on forced movement. |
| Storm Kite | solstice_air x6 | Channel (Storm Dive x1.10 impact) | Channel (Storm Dive x1.20 impact) | Storm Dive already charges a lane even though this flier also shoots. Keep Sparks as the ordinary fallback. |
| Transfer Automaton | solstice_air x6 | Channel (Charged Core x1.10 impact) | Channel (Charged Core x1.20 impact) | Charged Core can reach five tiles on a melee body. Keep its selected tile, flight and native four-round reuse. |
| Aureth (boss) | solstice_fire x1 | 3938 HP | 4725 HP | Scaled Fire guardian. Below 25% the regulator lanes accelerate. Preserve its push and one-add limit. Never add a second lane pattern. |
| Neressa (boss) | solstice_water x1 | 3938 HP | 4725 HP | Scaled Water guardian. Audit 5% heals up to the 50% ceiling and the seven-tile Undertow Lance at low HP. Keep its existing warning. |
| Talura (boss) | solstice_earth x1 | 4350 HP | 5220 HP | Scaled Earth guardian with AC 95. One lane becomes two and then Ground Shock. Measure armor penetration builds before adding further pressure. |
| Vaelith (boss) | solstice_air x1 | 4350 HP | 5220 HP | Scaled Air guardian. Its 50% dodge can drop by 15 points per vane. Compare neither, one and both switches before evaluating added HP. |

## Other definitions

| Monster | Sources | Hard | Impossible before rank | Why |
| --- | --- | --- | --- | --- |
| Orc | No campaign spawn located | Unchanged | Unchanged | The double-striking Orc has no independent placement in the surveyed sources. The jungle and water maps resolve the letter o to different species. Do not assign the Forest Orc kit by name. |
| Frost Elemental | summon_ice_elemental party summon | Unchanged | Unchanged | An eleven-tile ice attacker from a party spell. The player owns this summon. Never apply enemy difficulty. |
| Deathbound Mummy | ancient_god_of_death summon | +20% HP, +10% attack damage | +35% HP, +25% attack damage | The God of Death calls it in pairs. It gets no moves. Preserve the 30-second poison. |
| Enforcer Alien | alien_enforcer summon | +20% HP, +10% attack damage | +35% HP, +25% attack damage | The Enforcer calls this reinforcement. It gets no moves. It is distinct from both the boss and the six ordinary Aliens on Water. |
| Hobbit Archer | arena duel | Unchanged | Unchanged | Archer champion. Keep arena tiers, weapons and duel cadence. |
| Weapon Master | arena duel | Unchanged | Unchanged | Arms Master champion. Preserve the independent hand rules and duel tiers. |
| Dark Elf Sorceress | arena duel | Unchanged | Unchanged | Sorcerer champion. Preserve the arena spell selection and tier. |
| Wild Druid | arena duel | Unchanged | Unchanged | Druid champion. Keep its own arena build and recovery choices. |
| Ring-tailed Lemur | deep_jungle ecology day 10 | Unchanged | Unchanged | Daytime arboreal wildlife. Keep climbing and escape. |
| Red Ruffed Lemur | deep_jungle ecology day 10 | Unchanged | Unchanged | Daytime arboreal wildlife with its own speed. No combat role. |
| Desert Rabbit | desert ecology day 7 | Unchanged | Unchanged | Daytime prey. Keep the ecosystem population. |
| Fennec | desert ecology night 2 | Unchanged | Unchanged | Night predator. Its 6-9 damage is for hunting rabbits. Do not mistake it for a hostile wolf. |
| Dunehold Caravan | caravan toll_of_blades | Unchanged | Unchanged | A moving trade objective. Preserve the route and attack alert. |
| Common Carp | forest fishing | Unchanged | Unchanged | Forest fish jump. No persistent hostile actor. |
| Koi | sakura_garden fishing | Unchanged | Unchanged | Sakura fish jump. No persistent hostile actor. |
| Rainbow Salmon | highlands fishing | Unchanged | Unchanged | Highlands fish jump. No persistent hostile actor. |
