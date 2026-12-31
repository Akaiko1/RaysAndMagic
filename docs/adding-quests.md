# Adding quests

Read [shared authoring rules](content-authoring.md) and
[dialogue guidelines](content-authoring.md#dialogue). Quest definitions live in
`assets/quests.yaml`; the offer, turn-in, and service gates live on NPC choices.

## Terms and abbreviations

| Term | Meaning |
| --- | --- |
| 3D | Three-dimensional: a model with depth, not a flat picture. |
| ID | Identifier: the key that names a quest. |
| NPC | Non-player character: anything the party can talk to or use. |
| YAML | YAML Ain't Markup Language: the text format of the content files. |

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

Supported quest types are `kill`, `encounter`, `interact` and `collect`. An `interact`
quest matches a runtime interaction tag through `target_monster` and requires
`progress_text`; it needs a real producer of that tag, unless it has an `activity`,
which counts its own objectives. `target_monsters` supports
mixed target lists. A new quest type needs code, not just a new YAML string.

A `collect` quest completes once the party has each of its `target_items`
(`items.yaml` keys, one of each; `target_count` is their number), carried or
already set in the seal that takes it. The items stay where they are. It cannot
repeat. `dragon_statuettes` opens the beam between the pyramid and the desert
this way.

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

A prop stays where it is after its part of the errand is done, answers with its
`visited_message` and offers no row for that part. Three differ: a `forage` prop
is gone once taken, a prop with `hide_when_visited: true` of a quest with no
`activity` once used, and a step of a `sequence` keeps its row until the last step
is done. `carried: true` on the
`prop` block is for a thing the party takes along (the journal pages and the
measuring wheel of `solstice_expedition`): once credited, it is gone from the
map, so that is its only `prop` choice. It needs a quest with an `activity`
that is not a `sequence`, whose props have to stay for a new start. To make a
found page readable, add a `sheet` event on `quest_objective` to
`assets/story_events.yaml`; its header lists the fields.

The load refuses these errands, which would leave a run stuck:

- An objective counts on its own `map`: the NPC that does it must stand there and
  on no other map, or be laid out there by every layout. An NPC with `night_only`
  cannot do a part with `phase: day`.
- A prop does an objective with `event: interact`, a step of a `sequence` or a
  `forage` token. A jump or a crossing counts by itself and takes no prop.
- The party must be able to come to every quest a placed NPC offers, and to do
  every part of it. `requires_quest` on a `prop` or `give_quest` choice, and on
  every `info` choice the party opens to reach it, must name a quest the party can
  finish first. Only the prop of an `optional` objective may wait for a quest the
  party might never finish. No choice may wait for a repeatable one. A prop of a
  quest with no `activity` always counts as needed, even when there are more props
  than `target_count` asks for.
- The same holds for a quest that waits on something else: a kill target or a
  `requires_boss` sealed by `passive_until_quest`, an NPC with
  `appears_after_quest`, and a map whose only way in is an NPC choice or a
  schedule behind a `requires_quest` or a beam another quest lays
  (`on_complete_tiles`), or that has no way in at all. The regions of the open
  world are entered through the passages of `open_world.yaml`, so an island
  without one needs a ship. Every beam that takes the party away needs a second
  end it can jump to, one that stands on a map from the start included; an end
  with `auto_activate: false` only receives. The load does not judge
  terrain, spells, other tiles laid during play, the controls inside a chamber or what a
  shop has in stock. Of a hunt it follows only the seal and the `target_map`, not
  how many targets are left, which quest brings them or where they live. It takes
  a prop laid out by `active_prop_layouts` for one the party can come to. Check all
  of these by playing the quest.
- `quest_step` is for talk. A `prop`, `give_quest` or travel choice with it, or
  under an `info` choice with it, never counts as the way to a quest or into a
  map: another one must be there without it.
- An NPC that offers or takes in quests does props of those quests only: it is
  done after the last of them. A prop of a quest with no `activity` works once and
  its NPC is done with it: give it to the giver of that very quest, or to an NPC
  with no `give_quest` and no `turn_in_quest`. A `repeatable` quest needs
  `activity.objectives` for its props, except the delivery to its own giver, and
  takes no `on_accept_spawns`, which come once in a run, and no
  `on_complete_tiles`, which would go when the quest starts over.
- An NPC with a prop of a quest with an `activity` stands on the map only while
  the party holds that quest. It cannot offer or take in a quest, or carry a prop
  of another one. An NPC with `shop_dialogue` always stands, so it can. A receiver
  always stands too, but its panel takes nothing beside the shapes of one quest.
- An NPC in `active_props` or `active_prop_layouts` cannot sell, buy or be a
  receiver: place those on a map.
- An NPC with `summons` needs a `dialogue`, and takes no choice there besides
  `leave`: its summons are its choices. The same goes for a locked door and its
  lock. A loot crate and a spell lectern open no dialog: no choices, no summons.
  Each `statuette` is an item with `type: quest`.
- Every tile a quest names (`from`, `to`, `marker_x` and `marker_y`,
  `on_complete_tiles` and both kinds of spawns) lies inside its own map. A tile
  it lays, a prop and a monster keep off the cells of doors, of buildings and of
  switches (`adventure.controls`). No monster is placed on a map with
  `respawn_days` or `opening_owned`: it puts back only its own monsters, and one
  that comes once in a run would be lost. An NPC with `summons`, or with an
  `encounter` that comes once (`quest_id`, `first_visit_only` or
  `hide_when_visited`), does not stand on such a map either.
- `from` and `to` belong to a jump or a crossing; an `interact` objective takes
  neither.
- `dormant_sprite` is the sprite of an NPC in the other half of the day than its
  part counts in: it needs a part with a `phase`, and an NPC that has a sprite and
  is there day and night.
- `requires_boss` names the boss of an adventure map (`adventure.boss.monster` in
  `map_configs.yaml`), and `item` an item in `items.yaml`.

`completed` is the line for the part that finishes the errand. A prop that can
never be the last needs none: its objective is optional, a counted one requires
it, or it is not the end of a `sequence`.

### Quest devices

`quest_panel` on an NPC opens it as a panel worked with the pointer instead of a
list of choices. The panel's text is the NPC's `greeting`, `active_message` while
the errand is under way and `visited_message` once it is done. The shipped
examples are in `solstice_anchors` and `solstice_schedule`.

- `quest_panel: receiver` is four hollows for four shapes. Every shape has two
  props with the same `element` (`fire`, `earth`, `water` or `air`): one on the
  stand the party takes it from, one among the receiver's own choices. The
  objective of the second names the first in `requires`, and nothing else; it
  takes no `optional`, `phase`, `requires_boss` or `item`, and its
  choice no `requires_quest` or `quest_step`. A stand's shape floats over it from
  the time the errand comes to its part until it is taken, also while the part's
  `phase`, `requires_boss` or `item` is still wanting; the receiver shows each one
  laid in it. A receiver stands on
  its map before, during and after the errand.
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
  | `sun_reading`, `moon_reading` | The two objectives that show them: optional `interact` ones with no `requires`, `requires_boss` or `item`, the first with `phase: day`, the second with `phase: night` |
  | `discharge_share` | Damage of a dead plate, as a share of every hero's full health |
  | `discharge_type` | Its damage type |

  Every board can be cleared without a guess; sizes and counts that rarely leave
  such a board are refused at load. With no reading taken the first
  press is a gamble, and the rest follows from the numbers.

  A level disc floats over the board's NPC, its seven lamps lit in turn as the
  plates go down. A sun floats over the NPC whose prop token is `sun_reading` and
  burns by day; a moon floats over the `moon_reading` one and burns by night.
  Either goes dark once its plates are copied or the board is cleared. One stand
  shows one shape or mark: a second part with its own needs another stand.

A stand or a board whose choice has a `requires_quest` waits for that errand:
until then it shows its `greeting`, takes no click, and stays dark.

What floats needs a solid stand under it and grows with it. `prop_model.shape:
stand` (`small_prop`) is the one for a shape, the sun or the moon; `wide_stand`
is the low one for the disc, and the only one a solid `plates` NPC can have. The
party looks down on the disc, so the load refuses a `size_class` that lifts it to
eye height: `tiny_prop` fits. An NPC with a sprite plays the same part with
nothing over it.

`optional: true` marks an objective that only helps, such as the two readings:
it counts neither in `target_count` nor in the journal's tally, no counted
objective may require it, and no story event can wait for it. Its prop offers nothing more once the errand is finished
without it.

A delivery prop on the quest's own giver (Tovan's commissions) is the
quest's turn-in, with or without an activity token: its row shows only while
the quest is active, and the delivery that completes it pays the reward on
the spot (if the payout is refused, the journal still pays it). Such a giver
must not also author a `turn_in_quest` row for that quest; the load rejects it.

### Quest sites

A `quest_site` on an `encounter` object of `assets/npcs.yaml` stages a hunt: the
map's own monsters wait in it until the party disturbs them. The Sakura Garden
uses every kind. All keys are on the editor's Overlay page.

| `kind` | The object | Its keys |
| --- | --- | --- |
| `bargain` | 3D model `pond_dishes`, 1 to 3 occupants. They greet the party within `reach_tiles` and take `price` of `item` before they come out. Back after the hunt, they wait to be spoken to and take it again. | `group_size`, `item`, `price`, `reach_tiles`, `respawn_days`, `illustration`, `quote` (optional), `request`, `accept`, `refusal`, `missing`, `response`, `blocked` |
| `gather` | A plant that gives one `item` and regrows after `respawn_days`. | `item`, `respawn_days`, `dew` |
| `disguise` | 3D model `furled_parasol`, one occupant. It leans on the tree beside it. Once the quest is taken, a blow or a shot wakes it and every other one within the occupant's alert radius, walls or not. | `group_size`, `respawn_days`, `refusal`, `response`, `blocked` |
| `challenge` | A solid landmark with 1 or 2 figures of the sprite `perched` on it. | `group_size`, `perched`, `respawn_days`, `illustration`, `quote` (optional), `request`, `accept`, `refusal`, `response`, `blocked` |
| `barrier` | A solid landmark across a passage. While it stands, the hunt's target and the `guard` monsters are warded with `effect`. The giver hands out `item`; used beside one barrier, it burns them all. | `item`, `guard`, `effect`, `burn_seconds`, `respawn_days`, `variants`, `refusal`, `missing`, `response` |
| `drape` | Silk over open ground beside a tree whose `terrain_edge` is `grass`, `blossoms`, `bamboo` or `azaleas`. It goes with the barriers. | `height_tiles` |

Once the hunt is done, a beaten group is back `respawn_days` later and wakes the
same way, no quest needed. Behind a barrier only the `guard` monsters return,
awake, never the hunt's target; if the party stands near their places, they wait
a day longer. `after_quote`, `after_request` and `after_response` replace the
words once the hunt is done; an empty one keeps the first words.

`refusal` answers before the quest is taken, `missing` when the item is lacking,
`blocked` when the whole group has no room to land. `{price}` works in `request`, `accept`,
`missing` and `after_request`. A barrier's `variants` are more
pictures beside its own, one to a passage in map order, so that webs side by side
join. A drape has one picture and one size: make another object for another look
and paint them in mixed clusters.

The load fails, naming the object or the quest, unless all of this holds:

- `quest` is a one-off `kill` quest on the site's own map.
- Every hiding place finds at least one fixed spawn of its target. In map order,
  each takes its nearest ones, up to `group_size`; those left over roam the map
  as ordinary monsters and do not return. A monster two hunts want goes to the
  one whose quest id comes first in the alphabet. Wildlife and the day and night
  packs stay outside. A barrier chooses before all of them and takes every fixed
  spawn of the target and of the `guard`: it needs one of each, and shares
  neither with another barrier.
- The plants of a hunt cover the price of all its groups.
- A barrier's `item` has `barrier_tool` and opens no other hunt's barrier; its
  hunt has no other kind of site except drapes, and drapes need a barrier.
- The object has no condition of its own (`night_only`, `appears_after_quest`,
  `min_party_level`, `hide_when_visited`, `rejects_lich`, `talk_tag`).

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
      quest_messages:
        herb_path_patrol:
          accepted: "Good. Walk on the stones. The nettles grab whoever steps off them."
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

Everyone who gives or settles a quest talks in the portrait window, so the NPC
also needs a painting in `assets/sprites/interface/dialogue/`
([sizes](../assets/IMAGE_SIZES.md#interface)) and an entry under its key in
[dialogue_portraits.yaml](../assets/dialogue_portraits.yaml): the reading rate,
what moves in the background and, for a person, the eyes and the mouth. The
comments at the top of that file explain each key. The game does not start, and
the map editor does not save, without the entry.

Use per-choice `requires_quest` to gate the next offer in a chain. Completion
and claiming the reward are distinct: this gate requires the prior reward to
have been claimed. NPC-level `requires_quest` withholds a service until that
condition holds. `quest_messages` supplies per-step dialogue for multi-quest
NPCs; avoid repeating the entire tutorial in every state. Its `accepted` line is
required of everyone who gives a quest: the NPC says it in the open window as the
party takes the errand, so end it on a warning, a wish or a detail of the place,
not on the objective the journal already holds. It is skipped when taking the
errand completes it at once (the last of its prey was already dead): the talk goes
straight to the reward.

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
on save load. `on_complete_message` is a log line for that moment, told
whether or not the journal shows the quest. A `hidden` quest needs a story
event that reveals it, unless it is `auto_claim` and has this line. `on_complete_spawns` fires once; each entry requires a stable `id`,
`map`, `x`, `y`, and `monster`. Optional `on_entry` defers it until arrival.
One cell is changed by one quest only. Coordinates and quest markers stay
map-local. A marker of the world map is a tile (`marker_x`, `marker_y`,
`marker_map`), or `marker_tile_of: <quest>`: the one tile that quest lays on
`marker_map`, so the marker follows when the map editor moves the beam. Never change a spawn ID just to
reorder a list: that ID records whether the event has already happened.

## Verify

Run [shared verification](content-authoring.md#verification). Play the whole
offer -> progress -> completion -> turn-in -> concluded sequence. Verify wrong
targets/maps do not advance it, reward claiming is not duplicated, and save/load
preserves each state. For repeats, test the actual calendar boundary; for world
changes, test leaving and returning in both split and stitched modes.
