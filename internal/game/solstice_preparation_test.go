package game

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"ugataima/internal/character"
	"ugataima/internal/config"
	damagecalc "ugataima/internal/damage"
	"ugataima/internal/items"
	"ugataima/internal/spells"
	"ugataima/internal/status"
)

func TestSolsticeDamageDraughts(t *testing.T) {
	for _, school := range []string{"fire", "water", "earth", "air"} {
		for _, tier := range []struct {
			suffix   string
			percent  int
			hp, mana int
		}{{"_field", 15, 0, 0}, {"", 30, 3, 0}, {"_advanced", 40, 5, 5}} {
			for _, brewed := range []bool{false, true} {
				if brewed && tier.suffix == "_advanced" {
					continue
				}
				key := "solstice_" + school + tier.suffix + "_ward"
				if brewed {
					key = "brewed_" + key
				}
				t.Run(key, func(t *testing.T) {
					g := newTestCombatSystemWithConfig(t).game
					d, _ := config.GetItemDefinition(key)
					if d.DamageBuffPct != tier.percent || d.DamageBuffSchool != school || d.ResistBuffSchoolPct != 0 || d.BuffHPRegenPct != tier.hp || d.BuffManaRegenPct != tier.mana {
						t.Fatalf("incorrect effect: %+v", d)
					}
					g.party.Inventory = []items.Item{items.CreateItemFromYAML(key)}
					if !g.UseConsumableFromInventory(0, 0) {
						t.Fatal("not consumed")
					}
					g.combatBuffs = restoreCombatBuffs(buildCombatBuffSaves(g.combatBuffs))
					g.applyPartyStatBonuses()
					for _, member := range g.party.Members {
						if member.BuffHPRegenPct != tier.hp || member.BuffManaRegenPct != tier.mana {
							t.Fatal("consumption/restore lost regeneration")
						}
					}
					if len(g.combatBuffs) != 1 || g.combatBuffs[0].Clock.Frames != 60*g.config.GetTPS() {
						t.Fatal("lost clock")
					}
					for _, target := range []string{"fire", "water", "earth", "air", "physical"} {
						want := 100
						if target == school {
							want += tier.percent
						}
						got := g.elementalDamageBuff(damagecalc.Parts{Normal: 100, True: 100}, target)
						if got.Normal != want || got.True != want {
							t.Fatalf("%s: %+v want %d", target, got, want)
						}
					}
					card := GetItemTooltipRows(items.CreateItemFromYAML(key), nil, g.combat, true).String()
					if !strings.Contains(card, fmt.Sprintf("damage +%d%%", tier.percent)) || strings.Contains(card, "resistance") {
						t.Fatal(card)
					}
					if tier.hp > 0 && !strings.Contains(card, fmt.Sprintf("%d%% max HP", tier.hp)) || tier.mana > 0 && !strings.Contains(card, fmt.Sprintf("%d%% max mana", tier.mana)) {
						t.Fatal("item card omits regeneration: " + card)
					}
				})
			}
		}
	}
}

func TestElementalDraughtSharedDamagePaths(t *testing.T) {
	for _, tb := range []bool{false, true} {
		t.Run(fmt.Sprint(tb), func(t *testing.T) {
			cs := newTestCombatSystemWithConfig(t)
			g := cs.game
			g.turnBasedMode = tb
			for _, pct := range []int{15, 30, 40} {
				g.addCombatBuff(TimedCombatBuff{ID: fmt.Sprint(pct), Clock: framesClock(600), OutDamageType: "fire", OutPercent: pct})
			}
			g.addCombatBuff(TimedCombatBuff{ID: "flat", Clock: framesClock(600), OutBonus: 10})
			m, _ := partyDamageTargets(g, 64)
			attack := cs.newPartyWeaponAttack(100, 20, "fire", nil, "test", false, false, 0)
			if hit := cs.applyPartyMonsterAttack(m, attack); hit.Normal != 154 || hit.True != 28 {
				t.Fatalf("weapon hit %+v", hit)
			}
			mp := &MagicProjectile{SpellType: "fireball", Damage: 100, TrueDamage: 20}
			if hit := cs.applyPartyMonsterAttack(m, cs.spellProjectileAttack(mp)); hit.Normal != 154 || hit.True != 28 {
				t.Fatalf("spell hit %+v", hit)
			}
			parts, _, _ := cs.spellPartsWithOutgoingBuff(damagecalc.Parts{Normal: 100, True: 20}, "fire")
			if parts.Normal != 154 || parts.True != 28 {
				t.Fatal(parts)
			}
			g.combatBuffs[2].Clock = status.DualClock{}
			if got := g.elementalDamageBuff(damagecalc.Parts{Normal: 100}, "fire").Normal; got != 130 {
				t.Fatalf("expired strongest still applies: %d", got)
			}
		})
	}
}

func TestSolsticeDraughtRegenerationLifecycle(t *testing.T) {
	for _, tb := range []bool{false, true} {
		t.Run(fmt.Sprintf("TB=%v", tb), func(t *testing.T) {
			g, _, wm := clockSaveFixture(t)
			g.turnBasedMode = tb
			drink := func(key string) {
				t.Helper()
				g.party.Inventory = []items.Item{items.CreateItemFromYAML(key)}
				if !g.UseConsumableFromInventory(0, 0) {
					t.Fatalf("cannot drink %s", key)
				}
			}
			checkBonus := func(hp, mana int) {
				t.Helper()
				for _, c := range g.party.Members {
					if c.BuffHPRegenPct != hp || c.BuffManaRegenPct != mana {
						t.Fatalf("regen=%d/%d, want %d/%d", c.BuffHPRegenPct, c.BuffManaRegenPct, hp, mana)
					}
				}
			}
			pulse := func() {
				if tb {
					g.endPartyTurn()
				} else {
					g.updatePartyClocks()
				}
			}
			prime := func() {
				for _, c := range g.party.Members {
					c.SPRegen, c.HPRegen = lastTickClock(), lastTickClock()
				}
			}
			drink("solstice_fire_ward")
			drink("brewed_solstice_water_ward")
			drink("brewed_solstice_fire_ward")
			checkBonus(3, 0)
			if len(g.combatBuffs) != 2 {
				t.Fatal("brewed recast duplicated its base buff")
			}
			c := g.party.Members[0]
			c.MaxHitPoints, c.HitPoints = 1000, 500
			c.MaxSpellPoints, c.SpellPoints = 1000, 500
			prime()
			pulse()
			if c.HitPoints != 530 {
				t.Fatalf("medium regeneration HP=%d, want 530", c.HitPoints)
			}
			// Refreshing a potion must not reset a partially completed tick.
			c.SPRegen, c.HPRegen = framesClock(123), framesClock(123)
			drink("solstice_fire_advanced_ward")
			drink("solstice_air_advanced_ward")
			checkBonus(5, 5)
			if c.SPRegen != framesClock(123) || c.HPRegen != framesClock(123) {
				t.Fatal("consuming a potion reset regeneration progress")
			}
			g.cardSlots[0].key = "troll_card"
			g.recomputeStatBonuses()
			c.MaxHitPoints, c.HitPoints = 1000, 500
			c.MaxSpellPoints, c.SpellPoints = 1000, 500
			ordinaryMana := c.CalculateManaRegenAmount()
			prime()
			pulse()
			if c.HitPoints != 570 || c.SpellPoints != 550+ordinaryMana {
				t.Fatalf("combined regeneration HP/SP=%d/%d, want 570/%d", c.HitPoints, c.SpellPoints, 550+ordinaryMana)
			}
			// Thinking in TB must not advance RT clocks, or grant a second tick.
			g.turnBasedMode = true
			for range config.Balance().Tempo.Regeneration.Seconds * config.GetTargetTPS() {
				g.updatePartyClocks()
			}
			if c.HitPoints != 570 || c.SpellPoints != 550+ordinaryMana {
				t.Fatal("TB thinking granted regeneration")
			}
			g.turnBasedMode = tb
			c.HitPoints, c.SpellPoints = 999, 999
			prime()
			pulse()
			if c.HitPoints != 1000 || c.SpellPoints != 1000 {
				t.Fatal("regeneration exceeded maxima")
			}
			for _, unconscious := range []bool{false, true} {
				c.HitPoints, c.SpellPoints = 0, 10
				if unconscious {
					c.HitPoints = 10
					c.AddCondition(character.ConditionUnconscious)
				}
				startHP := c.HitPoints
				prime()
				pulse()
				if c.HitPoints != startHP || c.SpellPoints != 10 {
					t.Fatal("draught regenerated an incapacitated hero")
				}
			}
			c.Conditions = nil
			c.RecalculateMaxStatsKeepingCurrent(g.config)
			c.HitPoints, c.SpellPoints = c.MaxHitPoints/2, 0
			prime()
			saved := auditSaveJSON(t, g.buildSave(wm))
			g.resetTimedEffects()
			checkBonus(0, 0)
			if err := g.applySave(wm, &saved); err != nil {
				t.Fatal(err)
			}
			checkBonus(5, 5)
			c = g.party.Members[0]
			startHP, startSP := c.HitPoints, c.SpellPoints
			wantHP := min(c.MaxHitPoints, startHP+c.MaxHitPoints*7/100)
			wantSP := min(c.MaxSpellPoints, startSP+c.CalculateManaRegenAmount()+c.MaxSpellPoints*5/100)
			pulse()
			if c.HitPoints != wantHP || c.SpellPoints != wantSP {
				t.Fatalf("save lost the next regeneration tick: HP/SP=%d/%d, want %d/%d", c.HitPoints, c.SpellPoints, wantHP, wantSP)
			}
			if !g.swapRosterMember(0, 0) {
				t.Fatal("roster swap failed")
			}
			if c.BuffHPRegenPct != 0 || c.BuffManaRegenPct != 0 {
				t.Fatal("benched hero retained a timed buff")
			}
			checkBonus(5, 5)
			g.removeCombatBuff("solstice_fire_advanced_ward")
			checkBonus(5, 5)
			g.removeCombatBuff("solstice_air_advanced_ward")
			checkBonus(3, 0)
			if tb {
				for range config.CombatRounds(60) {
					g.advanceCombatBuffs(true)
				}
			} else {
				spendFrames(60*g.config.GetTPS(), g.advanceCombatBuffs)
			}
			checkBonus(0, 0)
			if g.party.Members[0].BonusRegenPct != 2 {
				t.Fatal("draught expiry removed troll regeneration")
			}
		})
	}
}

func TestAlchemyFiltersKeepRecipeIdentity(t *testing.T) {
	g, _ := rareClassGame(t, character.ClassAlchemist, false)
	g.alchemyRecipeFilter, g.alchemyElementFilter = alchemyDamage, "fire"
	visible := g.visibleAlchemyRecipes()
	if len(visible) < 3 {
		t.Fatalf("missing recipes: %v", visible)
	}
	for _, i := range visible {
		d, _ := config.GetItemDefinition(config.GlobalAlchemy.Recipes[i].Output)
		if alchemyRecipeCategory(d) != alchemyDamage || alchemyRecipeElement(d) != "fire" {
			t.Fatal(d.Name)
		}
	}
	g.selectedRare = visible[len(visible)-1]
	g.selectVisibleAlchemyRecipe(visible, 1)
	if g.selectedRare != visible[0] {
		t.Fatal("navigation lost catalog identity")
	}
	g.alchemyRecipeFilter = alchemyRevival
	if got := g.visibleAlchemyRecipes(); len(got) != 0 {
		t.Fatal(got)
	}
	g.selectVisibleAlchemyRecipe(nil, 0)
	if g.selectedRare != -1 || g.brewSelectedRecipe() {
		t.Fatal("empty results can brew hidden recipe")
	}
	g.alchemyRecipeFilter, g.alchemyElementFilter = "", ""
	if len(g.visibleAlchemyRecipes()) != len(config.GlobalAlchemy.Recipes) {
		t.Fatal("reset lost recipes")
	}
	g.party.Inventory = nil
	g.alchemyBrewableOnly = true
	if len(g.visibleAlchemyRecipes()) != 0 {
		t.Fatal("empty bag has brewable recipe")
	}
	r := alchemyRecipeByKey("solstice_fire_ward")
	for _, key := range []string{"solstice_living_ember", "solstice_furnace_bloom"} {
		g.party.AddItem(items.CreateItemFromYAML(key))
	}
	got := g.visibleAlchemyRecipes()
	i := slices.IndexFunc(config.GlobalAlchemy.Recipes, func(x config.AlchemyRecipe) bool { return x.Key == r.Key })
	if !slices.Contains(got, i) {
		t.Fatal("stock change did not update filter")
	}
	g.selectedRare = i
	if !g.brewSelectedRecipe() {
		t.Fatal("filtered recipe failed to brew")
	}
	if slices.Contains(g.visibleAlchemyRecipes(), i) {
		t.Fatal("consumed recipe still brewable")
	}
}

// Tovan's lesson opens a hero picker: only heroes the spell is open to are
// listed, one click teaches one of them, and nothing is charged otherwise.
func TestLessonPicker(t *testing.T) {
	const jump = spells.SpellID("jump")
	for _, tc := range []struct {
		name         string
		air, knowing []int // party indices with Air Magic; of them, with Jump
		gold, row    int
		taught       int // party index, -1 for nobody
	}{
		{name: "second learner", air: []int{0, 1, 3}, knowing: []int{0}, gold: 1200, row: 1, taught: 3},
		{name: "short of gold", air: []int{1}, gold: 999, taught: -1},
		{name: "all who can know it", air: []int{2}, knowing: []int{2}, gold: 1200, taught: -1},
		{name: "no Air Magic", gold: 1200, taught: -1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newDisplayedModalHarness(t, 1280, 720)
			g, _ := tovanShop(t)
			h.g.party.Gold = tc.gold
			for i, hero := range h.g.party.Members {
				hero.MagicSchools = map[character.MagicSchoolID]*character.MagicSkill{}
				if slices.Contains(tc.air, i) {
					hero.MagicSchools[character.MagicSchoolAir] = &character.MagicSkill{}
				}
				if slices.Contains(tc.knowing, i) {
					hero.LearnSpell(jump)
				}
			}
			tovan := g.dialogNPC
			h.g.beginConversation(tovan)
			at := slices.IndexFunc(tovan.DialogueData.Choices, func(c *character.NPCDialogueChoice) bool { return c.Action == "teach_spell" })
			dialogActions["teach_spell"].run(NewInputHandler(h.g), tovan, tovan.DialogueData.Choices[at])
			rows, lines := len(tc.air)-len(tc.knowing), 1
			if tc.taught >= 0 {
				lines = 2 // what to do, and the price
			}
			box := memberPickerRect(h.g.config.GetScreenWidth(), h.g.config.GetScreenHeight(), 380, lines, rows)
			h.clicks(false, box.x+box.w/2, box.y+42+lines*memberPickerLineH+tc.row*memberPickerRowH+memberPickerRowH/2, 1)

			wantGold := tc.gold
			if tc.taught >= 0 {
				wantGold -= 1000
			}
			for i, hero := range h.g.party.Members {
				if want := i == tc.taught || slices.Contains(tc.knowing, i); hero.KnowsSpell(jump) != want {
					t.Errorf("hero %d knows Jump = %v, want %v", i, !want, want)
				}
			}
			if h.g.party.Gold != wantGold || !h.g.dialogActive || (h.g.pendingLesson == nil) != (tc.taught >= 0) {
				t.Errorf("gold %d want %d, dialog %v, picker open %v", h.g.party.Gold, wantGold, h.g.dialogActive, h.g.pendingLesson != nil)
			}
			if got := countCombatLog(h.g, "learned Jump"); (got == 1) != (tc.taught >= 0) {
				t.Errorf("%d lines name the lesson", got)
			}
		})
	}
}
