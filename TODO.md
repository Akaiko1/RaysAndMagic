# TODO

- [ ] Main storyline: the Noble/Selfish ending (E4) remains; the story events,
  main quest line, guiding NPCs and the watching captain are built. Plan and
  decisions in docs/story-plan.md.

- [ ] Decide the level pacing proposals (desert/jungle and highlands/cliffs
  jumps, pyramid stair, church climax): docs/game-design-proposals.md.

- [ ] Publish the game to the Snap Store (Ubuntu App Center): plan, owner
  actions and open decisions in docs/snap-store-publishing.md.

- [ ] Forest river speed, what is left. The grid of what near trees hide
  (RENDERING.md, "What near trees hide") brought the walk along the river to
  120 FPS in Classic, Wide and Panini on M3 at 4K, rain, fog and spells
  included; a full turn in Panini gives 119.
  - [ ] Trace isolated 45-72 ms frames separately. They come with and without
    the grid, about once in 20 legs of the route, mostly while one Draw takes
    50 ms. Capture presentation, drawable waits, GPU completion, updates, GC
    pauses and texture uploads on one timeline. Two night fog stalls spent
    about 67 ms between Draw calls after the previous Draw returned. Identify
    the wait before tuning.
  - [ ] Repeat on native Windows DirectX and Linux OpenGL alongside macOS
    Metal. Verify Windows FXC compilation and compare even and odd render
    sizes at the horizon, shorelines and screen edges.

- [ ] Stone Blossom: start opening the petals a little later, as the impact
  flash fades (`blossom`, render_magic_earth.go). Both now share one
  window (the flash fades over .04-.48, the petals open over .067-.51), so
  the petals are almost open once they show.
  Compare in motion before and after, and check the FPS.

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
