package game

import (
	"math"
	"slices"

	uitext "ugataima/assets/text"
	"ugataima/internal/character"
	"ugataima/internal/config"
	damagecalc "ugataima/internal/damage"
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
	switch d.Kind {
	case config.TechniqueStudy, config.TechniquePredict, config.TechniqueWard, config.TechniqueNotes:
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
		grantNotes(c, t.hero, d.Key, config.TierValue(d.Power, tier))
		g.AddCombatMessage(uitext.Text("combat.notes", c.Name, t.hero.Name))
	case config.TechniqueWard:
		g.startTechniqueWard(d, t.hero)
		t.hero.RareClass.Ward = character.WardPool{Key: d.Key, Absorb: loreAmount(c, d, tier)}
		t.hero.RareClass.Ward.Clock.Arm(config.TierValue(d.Duration, tier), tps)
		g.AddCombatMessage(uitext.Text("combat.ward", t.hero.Name, d.Name, t.hero.RareClass.Ward.Absorb))
	default:
		victims := g.techniqueVictims(idx, d)
		g.startLoreVisual(d, victims)
		g.combat.landLoreHits(c, d, tier, victims)
	}
}

// studyFoe: c studies foe m. The mark replaces c's last study, and the
// notes c shared move with it; at Grandmaster Fieldcraft every other living
// hero's notes are topped up to the lecture's charges (Open Lecture). m's
// page is recorded when c's book holds it.
func (g *MMGame) studyFoe(c *character.MMCharacter, d *config.TechniqueDefinition, tier int, m *monsterPkg.Monster3D) {
	c.RareClass.Study.Set(m.ID, config.TierValue(d.Power, tier), config.TierValue(d.Duration, tier), g.config.GetTPS())
	if notes := c.BookTechniqueOfKind(config.TechniqueNotes); notes != nil && c.SkillTier(character.SkillFieldcraft) >= int(character.MasteryGrandMaster) {
		charges := config.Skills().Fieldcraft.GrandmasterLectureCharges
		for _, h := range g.party.Members {
			if g.notesRecipient(c, h) && h.RareClass.Notes.Charges < charges {
				grantNotes(c, h, notes.Key, charges)
			}
		}
		g.AddCombatMessage(uitext.Text("combat.open_lecture", c.Name, m.Name))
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

// quickSketch: at Grandmaster Field Ink, a hero who can act and studies no
// foe studies the survivor of her direct hit, free (her book's study at her
// rank). The hit that sketches gains nothing from it.
func (g *MMGame) quickSketch(m *monsterPkg.Monster3D, landed partyMonsterAttack) {
	tier, ok := landed.weaponSkillTier(character.SkillFieldInk)
	c := landed.Attacker
	if !ok || tier < int(character.MasteryGrandMaster) || !m.IsAlive() || !c.CanUseCombatAction() || !g.isPartyMember(c) || g.studiedFoe(c) != nil {
		return
	}
	d := ownedTechnique(c, func(d *config.TechniqueDefinition) bool { return d.Kind == config.TechniqueStudy })
	if d == nil || g.techniqueTargetRefusal(c, d, techniqueTarget{foe: m}) != "" {
		return
	}
	g.studyFoe(c, d, c.TechniqueTier(), m)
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
// packet for all (in another school on her studied foe: loreSchool), and its
// riders on each foe it hurt.
func (cs *CombatSystem) landLoreHits(c *character.MMCharacter, d *config.TechniqueDefinition, tier int, victims []*monsterPkg.Monster3D) {
	amount := loreAmount(c, d, tier)
	blowIn := func(school string) partyBlow {
		attack := cs.newPartyMonsterAttack(amount, 0, school, 0, nil, d.Name, false, false, false)
		attack.byHero(c)
		return partyBlow{attack: attack, name: d.Name, school: attack.Packet.primarySchool(), kind: damageLogHit}
	}
	blow := blowIn(d.Damage.School)
	tps := cs.game.config.GetTPS()
	for _, m := range victims {
		b := blow
		if school := loreSchool(c, d, m); school != d.Damage.School {
			b = blowIn(school)
		}
		hit, ok := cs.landPartyHit(m, b)
		if !ok || hit.Total() <= 0 || !m.IsAlive() {
			continue
		}
		if s := d.Damage.BurnSeconds; s > 0 {
			cs.afflictMonster(m, c, monsterBurn, s*tps, logToneGood, false)
		}
		slowMonster(m, config.TierValue(d.Damage.SlowPct, tier), d.Damage.SlowSeconds, tps)
	}
}

// loreSchool is the school page d of hero c strikes foe m in. At Grandmaster
// Bestiary an elemental page on her own studied foe takes the least-resisted
// element among the elemental damaging pages she knows; a tie, or a foe
// immune to the page's own element, keeps that element.
func loreSchool(c *character.MMCharacter, d *config.TechniqueDefinition, m *monsterPkg.Monster3D) string {
	school := d.Damage.School
	if !loreElemental(d) || c.SkillTier(character.SkillBestiary) < int(character.MasteryGrandMaster) || !c.RareClass.Study.On(m.ID) {
		return school
	}
	resist := func(s string) int { return m.Resistances[convertToMonsterDamageType(s)] }
	best := resist(school)
	if damagecalc.Immune(best, 0) {
		return school
	}
	for _, p := range config.BookTechniques(c.Class.Key()) {
		if loreElemental(p) && c.KnowsPage(p) {
			if r := resist(p.Damage.School); r < best {
				best, school = r, p.Damage.School
			}
		}
	}
	return school
}

// loreElemental: d is a damaging page of a school other than physical.
func loreElemental(d *config.TechniqueDefinition) bool {
	return d.IsPage() && d.Damage != nil && !isPhysicalDamageType(d.Damage.School)
}

// studyMultiplier is what a study adds to attack's normal damage on target:
// on the studying hero's own blows and pages, or on the blows of a hero
// carrying her notes while target is her study, which spend a charge once
// per action.
func (g *MMGame) studyMultiplier(attack partyMonsterAttack, target *monsterPkg.Monster3D) float64 {
	c := attack.Attacker
	if c == nil || target == nil || target.ID == "" {
		return 1
	}
	if s := c.RareClass.Study; s.On(target.ID) {
		return 1 + float64(s.Value)/100
	}
	n := &c.RareClass.Notes
	s := g.notesStudy(*n)
	if !attack.HeroBlow || !s.On(target.ID) || s.Value <= 0 || !n.SpendFor(c.ActionCount()) {
		return 1
	}
	return 1 + float64(s.Value)/100
}

// notesSage is the hero whose study notes n share, while she is in the
// party; nil otherwise.
func (g *MMGame) notesSage(n character.LoreNotes) *character.MMCharacter {
	if n.From == 0 {
		return nil
	}
	if sage := g.party.SavedHero(n.From, ""); g.isPartyMember(sage) {
		return sage
	}
	return nil
}

// notesStudy is the study notes n ride now: their hero's running study; a
// zero mark when she studies nothing or left the party.
func (g *MMGame) notesStudy(n character.LoreNotes) character.FoeMark {
	if sage := g.notesSage(n); sage != nil {
		return sage.RareClass.Study
	}
	return character.FoeMark{}
}

// notesRecipient: hero h can carry sage c's notes - a living hero of the
// party other than c.
func (g *MMGame) notesRecipient(c, h *character.MMCharacter) bool {
	return h != c && g.livingPartyHero(h)
}

// grantNotes gives hero h charges of sage c's study notes (technique key),
// replacing the notes h held.
func grantNotes(c, h *character.MMCharacter, key string, charges int) {
	h.RareClass.Notes = character.LoreNotes{Key: key, From: relicActorID(c), Charges: charges}
}

// dropLostFoeMarks ends the heroes' studies and predictions on foes no
// longer alive in this world, and notes that ran dry (once the action that
// spent the last charge is over) or whose hero left the party.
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
		if n := r.Notes; n.From != 0 && (n.Done(c.ActionCount()) || g.notesSage(n) == nil) {
			r.Notes = character.LoreNotes{}
		}
	}
}

// signsRead is Read the Signs on monster m: the strongest cut of a hero who
// can act and studies m, and whether one of them reads it at Grandmaster
// (Forewarning).
func (g *MMGame) signsRead(m *monsterPkg.Monster3D) (cut int, forewarned bool) {
	for _, c := range g.party.Members {
		if c == nil || !c.HasSkill(character.SkillReadTheSigns) || !c.CanUseCombatAction() || !c.RareClass.Study.On(m.ID) {
			continue
		}
		tier := c.SkillTier(character.SkillReadTheSigns)
		cut = max(cut, config.Skills().ReadTheSigns.DamageCutPct.At(tier))
		forewarned = forewarned || tier >= int(character.MasteryGrandMaster)
	}
	return cut, forewarned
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
