package game

import (
	"fmt"
	"testing"

	"ugataima/internal/character"
	"ugataima/internal/config"
	damagecalc "ugataima/internal/damage"
	"ugataima/internal/items"
	monsterPkg "ugataima/internal/monster"
	"ugataima/internal/spells"
	"ugataima/internal/status"
	"ugataima/internal/world"
)

// tuneCardDef changes one card's definition for the test.
func tuneCardDef(t *testing.T, key string, tune func(*config.ItemDefinitionConfig)) {
	t.Helper()
	original := cardItemDef(t, key)
	tuned := *original
	tune(&tuned)
	config.GlobalItems.Items[key] = &tuned
	t.Cleanup(func() { config.GlobalItems.Items[key] = original })
}

func eachTurnMode(t *testing.T, run func(t *testing.T, tb bool)) {
	for _, tb := range []bool{false, true} {
		t.Run(fmt.Sprintf("tb=%t", tb), func(t *testing.T) { run(t, tb) })
	}
}

// spendRound runs the party's clocks for one round of the game's mode.
func spendRound(g *MMGame) {
	if g.turnBasedMode {
		g.tickPartyClocks(true)
		return
	}
	passFrames(g, g.combatRoundFrames())
}

// ghostFight is a dodgeless hero in a fight, with a Ghost Form sure to roll.
func ghostFight(t *testing.T, tb bool) (*MMGame, *character.MMCharacter, *monsterPkg.Monster3D) {
	t.Helper()
	g, c := rareClassGame(t, character.ClassKnight, tb)
	foe := fightFoe(t, g, 9)
	for _, m := range g.party.Members {
		isolateTrueDamageMember(m, 0)
	}
	noPartyDodge(t, g.combat)
	c.MaxHitPoints, c.HitPoints = 1000, 1000
	tuneCardDef(t, "bell_wraith_card", func(d *config.ItemDefinitionConfig) { d.CardGhostFormPct = 100 })
	g.cardSlots[0], _ = resolveCardSlot(items.CreateItemFromYAML("bell_wraith_card"))
	return g, c, foe
}

// Ghost Form guards the acting hero alone against one blow. A field neither
// meets nor spends it, and an early use does not shorten the wait for the next,
// also over a mode switch.
func TestGhostFormDodgesOneBlowARound(t *testing.T) {
	eachTurnMode(t, func(t *testing.T, tb bool) {
		g, c, foe := ghostFight(t, tb)
		blow := monsterCharacterHit{Parts: damagecalc.Parts{Normal: 50}, DamageType: "physical", Melee: true}
		field := monsterCharacterHit{Parts: damagecalc.Parts{Normal: 50}, DamageType: "fire", Hazard: true}
		lost := func(hit monsterCharacterHit) int {
			before := c.HitPoints
			g.combat.monsterHitCharacter(foe, c, "", hit)
			return before - c.HitPoints
		}
		g.commitHeroAction(0, 1)
		if !c.RareClass.GhostForm.Ready() || g.party.Members[1].RareClass.GhostForm.Ready() {
			t.Fatal("the action must turn its own hero spectral, and no other")
		}
		if lost(field) <= 0 || !c.RareClass.GhostForm.Ready() {
			t.Fatal("a field must hurt and leave the form ready")
		}
		if n := lost(blow); n != 0 || c.RareClass.GhostForm.Ready() {
			t.Fatalf("the first blow took %d HP, ready=%t; want it dodged and the form spent", n, c.RareClass.GhostForm.Ready())
		}
		if lost(blow) <= 0 {
			t.Fatal("the form dodged a second blow")
		}
		g.turnBasedMode = !tb
		c.ActionsRemaining = 2
		g.commitHeroAction(0, 1)
		if c.RareClass.GhostForm.Ready() {
			t.Fatal("a spent form came back within its round after a mode switch")
		}
		g.turnBasedMode = tb
		spendRound(g)
		c.ActionsRemaining = 2
		g.commitHeroAction(0, 1)
		if !c.RareClass.GhostForm.Ready() {
			t.Fatal("no new form after the round")
		}
		if tb { // Fast: the enemies' turn is over before their shots arrive
			bolt := blow
			bolt.Melee, bolt.Projectile, bolt.Loosed = false, true, g.releaseStamp()
			g.arrows = []Arrow{{ID: "late", Active: true, LifeTime: 60, Owner: ProjectileOwnerMonster, loosed: bolt.Loosed}}
			spendRound(g)
			spendRound(g) // a hurried party ends one more turn meanwhile
			if lost(blow) <= 0 || !c.RareClass.GhostForm.Ready() {
				t.Fatal("a form past its round must let a new blow through and wait for the old shot")
			}
			if n := lost(bolt); n != 0 || c.RareClass.GhostForm.Ready() {
				t.Fatalf("the shot of the form's round took %d HP, ready=%t; want it dodged once", n, c.RareClass.GhostForm.Ready())
			}
			g.arrows = nil
			c.ActionsRemaining = 2
			g.commitHeroAction(0, 1)
		}
		spendRound(g)
		if form := c.RareClass.GhostForm; form.Ready() || form.Clock.Active() {
			t.Fatal("an unused form outlived its round")
		}
	})
}

// Only an action spent in combat rolls. A jump ends the turn before its action
// is booked, and rolls all the same.
func TestGhostFormNeedsASpentCombatAction(t *testing.T) {
	g, c, _ := ghostFight(t, true)
	c.ActionsRemaining = 0
	g.commitHeroAction(0, 1)
	if c.RareClass.GhostForm.Ready() {
		t.Fatal("a commit that spent no action rolled")
	}
	def, err := spells.GetSpellDefinitionByID("jump")
	if err != nil {
		t.Fatal(err)
	}
	if g.combat.tryCastJump(def, c) != castCommitted || !c.RareClass.GhostForm.Ready() {
		t.Fatal("a jump in combat did not roll")
	}
	c.RareClass.GhostForm, g.currentTurn = character.GhostFormState{}, 0
	g.world.Monsters = nil
	c.ActionsRemaining = 2
	g.commitHeroAction(0, 1)
	if c.RareClass.GhostForm.Ready() {
		t.Fatal("an action out of combat rolled")
	}
}

// A save keeps a spent form's wait and the dragon cards' shared recharge.
func TestCardClocksSurviveASave(t *testing.T) {
	g, c, _ := ghostFight(t, false)
	g.commitHeroAction(0, 1)
	c.RareClass.GhostForm.End()
	g.breathRecharge = roundClock()
	want := c.RareClass.GhostForm
	loaded := reloadIntoFreshGame(t, g, "forest", newTestWorldSized(g.config, 40, 40), nil)
	if got := loaded.party.Members[0].RareClass.GhostForm; got.Clock != want.Clock || !got.Clock.Active() || !got.Spent {
		t.Errorf("ghost form restored as %+v, want %+v, spent and waiting", got, want)
	}
	if loaded.breathRecharge != g.breathRecharge {
		t.Errorf("breath recharge restored as %+v, want %+v", loaded.breathRecharge, g.breathRecharge)
	}
}

// Whatever the party does to itself takes no HP with a Golden Thief Bug Card:
// Inferno, which burns the enemies either way, Strong Magic's price and a step
// on a relic. Without the card each of them does.
func TestSelfDamageGuard(t *testing.T) {
	eachTurnMode(t, func(t *testing.T, tb bool) {
		for _, guarded := range []bool{false, true} {
			g, c := rareClassGame(t, character.ClassSorcerer, tb)
			foe := fightFoe(t, g, 9)
			for _, m := range g.party.Members {
				m.MaxHitPoints, m.HitPoints = 1000, 1000
			}
			if guarded {
				g.cardSlots[0].key = "golden_thief_bug_card"
			}
			c.Skills[character.SkillStrongMagic] = &character.Skill{Mastery: character.MasteryGrandMaster}
			hurts := func(source string, run func()) {
				t.Helper()
				before := c.HitPoints
				run()
				if hurt := c.HitPoints < before; hurt == guarded {
					t.Errorf("guarded=%t: %s took %d HP", guarded, source, before-c.HitPoints)
				}
			}
			def, err := spells.GetSpellDefinitionByID("inferno")
			if err != nil {
				t.Fatal(err)
			}
			if !g.combat.castResolvedSpell("inferno", def, c, 0, false, false) {
				t.Fatal("inferno refused")
			}
			if foe.HitPoints >= foe.MaxHitPoints {
				t.Errorf("guarded=%t: the enemy took no damage", guarded)
			}
			for _, m := range g.party.Members {
				if hurt := m.HitPoints < m.MaxHitPoints; hurt == guarded {
					t.Errorf("guarded=%t: %s has %d/%d HP", guarded, m.Name, m.HitPoints, m.MaxHitPoints)
				}
			}
			hurts("Strong Magic", func() { g.combat.applyStrongMagicBurn(c, def, 20) })
			c.Equipment[items.SlotOffHand] = items.CreateItemFromYAML("tide_heart")
			g.world.Tiles[10][8] = world.TileDeepWater
			g.refreshPassage()
			hurts("a step on Tide Heart", func() { g.payRelicStep(8, 10) })
		}
	})
}

// breathFight is a swordsman whose collected card is sure to breathe, a foe in
// reach at one tile and another only the breath reaches, two tiles behind it.
func breathFight(t *testing.T, tb bool, card string) (g *MMGame, near, far *monsterPkg.Monster3D) {
	t.Helper()
	g, c := rareClassGame(t, character.ClassKnight, tb)
	c.Equipment[items.SlotMainHand] = items.CreateWeaponFromYAML("iron_sword")
	delete(c.Equipment, items.SlotOffHand)
	if cardItemDef(t, card).CardBreathPct > 0 {
		tuneCardDef(t, card, func(d *config.ItemDefinitionConfig) { d.CardBreathPct = 100 })
	}
	g.cardSlots[0].key = card
	return g, fightFoe(t, g, 9), fightFoe(t, g, 11)
}

// breathe swings once and lets the breath run out; it returns the HP foe lost.
func breathe(t *testing.T, g *MMGame, foe *monsterPkg.Monster3D) int {
	t.Helper()
	before := foe.HitPoints
	g.party.Members[0].RTCooldown = 0
	if !g.combat.EquipmentMeleeAttack() {
		t.Fatal("fixture: the swing was refused")
	}
	if g.turnBasedMode && g.breath != nil && foe.HitPoints == before && g.combat.breathStrikes(g.breath.breathFan, foe) {
		t.Error("a Fast turn's breath must land inside its action")
	}
	for range 3 * g.config.GetTPS() {
		g.combat.updateDragonBreath()
	}
	if g.breath != nil || g.breathInFlight() {
		t.Error("the breath never ended")
	}
	return before - foe.HitPoints
}

// One swing releases one breath: it hits every foe of the fan once in the
// card's school and nobody beside it, then every dragon card waits a round,
// also after the collection was swapped.
func TestDragonCardBreath(t *testing.T) {
	eachTurnMode(t, func(t *testing.T, tb bool) {
		g, _, far := breathFight(t, tb, "dragon_red_card")
		beside := fightFoeAt(t, g, 8, 12)
		damage := config.Balance().Combat.DragonBreath.Damage
		if got := breathe(t, g, far); got != damage {
			t.Fatalf("the breath took %d HP, want %d once", got, damage)
		}
		if beside.HitPoints != beside.MaxHitPoints {
			t.Error("the breath hit a foe outside its fan")
		}
		g.cardSlots[0].key = ""
		g.normalizeReactiveCards()
		tuneCardDef(t, "dragon_card", func(d *config.ItemDefinitionConfig) { d.CardBreathPct = 100 })
		g.cardSlots[0].key = "dragon_card"
		if got := breathe(t, g, far); got != 0 {
			t.Errorf("a breath within the recharge took %d HP", got)
		}
		g.cardSlots[0].key = "dragon_red_card"
		far.Resistances = map[monsterPkg.DamageType]int{convertToMonsterDamageType("dark"): 50}
		spendRound(g)
		if got := breathe(t, g, far); got <= 0 || got >= damage {
			t.Errorf("a dark-resistant foe lost %d HP to the Red Dragon's breath, want a cut of %d", got, damage)
		}
	})
}

// Solid cover stops the breath.
func TestDragonCardBreathStopsAtAWall(t *testing.T) {
	g, _, far := breathFight(t, true, "dragon_card")
	g.world.Tiles[10][10] = world.TileWall
	if got := breathe(t, g, far); got != 0 {
		t.Fatalf("the breath took %d HP through a wall", got)
	}
}

// What rolls a breath: the first hit of a paid hero action that takes HP from a
// foe in the fan, once.
func TestDragonBreathRollBelongsToOnePaidAction(t *testing.T) {
	blow := func() partyMonsterAttack { return partyMonsterAttack{HeroBlow: true, claim: &noteClaim{paid: true}} }
	for _, tc := range []struct {
		name string
		card string
		edit func(g *MMGame, a *partyMonsterAttack, hp *int, near *monsterPkg.Monster3D)
		want bool
	}{
		{"a paid hit", "dragon_card", func(*MMGame, *partyMonsterAttack, *int, *monsterPkg.Monster3D) {}, true},
		{"an unpaid hit", "dragon_card", func(_ *MMGame, a *partyMonsterAttack, _ *int, _ *monsterPkg.Monster3D) { a.claim.paid = false }, false},
		{"a second hit of the action", "dragon_card", func(_ *MMGame, a *partyMonsterAttack, _ *int, _ *monsterPkg.Monster3D) { a.claim.breathed = true }, false},
		{"a later leg of a shot", "dragon_card", func(_ *MMGame, a *partyMonsterAttack, _ *int, _ *monsterPkg.Monster3D) { a.Continuation = true }, false},
		{"a proc", "dragon_card", func(_ *MMGame, a *partyMonsterAttack, _ *int, _ *monsterPkg.Monster3D) { a.HeroBlow = false }, false},
		{"a hit that took no HP", "dragon_card", func(_ *MMGame, _ *partyMonsterAttack, hp *int, _ *monsterPkg.Monster3D) { *hp = 0 }, false},
		{"a foe behind the party", "dragon_card", func(g *MMGame, _ *partyMonsterAttack, _ *int, near *monsterPkg.Monster3D) {
			near.X, near.Y = TileCenterFromTile(6, 10, float64(g.config.GetTileSize()))
		}, false},
		{"while recharging", "dragon_card", func(g *MMGame, _ *partyMonsterAttack, _ *int, _ *monsterPkg.Monster3D) {
			g.breathRecharge = roundClock()
		}, false},
		{"an elder card", "elder_dragon_card", func(*MMGame, *partyMonsterAttack, *int, *monsterPkg.Monster3D) {}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			g, near, _ := breathFight(t, false, tc.card)
			attack, hp := blow(), 5
			tc.edit(g, &attack, &hp, near)
			g.combat.rollDragonBreath(near, attack, hp > 0)
			if got := g.combat.breathPending != ""; got != tc.want {
				t.Fatalf("breath due = %t, want %t", got, tc.want)
			}
			// The recharge is over: the action still has no second roll.
			g.combat.breathPending, g.breathRecharge = "", status.DualClock{}
			g.combat.rollDragonBreath(near, attack, hp > 0)
			if g.combat.breathPending != "" {
				t.Fatal("the action rolled twice")
			}
		})
	}
	// An outright kill is a hit too: it takes all the foe has.
	g, near, _ := breathFight(t, false, "dragon_card")
	g.combat.disintegratePartyTarget(near, nil, g.party.Members[0], blow(), 0, logHeroText("Hero"))
	if near.IsAlive() || g.combat.breathPending == "" {
		t.Fatalf("alive=%t, breath %q; want the kill to roll", near.IsAlive(), g.combat.breathPending)
	}
}

// An overwatch shot spends no action, so its arrows roll no breath; an ordinary
// shot's do.
func TestOverwatchShotIsNoPaidAction(t *testing.T) {
	g, c := rareClassGame(t, character.ClassKnight, false)
	c.Equipment[items.SlotMainHand] = items.CreateWeaponFromYAML("hunting_bow")
	delete(c.Equipment, items.SlotOffHand)
	foe := fightFoe(t, g, 11)
	paid := func() bool {
		if len(g.arrows) == 0 || g.arrows[0].claim == nil {
			t.Fatal("fixture: no arrow with an action")
		}
		return g.arrows[0].claim.paid
	}
	if !g.combat.EquipmentMeleeAttack() || !paid() {
		t.Fatal("an ordinary shot is a paid action")
	}
	g.arrows = nil
	c.RTCooldown = 0
	if !g.fireOverwatch(0, foe) || paid() {
		t.Fatal("an overwatch shot is no paid action")
	}
}

// The collection names each breath once per school and the shared recharge once.
func TestDragonCardCollectionLines(t *testing.T) {
	g := newTestCombatSystemWithConfig(t).game
	one := cardItemDef(t, "dragon_card").CardEffectLines()
	g.cardSlots[0].key = "dragon_card"
	g.cardSlots[1].key = "dragon_card"
	g.cardSlots[2].key = "dragon_green_card"
	earth := cardItemDef(t, "dragon_green_card").CardEffectLines()[0]
	if got := g.cardCollectionEffectLines(); len(one) != 2 || len(got) != 3 || got[0] != one[0] || got[1] != earth || got[2] != one[1] {
		t.Fatalf("collection lines %q, want fire, earth and one recharge line", got)
	}
}

func TestDragonBreathFastFlight(t *testing.T) {
	g, near, far := breathFight(t, true, "dragon_card")
	hero := g.party.Members[0]
	hero.Equipment[items.SlotMainHand] = items.CreateWeaponFromYAML("hunting_bow")
	if !g.combat.EquipmentMeleeAttack() || len(g.arrows) == 0 || !g.partyTurnUnsettled() {
		t.Fatal("Fast response would precede the paid shot")
	}
	g.cardSlots[0].key = ""
	if g.partyTurnUnsettled() {
		t.Fatal("a shot without a dragon card delayed the response")
	}
	g.cardSlots[0].key = "dragon_card"
	g.currentTurn = 1
	(&GameLoop{game: g}).updateMonstersTurnBased()
	if g.monsterTurnResolved || g.currentTurn != 1 {
		t.Fatal("monster response was early")
	}
	shot := g.arrows[0]
	g.arrows = nil
	g.combat.applyProjectileDamage(&shot, near, shot.ID)
	if !g.partyTurnUnsettled() {
		t.Fatal("pending breath did not hold enemy response")
	}
	g.combat.updateDragonBreath()
	if g.partyTurnUnsettled() || far.HitPoints == far.MaxHitPoints {
		t.Fatal("breath not resolved before response")
	}
	late := fightFoe(t, g, 10)
	for range g.config.GetTPS() {
		g.combat.updateDragonBreath()
	}
	if late.HitPoints != late.MaxHitPoints {
		t.Fatal("a visual crest hit a later arrival")
	}
}

func TestDragonBreathFreeSpellKeepsOnlyNotes(t *testing.T) {
	cs, hero, _, foe := bellFight(t, false)
	def, err := spells.GetSpellDefinitionByID("firebolt")
	if err != nil {
		t.Fatal(err)
	}
	defer cs.beginNoteClaim()()
	parent := cs.claim
	parent.paid = true
	if !cs.castResolvedSpell(def.ID, def, hero, 0, false, false) || len(cs.game.magicProjectiles) == 0 {
		t.Fatal("no bolt")
	}
	p := cs.game.magicProjectiles[0]
	if p.claim.canBreathe() || p.claim.noteOwner() != parent || cs.claim != parent || !parent.canBreathe() {
		t.Fatal("free spell lost shared notes or inherited the paid roll")
	}
	cs.applyProjectileDamage(&p, foe, p.ID)
	if cs.game.wraithGear.Toll.Life.Active() {
		t.Fatal("a free bolt marked a new foe")
	}
}

func TestDragonBreathCoverAndClock(t *testing.T) {
	g, _, far := breathFight(t, true, "dragon_card")
	g.world.Tiles[10][10] = world.TileWall
	g.combatPreferences.ClassicTurnBased = true
	g.combat.breathPending = "fire"
	g.combat.releaseDragonBreath()
	b := g.breath
	if !g.breathInFlight() || b.cover[len(b.cover)/2] >= 2 || b.cover[0] <= 2 {
		t.Fatalf("cover %v", b.cover)
	}
	for range g.config.GetTPS() {
		g.combat.updateDragonBreath()
	}
	if g.breathInFlight() || far.HitPoints != far.MaxHitPoints {
		t.Fatal("front crossed cover or blocked next action")
	}
}
