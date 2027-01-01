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
	return config.TierValue(d.Power, tier) + max(0, c.GetEffectiveIntellect())/config.Lore().IntellectDivisor
}

// sageRefusal is why hero idx cannot use a study, prediction, notes, ward or
// damaging technique now ("" when it can). handled reports one of those kinds.
func (g *MMGame) sageRefusal(idx int, d *config.TechniqueDefinition) (reason string, handled bool) {
	if d.Damaging() {
		if len(g.techniqueVictims(idx, d)) == 0 {
			return uitext.Text("technique.refusal_no_foe"), true
		}
		return "", true
	}
	switch d.Kind {
	case config.TechniqueStudy, config.TechniquePredict, config.TechniqueWard, config.TechniqueNotes:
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
		g.AddCombatMessage(uitext.Text("combat.ward", d.Name, t.hero.Name, t.hero.RareClass.Ward.Absorb))
	default:
		// The cast is one paid action: its claim opens before the target is
		// fixed, since a guard may take the blow meant for it.
		defer g.combat.beginNoteClaim(true)()
		cast := g.prepareLoreCast(idx, d)
		g.startLoreVisual(d, cast)
		g.combat.landLoreHits(c, d, tier, cast)
	}
}

// studyFoe: c studies foe m, beside her studies of other foes (a study of m
// is renewed), and the notes c shared ride it too; at Grandmaster Fieldcraft
// every other living hero's notes are topped up to the lecture's charges
// (Open Lecture). m's page is recorded when c's book holds it.
func (g *MMGame) studyFoe(c *character.MMCharacter, d *config.TechniqueDefinition, tier int, m *monsterPkg.Monster3D) {
	c.RareClass.Studies.Set(m.ID, config.TierValue(d.Power, tier), config.TierValue(d.Duration, tier), g.config.GetTPS())
	if notes := c.BookTechniqueOfKind(config.TechniqueNotes); notes != nil && c.SkillTier(character.SkillFieldcraft) >= int(character.MasteryGrandMaster) {
		charges := config.Skills().Fieldcraft.GrandmasterLectureCharges
		shared := false
		for _, h := range g.party.Members {
			if !g.notesRecipient(c, h) {
				continue
			}
			shared = true
			if h.RareClass.Notes.Charges < charges {
				grantNotes(c, h, notes.Key, charges)
			}
		}
		if shared {
			g.AddCombatMessage(uitext.Text("combat.open_lecture", c.Name, m.Name))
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

// beforeHeroAction runs what rides the start of hero idx's own action, after
// its refusals: her automatic study (autoStudy). reserveSP is what the action
// still pays after it starts.
func (g *MMGame) beforeHeroAction(idx, reserveSP int) { g.autoStudy(idx, reserveSP) }

// autoStudy: with her study's AUTO on, hero idx studies the nearest foe in
// its reach she does not study yet - free, at its SP and reuse, and only when
// reserveSP stays payable; then the AUTO waits out its own lock. Refusals
// stay quiet.
func (g *MMGame) autoStudy(idx, reserveSP int) {
	if g.party == nil || g.world == nil || idx < 0 || idx >= len(g.party.Members) {
		return
	}
	c := g.party.Members[idx]
	d := c.BookTechniqueOfKind(config.TechniqueStudy)
	if d == nil || !autoReady(c, d) || g.techniqueCastRefusal(idx, d.Key, techniqueRider) != "" || c.SpellPoints-g.techniqueSPCost(c, d) < reserveSP {
		return
	}
	px, py := g.partyPos()
	foe := nearestMonster(px, py, g.world.Monsters, math.Inf(1), func(m *monsterPkg.Monster3D) bool {
		return !isExcludedFromPartyAutoTarget(m) && !c.RareClass.Studies.On(m.ID) && g.techniqueTargetRefusal(c, d, techniqueTarget{foe: m}) == ""
	})
	if foe == nil {
		return
	}
	previous := g.techniquePick
	g.techniquePick = techniqueTarget{foe: foe}
	defer func() { g.techniquePick = previous }()
	if g.useTechnique(idx, d.Key, techniqueRider, false) {
		g.autoFired(c, d)
	}
}

// autoOn: technique d has an on-action AUTO and c turned it on.
func autoOn(c *character.MMCharacter, d *config.TechniqueDefinition) bool {
	return d.AutoOnAction() && c.RareClass.Automatic[d.Key]
}

// autoReady: technique d's on-action AUTO is on for c and out of its lock.
func autoReady(c *character.MMCharacter, d *config.TechniqueDefinition) bool {
	return autoOn(c, d) && c.RareClass.AutoLocks.Ready(d.Key)
}

// autoFired starts the lock of d's on-action AUTO, which just fired for c.
func (g *MMGame) autoFired(c *character.MMCharacter, d *config.TechniqueDefinition) {
	if d.AutoCooldownSeconds > 0 {
		c.RareClass.AutoLocks.Arm(d.Key, d.AutoCooldownSeconds, g.config.GetTPS())
	}
}

// quickSketch: at Grandmaster Field Ink, a hero who can act studies the
// survivor of her direct hit she does not study yet, free (her book's study
// at her rank). The hit that sketches gains nothing from it.
func (g *MMGame) quickSketch(m *monsterPkg.Monster3D, landed partyMonsterAttack) {
	tier, ok := landed.weaponSkillTier(character.SkillFieldInk)
	c := landed.Attacker
	if !ok || tier < int(character.MasteryGrandMaster) || !m.IsAlive() || !c.CanUseCombatAction() || !g.isPartyMember(c) || c.RareClass.Studies.On(m.ID) {
		return
	}
	d := c.BookTechniqueOfKind(config.TechniqueStudy)
	if d == nil || !c.OwnsTechnique(d) || g.techniqueTargetRefusal(c, d, techniqueTarget{foe: m}) != "" {
		return
	}
	g.studyFoe(c, d, c.TechniqueTier(), m)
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
		g.withActor(idx, func() { m = cs.foeAhead(d.ReachTiles, advancedSpellVictim) })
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

// Pick the school once, before either the visual or the first hit. A miss
// or kill cannot change the element for the rest of the cast.
type loreCast struct {
	victims []*monsterPkg.Monster3D
	school  string
}

func (g *MMGame) prepareLoreCast(idx int, d *config.TechniqueDefinition) loreCast {
	victims := g.techniqueVictims(idx, d)
	if d.Kind == config.TechniqueSingleHit && len(victims) == 1 {
		victims[0] = g.directRecipient(victims[0], g.combat.claim, nil)
	}
	x, y := g.partyPos()
	primary := nearestMonster(x, y, victims, math.Inf(1), advancedSpellVictim)
	if primary == nil {
		return loreCast{}
	}
	return loreCast{victims: victims, school: loreSchool(g.party.Members[idx], d, primary)}
}

// All targets share a damage packet and one note charge. Each keeps its
// own resistances, study bonus and on-hit effects.
func (cs *CombatSystem) landLoreHits(c *character.MMCharacter, d *config.TechniqueDefinition, tier int, cast loreCast) {
	amount := loreAmount(c, d, tier)
	attack := cs.newPartyMonsterAttack(amount, 0, cast.school, 0, nil, d.Name, false, false, false)
	attack.byHero(c)
	attack.claim = cs.claim
	blow := partyBlow{attack: attack, name: d.Name, school: attack.Packet.primarySchool(), kind: damageLogHit}
	tps := cs.game.config.GetTPS()
	for _, m := range cast.victims {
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

// Grandmaster Bestiary compares the studied primary target's resistances
// across known elemental pages, even if the original school is immune.
// Only a strict improvement can replace the original school.
func loreSchool(c *character.MMCharacter, d *config.TechniqueDefinition, m *monsterPkg.Monster3D) string {
	school := d.Damage.School
	if !loreElemental(d) || c.SkillTier(character.SkillBestiary) < int(character.MasteryGrandMaster) || !c.RareClass.Studies.On(m.ID) {
		return school
	}
	resist := func(s string) int { return m.Resistances[convertToMonsterDamageType(s)] }
	best := resist(school)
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

// A noteClaim belongs to one action, not to the hero's current recovery.
// All its hits, even projectiles landing after another action, share the
// first paid note. Only the sage's identity is fixed; her study stays live.
type noteClaim struct {
	reprisal bool
	paidFrom uint64
	parent   *noteClaim // free follow-ups share the note, but do not spend an action
	paid     bool       // the hero spent an action on it: a hit may roll a card's breath
	breathed bool       // that roll is taken
}

func (c *noteClaim) noteOwner() *noteClaim {
	if c != nil && c.parent != nil {
		return c.parent
	}
	return c
}

// beginNoteClaim opens the claim of one action and returns what closes it. paid:
// the hero spent an action on it. A free spell triggered by a swing is part of
// that same action and shares its claim.
func (cs *CombatSystem) beginNoteClaim(paid bool) func() {
	if cs.claim != nil {
		cs.claim.paid = cs.claim.paid || paid
		return func() {}
	}
	cs.claim = &noteClaim{paid: paid}
	return func() {
		cs.claim = nil
		// A Fast turn's breath lands inside its action, before the enemies
		// answer. Elsewhere the world frame releases it (updateDragonBreath).
		if cs.game != nil && cs.game.turnBasedMode && !cs.game.classicMode() {
			cs.releaseDragonBreath()
		}
	}
}

// studyMultiplier quotes the bonus and returns the notes to debit only if
// the packet hurts, be it HP or a campaign shield that pays. The sage's own study always takes priority.
func (g *MMGame) studyMultiplier(attack partyMonsterAttack, target *monsterPkg.Monster3D) (float64, *character.LoreNotes) {
	c := attack.Attacker
	if c == nil || target == nil || target.ID == "" {
		return 1, nil
	}
	if s, ok := c.RareClass.Studies.Of(target.ID); ok {
		return 1 + float64(s.Value)/100, nil
	}
	if !attack.HeroBlow {
		return 1, nil
	}
	n := &c.RareClass.Notes
	var studies character.FoeMarks
	if owner := attack.claim.noteOwner(); owner != nil && owner.paidFrom != 0 {
		studies = g.notesStudies(owner.paidFrom)
		n = nil
	} else if n.Charges > 0 {
		studies = g.notesStudies(n.From)
	}
	study, ok := studies.Of(target.ID)
	if !ok || study.Value <= 0 {
		return 1, nil
	}
	return 1 + float64(study.Value)/100, n
}

// notesSage resolves the author of a note while she is in the party.
func (g *MMGame) notesSage(from uint64) *character.MMCharacter {
	if from == 0 {
		return nil
	}
	if sage := g.party.SavedHero(from, ""); g.isPartyMember(sage) {
		return sage
	}
	return nil
}

// notesStudies are the author's running studies; none when she left the
// party.
func (g *MMGame) notesStudies(from uint64) character.FoeMarks {
	if sage := g.notesSage(from); sage != nil {
		return sage.RareClass.Studies
	}
	return nil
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

// endNotesOf ends sage c's notes on every hero the party holds, as c leaves
// the party.
func (g *MMGame) endNotesOf(c *character.MMCharacter) {
	from := relicActorID(c)
	for h := range g.party.Heroes() {
		if h.RareClass.Notes.From == from {
			h.RareClass.Notes = character.LoreNotes{}
		}
	}
}

// dropLostFoeMarks ends the heroes' studies and predictions on foes no
// longer alive in this world, and notes that ran dry (endNotesOf ends the
// notes of a sage who leaves).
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
		r.Studies.Keep(func(m character.FoeMark) bool { return alive(m.Target) })
		if r.Prediction.Target != "" && !alive(r.Prediction.Target) {
			r.Prediction = character.FoeMark{}
		}
		if n := r.Notes; n.From != 0 && n.Charges <= 0 {
			r.Notes = character.LoreNotes{}
		}
	}
}

// signsRead is Read the Signs on monster m: the strongest cut of a hero who
// can act and studies m, and whether one of them reads it at Grandmaster
// (Forewarning).
func (g *MMGame) signsRead(m *monsterPkg.Monster3D) (cut int, forewarned bool) {
	for _, c := range g.party.Members {
		if c == nil || !c.HasSkill(character.SkillReadTheSigns) || !c.CanUseCombatAction() || !c.RareClass.Studies.On(m.ID) {
			continue
		}
		tier := c.SkillTier(character.SkillReadTheSigns)
		cut = max(cut, config.Skills().ReadTheSigns.DamageCutPct.At(tier))
		forewarned = forewarned || tier >= int(character.MasteryGrandMaster)
	}
	return cut, forewarned
}

// partyActionCut is the cut on monster m's action against the party: the
// stronger of a prediction and Read the Signs on m; predicted is the
// prediction's share.
func (g *MMGame) partyActionCut(m *monsterPkg.Monster3D) (cut, predicted int) {
	predicted = g.predictionOn(m)
	signs, _ := g.signsRead(m)
	return max(predicted, signs), predicted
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
	return slices.ContainsFunc(g.party.Members, func(c *character.MMCharacter) bool { return c != nil && c.RareClass.Studies.On(m.ID) })
}

func (g *MMGame) predictedShown(m *monsterPkg.Monster3D) bool {
	return g.predictionOn(m) > 0
}
