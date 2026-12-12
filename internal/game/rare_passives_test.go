package game

import (
	"strings"
	"testing"

	uitext "ugataima/assets/text"
	"ugataima/internal/character"
	"ugataima/internal/config"
	damagecalc "ugataima/internal/damage"
	"ugataima/internal/items"
	monsterPkg "ugataima/internal/monster"
	"ugataima/internal/status"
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

func weaponDef(key string) *config.WeaponDefinitionConfig {
	return lookupWeaponConfig(items.CreateWeaponFromYAML(key))
}

// Jeweler's Eye: a direct dagger hit treats the foe's armor as if the skill's
// share of what the weapon's own pierce left were gone. Oracle: the same blow
// without the skill on a foe with that much less armor.
func TestJewelersEyeIgnoresArmor(t *testing.T) {
	g, c, m := assassinFight(t, false, "magic_dagger", 9)
	dagger := weaponDef("magic_dagger")
	pierced := *dagger
	pierced.ArmorPiercePct = 20
	sword := weaponDef("iron_sword")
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
	if lost(dagger, 40, nil) == lost(dagger, 36, nil) || lost(dagger, 40, nil) == lost(dagger, 30, nil) {
		t.Fatal("fixture: armor 30/36/40 deal the same damage")
	}
	cases := []struct {
		name   string
		tier   int
		def    *config.WeaponDefinitionConfig
		edit   func(*partyMonsterAttack)
		sameAs int // armor the blow meets without the skill, plain dagger or sword
	}{
		{"novice", 0, dagger, nil, 36},
		{"grandmaster", gmTier, dagger, nil, 30},
		{"after the weapon's own pierce", gmTier, &pierced, nil, 24},
		{"splash or graze", gmTier, dagger, func(a *partyMonsterAttack) { a.PrimaryHit = false }, 40},
		{"a later leg of a shot", gmTier, dagger, func(a *partyMonsterAttack) { a.Continuation = true }, 40},
		{"not a dagger", gmTier, sword, nil, 40},
		{"no skill", -1, dagger, nil, 40},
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
			if got := lost(tc.def, 40, tc.edit); got != want {
				t.Fatalf("lost %d HP on armor 40, want %d (armor %d unskilled)", got, want, tc.sameAs)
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
				if !g.useTechnique(0, tc.key, false, true) || !m.IsAlive() {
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
			landed := g.useTechnique(0, tc.key, false, true)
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
			if countMessages(g, "off guard") != 0 {
				t.Fatal("Cutthroat with no opening rule caught the foe off guard")
			}
		})
	}
	spendText := character.StrikeOpeningText(config.StrikeOpeningSpend)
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
	before, cost := c.SpellPoints, g.techniqueSPCost(c, config.Technique("ambush"))
	if !g.useTechnique(0, "ambush", false, true) || c.SpellPoints != before-cost {
		t.Fatalf("a strike's hit paid Second Wind: SP %d->%d, cost %d", before, c.SpellPoints, cost)
	}
}

// Paid in Blood: at Grandmaster Second Wind a strike's direct kill returns
// the SP it cost, once per the refund lock it shares with Deathblow. A late
// thrown Deathblow returns the SP even when it cannot return the action.
func TestPaidInBloodRefundsKillSP(t *testing.T) {
	cases := []struct {
		name, key, weapon string
		tx, tier          int
		kill, locked      bool
		inFlight          func(g *MMGame, c *character.MMCharacter)
		refundSP          bool
		refundAction      bool
	}{
		{"ambush kill", "ambush", "magic_dagger", 9, gmTier, true, false, nil, true, false},
		{"a kill under the lock", "ambush", "magic_dagger", 9, gmTier, true, true, nil, false, false},
		{"deathblow kill", "deathblow", "magic_dagger", 9, gmTier, true, false, nil, true, true},
		{"late thrown deathblow", "deathblow", "throwing_knife", 11, gmTier, true, false, func(g *MMGame, c *character.MMCharacter) { c.ArmRecovery(5) }, true, false},
		{"thrown ambush kill", "ambush", "throwing_knife", 11, gmTier, true, false, nil, true, false},
		{"below grandmaster", "ambush", "magic_dagger", 9, gmTier - 1, true, false, nil, false, false},
		{"a survivor", "ambush", "magic_dagger", 9, gmTier, false, false, nil, false, false},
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
			if !g.useTechnique(0, tc.key, false, true) {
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
			if c.SpellPoints != want {
				t.Fatalf("SP %d, want %d (cost %d)", c.SpellPoints, want, cost)
			}
			refundLine := uitext.Text("combat.strike_sp_refund", c.Name, cost, d.Name)
			if n := countMessages(g, refundLine); n != map[bool]int{false: 0, true: 1}[tc.refundSP] {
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
// reach of its target that the weapon reaches; ties go to spawn order.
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
		edit         func(*partyMonsterAttack)
		want         []int // HP each other foe loses
	}{
		{"novice", "magic_dagger", 0, 9, [][2]int{{9, 10}}, false, false, 0, nil, []int{100 * k.DamagePct.At(0) / 100}},
		{"grandmaster", "magic_dagger", gmTier, 9, [][2]int{{9, 10}}, false, false, 0, nil, []int{100 * k.DamagePct.At(gmTier) / 100}},
		{"a critical hit carries its regular damage", "magic_dagger", 0, 9, [][2]int{{9, 10}}, false, true, 0, nil, []int{100 * k.DamagePct.At(0) / 100}},
		{"true damage stays with the first foe", "magic_dagger", 0, 9, [][2]int{{9, 10}}, false, false, 50, nil, []int{100 * k.DamagePct.At(0) / 100}},
		{"nearest, ties by spawn order", "throwing_knife", 0, 10, [][2]int{{11, 11}, {10, 11}, {11, 10}}, false, false, 0, nil, []int{0, 100 * k.DamagePct.At(0) / 100, 0}},
		{"beyond its reach of the target", "throwing_knife", gmTier, 10, [][2]int{{10, 12}}, false, false, 0, nil, []int{0}},
		{"beyond the weapon's reach", "magic_dagger", gmTier, 9, [][2]int{{10, 10}}, false, false, 0, nil, []int{0}},
		{"the party's ally", "magic_dagger", gmTier, 9, [][2]int{{9, 10}}, true, false, 0, nil, []int{0}},
		{"splash or graze", "magic_dagger", gmTier, 9, [][2]int{{9, 10}}, false, false, 0, func(a *partyMonsterAttack) { a.PrimaryHit = false }, []int{0}},
		{"a later leg of a shot", "throwing_knife", gmTier, 10, [][2]int{{10, 11}}, false, false, 0, func(a *partyMonsterAttack) { a.Continuation = true }, []int{0}},
		{"no skill", "magic_dagger", -1, 9, [][2]int{{9, 10}}, false, false, 0, nil, []int{0}},
		{"a sword", "iron_sword", gmTier, 9, [][2]int{{9, 10}}, false, false, 0, nil, []int{0}},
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
			a := heroBlow(g, c, weaponDef(tc.weapon), normal, tc.trueDmg, tc.critical)
			if tc.edit != nil {
				tc.edit(&a)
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
			a := heroBlow(g, c, weaponDef("magic_dagger"), 100, 0, false)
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
		{"no study", gmTier, 0, false, func(c *character.MMCharacter) { c.RareClass.Study = character.FoeMark{} }, 0},
		{"no skill", -1, 0, false, nil, 0},
	}
	full := damagecalc.Parts{Normal: 200, True: 10}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			g, c, m := sageFight(t, false, 10)
			other := fightFoeAt(t, g, 10, 12)
			tps := g.config.GetTPS()
			setSkill(c, character.SkillReadTheSigns, tc.tier)
			c.RareClass.Study.Set(m.ID, 10, 30, tps)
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
			warned := countMessages(g, uitext.Text("combat.predict_warning", c.Name))
			if warned != map[bool]int{false: 0, true: 1}[tc.prediction > 0] {
				t.Fatalf("%d warnings, prediction %d", warned, tc.prediction)
			}
		})
	}
}

// Forewarning: at Grandmaster Read the Signs the studied foe's hit riders
// land on a hero at the configured share of their chance; on a monster and
// below Grandmaster they keep it.
func TestForewarningLowersRiderChances(t *testing.T) {
	const trials = 400
	share := config.Skills().ReadTheSigns.GrandmasterRiderChancePct
	cases := []struct {
		name     string
		tier     int
		onHero   bool
		min, max int
	}{
		{"grandmaster, on a hero", gmTier, true, trials*share/100 - 60, trials*share/100 + 60},
		{"below grandmaster", gmTier - 1, true, trials, trials},
		{"grandmaster, on a monster", gmTier, false, trials, trials},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			g, c, m := sageFight(t, false, 10)
			setSkill(c, character.SkillReadTheSigns, tc.tier)
			c.RareClass.Study.Set(m.ID, 10, 30, g.config.GetTPS())
			m.Abilities.Poison.Chance, m.Abilities.Poison.DurationSeconds = 1, 3
			hero, victim := g.party.Members[1], fightFoeAt(t, g, 10, 12)
			poisoned := 0
			for i := 0; i < trials; i++ {
				if tc.onHero {
					hero.PoisonFramesRemaining = 0
					hero.RemoveCondition(character.ConditionPoisoned)
					g.combat.applyMonsterHitRiders(m, "", heroHitTarget{cs: g.combat, hero: hero}, true)
					if hero.PoisonFramesRemaining > 0 {
						poisoned++
					}
					continue
				}
				victim.PoisonedFramesRemaining = 0
				g.combat.applyMonsterHitRiders(m, "", monsterHitTarget{cs: g.combat, attacker: m, target: victim}, true)
				if victim.PoisonedFramesRemaining > 0 {
					poisoned++
				}
			}
			if poisoned < tc.min || poisoned > tc.max {
				t.Fatalf("poisoned %d of %d, want %d..%d", poisoned, trials, tc.min, tc.max)
			}
		})
	}
}

// Bestiary: effective Intellect rises by the tier's value per two known
// pages (starters count), rounded down; a recorded page raises max SP
// without refilling it.
func TestBestiaryIntellectFromPages(t *testing.T) {
	per := config.Skills().Bestiary.IntellectPerTwoPages
	known := func(c *character.MMCharacter) int {
		n := 0
		for _, d := range config.BookTechniques(c.Class.Key()) {
			if d.IsPage() && c.KnowsPage(d) {
				n++
			}
		}
		return n
	}
	for tier := -1; tier <= gmTier; tier++ {
		for _, extra := range [][]string{nil, {"fireburst"}, {"fireburst", "lightning_bolt", "slowing_wave"}} {
			_, c := rareClassGame(t, character.ClassSage, false)
			for _, key := range extra {
				c.RecordPage(config.Technique(key))
			}
			setSkill(c, character.SkillBestiary, -1)
			base := c.GetEffectiveIntellect()
			setSkill(c, character.SkillBestiary, tier)
			want := 0
			if tier >= 0 {
				want = known(c) * per.At(tier) / 2
			}
			if got := c.GetEffectiveIntellect() - base; got != want {
				t.Fatalf("tier %d, %d pages: Intellect %+d, want %+d", tier, known(c), got, want)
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

// Field Ink: a staff attack adds the tier's share of effective Intellect as
// normal weapon damage; other weapons and heroes without it add nothing.
func TestFieldInkAddsIntellectToStaffDamage(t *testing.T) {
	g, c := rareClassGame(t, character.ClassSage, false)
	pct := config.Skills().FieldInk.IntellectPct
	for _, key := range []string{"oak_staff", "magic_dagger"} {
		def := weaponDef(key)
		for tier := -1; tier <= gmTier; tier++ {
			setSkill(c, character.SkillFieldInk, -1)
			plain := g.combat.weaponBreakdown(def, c).Total
			setSkill(c, character.SkillFieldInk, tier)
			want := 0
			if tier >= 0 && def.Category == "staff" {
				want = c.GetEffectiveIntellect() * pct.At(tier) / 100
			}
			b := g.combat.weaponBreakdown(def, c)
			if b.FieldInk != want || b.Total-plain != want {
				t.Fatalf("%s tier %d: Field Ink %d, total %+d; want %d", key, tier, b.FieldInk, b.Total-plain, want)
			}
		}
	}
}

// Quick Sketch: at Grandmaster Field Ink a staff hit on a surviving foe
// studies it for free when the hero studies nothing and can act - and the
// study can lecture (Open Lecture).
func TestQuickSketchStudiesOnAStaffHit(t *testing.T) {
	cases := []struct {
		name     string
		tier     int
		lecture  bool
		setup    func(g *MMGame, c *character.MMCharacter, m *monsterPkg.Monster3D)
		inFlight func(c *character.MMCharacter)
		want     bool
	}{
		{"grandmaster", gmTier, false, nil, nil, true},
		{"with Open Lecture", gmTier, true, nil, nil, true},
		{"below grandmaster", gmTier - 1, false, nil, nil, false},
		{"a study already running", gmTier, false, func(g *MMGame, c *character.MMCharacter, m *monsterPkg.Monster3D) {
			c.RareClass.Study.Set(fightFoeAt(t, g, 6, 10).ID, 10, 30, g.config.GetTPS())
		}, nil, false},
		{"the hit killed", gmTier, false, func(g *MMGame, c *character.MMCharacter, m *monsterPkg.Monster3D) { m.HitPoints = 1 }, nil, false},
		{"the hero cannot act", gmTier, false, nil, func(c *character.MMCharacter) { c.ApplyCharStun(120, 2) }, false},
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
			if got := c.RareClass.Study.On(m.ID); got != tc.want {
				t.Fatalf("studied = %v, want %v", got, tc.want)
			}
			if !tc.want {
				return
			}
			if power := config.Technique("field_study").Power[c.TechniqueTier()]; c.RareClass.Study.Value != power || c.SpellPoints != sp {
				t.Fatalf("study %d%%, SP %d->%d; want %d%% for free", c.RareClass.Study.Value, sp, c.SpellPoints, power)
			}
			if lectured := g.party.Members[1].RareClass.Notes.Target == m.ID; lectured != tc.lecture {
				t.Fatalf("lectured = %v, want %v", lectured, tc.lecture)
			}
		})
	}
}

// Open Lecture: at Grandmaster Fieldcraft Field Study gives every other living
// hero the book's notes on the foe; a new study lectures on the new foe, and
// Marginalia replaces the lecture's charges with its own.
func TestOpenLectureSharesTheNotes(t *testing.T) {
	for _, tier := range []int{gmTier - 1, gmTier} {
		g, c, m := sageFight(t, false, 10)
		setSkill(c, character.SkillFieldcraft, tier)
		dead := g.party.Members[3]
		dead.HitPoints = 0
		dead.Conditions = append(dead.Conditions, character.ConditionDead)
		if !pickFor(t, g, 0, "field_study", techniqueTarget{foe: m}) {
			t.Fatalf("study refused: %q", lastMessage(g))
		}
		lecture := func(target string) character.LoreNotes {
			if tier < gmTier {
				return character.LoreNotes{}
			}
			return character.LoreNotes{Key: "marginalia", From: relicActorID(c), Target: target, Charges: config.Skills().Fieldcraft.GrandmasterLectureCharges}
		}
		for i, h := range g.party.Members {
			want := lecture(m.ID)
			if h == c || h == dead {
				want = character.LoreNotes{}
			}
			if h.RareClass.Notes != want {
				t.Fatalf("tier %d hero %d notes %+v, want %+v", tier, i, h.RareClass.Notes, want)
			}
		}
		if n := countMessages(g, uitext.Text("combat.open_lecture", c.Name, m.Name)); n != map[bool]int{false: 0, true: 1}[tier >= gmTier] {
			t.Fatalf("tier %d: %d lecture lines", tier, n)
		}
		if tier < gmTier {
			continue
		}
		carrier := g.party.Members[1]
		c.RTCooldown = 0
		if !pickFor(t, g, 0, "marginalia", techniqueTarget{hero: carrier}) {
			t.Fatalf("notes refused: %q", lastMessage(g))
		}
		if got, want := carrier.RareClass.Notes.Charges, config.Technique("marginalia").Power[c.TechniqueTier()]; got != want {
			t.Fatalf("Marginalia left %d charges, want %d", got, want)
		}
		other := fightFoeAt(t, g, 10, 12)
		g.studyFoe(c, config.Technique("field_study"), c.TechniqueTier(), other)
		if got := carrier.RareClass.Notes; got != lecture(other.ID) {
			t.Fatalf("after a new study: notes %+v, want %+v", got, lecture(other.ID))
		}
	}
}

// Comparative Anatomy: at Grandmaster Bestiary an elemental page on the
// hero's own studied foe strikes in the least-resisted element among her
// elemental damaging pages; a tie or immunity keeps the page's own element.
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
		{"immune to its own element", "fireburst", gmTier, resist{monsterPkg.DamageFire: 100}, []string{"fireburst", "lightning_bolt"}, true, "fire"},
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
				c.RareClass.Study.Set(m.ID, 10, 30, g.config.GetTPS())
			}
			if got := loreSchool(c, config.Technique(tc.page), m); got != tc.want {
				t.Fatalf("school %q, want %q", got, tc.want)
			}
		})
	}
	// Through the page itself: a fire page on a fire-proof studied foe lands
	// in full as air.
	for _, tier := range []int{gmTier - 1, gmTier} {
		g, c, m := sageFight(t, false, 10)
		setSkill(c, character.SkillBestiary, tier)
		c.RecordPage(config.Technique("fireburst"))
		c.RecordPage(config.Technique("lightning_bolt"))
		m.Resistances = resist{monsterPkg.DamageFire: 90}
		c.RareClass.Study.Set(m.ID, 20, 30, g.config.GetTPS())
		if !g.useTechnique(0, "fireburst", false, true) {
			t.Fatalf("refused: %q", lastMessage(g))
		}
		full := studied(loreHit(c, "fireburst"), 20)
		if lost := m.MaxHitPoints - m.HitPoints; (lost == full) != (tier == gmTier) {
			t.Fatalf("tier %d: lost %d, full hit %d", tier, lost, full)
		}
	}
}
