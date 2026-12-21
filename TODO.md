# TODO

- [ ] Main storyline: the Noble/Selfish ending (E4) remains; the story events,
  main quest line, guiding NPCs and the watching captain are built. Plan and
  decisions in docs/story-plan.md.

- [ ] Decide the level pacing proposals (desert/jungle and highlands/cliffs
  jumps, pyramid stair, church climax): docs/game-design-proposals.md.

- [ ] Publish the game to the Snap Store (Ubuntu App Center): plan, owner
  actions and open decisions in docs/snap-store-publishing.md.

- [ ] Keep the Forest river at 120 FPS without reducing image quality.
  Reproduce with a six-tile sprint west from (38,36) and a full turn at
  (36,36). Compare Classic, Wide and Panini with the HUD, clear skies,
  rain and fog, with and without simultaneous Fireball and Starburst.
  Track p95, p99 and missed refreshes against the 8.33 ms frame budget.
  - [ ] Isolate the remaining Panini cost. With spells, daytime p95 on
    M3 was 9.36 ms in rain and 9.29 ms in fog. Time the floor, each mist
    layer, rain and spell passes separately. Check the small Wide fog
    slowdown in longer runs before changing the shader.
  - [ ] Reduce standee overdraw without changing the image. Compare the
    same 24 sprint positions and 25 turn angles at 1920x1080 world size
    with environment seed 42 and fixed camera interpolation. Count coverage
    of the sheet, volume and trilinear passes separately from gameplay FPS.
    - [ ] Lower mean fragments per frame. Panini measured 14.17M on the
      sprint and 9.20M on the turn. Classic measured 17.31M and 9.83M,
      Wide 10.87M and 7.95M.
    - [ ] Lower both the count and fraction with alpha below 0.5/255.
      Panini measured 4.70M (33.20%) and 2.79M (30.34%) respectively.
    - [ ] Reduce peak layers per pixel and track the area with 94+ layers.
      Sprint and turn peaks were 85/121 in Panini, 118/122 in Classic
      and 85/121 in Wide. Start with distant tree sheets at the horizon.
    Finer splits shifted visible edges. Keeping the original X coordinates
    saved less than 0.3% in the six-frame trial and left the peak unchanged.
    Test full occlusion in painter order across all filter taps and mip
    levels. Compare both versions in the same frame, including close side
    edges, branch gaps, motion and hover outlines. Measure fullscreen FPS
    separately with normal player settings and no diagnostic readbacks.
  - [ ] Trace isolated 45-72 ms frames separately. Capture presentation,
    drawable waits, GPU completion, updates, GC pauses and texture uploads
    on one timeline. Two night fog stalls spent about 67 ms between Draw
    calls after the previous Draw returned. Identify the wait before tuning.
  - [ ] Repeat on native Windows DirectX and Linux OpenGL alongside macOS
    Metal. Verify Windows FXC compilation and compare even and odd render
    sizes at the horizon, shorelines and screen edges.

- [ ] Unify status RUNTIME the way monster abilities are (one row per kind,
  like `abilityRows`). Names, short names, side texts and mechanic numbers
  already live in assets/statuses.yaml (closed set `statusRules`); still
  parallel and kept in sync by hand:
  - state + clock: `Condition` enum and per-status field quartets on
    MMCharacter/Monster3D (`SlowPct/SlowTurnsRemaining/SlowFramesRemaining/
    SlowRate`, Weaken, ArmorShred, ...; only ArmorMelt uses status.DualClock),
    party-wide root and slow on MMGame (`partyRoot`, `partyHinder`);
  - apply/tick/expire code, save fields and the source fields on weapons,
    spells, traps and monster abilities, one set per status;
  - `statusVisualCatalog` + the `partyStatusVisuals`/`monsterStatusVisuals`
    switches (render_status_fx.go);
  - poison/burn/stun card effects drawn outside the motif catalog (ui_hud.go).

  Collisions seen in the real render (2026-10-13), to fix with slots:
  - monster shred and melt draw the same split shield in the same spot, so
    melt hides shred;
  - hero card: the melt shield sits on the face, the slow hourglass right
    under it with the flakes falling through; Asleep Z's cross the shield;
    Fear lines merge with the Paralysis bolts.

- [ ] Revisit how the Solstice quest chain tells the dungeon's history.
  Give the three journal pages actual entries linking Tovan's missing
  expedition to the anomalies in Sera's four experiment records. Decide
  what the party can learn about the experiment and the expedition's fate
  from the quests alone, without optional camp conversations.

- [ ] Schedule Disc puzzle (`solstice_schedule`, solstice_approach): replace
  the seven "Set position N." rows with a minesweeper-style plate board, and
  make the day and night readings optional aids. Proposed defaults below;
  decisions still open are marked (open).

  Rules:
  - The Schedule Disc opens a plate board: 6x6 with 8-9 dead plates (open:
    5x5 with 6 dead, if 6x6 asks for too many presses with both readings).
  - Live plates carry a sun or a moon, about half each; dead plates carry
    nothing. A pressed live plate lights, shows its sign and the number of
    dead plates among its 8 neighbours; a zero opens its neighbours.
  - Right click marks a plate as dead. The mark is a note only.
  - Pressing every live plate solves the disc and credits `alignment`.
  - The day reading lights the sun plates, the night reading the moon
    plates. With both, every live plate is lit: press them all.
  - Three ways through: no reading (the first press is a gamble, then
    logic), one reading (half the live plates are known, the numbers give
    the rest, no risk), both readings (trivial).
  - The readings stay tied to day and night but are no longer required
    (open: confirm): `alignment` loses `requires`; the quest description and
    Velna's lines say the readings show which plates are safe.

  No-guess generation (the guarantee the design rests on):
  - A solver with the usual single-plate and subset deductions must clear
    the board without a guess (a) from the sun plates alone, (b) from the
    moon plates alone, (c) without readings, from the first press.
  - Without readings the board is fixed at the first press: that press is
    dead with chance dead/total (a blow-up); otherwise the board is built
    with that plate as a zero and must pass (c). With a reading the board is
    fixed when the panel opens, because the lit plates show before any press,
    and must pass (a) and (b).
  - Generate and repair (move a dead plate where the solver stalls, as
    Simon Tatham's Mines does) or generate and retry under an attempt cap.
    Measure the cost: it runs inside a frame.
  - Readings are quest tokens, not layouts: the lit set always comes from
    the board in play.

  Blow-up (open: damage and a new board / a new board only / guardians):
  - Proposed: a discharge hits every hero for a share of max health (about
    20%, in data) through the usual party damage path
    (`damagePartyMemberElement`), so resistances, death and the combat log
    follow the normal rules.
  - The panel closes and the board is discarded; the next opening deals a
    new one. Optional recharge (an hour of game time) to make brute force
    costly.

  State and save:
  - The board lives in the quest's `ActivityState`: seed, dead set, sun and
    moon split, pressed and marked plates. Closing the panel or saving keeps
    the attempt; load restores the same board.
  - Legacy saves: an old `alignment` entry in `Attempts` is dropped on load.
  - `target_count` and `progress_text` follow the optional readings (only
    `alignment` counts).

  Text (MM3-5 register, the natives' view, ASCII):
  - Live plates are the Engineers' day and night shifts, dead plates are
    burnt cells that discharge. Plain feedback lines ("The plate lights.
    Three marks show on its face."); the plate greeting already speaks of a
    "numbered mark".

  Art (image generation, unframed, icon standard):
  - Plate states: dark, lit sun, lit moon, pressed (blank face; the game
    font draws the number), marked, broken after a discharge.
  - A round bezel around the square board, so it reads as the disc.

  Code:
  - Data: board size, dead count, sun share, discharge share and recharge
    on the `alignment` objective (for example a `plates:` block), validated
    at load with the file and the key in the error; a test loads the shipped
    file.
  - Panel: one modal on the shared `ui_draw` primitives; input through the
    command path Draw registers and Update dispatches; check every frame
    size and interface scale.
  - Objective: a `plates` objective replaces the objective-level `sequence`.
    The panel credits `alignment` through `CreditObjective` when solved.
    Then delete what nothing reads any more: objective `Sequence`, the
    `Attempts` use for it, "The disc releases its setting...", the seven
    "Set position N." choices and the `Step` field if unused.
  - Optional readings: `optional: true` on objectives (outside
    `target_count`, `validateObjectives` adjusted) or the readings moved out
    of the objectives; take the smaller change.
  - Tests: many seeds, each board passes its no-guess
    checks; a win and a blow-up through the real panel handler; save and
    load in the middle of a board; the quest completes with zero, one and
    two readings.
  - Map: the disc already stands on solstice_approach (row 23); no map
    change.
