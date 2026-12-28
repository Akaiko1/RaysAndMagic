package game

import (
	"slices"

	"ugataima/internal/character"
	damagecalc "ugataima/internal/damage"
)

// A stronger draught takes precedence while active. Different elemental
// schools coexist, and a weaker active draught resumes when a stronger expires.
func (g *MMGame) elementalDamageBuff(parts damagecalc.Parts, school string) damagecalc.Parts {
	if g == nil {
		return parts
	}
	target, err := damagecalc.ParseType(school)
	if err != nil || target == damagecalc.Physical {
		return parts
	}
	pct := 0
	for _, b := range g.combatBuffs {
		if !b.Clock.Active() || b.OutPercent <= pct {
			continue
		}
		if typed, err := damagecalc.ParseType(b.OutDamageType); err == nil && typed == target {
			pct = b.OutPercent
		}
	}
	return parts.Amplified(pct)
}

// elementalBuffGain is elementalBuffPacket on a copy of packet, with what the
// buffs added by school as the hit lands; cards name that gain. normal is what
// a component's normal part becomes after armor (melee cards), nil for as is.
func (cs *CombatSystem) elementalBuffGain(packet monsterDamagePacket, normal func(int) int, preview *character.MMCharacter) (monsterDamagePacket, []character.DamageShare) {
	if normal == nil {
		normal = func(n int) int { return n }
	}
	raw := packet.Components
	packet.Components = slices.Clone(raw)
	packet = cs.elementalBuffPacket(packet)
	gains := make([]character.DamageShare, len(raw))
	for i, c := range packet.Components {
		gains[i] = c.gainOver(raw[i].Parts, normal)
	}
	return packet, packet.previewRelic(preview, normal, character.MergeDamageShares(gains...))
}

// gainOver is what a modifier added to a component that held old, its normal
// part read as normal makes it after armor.
func (c monsterDamageComponent) gainOver(old damagecalc.Parts, normal func(int) int) character.DamageShare {
	return character.DamageShare{School: c.School.String(), Amount: normal(c.Parts.Normal) - normal(old.Normal) + c.Parts.True - old.True}
}

// Apply equipment only to the preview copy. Live hits use the same power
// at impact, once the full packet and its author are known.
func (p monsterDamagePacket) previewRelic(hero *character.MMCharacter, normal func(int) int, gains []character.DamageShare) []character.DamageShare {
	if equippedRelic(hero) == nil {
		return gains
	}
	for i := range p.Components {
		c := &p.Components[i]
		old := c.Parts
		c.Parts = relicPower(hero, c.School.String(), old)
		if c.Parts != old {
			gains = append(gains, c.gainOver(old, normal))
		}
	}
	return character.MergeDamageShares(gains...)
}

func (cs *CombatSystem) elementalBuffPacket(packet monsterDamagePacket) monsterDamagePacket {
	for i := range packet.Components {
		c := &packet.Components[i]
		c.Parts = cs.game.elementalDamageBuff(c.Parts, c.School.String())
	}
	return packet
}
