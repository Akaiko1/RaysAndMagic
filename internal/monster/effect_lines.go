package monster

import (
	"strings"

	uitext "ugataima/assets/text"
	"ugataima/internal/config"
	damagecalc "ugataima/internal/damage"
)

// EffectLine is a character-independent monster mechanic line. School tints the
// row in consumers that support damage-school colors. Facts holds the words of
// Text apart, for a reader that lays them out in columns.
type EffectLine struct {
	Text   string
	School string
	Facts  []EffectFact
}

// EffectFact is one named fact of an EffectLine: Poison, 25%, For 30s.
type EffectFact struct{ Name, Value, Detail string }

var effectMarks = strings.NewReplacer("<", "", ">", "", "[", "", "]", "")

// effectLine builds a line from an authored text whose <name> and [value]
// marks part it into facts.
func effectLine(school, marked string) EffectLine {
	line := EffectLine{Text: effectMarks.Replace(marked), School: school}
	for i, part := range strings.Split(marked, "<") {
		var fact EffectFact
		if i > 0 {
			fact.Name, part, _ = strings.Cut(part, ">")
			fact.Name = uitext.Capitalize(fact.Name)
		}
		if before, rest, ok := strings.Cut(part, "["); ok {
			value, after, _ := strings.Cut(rest, "]")
			fact.Value = value
			part = strings.TrimRight(before, effectGlue+"(") + " " + strings.TrimLeft(after, effectGlue+")")
		}
		fact.Detail = strings.Trim(part, effectGlue)
		if d := fact.Detail; len(d) > 1 && (d[1] < '0' || d[1] > '9') { // x3 stays small
			fact.Detail = uitext.Capitalize(d)
		}
		if fact != (EffectFact{}) {
			line.Facts = append(line.Facts, fact)
		}
	}
	return line
}

// effectGlue joins the facts of a line and is dropped between columns.
const effectGlue = " :,;"

// HasAttackStats distinguishes authored combatants from fish, travelers and
// inert encounter props. Temporary control or boss phases do not change a
// catalog's description of the actor's available attacks.
func (d MonsterDefinition) HasAttackStats() bool {
	return !d.IsPermanentSetPiece() && d.Disposition != DispositionCaravan && d.Disposition != DispositionFish
}

// CanBeAdventureBoss: an adventure map's boss is a boss and never a champion.
func (d MonsterDefinition) CanBeAdventureBoss() bool { return d.Boss && d.Champion == "" }

// CombatEffectLines is the single formatter for a monster's combat rows
// (Identify, map tooltips): AttackLines, AbilityLines, then BehaviorLines.
// The editor shows the three under their own headings. Consumers never
// hand-pick fields.
func (d MonsterDefinition) CombatEffectLines(contexts ...CombatEffectContext) []EffectLine {
	if !d.HasAttackStats() {
		return nil
	}
	out := d.AttackLines(contexts...)
	out = append(out, d.AbilityLines()...)
	return append(out, d.BehaviorLines()...)
}

// AttackLines describes the monster's own attack: ranged spell or weapon (with
// the spell's riders) and the melee profile.
func (d MonsterDefinition) AttackLines(contexts ...CombatEffectContext) []EffectLine {
	if !d.HasAttackStats() {
		return nil
	}
	var ctx CombatEffectContext
	if len(contexts) > 0 {
		ctx = contexts[0]
	}
	var out []EffectLine
	add := func(text string) {
		out = append(out, effectLine("", text))
	}
	addSchool := func(school, text string) {
		out = append(out, effectLine(normalizeEffectSchool(school), text))
	}

	if d.ProjectileSpell != "" {
		if sp, ok := config.GetSpellDefinition(d.ProjectileSpell); ok && sp != nil {
			school := normalizeEffectSchool(sp.School)
			addSchool(school, uitext.Text("monster.attack.spell", sp.Name, school))
			if sp.Starfall != nil {
				addSchool(school, sp.Starfall.LandingText())
				add(uitext.Text("spell.normal_dodge"))
			} else if sp.AoeRadiusTiles > 0 {
				addSchool(school, uitext.Text("monster.attack.spell_area", sp.AoeRadiusTiles))
			}
			if rider := d.ProjectileStun(d.ProjectileSpell); rider.Chance > 0 {
				add(uitext.Text("monster.attack.spell_stun", rider.Chance*100, config.DurationText(rider.Seconds)))
			}
			if sp.DisintegrateChance > 0 {
				add(uitext.Text("monster.attack.disintegrate", sp.DisintegrateChance*100))
			}
		} else {
			add(uitext.Text("monster.attack.spell_name", d.ProjectileSpell))
		}
	}
	if d.ProjectileWeapon != "" {
		if w, ok := config.GetWeaponDefinition(d.ProjectileWeapon); ok && w != nil {
			school := normalizeEffectSchool(w.DamageType)
			if d.Champion != "" {
				add(uitext.Text("monster.attack.weapon_name", w.Name))
			} else {
				addSchool(school, uitext.Text("monster.attack.weapon", w.Name, school))
			}
			if w.AoeRadiusTiles > 0 {
				addSchool(school, uitext.Text("monster.attack.weapon_area", w.AoeRadiusTiles))
			}
		} else {
			add(uitext.Text("monster.attack.weapon_name", d.ProjectileWeapon))
		}
	}
	switch {
	case d.Emplacement:
		add(uitext.Text("monster.attack.emplacement"))
	case d.PointBlank:
		add(uitext.Text("monster.attack.point_blank"))
	}
	profile := d.MeleeProfile(ctx.ElementalAttack, ctx.ElementalSchool)
	if profile.School != "" {
		addSchool(profile.School, uitext.Text("monster.attack.melee"))
		if profile.ElementalAttack.Chance > 0 && !d.IsAmbient() {
			element := profile.ElementalSchool
			if element == "" {
				element = uitext.Text("monster.attack.element_of_biome")
			}
			line := uitext.Text("monster.attack.elemental", config.NumberText(profile.ElementalAttack.Chance*100), config.NumberText(profile.ElementalAttack.DamageMultiplier), element)
			if profile.ElementalSchool == "" {
				add(line)
			} else {
				addSchool(profile.ElementalSchool, line)
			}
		}
	}
	return out
}

// AbilityLines describes every authored ability (abilityRows), in display order.
func (d MonsterDefinition) AbilityLines() []EffectLine {
	if !d.HasAttackStats() {
		return nil
	}
	return d.abilityLines()
}

// BehaviorLines describes the boss and rally behaviour that frames the fight.
func (d MonsterDefinition) BehaviorLines() []EffectLine {
	if !d.HasAttackStats() {
		return nil
	}
	var out []EffectLine
	add := func(text string) { out = append(out, effectLine("", text)) }
	if sealed := d.SealedUntilQuest(); sealed != "" {
		add(uitext.Text("monster.behavior.sealed", sealed))
	} else if d.PassiveUntilQuest != "" {
		add(uitext.Text("monster.behavior.passive", d.PassiveUntilQuest))
	}
	if d.EvadeRadiusTiles > 0 {
		add(uitext.Text("monster.behavior.evades", d.EvadeRadiusTiles, config.DurationText(d.BossCooldownSecs)))
	}
	if d.DeathRalliesType != "" {
		add(uitext.Text("monster.behavior.death_rally", d.DeathRalliesType))
	}
	if d.RallyOnAggroTiles > 0 {
		if d.RallyMaxTargets > 0 {
			add(uitext.Text("monster.behavior.aggro_rally", d.RallyMaxTargets, d.RallyOnAggroTiles))
		} else {
			add(uitext.Text("monster.behavior.aggro_rally_all", d.RallyOnAggroTiles))
		}
	}

	return out
}

func normalizeEffectSchool(school string) string {
	damageType, err := damagecalc.ParseType(school)
	if err != nil {
		return damagecalc.Physical.String()
	}
	return damageType.String()
}

// Zero means no authored modifier; combat only applies positive multipliers.
func effectiveMultiplier(value float64) float64 {
	if value > 0 {
		return value
	}
	return 1
}
