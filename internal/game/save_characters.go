package game

import (
	"cmp"
	"maps"
	"math"
	"ugataima/internal/character"
	"ugataima/internal/config"
	"ugataima/internal/items"
	"ugataima/internal/spells"
	"ugataima/internal/status"
)

func normalizeItemFromConfig(item *items.Item) {
	if item == nil {
		return
	}
	// Weapons refresh from weapons.yaml (name/rarity/stat rebalances reach saved
	// slots), by key - or by display name for a save before keys, which stamps
	// the key. Type-gated so a non-weapon can't be force-converted into a weapon.
	if item.Type == items.ItemWeapon {
		if def, key, ok := config.WeaponDefOf(*item); ok && key != "" {
			if template, err := items.TryCreateWeaponFromYAML(key); err == nil {
				instanceID := item.InstanceID
				signature := item.Signature
				*item = template
				item.InstanceID = instanceID
				item.Signature = normalizedSignatureState(def, signature)
			}
		}
		return
	}
	if item.Type == items.ItemTechnique {
		// Older saves kept the technique key in SpellEffect.
		if fresh, ok := config.TechniqueItem(cmp.Or(item.Technique, string(item.SpellEffect))); ok {
			*item = fresh
		}
		return
	}
	if item.Type == items.ItemThrowable {
		// Older saves kept the flask key in SpellEffect.
		if fresh, ok := config.FlaskItem(cmp.Or(item.Flask, string(item.SpellEffect))); ok {
			*item = fresh
		}
		return
	}
	// Trap quick-slot items refresh from traps.yaml (name rebalances reach
	// saved slots). Older saves kept the trap key in SpellEffect.
	if item.Type == items.ItemTrap {
		if fresh, ok := config.TrapItem(cmp.Or(item.Trap, string(item.SpellEffect))); ok {
			fresh.InstanceID = item.InstanceID
			*item = fresh
		}
		return
	}
	switch item.Type {
	case items.ItemArmor, items.ItemAccessory, items.ItemConsumable, items.ItemQuest, items.ItemTrinket, items.ItemCard, items.ItemDevice:
	default:
		return
	}
	_, key, ok := config.ItemDefOf(*item)
	if !ok || key == "" {
		return
	}
	template, err := items.TryCreateItemFromYAML(key)
	if err != nil {
		return
	}
	// Adopt the def's current type, so cards saved before they became their own
	// type (was "trinket") migrate to items.ItemCard on load.
	item.Key = template.Key
	item.Type = template.Type
	item.Name = template.Name
	// The YAML definition is the single source of an item's attributes: ADOPT
	// it wholesale, so rebalanced (or removed) values reach items saved before
	// the change. Items carry no instance state in Attributes - merging only
	// missing keys left old saves frozen on their original balance forever.
	item.Attributes = make(map[string]int, len(template.Attributes))
	for k, v := range template.Attributes {
		item.Attributes[k] = v
	}
	item.ArmorCategory = template.ArmorCategory
	// Rarity, description, and set membership are definitional too (items carry
	// no per-instance override), so adopt them from YAML. This lets newly added
	// sets activate for equipment already present in an older save.
	item.Description = template.Description
	item.Rarity = template.Rarity
	item.Set = template.Set
	item.UseAction = template.UseAction
	if item.Type == items.ItemDevice {
		item.SpellEffect = template.SpellEffect
		tps := config.GetTargetTPS()
		limit := item.Attributes["use_cooldown_seconds"] * tps
		recharge := deviceClock(item)
		status.MigrateFrames(recharge, &item.LegacyDeviceCooldownFrames, tps)
		if item.LegacyDeviceCooldown > 0 && !math.IsNaN(item.LegacyDeviceCooldown) && !recharge.Active() {
			seconds := math.Min(item.LegacyDeviceCooldown, float64(item.Attributes["use_cooldown_seconds"]))
			// Legacy float accumulation drifts around an exact frame: a residue
			// under half a frame is a device already recharged.
			if seconds*float64(tps) >= 0.5 {
				*recharge = status.FromSeconds(seconds, tps)
			}
		}
		if recharge.Frames < 0 || recharge.Turns < 0 || recharge.Frames > limit {
			// A recharge never outlasts the authored one.
			*recharge = status.FromFrames(min(max(0, recharge.Frames), limit), tps)
		}
	} else {
		item.DeviceCooldown = items.RoundClock{}
	}
	item.LegacyDeviceCooldownFrames, item.LegacyDeviceCooldown = 0, 0
}

// restoreCharacterSave reconstructs one character (active or reserve) from a save.
func restoreCharacterSave(cs CharacterSave) *character.MMCharacter {
	m := &character.MMCharacter{
		Name:             cs.Name,
		AdventureXP:      maps.Clone(cs.AdventureXP),
		Inventory:        append([]items.Item(nil), cs.Inventory...),
		Class:            character.CharacterClass(cs.Class),
		Race:             cs.Race,
		Promotion:        character.Promotion(cs.Promotion),
		Level:            cs.Level,
		Experience:       cs.Experience,
		HitPoints:        cs.HitPoints,
		MaxHitPoints:     cs.MaxHitPoints,
		SpellPoints:      cs.SpellPoints,
		MaxSpellPoints:   cs.MaxSpellPoints,
		Might:            cs.Might,
		Intellect:        cs.Intellect,
		Personality:      cs.Personality,
		Endurance:        cs.Endurance,
		Accuracy:         cs.Accuracy,
		Speed:            cs.Speed,
		Luck:             cs.Luck,
		FreeStatPoints:   cs.FreeStatPoints,
		PermanentBonuses: character.StatBonusesFromMap(cs.PermanentBonuses),
		OwedLevelChoices: append([]int(nil), cs.OwedLevelChoices...),
		Skills:           make(map[character.SkillType]*character.Skill),
		MagicSchools:     make(map[character.MagicSchoolID]*character.MagicSkill),
		Equipment:        make(map[items.EquipSlot]items.Item),
	}
	for i := range m.Inventory {
		normalizeItemFromConfig(&m.Inventory[i])
	}
	if len(cs.Conditions) > 0 {
		m.Conditions = make([]character.Condition, len(cs.Conditions))
		for i, c := range cs.Conditions {
			m.Conditions[i] = character.Condition(c)
		}
	}
	for _, s := range cs.Skills {
		mastery := character.SkillMastery(s.Mastery)
		if migrated := character.MasteryForLevel(s.Level); migrated > mastery {
			mastery = migrated
		}
		m.Skills[character.SkillType(s.Type)] = &character.Skill{Mastery: mastery}
	}
	for _, me := range cs.MagicSchools {
		mk := character.MagicSchoolID(me.School)
		mastery := character.SkillMastery(me.Mastery)
		if migrated := character.MasteryForLevel(me.Level); migrated > mastery {
			mastery = migrated
		}
		ms := &character.MagicSkill{Mastery: mastery}
		if len(me.KnownSpells) > 0 {
			ms.KnownSpells = make([]spells.SpellID, len(me.KnownSpells))
			for i, s := range me.KnownSpells {
				ms.KnownSpells[i] = spells.SpellID(s)
			}
		}
		m.MagicSchools[mk] = ms
	}
	for _, eq := range cs.Equipment {
		item := eq.Item
		normalizeItemFromConfig(&item)
		m.Equipment[items.EquipSlot(eq.Slot)] = item
	}
	m.QuickSecondRow = cs.QuickSecondRow
	for _, qs := range cs.QuickSlots {
		if qs.Slot < 0 || qs.Slot >= character.QuickSlotCount {
			continue
		}
		item := qs.Item
		normalizeItemFromConfig(&item)
		m.QuickSlots[qs.Slot] = &item
		// A filled second-row cell shows its row, whatever the flag said.
		m.QuickSecondRow = m.QuickSecondRow || qs.Slot >= character.QuickSlotsPerRow
	}
	m.RareClass = cs.RareClass.Clone()
	m.SpellState = cs.SpellState.Clone()
	tps := config.GetTargetTPS()
	m.RareClass.MigrateLegacyClocks(tps)
	m.RareClass.DropOrphanPools()
	m.SpellState.MigrateLegacyClocks(tps)
	// Older saves kept the autocast budget as frames, in the spell or rare-class state.
	m.AutocastCD = restoreClock(cs.AutocastCD, max(cs.AutocastFrames, m.SpellState.LegacyAutoFrames, m.RareClass.AutoFrames))
	m.SpellState.LegacyAutoFrames, m.RareClass.AutoFrames = 0, 0
	// A lockout never outlasts its authored length, tuned since the save.
	m.SpellState.Reuse.Fit(config.PersonalReuseSeconds, tps)
	m.RareClass.AutoLocks.Fit(config.AutoCooldownSeconds, tps)
	m.RareClass.RefundLock.Fit(config.Strikes().RefundLockSeconds, tps)
	// Old saves represented one charged attack by a timer. Preserve that one
	// attack as a permanent charge; newer counts never inherit an expiry.
	if m.RareClass.FlowCharges == 0 && m.RareClass.FlowFrames > 0 {
		m.RareClass.FlowCharges = 1
	}
	m.RareClass.FlowFrames = 0
	m.AutoDrinkCD = restoreClock(cs.AutoDrinkCD, max(0, cs.AutoDrinkCooldown))
	m.DesignatedTargetID, m.Designation = cs.DesignatedTargetID, restoreClock(cs.Designation, max(0, cs.DesignationFrames))
	m.PoisonFramesRemaining = cs.PoisonFramesRemaining
	m.BurnFramesRemaining = cs.BurnFramesRemaining
	m.RestoreDoTTickTimers(cs.PoisonTickTimer, cs.BurnTickTimer)
	m.SPRegen.Restore(cs.SPRegen)
	m.HPRegen.Restore(cs.HPRegen)
	m.SPRegenFight = cs.SPRegenFight
	if cs.legacyRegen() {
		m.RestoreLegacyRegen(cs.SpellRegenTimer, cs.HPRegenTimer, 0, 0)
	}
	m.Stun = savedClock(cs.Stun, status.DualClock{Frames: cs.StunFramesRemaining, Turns: cs.StunTurnsRemaining, Rate: cs.StunRate})
	m.StunTookTurn = cs.StunTookTurn && m.IsStunned()
	m.StunDRStacks = cs.StunDRStacks
	m.StunDRMemory = savedClock(cs.StunDRMemory, status.StunDRMemory(cs.StunDRMemoryFrames, cs.StunDRMemoryTurns, config.GetTargetTPS()))
	m.ArmorMelt.Restore(cs.ArmorMelt)
	m.ActionsRemaining = cs.ActionsRemaining
	m.ActorID, m.ReactiveCombat, m.Clockwork = cs.ActorID, cs.ReactiveCombat, cs.Clockwork
	m.ScaleStacks = max(0, cs.ScaleStacks)
	// Discard charges, wards and forms from before the fall, even in older
	// saves. Eradicate and Die also clear lesser conditions and their clocks.
	switch {
	case m.HasCondition(character.ConditionEradicated):
		m.Eradicate()
	case m.HasCondition(character.ConditionDead):
		m.Die()
	case m.IsDown():
		m.HitPoints = min(0, m.HitPoints)
		m.ClearReactiveCombat()
		// Enemy hits after the fall can start a fresh Sunscarab chain.
		if cs.HitPoints <= 0 {
			m.ReactiveCombat.LastAttackerID = cs.ReactiveCombat.LastAttackerID
			m.ReactiveCombat.RepeatedHits = cs.ReactiveCombat.RepeatedHits
		}
	}
	m.TBRoundActionFloor = cs.TBRoundActionFloor
	if m.TBRoundActionFloor <= 0 && m.ActionsRemaining > 0 {
		// Legacy saves predate the credited-floor field. Recover the floor
		// from their restored equipment without refilling any action.
		m.TBRoundActionFloor = tbPersonalActionFloor(m)
	}
	m.TBSlowActionCarry = cs.TBSlowActionCarry
	m.RTCooldown = cs.RTCooldown
	m.OffHandRTCooldown = cs.OffHandRTCooldown
	m.NextTBAttackOffHand = cs.NextTBAttackOffHand
	return m
}

// buildCharacterSave serializes one hero (active, reserve or captive). A saved
// hero always carries its ActorID: the save's traps, spell fields, DoTs and
// judgment scales name their hero by it.
func buildCharacterSave(m *character.MMCharacter) CharacterSave {
	cs := CharacterSave{
		ActorID:          relicActorID(m),
		ReactiveCombat:   m.ReactiveCombat,
		ScaleStacks:      m.ScaleStacks,
		Clockwork:        m.Clockwork,
		Name:             m.Name,
		AdventureXP:      maps.Clone(m.AdventureXP),
		Inventory:        append([]items.Item(nil), m.Inventory...),
		Class:            int(m.Class),
		Race:             m.Race,
		Promotion:        int(m.Promotion),
		Level:            m.Level,
		Experience:       m.Experience,
		HitPoints:        m.HitPoints,
		MaxHitPoints:     m.MaxHitPoints,
		SpellPoints:      m.SpellPoints,
		MaxSpellPoints:   m.MaxSpellPoints,
		Might:            m.Might,
		Intellect:        m.Intellect,
		Personality:      m.Personality,
		Endurance:        m.Endurance,
		Accuracy:         m.Accuracy,
		Speed:            m.Speed,
		Luck:             m.Luck,
		FreeStatPoints:   m.FreeStatPoints,
		OwedLevelChoices: append([]int(nil), m.OwedLevelChoices...),
	}
	if m.PermanentBonuses != (character.StatBonuses{}) {
		cs.PermanentBonuses = m.PermanentBonuses.ToMap()
	}
	if len(m.Conditions) > 0 {
		cs.Conditions = make([]int, len(m.Conditions))
		for i, c := range m.Conditions {
			cs.Conditions[i] = int(c)
		}
	}
	for t, s := range m.Skills {
		cs.Skills = append(cs.Skills, SkillEntry{Type: int(t), Level: s.Level(), Mastery: int(s.Mastery)})
	}
	for school, ms := range m.MagicSchools {
		entry := MagicSchoolEntry{School: string(school), Level: ms.Level(), Mastery: int(ms.Mastery)}
		if len(ms.KnownSpells) > 0 {
			entry.KnownSpells = make([]string, len(ms.KnownSpells))
			for i, sp := range ms.KnownSpells {
				entry.KnownSpells[i] = string(sp)
			}
		}
		cs.MagicSchools = append(cs.MagicSchools, entry)
	}
	for slot, item := range m.Equipment {
		cs.Equipment = append(cs.Equipment, EquipmentEntry{Slot: int(slot), Item: item})
	}
	for i, item := range m.QuickSlots {
		if item != nil {
			cs.QuickSlots = append(cs.QuickSlots, QuickSlotEntry{Slot: i, Item: *item})
		}
	}
	cs.QuickSecondRow = m.QuickSecondRow
	cs.RareClass = m.RareClass.Clone()
	cs.SpellState = m.SpellState.Clone()
	cs.AutoDrinkCD, cs.AutocastCD = m.AutoDrinkCD.Saved(), m.AutocastCD.Saved()
	cs.DesignatedTargetID, cs.Designation = m.DesignatedTargetID, m.Designation.Saved()
	cs.PoisonFramesRemaining = m.PoisonFramesRemaining
	cs.BurnFramesRemaining = m.BurnFramesRemaining
	cs.PoisonTickTimer, cs.BurnTickTimer = m.DoTTickTimers()
	cs.SPRegen, cs.HPRegen, cs.SPRegenFight = m.SPRegen.Saved(), m.HPRegen.Saved(), m.SPRegenFight
	cs.Stun, cs.StunTookTurn = m.Stun.Saved(), m.StunTookTurn
	cs.StunDRStacks, cs.StunDRMemory = m.StunDRStacks, m.StunDRMemory.Saved()
	cs.ArmorMelt = m.ArmorMelt.Saved()
	cs.ActionsRemaining = m.ActionsRemaining
	cs.TBRoundActionFloor = m.TBRoundActionFloor
	cs.TBSlowActionCarry = m.TBSlowActionCarry
	cs.RTCooldown = m.RTCooldown
	cs.OffHandRTCooldown = m.OffHandRTCooldown
	cs.NextTBAttackOffHand = m.NextTBAttackOffHand
	return cs
}

// savedClock reads a saved clock, or legacy - what an older save wrote in its
// place - when the save has none.
func savedClock(saved *status.DualClock, legacy status.DualClock) status.DualClock {
	if saved != nil {
		return *saved
	}
	return legacy
}

// restoreClock reads a saved clock, or an older save's frame count.
func restoreClock(saved *status.DualClock, legacyFrames int) status.DualClock {
	return savedClock(saved, status.FromFrames(legacyFrames, config.GetTargetTPS()))
}
