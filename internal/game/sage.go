package game

import (
	"math"
	"slices"

	uitext "ugataima/assets/text"
	"ugataima/internal/character"
	"ugataima/internal/config"
	monsterPkg "ugataima/internal/monster"
)

// fieldGuideRange is the party's Field Guide reach: the longest
// inspect_range_tiles of a party hero who can act, 0 for none.
func (g *MMGame) fieldGuideRange() float64 {
	best := 0.0
	for _, c := range g.party.Members {
		if c != nil && c.CanAct() {
			best = max(best, g.config.Characters.Classes[c.Class.Key()].InspectRangeTiles)
		}
	}
	return best
}

// inspectWithFieldGuide opens the report of the monster under a plain
// right-click that the party's Field Guide reaches: no action, SP or
// cooldown. Other right-clicks stay queued for their own handlers.
func (g *MMGame) inspectWithFieldGuide() {
	reach := g.fieldGuideRange()
	if reach <= 0 {
		return
	}
	var target *monsterPkg.Monster3D
	if g.consumeRightClickMatching(func(click queuedClick) bool {
		target = g.monsterAtScreen(click.x, click.y)
		return g.monsterInSight(target, reach)
	}) {
		g.openMonsterReport(target)
	}
}

// loreAmount is page d's damage or absorb for c at tier: its power plus the
// lore's share of c's effective Intellect.
func loreAmount(c *character.MMCharacter, d *config.TechniqueDefinition, tier int) int {
	v := config.TierValue(d.Power, tier)
	if l := config.Lore(); l != nil && d.IsPage() {
		v += max(0, c.GetEffectiveIntellect()) / l.IntellectDivisor
	}
	return v
}

// sageRefusal is why hero idx cannot use a study, prediction, notes, ward or
// damaging technique now ("" when it can). handled reports one of those kinds.
func (g *MMGame) sageRefusal(idx int, d *config.TechniqueDefinition) (reason string, handled bool) {
	c := g.party.Members[idx]
	switch d.Kind {
	case config.TechniqueStudy, config.TechniquePredict, config.TechniqueWard:
		return "", true
	case config.TechniqueNotes:
		if g.studiedFoe(c) == nil {
			return uitext.Text("technique.refusal_no_study"), true
		}
		return "", true
	case config.TechniqueSingleHit, config.TechniqueNova, config.TechniqueLane, config.TechniqueCone:
		if len(g.techniqueVictims(idx, d)) == 0 {
			return uitext.Text("technique.refusal_no_foe"), true
		}
		return "", true
	}
	return "", false
}

// useSageTechnique applies a study, prediction, notes, ward or damaging
// technique of hero c at tier; the caller pays for it.
func (g *MMGame) useSageTechnique(idx int, c *character.MMCharacter, d *config.TechniqueDefinition, tier int) {
	tps := g.config.GetTPS()
	t := g.techniquePick
	switch d.Kind {
	case config.TechniqueStudy:
		g.studyFoe(c, d, tier, t.foe)
	case config.TechniquePredict:
		c.RareClass.Prediction.Set(t.foe.ID, config.TierValue(d.Power, tier), config.TierValue(d.Duration, tier), tps)
		g.AddCombatMessage(uitext.Text("combat.predict", c.Name, t.foe.Name))
	case config.TechniqueNotes:
		foe := g.studiedFoe(c)
		t.hero.RareClass.Notes = character.LoreNotes{Key: d.Key, From: relicActorID(c), Target: foe.ID, Charges: config.TierValue(d.Power, tier)}
		g.AddCombatMessage(uitext.Text("combat.notes", c.Name, t.hero.Name, foe.Name))
	case config.TechniqueWard:
		t.hero.RareClass.Ward = character.WardPool{Key: d.Key, Absorb: loreAmount(c, d, tier)}
		t.hero.RareClass.Ward.Clock.Arm(config.TierValue(d.Duration, tier), tps)
		g.AddCombatMessage(uitext.Text("combat.ward", t.hero.Name, d.Name, t.hero.RareClass.Ward.Absorb))
	default:
		g.combat.landLoreHits(c, d, tier, g.techniqueVictims(idx, d))
	}
}

// studyFoe: c studies foe m. The mark replaces c's last study and closes
// the notes shared from it; m's page is recorded when c's book holds it.
func (g *MMGame) studyFoe(c *character.MMCharacter, d *config.TechniqueDefinition, tier int, m *monsterPkg.Monster3D) {
	c.RareClass.Study.Set(m.ID, config.TierValue(d.Power, tier), config.TierValue(d.Duration, tier), g.config.GetTPS())
	id := relicActorID(c)
	for _, h := range g.party.Members {
		if h != nil && h.RareClass.Notes.From == id {
			h.RareClass.Notes = character.LoreNotes{}
		}
	}
	page := config.LorePageFrom(m.Key)
	switch {
	case page == nil || !c.TechniqueInBook(page):
		g.AddCombatMessage(uitext.Text("combat.study", c.Name, m.Name))
	case c.RecordPage(page):
		g.AddCombatMessage(uitext.Text("combat.study_new_page", c.Name, m.Name, page.Name))
	default:
		g.AddCombatMessage(uitext.Text("combat.study_known_page", c.Name, m.Name, page.Name))
	}
}

// studiedFoe is the living foe of c's study in this world; nil for none.
func (g *MMGame) studiedFoe(c *character.MMCharacter) *monsterPkg.Monster3D {
	if c == nil || !c.RareClass.Study.Clock.Active() {
		return nil
	}
	if m := g.monsterByID(c.RareClass.Study.Target); m != nil && m.IsAlive() {
		return m
	}
	return nil
}

// techniqueVictims are the foes damaging technique d of hero idx reaches
// now: the foe ahead for a single hit, else every foe of its area in sight.
func (g *MMGame) techniqueVictims(idx int, d *config.TechniqueDefinition) []*monsterPkg.Monster3D {
	cs := g.combat
	if g.world == nil || d.Damage == nil {
		return nil
	}
	x, y := g.partyPos()
	var out []*monsterPkg.Monster3D
	add := func(m *monsterPkg.Monster3D) { out = append(out, m) }
	switch d.Kind {
	case config.TechniqueSingleHit:
		var m *monsterPkg.Monster3D
		g.withActor(idx, func() { m = cs.foeAhead(d.ReachTiles) })
		if m != nil {
			add(m)
		}
	case config.TechniqueNova:
		cs.forEachAreaVictim(cs.pointBlast(x, y, d.ReachTiles), advancedSpellVictim, add)
	case config.TechniqueLane:
		a := cs.partyAttackAngle()
		cs.forEachAreaVictim(cs.laneBlast(x, y, math.Cos(a), math.Sin(a), d.ReachTiles, d.Damage.WidthTiles), advancedSpellVictim, add)
	case config.TechniqueCone:
		cs.forEachAreaVictim(cs.pointBlast(x, y, d.ReachTiles), advancedSpellVictim, func(m *monsterPkg.Monster3D) {
			if cs.inPartyCone(x, y, m.X, m.Y, d.Damage.ConeDegrees) {
				add(m)
			}
		})
	}
	return out
}

// landLoreHits lands damaging technique d of hero c on its victims, one
// packet for all, and its riders on each foe it hurt.
func (cs *CombatSystem) landLoreHits(c *character.MMCharacter, d *config.TechniqueDefinition, tier int, victims []*monsterPkg.Monster3D) {
	attack := cs.newPartyMonsterAttack(loreAmount(c, d, tier), 0, d.Damage.School, 0, nil, d.Name, false, false, false)
	attack.byHero(c)
	blow := partyBlow{attack: attack, name: d.Name, school: attack.Packet.primarySchool(), kind: damageLogHit}
	tps := cs.game.config.GetTPS()
	for _, m := range victims {
		hit, ok := cs.landPartyHit(m, blow)
		if !ok || hit.Total() <= 0 || !m.IsAlive() {
			continue
		}
		if s := d.Damage.BurnSeconds; s > 0 {
			cs.afflictMonster(m, c, monsterBurn, s*tps, logToneGood, false)
		}
		slowMonster(m, config.TierValue(d.Damage.SlowPct, tier), d.Damage.SlowSeconds, tps)
	}
}

// studyMultiplier is what a study adds to attack's normal damage on target:
// on the studying hero's own blows and pages, or on the blows of a hero
// carrying notes of that study, which spend a charge once per action.
func (g *MMGame) studyMultiplier(attack partyMonsterAttack, target *monsterPkg.Monster3D) float64 {
	c := attack.Attacker
	if c == nil || target == nil || target.ID == "" {
		return 1
	}
	if s := c.RareClass.Study; s.On(target.ID) {
		return 1 + float64(s.Value)/100
	}
	n := &c.RareClass.Notes
	if !attack.HeroBlow || n.Target != target.ID {
		return 1
	}
	pct := g.notesBonus(*n)
	if pct == 0 || !n.SpendFor(c.ActionCount()) {
		return 1
	}
	return 1 + float64(pct)/100
}

// notesBonus is the bonus notes n carry while their study lasts: its hero is
// in the party and still studies the foe. 0 when the notes are void.
func (g *MMGame) notesBonus(n character.LoreNotes) int {
	sage := g.party.SavedHero(n.From, "")
	if n.Target == "" || !g.isPartyMember(sage) || !sage.RareClass.Study.On(n.Target) {
		return 0
	}
	return sage.RareClass.Study.Value
}

// dropLostFoeMarks ends the heroes' studies and predictions on foes no
// longer alive in this world, and notes whose study ended or ran dry.
func (g *MMGame) dropLostFoeMarks() {
	alive := func(id string) bool {
		m := g.monsterByID(id)
		return m != nil && m.IsAlive()
	}
	for _, c := range g.party.Members {
		if c == nil {
			continue
		}
		r := &c.RareClass
		if r.Study.Target != "" && !alive(r.Study.Target) {
			r.Study = character.FoeMark{}
		}
		if r.Prediction.Target != "" && !alive(r.Prediction.Target) {
			r.Prediction = character.FoeMark{}
		}
		if n := r.Notes; n.Target != "" && (n.Charges <= 0 || g.notesBonus(n) == 0) {
			r.Notes = character.LoreNotes{}
		}
	}
}

// predictionOn is the strongest live prediction on m, 0 for none.
func (g *MMGame) predictionOn(m *monsterPkg.Monster3D) int {
	best := 0
	for _, c := range g.party.Members {
		if c != nil && c.RareClass.Prediction.On(m.ID) {
			best = max(best, c.RareClass.Prediction.Value)
		}
	}
	return best
}

// spendPredictions: m's predicted attack on the party came; every
// prediction on it is spent and its hero calls the warning.
func (g *MMGame) spendPredictions(m *monsterPkg.Monster3D) {
	for _, c := range g.party.Members {
		if c != nil && c.RareClass.Prediction.On(m.ID) {
			c.RareClass.Prediction = character.FoeMark{}
			g.AddCombatMessage(uitext.Text("combat.predict_warning", c.Name))
		}
	}
}

// studiedShown and predictedShown: a party hero studies or predicts m (the
// head badges).
func (g *MMGame) studiedShown(m *monsterPkg.Monster3D) bool {
	return slices.ContainsFunc(g.party.Members, func(c *character.MMCharacter) bool { return c != nil && c.RareClass.Study.On(m.ID) })
}

func (g *MMGame) predictedShown(m *monsterPkg.Monster3D) bool {
	return g.predictionOn(m) > 0
}
