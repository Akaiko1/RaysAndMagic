# Camp talk: the heroes speak at rest

The game loads one catalog from [assets/camp_talk/](../assets/camp_talk/).
Scene IDs, not file paths or positions, identify conversations in saves.

## Terms and abbreviations

| Term | Meaning |
| --- | --- |
| AI | Artificial intelligence; here, in the title of the Valve talk on dialogue rules. |
| ASCII | American Standard Code for Information Interchange: the plain character set all game text uses. |
| Beat | One story event of assets/story_events.yaml (prologue, tower, raising...). |
| Cast | The heroes or roles a scene needs; a scene plays only when the active party can fill them. |
| DEFAULT | A working design assumption. |
| Event | Something that happened since the last rest and waits for a scene: a kill, a fall, a level, a promotion, a kill line Oruun said. |
| GDC | Game Developers Conference. |
| Line | One spoken sentence or two, by one speaker. |
| MM, MM3-5 | Might and Magic; Might and Magic III, IV and V, the register model for all game text. |
| Pair scene | A scene written for two named heroes. |
| Role | A cast slot filled by trait instead of by name ("a wary hero"). |
| Scene | 1 to 4 lines that play together over one rest. |
| Tell | A physical oddity a hero states flatly; it hints that the magic is machinery. |
| Chain | Scenes linked by `after`: one hero's or one pair's story, played over many rests. |
| Thread | A hero's own story in the bible below, played as a chain. |
| Trait | One word from the closed list below that a role can ask for. |

## Decisions

1. Decided (2026-11-29): Gareth and Lysander are women. Auberon and Kael are
   men; the other 15 heroes are women. Pronouns are one roster field, and
   every line that refers to a hero in the third person uses a placeholder,
   so changing a hero's pronouns is a one-field edit, never a rewrite.
2. DEFAULT: the sorceress Vaelith keeps her name and is tied to the Solstice
   regulator Vaelith: her mother copied the name off a chamber door in the
   jungle ruins. No rename.
3. DEFAULT: the register is MM3-5 as everywhere else. Camp talk may be warmer
   and drier than quest text (teasing, small jokes, plain affection), but stays
   short and concrete: one or two sentences a line, no metaphor, no mood.
4. DEFAULT: the party is always 4 heroes; the system and its tests assume it.

## Before this work

At a rest the camp scene showed the party round the fire. Oruun, the
Lamp-Captain, sometimes spoke over it (assets/watcher.yaml): a story line
always, a random one with `camp_chance` 0.2, at most 15 random lines a run.
The scene held until his words were read, and the line went to the log. The
heroes said nothing.

## What the heroes talk about

| Kind | Who speaks | When |
| --- | --- | --- |
| `oruun` | named heroes or roles | Oruun spoke at this rest, or said a kill line since the last rest. |
| `event` | named heroes or roles | Something happened since the last rest (a kill, a fall, a level, a promotion), or a story gate opened (a beat seen, a quest done, a region reached). |
| `solo` | 1 | A hero says something about themself, the place, the road. |
| `pair` | 2 | The two of them, their history, their quarrel. |
| `group` | 3 or 4 | Talk any party can hold: watch order, food, the weather. Per-hero variants give each speaker their own words. |

A chain is any scene whose `after` names another scene: it tells a hero's or
a pair's story over a run, one scene at a time.

## Choosing what plays

At most one scene a rest, after the captain's words. Order:

1. A reaction to the captain, if the party can cast one.
2. Otherwise an event: a kill, a fall, a level or a promotion.
3. Otherwise an event scene a gate opened (a story beat, a quest done, a
   region): one with `until` first, then a story beat or a quest, then a
   region, at random within each tier.
4. Otherwise, with chance `camp_talk.idle_chance`: any open solo, pair or
   group scene, at random.

Steps 1 and 2 answer a moment that passes, so the most specific scene wins,
ties at random. A scene that names its heroes beats one cast only by roles
(the fallbacks), and a scene in a chain - a hero's or a pair's story - beats
talk outside one, so a thread keeps its moment against other scenes about
the same kill. Then a reaction to the line said at this rest beats one to an
earlier kill line, and a scene that names the line beats one that names its
topic. Among events a kill beats a fall, a fall a level or a promotion. Then
more named heroes, trait roles and conditions make a scene more specific.
Step 3 comes after the events because a kill expires in
`event_wait_rests` rests, while most gate scenes only wait a rest. Its tiers
put first what is most at risk: an `until` can close a scene for good, a
beat's moment fades, a region's talk keeps until the party camps there
again. Within a tier the pick is random, because a ranking there is a fixed
queue - after a reload, or with several beats behind the party, the same
scenes would come in the same order every time. Step 4 is random so that a
party's six pairs do not crowd out its four heroes' own lines. A scene plays once a run. When a step has nothing castable, the next
step runs.

Events wait. An event that nothing answers at this rest stays for
`camp_talk.event_wait_rests` rests. A rest counts against that wait only
when its talk had its chance: a rest where Oruun spoke answers only him, and
a rest whose scene was skipped before its first line keeps the event for a
later rest; so a scene is not lost because the right
hero was in the reserve that night. Baldur's Gate 3 picks the highest-priority
eligible camp event at each long rest, and players lost companion talks to
that queue when they rested too little ([TechRadar](https://techradar.com/gaming/consoles-pc/baldurs-gate-3-mod-makes-it-harder-to-miss-those-companion-chats));
gate scenes and chains therefore do not expire, they only wait for their
heroes (an `until` can still close one, hence step 3's first tier).

A chain's next scene plays `camp_talk.chain_gap_rests` rests or more after
the scene it follows, so a pair's story does not run on four nights in a
row; a gate scene waits that gap like ordinary talk. A reaction or a kill,
fall, level or promotion scene in a chain answers its moment at once: the
event waits only `event_wait_rests`, and a gap could outlast it.

## Data

By the rule that data lives with its kind:

- **The roster** in config.yaml: `pronouns` on every hero
  (`characters.starting_party`, `captives`, `tavern_recruits`) names a set of
  `characters.pronoun_sets` (he, she, they: the word for each of the
  placeholder fields he, him, his); the config loader refuses a hero without
  one and a set that lacks a form.
- **assets/camp_talk/catalog.yaml**: `traits`, `coverage` (the quotas checked by
  TestCampTalkCoverage), `max_text_chars` and `voices` (traits per roster hero).
  The other files each hold one nonempty `scenes` list. Choose the file by
  cast, regardless of the trigger:
  - `shared.yaml`: any roles (even alongside named heroes), or groups of 3-4.
  - `heroes/<key>.yaml`: exactly one named hero, no roles.
  - `pairs/<key>.yaml`: two named heroes, no roles. The later hero in roster
    order owns the pair, regardless of speaking order. The first roster
    hero has no pairs file. Use lowercase hero keys.

  The loader derives required files from the roster in the order above.
  It resolves IDs, chains and gates across all files. Keep IDs stable when
  moving scenes; reordering the roster may require moving pairs.
- **config.yaml `camp_talk`**: `idle_chance`, `event_wait_rests`,
  `chain_gap_rests`.
- **assets/watcher.yaml**: `topics` (the closed set) and each line's
  `topics`.
- **assets/camp_art.yaml `lighting.talk`**: the speaker's and the listeners'
  firelight and how fast it passes between speakers.

```yaml
# catalog.yaml (excerpt)
voices:
  gareth: {traits: [proud, blunt, wary]}
  nyra:   {traits: [greedy, wry, wary]}
```

```yaml
# pairs/nyra.yaml
scenes:
  - id: gareth_nyra_pier_six
    kind: pair
    cast: [gareth, nyra]
    lines:
      - {by: nyra, text: "You arrested me once. Pier Six. You were taller then."}
      - {by: gareth, text: "I was the same height. You were standing on a crate."}
```

```yaml
# shared.yaml
scenes:
  - id: group_watch_order
    kind: group
    roles: {a: {trait: wary}, b: {trait: reckless}, c: {}}
    if: {night: true}
    lines:
      - {by: a, text: "Somebody keeps watch tonight."}
      - {by: b, text: "{a.name} just volunteered. Look at {a.his} face."}
      - {by: c, text: "Wake me for the second half.", variants: {celestine: "Wake me for the second half. I will bring tea."}}
```

```yaml
# heroes/grikka.yaml
scenes:
  - id: grikka_oruun_crown
    kind: oruun
    cast: [grikka]
    if: {oruun_line: [kill_orc_warlord]}
    lines:
      - {by: grikka, text: "So that is the voice that promised my uncle a crown. I will know it again."}
```

Fields:

- `cast` names roster keys; `roles` fill slots by `trait` and `not_trait`,
  each role a different hero. A scene may have both: Celestine (cast) tends
  whoever fell (role).
- `kind`: `oruun | event | solo | pair | group` (closed set). An `oruun` scene
  needs `oruun_line` or `oruun_topic`; an `event` scene needs an event or a
  story gate; `solo`, `pair` and `group` take neither and cast 1, 2 or 3-4.
- `if`: conditions from the table below, all of which must hold. A list of
  keys holds when any one does; a list of participants needs every one.
- `after`: scenes, beats or captain lines that must all be seen; `until`: any
  one of them seen closes the scene.
- Text placeholders: `{a.name}`, `{a.he}`, `{a.him}`, `{a.his}`, capitalised
  `{a.He}` to start a sentence, for any participant. A hero's third-person
  pronouns always come from a placeholder.
- `variants` replace a role's line when the named hero fills the role.

Conditions (closed set):

| Condition | Holds when |
| --- | --- |
| `night`, `hurt` | The rest is at night; a hero lay down below half health. |
| `scene` | The camp picture is one of these (camp_forest, camp_dungeon...). |
| `region` | The party camps in one of these maps. |
| `quest_done` | One of these quests is done, its reward taken or not. |
| `quest_claimed` | The reward of one of these quests is taken, from its giver or in the journal; its lines must hold for both. |
| `killed` | One of these monsters (or any `boss`) was killed since the last rest. |
| `fell` | These participants were knocked out since the last rest. |
| `level_up`, `promoted` | These participants gained a level; were raised to Archmage or made a Lich. |
| `form` | A participant is an Archmage, a Lich, or neither (`none`). |
| `was_captive` | These participants were freed from the Mountain Prison this run. |
| `oruun_line`, `oruun_topic` | The line Oruun said at this rest, or a kill line since the last rest, by id or by topic. |
| `rests_min` | At least this many rests this run, this one counted. |

There is no `raised` condition: every fall ends in a raising, so `fell`
carries the story.

Oruun's topics: `tower, light, fire, sea, wounds, sleep, archmage, dragons,
rot, enforcer, ruins, praise`. A hero's reaction can answer one line or a
whole topic.

Captives are whoever the jail holds in this run: a custom party can put
Auberon in the starting four and jail two others. Prison talk therefore keys
on `was_captive`, never on a name.

## Presentation

The words over a rest are one queue: Oruun's remark first, then the scene's
lines. Each shows in the strip above the viewport's foot, a hero's under the
hero's name in heading ink, Oruun's in his teal after his light blinks. While
a hero speaks, that figure's firelight lifts (`lighting.talk.speaker`) and the
others dim (`listener`), passing to the next speaker over `ease_seconds`.

Space, Enter or a click: words still fading in show at once; words already up
are read and the next voice begins. A press never passes a voice whose words
have not appeared (the picture may still be loading): every voice that is
passed has been shown, spent and logged. The scene holds until the last voice is
read. A voice is spent and logged when its words appear; hero lines go to the
log in their own fire-coloured tone. Escape ends the talk: a remark or a scene
whose words never showed stays unspent for a later rest, a scene already
begun goes to the log whole. (Before this work Escape acted like Space on the
captain's remark.)

## Saving

`camp_talk` in the save: `seen` (scene ids in the order played, each with the
rest it played at), `events` (fact, key, rests left), `rests` (rests this
run), `captives` (heroes freed from the Mountain Prison). Old saves start
empty; scenes no longer authored are dropped on load. Saves never store text.
A save from before camp talk has no record of who the Mountain Prison held (a
custom party jails any two heroes), so its `was_captive` scenes wait for a
new run.

## Validation and tests

The loader rejects, naming the file and the key: an unknown hero, trait,
topic, beat, quest, monster, map or camp scene; a roster hero without a voice;
a kind that does not fit its conditions or its cast size; a `by` that is not
in the scene; a placeholder for an unknown participant or field; a variant on
a named hero's line or for a hero the role cannot hold; a duplicate id or one
shared with a beat or a captain line; an `after` cycle; a `form` or `promoted`
condition on a named hero who has no promoted art and so can never be raised;
non-ASCII text; a line longer than `max_text_chars` (150) with names filled
in.

Tests (internal/game/camp_talk_test.go): selection order and specificity; an
event waits for its hero and expires; a fall and a level cast their hero;
chains keep their gap, `until` closes; idle talk rolls its chance and casts
roles by trait; names and pronouns fill in; the voice queue through the real
rest (press, read, Escape, logging); the state across a save; bad values
refused with file and key; coverage against `coverage`. Quotas start at 0 and
rise with each content batch.

Playtest: `bin/test_dialogs.command` starts four random roster heroes at
level 50 with the captain introduced and every chance at 1, so each rest and
each boss kill speaks (docs/test-scenarios.md).

## Volume and order of work

Append a recruit to the roster, add their voice in the catalog and write
one hero file and one pair file. The latter includes both sides of every
new conversation. Existing pairs need no new scenes.

With N existing heroes, budget `solo + N * pair + oruun` scenes using
`coverage` from the catalog. A one-hero event counts toward solo, but a
reaction to Oruun does not. A pair's reaction counts for both the pair
and Oruun, so the minimum is `solo + max(N * pair, oruun)`. For example,
with 19 existing heroes and quotas of 10 each, that is 210 scenes with
separate reactions, or 200 if 10 of the 190 paired scenes answer Oruun.

The coverage test enforces the three quotas in `coverage`. When Oruun speaks
at a rest, the heroes answer him or keep quiet. Each of his lines has a
generic reaction that any two heroes can give when no named reaction fits.

## Facts set in the lines

Small facts the lines established. New lines must not contradict them.

- Gareth: six years in the Seabright watch under Brannoc; her mother mends
  nets by the fish market; she arrested Nyra on Pier Six.
- Lysander: turned away at fourteen, stood three days in the rain at the gate;
  marks books in green ink; the Tower's lower library.
- Celestine: nine priests went up to the Tower; their grey hems are among the
  Nexus dead.
- Silvelyn: forester's daughter, an eleven-mark fine, a lodge to the east,
  named after her father's hound; Brinna's grandmother bought her venison.
- Auberon: the Gatewardens' charter (article one kneel to the Archmage, eight
  silence at meals, twelve bread and water at night); eleven weeks in the
  cage when he was a captive.
- Only Lysander, Vaelith and Mirelle can become Archmage or Lich (they alone
  have the art); lines about other heroes raised are impossible.
- Mirelle: the elf ground starts at the stream; the jailers called her an
  ash-walker; she eats no deer.
- Nyra: named after a ferry that sank; the buyer's boat had no oars.
- Grikka: orcs keep the west bank of the jungle river; her clan called the
  Gorilla Titan the Old Man and never hunted it; her orc side is her mother's,
  the Warlord is her mother's brother; she left the night the idols came.
- Vaelith: her mother painted the ruin doors' hours on a mule saddle and kept
  a bronze stall in Dunehold; the name door is in the ruins' outer court.
- Auralis: the alms house prayed for the Lich King; its door was barred the
  night he walked out.
- Brinna: her hamlet is off the north road of the Elvish Forest; she notches
  her meal count on the pot handle; the God of Death bore the same stamped
  letters as her coin.
- Gwen: won her first purse at twelve, nine silver.
- Sora: her temple stands on the Sakura Garden hill; she swept the seal room
  four years; a Tower priest brought the seal paper.
- Isolde: six years on the Tower's outer gate, then the inner door; forty
  guards were cut when the seat fell empty; Celestine's priests passed her
  door in spring; no guard stands the Tower gate now, the magisters answer it.
- Mara: a surveyor named Pell walked with her crew; she set Velna's west
  marker.
- Elara: four years an apprentice in Seabright.
- Kael: forty years on the roads, twenty of them guiding Dunehold caravans.
- Anahit: eleven years the knife of a Seabright jeweler, a gold piece for
  every knife she caught; the first knife bore his stamp and his apprentice's
  crooked sun; she put the girl on the Highland coach with his purse.
- Yael: drew the plates of a cheap Highland road guide; her Seabright printer
  cropped the feet for his brother's stable advertisement; her first journal
  went into a stream; the printer's boy sails her flyleaf as a paper boat.

## Rules for hero talk

- The heroes are natives. None of them knows that the Light is machinery,
  and no line says it. Oruun is "Oruun" or "the Lamp-Captain" to them.
- Tells are stated flatly, as facts: "The barrel stays cold after a hundred
  shots." Each hero owns one family of tells (listed below) so the same oddity
  does not come out of three mouths.
- No hearsay framing, no rhetorical questions, no em-dash poetry. Humor comes
  from character, not from punchlines in every line.
- A hero's line must read true in any order the player can reach: bosses die
  in any order, and the Lich and the Raising are optional.
- Give each scene at least two jobs: reveal the speaker, develop the pair's
  relationship, make a point, or carry subtext. Read a hero's scenes together
  to catch repeated tells such as Brinna invoking her grandmother. Reactions
  keyed to a topic must fit every Oruun line that can trigger them.
- Use the game's American spelling. The [dialogue style guide](dialogue-style.md)
  includes short Might and Magic examples for voice and register.

## Hero bible

Each entry: race and class, home, traits, how the hero speaks, the tell they
own, the thread (stages and what opens them), and sample lines that set the
voice. New world facts are marked [new].

Traits (closed set): `devout` trusts the Light and the Tower; `doubter`
questions them; `practical` thinks of food, gear and pay; `curious` asks how
things work; `proud` minds rank and name; `blunt` says it plainly; `wry` dry
humor; `warm` looks after the others; `wary` expects trouble; `reckless` goes
in first; `greedy` counts loot; `bookish` reads and knows old names;
`superstitious` keeps charms and omens.

### Gareth (she, human knight)

Home: Seabright. Served six years in the harbor watch under Brannoc. Went
grey at nineteen, the night the Culverts flooded. Traits: proud, blunt, wary.
Speaks in short orders, counts exits and heads, calls the camp a post. Tell:
lamps in rows under the water, which she saw the night of the flood and was not
believed. Thread: (1) the flood and the lamps nobody believed; (2) the `lamps`
beat: the sailors saw them too, and she says nothing for a while, then one
line; (3) the Enforcer dead: she means to tell Brannoc herself.

> "Two ways in, one fire, four of us. I take first watch."
> "I saw lamps under the water the night of the flood. In rows. The sergeant wrote down 'drink'."

### Lysander (she, human sorcerer)

Home: the Misty Highlands, a village under the Tower. The Tower's novice hall
turned her away at fourteen without a reason [new]; she learned fire from
pages she took from its lower library. Traits: proud, bookish, doubter. Speaks
precisely, corrects others, admits nothing. Tell: every Tower book ends with
the same page of dots in rows, and no one at the Tower reads it. Thread: (1)
the gate that turned her away; (2) the `tower` beat: the magister does not
remember her; (3) if raised to Archmage: she sleeps lighter and hears the
ceiling lamps of the white chamber when she closes her eyes; as a Lich: cold,
precise, and the Tower's refusal is now hers.

> "The Tower turned me away at fourteen. It will open the gate for me now. I want to see the magister's face."
> "Every book in that library ends with a page of dots. Rows of them. Nobody there reads it. I asked."

### Celestine (she, human cleric)

Home: the Abandoned Church. She was its last novice; the priests were called
up to the Tower and did not come back [new]. Traits: devout, warm. Speaks
kindly and plainly, counts the party before she sleeps, blesses food without
ceremony. Tell: how healing looks: a wound closes from the edges in, like a
seam being sewn. Thread: (1) the priests who went up; (2) the `tower` beat: she
asks after them and gets no answer; (3) the Lich King dead: the dead in the
Nexus wore church grey, and she says the rite for them.

> "Hold still. It closes from the edges in, like a seam. That is how it should look."
> "Nine priests went up to the Tower. I swept the church every day for a year. Then I came looking."

### Silvelyn (she, human archer)

Home: the edge of the Elvish Forest, a forester's daughter who poached the
deer she was paid to count. Traits: reckless, wry, practical. Speaks fast,
teases, thinks about supper. Tell: dragon hide: arrows that hit square come
back bent, and the hide under the scorch is plate. Thread: (1) she wants a
shot nobody has made, an Elder Dragon's eye; (2) the first Elder Dragon dead:
she pulls her arrow and shows the bend; (3) all four dead (`dais` beat): she
keeps one scale, and it has holes for rivets.

> "My arrow hit square and came back bent. Scales do not bend arrows. Plate does."
> "I was paid to count the deer. I counted them. Then there were fewer to count."

### Auberon (he, human paladin)

Home: the Highland road. His order, the Gatewardens, kept that road for the
Tower for two hundred years and was disbanded when the Archmage seat fell
empty [new]. He went up to petition for his order and the Highland elves
jailed him for crossing their ground. Traits: devout, proud, blunt. Speaks
formally, swears by the Light, keeps his oaths to the letter. Tell: none; he
is the believer the others measure their doubts against. Thread: (1) his
order's charter, carried in his pack; (2) the `tower` beat: the Tower has no
record of his order; (3) the Raising: he kneels to the new Archmage, and the
scene changes with who it is.

> "My order kept the Highland road for the Tower for two hundred years. The Tower has no record of us. I asked twice."
> With `was_captive`: "The elves kept me in a cage for crossing a field. I will cross it again on the way back."

### Mirelle (she, human druid)

Home: the Highland woods. She followed a sick stag onto elf ground and was
jailed for it. Traits: curious, warm. Speaks to animals as to people, notices
what is quiet. Tell: animals: a stag with a light in its eye that blinked at a
slow count, birds that will not land on the cliff bones. Thread: (1) the stag;
(2) the Dragon Cliffs: no bird lands on the bones, and the bones are warm;
(3) if raised to Archmage: the forest goes quiet around her; as a Lich:
animals run from her, and she minds it more than anything.

> "The stag had a light in its eye. It blinked at a slow count. The stag blinked; the light did not."
> "No bird lands on those bones. They are warm, too. Bones should not be warm."

### Nyra (she, dark elf thief)

Home: Seabright's lower town, born to a family that ran a night ferry. Traits:
greedy, wry, wary. Speaks quickly, prices everything, trusts nobody's purse.
Tell: rings: each ring the Golden Thief Bug hoarded has a bead of light
crossing a lens set under the stone. Thread: (1) she fenced rings in Seabright
and a buyer took only rings with a lens under the stone; (2) the Thief Bug
dead: her own ring is in its hoard; (3) the `lamps` beat: she knows the
buyer's boat had no oars.

> "I sold this ring in Seabright two winters back. Now it comes out of a bug. Somebody owes me the difference."
> "The buyer only took rings with glass under the stone. He paid in old gold. His boat had no oars."

### Grikka (she, half-orc knight)

Home: the orc camps of the Deep Jungle. Her uncle is the Orc Warlord; she left
the night the idols came [new]. Traits: blunt, warm, reckless. Speaks in short
rough lines, eats anything, never lies. Tell: the idols: they click into a
new position at night, and the warlord does not sleep any more. Thread: (1)
she left her clan; (2) the Deep Jungle: she knows the idol camps; (3) the
Warlord dead: one scene, few words. Oruun's `kill_orc_warlord` line is the
strongest reaction in her set.

> "Somebody from the river promised my uncle a crown. The idols clicked in his tent all night. I left before morning."
> "So that is the voice that promised him the crown. I will know it again."

### Vaelith (she, dark elf sorceress)

Home: Dunehold. Her mother scavenged the jungle ruins and copied the name off
a chamber door because she liked the letters [new, DEFAULT link]. Traits:
bookish, curious, proud. Speaks coolly and exactly, asks questions she
already half knows the answer to. Tell: the ruins' hours: doors there open on
a timetable, and the timetable has not slipped in a thousand years. Thread:
(1) the jungle: she wants to see the door; (2) the air regulator dead: her name
is the regulator's, and it was cut over a door marked Transfer; (3) as
Archmage: she reads the ruin script without learning it; as a Lich: she stops
asking questions.

> "My mother copied my name off a door in the jungle ruins. She liked the letters. She could not read them."
> "The doors there open on a timetable. The timetable is a thousand years old and still right. Ours are not."

### Auralis (she, celestial cleric)

Home: the Tower's alms house. Found on the Tower steps as a baby; nobody there
will say who left her [new]. Traits: devout, curious. Speaks calmly and
literally, asks simple questions about village life she never had. Tell: her
body keeps time: she wakes exactly at dawn and at dusk, and something in her
turns over then (her racial dawn and dusk blessing). [new, never said in
game] The refugees may be her blood. Thread: (1) the `tower` beat: the
magisters know her and will not say from where; (2) Oruun: she can tell when
he is watching, before his light blinks; (3) the Raising: she feels the new
Archmage in the camp like a second fire.

> "I wake at dawn and at dusk. Not near them. At them."
> "He is watching again. You will see his light in a moment."

### Brinna (she, halfling archer)

Home: a halfling hamlet in the Elvish Forest. Traits: warm, practical,
superstitious. Speaks cheerfully, cooks for everyone, quotes her grandmother
(plain sayings, never verse). Tell: stamped marks: her grandmother's lucky
coin has a face no king ever had and letters nobody reads; enemies miss her,
and she credits the coin (her racial guile). Thread: (1) the coin; (2) a hero
falls: she frets, and her next scene is about that hero; (3) she keeps a
count of meals cooked, and it grows.

> "Grandmother's coin. The face on it is no king anyone has heard of. Keeps the arrows off me, so far."
> "Four bowls. Somebody eats Gareth's if she is not back by the time it cools."

### Gwen (she, arms master)

Home: the Grand Arena, where she grew up fighting for purses. Traits: proud,
reckless, blunt. Speaks like a fighter between bouts: rates enemies, counts
rounds, brags and pays up. Tell: none; she is the hero who sees a monster as
a fight and nothing more. Thread: (1) the arena tiers: she wants the title;
(2) the Arena champion beaten: she wants a harder fight; (3) the bosses rated
against arena champions, one by one, until none compares.

> "In the Arena that was a three-round fight. Out here nobody counts. I counted."
> "That warlord fought like a man who had never lost. Those are the easy ones."

### Sora (she, monk)

Home: the Eastern Isles. Her temple kept the seal on the high keep where the
Samurai Warlord was walled in [new]. Traits: blunt, wry, devout (to her
temple, not to the Tower). Speaks in very short lines, sometimes one word.
Tell: the seal: paper that does not tear and does not burn, and the warlord
behind it still moved. Thread: (1) the castle: her home, and her temple's
failure; (2) the Samurai Warlord dead: she says the rite for him; (3) the Sakura
Garden: she rests there and says why.

> "My temple kept the seal on that keep. We kept it badly."
> "The rot got into him first. Then we did. Both are true."

### Isolde (she, battle mage)

Home: the Mage Tower's guard. She trained there as a spellblade and stood the
inner door the night the Lich King walked out [new]. When the seat fell empty
the guard was cut, and she went to the tavern. Traits: practical, proud,
wary. Speaks like a soldier reporting. Tell: her gauntlet: the lightning
leaves through three seams in the metal, the same three every time. Thread:
(1) the night at the door; (2) the Lich King dead: she says what he said to
her as he passed; (3) the Raising: she asks to stand the new Archmage's door.

> "I stood the inner door the night the Lich King walked out. He thanked me. I have not been thanked like that since."
> "The sparks come out of three seams in the gauntlet. Always those three."

### Mara (she, sniper)

Home: the survey crews of the jungle road. She walked with the surveyors out
of Velna's camp and left a month before their expedition went missing in the
Solstice ruins; Velna herself is alive at the camp [new]. Her
Surveyor's Rifle came from the crews' stores. Traits: wary, practical, wry.
Speaks quietly, measures in paces, wastes nothing. Tell: the rifle: no powder,
no ball, never runs dry, and the barrel stays cold after a hundred shots.
Thread: (1) the crew she left; (2) the Missing Expedition done: she reads the
journal pages and knows the hand; (3) the Solstice regulators dead: she closes
her survey book.

> "No powder, no ball, and it has never run dry. The barrel stays cold after a hundred shots."
> "Velna's crew went into the ruins a month after I left. I would have been the one on point."

### Elara (she, alchemist)

Home: Seabright, an apothecary's apprentice who left after a brew put a hole
through the shop ceiling. Traits: curious, reckless, practical. Speaks fast
and eagerly, wants a sample of everything, labels her jars. Tell: samples
that misbehave: dust from a cliff dragon's wound that crawls back together in
the jar overnight; sea water from the Culverts that glows when shaken.
Thread: (1) the jar of dragon dust; (2) the Culverts water; (3) the Brood
Mother dead: the gland she wanted is a coil of wire, and she keeps it.

> "I bottled dust from a cliff dragon's wound. In the morning it had crawled back into one piece. I need a bigger bottle."
> "Hold still, Auralis. One drop. You have plenty."

### Kael (he, wayfarer)

Home: the roads; once a Dunehold caravan guide. A hermit in the desert taught
him the Fold Step and gave him the stone on his staff, then walked into the
Pyramid and did not come out [new]. Traits: wry, warm, wary. The party's
elder: road sayings in plain words, long patience, short sentences. Tell: the
staff stone: it ticks three times before a step and is warm after. Thread:
(1) the hermit; (2) the Pyramid: the hermit's mark on the inner door; (3) the
Ancient God of Death dead: the hermit told him the watchman in the sand must
never wake. Oruun's `kill_god_of_death` line closes it.

> "The stone ticks three times before a step. Then I am somewhere else. I stopped asking which comes first."
> "The hermit said the watchman in the sand must never wake. We woke it and killed it. He did not say that part."

### Anahit (she, assassin)

Home: Seabright, eleven years a jeweler's hired knife; he paid a gold piece
for every knife she caught and still owes her for the first [new]. Traits:
wary, practical, wry. Counts exits and watches hands; short, plain sentences.
Trust shows in what she lets somebody else carry. Tell: the first swing shows
her where a fighter is soft. Thread: (1) the first knife, with the jeweler's
stamp and his apprentice's crooked sun; (2) the fare: he paid her to put the
girl out of his way, and the purse put the girl on the Highland coach; (3) the
girl's punches in red wool; (4) in the Highlands, the crooked sun cut into a
milestone; the bundle goes to the Tower with the party.

> "Every fighter shows you the soft place once, on the first swing. Most show it again when they are angry."
> "There. Her crooked little sun, cut into a Highland milestone. She got this far."

### Yael (she, sage)

Home: the Highland road; she drew the plates of a cheap guide sold along it,
printed in Seabright [new]. Traits: curious, bookish, warm. Polite and
precise; draws the part the last author left out, and learns to ask before
she draws a person. Tell: the two journals: the first went into a stream, the
second survives a cookfire and lacks the leaf that says how. Thread: (1) the
printer cropped the feet off every beast; (2) the stream; (3) the missing
flyleaf; (4) in Seabright, the printer's boy still sails it as a paper boat.

> "I drew every foot in that guide. The printer cut them off to fit a little advertisement for his brother's stable."
> "I drew the teeth from memory. The creature was quite firm about keeping the originals."

## Bonds

Notable pairs, seeded first. Every other pair still gets its 10 scenes; these
carry a thread.

| Pair | What is between them |
| --- | --- |
| Gareth - Nyra | Gareth arrested her once, on Pier Six. |
| Gareth - Grikka | Two knights: drill against fury, a running sparring score. |
| Gareth - Mara | Both count: heads, paces, exits. They get on without talking. |
| Lysander - Isolde | The girl the Tower turned away and the guard who stood its door. |
| Lysander - Vaelith | Rival sorcerers who trade books and insults. |
| Celestine - Auberon | Two kinds of faith: the mender and the oath-keeper. |
| Celestine - Auralis | Celestine teaches rites; Auralis takes every word literally. |
| Silvelyn - Brinna | Shooting matches. Silvelyn teases; Brinna wins. |
| Silvelyn - Mara | Bow against rifle. |
| Auberon - Isolde | The order the Tower forgot and the guard it dismissed. |
| Mirelle - Elara | Mirelle reveres what Elara grinds into powder. |
| Nyra - Vaelith | Two dark elves: the docks and the ruins. |
| Grikka - Brinna | Brinna cooks; Grikka eats; both are pleased. |
| Grikka - Sora | Honor without ceremony and ceremony without words. |
| Auralis - Elara | Elara wants a drop of her blood. Auralis does not see why not. |
| Gwen - Sora | Show against discipline; they spar every few nights. |
| Kael - Lysander | The old walker and the young scholar. |
| Kael - Mara | The road and the map. |
| Mara - Vaelith | Mara mapped the ruins where Vaelith's name is cut. |
| Anahit - Yael | A missing heel in a sketch, then two names on one cover. |
| Auberon - Anahit | She tells him to copy the lost charter and have a magister sign for it. |
| Auralis - Yael | Yael tries to measure dawn on Auralis's wrist; the method fails. |
| Grikka - Yael | Yael leaves room under the drawing of the name stone. |
| Mara - Anahit | Back at Solstice Approach, after Mara measures the shortened line. |

## References

- Elan Ruskin, AI-driven Dynamic Dialog through Fuzzy Pattern Matching (GDC
  2012): facts, rules, the most specific rule wins.
  https://cdn.fastly.steamstatic.com/apps/valve/2012/GDC2012_Ruskin_Elan_DynamicDialog.pdf
- Wildermyth modding: variant text, roles cast by traits and relationships,
  pronoun placeholders. https://wildermyth.com/wiki/Modding_variant_text
- Dragon Age: Inquisition party banter: authored pair scenes unlocked by
  progress. https://dragonage3.wiki.fextralife.com/Party+Banter+Guide
- Baldur's Gate 3 camp events: prerequisites, the highest-priority eligible
  event per long rest, and the missed-scene problem.
  https://bg3.wiki/wiki/Camp_Events
  https://techradar.com/gaming/consoles-pc/baldurs-gate-3-mod-makes-it-harder-to-miss-those-companion-chats
- Hades (Supergiant, GDC 2021, "Breathing Life into Greek Myth"): story lines
  take priority, and a line does not repeat before the others are heard.
  https://gdconf.com/news/dive-dialogue-hades-gdc-2021
