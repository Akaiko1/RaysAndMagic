# Adding quests

Read [shared authoring rules](content-authoring.md) and
[dialogue guidelines](content-authoring.md#dialogue). Quest definitions live in
`assets/quests.yaml`; the offer, turn-in, and service gates live on NPC choices.

## Define the objective

This example uses the existing forest goblins. Keep `target_map` as the source
map key, including when that map is part of the stitched world. A monster counts
for the map it was created on, even after it chases the party into another
region.

```yaml
quests:
  herb_path_patrol:
    name: "The Herb Path"
    description: "Goblins have taken the path to Mara's herb beds. Kill {target_count} Goblins in the forest, then return for payment."
    type: kill
    target_monster: goblin
    target_count: 3
    target_map: forest
    is_starting_quest: false
    rewards:
      gold: 40
      experience: 80
      item_pool: [health_potion]
```

Quest text reads counts and rewards from the definition: `{target_count}` is
the effective quota, `{item_count}` the count of a single item-delivery
objective, `{gold}` the gold reward. They resolve in the journal description,
the NPC's `confirmation_body` and the quest's own choice labels; any other
placeholder fails the load.

Supported quest types are `kill`, `encounter`, and `interact`. An `interact`
quest matches a runtime interaction tag through `target_monster` and requires
`progress_text`; it needs a real producer of that tag. `target_monsters` supports
mixed target lists. A new quest type needs code, not just a new YAML string.

For example, this objective uses the existing arena victory event. It starts
active, so it does not need a new giver:

```yaml
quests:
  first_practice_victory:
    name: "A Place in the Sand"
    description: "Win one champion duel in the arena."
    type: interact
    target_monster: arena_duel
    target_count: 1
    progress_text: "champion duels won"
    is_starting_quest: true
    rewards:
      gold: 25
      experience: 50
```

For an authored interaction prop instead, pair its `action: prop` choice with a
`prop` block naming the same tag and the required state-dependent response text.
Use a shipped valve or lamp as the complete prop example. `target_map` is not
supported for `interact` quests; the event/prop establishes the objective.

A prop stays where it is after its part of the errand is done: it answers with
its `visited_message` and offers no row for that part. `carried: true` on the
`prop` block is for a thing the party takes along (the journal pages and the
measuring wheel of `solstice_expedition`): once credited, it is gone from the
map. It needs a quest with an `activity`. To make a found page readable, add a
`sheet` event on `quest_objective` to `assets/story_events.yaml`; its header
lists the fields.

`completed` is the line for the part that finishes the errand. A prop that can
never be the last needs none: its objective is optional, another one requires
it, or it is not the end of a `sequence`.

### Quest devices

`quest_panel` on an NPC opens it as a panel worked with the pointer instead of a
list of choices. The panel's text is the NPC's `greeting`, `active_message` while
the errand is under way and `visited_message` once it is done. The shipped
examples are in `solstice_anchors` and `solstice_schedule`.

- `quest_panel: receiver` is four hollows for four shapes. Every shape has two
  props with the same `element` (`fire`, `earth`, `water` or `air`): one on the
  stand the party takes it from, one among the receiver's own choices. The
  objective of the second names the first in `requires`. A stand's shape floats
  over it until the party takes it; the receiver shows each one laid in it. A receiver
  stands on its map before, during and after the errand.
- `quest_panel: plates` is a board of plates with dead ones among them. It comes
  and goes with the errand like any other prop, so it needs no `active_message`.
  Its single prop choice credits the objective that carries a `plates` block.
  Clearing the board is all that objective asks: it takes no `phase`,
  `requires`, `requires_boss`, `item` or `optional`.

  | Key | Meaning |
  | --- | --- |
  | `size` | Plates along one side, 4 to 8 |
  | `dead` | Plates that discharge |
  | `sun_share` | Share of the safe plates the day reading shows; the night reading shows the rest |
  | `sun_reading`, `moon_reading` | The two objectives that show them |
  | `discharge_share` | Damage of a dead plate, as a share of every hero's full health |
  | `discharge_type` | Its damage type |

  Every board can be cleared without a guess. With no reading taken the first
  press is a gamble, and the rest follows from the numbers.

  A level disc floats over the board's NPC, its seven lamps lit in turn as the
  plates go down. A sun floats over the NPC whose prop token is `sun_reading` and
  burns by day; a moon floats over the `moon_reading` one and burns by night.

What floats goes with any NPC that plays the part. `prop_model.shape: stand`
(`small_prop`) is the solid stand for one shape, the sun or the moon;
`wide_stand` (`tiny_prop`) is the low one the disc floats over.

`optional: true` marks an objective that only helps, such as the two readings:
it counts neither in `target_count` nor in the journal's tally, no counted
objective may require it, and no story event can wait for it. Its prop offers nothing more once the errand is finished
without it.

A delivery prop on the quest's own giver (Tovan's commissions) is the
quest's turn-in, with or without an activity token: its row shows only while
the quest is active, and the delivery that completes it pays the reward on
the spot (if the payout is refused, the journal still pays it). Such a giver
must not also author a `turn_in_quest` row for that quest; the load rejects it.

## Connect an NPC

Install this entry together with the quest above, then place it using
`@` plus `>[npc:herb_path_mara]` as shown in the [NPC guide](../how_to_add_a_new_npc.md#step-2-place-the-npc-in-a-map).

```yaml
npcs:
  herb_path_mara:
    name: "Mara the Herb-Picker"
    type: quest_giver
    sprite: elf
    render_category: npc
    size_class: person
    dialogue:
      greeting: "The goblins have my herb path. They can keep the nettles, but I need the feverleaf."
      active_message: "Three goblins, then the path is ours again. Mind the nettles."
      completed_message: "No shouting from the herb beds? Good. Here is your pay."
      visited_message: "The feverleaf is coming back. So are my customers."
      choices:
        - text: "We will clear the path."
          action: give_quest
          quest_id: herb_path_patrol
        - text: "The path is clear."
          action: turn_in_quest
          quest_id: herb_path_patrol
        - text: "Leave."
          action: leave
```

Use per-choice `requires_quest` to gate the next offer in a chain. Completion
and claiming the reward are distinct: this gate requires the prior reward to
have been claimed. NPC-level `requires_quest` withholds a service until that
condition holds. `quest_messages` supplies per-step dialogue for multi-quest
NPCs; avoid repeating the entire tutorial in every state.

## Rewards, repeats, and world changes

Rewards support `gold`, `experience`, `arena_points`, and `item_pool` (one random
item key). Explicit weapons belong in encounter reward chests, not `item_pool`.
`auto_claim` is for objective-only quests; repeatable quests require an explicit
claim.

`repeatable` is omitted for a one-off quest, or is `day`, `night`, or an interval
such as `3d`. It is not a boolean. Phase repeats reset at the named phase;
interval repeats are measured from claiming. `fixed_quota: true` is for
non-exterminate kill quests that accumulate progress across replenishing packs.
Coordinate quest targets with the actual spawn source and its `quest_progress`
policy; spawning a monster does not automatically opt every source into quests.

`on_complete_tiles` applies tile-key changes on completion and reapplies them
on save load. `on_complete_spawns` fires once; each entry requires a stable `id`,
`map`, `x`, `y`, and `monster`. Optional `on_entry` defers it until arrival.
Coordinates and quest markers stay map-local. Never change a spawn ID just to
reorder a list: that ID records whether the event has already happened.

## Verify

Run [shared verification](content-authoring.md#verification). Play the whole
offer -> progress -> completion -> turn-in -> concluded sequence. Verify wrong
targets/maps do not advance it, reward claiming is not duplicated, and save/load
preserves each state. For repeats, test the actual calendar boundary; for world
changes, test leaving and returning in both split and stitched modes.
