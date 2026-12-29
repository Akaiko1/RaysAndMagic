package game

import (
	"fmt"
	"os"
	"strings"
	"testing"

	"ugataima/internal/character"
	"ugataima/internal/config"
	damagecalc "ugataima/internal/damage"
	"ugataima/internal/items"
	"ugataima/internal/world"
)

func drinkForEffectTest(t *testing.T, g *MMGame, key string) {
	t.Helper()
	g.party.Inventory = []items.Item{items.CreateItemFromYAML(key)}
	if !g.UseConsumableFromInventory(0, 0) || len(g.party.Inventory) != 0 {
		t.Fatalf("%s was not spent", key)
	}
}

func effectRail(t *testing.T, g *MMGame) map[string]*BuffStatus {
	t.Helper()
	rail, _ := g.spellStatusRail()
	out := map[string]*BuffStatus{}
	for _, s := range rail.statuses {
		if out[s.Icon] != nil {
			t.Fatalf("duplicate %s", s.Icon)
		}
		out[s.Icon] = s
	}
	return out
}

func TestConsumableOverlapAndPromotion(t *testing.T) {
	for _, turn := range []bool{false, true} {
		for _, reverse := range []bool{false, true} {
			t.Run(fmt.Sprintf("turn=%t/reversed=%t", turn, reverse), func(t *testing.T) {
				g := newTestCombatSystemWithConfig(t).game
				g.turnBasedMode = turn
				first, second := "mirage_salt", "flame_ward_draught"
				if reverse {
					first, second = second, first
				}
				drinkForEffectTest(t, g, first)
				drinkForEffectTest(t, g, second)
				check := func(want int, source string) *BuffStatus {
					t.Helper()
					icons := effectRail(t, g)
					w, d := icons["status_potion_ward_fire"], icons["status_potion_dodge"]
					if len(icons) != 2 || w == nil || d == nil || w.ID != source || d.ID != "mirage_salt" || g.combatBuffSchoolResistPct("fire") != want || g.combatBuffDodgePct() != 15 {
						t.Fatalf("bad active effects: %+v %+v", w, d)
					}
					return w
				}
				w := check(50, "flame_ward_draught")
				rows, _ := g.buffStatusCardRows(w)
				hover := strings.Join(rows.Lines(), " ")
				for _, want := range []string{"Flame Ward Draught", "Mirage Salt", "+50%", "+30%", "On expiry"} {
					if !strings.Contains(hover, want) {
						t.Fatalf("hover missing %s in %q", want, hover)
					}
				}
				if g.buffIconClicks.click(w.clickKey(), 100) {
					t.Fatal("first click")
				}
				steps := 60 * g.config.GetTPS()
				if turn {
					steps = config.CombatRounds(60)
				}
				for range steps {
					g.advanceCombatBuffs(turn)
				}
				w = check(30, "mirage_salt")
				if w.Duration != 60*g.config.GetTPS() || g.buffIconClicks.click(w.clickKey(), 110) {
					t.Fatal("paused weaker clock or stale double-click")
				}
				d := effectRail(t, g)["status_potion_dodge"]
				if g.buffIconClicks.click(d.clickKey(), 120) {
					t.Fatal("two different effects shared a click")
				}
				if !g.buffIconClicks.click(d.clickKey(), 130) {
					t.Fatal("matching click lost")
				}
				(&UISystem{game: g}).dispelBuff(d.ID)
				if g.combatBuffSchoolResistPct("fire") != 0 || g.combatBuffDodgePct() != 0 || len(effectRail(t, g)) != 0 {
					t.Fatal("dispel left a component")
				}
			})
		}
	}
}

func TestConsumableWaxSaveAndSpell(t *testing.T) {
	g := newTestCombatSystemWithConfig(t).game
	drinkForEffectTest(t, g, "gloom_ward_draught")
	g.advanceCombatBuffs(false)
	drinkForEffectTest(t, g, "brewed_gloom_ward_draught")
	if len(g.combatBuffs) != 1 || g.combatBuffs[0].Clock.Frames != 60*g.config.GetTPS() {
		t.Fatal("brew did not refresh base")
	}
	for range config.CombatRounds(51) {
		g.advanceCombatBuffs(true)
	}
	drinkForEffectTest(t, g, "vigil_wax")
	save := auditSaveJSON(t, GameSave{CombatBuffs: buildCombatBuffSaves(g.combatBuffs)})
	g.restoreSavedEffects(&save)
	g.restoreSavedEffectPresentation(world.GlobalWorldManager, &save)
	w := effectRail(t, g)["status_potion_ward_dark"]
	if w == nil || w.ID != "gloom_ward_draught" || w.Duration != 9*g.config.GetTPS() || w.MaxDuration != 60*g.config.GetTPS() || g.combatBuffSchoolResistPct("dark") != 50 {
		t.Fatalf("restored ward %+v", w)
	}
	for range 9 * g.config.GetTPS() {
		g.advanceCombatBuffs(false)
	}
	w = effectRail(t, g)["status_potion_ward_dark"]
	if w == nil || w.ID != "vigil_wax" || w.Duration != 12*g.config.GetTPS() || g.combatBuffSchoolResistPct("dark") != 25 {
		t.Fatalf("wax did not take over %+v", w)
	}
	// Two different consumables and an independent spell/technique.
	for i, v := range []int{11, 19, 7} {
		g.addCombatBuff(TimedCombatBuff{ID: fmt.Sprint(i), Clock: framesClock(100), Consumable: i != 2, ResistSchool: "dark", ResistSchoolPct: v, ArmorBonus: v, DodgePct: v})
	}
	if g.combatBuffSchoolResistPct("dark") != 32 || g.combatBuffArmorBonus() != 26 || g.combatBuffDodgePct() != 26 {
		t.Fatal("spell or technique competed with a consumable")
	}
}

func TestConsumableDrinksAndDamage(t *testing.T) {
	g := crateTestGame(t)
	for _, key := range []string{"desert_solar_condenser", "highlands_mist_collector"} {
		g.applyCrateEffects(&character.NPC{Key: key}, config.GetCrateConfig(key))
	}
	drinkForEffectTest(t, g, "solstice_fire_advanced_ward")
	save := auditSaveJSON(t, GameSave{CombatBuffs: buildCombatBuffSaves(g.combatBuffs)})
	for _, member := range g.party.Members {
		member.BuffHPRegenPct, member.BuffManaRegenPct = 0, 0
	}
	g.restoreSavedEffects(&save)
	g.restoreSavedEffectPresentation(world.GlobalWorldManager, &save)
	icons := effectRail(t, g)
	if len(icons) != 3 || icons["status_potion_damage_fire"] == nil || icons["status_potion_regen_hp"] == nil || icons["status_potion_regen_sp"] == nil {
		t.Fatalf("drink projection: %+v", icons)
	}
	hp, sp := icons["status_potion_regen_hp"], icons["status_potion_regen_sp"]
	if hp.ID != config.CrateID("desert_solar_condenser") || sp.ID != config.CrateID("highlands_mist_collector") {
		t.Fatal("short drink won a tie")
	}
	for _, member := range g.party.Members {
		if member.BuffHPRegenPct != 5 || member.BuffManaRegenPct != 5 {
			t.Fatal("lost drink on load")
		}
	}
	ui := &UISystem{game: g}
	ui.dispelBuff(hp.ID)
	ui.dispelBuff(sp.ID)
	if len(effectRail(t, g)) != 3 || g.party.Members[0].BuffHPRegenPct != 5 {
		t.Fatal("lost overlapping draught")
	}
	for range config.CombatRounds(30) {
		g.advanceCombatBuffs(true)
	}
	drinkForEffectTest(t, g, "solstice_water_ward")
	damage := func(school string) int { return g.elementalDamageBuff(damagecalc.Parts{Normal: 100}, school).Normal }
	if damage("fire") != 140 || damage("water") != 130 || len(effectRail(t, g)) != 4 {
		t.Fatal("elemental bonuses competed across schools")
	}
	for range config.CombatRounds(30) {
		g.advanceCombatBuffs(true)
	}
	hero := g.party.Members[0]
	if damage("fire") != 100 || damage("water") != 130 || hero.BuffHPRegenPct != 3 || hero.BuffManaRegenPct != 0 || len(effectRail(t, g)) != 2 {
		t.Fatal("independent fallbacks incorrect")
	}
}

func TestConsumableCatalogIcons(t *testing.T) {
	g := crateTestGame(t)
	if err := validateConsumableIcons(func(key string) bool {
		_, err := os.Stat("../../assets/sprites/interface/ui/" + key + ".png")
		return err == nil
	}); err != nil {
		t.Fatal(err)
	}
	if validateConsumableIcons(func(key string) bool { return key != "status_potion_dodge" }) == nil {
		t.Fatal("missing effect art accepted")
	}
	for key, def := range config.GlobalItems.Items {
		if def.HasTimedBuff() {
			drinkForEffectTest(t, g, key)
		}
	}
	icons := effectRail(t, g)
	if len(icons) == 0 {
		t.Fatal("no drink of the catalog shows on the rail")
	}
	for key, s := range icons {
		rows, _ := g.buffStatusCardRows(s)
		if len(rows) == 0 || strings.Contains(strings.Join(rows.Lines(), " "), "%!") {
			t.Errorf("malformed %s hover: %v", key, rows)
		}
	}
}
