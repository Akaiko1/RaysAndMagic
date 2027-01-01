package game

import (
	"math"
	"slices"

	uitext "ugataima/assets/text"
	"ugataima/internal/character"
	"ugataima/internal/collision"
	"ugataima/internal/config"
	"ugataima/internal/items"
	"ugataima/internal/monster"
)

func flaskDefinition(item items.Item) (string, *config.ItemDefinitionConfig) {
	d, k, ok := config.ItemDefOf(item)
	if ok && d.Flask != nil {
		return k, d
	}
	return "", nil
}

type flaskSupply struct {
	count int
	bag   character.InventoryBag
	index int
}

// Count, availability and payment use the same acting hero's stock: personal
// bag first, then shared. Another hero's personal bag is never a fallback.
func (g *MMGame) availableFlasks(actor *character.MMCharacter, key string) flaskSupply {
	supply := flaskSupply{index: -1}
	d, ok := config.GetItemDefinition(key)
	if !ok || d.Flask == nil || !g.isPartyMember(actor) {
		return supply
	}
	consider := func(it *items.Item, bag character.InventoryBag, index int) {
		if (it.Type != items.ItemConsumable && !(d.Flask.Reusable && it.Type == items.ItemDevice)) || it.Name != d.Name {
			return
		}
		supply.count += it.Count()
		if supply.index < 0 {
			supply.bag, supply.index = bag, index
		}
	}
	visitBag := func(bag character.InventoryBag) {
		stock := bag.Items()
		for i := range stock {
			consider(&stock[i], bag, i)
		}
	}
	visitBag(g.party.Bag(actor))
	visitBag(g.party.Bag())
	return supply
}

func (g *MMGame) flaskStock(actor *character.MMCharacter, key string) int {
	return g.availableFlasks(actor, key).count
}

func (g *MMGame) flaskReady(actor *character.MMCharacter, key string) bool {
	d, ok := config.GetItemDefinition(key)
	if !ok || d.Flask == nil || actor == nil {
		return false
	}
	if _, missing := actor.FlaskSkillMissing(d.Flask); missing {
		return false
	}
	supply := g.availableFlasks(actor, key)
	return supply.index >= 0
}
func (g *MMGame) equipFlask(idx int, key string) bool {
	if idx < 0 || idx >= len(g.party.Members) {
		return false
	}
	c := g.party.Members[idx]
	d, ok := config.GetItemDefinition(key)
	if !ok || d.Flask == nil {
		return false
	}
	if skill, missing := c.FlaskSkillMissing(d.Flask); missing {
		g.AddCombatMessage(uitext.Text("item.flask_skill_required", skill))
		return false
	}
	it, ok := config.FlaskItem(key)
	if !ok {
		return false
	}
	c.Equipment[items.SlotQuickAction] = it
	g.AddCombatMessage(uitext.Text("item.flask_readied", c.Name, it.Name, g.flaskStock(c, key)))
	return true
}
func flaskDamage(c *character.MMCharacter, d *config.FlaskDefinition) int {
	return config.TierValue(d.Damage, c.SkillTier(character.FlaskMasterySkill(d))) + c.GetEffectiveIntellect()/config.Skills().BombThrowing.IntellectDivisor
}

func (g *MMGame) throwFlask(idx int, key string, announce bool) bool {
	refuse := func(message string) bool {
		if announce {
			g.AddCombatMessage(message)
		}
		return false
	}
	d, ok := config.GetItemDefinition(key)
	if !ok || d.Flask == nil {
		return false
	}
	if idx < 0 || idx >= len(g.party.Members) || !g.canSpendCombatAction(idx) || (!g.turnBasedMode && !g.combatActorAllowed(idx)) {
		return refuse(uitext.Text("item.device_cannot_act"))
	}
	c := g.party.Members[idx]
	if skill, missing := c.FlaskSkillMissing(d.Flask); missing {
		return refuse(uitext.Text("item.flask_skill_required", skill))
	}
	if g.combat.partyInsideSolidTerrain() || g.collisionSystem == nil {
		return refuse(uitext.Text("item.flask_no_room"))
	}
	supply := g.availableFlasks(c, key)
	if supply.index < 0 {
		return refuse(uitext.Text("item.flask_none", d.Name))
	}
	f := d.Flask
	tier := c.SkillTier(character.FlaskMasterySkill(f))
	tps := g.config.GetTPS()
	tile := float64(g.config.GetTileSize())
	speed := 8 * tile / float64(tps)
	launch := g.combat.partyProjectileLaunch(g.combat.partyAttackAngle(), float64(f.RangeTiles)*tile, false)
	launch.lobApex = flaskApexTiles * tile
	a, distance := launch.angle, launch.distance
	p := FlaskProjectile{
		ActorID:          relicActorID(c),
		Reusable:         f.Reusable,
		CatalysisPercent: config.TierValue(f.CatalysisPercent, tier),
		CatalysisFrames:  f.CatalysisSeconds * tps,
		Launch:           launch,
		ID:               g.GenerateProjectileID("flask"),
		Key:              key,
		PoisonFrames:     config.TierValue(f.PoisonSeconds, tier) * tps,
		BurnFrames:       config.TierValue(f.BurnSeconds, tier) * tps,
		Radius:           float64(f.RadiusTiles) * tile,
		Remaining:        distance,
		Attacker:         c,
		X:                g.camera.X,
		Y:                g.camera.Y,
		VelX:             math.Cos(a) * speed,
		VelY:             math.Sin(a) * speed,
		Damage:           flaskDamage(c, f),
		LifeTime:         int(math.Ceil(distance/speed)) + 2, // Remaining ends the throw; this only outlives it
		Active:           true,
	}
	if !f.Reusable && !supply.bag.Consume(supply.index, 1) {
		return false
	}
	g.beforeHeroAction(idx, 0)
	g.flasks = append(g.flasks, p)
	g.portraitAttack(c)
	g.playSound(soundFlaskThrow)
	g.collisionSystem.RegisterEntity(collision.NewEntity(p.ID, p.X, p.Y, 10, 10, collision.CollisionTypeProjectile, false))
	g.commitHeroAction(idx, g.combat.FlaskCooldownFrames(c, key))
	g.actionInputStagger = g.rtActionStaggerFrames()
	if announce {
		g.AddCombatMessage(uitext.Text("combat.throws", c.Name, d.Name))
	}
	return true
}

// flaskDamagePacket is a flask burst before each victim's catalysis and
// defenses, the one its card names: its own element, never converted, then
// the party's per-school buffs, with what they added by school.
func (cs *CombatSystem) flaskDamagePacket(dmg int, element string, preview *character.MMCharacter) (monsterDamagePacket, []character.DamageShare) {
	return cs.elementalBuffGain(cs.newPartyMonsterDamagePacket(dmg, 0, element, 0, false), nil, preview)
}

// detonateFlask uses the same immutable damage packet independently per victim.
// It intentionally has no spell, weapon, crit, designation or ricochet dispatcher.
func (cs *CombatSystem) detonateFlask(p *FlaskProjectile, x, y float64) {
	if p == nil || p.LifeTime <= 0 {
		return
	}
	d, ok := config.GetItemDefinition(p.Key)
	if !ok || d.Flask == nil {
		return
	}
	p.Active = false
	p.LifeTime = 0
	if cs.game.collisionSystem != nil {
		cs.game.collisionSystem.UnregisterEntity(p.ID)
	}
	attack := cs.newPartyMonsterAttack(p.Damage, 0, d.Flask.Element, 0, nil, d.Name, false, false, false)
	attack.Projectile = true // a thrown flask is a projectile: its splash meets the physical pierce rule
	attack.Packet, _ = cs.flaskDamagePacket(p.Damage, d.Flask.Element, nil)
	attack.byHero(p.Attacker)
	// One burst is one action: its victims share one note charge.
	defer cs.beginNoteClaim(true)()
	attack.claim = cs.claim
	// A flask is a consumable, not a weapon, spell or trap hit: the Dark Elf
	// binding never replaces it (skill.dark_elf_binding), and each victim's
	// packet takes its own catalysis.
	cs.forEachSplashVictim(x, y, p.Radius/float64(cs.game.config.GetTileSize()), nil, func(m *monster.Monster3D) {
		victimAttack := attack
		victimAttack.Packet = catalyzedFlaskPacket(m, p, attack.Packet)
		cs.reportIndirectHit(m, cs.applyPartyMonsterAttack(m, victimAttack).DealtDamage, d.Name, normalizeDamageTypeStr(d.Flask.Element))
		if m.IsAlive() {
			if p.CatalysisPercent > 0 && p.CatalysisFrames > 0 && p.ActorID != 0 {
				if m.Relics.Catalysis == nil {
					m.Relics.Catalysis = make(map[uint64]monster.CatalysisMark)
				}
				mark := monster.CatalysisMark{Percent: p.CatalysisPercent}
				mark.Clock.ArmFrames(p.CatalysisFrames, cs.game.config.GetTPS())
				m.Relics.Catalysis[p.ActorID] = mark
			}
			cs.afflictMonster(m, p.Attacker, monsterPoison, p.PoisonFrames, logToneGood, false)
			cs.afflictMonster(m, p.Attacker, monsterBurn, p.BurnFrames, logToneGood, false)
		}
		cs.finishIndirectKill(m)
	})
	cs.game.createFlaskImpact(p, d, x, y)
}

// smartTechniqueReady is shared by actor selection and dispatch. A picker
// or a step never starts as a side effect of a smart attack.
func (g *MMGame) smartTechniqueReady(idx int, d *config.TechniqueDefinition) bool {
	return d != nil && d.Attacks() && g.techniqueUsable(idx, d)
}

// techniqueUsable: hero idx can use technique d now - d itself, or for a
// strike the strike her AUTO takes in its place (useTechnique).
func (g *MMGame) techniqueUsable(idx int, d *config.TechniqueDefinition) bool {
	return g.techniqueRefusal(idx, d.Key) == "" || g.autoStrikeFor(idx, d) != nil
}

func (g *MMGame) useSlottedRareAction(idx int, kind rtActionKind, announce bool) (bool, bool) {
	if idx < 0 || idx >= len(g.party.Members) {
		return false, false
	}
	it := g.party.Members[idx].Equipment[items.SlotQuickAction]
	// Space heals a wounded ally before it throws or strikes: the slotted
	// action yields to SmartAttack, whose first branch is that heal.
	smartHeals := func() bool {
		if kind != rtActSmart {
			return false
		}
		_, _, _, heal := g.combat.smartHealPlan(g.party.Members[idx])
		return heal
	}
	switch it.Type {
	case items.ItemTechnique:
		d := config.Technique(it.Technique)
		if d == nil || d.FreeAction() {
			return false, false
		}
		if kind == rtActSmart {
			if !g.smartTechniqueReady(idx, d) || smartHeals() {
				return false, false
			}
			return true, g.useTechnique(idx, d.Key, techniqueByHand, false)
		}
		if kind != rtActSlotted {
			return false, false
		}
		return true, g.useTechnique(idx, it.Technique, techniqueByHand, announce)
	case items.ItemThrowable:
		if smartHeals() {
			return false, false
		}
		return true, g.throwFlask(idx, it.Flask, announce)
	}
	return false, false
}

func catalyzedFlaskPacket(victim *monster.Monster3D, shot *FlaskProjectile, packet monsterDamagePacket) monsterDamagePacket {
	if shot.Reusable || shot.ActorID == 0 || victim == nil {
		return packet
	}
	mark, ok := victim.Relics.Catalysis[shot.ActorID]
	if !ok || !mark.Clock.Active() || mark.Percent <= 0 {
		return packet
	}
	delete(victim.Relics.Catalysis, shot.ActorID)
	packet.Components = slices.Clone(packet.Components)
	for i := range packet.Components {
		packet.Components[i].Parts.Normal = packet.Components[i].Parts.Normal * (100 + mark.Percent) / 100
	}
	return packet
}
