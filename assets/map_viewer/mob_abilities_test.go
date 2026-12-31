package main

import (
	"slices"
	"strings"
	"testing"

	uitext "ugataima/assets/text"
	"ugataima/internal/config"
	"ugataima/internal/game"
	"ugataima/internal/monster"
)

func TestMobAbilityRollsAndPools(t *testing.T) {
	v := overlayTestViewer(t)
	old := mobsPage
	t.Cleanup(func() { mobsPage = old })
	v.browser.mobTab = "Abilities"
	for key, d := range v.monsterCfg.Monsters {
		mobsPage.keys = []string{key}
		mobsPage.selIdx = 0
		mobsPage.info = buildMobInfo(key, d)
		for _, w := range []int{344, 504} {
			rows := v.visibleMobDetails(w)
			var tier config.Difficulty
			pool := false
			counts := map[config.Difficulty]int{}
			assigned := map[config.Difficulty]int{}
			for _, r := range rows {
				if r.header {
					tier, pool = config.Normal, false
					for _, level := range config.Difficulties[1:] {
						if r.text == "- "+mobTierHeader(level) || r.text == "- "+mobTierEliteHeader(level) {
							tier, pool = level, r.text == "- "+mobTierEliteHeader(level)
						}
					}
					continue
				}
				c := r.ability
				if c == nil {
					continue
				}
				end, ready := c.columns(w)
				if abilityInset+game.ShadedTextWidth(r.text) > end-game.ShadedTextWidth(c.value) || c.ready != "" && end >= ready-game.ShadedTextWidth(c.ready) {
					t.Fatalf("%s: %dpx columns collide: %q / %q / %q", key, w, r.text, c.value, c.ready)
				}
				if pool && c.move {
					i := counts[tier]
					if i >= len(monster.Signatures) || r.text != game.CampaignMove(monster.Signatures[i], tier.Tier()).Name {
						t.Fatalf("%s %s cast %d: %q", key, tier, i, r.text)
					}
					counts[tier]++
				}
				if c.move && r.text == uitext.Text("challenge.roll_signature") {
					assigned[tier]++
					if c.value != "-" || c.ready != config.NumberText(float64(tier.Tier().Rank.SignaturePct))+"%" {
						t.Fatalf("%s %s ready roll: %+v", key, tier, c)
					}
				}
			}
			for _, level := range config.Difficulties[1:] {
				n := 0
				if d.CampaignRank(level.Tier(), d.Level) {
					n = 1
				}
				if counts[level] != n*len(monster.Signatures) || assigned[level] != n {
					t.Fatalf("%s %s: %d casts, %d assigned rows, ranked=%v", key, level, counts[level], assigned[level], n != 0)
				}
			}
		}
	}
}

func TestMobAbilityOddsAndFolding(t *testing.T) {
	v := overlayTestViewer(t)
	old := mobsPage
	t.Cleanup(func() { mobsPage = old })
	v.browser.mobTab = "Abilities"
	mobsPage.keys = []string{"ashigaru_firelock"}
	mobsPage.selIdx = 0
	mobsPage.info = buildMobInfo(mobsPage.keys[0], v.monsterCfg.Monsters[mobsPage.keys[0]])
	rows := v.visibleMobDetails(344)
	find := func(title string) catalogDetailRow {
		t.Helper()
		i := slices.IndexFunc(rows, func(r catalogDetailRow) bool { return r.text == title })
		if i < 0 {
			t.Fatalf("missing %s", title)
		}
		return rows[i]
	}
	hardRepeat := func(r catalogDetailRow) bool { return strings.Contains(r.text, "15% instead of a normal attack") }
	start := find("- HARD ELITE CASTS")
	if start.id == "" || find("Gets 1 of these 8 at spawn").ability.value != "12.5% each" || !slices.ContainsFunc(rows, hardRepeat) {
		t.Fatal("the pool must distinguish spawn odds from repeat odds")
	}
	if find("Own abilities").ability.ready != "57.00%" || !slices.ContainsFunc(rows, func(r catalogDetailRow) bool { return strings.Contains(r.text, "Piercing Shot has a 57%") }) ||
		!slices.ContainsFunc(rows, func(r catalogDetailRow) bool { return r.ability != nil && r.ability.ready == "6.45%" }) {
		t.Fatal("50% plus 7 points leaves 43% open, of which 15% is the ready cast")
	}
	v.toggleCatalogSection(start.id)
	rows = v.visibleMobDetails(344)
	find("+ HARD ELITE CASTS")
	find("- IMPOSSIBLE ELITE CASTS")
	if slices.ContainsFunc(rows, hardRepeat) {
		t.Fatal("collapsed Hard pool still visible")
	}
}
