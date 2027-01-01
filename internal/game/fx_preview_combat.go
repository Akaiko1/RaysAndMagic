package game

import (
	"math"
	"sort"
	"strings"

	"ugataima/internal/character"
	"ugataima/internal/config"
	"ugataima/internal/monster"
	"ugataima/internal/spells"
)

const fxWarningRetreat = 2 // tiles to back away from a warning

// Only moves with their own picture. The stage supplies the circumstances
// for the real attack, including a second play against a wounded party.
var picturedMoves = map[string]struct {
	contact, wave, pack, bySchool, hurtCaster, woundedHero bool
}{
	"arc":            {bySchool: true},
	"life_tap":       {hurtCaster: true},
	"rend":           {contact: true, woundedHero: true},
	"shield_breaker": {contact: true},
	"follow_through": {contact: true},
	"shockwave":      {wave: true},
	"hunting_cry":    {pack: true},
}

// The lab selects the result of the roll. Actors, timings and materials still
// come from the same definitions and painters as an encounter.
func (g *MMGame) combatExhibits() []FxItem {
	var out []FxItem
	for key, d := range config.GlobalItems.Items {
		it := FxItem{Kind: FxGear, Group: fxGroupWorn, Key: key, source: d}
		name := ""
		switch {
		case d.CardBreathSchool != "":
			it.Kind, it.Group, name = FxMonsterCard, "", "Dragon Breath - "+config.TitleWords(d.CardBreathSchool)
		case d.CardGhostFormPct > 0:
			it.Kind, it.Group, it.onHero, name = FxMonsterCard, "", true, "Ghost Form"
		case d.BorrowedShadow != nil:
			name = "Borrowed Shadow"
		case d.SecondToll != nil:
			name = "Second Toll"
		case relicPictured(d):
			it.Group, name = fxGroupRelics, humanizeKey(string(d.RelicPower.Kind))
		default:
			continue
		}
		it.Label = name + " (" + d.Name + ")"
		out = append(out, it)
	}
	for _, condition := range []character.Condition{character.ConditionUnconscious, character.ConditionDead, character.ConditionEradicated} {
		out = append(out, FxItem{Kind: FxHeroCard, Group: fxGroupStates, Key: "hero_" + condition.StatusKey(), Label: condition.String(), onHero: true, fall: condition})
	}
	if actor := fxStatusDummy(); actor != "" {
		for id := range config.Balance().Campaign.WarningVisuals {
			out = append(out, FxItem{Kind: FxTelegraph, Group: fxGroupCampaign, Key: id, Label: humanizeKey(id), actor: actor, campaign: true})
		}
	}
	seen := make(map[cardImpact]bool)
	// One actor per look. Prefer the shortest name, then the first key.
	examples := make(map[string]FxItem)
	exhibit := func(look string, it FxItem) {
		old, ok := examples[look]
		if !ok || len(it.Label) < len(old.Label) || len(it.Label) == len(old.Label) && it.actor < old.actor {
			examples[look] = it
		}
	}
	for key, d := range monster.MonsterConfig.Monsters {
		if d.PerfectDodge > 0 {
			look := "dodge_" + d.SizeClass
			if d.Flying {
				look += "_air"
			}
			exhibit(look, FxItem{Kind: FxMonster, Group: fxGroupStates, Key: key + "_dodge", Label: "Perfect Dodge (" + d.Name + ")", actor: key, dodge: true})
		}
		for _, a := range d.Abilities.PartyAttacks {
			hit := g.cardImpactFor(a.Key, a.School)
			if hit.style == "" || seen[hit] {
				continue
			}
			seen[hit] = true
			out = append(out, FxItem{Kind: FxHeroCard, Group: fxGroupHits, Key: "incoming_" + a.Key + "_" + a.School.String(),
				Label: a.Name + " (" + config.TitleWords(a.School.String()) + ")", impact: hit})
		}
		shine := ""
		switch {
		case d.ReflectionColor != "":
			shine = "elite"
		case d.GoldReflection > 0:
			shine = "gold"
		}
		if shine != "" {
			out = append(out, FxItem{Kind: FxMonster, Group: fxGroupGlow, Key: key + "_reflection", Label: d.Name + " (" + shine + ")", actor: key, reflection: true})
		}
		if a := d.Abilities.Telegraph; a != nil {
			out = append(out, FxItem{Kind: FxTelegraph, Group: fxGroupOwn, Key: key + "_telegraph", Label: a.Name + " (" + d.Name + ")", actor: key})
		}
		for move := range d.Challenge {
			needs, show := picturedMoves[move]
			if !show || needs.contact && !d.MeleesAdjacent() {
				continue
			}
			look := move
			if needs.bySchool {
				look += "_" + shotSchool(d.ProjectileSpell, d.ProjectileWeapon)
			}
			label := humanizeKey(move) + " (" + d.Name + ")"
			exhibit(look, FxItem{Kind: FxMonster, Group: fxGroupAttacks, Key: key + "_" + move, Label: label, actor: key, move: move})
		}
		b := d.Abilities.BellActions
		if !b.Authored() {
			continue
		}
		add := func(cue int, name string) {
			out = append(out, FxItem{Kind: FxMonster, Group: fxGroupAttacks, Key: key + "_" + strings.ReplaceAll(strings.ToLower(name), " ", "_"),
				Label: name + " (" + d.Name + ")", actor: key, bell: cue})
		}
		add(bellFXWhisper, b.BoltName)
		add(bellFXDrain, b.Drain.Name)
	}
	for _, it := range examples {
		out = append(out, it)
	}
	// Two species may share a name.
	sort.Slice(out, func(i, j int) bool {
		if out[i].Label != out[j].Label {
			return out[i].Label < out[j].Label
		}
		return out[i].Key < out[j].Key
	})
	return out
}

// combatExhibit: an effect with a stage of its own, the world or a portrait,
// and a cycle that can last longer than a standard cast.
func (it FxItem) combatExhibit() bool {
	return it.actor != "" || it.source != nil || it.fall != character.ConditionNormal
}

// relicPictured: the relic powers with a picture of their own. The rest show
// the shared hit bursts and the worn item's flash.
func relicPictured(d *config.ItemDefinitionConfig) bool {
	if d.RelicPower == nil {
		return false
	}
	switch d.RelicPower.Kind {
	case config.StormReturn, config.TrueSight, config.TearFlame:
		return true
	}
	return relicCrosses(d)
}

// relicCrosses: the power runs over the party strip to the hero it helped.
func relicCrosses(d *config.ItemDefinitionConfig) bool { return relicCrossingOf(d.RelicPower) >= 0 }

// relicExhibitWound is the hit the exhibit's relics answer, in HP.
const relicExhibitWound = 30

func (p *FxPreview) stageCombatExhibit(hero *character.MMCharacter) {
	g, it := p.g, p.sel
	switch it.Kind {
	case FxHeroCard:
		hero.HitPoints = 0
		hero.AddCondition(it.fall)
	case FxMonsterCard:
		if it.onHero {
			g.cardSlots[0] = cardSlot{key: it.Key}
			hero.RareClass.GhostForm.Clock.Arm(it.source.CardGhostFormSeconds, g.tickRate())
		} else {
			g.combat.breathPending = it.source.CardBreathSchool
			g.combat.releaseDragonBreath()
		}
	case FxGear:
		d := it.source
		switch {
		case d.BorrowedShadow != nil:
			x, y := g.GetPlayerTilePosition()
			g.leaveShade(d.BorrowedShadow, x+2, y)
		case relicCrosses(d):
			g.spendOnAlly(hero, g.party.Members[len(g.party.Members)-1], d)
		case relicPictured(d):
			switch d.RelicPower.Kind {
			case config.StormReturn:
				p.stageTargets(fxStatusDummy(), [][2]float64{{3, 0}})
				g.markStorm(hero, g.world.Monsters[0], d, relicExhibitWound)
			case config.TearFlame:
				// One foe burns already, the next stands clear of it.
				p.stageTargets(fxStatusDummy(), [][2]float64{{2.6, -.8}, {3, .8}})
				m := g.world.Monsters[0]
				m.ApplyBurn(g.framesForSeconds(float64(d.RelicPower.Duration)), relicActorID(hero))
				g.combat.tearFlame(hero, m, d, relicExhibitWound)
			default:
				p.stageTargets(fxStatusDummy(), [][2]float64{{3, 0}})
				g.guideShot(hero, g.world.Monsters[0], d)
			}
		default:
			p.stageTargets(fxStatusDummy(), [][2]float64{{2, 0}})
			g.startSecondToll(hero, g.world.Monsters[0], d.SecondToll)
		}
	case FxTelegraph:
		if it.campaign {
			p.stageCampaignCast()
		} else {
			p.stageWarning()
		}
	case FxMonster:
		if it.dodge {
			weapon, distance, side := "hunting_bow", 3., -1
			if it.alternate {
				weapon, distance, side = "iron_sword", 1, 1
			}
			p.stageTargets(it.actor, [][2]float64{{distance, 0}})
			if len(g.world.Monsters) > 0 {
				m := g.world.Monsters[0]
				m.PerfectDodge, m.Dodge.Side = 100, side
				defer g.combat.beginPartyTargetAim(m)()
				p.stageWeapon(hero, weapon)
			}
			return
		}
		def, _ := monster.MonsterConfig.GetMonsterByKey(it.actor)
		if it.reflection {
			p.stageReflection(def)
			return
		}
		if it.move != "" {
			p.stageMove(def)
			return
		}
		distance := previewStageDistanceTiles(def)
		p.stageTargets(it.actor, [][2]float64{{distance, 0}})
		m := g.world.Monsters[0]
		m.IsEngagingPlayer = true
		g.armMonsterAttackAnimation(m)
		g.cueBellFX(m, it.bell)
		if it.bell == bellFXWhisper {
			p.incomingBolt(spells.SpellID(m.ProjectileSpell), m.X, m.Y)
		}
	}
}

// The first actor leads the attack. Any others must be in the fight
// for the call or the warning to find them.
func (p *FxPreview) stageChallengeActors(offsets [][2]float64) *monster.Monster3D {
	p.stageTargets(p.sel.actor, offsets)
	actors := p.g.world.Monsters
	if len(actors) == 0 {
		return nil
	}
	for _, m := range actors {
		m.IsEngagingPlayer, m.Challenge.Initialized = true, true
	}
	return actors[0]
}

func (p *FxPreview) stageMove(def *monster.MonsterDefinition) {
	g, it := p.g, p.sel
	g.Difficulty = config.Impossible
	needs := picturedMoves[it.move]
	distance := 1.
	var others [][2]float64
	switch {
	case needs.wave:
		distance = min(2., float64(g.Difficulty.Tier().WaveRange))
	case needs.pack:
		distance = min(2.5, float64(config.Balance().Campaign.PackRadius))
		// Both answer from neighbours of the party, within the view.
		others = [][2]float64{{1.38, -.68}, {1.38, .68}}
	case challengeFlies(it.move, needs.contact):
		// Room to see the spell separate from the caster.
		distance = 4
		if def.ProjectileSpell != "" {
			if bolt, err := g.config.GetSpellConfig(def.ProjectileSpell); err == nil {
				distance = min(distance, bolt.RangeTiles)
			}
		} else if weapon, ok := config.GetWeaponDefinition(def.ProjectileWeapon); ok {
			distance = min(distance, weapon.Physics.RangeTiles)
		}
	}
	m := p.stageChallengeActors(append([][2]float64{{distance, 0}}, others...))
	if m == nil {
		return
	}
	if needs.hurtCaster {
		m.HitPoints /= 2
	}
	if needs.contact {
		// A dodged swing has no wound to show. Leave the sandbox heroes
		// as they were once the real contact roll is over.
		for _, h := range g.party.Members {
			luck := h.Luck
			h.Luck -= h.GetEffectiveLuck()
			defer func() { h.Luck = luck }()
			if it.alternate {
				h.HitPoints = max(1, (h.MaxHitPoints-1)/2)
			}
		}
	}
	g.armMonsterAttackAnimation(m)
	g.combat.tryChallengeMove(m, it.move, (needs.pack || needs.wave) && !g.combat.partyInStrikeReach(m, false))
}

// The shade stands for a moment, then takes a bolt.
const (
	shadeExhibitSeconds = 1.5
	shadeExhibitBolt    = "darkbolt"
)

// An incoming shot needs a real flight and hitbox for the shade to catch,
// without the attacker's damage or riders on the preview party.
func (p *FxPreview) incomingBolt(id spells.SpellID, x, y float64) {
	cs := p.g.combat
	shot, err := cs.newSpellProjectile(id, "fx_", x, y, math.Pi)
	if err == nil {
		shot.Owner = ProjectileOwnerMonster
		cs.launchSpellProjectile(shot)
	}
}

// advanceCombatExhibit keeps one complete effect on stage before replaying.
func (p *FxPreview) advanceCombatExhibit() bool {
	g := p.g
	switch p.sel.Kind {
	case FxHeroCard:
		return true
	case FxMonsterCard:
		if !p.sel.onHero {
			return g.breath != nil
		}
		form := &g.party.Members[fxHeroIdx].RareClass.GhostForm
		form.Clock.TickFrame()
		return p.tick < g.framesForSeconds(float64(p.sel.source.CardGhostFormSeconds)+fxRespawnSeconds)
	case FxGear:
		if d := p.sel.source; relicPictured(d) {
			g.tickRelicGear(false)
			g.UpdateMonsterHitTintTimers()
			shown := relicCrossingSeconds + fxRespawnSeconds
			if d.RelicPower.Kind == config.StormReturn { // the lightning comes after its delay
				shown += float64(d.RelicPower.Duration)
			}
			return p.tick < g.framesForSeconds(shown)
		}
		g.tickWraithGear(false)
		if s := g.wraithGear.Shade; s.Life.Active() && p.tick == g.framesForSeconds(shadeExhibitSeconds) {
			p.incomingBolt(shadeExhibitBolt, p.stageX, p.stageY)
		}
		if v := g.shadeView; v != nil {
			return v.burst == 0 || g.frameCount-v.burst <= int64(g.framesForSeconds(shadeBurstSeconds))
		}
		return g.wraithGear.Toll.Life.Active()
	case FxTelegraph:
		g.UpdateMonsterHitTintTimers()
		if p.sel.campaign {
			return p.advanceCampaignCast()
		}
		return p.advanceWarning()
	case FxMonster:
		if p.sel.reflection {
			return p.advanceReflection()
		}
		g.UpdateMonsterHitTintTimers()
		if p.sel.dodge {
			return p.attackVisualsActive() || p.tick < g.framesForSeconds(fxRespawnSeconds) || len(g.world.Monsters) > 0 && g.world.Monsters[0].Dodge.Frames > 0
		}
		if p.sel.move != "" {
			return len(g.crossings) > 0 || len(g.castImpacts) > 0 || p.attackVisualsActive() || p.tick < g.framesForSeconds(fxRespawnSeconds)
		}
		return p.tick < g.framesForSeconds(bellFXSeconds[p.sel.bell]+fxRespawnSeconds) || p.attackVisualsActive()
	}
	return false
}

// stageWarning starts a monster's own telegraph on the party, which stands on
// a marked tile and then backs out to see the whole pattern. A shield goes to
// a companion instead.
func (p *FxPreview) stageWarning() {
	g := p.g
	def, _ := monster.MonsterConfig.GetMonsterByKey(p.sel.actor)
	a := def.Abilities.Telegraph
	near := previewStageDistanceTiles(def)
	if a.Kind == monster.TelegraphShield {
		side := min(1, float64(a.Range)/2) // both stand within its reach
		p.stageTargets(p.sel.actor, [][2]float64{{near + 1, -side}, {near + 1, side}})
	} else {
		if a.Shape != monster.TelegraphTarget {
			near = max(near, float64(a.Range-1)) // the party can step off its far end
		}
		near = min(near, float64(a.Range))
		p.stageTargets(p.sel.actor, [][2]float64{{near + fxWarningRetreat, 0}})
		p.retreatFromWarning(1)
	}
	m := g.world.Monsters[0]
	m.IsEngagingPlayer = true
	if a.BelowHPPercent > 0 {
		m.HitPoints = m.MaxHitPoints * a.BelowHPPercent / 100
	}
	g.combat.beginTelegraph(m, monsterTelegraph(m))
}

func (p *FxPreview) advanceWarning() bool {
	g, m := p.g, p.g.world.Monsters[0]
	a, s := monsterTelegraph(m), &m.Telegraph
	span := a.WarningClock(g.tickRate()).Frames
	if s.Warning.Active() && a.Kind != monster.TelegraphShield {
		p.retreatFromWarning(float64(s.Warning.Frames) / float64(span))
	}
	g.tickMonsterTelegraphs(false)
	g.monsterFieldExposures(false)
	if s.Warning.Active() || s.Remaining.Active() {
		return true
	}
	if t := g.sharedTelegraphOf(m); t != nil && t.Field.Remaining.Active() {
		return true
	}
	return p.tick < span+g.framesForSeconds(fxRespawnSeconds) || p.attackVisualsActive()
}

func (p *FxPreview) retreatFromWarning(left float64) {
	t := spellStep(.2, .7, left)
	p.g.placeParty(p.homeX+fxWarningRetreat*p.g.config.GetTileSize()*t, p.homeY)
}

// Stage the actual announcement on a clear floor. Only a tile warning
// moves the party back. The other signs stay under the actors.
func (p *FxPreview) stageCampaignCast() {
	g, id := p.g, p.sel.Key
	g.Difficulty = config.Impossible
	offsets := [][2]float64{{3, 0}}
	if id == "crossfire" {
		// See all three cells side by side after the retreat.
		offsets[0] = [2]float64{fxWarningRetreat + 1, 2}
	} else if id == "war_cry" {
		offsets = append(offsets, [2]float64{3.6, -1.26}, [2]float64{3.6, 1.26})
	}
	m := p.stageChallengeActors(offsets)
	if m == nil {
		return
	}
	if len(g.challengeTiles(m, id)) != 0 {
		p.retreatFromWarning(1)
	}
	if id == "entangle" {
		g.combat.tryChallengeMove(m, id, true)
		return
	}
	g.combat.announceChallenge(m, id)
}

func (p *FxPreview) advanceCampaignCast() bool {
	g := p.g
	w := &g.pressure.Warning
	span := g.framesForSeconds(campaignWarningSeconds())
	if w.Caster != "" {
		left := float64(w.Field.Warning.Frames) / float64(span)
		if len(w.Field.Tiles) > 0 {
			p.retreatFromWarning(left)
		}
		if w.Move == "reprisal" {
			w.Strikes = int((1 - left) * float64(config.Balance().Campaign.Elite.ReprisalLimit+1))
		}
		if w.Move == "entangle" && w.Field.Warning.Frames == 1 {
			g.breakTether()
		}
		g.tickCampaign(false)
		if w.Caster != "" && !w.Field.Warning.Active() {
			m, cast := g.monsterByID(w.Caster), *w
			g.closeChallenge(false)
			g.armMonsterAttackAnimation(m)
			g.combat.landChallengeCast(m, cast)
		}
	}
	return p.tick < span+g.framesForSeconds(config.Balance().Campaign.ReleaseSeconds+fxRespawnSeconds)
}

// The pace of a reflection exhibit: the gleam runs with the walk, the turn and
// the strike; on gold it stands still with the body, on an elite it never does.
const (
	reflectionWalkSeconds   = 5.0
	reflectionWalkTiles     = .25 // radius of the loop
	reflectionStrikeSeconds = 2.0 // the strike and the stand after it
)

// stageReflection stages a monster whose paint shines. A species that can be
// promoted stands as two copies, the ordinary one left and the elite right.
func (p *FxPreview) stageReflection(def *monster.MonsterDefinition) {
	distance := previewStageDistanceTiles(def)
	if def.ReflectionColor == "" {
		p.stageTargets(p.sel.actor, [][2]float64{{distance, 0}})
		return
	}
	// Far enough back for both bodies to fit the view.
	size := def.GetSizeGameMultiplier()
	distance += size / 2
	side := .4*size + .1
	p.stageTargets(p.sel.actor, [][2]float64{{distance, -side}, {distance, side}})
	p.g.world.Monsters[1].Challenge.Promoted = true
}

// advanceReflection walks the copies once round a loop, which shows them from
// every side, then lets them strike, stand and fall together.
func (p *FxPreview) advanceReflection() bool {
	g := p.g
	if len(g.world.Monsters) == 0 {
		g.updateMonsterDeaths()
		return len(g.monsterCorpses) > 0
	}
	g.UpdateMonsterHitTintTimers()
	walk := g.framesForSeconds(reflectionWalkSeconds)
	switch {
	case p.tick <= walk:
		start := g.gameLoop.captureMonsterFramePositions()
		radius := reflectionWalkTiles * float64(g.config.GetTileSize())
		sin, cos := math.Sincos(2 * math.Pi * float64(p.tick) / float64(walk))
		for _, m := range g.world.Monsters {
			m.X, m.Y = m.SpawnX+radius*(1-cos), m.SpawnY+radius*sin
			g.collisionSystem.UpdateEntity(m.ID, m.X, m.Y)
		}
		g.gameLoop.faceMonstersAlongFrameMotion(start)
	case p.tick == walk+1:
		for _, m := range g.world.Monsters {
			g.armMonsterAttackAnimation(m)
		}
	case p.tick > walk+g.framesForSeconds(reflectionStrikeSeconds) && g.world.Monsters[0].AttackAnimFrames == 0:
		for _, m := range g.world.Monsters {
			g.beginMonsterDeath(m)
		}
		p.clearStage()
		return len(g.monsterCorpses) > 0
	}
	return true
}

// Draw the HUD's layered portrait at its authored size, then enlarge the
// whole frame for inspection, including the seal that signals Ghost Form.
// Gear keeps it in the corner: its item flashes there while the world shows
// the effect.
func (p *FxPreview) drawPortraitExhibit() {
	g := p.g
	ui, hero := g.gameLoop.ui, g.party.Members[fxHeroIdx]
	const pad = partyPortraitFrameMargin
	const w, h = panelPortraitW + 2*pad, panelPortraitH + 2*pad
	p.portrait = uiLayer(p.portrait, w, h)
	p.portrait.Clear()
	box := layoutRect{pad, pad, panelPortraitW, panelPortraitH}
	base := g.portraitSpriteName(hero)
	ui.drawPartyPortrait(p.portrait, fxHeroIdx, base, base, box, false, portraitFall(hero))
	ui.drawPartyPortraitFrame(p.portrait, 0, 0, box)
	if !p.sel.onHero {
		height := g.worldHeight() / 3
		drawImageScaled(p.scene, p.portrait, pad, g.worldHeight()-height-pad, height*w/h, height)
		return
	}
	if hero.RareClass.GhostForm.Ready() {
		var badges [heroSealSlots]stackBadge
		for _, b := range g.heroStackBadges(badges[:0], hero, nil) {
			if b.kind == badgeGhostForm {
				ui.drawSeal(p.portrait, &b, layoutRect{w - pad - heroSealSize, pad, heroSealSize, heroSealSize})
			}
		}
	}
	height := g.worldHeight() * 2 / 3
	width := height * w / h
	drawImageScaled(p.scene, p.portrait, (g.worldWidth()-width)/2, (g.worldHeight()-height)/2, width, height)
}
