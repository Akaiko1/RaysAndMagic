# TODO

NPC: non-player character. FX: effects. FPS: frames per second, ms: a
thousandth of a second. GPU: graphics processor, GC: garbage collection,
FXC: the Windows shader compiler. UI: user interface. HP: hit points.

- [ ] Campaign difficulty playtesting. See [Hard and Impossible](docs/campaign-difficulty.md)
  for the current rules, measurements and playtest criteria.
  - [x] Add campaign selection, save and restart behavior, separate score
    tables and Normal migration for legacy campaigns.
  - [x] Add five [achievements](assets/achievements.yaml) per difficulty and
    five [exclusive drops](docs/campaign-difficulty.md#campaign-rewards)
    each on Hard and Impossible. Keep Normal loot and the shared stash.
  - [x] Give all ten drops distinct combat powers. Check the last shot,
    delayed damage, stored kills, party recharges and both time modes.
  - [x] Apply the shared moves and boss HP profiles in both combat modes.
    Save ranks, timers, target marks and outstanding warnings.
  - [x] Screen the proposed stat increases in staged real-time and turn-based
    battles with the starter party and 19 saved parties. Record the results.
  - [x] Replace individual kits and fixed elite placements with
    [universal monster rules](docs/campaign-bestiary.md). Cover the
    current catalog, new monsters, elite selection and shared boss HP.
  - [x] Draft shared active moves, elite casts and party-wide warning
    limits. Check opening damage against collection equipment and cards.
  - [x] Review the [full roster and encounter sources](docs/campaign-roster.md).
    Assign shared moves by native actions, attack cadence and actual allies.
  - [x] Count [additional Impossible elites](docs/campaign-roster.md#impossible-elite-counts-on-first-placement)
    separately from authored elites, including the castle and its night pack.
  - [x] Design [weighted monster actions](docs/campaign-bestiary.md#choosing-an-action)
    with separate native, basic, difficulty and signature shares.
  - [x] Verify a third and fourth move, unavailable outcomes, attached
    effects, multi-hit costs, Normal random draws and mode switches.
  - [x] Implement the [color-matched reflection](docs/campaign-bestiary.md#difficulty-elite-reflection)
    with promotions. Verify selected colors in motion and include the same
    effect in the editor's existing monster FX group.
  - [x] Add Hard promotions, regular HP and attack bonuses on both tiers,
    and preserve ranks and missing HP across save restoration.
  - [x] Give all ten relics their own rarity, frames and showcase places.
    Organize difficulty abilities and drops in the editor and explain
    monster badges on hover.
  - [x] Check each boss's maximum HP on all three difficulties. Verify
    Ground Break after the first summon and its repeat on Impossible.
  - [ ] Playtest the campaign. Start with Forest goblins and
    wolves. Compare fresh parties and [equipped parties](docs/campaign-difficulty.md#collection-benchmarks).
    Count kills before first action, casts resolved and deliberate interrupts.
  - [ ] Verify native attack odds, mixed pulls, tank cover, burst weapons,
    summon exclusions, elite density and reloads in both combat modes.
  - [ ] Record opening kills, weapon executes, skipped phases and extra
    waves in live boss fights with starting and collection gear.
  - [ ] Compare long runs through respawns, transfers and mode switches
    with the Normal baseline.

- [ ] New Game +1 through +10 (later). After the victory screen, offer the
  next cycle or continued free play. Preserve the finished save. Plan party,
  gear and card carryover, world resets, regional levels, cycle-specific
  encounters and rewards. Check travel shortcuts and duplicate transfers.

- [ ] Separate roguelike (later). Build a four-hero starting loadout from
  gear and cards found in this mode only. Plan permanent unlocks, duplicates,
  a shared starting budget, branching encounters, run-only talents, rewards
  and one resumable run. Keep campaign storage and records separate.

- [ ] Main storyline: the Noble/Selfish ending (item E4 of the plan) remains; the story events,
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

- [ ] Jump and closed passages. A jump asks only about the tile it lands on
  (`tryPartyJump`, combat_spells_terrain.go), so it carries the party over
  whatever stands between: Jump over one tile, the Translocator over two.
  `refreshNPCBlocks` makes these solid, so they stop Fly but not a jump:
  - locked doors and gates;
  - the arena portcullis while a champion lives;
  - the shield on Oruun's ship, where Fly never works for want of a sky;
  - the silk across the Sakura Garden's ways in;
  - buildings.

  Let them stop a jump too, spell and device alike. Walls, trees, water,
  chasms and other terrain stay jumpable; the maps' `gate: jump` spots rely
  on it.

- [ ] Map editor, FX page: add the Gorilla Titan blow, the Aureth blast, the
  Vaelith lightning and the element flash on a hero's portrait
  (`FxPreview.Items`, `combatExhibits`).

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
