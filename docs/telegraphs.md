# Telegraphs, attack speed and turns

A monster that announces a strike stands still until it lands. In real time that
takes 1.25 seconds. In turn-based play it takes two of the monster's turns: one
to set the mark, one to strike. Attack speed never splits a telegraph into parts.
The rules are the same in the Fast and Classic turn styles.

## Terms and abbreviations

| Term | Meaning |
| --- | --- |
| RT | Real time. |
| TB | Turn-based play. One round stands for 3 seconds. |
| own telegraph | The `telegraph` ability in `assets/monsters.yaml`, on every difficulty: the Solstice monsters and the Bell Wraith. |
| campaign telegraph | An announced move of Hard and Impossible: an elite's signature, Crushing Blow, Take Aim, a boss's Ground Break. |
| quick move | A move of Hard and Impossible with no warning: Volley, Arc, Life Tap, Follow Through and the like. |
| swings | The ordinary blows or shots of one attack action. |
| fraction | The part of a swing left over after an action, kept for the next one. |

## Attack speed

`attack_cooldown_multiplier` is the one attack speed of a monster.

| Mode | What it sets | Kasa Obake (0.5) | Green Dragon (0.6) |
| --- | --- | --- | --- |
| RT | The pause between blows: 1 second times the multiplier | 0.5 s | 0.6 s |
| TB | Swings per attack action: 1 / multiplier, 1 to 8 | 2 | 1.67, so 2, 1, 2, 2, 1, 2 |

The fraction is saved with the game and survives a switch between the modes.
There are two exceptions in TB. Champions always make 2 swings. A monster slower
than one swing per action still makes one: today that is the Bronze Gatekeeper.

### Running from a fight

In RT an ordinary monster may run once in its life. It rolls a 50% chance at the
end of the first full pause after its tenth attack. If the party steps out of its
reach during that pause, the roll waits for the next one. If the roll comes up, it
runs for 7 seconds and then comes back, as long as the party is still near.
Whatever the roll says, it never runs again. The count goes on through a new fight
and through a saved game.

An attack counts when it strikes, shoots or casts at somebody, hit or miss; a
champion's two hands count as one. What a monster does for itself or its own side
(a heal, a stone skin, a Hunting Cry), the mark of a telegraph and the strike under
it do not count.

A monster under its own telegraph makes no roll, so the strike always comes.
Bosses and fixed guns never run. In TB there is no roll at all. Fear spells are
a separate rule and work in both modes.

## What a telegraph costs

| Step | RT | TB |
| --- | --- | --- |
| Mark | Takes the place of an attack. The monster stands for `combat.telegraph_seconds` | Takes the place of an attack or a step. The turn ends there |
| Party's answer | Leave the marked tiles, or stop the monster | The party's whole turn |
| Strike | At the end of the warning | On the monster's next turn, which the strike uses up: no step and no ordinary attack |
| Afterwards | It may walk at once. The next attack waits for the usual pause | An ordinary turn |

A strike that hits nobody costs the same. The warning is rounded up to whole
turns and the rest is dropped, so 1.25 seconds are one turn and nothing is saved
for the next warning.

`cooldown_seconds` of an own telegraph is also rounded up to whole turns, without
a remainder: 8 seconds are 3 turns, 10 seconds are 4. It runs from the mark, so
the strike turn is inside it. A telegraph that is ready while the party is out of
range waits. It never leads to two marks in a row.

### Saved swings

A turn that goes to a telegraph goes whole, with every swing that was due in it.
A swing that the fraction had added is lost with the others. The fraction that
is left after the count carries on, as if the monster had made its swings.

Two kinds of turn leave the count alone, because no attack was under way: both
turns of an own telegraph, and the turn in which an elite or a boss opens the
fight with a mark. The Bell Wraith is the exception among own telegraphs. It
rolls Death Knell as part of an attack, so the swings of that turn are spent.

A quick move replaces one swing, or the step when the monster uses it on the
way to the party. The other swings of the turn follow at once.

## Examples

Cinder Hound, one swing per action, Cinder Charge every 8 seconds:

| Enemy turn | What it does |
| --- | --- |
| 1 | Marks the lane |
| 2 | Charges along the mark |
| 3 | Ordinary attack or step |
| 4 | Marks again |

An elite Green Dragon that rolls its signature on the first turn of 2, 1, 2:

| Enemy turn | Swings due | What it does |
| --- | --- | --- |
| 1 | 2 | Announces. Both swings are lost |
| 2 | 1 | Strikes. That swing is lost |
| 3 | 2 | Two ordinary swings. The count went on as scheduled |

A Kasa Obake on Hard that rolls Follow Through: one hit at 125%, then its second
ordinary swing in the same turn.

## Exceptions

- **Entangle** strikes as it is announced. It costs one swing or one step, and the
  monster fights on while the hero is bound.
- **Broken before the strike.** Silence, or a weapon with `break_telegraph`, takes
  the telegraph away for good and its cooldown runs on. The monster has its next
  turn for an ordinary action. A stun takes the telegraph and the turn.
- **A boss calls help first.** The Samurai Warlord, Sakura Jorogumo and the Orc
  Warlord roll their summon before anything else in the turn. When it comes up
  while Ground Break stands, it takes the turn and the strike lands a turn later.
- **Lanes and zones of a map** belong to the map. They keep their own
  `warning_seconds`, run on their own clock and take no turn from anyone.
- **Second enemy action.** A party that attacks and then moves in the same turn
  gives every enemy a second action. A monster with a standing mark does not use
  it. After the strike the two kinds differ: one with an own telegraph sits the
  second action out, an elite or a boss walks or attacks as usual.

## Where it lives

| Rule | Place |
| --- | --- |
| Length of a monster's warning | `combat.telegraph_seconds` in `assets/balance.yaml` |
| Lanes and zones of a map | `warning_seconds` in `assets/map_configs.yaml`, [environment_effects.go](../internal/game/environment_effects.go) |
| Summon roll of a boss | `runBossSpecials` in [boss.go](../internal/game/boss.go) |
| Running from a fight | `ai.flee_after_attacks`, `ai.flee_after_attacks_chance` and `ai.flee_seconds` in `assets/balance.yaml`, `losesNerve` in [monster_ai.go](../internal/monster/monster_ai.go) |
| Swings per action and the fraction | [turn_based_cadence.go](../internal/monster/turn_based_cadence.go) |
| Turns of an own telegraph | `runTelegraphedAction` and `tickMonsterTelegraphs` in [monster_telegraphs.go](../internal/game/monster_telegraphs.go) |
| Turns of a campaign telegraph | `runChallengeCast` and `campaignOpeners` in [campaign_pressure.go](../internal/game/campaign_pressure.go) |
| Quick moves | `tryChallengeMove` in [campaign_actions.go](../internal/game/campaign_actions.go) |
| Fields of the `telegraph` ability | [How to add a new monster](../how_to_add_a_new_monster.md) |
| Moves, their shares and cooldowns | [Hard and Impossible monster rules](campaign-bestiary.md) |
