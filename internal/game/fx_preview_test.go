package game

import (
	"maps"
	"slices"
	"sort"
	"testing"

	"ugataima/internal/config"
	"ugataima/internal/monster"
	"ugataima/internal/world"
)

// TestFxPreview_CatalogAndSpawnCycle smoke-tests the editor FX sandbox: it
// must build against loaded game data, enumerate a data-driven catalog, and
// survive select+step cycles for every kind without panicking.
func TestFxPreview_CatalogAndSpawnCycle(t *testing.T) {
	cfg := setupPreviewSandboxTest(t)

	p := fxPreviewForTest(t, cfg)

	items := p.Items()
	if len(items) == 0 {
		t.Fatal("FX catalog is empty")
	}
	kinds := map[FxKind]int{}
	for _, it := range items {
		kinds[it.Kind]++
	}
	for _, k := range []FxKind{FxSpell, FxWeapon, FxTechnique, FxTrap, FxHeroCard, FxMonsterCard, FxFlask, FxAbyss, FxMonster, FxTelegraph, FxGear} {
		if kinds[k] == 0 {
			t.Errorf("FX catalog has no entries of kind %d", k)
		}
	}

	// One representative per kind: select, run a full respawn cycle of steps.
	seen := map[FxKind]bool{}
	for _, it := range items {
		if seen[it.Kind] {
			continue
		}
		seen[it.Kind] = true
		p.Select(it)
		steps := p.g.framesForSeconds(fxRespawnSeconds) + 5
		if it.Kind == FxTrap {
			steps = 3 * cfg.GetTPS()
		}
		for i := 0; i < steps; i++ {
			p.Step()
		}
		if it.Kind == FxTrap && (len(p.g.traps) != 1 || len(p.g.trapBursts) != 0) {
			t.Fatal("trap preview did not complete activation and re-arm exactly once")
		}
	}

	// Every look of a chasm is shown in the ground, and the next exhibit fills it.
	holes := &p.g.gameLoop.renderer.abysses
	var chasms []string
	for _, it := range items {
		if it.Kind != FxAbyss {
			continue
		}
		chasms = append(chasms, it.Key)
		p.Select(it)
		if len(holes.pits) != 1 || holes.pits[0].look != config.AbyssByKey(it.Key) {
			t.Errorf("chasm %q opens %d holes", it.Key, len(holes.pits))
		}
	}
	sort.Strings(chasms)
	if want := config.AbyssKeys(); !slices.Equal(chasms, want) {
		t.Errorf("the catalog shows the chasms %v, want %v", chasms, want)
	}
	next := slices.IndexFunc(items, func(it FxItem) bool { return it.Kind == FxTrap })
	if next < 0 {
		t.Fatal("the catalog has no trap")
	}
	p.Select(items[next])
	if len(holes.pits) != 0 {
		t.Errorf("a chasm stays open under exhibit %q", items[next].Key)
	}

	// Every announced attack of the data stands on one shelf and warns when picked.
	warned := map[string]bool{}
	for _, it := range items {
		if it.Kind != FxTelegraph {
			continue
		}
		p.Select(it)
		if it.campaign {
			warned[it.Key] = p.g.pressure.Warning.Move == it.Key
		} else {
			warned[it.actor] = p.g.world.Monsters[0].Telegraph.Warning.Active()
		}
	}
	announced := slices.Collect(maps.Keys(config.Balance().Campaign.WarningVisuals))
	for key, def := range monster.MonsterConfig.Monsters {
		if def.Abilities.Telegraph != nil {
			announced = append(announced, key)
		}
	}
	for _, key := range announced {
		if !warned[key] {
			t.Errorf("telegraph %q is missing or gives no warning (listed: %v)", key, slices.Contains(slices.Collect(maps.Keys(warned)), key))
		}
	}
	if len(announced) < 13 || len(warned) != len(announced) {
		t.Errorf("%d telegraphs on the shelf, %d in the data", len(warned), len(announced))
	}

	// A bad distance or a missing pack can silently turn an exhibit into
	// a plain attack animation. Exercise the real contact and the replay.
	for _, it := range items {
		needs, ok := picturedMoves[it.move]
		if !ok || challengeFlies(it.move, needs.contact) {
			continue
		}
		p.Select(it)
		g := p.g
		if len(g.castImpacts)+len(g.crossings) == 0 {
			t.Errorf("%s staged no blow", it.Label)
		}
		if needs.pack && (len(g.castImpacts) != 1 || len(g.castImpacts[0].pack) != 2 ||
			len(g.crossings) != 1 || relicActorID(g.crossings[0].to) != g.pressure.Hunt.Target) {
			t.Errorf("%s needs two replies and the marked portrait", it.Label)
		}
		if needs.woundedHero {
			if len(g.crossings) != 1 || g.crossings[0].strong {
				t.Errorf("%s did not open with an ordinary wound", it.Label)
			}
			for range 2 * cfg.GetTPS() {
				p.Step()
				if p.tick == 0 {
					break
				}
			}
			if len(g.crossings) != 1 || !g.crossings[0].strong {
				t.Errorf("%s never replayed against a wounded hero", it.Label)
			}
		}
	}

	// A projectile spell must actually put a projectile or a hit burst in play.
	for _, it := range items {
		if it.Kind == FxSpell && it.Key == "fireball" {
			p.Select(it)
			if len(p.g.magicProjectiles) == 0 && len(p.g.spellHitEffects) == 0 {
				t.Errorf("fireball preview spawned neither projectile nor hit effect")
			}
			break
		}
	}
}

func TestFxPreview_SupportSpellsOnReplay(t *testing.T) {
	p := fxPreviewForTest(t, setupPreviewSandboxTest(t))
	g := p.g
	if len(g.party.Members) < 2 {
		t.Fatal("need multiple heroes to check portrait targets")
	}
	// A second loop must keep the real target set even for Mass Heal,
	// whose gameplay reuse timer outlasts the entire preview.
	for _, tc := range []struct {
		key    string
		style  int
		target int // -1 for all, -2 for a world overlay
	}{
		{"body_purify", castStylePurify, -1},
		{"mass_heal", castStyleMassHeal, -1},
		{"heal", castStyleFirstAid, fxHeroIdx},
		{"heal_other", castStyleHeal, 1},
		{"torch_light", castStyleTorchLight, -2},
		{"wizard_eye", castStyleWizardEye, -2},
	} {
		t.Run(tc.key, func(t *testing.T) {
			for _, item := range p.Items() {
				if item.Kind != FxSpell || item.Key != tc.key {
					continue
				}
				p.Select(item)
				for cast := 1; cast <= 2; cast++ {
					if len(g.buffFxAnims) != 1 || castOverlayStyles[g.buffFxAnims[0].overlay].material != tc.style {
						t.Fatalf("cast %d missing or duplicated overlay", cast)
					}
					if g.partyNeedsGroupCleanse() || g.torchLightActive != (tc.style == castStyleTorchLight) || g.wizardEyeActive != (tc.style == castStyleWizardEye) {
						t.Fatalf("cast %d has the wrong staged state", cast)
					}
					for i, hero := range g.party.Members {
						want := tc.target == -1 || tc.target == i
						a, active := g.partyCardCast(hero)
						if active != want || (active && len(a.recipients) == 0) {
							t.Fatalf("cast %d hero %d has effect=%v, want %v with explicit recipients", cast, i, active, want)
						}
					}
					if cast == 1 {
						for range max(g.framesForSeconds(fxRespawnSeconds), g.buffFxAnims[0].lifetime) {
							p.Step()
						}
					}
				}
				return
			}
			t.Fatal("missing spell preview")
		})
	}
}

// Stun paints the targets the actual cast reaches. An empty stage can
// look like a missing shader even though live combat renders correctly.
func TestFxPreview_StunReachesStageTargets(t *testing.T) {
	p := fxPreviewForTest(t, setupPreviewSandboxTest(t))
	for _, item := range p.Items() {
		if item.Kind == FxSpell && item.Key == "stun" {
			p.Select(item)
			if n := len(p.g.world.Monsters); n == 0 || len(p.g.spellWorldVisuals) != n {
				t.Fatalf("stun painted %d of %d stage targets", len(p.g.spellWorldVisuals), n)
			}
			return
		}
	}
	t.Fatal("missing stun preview")
}

// A nova spell's ground FX (Earthquake) has to reach the editor's FX tab like
// any other effect: listed in the catalog, and actually painting something on
// the stage - the sandbox has no open sky, so the real cast refunds itself and
// the preview must fall back to playing the effect directly.
func TestFxPreview_NovaSpellPreviews(t *testing.T) {
	cfg := setupPreviewSandboxTest(t)
	p := fxPreviewForTest(t, cfg)

	var quake FxItem
	for _, it := range p.Items() {
		if it.Kind == FxSpell && it.Key == "earthquake" {
			quake = it
			break
		}
	}
	if quake.Key == "" {
		t.Fatal("earthquake is missing from the FX catalog")
	}
	p.Select(quake)
	if quakeReach(p.g) == 0 {
		t.Error("earthquake preview painted no ground FX")
	}
}

// Every catalog kind shares the editor sandbox clock, just as gameplay shares
// one presentation clock across all effects and panels.
func TestFxPreview_PresentationClockAdvancesOncePerStep(t *testing.T) {
	cfg := setupPreviewSandboxTest(t)
	p := fxPreviewForTest(t, cfg)
	seen := map[FxKind]bool{}
	for _, it := range p.Items() {
		if (it.Kind != FxHeroCard || it.status != 0) && seen[it.Kind] {
			continue
		}
		seen[it.Kind] = true
		t.Run(it.Key, func(t *testing.T) {
			p.Select(it)
			for _, steps := range []int{1, p.g.framesForSeconds(fxRespawnSeconds), 1} {
				before := p.g.uiFrameCount
				for i := 0; i < steps; i++ {
					p.Step()
				}
				if got := p.g.uiFrameCount - before; got != int64(steps) {
					t.Fatalf("presentation advanced %d ticks, want %d", got, steps)
				}
			}
		})
	}
}

func TestFxPreview_AuraExhibitUsesEligibleAuthoredTile(t *testing.T) {
	for _, mode := range []string{"both", "alternate", "none"} {
		t.Run(mode, func(t *testing.T) {
			cfg := setupPreviewSandboxTest(t)
			previous := world.GlobalTileManager
			tm := world.NewTileManager(testTileSizeClasses())
			if err := tm.LoadTileConfig("../../assets/tiles.yaml"); err != nil {
				t.Fatal(err)
			}
			world.GlobalTileManager = tm
			t.Cleanup(func() { world.GlobalTileManager = previous })
			for _, key := range []string{"dragon_cliffs_pinnacle", "deep_water"} {
				tm.GetTileDataByKey(key).ImpassableAura = true
			}
			keys := allTileKeys(tm)
			sort.Strings(keys)
			var eligible []string
			for _, key := range keys {
				td := tm.GetTileDataByKey(key)
				tt, _ := tm.GetTileTypeFromKey(key)
				if tileShowsImpassableAura(td) && !tm.IsWalkable(tt) {
					eligible = append(eligible, key)
				}
			}
			if len(eligible) < 2 {
				t.Fatal("fixture needs two blocking aura tiles")
			}
			if mode == "alternate" {
				tm.GetTileDataByKey(eligible[0]).ImpassableAura = false
				eligible = eligible[1:]
			}
			if mode == "none" {
				for _, key := range eligible {
					tm.GetTileDataByKey(key).ImpassableAura = false
				}
				eligible = nil
			}
			p := fxPreviewForTest(t, cfg)
			found := false
			for _, it := range p.Items() {
				if it.Kind != FxTile || it.Label != "Impassable aura" {
					continue
				}
				found = true
				p.g.flyActive, p.g.walkOnWaterActive, p.g.waterBreathingActive = true, true, true
				p.g.flyClock, p.g.walkOnWaterClock, p.g.waterBreathingClock = framesClock(1000), framesClock(1000), framesClock(1000)
				p.Step()
				p.Select(it)
				if p.g.flyActive || p.g.walkOnWaterActive || p.g.waterBreathingActive || !p.arena.IsTileBlocking(1, 4) {
					t.Error("previous utility effect hid the selected aura")
				}
				if len(eligible) == 0 || it.Key != eligible[0] {
					t.Errorf("aura exhibit %s does not match eligible content %v", it.Key, eligible)
				}
			}
			if found != (len(eligible) > 0) {
				t.Fatalf("aura exhibit present=%v for %v", found, eligible)
			}
		})
	}
}

// Every status motif is listed for each actor its catalog entry stages, is
// derived from real state on that actor, survives the respawn loop without
// piling up actors, and leaves nothing behind for the next exhibit.
func TestFxPreview_StatusExhibitsStageRealState(t *testing.T) {
	cfg := setupPreviewSandboxTest(t)
	p := fxPreviewForTest(t, cfg)
	var spell FxItem
	listed := map[string]FxItem{}
	for _, it := range p.Items() {
		if it.status != 0 {
			listed[it.Key] = it
		} else if it.Kind == FxSpell && spell.Key == "" {
			spell = it
		}
	}
	for _, e := range statusVisualCatalog {
		for _, onHero := range []bool{false, true} {
			if (onHero && e.hero == nil) || (!onHero && e.monster == nil) {
				continue
			}
			key := "monster_" + e.key
			if onHero {
				key = "hero_" + e.key
			}
			t.Run(key, func(t *testing.T) {
				it, ok := listed[key]
				if !ok || it.status != e.flag || it.onHero != onHero {
					t.Fatalf("catalog entry missing or mislabeled: %+v", it)
				}
				hero := p.g.party.Members[fxHeroIdx]
				check := func(stage string) {
					t.Helper()
					if onHero {
						if len(p.g.world.Monsters) != 0 || p.g.partyStatusVisuals(hero) != e.flag {
							t.Fatalf("%s: hero visual=%v, stage monsters=%d", stage, p.g.partyStatusVisuals(hero), len(p.g.world.Monsters))
						}
						return
					}
					if len(p.g.world.Monsters) != 1 || monsterStatusVisuals(p.g.world.Monsters[0], false) != e.flag ||
						p.g.partyStatusVisuals(hero) != 0 {
						t.Fatalf("%s: want one stage monster showing %v", stage, e.flag)
					}
				}
				p.Select(it)
				check("select")
				var staged *monster.Monster3D
				if !onHero {
					staged = p.g.world.Monsters[0]
				}
				for i := 0; i < p.g.framesForSeconds(fxRespawnSeconds)+5; i++ {
					p.Step()
				}
				check("respawn")
				// Outlive the staged state: loop-ticked timers (Charm, Bind, party
				// root) must be refreshed, never left to expire mid-selection.
				for i := 0; i < p.g.framesForSeconds(statusStageSeconds)+2*p.g.framesForSeconds(fxRespawnSeconds); i++ {
					p.Step()
				}
				check("past the staged duration")
				// Re-staging would reseed the actor's animation phase mid-loop.
				if !onHero && p.g.world.Monsters[0] != staged {
					t.Fatal("respawn replaced the staged monster")
				}
				p.Select(spell)
				if len(p.g.world.Monsters) != 0 || p.g.partyStatusVisuals(hero) != 0 || len(hero.Conditions) != 0 {
					t.Fatal("status exhibit leaked into the next selection")
				}
			})
		}
	}
}

// The reflection belongs to one promoted spawn: the ordinary copy beside it
// never shines, its own corpse still does, and the exhibit then starts over.
func TestFxPreview_ReflectionBelongsToTheElite(t *testing.T) {
	cfg := setupPreviewSandboxTest(t)
	// Like the editor, resolve the walking, attacking and death sheets
	// from the asset root even when no other test has warmed the index.
	t.Chdir("../..")
	p := fxPreviewForTest(t, cfg)
	g, r := p.g, p.g.gameLoop.renderer
	items := p.Items()
	at := slices.IndexFunc(items, func(it FxItem) bool { return it.reflection && it.actor == "ashigaru_firelock" })
	if at < 0 {
		t.Fatal("a promotable monster has no reflection exhibit")
	}
	p.Select(items[at])
	pair := slices.Clone(g.world.Monsters)
	if len(pair) != 2 {
		t.Fatalf("%d monsters on the stage, want an ordinary copy and an elite", len(pair))
	}
	for i, m := range pair {
		if shines := r.mobMetal(m.Key, m.Challenge.Promoted).pigment != nil; shines != (i == 1) {
			t.Errorf("copy %d shines=%v", i, shines)
		}
	}
	stepUntil := func(what string, done func() bool) {
		t.Helper()
		for range g.framesForSeconds(30) {
			if done() {
				return
			}
			p.Step()
		}
		t.Fatalf("the exhibit never reached: %s", what)
	}
	stepUntil("death", func() bool { return len(g.monsterCorpses) > 0 })
	if len(g.monsterCorpses) != 2 {
		t.Fatalf("%d corpses, want both copies", len(g.monsterCorpses))
	}
	for _, c := range g.monsterCorpses {
		elite := c.y > p.homeY // it stands to the right of the party
		if shines := r.mobMetal(c.key, c.promoted).pigment != nil; shines != elite {
			t.Errorf("corpse of the elite=%v shines=%v", elite, shines)
		}
	}
	stepUntil("replay", func() bool { return len(g.world.Monsters) > 0 })
	if len(g.world.Monsters) != 2 || g.world.Monsters[1] == pair[1] || !g.world.Monsters[1].Challenge.Promoted {
		t.Error("the replay does not stage a fresh pair")
	}
}

// Replaying while contact debris is alive hides the real attack's timing.
func TestFxPreview_AttackCompletesBeforeReplay(t *testing.T) {
	cfg := setupPreviewSandboxTest(t)
	p := fxPreviewForTest(t, cfg)
	for _, tc := range []FxItem{
		{Kind: FxSpell, Key: "fireball"},
		{Kind: FxWeapon, Key: "iron_sword"},
	} {
		t.Run(tc.Key, func(t *testing.T) {
			p.Select(tc)
			seenImpact := false
			for step := 1; step <= 600; step++ {
				p.Step()
				for _, hit := range p.g.spellHitEffects {
					if hit.Active {
						seenImpact = true
					}
				}
				if p.tick == 0 {
					if tc.Kind == FxSpell && (!seenImpact || len(p.g.spellHitEffects) != 0) {
						t.Fatal("spell replayed before its impact finished")
					}
					if tc.Kind == FxWeapon && len(p.g.slashEffects) != 1 {
						t.Fatal("weapon preview overlapped consecutive swings")
					}
					return
				}
			}
			t.Fatal("completed attack never replayed")
		})
	}
	p.Select(FxItem{Kind: FxSpell, Key: "hot_steam"})
	for i := 0; i < p.g.framesForSeconds(fxRespawnSeconds)*3; i++ {
		p.Step()
	}
	if len(p.g.persistentDamageZones) == 0 {
		t.Fatal("field preview has no active field")
	}
	field := p.g.persistentDamageZones[0].FieldID
	for _, zone := range p.g.persistentDamageZones {
		if zone.FieldID != field {
			t.Fatal("field preview stacked a new cast over its active field")
		}
	}
}

// Reward variants share the ordinary weapon stage and complete their real
// flight/contact cycle before replay. A charged staff adds its landed flare;
// a returning dagger must reach its return leg without a staged visible actor.
func TestFxPreview_RewardAttackCycles(t *testing.T) {
	cfg := setupPreviewSandboxTest(t)
	p := fxPreviewForTest(t, cfg)
	for _, tc := range []struct {
		key                       string
		kind                      FxKind
		charged, flare, returning bool
	}{
		{"solstice_sun_crucible", FxWeapon, false, false, false},
		{"solstice_sun_crucible", FxWeapon, true, true, false},
		{"solstice_returning_gale", FxWeapon, false, false, true},
		{"solstice_stone_script", FxWeapon, false, false, false},
		{"solstice_everflow_retort", FxFlask, false, false, false},
	} {
		found := false
		for _, it := range p.Items() {
			if it.Kind != tc.kind || it.Key != tc.key || it.charged != tc.charged {
				continue
			}
			found = true
			p.Select(it)
			sawFlare, sawReturn, finished := false, false, false
			for frame := 0; frame < 8*cfg.GetTPS(); frame++ {
				if len(p.g.world.Monsters) != 0 {
					t.Fatalf("%s: visible weapon-stage actor", tc.key)
				}
				for _, shot := range p.g.arrows {
					sawReturn = sawReturn || shot.Signature.ReturnLeg
				}
				sawFlare = sawFlare || countWorldVisuals(p.g, worldSolarFlare) > 0
				if !p.attackVisualsActive() {
					finished = true
					break
				}
				before := p.tick
				p.Step()
				if before > 0 && p.tick == 0 {
					finished = true
					break
				}
			}
			if !finished || sawFlare != tc.flare || sawReturn != tc.returning {
				t.Errorf("%s charged=%v: finished=%v flare=%v return=%v", tc.key, tc.charged, finished, sawFlare, sawReturn)
			}
			break
		}
		if !found {
			t.Errorf("missing catalog variant: %+v", tc)
		}
	}
}

// A relic is listed only for a picture of its own, which starts with the item's
// flash and plays again. Every shadow cloak has a look of its own.
func TestFxPreview_RelicPictures(t *testing.T) {
	p := fxPreviewForTest(t, setupPreviewSandboxTest(t))
	g := p.g
	last := len(g.party.Members) - 1
	crossing := func(kind config.PowerKind) bool {
		if len(g.crossings) != 1 {
			return false
		}
		c := g.crossings[0]
		_, live := g.crossingAge(c)
		return live && crossingLooks[c.look].kind == kind && c.from == g.party.Members[fxHeroIdx] && c.to == g.party.Members[last]
	}
	pictures := map[config.PowerKind]func() bool{
		config.StormReturn: func() bool { return g.relicGear.Storm.Delay.Active() },
		config.TrueSight: func() bool {
			v := g.spellWorldVisuals
			return len(v) == 1 && v[0].kind == worldTrueSight && v[0].target == g.world.Monsters[0]
		},
		config.TearFlame: func() bool { // on the foe the fire goes over to
			v := g.spellWorldVisuals
			return len(v) > 0 && v[0].kind == worldEmberClaws && v[0].target == g.world.Monsters[1]
		},
		config.PackCall:  func() bool { return crossing(config.PackCall) },
		config.ShareLife: func() bool { return crossing(config.ShareLife) },
	}
	looks := map[string]string{}
	for _, it := range p.Items() {
		if it.Kind != FxGear {
			continue
		}
		switch d := it.source; {
		case d.BorrowedShadow != nil:
			p.Select(it)
			v := g.shadeView
			if v == nil || !g.wraithGear.Shade.stands() || looks[v.look] != "" {
				t.Fatalf("%s: shade %+v, looks %v", it.Label, v, looks)
			}
			looks[v.look] = it.Key
		case d.RelicPower != nil:
			kind := d.RelicPower.Kind
			shown := pictures[kind]
			if shown == nil {
				t.Fatalf("%s: listed twice or without a picture", it.Label)
			}
			delete(pictures, kind)
			p.Select(it)
			for range 2 {
				if !shown() || g.cardFxActive(fxRelic, fxHeroIdx) == 0 || !slices.Equal(g.relicFlashes[fxHeroIdx], []string{it.Key}) {
					t.Fatalf("%s: no picture or item flash: %v", it.Label, g.relicFlashes)
				}
				struck := false
				for p.Step(); p.tick > 0 && p.tick < g.framesForSeconds(20); p.Step() {
					struck = struck || kind == config.StormReturn && g.world.Monsters[0].HitPoints < g.world.Monsters[0].MaxHitPoints
				}
				if struck != (kind == config.StormReturn) || p.tick != 0 {
					t.Fatalf("%s: struck %v, replayed %v", it.Label, struck, p.tick == 0)
				}
			}
		}
	}
	cloaks := 0
	for _, d := range config.GlobalItems.Items {
		if d.BorrowedShadow != nil {
			cloaks++
		}
	}
	if len(pictures) != 0 || cloaks < 2 || len(looks) != cloaks {
		t.Fatalf("%d relics without a picture, %d cloaks with looks %v", len(pictures), cloaks, looks)
	}
}
