package game

import (
	"encoding/json"
	"fmt"
	"math"
	"testing"

	uitext "ugataima/assets/text"
	"ugataima/internal/character"
	"ugataima/internal/config"
	"ugataima/internal/items"
	monsterPkg "ugataima/internal/monster"
	"ugataima/internal/status"

	"github.com/hajimehoshi/ebiten/v2"
)

// assassinFight is an Assassin (level 10: every strike owned) at tile (8,10)
// facing +X with weapon in her main hand, and a foe in the party's fight at
// tile (tx,10).
func assassinFight(t *testing.T, tb bool, weapon string, tx int) (*MMGame, *character.MMCharacter, *monsterPkg.Monster3D) {
	t.Helper()
	g, c := rareClassGame(t, character.ClassAssassin, tb)
	g.maxMessages = 50
	c.Equipment[items.SlotMainHand] = items.CreateWeaponFromYAML(weapon)
	return g, c, fightFoe(t, g, tx)
}

// fightFoe is a foe at tile (tx,10) that joined the party's fight, with
// no armor, resistance or dodge.
func fightFoe(t *testing.T, g *MMGame, tx int) *monsterPkg.Monster3D {
	t.Helper()
	return fightFoeAt(t, g, tx, 10)
}

// fightFoeAt is fightFoe at tile (tx,ty).
func fightFoeAt(t *testing.T, g *MMGame, tx, ty int) *monsterPkg.Monster3D {
	t.Helper()
	m := spawnTestMonsterAt(g, tx, ty)
	m.ArmorClass, m.PerfectDodge, m.Resistances = 0, 0, nil
	m.MaxHitPoints, m.HitPoints = 1000, 1000
	m.JoinPlayerFight()
	if !g.inPartyFight(m) {
		t.Fatal("fixture: the foe is not in the party's fight")
	}
	return m
}

func lastMessage(g *MMGame) string {
	msgs := g.GetCombatMessages()
	if len(msgs) == 0 {
		return ""
	}
	return msgs[len(msgs)-1]
}

// A refused strike spends nothing and says why: wrong weapon, no foe in reach,
// a foe outside the fight, a spent opening (naming Feint once she owns it), an
// opening her strike in flight holds, Feint on a foe that is already open,
// and a strike she has not learned.
func TestStrikeRefusalsSpendNothing(t *testing.T) {
	cases := []struct {
		name, key string
		setup     func(g *MMGame, c *character.MMCharacter, m *monsterPkg.Monster3D)
		want      string
	}{
		{"wrong weapon", "ambush", func(g *MMGame, c *character.MMCharacter, m *monsterPkg.Monster3D) {
			c.Equipment[items.SlotMainHand] = items.CreateWeaponFromYAML("hunting_bow")
		}, uitext.Text("technique.refusal_weapon", "dagger")},
		{"no foe in reach", "ambush", func(g *MMGame, c *character.MMCharacter, m *monsterPkg.Monster3D) {
			ts := float64(g.config.GetTileSize())
			m.X, m.Y = TileCenterFromTile(14, 10, ts)
		}, uitext.Text("technique.refusal_no_foe")},
		{"foe outside the fight", "ambush", func(g *MMGame, c *character.MMCharacter, m *monsterPkg.Monster3D) {
			m.EndPlayerEngagement()
			m.State = monsterPkg.StateIdle
		}, uitext.Text("technique.refusal_not_in_fight")},
		{"opening spent, Feint owned", "cutthroat", func(g *MMGame, c *character.MMCharacter, m *monsterPkg.Monster3D) {
			c.RareClass.SpentOpenings = map[string]bool{m.ID: true}
		}, uitext.Text("technique.refusal_opening_spent_reopen", config.Technique("feint").Name)},
		{"opening spent, before Feint", "ambush", func(g *MMGame, c *character.MMCharacter, m *monsterPkg.Monster3D) {
			c.Level = config.Technique("feint").Level - 1
			c.RareClass.SpentOpenings = map[string]bool{m.ID: true}
		}, uitext.Text("technique.refusal_opening_spent")},
		{"deathblow on a spent opening", "deathblow", func(g *MMGame, c *character.MMCharacter, m *monsterPkg.Monster3D) {
			c.RareClass.SpentOpenings = map[string]bool{m.ID: true}
		}, uitext.Text("technique.refusal_opening_spent_reopen", config.Technique("feint").Name)},
		{"opening held by a strike in flight", "cutthroat", func(g *MMGame, c *character.MMCharacter, m *monsterPkg.Monster3D) {
			c.RareClass.ReserveOpening(m.ID, 7)
		}, uitext.Text("technique.refusal_opening_held")},
		{"feint on an open foe", "feint", func(g *MMGame, c *character.MMCharacter, m *monsterPkg.Monster3D) {}, uitext.Text("technique.refusal_already_open")},
		{"a strike she has not learned, Ambush AUTO on", "deathblow", func(g *MMGame, c *character.MMCharacter, m *monsterPkg.Monster3D) {
			c.Level = config.Technique("deathblow").Level - 1
			c.RareClass.Automatic = map[string]bool{"ambush": true} // AUTO never stands in for it
		}, uitext.Text("technique.refusal_level", config.Technique("deathblow").Name, config.Technique("deathblow").Level)},
	}
	for _, tc := range cases {
		for _, tb := range []bool{false, true} {
			t.Run(tc.name, func(t *testing.T) {
				g, c, m := assassinFight(t, tb, "magic_dagger", 9)
				tc.setup(g, c, m)
				sp, hp, spent := c.SpellPoints, m.HitPoints, c.RareClass.SpentOpenings[m.ID]
				if g.useTechnique(0, tc.key, techniqueByHand, true) {
					t.Fatal("the strike went through")
				}
				if got := lastMessage(g); got != tc.want {
					t.Fatalf("refusal %q, want %q", got, tc.want)
				}
				if c.SpellPoints != sp || m.HitPoints != hp || c.RTCooldown != 0 || c.ActionsRemaining != 2 || c.RareClass.SpentOpenings[m.ID] != spent {
					t.Fatalf("a refusal spent something: SP %d->%d HP %d->%d recovery %d actions %d", sp, c.SpellPoints, hp, m.HitPoints, c.RTCooldown, c.ActionsRemaining)
				}
			})
		}
	}
}

// A strike that lands is the hero's weapon action: SP, the weapon's recovery
// (RT) or one action (TB), and its rule on the opening; Cutthroat weakens a
// survivor. A dodged strike still pays but keeps the opening.
func TestStrikeLandsAsAWeaponAction(t *testing.T) {
	cases := []struct {
		key      string
		spent    bool // the foe's opening is spent before the strike
		dodge    bool
		wantOpen bool
	}{
		{"ambush", false, false, false},
		{"cutthroat", false, false, false},
		{"feint", true, false, true},
		{"deathblow", false, false, false},
		{"ambush", false, true, true},
		{"feint", true, true, false},
	}
	for _, tc := range cases {
		for _, tb := range []bool{false, true} {
			t.Run(tc.key, func(t *testing.T) {
				g, c, m := assassinFight(t, tb, "magic_dagger", 9)
				if tc.spent {
					c.RareClass.SpentOpenings = map[string]bool{m.ID: true}
				}
				if tc.dodge {
					m.PerfectDodge = 100
				}
				d := config.Technique(tc.key)
				sp, cost, hp := c.SpellPoints, g.techniqueSPCost(c, d), m.HitPoints
				if !g.useTechnique(0, tc.key, techniqueByHand, true) {
					t.Fatalf("refused: %s", lastMessage(g))
				}
				if c.SpellPoints != sp-cost {
					t.Fatalf("SP %d, want %d", c.SpellPoints, sp-cost)
				}
				if tb && c.ActionsRemaining != 1 || !tb && c.RTCooldown != g.combat.WeaponCooldownFrames(c) {
					t.Fatalf("not one weapon action: actions %d recovery %d (weapon %d)", c.ActionsRemaining, c.RTCooldown, g.combat.WeaponCooldownFrames(c))
				}
				if got := c.RareClass.OpenTo(m.ID); got != tc.wantOpen {
					t.Fatalf("open after the strike = %v, want %v", got, tc.wantOpen)
				}
				if !tc.dodge && m.HitPoints >= hp {
					t.Fatal("the strike did no damage")
				}
				caught := countCombatLog(g, "off guard") > 0
				if wantCaught := !tc.dodge && d.Strike.Opening == config.StrikeOpeningSpend; caught != wantCaught {
					t.Fatalf("off-guard line %v, want %v", caught, wantCaught)
				}
				weakened := m.WeakenPct > 0
				if weakened != (!tc.dodge && d.Strike.WeakenPct > 0) {
					t.Fatalf("weaken %d%% after %s", m.WeakenPct, tc.key)
				}
				if weakened && (m.WeakenPct != 25 || m.Weaken.Turns != 2 || m.Weaken.Frames != 6*g.config.GetTPS()) {
					t.Fatalf("Cutthroat weaken %d%% for %d rounds / %d frames, want 25%% for 2 rounds / 6 s", m.WeakenPct, m.Weaken.Turns, m.Weaken.Frames)
				}
			})
		}
	}
}

// Step 14b: a strike multiplies the normal damage of its clean primary hit on
// its own foe - by its power, and Deathblow by the foe's missing health before
// the hit. Another foe, a splash or graze, and a spent strike take plain damage.
func TestStrikeShareOfNormalDamage(t *testing.T) {
	g, c, m := assassinFight(t, false, "magic_dagger", 9)
	other := fightFoe(t, g, 9)
	def := lookupWeaponConfig(c.Equipment[items.SlotMainHand])
	rider := func(key string, tier int, target *monsterPkg.Monster3D) *strikeRider {
		return &strikeRider{hero: c, def: config.Technique(key), target: target, tier: tier}
	}
	claimed := rider("ambush", 0, m)
	claimed.claimed = true
	cases := []struct {
		name    string
		victim  *monsterPkg.Monster3D
		strike  *strikeRider
		primary bool
		hp      int
		want    int
	}{
		{"plain hit", m, nil, true, 100, 20},
		{"ambush novice", m, rider("ambush", 0, m), true, 100, 32},
		{"ambush grandmaster", m, rider("ambush", 3, m), true, 100, 44},
		{"feint novice", m, rider("feint", 0, m), true, 100, 16},
		{"deathblow at full health", m, rider("deathblow", 0, m), true, 100, 20},
		{"deathblow novice at half health", m, rider("deathblow", 0, m), true, 50, 30},
		{"deathblow grandmaster at half health", m, rider("deathblow", 3, m), true, 50, 42},
		{"another foe", other, rider("ambush", 0, m), true, 100, 20},
		{"splash or graze", m, rider("ambush", 0, m), false, 100, 20},
		{"already landed", m, claimed, true, 100, 20},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			tc.victim.MaxHitPoints, tc.victim.HitPoints = 100, tc.hp
			attack := g.combat.newPartyWeaponAttack(20, 0, "physical", def, def.Name, false, false, 0)
			attack.PrimaryHit, attack.Strike = tc.primary, tc.strike
			g.combat.applyPartyMonsterAttack(tc.victim, attack)
			if got := tc.hp - tc.victim.HitPoints; got != tc.want {
				t.Fatalf("lost %d HP, want %d", got, tc.want)
			}
		})
	}
	// Each blow of a pair takes the share, Deathblow's missing-health bonus
	// measured once before the first blow; a kill by the later blow is the
	// strike's own and earns its refund.
	for _, tc := range []struct {
		key    string
		hp     int
		want   [2]int
		refund bool
	}{
		{"ambush", 100, [2]int{32, 32}, false},
		{"deathblow", 70, [2]int{26, 26}, false},
		{"deathblow", 50, [2]int{30, 20}, true},
	} {
		t.Run(fmt.Sprintf("pair/%s at %d%%", tc.key, tc.hp), func(t *testing.T) {
			m.MaxHitPoints, m.HitPoints = 100, tc.hp
			c.RareClass.RefundLock = status.DualClock{}
			s := rider(tc.key, 0, m)
			s.pair = true
			for i, want := range tc.want {
				hp := m.HitPoints
				attack := g.combat.newPartyWeaponAttack(20, 0, "physical", def, def.Name, false, false, 0)
				attack.PrimaryHit, attack.Strike = true, s
				g.combat.applyPartyMonsterAttack(m, attack)
				g.combat.settlePartyHit(m, def, c, c.Name, attack, nil, nil) // the blow lands, as a swing's does
				if got := hp - m.HitPoints; got != want {
					t.Fatalf("blow %d lost %d HP, want %d", i+1, got, want)
				}
			}
			if got := c.RareClass.RefundLock.Active(); got != tc.refund {
				t.Fatalf("refund %v, want %v", got, tc.refund)
			}
		})
	}
}

// A strike with a paired weapon, through the real action (useTechnique ->
// performStrike -> the weapon swing): both blows take the strike's share,
// Deathblow's measured once before the first, and a kill by the second blow
// earns Deathblow's refund. Compared with a plain swing of the same weapon on
// the same foe, crits off.
func TestStrikePairThroughTheDispatcher(t *testing.T) {
	for _, tc := range []struct {
		name  string
		key   string
		share float64 // of a plain blow, on both blows
		kill  bool    // the foe at half health dies to the second blow
	}{
		{"ambush", "ambush", float64(config.TierValue(config.Technique("ambush").Power, 0)) / 100, false},
		{"deathblow at half health", "deathblow", 1.5, false}, // power 100%, +100% x half missing
		{"deathblow kills with the second blow", "deathblow", 1.5, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			g, c, m := assassinFight(t, false, "bronze_cesti", 9)
			weapon := c.Equipment[items.SlotMainHand]
			def := lookupWeaponConfig(weapon)
			if def.StrikeCount() != 2 {
				t.Fatal("fixture: the weapon is not a pair")
			}
			authored := def.CritChance
			t.Cleanup(func() { def.CritChance = authored })
			def.CritChance = -100
			if chance := g.combat.CalculateWeaponCritChance(weapon, c); chance != 0 {
				t.Fatalf("fixture: crit chance %d%%", chance)
			}
			g.withActor(0, func() {
				defer g.combat.beginPartyTargetAim(m)()
				g.combat.equipmentAttackAtAngle(g.combat.partyAttackAngle(), true)
			})
			plain := m.MaxHitPoints - m.HitPoints
			if plain <= 0 || plain%2 != 0 || !c.RareClass.OpenTo(m.ID) {
				t.Fatalf("fixture: plain swing took %d HP, open %v", plain, c.RareClass.OpenTo(m.ID))
			}
			c.RTCooldown, c.ActionsRemaining = 0, 2
			// A blow is its normal damage plus the mastery's true damage; the
			// share scales only the normal part.
			skill, _ := character.WeaponSkillForCategory("dagger")
			trueDmg := config.Skills().WeaponMastery.TrueDamagePerTier.At(c.SkillTier(skill))
			normal := plain/2 - trueDmg
			blow := int(math.Round(float64(normal)*tc.share)) + trueDmg
			switch {
			case tc.kill: // the first blow leaves 1 HP, the second kills
				m.HitPoints = blow + 1
				m.MaxHitPoints = 2 * m.HitPoints
			case tc.key == "deathblow":
				// A small pool, so a share read again after the first blow
				// (more HP missing) would change the second.
				m.MaxHitPoints, m.HitPoints = 100, 50
				if 2*blow >= m.HitPoints {
					t.Fatalf("fixture: the pair (%d) would kill at %d HP", 2*blow, m.HitPoints)
				}
				missingAfter := float64(m.MaxHitPoints-m.HitPoints+blow) / float64(m.MaxHitPoints)
				if reread := int(math.Round(float64(normal)*(1+missingAfter))) + trueDmg; reread == blow {
					t.Fatalf("fixture: a share read again after the first blow gives the same %d", blow)
				}
			default:
				m.HitPoints = m.MaxHitPoints
			}
			hp := m.HitPoints
			if !g.useTechnique(0, tc.key, techniqueByHand, true) {
				t.Fatalf("%s refused: %q", tc.key, lastMessage(g))
			}
			if tc.kill {
				if m.IsAlive() || !c.RareClass.RefundLock.Active() || c.RTCooldown != 0 {
					t.Fatalf("the second blow's kill: alive %v lock %v recovery %d", m.IsAlive(), c.RareClass.RefundLock.Active(), c.RTCooldown)
				}
				return
			}
			if got := hp - m.HitPoints; got != 2*blow {
				t.Fatalf("pair took %d HP, want 2 x %d (normal %d x %.2f + true %d)", got, blow, normal, tc.share, trueDmg)
			}
		})
	}
}

// The opening is a foe's state while it is in the party's fight: open when it
// joins, spent by a strike, open again after its own attack on the party (not
// after another action), and dropped when it leaves the fight or dies. The
// badge shows only while a living Assassin of the party has it open.
func TestOpeningFollowsTheFight(t *testing.T) {
	g, c, m := assassinFight(t, false, "magic_dagger", 9)
	if !c.RareClass.OpenTo(m.ID) || !g.openingShown(m) {
		t.Fatal("a foe that joined the fight is not open")
	}
	if !g.useTechnique(0, "ambush", techniqueByHand, false) || g.openingShown(m) {
		t.Fatal("Ambush did not spend the opening")
	}
	act := func(attacksParty bool) {
		g.combat.monsterActionScope(m, nil, func() bool {
			if attacksParty {
				g.combat.recordMonsterPartyAttack(m)
			}
			return true
		})
	}
	act(false)
	if c.RareClass.OpenTo(m.ID) {
		t.Fatal("an action that was no attack on the party reopened the foe")
	}
	act(true)
	if !c.RareClass.OpenTo(m.ID) || !g.openingShown(m) {
		t.Fatal("the foe's attack on the party did not reopen it")
	}

	c.RareClass.SpentOpenings = map[string]bool{m.ID: true}
	g.tickPartyClocks(false)
	if !c.RareClass.SpentOpenings[m.ID] {
		t.Fatal("the mark of a foe still in the fight was dropped")
	}
	m.EndPlayerEngagement()
	m.State = monsterPkg.StateIdle
	g.tickPartyClocks(false)
	if len(c.RareClass.SpentOpenings) != 0 || g.openingShown(m) {
		t.Fatal("a foe that left the fight kept its mark or its badge")
	}
	m.JoinPlayerFight()
	if !c.RareClass.OpenTo(m.ID) || !g.openingShown(m) {
		t.Fatal("a foe that rejoined the fight is not open")
	}

	c.RareClass.SpentOpenings = map[string]bool{m.ID: true}
	m.HitPoints = 0
	g.tickPartyClocks(false)
	if len(c.RareClass.SpentOpenings) != 0 {
		t.Fatal("a dead foe kept its mark")
	}

	m2 := fightFoe(t, g, 9)
	c.HitPoints = 0
	c.Conditions = append(c.Conditions, character.ConditionDead)
	if g.openingShown(m2) {
		t.Fatal("the badge shows with no living Assassin")
	}
}

// Deathblow's kill refund: a strike that kills gives its action back - in RT
// no recovery, in TB the action unspent - and arms the lock; a second kill
// under the lock pays as usual.
func TestDeathblowKillRefund(t *testing.T) {
	for _, tb := range []bool{false, true} {
		t.Run(map[bool]string{false: "rt", true: "tb"}[tb], func(t *testing.T) {
			g, c, m := assassinFight(t, tb, "magic_dagger", 9)
			m.HitPoints = 1
			c.Clockwork.QuickDraw = true
			if !g.useTechnique(0, "deathblow", techniqueByHand, true) || m.IsAlive() {
				t.Fatal("Deathblow did not kill")
			}
			if c.Clockwork.QuickDraw != tb {
				t.Fatal("Quick Draw must go with the real-time attack, refunded or not")
			}
			ready := uitext.Text("combat.strike_refund", config.Technique("deathblow").Name, c.Name)
			if c.RTCooldown != 0 || c.ActionsRemaining != 2 || g.partyActionsUsed != 0 || !c.RareClass.RefundLock.Active() || countCombatLog(g, ready) != 1 {
				t.Fatalf("no refund: recovery %d actions %d used %d lock %v", c.RTCooldown, c.ActionsRemaining, g.partyActionsUsed, c.RareClass.RefundLock.Active())
			}
			m2 := fightFoe(t, g, 9)
			m2.HitPoints = 1
			if !g.useTechnique(0, "deathblow", techniqueByHand, true) || m2.IsAlive() {
				t.Fatal("the second Deathblow did not kill")
			}
			if tb && c.ActionsRemaining != 1 || !tb && c.RTCooldown == 0 || countCombatLog(g, ready) != 1 {
				t.Fatalf("a kill under the lock was refunded: recovery %d actions %d", c.RTCooldown, c.ActionsRemaining)
			}
		})
	}
}

// A thrown strike holds the foe's opening while it flies: a second strike
// cannot spend it. The hit spends it; a dodge gives it back; a foe that
// attacks the party meanwhile stays open after the blade lands.
func TestThrownStrikeHoldsItsOpening(t *testing.T) {
	cases := []struct {
		name     string
		dodge    bool
		attacks  bool
		wantOpen bool
	}{
		{"hit", false, false, false},
		{"dodged", true, false, true},
		{"foe attacks in flight", false, true, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			g, c, m := assassinFight(t, true, "throwing_knife", 11)
			if tc.dodge {
				m.PerfectDodge = 100
			}
			if !g.useTechnique(0, "ambush", techniqueByHand, true) || len(g.arrows) == 0 {
				t.Fatalf("no throw: %s", lastMessage(g))
			}
			if c.RareClass.OpenTo(m.ID) || g.useTechnique(0, "ambush", techniqueByHand, true) {
				t.Fatal("a second strike could spend the held opening")
			}
			if tc.attacks {
				g.combat.monsterActionScope(m, nil, func() bool { g.combat.recordMonsterPartyAttack(m); return true })
			}
			flyShots(t, g, &GameLoop{game: g})
			if got := c.RareClass.OpenTo(m.ID); got != tc.wantOpen {
				t.Fatalf("open after the throw = %v, want %v", got, tc.wantOpen)
			}
		})
	}
}

// A thrown kill comes late: it refunds only on time - RT clears the recovery
// still owed if the hero did nothing since (none owed: nothing to refund, no
// lock), TB returns the action while the party turn it was spent in is open
// and the mode is the same.
func TestThrownDeathblowRefundsOnlyOnTime(t *testing.T) {
	cases := []struct {
		name    string
		tb      bool
		between func(g *MMGame, c *character.MMCharacter)
		refund  bool
	}{
		{"rt on time", false, nil, true},
		{"rt after another action", false, func(g *MMGame, c *character.MMCharacter) { c.ArmRecovery(5) }, false},
		{"rt after the recovery ran out", false, func(g *MMGame, c *character.MMCharacter) { c.RTCooldown = 0 }, false},
		{"tb in the same party turn", true, nil, true},
		{"tb after the party turn ended", true, func(g *MMGame, c *character.MMCharacter) { g.endPartyTurn() }, false},
		{"tb in a later party turn", true, func(g *MMGame, c *character.MMCharacter) { g.endPartyTurn(); g.startPartyTurn() }, false},
		{"tb, landing in real time", true, func(g *MMGame, c *character.MMCharacter) { g.turnBasedMode = false }, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			g, c, m := assassinFight(t, tc.tb, "throwing_knife", 11)
			m.HitPoints = 1
			cursor := c.NextTBAttackOffHand
			if !g.useTechnique(0, "deathblow", techniqueByHand, true) || len(g.arrows) == 0 {
				t.Fatalf("no throw: %s", lastMessage(g))
			}
			thrown := c.NextTBAttackOffHand // the throw books the other hand
			if tc.between != nil {
				tc.between(g, c)
			}
			recovery, actions, booked := c.RTCooldown, c.ActionsRemaining, c.NextTBAttackOffHand
			flyShots(t, g, &GameLoop{game: g})
			if m.IsAlive() {
				t.Fatal("the blade did not kill")
			}
			refunded := c.RareClass.RefundLock.Active()
			if refunded != tc.refund {
				t.Fatalf("refund %v, want %v", refunded, tc.refund)
			}
			switch {
			case !tc.refund && (c.RTCooldown != recovery || c.ActionsRemaining != actions):
				t.Fatalf("a late kill changed the action: recovery %d->%d actions %d->%d", recovery, c.RTCooldown, actions, c.ActionsRemaining)
			case tc.refund && !tc.tb && c.RTCooldown != 0:
				t.Fatalf("RT recovery %d left after an on-time kill", c.RTCooldown)
			case tc.refund && tc.tb && (c.ActionsRemaining != 2 || g.partyActionsUsed != 0):
				t.Fatalf("TB action not returned: actions %d used %d", c.ActionsRemaining, g.partyActionsUsed)
			}
			if want := map[bool]bool{true: cursor, false: booked}[tc.refund]; c.NextTBAttackOffHand != want || thrown == cursor {
				t.Fatalf("hand cursor %v (before %v, thrown %v, booked %v), want %v", c.NextTBAttackOffHand, cursor, thrown, booked, want)
			}
		})
	}
}

// A save keeps the spent openings and the refund lock; an opening held by a
// blade in flight is open in the save, which keeps no projectiles.
func TestOpeningMarksSurviveASave(t *testing.T) {
	g, c := rareClassGame(t, character.ClassAssassin, false)
	c.RareClass.SpentOpenings = map[string]bool{"spent": true}
	c.RareClass.ReserveOpening("held", 7)
	c.RareClass.RefundLock.Arm(3, g.config.GetTPS())
	raw, err := json.Marshal(buildCharacterSave(c))
	if err != nil {
		t.Fatal(err)
	}
	var saved CharacterSave
	if err := json.Unmarshal(raw, &saved); err != nil {
		t.Fatal(err)
	}
	r := restoreCharacterSave(saved).RareClass
	if r.OpenTo("spent") || !r.OpenTo("held") || r.RefundLock != c.RareClass.RefundLock {
		t.Fatalf("restored spent=%v held=%v lock=%+v, want spent, open, %+v", !r.OpenTo("spent"), !r.OpenTo("held"), r.RefundLock, c.RareClass.RefundLock)
	}
	if c.RareClass.OpenTo("held") {
		t.Fatal("saving released the live hold")
	}
}

// Every weapon attack of hers - Space, R, F and a click, in both modes -
// takes the strike her AUTO picks for its foe, ahead of the slotted strike:
// Ambush on an open foe at 60% HP or more, Deathblow on an open foe under
// it, Feint on a spent opening. It is one weapon action. With no AUTO,
// Space strikes with the slotted strike when it can and otherwise attacks
// plainly and silently; F says why.
func TestWeaponAttackTakesTheAutoStrike(t *testing.T) {
	all := []string{"ambush", "feint", "deathblow"}
	cases := []struct {
		name, key, slot string // key: space, r, f, click
		auto            []string
		hpPct           int
		spent           bool
		want            string // the strike that fires; "" a plain attack, "refused" nothing
		wantOpen        bool
	}{
		{"no AUTO, Space: the slotted strike", "space", "ambush", nil, 100, false, "ambush", false},
		{"no AUTO, Space past a refused strike: a plain attack", "space", "ambush", nil, 100, true, "", false},
		{"no AUTO, F past a refused strike: the reason", "f", "ambush", nil, 100, true, "refused", false},
		{"Space, open foe at full HP: Ambush", "space", "", all, 100, false, "ambush", false},
		{"R, open foe at 60%: Ambush", "r", "", all, 60, false, "ambush", false},
		{"click, open foe at 59%: Deathblow", "click", "", all, 59, false, "deathblow", false},
		{"F with Cutthroat slotted: Ambush goes ahead", "f", "cutthroat", all, 100, false, "ambush", false},
		{"R, spent opening: Feint", "r", "", all, 100, true, "feint", true},
		{"Deathblow AUTO alone, foe at full HP: a plain attack", "space", "", []string{"deathblow"}, 100, false, "", true},
	}
	keys := map[string]ebiten.Key{"space": ebiten.KeySpace, "r": ebiten.KeyR, "f": ebiten.KeyF}
	for _, tc := range cases {
		for _, tb := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/tb=%v", tc.name, tb), func(t *testing.T) {
				g, c, m := assassinFight(t, tb, "magic_dagger", 9)
				for _, o := range g.party.Members[1:] {
					o.ActionsRemaining, o.RTCooldown = 0, 1000 // she alone can act
				}
				c.RareClass.Automatic = map[string]bool{}
				for _, k := range tc.auto {
					c.RareClass.Automatic[k] = true
				}
				if tc.slot != "" {
					it, _ := config.TechniqueItem(tc.slot)
					c.Equipment[items.SlotQuickAction] = it
				}
				if tc.spent {
					c.RareClass.SpentOpenings = map[string]bool{m.ID: true}
				}
				// The slotted strike's page warns when an AUTO strike may go ahead of it.
				if d := config.Technique(tc.slot); d != nil && autoStrikeOver(c, d) != (len(tc.auto) > 0) {
					t.Fatalf("%s page warns of an AUTO strike = %v with AUTO %v", tc.slot, len(tc.auto) == 0, tc.auto)
				}
				m.HitPoints = m.MaxHitPoints * tc.hpPct / 100
				sp, hp := c.SpellPoints, m.HitPoints
				ih := NewInputHandler(g)
				if tc.key == "click" {
					if !ih.performMouseSmartAttack(m) {
						t.Fatal("the click did not attack")
					}
				} else {
					rareInputPress(ih, tb, keys[tc.key])
				}
				cost := 0
				if d := config.Technique(tc.want); d != nil {
					cost = g.techniqueSPCost(c, d)
				}
				if c.SpellPoints != sp-cost {
					t.Fatalf("SP %d -> %d, want the cost of %q (%d)", sp, c.SpellPoints, tc.want, cost)
				}
				if tc.want == "refused" {
					if got, want := lastMessage(g), uitext.Text("technique.refusal_opening_spent_reopen", config.Technique("feint").Name); got != want {
						t.Fatalf("F said %q, want %q", got, want)
					}
					if m.HitPoints != hp || c.RTCooldown != 0 || c.ActionsRemaining != 2 {
						t.Fatalf("a refusal acted: HP %d->%d recovery %d actions %d", hp, m.HitPoints, c.RTCooldown, c.ActionsRemaining)
					}
					return
				}
				if m.HitPoints >= hp {
					t.Fatal("the attack did no damage")
				}
				if tb && c.ActionsRemaining != 1 || !tb && c.RTCooldown != g.combat.WeaponCooldownFrames(c) {
					t.Fatalf("not one weapon action: actions %d recovery %d (weapon %d)", c.ActionsRemaining, c.RTCooldown, g.combat.WeaponCooldownFrames(c))
				}
				if got := c.RareClass.OpenTo(m.ID); got != tc.wantOpen {
					t.Fatalf("open after the attack = %v, want %v", got, tc.wantOpen)
				}
			})
		}
	}
}
