package character

import (
	uitext "ugataima/assets/text"
	"ugataima/internal/config"
)

// ConsumableRestore includes recipient attributes and Field Medicine exactly once.
func ConsumableRestore(c *MMCharacter, base, divisor int, mana bool, support ...PotionSupport) int {
	if base <= 0 {
		return 0
	}
	bonus := PotionSupport{}
	if len(support) > 0 {
		bonus = support[0]
	}
	pct := bonus.HPPct
	flat := bonus.HPFlat
	if mana {
		pct, flat = bonus.SPPct, 0
	}
	amount := base
	if c != nil {
		if divisor > 0 {
			if mana {
				amount += c.GetEffectivePersonality() / divisor
			} else {
				amount += c.GetEffectiveEndurance() / divisor
			}
		}
		if c.HasSkill(SkillFieldMedicine) {
			pct += config.Skills().FieldMedicine.RestorePct.At(c.SkillTier(SkillFieldMedicine))
		}
	}
	return amount*(100+pct)/100 + flat
}

// AddConsumableDetails explains restoration and its scaling for this bearer.
func AddConsumableDetails(section *CardSection, def *config.ItemDefinitionConfig, bearer *MMCharacter, support ...PotionSupport) {
	if def == nil {
		return
	}
	if bearer == nil || def.Revive {
		for _, line := range def.RecoveryLines() {
			section.Add("%s", line)
		}
		return
	}
	for _, resource := range []struct {
		name, stat       string
		base, div, value int
		mana             bool
	}{
		{"HP", "Endurance", def.HealBase, def.HealEnduranceDivisor, bearer.GetEffectiveEndurance(), false},
		{"SP", "Personality", def.ManaBase, def.ManaPersonalityDivisor, bearer.GetEffectivePersonality(), true},
	} {
		if resource.base <= 0 {
			continue
		}
		section.AddDetail("Base recovery: %d %s", resource.base, resource.name)
		if resource.div > 0 {
			if resource.value/resource.div == 0 {
				section.AddDetail("%s", uitext.Text("stat.scaling", resource.stat, resource.div))
			} else {
				section.AddDetail("%s (%d / %d): +%d %s", resource.stat, resource.value, resource.div, resource.value/resource.div, resource.name)
			}
		}
		if bearer.HasSkill(SkillFieldMedicine) {
			section.AddDetail("Field Medicine: +%d%% %s recovery", config.Skills().FieldMedicine.RestorePct.At(bearer.SkillTier(SkillFieldMedicine)), resource.name)
		}
		if len(support) > 0 {
			bonus := support[0]
			if resource.mana && len(support) > 1 {
				bonus = support[1]
			}
			pct, flat := bonus.HPPct, bonus.HPFlat
			if resource.mana {
				pct, flat = bonus.SPPct, 0
			}
			if pct > 0 {
				if flat > 0 {
					section.AddDetail("%s", uitext.Text("item.pharmacology_flat", bonus.Source, pct, flat, resource.name))
				} else {
					section.AddDetail("%s", uitext.Text("item.pharmacology", bonus.Source, pct, resource.name))
				}
			}
		}
		selected := support
		if resource.mana && len(support) > 1 {
			selected = support[1:]
		}
		amount := ConsumableRestore(bearer, resource.base, resource.div, resource.mana, selected...)
		if resource.mana {
			section.Add("%s", uitext.Text("item.current_sp_recovery", amount))
		} else {
			section.Add("%s", uitext.Text("item.current_hp_recovery", amount))
		}
	}
}

// AddConsumableUsage keeps automatic and manual use conditions together.
func AddConsumableUsage(section *CardSection, def *config.ItemDefinitionConfig) {
	if def == nil || def.Revive || (def.HealBase <= 0 && def.ManaBase <= 0) {
		return
	}
	c := config.AutoDrinkSettings()
	enabled := false
	for _, mana := range []bool{false, true} {
		threshold := config.GlobalConfig.AutoPotionThreshold(mana)
		if threshold <= 0 || !config.GlobalConfig.AllowsAutoPotion(def, mana) {
			continue
		}
		resource := "HP"
		if mana {
			resource = "SP"
		}
		section.Add("%s", uitext.Text("item.auto_drink_condition", resource, threshold))
		enabled = true
	}
	if enabled {
		section.AddDetail("%s", uitext.Text("item.auto_drink_details", c.IntervalSeconds))
	}
}

// PotionSupport is one coherent Alchemist contribution, resolved for this potion
// and recipient. No tier or Intellect is borrowed from a different source.
type PotionSupport struct {
	Source               string
	HPPct, SPPct, HPFlat int
}

func (p *Party) PotionSupport(recipient *MMCharacter, base, div int, mana bool) PotionSupport {
	best := PotionSupport{}
	bestAmount := ConsumableRestore(recipient, base, div, mana)
	if p == nil {
		return best
	}
	for _, source := range p.Members {
		if source == nil || source.Class != ClassAlchemist || !source.CanUseCombatAction() || source.IsGone() || !source.HasSkill(SkillPharmacology) {
			continue
		}
		tier := source.SkillTier(SkillPharmacology)
		bonus := PotionSupport{Source: source.Name, HPPct: config.Skills().Pharmacology.HP.At(tier), SPPct: config.Skills().Pharmacology.SP.At(tier), HPFlat: source.GetEffectiveIntellect() / config.Skills().Pharmacology.HPIntellectDivisor}
		if amount := ConsumableRestore(recipient, base, div, mana, bonus); amount > bestAmount {
			best, bestAmount = bonus, amount
		}
	}
	return best
}
