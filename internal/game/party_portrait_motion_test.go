package game

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"ugataima/internal/character"
	"ugataima/internal/config"
	"ugataima/internal/graphics"
	"ugataima/internal/spells"
)

// loadPortraitMotion loads the shipped clips for a test and restores the
// empty catalog the suite otherwise runs with.
func loadPortraitMotion(t *testing.T) {
	t.Helper()
	previous := portraitMotion
	t.Cleanup(func() { portraitMotion = previous })
	if err := LoadPartyPortraitMotion("assets/party_portrait_motion.yaml"); err != nil {
		t.Fatal(err)
	}
}

// The shipped clips load with every hero's layers whole; a clip may name only
// a known pose, and a hero's portrait is layered whole or not at all.
func TestPartyPortraitMotionCatalog(t *testing.T) {
	t.Chdir("../..")
	loadPortraitMotion(t)
	clips := portraitMotion

	good, err := os.ReadFile("assets/party_portrait_motion.yaml")
	if err != nil {
		t.Fatal(err)
	}
	for name, edit := range map[string][2]string{
		"unknown pose": {"{pose: blink, ms: 120}", "{pose: wink, ms: 120}"},
		"no duration":  {"{pose: blink, ms: 120}", "{pose: blink, ms: 0}"},
		"no radius":    {"near_tiles: 3", "near_tiles: 0"},
		"back stagger": {"stagger_ms: 997", "stagger_ms: -1"},
	} {
		if !strings.Contains(string(good), edit[0]) {
			t.Fatalf("%s: the shipped file no longer has %q", name, edit[0])
		}
		path := filepath.Join(t.TempDir(), "motion.yaml")
		if err := os.WriteFile(path, []byte(strings.Replace(string(good), edit[0], edit[1], 1)), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := LoadPartyPortraitMotion(path); err == nil || !strings.Contains(err.Error(), path) {
			t.Errorf("%s: got %v, want a refusal naming the file", name, err)
		}
	}

	whole := map[string]string{}
	for _, layer := range append([]string{portraitBackdropLayer}, portraitPoses...) {
		whole[portraitLayerName("kael", layer)] = "kael.png"
	}
	without := func(layer string) map[string]string {
		sprites := map[string]string{"gareth": "gareth.png"}
		for name, path := range whole {
			if name != portraitLayerName("kael", layer) {
				sprites[name] = path
			}
		}
		return sprites
	}
	if err := clips.validateLayers(without("")); err != nil {
		t.Fatalf("a whole set beside a flat portrait was refused: %v", err)
	}
	for _, layer := range []string{portraitBackdropLayer, portraitNeutralPose, "pain"} {
		if err := clips.validateLayers(without(layer)); err == nil || !strings.Contains(err.Error(), portraitLayerName("kael", layer)) {
			t.Errorf("a set without its %s layer: got %v, want a refusal naming the file", layer, err)
		}
	}
}

// The hurt clip is for lost hit points - before a share of life, or as the
// maximum falls - not for life moved between heroes or a clamped maximum;
// an offensive cast plays the attack clip whether or not it reached a foe;
// and a hero who cannot act holds the plain portrait whatever is armed.
func TestPartyPortraitHurtAndStill(t *testing.T) {
	cfg := loadTestConfig(t)
	t.Chdir("../..")
	loadPortraitMotion(t)
	g := newTestGame(cfg, newTestWorldSized(cfg, 8, 8))
	g.sprites = graphics.NewSpriteManager()
	g.combat = NewCombatSystem(g)
	hurt := func(i int) bool {
		g.updatePortraitHealth()
		return g.portraitSlot(i).hurtUntil > g.uiFrameCount
	}
	for _, m := range g.party.Members {
		m.HitPoints = m.MaxHitPoints
	}
	donor, base := g.party.Members[0], g.portraitSpriteName(g.party.Members[0])
	if !g.sprites.HasSprite(portraitLayerName(base, portraitBackdropLayer)) {
		t.Fatalf("fixture: %s has no layered portrait", base)
	}
	if hurt(0) {
		t.Fatal("a hero at full health plays the hurt clip")
	}

	g.party.Members[1].HitPoints = 1 // a loss the portraits have not seen yet
	before := donor.HitPoints
	if len(g.combat.sharePartyLife(0)) == 0 || donor.HitPoints >= before {
		t.Fatalf("fixture: life sharing left the donor at %d of %d", donor.HitPoints, before)
	}
	if hurt(0) {
		t.Fatal("life sharing played the donor's hurt clip")
	}
	if !hurt(1) {
		t.Fatal("life sharing swallowed the hurt clip of a loss before it")
	}

	// A lowered maximum clamps hit points without hurting; a loss below the
	// new maximum hurts.
	clamped := g.party.Members[3]
	clamped.HitPoints = clamped.MaxHitPoints
	g.updatePortraitHealth()
	g.portraitSlot(3).hurtUntil = 0
	clamped.MaxHitPoints -= 10
	clamped.HitPoints = clamped.MaxHitPoints
	if hurt(3) {
		t.Fatal("a lowered maximum played the hurt clip")
	}
	clamped.MaxHitPoints -= 10
	clamped.HitPoints = clamped.MaxHitPoints - 3
	if !hurt(3) {
		t.Fatal("hit points lost as the maximum fell played no hurt clip")
	}

	// An offensive cast plays the attack clip even when it reaches nobody.
	caster := g.party.Members[2]
	fear, err := spells.GetSpellDefinitionByID("mass_fear")
	if err != nil {
		t.Fatal(err)
	}
	if outcome := g.combat.castSpell(spellCastRequest{ID: "mass_fear", Definition: fear, Caster: caster}); outcome != castNoEffect {
		t.Fatalf("fixture: Mass Fear with no foe around ended %d, want no effect", outcome)
	}
	if g.portraitSlot(2).attackUntil <= g.uiFrameCount {
		t.Fatal("a cast that reached nobody played no attack clip")
	}

	donor.HitPoints -= 1 // poison, burning, backlash
	if !hurt(0) {
		t.Fatal("lost hit points played no hurt clip")
	}
	if name := g.hudPortraitName(0, false, base); name == base {
		t.Fatal("fixture: the hurt hero shows no pose layer")
	}
	donor.Stun.Arm(config.CombatRoundSeconds, cfg.GetTPS())
	if !donor.IsStunned() {
		t.Fatal("fixture: the hero is not stunned")
	}
	if name := g.hudPortraitName(0, true, base); name != base {
		t.Fatalf("a stunned hero shows %s, want the plain portrait", name)
	}
	donor.Stun = character.MMCharacter{}.Stun
	donor.AddCondition(character.ConditionAsleep)
	if name := g.hudPortraitName(0, true, base); name != base {
		t.Fatalf("a sleeping hero shows %s, want the plain portrait", name)
	}
}

// A hero's backdrop is too large to load inside a Draw: the game queues every
// one from Update, behind the loading barrier, as interface art no region
// holds, and reports them warm only once each is baked.
func TestPartyPortraitBackdropsLoadOutsideDraw(t *testing.T) {
	gl := loadingFixture(t)
	t.Chdir("../..")
	backdrops := gl.game.sprites.SpriteNamesWithSuffix(portraitLayerName("", portraitBackdropLayer))
	if len(backdrops) == 0 {
		t.Fatal("fixture: no hero ships a backdrop")
	}
	gl.game.sprites.SetDeferredResourceHandler(gl.deferGameplayResource)
	defer gl.game.sprites.SetDeferredResourceHandler(nil)
	gl.asUIResources(gl.ui.warmPartyPortraitBackdrops) // as Update does: no Draw is under way
	l := gl.loading
	if !l.awaitingFrame || !l.stream.Pending() || gl.ui.portraitBackdropsWarm != 0 {
		t.Fatalf("pause=%v pending=%v warm=%v, want the backdrops queued behind the barrier", l.awaitingFrame, l.stream.Pending(), gl.ui.portraitBackdropsWarm)
	}
	if l.area || len(l.worldRequests) != 0 {
		t.Fatalf("area=%v with %d region requests, want interface art no region holds", l.area, len(l.worldRequests))
	}
}

func TestPartyPortraitFallenPriorityAndRevival(t *testing.T) {
	hero := &character.MMCharacter{HitPoints: 30, MaxHitPoints: 30}
	check := func(want int) {
		t.Helper()
		if got := portraitFall(hero); got != want || hero.IsDown() != (got != portraitAwake) {
			t.Fatalf("conditions %v, portrait %d want %d", hero.Conditions, got, want)
		}
	}
	check(portraitAwake)
	hero.AddCondition(character.ConditionAsleep)
	check(portraitAwake)
	hero.HitPoints = 0
	hero.AddCondition(character.ConditionUnconscious)
	check(portraitUnconscious)
	hero.AddCondition(character.ConditionDead)
	check(portraitDead)
	hero.AddCondition(character.ConditionEradicated)
	check(portraitEradicated)
	hero.Revive(30, false)
	check(portraitEradicated)
	hero.Revive(30, true)
	check(portraitAwake)
}
