package character

import (
	"fmt"
	"maps"
	"strings"

	uitext "ugataima/assets/text"
	"ugataima/internal/config"
	"ugataima/internal/items"
	"ugataima/internal/status"
)

// RareClassState travels with the hero, including while benched. Its timers are
// status.DualClock: a frame per RT frame, a turn per resolved TB round.
type RareClassState struct {
	FlowDistance float64         `json:"flow_distance,omitempty"`
	KitGranted   bool            `json:"kit_granted,omitempty"`
	Automatic    map[string]bool `json:"automatic,omitempty"`
	AutoFrames   int             `json:"auto_frames,omitempty" ticks:"frames"` // Legacy input, migrated to MMCharacter.AutocastCD on load.
	FlowFrames   int             `json:"flow_frames,omitempty" ticks:"frames"` // Legacy save field; migrated to one persistent charge on load.
	FlowCharges  int             `json:"flow_charges,omitempty"`
	Anchor       SpatialAnchor   `json:"anchor,omitempty"`
}

type SpatialAnchor struct {
	MapKey string           `json:"map_key,omitempty"`
	X      float64          `json:"x,omitempty"`
	Y      float64          `json:"y,omitempty"`
	Clock  status.DualClock `json:"clock,omitzero"`
	// LegacyFrames is an older save's lifetime, moved into Clock on load.
	LegacyFrames int `json:"frames,omitempty" ticks:"frames"`
}

func (r RareClassState) Clone() RareClassState {
	r.Automatic = maps.Clone(r.Automatic)
	return r
}

// Tick spends one tick of the anchor's lifetime; a spent anchor is gone.
func (r *RareClassState) Tick(turn bool) {
	r.Anchor.Clock.Tick(turn)
	if !r.Anchor.Clock.Active() {
		r.Anchor = SpatialAnchor{}
	}
}

// MigrateLegacyClocks moves an older save's frame counts onto the clocks.
func (r *RareClassState) MigrateLegacyClocks(tps int) {
	status.MigrateFrames(&r.Anchor.Clock, &r.Anchor.LegacyFrames, tps)
}

// AlchemyYield is the items one batch of a family's recipe brews.
func AlchemyYield(tier int, family string) int {
	return config.Skills().Alchemy.Yield[family].At(tier)
}

// The best capable active guide leads the shared party; guides do not stack.
func (p *Party) PathfindingTier() int {
	best := -1
	if p != nil {
		for _, c := range p.Members {
			if c != nil && c.CanAct() && c.HasSkill(SkillPathfinding) {
				best = max(best, c.SkillTier(SkillPathfinding))
			}
		}
	}
	return best
}

func (c *MMCharacter) FlowingStaffCharges() int {
	if c == nil || !c.HasSkill(SkillFlowingStaff) {
		return 0
	}
	return min(config.Skills().FlowingStaff.Charges.At(c.SkillTier(SkillFlowingStaff)), max(0, c.RareClass.FlowCharges))
}

func (c *MMCharacter) ConsumeFlowingStaffCharge() {
	if n := c.FlowingStaffCharges(); n > 0 {
		c.RareClass.FlowCharges = n - 1
	}
}

// Flowing Staff enhances only staff weapon attacks, including ranged staves.
// Damage, critical chance and tooltips share the same charge eligibility.
func (c *MMCharacter) HasChargedStaffAttack(def *config.WeaponDefinitionConfig) bool {
	return def != nil && def.Category == "staff" && c.FlowingStaffCharges() > 0
}

// alchemyFamilies is the line order of the skill.alchemy text, one line per
// recipe family; ValidateAlchemyFamilies holds it to skills.yaml's yields.
var alchemyFamilies = []string{"common", "protective", "empowering", "revival"}

// ValidateAlchemyFamilies refuses a skills.yaml whose alchemy yields name
// other families than the skill text has lines for.
func ValidateAlchemyFamilies() error {
	yields := config.Skills().Alchemy.Yield
	for _, family := range alchemyFamilies {
		if !config.HasAlchemyFamily(family) {
			return fmt.Errorf("%s: alchemy.yield has no %q, which the skill.alchemy text lists", config.SkillsPath, family)
		}
	}
	if len(yields) != len(alchemyFamilies) {
		return fmt.Errorf("%s: alchemy.yield names families beyond %v, which the skill.alchemy text lists", config.SkillsPath, alchemyFamilies)
	}
	return nil
}

func rareSkillDescription(skill SkillType) string {
	switch skill {
	case SkillAlchemy:
		var yields []string
		for _, family := range alchemyFamilies {
			yields = append(yields, masteryProgression(func(tier int) int { return AlchemyYield(tier, family) }))
		}
		return uitext.Text("skill.alchemy", yields[0], yields[1], yields[2], yields[3])
	case SkillPharmacology:
		return uitext.Text("skill.pharmacology", masteryProgression(config.Skills().Pharmacology.HP.At), config.Skills().Pharmacology.HPIntellectDivisor, masteryProgression(config.Skills().Pharmacology.SP.At))
	case SkillBombThrowing:
		return bombThrowingDescription()
	case SkillTranslocation:
		return translocationDescription()
	case SkillFlowingStaff:
		return uitext.Text("skill.flowing_staff", masteryProgression(config.Skills().FlowingStaff.Charges.At), masteryProgression(config.Skills().FlowingStaff.DamagePct.At))
	case SkillPathfinding:
		return uitext.Text("skill.pathfinding", masteryProgression(config.Skills().Pathfinding.SpeedPct.At))
	}
	return ""
}

// Read the same definitions used by thrown projectiles. A reference without
// loaded content must not invent a second set of flask balance values.
func bombThrowingDescription() string {
	var lines []string
	keys := config.FlaskKeys()
	if len(keys) == 0 {
		return uitext.Text("skill.bomb_throwing_unloaded", config.Skills().BombThrowing.IntellectDivisor)
	}
	var geometryOrder [][2]int
	geometryNames := map[[2]int][]string{}
	for _, key := range keys {
		d, _ := config.GetItemDefinition(key)
		f := d.Flask
		if f.Reusable {
			continue // Its Alchemy scaling is described on the item itself.
		}
		geometry := [2]int{f.RangeTiles, f.RadiusTiles}
		if len(geometryNames[geometry]) == 0 {
			geometryOrder = append(geometryOrder, geometry)
		}
		geometryNames[geometry] = append(geometryNames[geometry], d.Name)
		line := uitext.Text("skill.flask_damage", d.Name, masteryValues(f.Damage), config.Skills().BombThrowing.IntellectDivisor, f.Element)
		if f.PoisonSeconds != [4]int{} {
			line += uitext.Text("skill.flask_poison", masteryValues(f.PoisonSeconds))
		}
		if f.BurnSeconds != [4]int{} {
			line += uitext.Text("skill.flask_burn", masteryValues(f.BurnSeconds))
		}
		lines = append(lines, line+".")
	}
	for _, geometry := range geometryOrder {
		label := strings.Join(geometryNames[geometry], ", ")
		if len(geometryOrder) == 1 {
			label = uitext.Text("reference.all_flasks")
		}
		lines = append(lines, uitext.Text("skill.flask_geometry", label, geometry[0], geometry[1]))
	}
	return strings.Join(lines, "\n")
}

func translocationDescription() string {
	var lines []string
	if config.GlobalTechniques != nil {
		for _, d := range config.GlobalTechniques.Techniques {
			var effects []string
			switch d.Kind {
			case config.TechniqueFoldStep:
				effects = append(effects, uitext.Text("skill.fold_step", masteryValues(d.Range), masteryValues(d.Duration)))
			case config.TechniqueDodge:
				effects = append(effects, uitext.Text("skill.phase_veil", masteryValues(d.Power), masteryValues(d.Duration)))
			case config.TechniqueHaste:
				effects = append(effects, uitext.Text("skill.quickening", masteryValues(d.Power), masteryValues(d.TBPower), masteryValues(d.Duration)))
			}
			if d.SPCost != [4]int{d.SPCost[0], d.SPCost[0], d.SPCost[0], d.SPCost[0]} {
				effects = append(effects, uitext.Text("reference.sp_cost", masteryValues(d.SPCost)))
			}
			if len(effects) > 0 {
				lines = append(lines, uitext.Text("skill.technique", d.Name, d.Level, strings.Join(effects, "; ")))
			}
		}
	}
	if len(lines) == 0 {
		return uitext.Text("reference.technique_mastery")
	}
	return uitext.Text("reference.pilgrim_techniques", strings.Join(lines, "\n"))
}

// GrantClassItems grants only active heroes' initial supplies. Benching/loading a
// hero never repeats this transaction. Missing catalogs in minimal fixtures defer it.
func (p *Party) GrantClassItems(cfg *config.Config) {
	if p == nil || cfg == nil || config.GlobalItems == nil {
		return
	}
	for _, ch := range p.Members {
		if ch == nil || ch.RareClass.KitGranted {
			continue
		}
		kit := cfg.Characters.Classes[ch.GetClassKey()].Items
		if len(kit) == 0 {
			continue
		}
		ready := make([]items.Item, 0, len(kit))
		for _, entry := range kit {
			item, err := items.TryCreateItemFromYAML(entry.Key)
			if err != nil {
				panic(fmt.Sprintf("class %s supplies: %v", ch.GetClassKey(), err))
			}
			item.Quantity = entry.Count
			ready = append(ready, item)
		}
		for _, item := range ready {
			p.AddItem(item)
		}
		ch.RareClass.KitGranted = true
	}
}

// Purifiable reports removable afflictions without treating a life state as a
// cleanse target. Timers count even when an older save lost its condition icon.
func (c *MMCharacter) Purifiable() bool {
	if c == nil || c.IsGone() {
		return false
	}
	if c.PoisonFramesRemaining > 0 || c.BurnFramesRemaining > 0 || c.IsStunned() || c.ArmorMelted() {
		return true
	}
	for _, condition := range c.Conditions {
		if purifiableCondition(condition) {
			return true
		}
	}
	return false
}

// purifiableCondition is every condition except death, unconsciousness and
// eradication, which need revival rather than a cleanse. A new affliction is
// purifiable without being listed here.
func purifiableCondition(c Condition) bool {
	switch c {
	case ConditionNormal, ConditionUnconscious, ConditionDead, ConditionEradicated:
		return false
	}
	return true
}

// Purify clears afflictions and their clocks, preserving HP/SP and unconsciousness.
func (c *MMCharacter) Purify() bool {
	if !c.Purifiable() {
		return false
	}
	c.clearAfflictionClocks()
	kept := c.Conditions[:0]
	for _, condition := range c.Conditions {
		if !purifiableCondition(condition) {
			kept = append(kept, condition)
		}
	}
	c.Conditions = kept
	return true
}
