package game

import (
	"testing"

	"ugataima/internal/config"
	damagecalc "ugataima/internal/damage"
)

func TestCardImpactFollowsAttackAndLandedHit(t *testing.T) {
	cs := newTestCombatSystemWithConfig(t)
	g := cs.game
	for _, c := range g.party.Members {
		isolateTrueDamageMember(c, 0)
		c.HitPoints, c.MaxHitPoints = 10000, 10000
	}
	noPartyDodge(t, cs)
	g.party.Members[0].Luck = 100 * LuckToDodgeDivisor

	check := func(key string, school damagecalc.Type, style config.PartyCardFX) {
		t.Helper()
		g.clearCardFx()
		a := catalogPartyAttack(key)
		a.School = school
		if !castTestPartyAttack(cs, mkTestMonster("Caster", 1000), a, 100) {
			t.Fatalf("%s did not fire", key)
		}
		if g.cardFxActive(fxImpact, 0) != 0 {
			t.Errorf("%s painted a dodged hit", key)
		}
		if g.cardFxActive(fxImpact, 1) == 0 || g.cardImpacts[1] != (cardImpact{style, school}) {
			t.Errorf("%s (%s) got %+v, want %s on the struck member", key, school, g.cardImpacts[1], style)
		}
	}
	check("fireburst", damagecalc.Fire, config.CardBurst)
	check("inferno", damagecalc.Fire, config.CardInferno)
	for _, school := range config.CardBreathSchools {
		check("dragon_breath", damagecalc.Type(school), config.CardBreath)
	}
}

func TestCardImpactSelfSplashUsesAttackStyle(t *testing.T) {
	g, _, _ := tbBehaviorGame(t, 5, 5)
	equipSpellAndPrepareCaster(t, g.combat, "inferno", 100, 30)
	for _, c := range g.party.Members {
		c.MaxHitPoints, c.HitPoints = 1000, 1000
	}
	// Change only the attack's presentation. Both casters must see it.
	cfg := *g.config
	cfg.Graphics.PartyCardFX = map[string]config.PartyCardFX{"inferno": config.CardBurst}
	g.config = &cfg
	if !g.combat.CastEquippedSpell() {
		t.Fatal("inferno cast failed")
	}
	for i := range g.party.Members {
		if g.cardFxActive(fxImpact, i) == 0 || g.cardImpacts[i].style != config.CardBurst {
			t.Errorf("self-splash on member %d did not use the authored impact", i)
		}
	}
}

func TestCardImpactPreviewMatchesCombatAndExpires(t *testing.T) {
	p := fxPreviewForTest(t, setupPreviewSandboxTest(t))
	seen := map[cardImpact]bool{}
	for _, it := range p.Items() {
		if it.impact.style == "" {
			continue
		}
		p.Select(it)
		if seen[it.impact] || !it.usesCardStage() || p.g.cardImpacts[fxHeroIdx] != it.impact || !p.g.anyTimedCardFxActive(fxHeroIdx) {
			t.Fatalf("missing or duplicate card impact: %s", it.Label)
		}
		seen[it.impact] = true
		for range p.g.framesForSeconds(PartyFlameSeconds) {
			p.Step()
		}
		if p.g.anyTimedCardFxActive(fxHeroIdx) {
			t.Fatalf("%s left the card layer active", it.Label)
		}
	}
	if len(seen) != len(config.CardBreathSchools)+2 {
		t.Fatalf("expected burst, inferno and all breaths, got %v", seen)
	}
}
