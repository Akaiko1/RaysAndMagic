package game

import (
	"cmp"
	"fmt"
	"math"
	"slices"
	"strings"
	"testing"

	uitext "ugataima/assets/text"
	"ugataima/internal/character"
	"ugataima/internal/config"
	damagecalc "ugataima/internal/damage"
	"ugataima/internal/items"
	monsterPkg "ugataima/internal/monster"
	"ugataima/internal/status"
	"ugataima/internal/world"
)

const gmTier = int(character.MasteryGrandMaster)

// setSkill gives c skill s at tier (0 Novice .. 3 Grandmaster); a negative
// tier takes the skill away.
func setSkill(c *character.MMCharacter, s character.SkillType, tier int) {
	if tier < 0 {
		delete(c.Skills, s)
		return
	}
	c.Skills[s] = &character.Skill{Mastery: character.SkillMastery(tier)}
}

// heroBlow is hero c's clean primary weapon hit with def: normal damage
// (critical: already multiplied) and true damage.
func heroBlow(g *MMGame, c *character.MMCharacter, def *config.WeaponDefinitionConfig, normal, trueDmg int, critical bool) partyMonsterAttack {
	a := g.combat.newPartyWeaponAttack(normal, trueDmg, "physical", def, def.Name, def.IsRanged(), critical, 0)
	a.byHero(c)
	a.PrimaryHit = true
	return a
}

// Jeweler's Eye: a direct dagger hit treats the foe's armor as if the skill's
// share of what the weapon's own pierce left were gone, each share rounding
// down in turn. Oracle: the same blow without the skill on a foe with that
// much less armor.
func TestJewelersEyeIgnoresArmor(t *testing.T) {
	g, c, m := assassinFight(t, false, "magic_dagger", 9)
	dagger := lookupWeaponConfigByKey("magic_dagger")
	pierced := *dagger
	pierced.ArmorPiercePct = 20
	sword := lookupWeaponConfigByKey("iron_sword")
	lost := func(def *config.WeaponDefinitionConfig, ac int, edit func(*partyMonsterAttack)) int {
		m.ArmorClass, m.MaxHitPoints, m.HitPoints = ac, 100000, 100000
		a := heroBlow(g, c, def, 1000, 0, false)
		if edit != nil {
			edit(&a)
		}
		g.combat.applyPartyMonsterAttack(m, a)
		return 100000 - m.HitPoints
	}
	setSkill(c, character.SkillJewelersEye, -1)
	if lost(dagger, 40, nil) == lost(dagger, 36, nil) || lost(dagger, 40, nil) == lost(dagger, 30, nil) || lost(dagger, 4, nil) == lost(dagger, 3, nil) {
		t.Fatal("fixture: armor 30/36/40 or 3/4 deal the same damage")
	}
	cases := []struct {
		name   string
		tier   int
		def    *config.WeaponDefinitionConfig
		edit   func(*partyMonsterAttack)
		armor  int // the foe's armor; 0 for 40
		sameAs int // armor the blow meets without the skill, plain dagger or sword
	}{
		{"novice", 0, dagger, nil, 0, 36},
		{"grandmaster", gmTier, dagger, nil, 0, 30},
		{"after the weapon's own pierce", gmTier, &pierced, nil, 0, 24},
		{"each share rounds down in turn", gmTier, &pierced, nil, 7, 3}, // 7 -> 5 -> 3; one combined share would leave 4
		{"splash or graze", gmTier, dagger, func(a *partyMonsterAttack) { a.PrimaryHit = false }, 0, 40},
		{"a later leg of a shot", gmTier, dagger, func(a *partyMonsterAttack) { a.Continuation = true }, 0, 40},
		{"not a dagger", gmTier, sword, nil, 0, 40},
		{"no skill", -1, dagger, nil, 0, 40},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			plainDef := dagger
			if tc.def == sword {
				plainDef = sword
			}
			setSkill(c, character.SkillJewelersEye, -1)
			want := lost(plainDef, tc.sameAs, nil)
			setSkill(c, character.SkillJewelersEye, tc.tier)
			armor := cmp.Or(tc.armor, 40)
			if got := lost(tc.def, armor, tc.edit); got != want {
				t.Fatalf("lost %d HP on armor %d, want %d (armor %d unskilled)", got, armor, want, tc.sameAs)
			}
		})
	}
}

// Fault Line: at Grandmaster Jeweler's Eye a strike whose own opening rule is
// spend strips its survivor's armor - Grandmaster Cutthroat included, which
// needs no opening; the strongest shred holds.
func TestFaultLineStripsArmor(t *testing.T) {
	k := config.Skills().JewelersEye
	cases := []struct {
		name, key   string
		jewelers    int
		insideGuard bool // Grandmaster Knife Work
		spent       bool // the foe's opening is spent before the strike
		shred       int  // a shred already on the foe
		want        int
	}{
		{"ambush", "ambush", gmTier, false, false, 0, k.GrandmasterShredPct},
		{"cutthroat on a spent foe", "cutthroat", gmTier, true, true, 0, k.GrandmasterShredPct},
		{"feint", "feint", gmTier, false, true, 0, 0},
		{"below grandmaster", "ambush", gmTier - 1, false, false, 0, 0},
		{"a stronger shred holds", "ambush", gmTier, false, false, k.GrandmasterShredPct + 10, k.GrandmasterShredPct + 10},
	}
	for _, tc := range cases {
		for _, tb := range []bool{false, true} {
			t.Run(tc.name, func(t *testing.T) {
				g, c, m := assassinFight(t, tb, "magic_dagger", 9)
				setSkill(c, character.SkillJewelersEye, tc.jewelers)
				if tc.insideGuard {
					setSkill(c, character.SkillKnifeWork, gmTier)
				}
				if tc.spent {
					c.RareClass.SpentOpenings = map[string]bool{m.ID: true}
				}
				if tc.shred > 0 {
					m.ApplyArmorShred(tc.shred, 1000, 100)
				}
				if !g.useTechnique(0, tc.key, techniqueByHand, true) || !m.IsAlive() {
					t.Fatalf("%s did not land on a survivor: %q", tc.key, lastMessage(g))
				}
				if m.ArmorShredPct != tc.want {
					t.Fatalf("armor shred %d%%, want %d%%", m.ArmorShredPct, tc.want)
				}
				if tc.want == k.GrandmasterShredPct {
					var clock status.DualClock
					clock.Arm(k.GrandmasterShredSeconds, g.config.GetTPS())
					if m.ArmorShred.Frames != clock.Frames || m.ArmorShred.Turns != clock.Turns {
						t.Fatalf("shred clock %+v, want %+v", m.ArmorShred, clock)
					}
				}
			})
		}
	}
}

// Inside Guard: at Grandmaster Knife Work Cutthroat neither needs nor spends
// an opening, but still needs a foe in the fight; Ambush still spends one,
// and the card stops naming the opening only for Cutthroat.
func TestInsideGuardFreesCutthroat(t *testing.T) {
	cut := config.Technique("cutthroat")
	cases := []struct {
		name, key string
		setup     func(g *MMGame, c *character.MMCharacter, m *monsterPkg.Monster3D)
		refusal   string // "" when the strike lands
		wantOpen  bool
	}{
		{"cutthroat on a spent foe", "cutthroat", func(g *MMGame, c *character.MMCharacter, m *monsterPkg.Monster3D) {
			c.RareClass.SpentOpenings = map[string]bool{m.ID: true}
		}, "", false},
		{"cutthroat keeps an open foe open", "cutthroat", nil, "", true},
		{"cutthroat on a foe outside the fight", "cutthroat", func(g *MMGame, c *character.MMCharacter, m *monsterPkg.Monster3D) {
			m.EndPlayerEngagement()
			m.State = monsterPkg.StateIdle
		}, uitext.Text("technique.refusal_not_in_fight"), true},
		{"ambush on a spent foe", "ambush", func(g *MMGame, c *character.MMCharacter, m *monsterPkg.Monster3D) {
			c.RareClass.SpentOpenings = map[string]bool{m.ID: true}
		}, uitext.Text("technique.refusal_opening_spent_reopen", config.Technique("feint").Name), false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			g, c, m := assassinFight(t, false, "magic_dagger", 9)
			setSkill(c, character.SkillKnifeWork, gmTier)
			if tc.setup != nil {
				tc.setup(g, c, m)
			}
			sp, cost := c.SpellPoints, g.techniqueSPCost(c, config.Technique(tc.key))
			landed := g.useTechnique(0, tc.key, techniqueByHand, true)
			if tc.refusal != "" {
				if landed || lastMessage(g) != tc.refusal || c.SpellPoints != sp {
					t.Fatalf("landed %v, refusal %q, SP %d->%d; want refusal %q", landed, lastMessage(g), sp, c.SpellPoints, tc.refusal)
				}
				return
			}
			if !landed || c.SpellPoints != sp-cost || m.WeakenPct != cut.Strike.WeakenPct {
				t.Fatalf("landed %v SP %d->%d weaken %d%%: %q", landed, sp, c.SpellPoints, m.WeakenPct, lastMessage(g))
			}
			if got := c.RareClass.OpenTo(m.ID); got != tc.wantOpen {
				t.Fatalf("open after Cutthroat = %v, want %v", got, tc.wantOpen)
			}
			if countCombatLog(g, "off guard") != 0 {
				t.Fatal("Cutthroat with no opening rule caught the foe off guard")
			}
		})
	}
	spendText := config.StrikeOpeningText(config.StrikeOpeningSpend)
	for _, tc := range []struct {
		key  string
		tier int
		want bool
	}{{"cutthroat", gmTier - 1, true}, {"cutthroat", gmTier, false}, {"ambush", gmTier, true}} {
		_, c := rareClassGame(t, character.ClassAssassin, false)
		setSkill(c, character.SkillKnifeWork, tc.tier)
		line := techniqueMagnitude(c, config.Technique(tc.key), 60)
		if got := strings.Contains(line, spendText); got != tc.want {
			t.Fatalf("%s at tier %d: card %q names the opening = %v, want %v", tc.key, tc.tier, line, got, tc.want)
		}
	}
}

// Second Wind: an ordinary direct dagger hit returns SP, up to max SP; a
// thrown one pays its thrower when it lands, if she is alive. A strike, a
// dodged blow, another weapon or no skill pay nothing.
func TestSecondWindReturnsSP(t *testing.T) {
	sp := config.Skills().SecondWind.SP
	cases := []struct {
		name, weapon string
		tx, tier     int
		setup        func(g *MMGame, c *character.MMCharacter, m *monsterPkg.Monster3D)
		inFlight     func(g *MMGame, c *character.MMCharacter)
		want         int
	}{
		{"swing, novice", "magic_dagger", 9, 0, nil, nil, sp.At(0)},
		{"swing, grandmaster", "magic_dagger", 9, gmTier, nil, nil, sp.At(gmTier)},
		{"at max SP", "magic_dagger", 9, gmTier, func(g *MMGame, c *character.MMCharacter, m *monsterPkg.Monster3D) { c.SpellPoints = c.MaxSpellPoints }, nil, 0},
		{"dodged", "magic_dagger", 9, gmTier, func(g *MMGame, c *character.MMCharacter, m *monsterPkg.Monster3D) { m.PerfectDodge = 100 }, nil, 0},
		{"no skill", "magic_dagger", 9, -1, nil, nil, 0},
		{"a sword", "iron_sword", 9, gmTier, nil, nil, 0},
		{"thrown", "throwing_knife", 11, gmTier, nil, nil, sp.At(gmTier)},
		{"thrown, the thrower died", "throwing_knife", 11, gmTier, nil, func(g *MMGame, c *character.MMCharacter) {
			c.HitPoints = 0
			c.Conditions = append(c.Conditions, character.ConditionDead)
		}, 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			g, c, m := assassinFight(t, false, tc.weapon, tc.tx)
			setSkill(c, character.SkillSecondWind, tc.tier)
			c.SpellPoints = 50
			if tc.setup != nil {
				tc.setup(g, c, m)
			}
			before, hp := c.SpellPoints, m.HitPoints
			if !g.combat.equipmentAttackAtAngle(g.camera.Angle, false) {
				t.Fatal("no attack")
			}
			if tc.inFlight != nil {
				tc.inFlight(g, c)
			}
			flyShots(t, g, &GameLoop{game: g})
			if m.PerfectDodge == 0 && m.HitPoints >= hp {
				t.Fatal("the blow missed")
			}
			if got := c.SpellPoints - before; got != tc.want {
				t.Fatalf("SP %+d, want %+d", got, tc.want)
			}
		})
	}
	g, c, _ := assassinFight(t, false, "magic_dagger", 9)
	setSkill(c, character.SkillSecondWind, gmTier)
	c.SpellPoints = 50 // room for a return to show
	before, cost := c.SpellPoints, g.techniqueSPCost(c, config.Technique("ambush"))
	if !g.useTechnique(0, "ambush", techniqueByHand, true) || c.SpellPoints != before-cost {
		t.Fatalf("a strike's hit paid Second Wind: SP %d->%d, cost %d", before, c.SpellPoints, cost)
	}
}

// Paid in Blood: at Grandmaster Second Wind a strike's direct kill returns
// the SP it cost, once per the refund lock it shares with Deathblow. A late
// thrown Deathblow returns the SP even when it cannot return the action; a
// kill that returns nothing (the thrower full or dead) arms no lock.
func TestPaidInBloodRefundsKillSP(t *testing.T) {
	cases := []struct {
		name, key, weapon string
		tx, tier          int
		kill, locked      bool
		inFlight          func(g *MMGame, c *character.MMCharacter)
		refundSP          bool
		refundAction      bool
		atMax             bool // the thrower is at max SP when the blade lands
	}{
		{"ambush kill", "ambush", "magic_dagger", 9, gmTier, true, false, nil, true, false, false},
		{"a kill under the lock", "ambush", "magic_dagger", 9, gmTier, true, true, nil, false, false, false},
		{"deathblow kill", "deathblow", "magic_dagger", 9, gmTier, true, false, nil, true, true, false},
		{"late thrown deathblow", "deathblow", "throwing_knife", 11, gmTier, true, false, func(g *MMGame, c *character.MMCharacter) { c.ArmRecovery(5) }, true, false, false},
		{"thrown ambush kill", "ambush", "throwing_knife", 11, gmTier, true, false, nil, true, false, false},
		{"below grandmaster", "ambush", "magic_dagger", 9, gmTier - 1, true, false, nil, false, false, false},
		{"a survivor", "ambush", "magic_dagger", 9, gmTier, false, false, nil, false, false, false},
		{"thrown kill, the thrower full", "ambush", "throwing_knife", 11, gmTier, true, false, func(g *MMGame, c *character.MMCharacter) { c.SpellPoints = c.MaxSpellPoints }, false, false, true},
		{"thrown kill, the thrower dead", "ambush", "throwing_knife", 11, gmTier, true, false, func(g *MMGame, c *character.MMCharacter) {
			c.HitPoints = 0
			c.Conditions = append(c.Conditions, character.ConditionDead)
		}, false, false, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			g, c, m := assassinFight(t, false, tc.weapon, tc.tx)
			setSkill(c, character.SkillSecondWind, tc.tier)
			if tc.kill {
				m.HitPoints = 1
			}
			if tc.locked {
				c.RareClass.RefundLock.Arm(30, g.config.GetTPS())
			}
			d := config.Technique(tc.key)
			sp, cost := c.SpellPoints, g.techniqueSPCost(c, d)
			if !g.useTechnique(0, tc.key, techniqueByHand, true) {
				t.Fatalf("refused: %q", lastMessage(g))
			}
			if tc.inFlight != nil {
				tc.inFlight(g, c)
			}
			flyShots(t, g, &GameLoop{game: g})
			if m.IsAlive() == tc.kill {
				t.Fatalf("killed = %v, want %v", !m.IsAlive(), tc.kill)
			}
			want := sp - cost
			if tc.refundSP {
				want = sp
			}
			if tc.atMax {
				want = c.MaxSpellPoints
			}
			if c.SpellPoints != want {
				t.Fatalf("SP %d, want %d (cost %d)", c.SpellPoints, want, cost)
			}
			refundLine := uitext.Text("combat.strike_sp_refund", c.Name, cost, d.Name)
			if n := countCombatLog(g, refundLine); n != map[bool]int{false: 0, true: 1}[tc.refundSP] {
				t.Fatalf("%d SP refund lines, want refund %v", n, tc.refundSP)
			}
			if want := tc.refundSP || tc.refundAction || tc.locked; c.RareClass.RefundLock.Active() != want {
				t.Fatalf("refund lock %v, want %v", c.RareClass.RefundLock.Active(), want)
			}
			if refunded := c.RTCooldown == 0; refunded != tc.refundAction {
				t.Fatalf("action refunded = %v, want %v (recovery %d)", refunded, tc.refundAction, c.RTCooldown)
			}
		})
	}
}

// Crosscut: a direct dagger hit deals a share of its regular damage (no
// critical, true damage or strike share) to the nearest other foe within
// the skill radius of its target; ties go to spawn order.
func TestCrosscutCutsTheNextFoe(t *testing.T) {
	k := config.Skills().Crosscut
	mult := config.Balance().Combat.CritDamageMultiplier
	cases := []struct {
		name, weapon string
		tier, tx     int
		others       [][2]int // other foes, in spawn order
		ally         bool     // the first other is the party's ally
		critical     bool
		trueDmg      int
		wall         bool
		want         []int // HP each other foe loses
	}{
		{"novice", "magic_dagger", 0, 9, [][2]int{{9, 10}}, false, false, 0, false, []int{100 * k.DamagePct.At(0) / 100}},
		{"grandmaster", "magic_dagger", gmTier, 9, [][2]int{{9, 10}}, false, false, 0, false, []int{100 * k.DamagePct.At(gmTier) / 100}},
		{"a critical hit carries its regular damage", "magic_dagger", 0, 9, [][2]int{{9, 10}}, false, true, 0, false, []int{100 * k.DamagePct.At(0) / 100}},
		{"true damage stays with the first foe", "magic_dagger", 0, 9, [][2]int{{9, 10}}, false, false, 50, false, []int{100 * k.DamagePct.At(0) / 100}},
		{"nearest, ties by spawn order", "throwing_knife", 0, 10, [][2]int{{11, 11}, {10, 11}, {11, 10}}, false, false, 0, false, []int{0, 100 * k.DamagePct.At(0) / 100, 0}},
		{"at skill radius behind cover", "throwing_knife", gmTier, 10, [][2]int{{10, 10 + k.ReachTiles}}, false, false, 0, true, []int{100 * k.DamagePct.At(gmTier) / 100}},
		{"outside skill radius", "throwing_knife", gmTier, 10, [][2]int{{11, 10 + k.ReachTiles}}, false, false, 0, false, []int{0}},
		{"beyond the weapon's reach", "magic_dagger", gmTier, 9, [][2]int{{10, 10}}, false, false, 0, false, []int{100 * k.DamagePct.At(gmTier) / 100}},
		{"the party's ally", "magic_dagger", gmTier, 9, [][2]int{{9, 10}}, true, false, 0, false, []int{0}},
		{"no skill", "magic_dagger", -1, 9, [][2]int{{9, 10}}, false, false, 0, false, []int{0}},
		{"a sword", "iron_sword", gmTier, 9, [][2]int{{9, 10}}, false, false, 0, false, []int{0}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			g, c, m := assassinFight(t, false, tc.weapon, tc.tx)
			setSkill(c, character.SkillCrosscut, tc.tier)
			var others []*monsterPkg.Monster3D
			for _, p := range tc.others {
				others = append(others, fightFoeAt(t, g, p[0], p[1]))
			}
			if tc.ally {
				others[0].Bound = true
			}
			normal := 100
			if tc.critical {
				normal *= mult
			}
			a := heroBlow(g, c, lookupWeaponConfigByKey(tc.weapon), normal, tc.trueDmg, tc.critical)
			if tc.wall {
				g.world.Tiles[11][tc.tx] = world.TileWall
				g.collisionSystem.UpdateTileChecker(g.world)
				if g.attackLineClear(m.X, m.Y, others[0].X, others[0].Y) {
					t.Fatal("fixture: second foe must be behind cover")
				}
			}
			g.combat.settlePartyHit(m, a.WeaponDef, c, c.Name, a, nil, nil)
			for i, o := range others {
				if got := o.MaxHitPoints - o.HitPoints; got != tc.want[i] {
					t.Fatalf("foe %d at %v lost %d HP, want %d", i, tc.others[i], got, tc.want[i])
				}
			}
		})
	}
}

// The contact passives (Second Wind, Crosscut) answer the hero's own direct
// hit through the real swing and shot: a disintegrating hit counts; a graze
// through a dodge, a returning blade's way back and a hit on the party's own
// ally do not.
func TestContactPassivesAnswerTheDirectHit(t *testing.T) {
	sp := config.Skills().SecondWind.SP.At(gmTier)
	cases := []struct {
		name, weapon string
		tx           int
		path         string // "swing", "settle" (a hit on the target, no swing), "out", "back"
		setup        func(t *testing.T, c *character.MMCharacter, m *monsterPkg.Monster3D)
		answered     bool
	}{
		{"a swing", "magic_dagger", 9, "swing", nil, true},
		{"a disintegrating swing", "serpent_fang", 9, "swing", func(t *testing.T, c *character.MMCharacter, m *monsterPkg.Monster3D) {
			def := lookupWeaponConfigByKey("serpent_fang")
			old := def.DisintegrateChance
			t.Cleanup(func() { def.DisintegrateChance = old })
			def.DisintegrateChance = 1
		}, true},
		{"a graze through a dodge", "magic_dagger", 9, "swing", func(t *testing.T, c *character.MMCharacter, m *monsterPkg.Monster3D) {
			setSkill(c, character.SkillDagger, gmTier)
			m.PerfectDodge = 100
		}, false},
		{"a hit on the party's ally", "magic_dagger", 9, "settle", func(t *testing.T, c *character.MMCharacter, m *monsterPkg.Monster3D) {
			m.Bound = true
		}, false},
		{"a returning blade on its way out", "solstice_returning_gale", 11, "out", nil, true},
		{"a returning blade on its way back", "solstice_returning_gale", 11, "back", nil, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			g, c, m := assassinFight(t, false, tc.weapon, tc.tx)
			setSkill(c, character.SkillSecondWind, gmTier)
			setSkill(c, character.SkillCrosscut, gmTier)
			second := fightFoeAt(t, g, 8, 11)
			if tc.path == "out" || tc.path == "back" {
				second = fightFoeAt(t, g, tc.tx, 11)
			}
			if tc.setup != nil {
				tc.setup(t, c, m)
			}
			c.SpellPoints = 50
			switch tc.path {
			case "swing":
				if !g.combat.equipmentAttackAtAngle(g.camera.Angle, false) {
					t.Fatal("no swing")
				}
				flyShots(t, g, &GameLoop{game: g})
			case "settle":
				def := lookupWeaponConfigByKey(tc.weapon)
				g.combat.settlePartyHit(m, def, c, c.Name, heroBlow(g, c, def, 100, 0, false), nil, nil)
			default:
				if !g.combat.equipmentAttackAtAngle(g.camera.Angle, false) || len(g.arrows) != 1 {
					t.Fatal("no throw")
				}
				shot := g.arrows[0]
				g.arrows = nil
				g.combat.applyProjectileDamage(&shot, m, shot.ID)
				if tc.path == "back" { // the blade flies on as a continuation, then turns
					if len(g.arrows) != 1 {
						t.Fatalf("%d continuations, want 1", len(g.arrows))
					}
					back := g.arrows[0]
					g.arrows = nil
					c.SpellPoints, second.HitPoints = 50, second.MaxHitPoints
					back.X, back.Y = m.X, m.Y // it turns where it flew on from
					if !g.combat.beginReturningBlade(&back) {
						t.Fatal("the blade did not turn back")
					}
					before := m.HitPoints
					g.combat.applyProjectileDamage(&back, m, back.ID)
					if m.HitPoints >= before {
						t.Fatal("the way back did not land")
					}
				}
			}
			if tc.path != "settle" && m.HitPoints >= m.MaxHitPoints {
				t.Fatal("the blow did not land")
			}
			gained, cut := c.SpellPoints-50, second.MaxHitPoints-second.HitPoints
			if answered := gained == sp && cut > 0; answered != tc.answered || (!tc.answered && (gained != 0 || cut != 0)) {
				t.Fatalf("SP %+d (Second Wind %d), the next foe lost %d; want answered %v", gained, sp, cut, tc.answered)
			}
		})
	}
}

// Pass the Cut: at Grandmaster Crosscut the cut on a surviving second foe
// carries the landed strike's Weaken or reopening - never its share, never a
// spent opening, never past a blade's hold.
func TestPassTheCut(t *testing.T) {
	k := config.Skills().Crosscut
	cases := []struct {
		name, key  string
		tier       int
		spent      bool // the second foe's opening was spent
		held       bool // a blade in flight holds the second foe's opening
		wantWeaken int
		wantOpen   bool
	}{
		{"cutthroat weakens", "cutthroat", gmTier, false, false, config.Technique("cutthroat").Strike.WeakenPct, true},
		{"feint reopens", "feint", gmTier, true, false, 0, true},
		{"feint keeps a blade's hold", "feint", gmTier, false, true, 0, false},
		{"ambush spends nothing", "ambush", gmTier, false, false, 0, true},
		{"below grandmaster", "cutthroat", gmTier - 1, true, false, 0, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			g, c, m := assassinFight(t, false, "magic_dagger", 9)
			setSkill(c, character.SkillCrosscut, tc.tier)
			second := fightFoeAt(t, g, 9, 10)
			if tc.spent {
				c.RareClass.SpentOpenings = map[string]bool{second.ID: true}
			}
			if tc.held {
				c.RareClass.ReserveOpening(second.ID, 42)
			}
			a := heroBlow(g, c, lookupWeaponConfigByKey("magic_dagger"), 100, 0, false)
			a.Strike = &strikeRider{hero: c, def: config.Technique(tc.key), target: m, tier: c.TechniqueTier()}
			g.combat.settlePartyHit(m, a.WeaponDef, c, c.Name, a, nil, nil)
			if lost, want := second.MaxHitPoints-second.HitPoints, 100*k.DamagePct.At(tc.tier)/100; lost != want {
				t.Fatalf("the second foe lost %d HP, want %d (no strike share)", lost, want)
			}
			if second.WeakenPct != tc.wantWeaken {
				t.Fatalf("second foe weakened %d%%, want %d%%", second.WeakenPct, tc.wantWeaken)
			}
			if got := c.RareClass.OpenTo(second.ID); got != tc.wantOpen {
				t.Fatalf("second foe open = %v, want %v", got, tc.wantOpen)
			}
		})
	}
}

// Read the Signs: while a hero with the skill can act and studies the foe,
// the foe's actions on the party lose normal damage; with a prediction on it
// only the stronger cut holds, and the prediction is still spent.
func TestReadTheSignsCutsTheStudiedFoe(t *testing.T) {
	signs := config.Skills().ReadTheSigns.DamageCutPct
	cases := []struct {
		name       string
		tier       int
		prediction int
		other      bool // the action is another foe's
		setup      func(c *character.MMCharacter)
		want       int
	}{
		{"novice", 0, 0, false, nil, signs.At(0)},
		{"grandmaster", gmTier, 0, false, nil, signs.At(gmTier)},
		{"a stronger prediction", 0, signs.At(0) + 10, false, nil, signs.At(0) + 10},
		{"a weaker prediction", gmTier, signs.At(gmTier) - 4, false, nil, signs.At(gmTier)},
		{"another foe", gmTier, 0, true, nil, 0},
		{"the hero cannot act", gmTier, 0, false, func(c *character.MMCharacter) { c.ApplyCharStun(120, 2) }, 0},
		{"no study", gmTier, 0, false, func(c *character.MMCharacter) { c.RareClass.Studies = nil }, 0},
		{"no skill", -1, 0, false, nil, 0},
	}
	full := damagecalc.Parts{Normal: 200, True: 10}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			g, c, m := sageFight(t, false, 10)
			other := fightFoeAt(t, g, 10, 12)
			tps := g.config.GetTPS()
			setSkill(c, character.SkillReadTheSigns, tc.tier)
			c.RareClass.Studies.Set(m.ID, 10, 30, tps)
			if tc.prediction > 0 {
				c.RareClass.Prediction.Set(m.ID, tc.prediction, 30, tps)
			}
			if tc.setup != nil {
				tc.setup(c)
			}
			actor := m
			if tc.other {
				actor = other
			}
			var got damagecalc.Parts
			g.combat.monsterActionScope(actor, nil, func() bool {
				got = actor.OutgoingDamage(full)
				g.combat.recordMonsterPartyAttack(actor)
				return true
			})
			if want := (damagecalc.Parts{Normal: 200 * (100 - tc.want) / 100, True: 10}); got != want {
				t.Fatalf("damage %+v, want %+v", got, want)
			}
			if tc.prediction > 0 && c.RareClass.Prediction.On(m.ID) {
				t.Fatal("the prediction was not spent")
			}
			warned := countCombatLog(g, uitext.Text("combat.predict_warning", c.Name))
			if warned != map[bool]int{false: 0, true: 1}[tc.prediction > 0] {
				t.Fatalf("%d warnings, prediction %d", warned, tc.prediction)
			}
		})
	}
}

// Read the Signs cuts the studied foe's damage wherever the party takes it
// from an action: a telegraph released on the party, in both modes, and a
// brood-fire trap, which keeps the cut of its sowing however the study
// stands when it erupts. The same telegraph on a monster keeps its damage.
// Under a Prediction the release takes the stronger cut and spends it; a
// release that misses the party keeps the prediction, and its field on the
// party's tiles keeps only Read the Signs.
func TestReadTheSignsCutsTelegraphsAndTraps(t *testing.T) {
	cut := config.Skills().ReadTheSigns.DamageCutPct.At(0)
	const predicted = 40
	for _, tb := range []bool{false, true} {
		telegraphs := []struct {
			name               string
			onMonster, study   bool
			predict, stepOut   bool
			wantCut, wantField int // the party's cut on the release (-1: no hit), the field's
		}{
			{"on the party, studied", false, true, false, false, cut, cut},
			{"on the party, unstudied", false, false, false, false, 0, 0},
			{"on a monster, studied", true, true, false, false, 0, 0},
			{"on the party, studied and predicted", false, true, true, false, predicted, predicted},
			{"predicted, the party stepped out", false, true, true, true, -1, cut},
		}
		for _, tc := range telegraphs {
			t.Run(fmt.Sprintf("TB%v/telegraph %s", tb, tc.name), func(t *testing.T) {
				g, gl, m := telegraphContractGame(t, tb)
				contractTelegraphDefinition(t, m)
				m.TrueDamage = 20
				monsterTelegraph(m).SustainPercent = 0
				hero := g.party.Members[0]
				setSkill(hero, character.SkillReadTheSigns, 0)
				var foe *monsterPkg.Monster3D
				if tc.onMonster {
					placePlayerAtTile(g, 2, 2, 64)
					foe = spawnSpecialsMonster(g, "goblin", 6, 6)
					foe.Bound, foe.BoundClock = true, framesClock(100000)
					foe.HitPoints, foe.MaxHitPoints = 10000, 10000
					foe.Speed, foe.AttackCDFrames = 0, 100000
					foe.Resistances, foe.ArmorClass = nil, 0
				}
				contractMonsterFrame(g, gl)
				if !m.Telegraph.Warning.Active() {
					t.Fatal("fixture: no telegraph")
				}
				if tc.study {
					hero.RareClass.Studies.Set(m.ID, 10, 30, g.config.GetTPS())
				}
				if tc.predict {
					hero.RareClass.Prediction = character.FoeMark{Target: m.ID, Value: predicted}
					hero.RareClass.Prediction.Clock.Arm(60, g.config.GetTPS())
				}
				if tc.stepOut {
					placePlayerAtTile(g, 6, 12, 64)
					if px, py := g.GetPlayerTilePosition(); slices.Contains(m.Telegraph.Tiles, [2]int{px, py}) {
						t.Fatal("fixture: the party is still under the telegraph")
					}
				}
				m.Telegraph.Warning = lastTickClock()
				m.AttackCDFrames = 100000
				contractMonsterFrame(g, gl)
				lost := 10000 - hero.HitPoints
				if tc.onMonster {
					lost = 10000 - foe.HitPoints
				}
				want := 100*(100-max(tc.wantCut, 0))/100 + m.TrueDamage
				if tc.wantCut < 0 {
					want = 0
				}
				if lost != want {
					t.Fatalf("lost %d, want %d", lost, want)
				}
				if m.Telegraph.Cut != tc.wantField {
					t.Fatalf("field cut %d, want %d", m.Telegraph.Cut, tc.wantField)
				}
				if kept := hero.RareClass.Prediction.On(m.ID); tc.predict && kept != tc.stepOut {
					t.Fatalf("prediction kept = %v, want %v", kept, tc.stepOut)
				}
			})
		}
		traps := []struct {
			name         string
			sown, erupts bool // studied at the sowing, at the eruption
			wantCut      bool
		}{
			{"sown studied, erupts unstudied", true, false, true},
			{"sown unstudied, erupts studied", false, true, false},
		}
		for _, tc := range traps {
			t.Run(fmt.Sprintf("TB%v/trap %s", tb, tc.name), func(t *testing.T) {
				g, _, m := telegraphContractGame(t, tb)
				m.Abilities.TrapVolley = monsterPkg.TrapVolleyAbility{Count: 4, RadiusTiles: 2, DamagePercent: 100}
				m.IsEngagingPlayer = true
				hero := g.party.Members[0]
				setSkill(hero, character.SkillReadTheSigns, 0)
				study := func(on bool) {
					hero.RareClass.Studies = nil
					if on {
						hero.RareClass.Studies.Set(m.ID, 10, 30, g.config.GetTPS())
					}
				}
				study(tc.sown)
				g.combat.tryBossTrapVolley(m)
				if len(g.bossFireTraps) == 0 {
					t.Fatal("fixture: no trap sown")
				}
				study(tc.erupts)
				trap := g.bossFireTraps[0]
				placePlayerAtTile(g, trap.TX, trap.TY, 64)
				g.checkBossFireTraps()
				want := 100
				if tc.wantCut {
					want = 100 * (100 - cut) / 100
				}
				if lost := 10000 - hero.HitPoints; lost != want {
					t.Fatalf("the trap took %d, want %d", lost, want)
				}
			})
		}
	}
}

// Forewarning: at Grandmaster Read the Signs the studied foe's riders land on
// a hero at the configured share of their chance, on a direct hit only - a
// swing or a shot at her, never a hazard or a hit of a party-wide blow. On a
// monster and below Grandmaster they keep their chance.
func TestForewarningLowersRiderChances(t *testing.T) {
	const trials, chance = 2000, 0.6 // a fractional chance: a share, not a cap
	share := float64(config.Skills().ReadTheSigns.GrandmasterRiderChancePct) / 100
	cases := []struct {
		name      string
		tier      int
		hit       monsterCharacterHit
		partyWide bool
		onMonster bool
		p         float64 // the chance each hit poisons
	}{
		{"a swing, grandmaster", gmTier, monsterCharacterHit{Melee: true}, false, false, chance * share},
		{"a shot, grandmaster", gmTier, monsterCharacterHit{Projectile: true}, false, false, chance * share},
		{"a hazard, grandmaster", gmTier, monsterCharacterHit{Hazard: true}, false, false, chance},
		{"a party-wide blow, grandmaster", gmTier, monsterCharacterHit{Melee: true}, true, false, chance},
		{"a swing, below grandmaster", gmTier - 1, monsterCharacterHit{Melee: true}, false, false, chance},
		{"on a monster, grandmaster", gmTier, monsterCharacterHit{}, false, true, chance},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			g, c, m := sageFight(t, false, 10)
			noPartyDodge(t, g.combat)
			setSkill(c, character.SkillReadTheSigns, tc.tier)
			c.RareClass.Studies.Set(m.ID, 10, 30, g.config.GetTPS())
			m.Abilities.Poison.Chance, m.Abilities.Poison.DurationSeconds = chance, 3
			hero, victim := g.party.Members[1], fightFoeAt(t, g, 10, 12)
			hit := tc.hit
			hit.Parts, hit.DamageType = damagecalc.Parts{Normal: 5}, "physical"
			poisoned := 0
			for i := 0; i < trials; i++ {
				if tc.onMonster {
					victim.PoisonedFramesRemaining = 0
					g.combat.applyMonsterHitRiders(m, "", monsterHitTarget{cs: g.combat, attacker: m, target: victim}, true)
					if victim.PoisonedFramesRemaining > 0 {
						poisoned++
					}
					continue
				}
				hero.HitPoints, hero.MaxHitPoints = 100000, 100000
				hero.PoisonFramesRemaining = 0
				hero.RemoveCondition(character.ConditionPoisoned)
				func() {
					if tc.partyWide {
						defer g.combat.partyDamageEvent()()
					}
					g.combat.monsterHitCharacter(m, hero, m.Name, hit)
				}()
				if hero.PoisonFramesRemaining > 0 {
					poisoned++
				}
			}
			mean := float64(trials) * tc.p
			spread := 5 * math.Sqrt(mean*(1-tc.p))
			if got := float64(poisoned); got < mean-spread || got > mean+spread {
				t.Fatalf("poisoned %d of %d, want %.0f +- %.0f", poisoned, trials, mean, spread)
			}
		})
	}
}

// Bestiary: effective Intellect rises by the tier's value per two known
// pages (starters count), the total rounded down once; a recorded page raises
// max SP without refilling it. Oracle: the shipped rates 2/3/4/5 per two
// pages on the two starters plus 0, 1 or 3 recorded pages.
func TestBestiaryIntellectFromPages(t *testing.T) {
	known := func(c *character.MMCharacter) int {
		n := 0
		for _, d := range config.BookTechniques(c.Class.Key()) {
			if d.IsPage() && c.KnowsPage(d) {
				n++
			}
		}
		return n
	}
	recorded := [][]string{nil, {"fireburst"}, {"fireburst", "lightning_bolt", "slowing_wave"}}
	pageCounts := [3]int{2, 3, 5}
	want := map[int][3]int{ // tier -> Intellect at 2, 3 and 5 pages
		-1: {0, 0, 0},
		0:  {2, 3, 5},
		1:  {3, 4, 7}, // 4.5 and 7.5 round down; per page it would be 3 and 5
		2:  {4, 6, 10},
		3:  {5, 7, 12},
	}
	for tier := -1; tier <= gmTier; tier++ {
		for i, extra := range recorded {
			_, c := rareClassGame(t, character.ClassSage, false)
			for _, key := range extra {
				c.RecordPage(config.Technique(key))
			}
			if known(c) != pageCounts[i] {
				t.Fatalf("fixture: %d pages known, want %d", known(c), pageCounts[i])
			}
			setSkill(c, character.SkillBestiary, -1)
			base := c.GetEffectiveIntellect()
			setSkill(c, character.SkillBestiary, tier)
			if got := c.GetEffectiveIntellect() - base; got != want[tier][i] {
				t.Fatalf("tier %d, %d pages: Intellect %+d, want %+d", tier, pageCounts[i], got, want[tier][i])
			}
		}
	}
	g, _ := rareClassGame(t, character.ClassSage, false)
	c := character.CreateCharacter("Yael", character.ClassSage, g.config)
	setSkill(c, character.SkillBestiary, gmTier)
	c.RecalculateMaxStatsKeepingCurrent(nil)
	c.SpellPoints = 5
	maxSP := c.MaxSpellPoints
	c.RecordPage(config.Technique("fireburst"))
	c.RecordPage(config.Technique("lightning_bolt"))
	if c.MaxSpellPoints <= maxSP || c.SpellPoints != 5 {
		t.Fatalf("after two pages: max SP %d -> %d, SP %d; want a higher max and SP 5", maxSP, c.MaxSpellPoints, c.SpellPoints)
	}
}

// Field Ink: a staff attack adds the tier's share of effective Intellect
// (a buff included) as normal weapon damage, rounded down; other weapons and
// heroes without it add nothing. Oracle: the shipped 15/25/35/45% of
// Intellect 40 (30 base + a 10 buff).
func TestFieldInkAddsIntellectToStaffDamage(t *testing.T) {
	g, c := rareClassGame(t, character.ClassSage, false)
	c.Equipment = map[items.EquipSlot]items.Item{}
	setSkill(c, character.SkillBestiary, -1)
	c.Intellect, c.BuffBonuses.Intellect = 30, 10
	if got := c.GetEffectiveIntellect(); got != 40 {
		t.Fatalf("fixture: effective Intellect %d, want 40", got)
	}
	want := map[string][5]int{ // tier -1..3
		"oak_staff":    {0, 6, 10, 14, 18},
		"magic_dagger": {0, 0, 0, 0, 0},
	}
	for key, ladder := range want {
		def := lookupWeaponConfigByKey(key)
		for tier := -1; tier <= gmTier; tier++ {
			setSkill(c, character.SkillFieldInk, -1)
			plain := g.combat.weaponBreakdown(def, c).Total
			setSkill(c, character.SkillFieldInk, tier)
			b := g.combat.weaponBreakdown(def, c)
			if w := ladder[tier+1]; b.FieldInk != w || b.Total-plain != w {
				t.Fatalf("%s tier %d: Field Ink %d, total %+d; want %d", key, tier, b.FieldInk, b.Total-plain, w)
			}
		}
	}
}

// Quick Sketch: at Grandmaster Field Ink a staff hit on a surviving foe she
// does not study yet studies it for free when she can act, beside the
// studies she already holds; a study already on that foe stays as it is.
// The study can lecture (Open Lecture).
func TestQuickSketchStudiesOnAStaffHit(t *testing.T) {
	power := config.Technique("field_study").Power
	cases := []struct {
		name     string
		tier     int
		lecture  bool
		setup    func(g *MMGame, c *character.MMCharacter, m *monsterPkg.Monster3D)
		inFlight func(c *character.MMCharacter)
		want     int // the study on the foe after the hit; -1 the sketch's power
	}{
		{"grandmaster", gmTier, false, nil, nil, -1},
		{"with Open Lecture", gmTier, true, nil, nil, -1},
		{"below grandmaster", gmTier - 1, false, nil, nil, 0},
		{"another foe already studied", gmTier, false, func(g *MMGame, c *character.MMCharacter, m *monsterPkg.Monster3D) {
			c.RareClass.Studies.Set(fightFoeAt(t, g, 6, 10).ID, 10, 30, g.config.GetTPS())
		}, nil, -1},
		{"this foe already studied", gmTier, false, func(g *MMGame, c *character.MMCharacter, m *monsterPkg.Monster3D) {
			c.RareClass.Studies.Set(m.ID, 10, 30, g.config.GetTPS())
		}, nil, 10},
		{"the hit killed", gmTier, false, func(g *MMGame, c *character.MMCharacter, m *monsterPkg.Monster3D) { m.HitPoints = 1 }, nil, 0},
		{"the hero cannot act", gmTier, false, nil, func(c *character.MMCharacter) { c.ApplyCharStun(120, 2) }, 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			g, c, m := sageFight(t, false, 10)
			c.Equipment[items.SlotMainHand] = items.CreateWeaponFromYAML("oak_staff")
			setSkill(c, character.SkillFieldInk, tc.tier)
			if tc.lecture {
				setSkill(c, character.SkillFieldcraft, gmTier)
			}
			if tc.setup != nil {
				tc.setup(g, c, m)
			}
			sp, hp := c.SpellPoints, m.HitPoints
			if !g.combat.equipmentAttackAtAngle(g.camera.Angle, false) {
				t.Fatal("no staff attack")
			}
			if tc.inFlight != nil {
				tc.inFlight(c)
			}
			flyShots(t, g, &GameLoop{game: g})
			if m.HitPoints >= hp {
				t.Fatal("the staff missed")
			}
			want := tc.want
			if want < 0 {
				want = power[c.TechniqueTier()]
			}
			if mark, _ := c.RareClass.Studies.Of(m.ID); mark.Value != want {
				t.Fatalf("study on the foe %d%%, want %d%%", mark.Value, want)
			}
			if tc.want >= 0 {
				return
			}
			if !c.SpellState.Reuse.Ready(config.TechniqueID("field_study")) || c.SpellPoints != sp {
				t.Fatalf("Quick Sketch was not free: SP %d->%d, Field Study ready %v", sp, c.SpellPoints, c.SpellState.Reuse.Ready(config.TechniqueID("field_study")))
			}
			if lectured := g.party.Members[1].RareClass.Notes.Charges > 0; lectured != tc.lecture {
				t.Fatalf("lectured = %v, want %v", lectured, tc.lecture)
			}
		})
	}
}

// Open Lecture: at Grandmaster Fieldcraft every Field Study tops each other
// living hero's notes up to the lecture's charges: a hero holding more keeps
// them, one holding fewer or none gets the lecture's.
func TestOpenLectureSharesTheNotes(t *testing.T) {
	lectureCharges := config.Skills().Fieldcraft.GrandmasterLectureCharges
	for _, tier := range []int{gmTier - 1, gmTier} {
		g, c, m := sageFight(t, false, 10)
		setSkill(c, character.SkillFieldcraft, tier)
		dead := g.party.Members[3]
		dead.HitPoints = 0
		dead.Conditions = append(dead.Conditions, character.ConditionDead)
		if !pickFor(t, g, 0, "field_study", techniqueTarget{foe: m}) {
			t.Fatalf("study refused: %q", lastMessage(g))
		}
		notes := func(charges int) character.LoreNotes {
			return character.LoreNotes{Key: "marginalia", From: relicActorID(c), Charges: charges}
		}
		for i, h := range g.party.Members {
			want := notes(lectureCharges)
			if h == c || h == dead || tier < gmTier {
				want = character.LoreNotes{}
			}
			if h.RareClass.Notes != want {
				t.Fatalf("tier %d hero %d notes %+v, want %+v", tier, i, h.RareClass.Notes, want)
			}
		}
		if n := countCombatLog(g, uitext.Text("combat.open_lecture", c.Name, m.Name)); n != map[bool]int{false: 0, true: 1}[tier >= gmTier] {
			t.Fatalf("tier %d: %d lecture lines", tier, n)
		}
		if tier < gmTier {
			continue
		}
		rich, spent := g.party.Members[1], g.party.Members[2]
		c.RTCooldown = 0
		if !pickFor(t, g, 0, "marginalia", techniqueTarget{hero: rich}) {
			t.Fatalf("notes refused: %q", lastMessage(g))
		}
		more := config.Technique("marginalia").Power[c.TechniqueTier()]
		if more <= lectureCharges {
			t.Fatalf("fixture: Marginalia gives %d charges, no more than the lecture's %d", more, lectureCharges)
		}
		spent.RareClass.Notes = character.LoreNotes{}
		g.studyFoe(c, config.Technique("field_study"), c.TechniqueTier(), fightFoeAt(t, g, 10, 12))
		if rich.RareClass.Notes != notes(more) || spent.RareClass.Notes != notes(lectureCharges) {
			t.Fatalf("after a new lecture: notes %+v and %+v, want %d and %d charges", rich.RareClass.Notes, spent.RareClass.Notes, more, lectureCharges)
		}
	}
}

// Comparative Anatomy: at Grandmaster Bestiary an elemental page on the
// hero's own studied foe strikes in the least-resisted element among her
// elemental damaging pages, keeping its own if it is tied for best.
func TestComparativeAnatomyPicksTheWeakElement(t *testing.T) {
	type resist = map[monsterPkg.DamageType]int
	cases := []struct {
		name, page string
		tier       int
		resist     resist
		pages      []string // pages recorded beyond the starters
		study      bool
		want       string
	}{
		{"the least resisted", "fireburst", gmTier, resist{monsterPkg.DamageFire: 50, monsterPkg.DamageWater: 20}, []string{"fireburst", "lightning_bolt", "slowing_wave"}, true, "air"},
		{"a weakness counts", "lightning_bolt", gmTier, resist{monsterPkg.DamageWater: -20}, []string{"lightning_bolt", "slowing_wave"}, true, "water"},
		{"a tie keeps its element", "fireburst", gmTier, nil, []string{"fireburst", "lightning_bolt"}, true, "fire"},
		{"immune to its own element", "fireburst", gmTier, resist{monsterPkg.DamageFire: 100}, []string{"fireburst", "lightning_bolt"}, true, "air"},
		{"all known elements immune", "lightning_bolt", gmTier, resist{monsterPkg.DamageFire: 100, monsterPkg.DamageAir: 100}, []string{"lightning_bolt"}, true, "air"},
		{"immune with only a physical alternative", "burning_strip", gmTier, resist{monsterPkg.DamageFire: 100}, nil, true, "fire"},
		{"an unknown page is no option", "fireburst", gmTier, resist{monsterPkg.DamageFire: 50}, []string{"fireburst"}, true, "fire"},
		{"not her studied foe", "fireburst", gmTier, resist{monsterPkg.DamageFire: 50}, []string{"fireburst", "lightning_bolt"}, false, "fire"},
		{"below grandmaster", "fireburst", gmTier - 1, resist{monsterPkg.DamageFire: 50}, []string{"fireburst", "lightning_bolt"}, true, "fire"},
		{"a physical page", "pounce", gmTier, resist{monsterPkg.DamagePhysical: 50}, []string{"lightning_bolt"}, true, "physical"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			g, c, m := sageFight(t, false, 10)
			setSkill(c, character.SkillBestiary, tc.tier)
			for _, key := range tc.pages {
				c.RecordPage(config.Technique(key))
			}
			m.Resistances = tc.resist
			if tc.study {
				c.RareClass.Studies.Set(m.ID, 10, 30, g.config.GetTPS())
			}
			if got := loreSchool(c, config.Technique(tc.page), m); got != tc.want {
				t.Fatalf("school %q, want %q", got, tc.want)
			}
		})
	}
	// Through the page itself, with a resistance per element so the damage
	// names the school. Immunity blocks damage if no known element helps.
	pages := []struct {
		name   string
		tier   int
		fire   int
		resist int // the resistance the hit meets
	}{
		{"grandmaster takes the weak element", gmTier, 90, 30},
		{"below grandmaster keeps fire", gmTier - 1, 90, 90},
		{"grandmaster switches away from immunity", gmTier, 100, 30},
		{"below grandmaster immunity holds", gmTier - 1, 100, 100},
	}
	for _, tc := range pages {
		t.Run("page/"+tc.name, func(t *testing.T) {
			g, c, m := sageFight(t, false, 10)
			setSkill(c, character.SkillBestiary, tc.tier)
			c.RecordPage(config.Technique("fireburst"))
			c.RecordPage(config.Technique("lightning_bolt"))
			m.Resistances = resist{monsterPkg.DamageFire: tc.fire, monsterPkg.DamageAir: 30}
			c.RareClass.Studies.Set(m.ID, 20, 30, g.config.GetTPS())
			if !g.useTechnique(0, "fireburst", techniqueByHand, true) {
				t.Fatalf("refused: %q", lastMessage(g))
			}
			want := studied(loreHit(c, "fireburst"), 20) * (100 - tc.resist) / 100
			if lost := m.MaxHitPoints - m.HitPoints; lost != want {
				t.Fatalf("lost %d, want %d (resistance %d%%)", lost, want, tc.resist)
			}
		})
	}
}

// The first foe in spawn order would choose air. The closest one picks
// water for the entire strip, even for unstudied and water-immune foes.
func TestComparativeAnatomyMixedStrip(t *testing.T) {
	g, c, far := sageFight(t, true, 12)
	setSkill(c, character.SkillBestiary, gmTier)
	c.RecordPage(config.Technique("lightning_bolt"))
	c.RecordPage(config.Technique("slowing_wave"))
	outside := fightFoeAt(t, g, 8, 9)
	near, immune, unmarked := fightFoe(t, g, 9), fightFoe(t, g, 10), fightFoe(t, g, 11)
	near.X += .25 * g.config.GetTileSize() // The nearest monster is outside the strip.
	for _, foe := range []*monsterPkg.Monster3D{near, far, immune} {
		c.RareClass.Studies.Set(foe.ID, 20, 30, g.config.GetTPS())
	}
	near.Resistances = map[monsterPkg.DamageType]int{monsterPkg.DamageFire: 100, monsterPkg.DamageAir: 75}
	far.Resistances = map[monsterPkg.DamageType]int{monsterPkg.DamageFire: 100, monsterPkg.DamageAir: 25, monsterPkg.DamageWater: 75}
	unmarked.Resistances = near.Resistances
	immune.Resistances = map[monsterPkg.DamageType]int{monsterPkg.DamageWater: 100}
	if !g.useTechnique(0, "burning_strip", techniqueByHand, true) {
		t.Fatalf("refused: %q", lastMessage(g))
	}
	base := loreHit(c, "burning_strip")
	full := studied(base, 20)
	if len(g.spellHitEffects) != 4 {
		t.Fatalf("got %d impacts, want four", len(g.spellHitEffects))
	}
	for _, hit := range g.spellHitEffects {
		if hit.BurstColor != ElementColors["water"] {
			t.Errorf("impact color %v, want water", hit.BurstColor)
		}
	}
	for _, tc := range []struct {
		foe  *monsterPkg.Monster3D
		want int
	}{{near, full}, {far, full / 4}, {unmarked, base}, {immune, 0}, {outside, 0}} {
		if lost := tc.foe.MaxHitPoints - tc.foe.HitPoints; lost != tc.want {
			t.Errorf("target at X=%g lost %d HP, want %d", tc.foe.X, lost, tc.want)
		}
	}
}

func TestComparativeAnatomyCastColorAndDamage(t *testing.T) {
	for _, tc := range []struct {
		key, school string
		study       bool
	}{
		{"burning_strip", "water", true},
		{"fireburst", "water", true},
		{"lightning_bolt", "water", true},
		{"slowing_wave", "air", true},
		{"fireburst", "fire", false},
		{"pounce", "physical", true},
	} {
		t.Run(tc.key+"/"+tc.school, func(t *testing.T) {
			g, c, near := sageFight(t, false, 9)
			setSkill(c, character.SkillBestiary, gmTier)
			for _, key := range []string{"fireburst", "lightning_bolt", "slowing_wave"} {
				c.RecordPage(config.Technique(key))
			}
			d := config.Technique(tc.key)
			near.Resistances = map[monsterPkg.DamageType]int{monsterPkg.DamageFire: 100, monsterPkg.DamageAir: 75}
			if tc.key == "fireburst" && tc.study {
				// Losing the primary and its mark cannot change later hits.
				near.MaxHitPoints, near.HitPoints = 1, 1
			}
			if tc.key == "slowing_wave" {
				near.Resistances[monsterPkg.DamageWater] = 100
			}
			if tc.study {
				c.RareClass.Studies.Set(near.ID, 20, 30, g.config.GetTPS())
			}
			far := fightFoe(t, g, 10)
			far.Resistances = map[monsterPkg.DamageType]int{monsterPkg.DamageFire: 100, monsterPkg.DamageAir: 25, monsterPkg.DamageWater: 50}
			c.RareClass.Studies.Set(far.ID, 20, 30, g.config.GetTPS())
			if !g.useTechnique(0, tc.key, techniqueByHand, true) {
				t.Fatalf("refused: %q", lastMessage(g))
			}
			if len(g.spellWorldVisuals) != 1 {
				t.Fatalf("got %d cast visuals, want one", len(g.spellWorldVisuals))
			}
			v := g.spellWorldVisuals[0]
			if v.kind != d.Visual {
				t.Fatalf("got visual %s, want %s", v.kind, d.Visual)
			}
			// Native school: no tint. Switched school: the RGB channels of that school's colour.
			got := [3]int{v.tint >> 16 & 255, v.tint >> 8 & 255, v.tint & 255}
			if switched := tc.school != d.Damage.School; switched && (v.tint == 0 || got != ElementColors[tc.school]) || !switched && v.tint != 0 {
				t.Fatalf("got tint %06x, want the %s colour %v (none when native)", v.tint, tc.school, ElementColors[tc.school])
			}
			for _, m := range []*monsterPkg.Monster3D{near, far} {
				base := loreHit(c, tc.key)
				if m == far || tc.study {
					base = studied(base, 20)
				}
				if m == far && d.Kind == config.TechniqueSingleHit {
					base = 0
				}
				want := min(m.MaxHitPoints, base*(100-m.Resistances[convertToMonsterDamageType(tc.school)])/100)
				if lost := m.MaxHitPoints - m.HitPoints; lost != want {
					t.Errorf("target at X=%g lost %d HP, want %d (%s)", m.X, lost, want, tc.school)
				}
			}
		})
	}
}
