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

const fxKnellRetreat = 2 // tiles to back away from the warning

// The lab selects the result of the roll. Actors, timings and materials still
// come from the same definitions and painters as an encounter.
func (g *MMGame) combatExhibits() []FxItem {
	var out []FxItem
	for key, d := range config.GlobalItems.Items {
		switch {
		case d.CardBreathSchool != "":
			out = append(out, FxItem{Kind: FxCard, Key: key, source: d, Label: "Dragon Breath - " + config.TitleWords(d.CardBreathSchool) + " (" + d.Name + ")"})
		case d.CardGhostFormPct > 0:
			out = append(out, FxItem{Kind: FxCard, Key: key, source: d, onHero: true, Label: "Ghost Form (" + d.Name + ")"})
		case d.BorrowedShadow != nil:
			out = append(out, FxItem{Kind: FxGear, Key: key, source: d, Label: "Borrowed Shadow (" + d.Name + ")"})
		case d.SecondToll != nil:
			out = append(out, FxItem{Kind: FxGear, Key: key, source: d, Label: "Second Toll (" + d.Name + ")"})
		}
	}
	for _, condition := range []character.Condition{character.ConditionUnconscious, character.ConditionDead, character.ConditionEradicated} {
		out = append(out, FxItem{Kind: FxStatus, Key: "hero_" + condition.StatusKey(), Label: "Hero card: " + condition.String(), onHero: true, fall: condition})
	}
	seen := make(map[cardImpact]bool)
	for key, d := range monster.MonsterConfig.Monsters {
		for _, a := range d.Abilities.PartyAttacks {
			hit := g.cardImpactFor(a.Key, a.School)
			if hit.style == "" || seen[hit] {
				continue
			}
			seen[hit] = true
			out = append(out, FxItem{Kind: FxCard, Key: "incoming_" + a.Key + "_" + a.School.String(),
				Label: "Card: " + a.Name + " (" + config.TitleWords(a.School.String()) + ")", impact: hit})
		}
		b := d.Abilities.BellActions
		if !b.Authored() {
			continue
		}
		add := func(cue int, name string) {
			out = append(out, FxItem{Kind: FxMonster, Key: key + "_" + strings.ReplaceAll(strings.ToLower(name), " ", "_"),
				Label: d.Name + " - " + name, actor: key, bell: cue})
		}
		add(bellFXWhisper, b.BoltName)
		add(bellFXKnell, d.Abilities.Telegraph.Name)
		add(bellFXDrain, b.Drain.Name)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Label < out[j].Label })
	return out
}

// The catalog groups by the source of an effect. Its stage can be the
// world or a portrait, and its cycle can last longer than a standard cast.
func (it FxItem) combatExhibit() bool {
	return it.actor != "" || it.source != nil || it.fall != character.ConditionNormal
}

func (p *FxPreview) stageCombatExhibit(hero *character.MMCharacter) {
	g, it := p.g, p.sel
	switch it.Kind {
	case FxStatus:
		hero.HitPoints = 0
		hero.AddCondition(it.fall)
	case FxCard:
		if it.onHero {
			g.cardSlots[0] = cardSlot{key: it.Key}
			hero.RareClass.GhostForm.Clock.Arm(it.source.CardGhostFormSeconds, g.tickRate())
		} else {
			g.combat.breathPending = it.source.CardBreathSchool
			g.combat.releaseDragonBreath()
		}
	case FxGear:
		d := it.source
		if d.BorrowedShadow != nil {
			x, y := g.GetPlayerTilePosition()
			g.leaveShade(d.BorrowedShadow, x+2, y)
		} else {
			p.stageTargets(fxStatusDummy(), [][2]float64{{2, 0}})
			g.startSecondToll(hero, g.world.Monsters[0], d.SecondToll)
		}
	case FxMonster:
		def, _ := monster.MonsterConfig.GetMonsterByKey(it.actor)
		distance := previewStageDistanceTiles(def)
		if it.bell == bellFXKnell {
			distance += fxKnellRetreat
		}
		p.stageTargets(it.actor, [][2]float64{{distance, 0}})
		m := g.world.Monsters[0]
		m.IsEngagingPlayer = true
		if it.bell == bellFXKnell {
			// Start on the marked tile, then back out to see the floor rings.
			g.placeParty(p.homeX+fxKnellRetreat*g.config.GetTileSize(), p.homeY)
			g.combat.beginTelegraph(m, monsterTelegraph(m))
			return
		}
		g.armMonsterAttackAnimation(m)
		g.cueBellFX(m, it.bell)
		if it.bell == bellFXWhisper {
			p.incomingBolt(spells.SpellID(m.ProjectileSpell), m.X, m.Y)
		}
	}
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
	case FxStatus:
		return true
	case FxCard:
		if !p.sel.onHero {
			return g.breath != nil
		}
		form := &g.party.Members[fxHeroIdx].RareClass.GhostForm
		form.Clock.TickFrame()
		return p.tick < g.framesForSeconds(float64(p.sel.source.CardGhostFormSeconds)+fxRespawnSeconds)
	case FxGear:
		g.tickWraithGear(false)
		if s := g.wraithGear.Shade; s.Life.Active() && p.tick == g.framesForSeconds(shadeExhibitSeconds) {
			p.incomingBolt(shadeExhibitBolt, p.stageX, p.stageY)
		}
		if v := g.shadeView; v != nil {
			return v.burst == 0 || g.frameCount-v.burst <= int64(g.framesForSeconds(shadeBurstSeconds))
		}
		return g.wraithGear.Toll.Life.Active()
	case FxMonster:
		g.UpdateMonsterHitTintTimers()
		m := g.world.Monsters[0]
		if p.sel.bell == bellFXKnell {
			if m.Telegraph.Warning.Active() {
				span := monsterTelegraph(m).WarningClock(g.tickRate()).Frames
				t := math.Max(0, math.Min(1, 2*float64(m.Telegraph.Warning.Frames)/float64(span)-.4))
				g.placeParty(p.homeX+fxKnellRetreat*g.config.GetTileSize()*t*t*(3-2*t), p.homeY)
			}
			g.tickMonsterTelegraphs(false)
			g.sharedFieldExposures(false)
			if s := g.sharedTelegraphOf(m); s != nil && (m.Telegraph.Warning.Active() || s.Field.Remaining.Active()) {
				return true
			}
		}
		return p.tick < g.framesForSeconds(bellFXSeconds[p.sel.bell]+fxRespawnSeconds) || p.attackVisualsActive()
	}
	return false
}

// Draw the HUD's layered portrait at its authored size, then enlarge the
// whole frame for inspection, including the seal that signals Ghost Form.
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
