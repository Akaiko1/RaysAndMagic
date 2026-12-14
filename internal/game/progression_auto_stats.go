package game

import (
	"fmt"

	"ugataima/internal/character"
	"ugataima/internal/config"
	"ugataima/internal/stats"
)

// autoSecondarySoftCap is the secondary's cap in the phase that climbs the
// primary (a secondary already past it gains nothing there); the secondary
// goes the rest of the way to the top only after the primary is maxed.
const autoSecondarySoftCap = 50

// autoClassStats is a class's default AUTO build (auto_stats), the one
// champions, bench parties and test scenarios level by. Missing authoring is an
// error at load; never invent a balance fallback here.
func autoClassStats(class character.CharacterClass, configs ...*config.Config) config.AutoStatsConfig {
	cfg := config.GlobalConfig
	if len(configs) > 0 {
		cfg = configs[0]
	}
	if cfg != nil {
		if a := cfg.Characters.Classes[class.Key()].AutoStats; a.Primary != "" {
			return a
		}
	}
	panic(fmt.Sprintf("class %q: auto_stats not loaded", class.Key()))
}
func primaryDamageStat(m *character.MMCharacter, cfg ...*config.Config) *int {
	if m == nil {
		return nil
	}
	return m.BaseStatField(autoClassStats(m.Class, cfg...).Primary)
}

// autoDistributeStatPoints spends only base-stat points, by build. Skill and
// spell choices remain queued for the player. It reads the hero's current
// stats, never a history, so a build switched mid-game takes over from there.
func autoDistributeStatPoints(member *character.MMCharacter, build config.AutoStatsConfig, cfg *config.Config) int {
	spent := spendAutoStatPoints(member, build)
	if spent > 0 {
		member.RecalculateMaxStatsGrantingGain(cfg)
	}
	return spent
}

// spendAutoStatPoints is the allocation alone: it moves FreeStatPoints into
// stats and touches nothing else, so a copy of a hero previews it safely.
// Points go one at a time, each chosen from the current stats, so spending
// them all at once or level by level ends in the same stats.
func spendAutoStatPoints(member *character.MMCharacter, build config.AutoStatsConfig) int {
	if member == nil || member.FreeStatPoints <= 0 {
		return 0
	}
	start := member.FreeStatPoints
	for member.FreeStatPoints > 0 {
		stat := nextAutoStat(member, build)
		if stat == nil {
			break
		}
		*stat++
		member.FreeStatPoints--
	}
	return start - member.FreeStatPoints
}

// autoGoal is a stat AUTO raises and the value it stops at; stat "" is none.
type autoGoal struct {
	stat string
	cap  int
}

// autoPhase is one step of the AUTO build: lead and partner share the points
// 1-for-1 until each reaches its cap. A gated phase ends when the lead does,
// whatever the partner has reached. A lowest phase gives each point to the
// lowest stat below MaxStatValue.
type autoPhase struct {
	lead, partner autoGoal
	gated, lowest bool
}

// autoPhases is the AUTO build in order: nextAutoStat spends by it and
// autoBuildOrder describes it.
func autoPhases(b config.AutoStatsConfig) []autoPhase {
	return []autoPhase{
		// Speed to its flat target.
		{lead: autoGoal{"speed", b.Speed}},
		// Endurance to its target, paired with the primary.
		{lead: autoGoal{"endurance", b.Endurance}, partner: autoGoal{b.Primary, MaxStatValue}, gated: true},
		// The primary to the top, the secondary up to its soft cap beside it.
		{lead: autoGoal{b.Primary, MaxStatValue}, partner: autoGoal{b.Secondary, autoSecondarySoftCap}},
		// Only after the primary is maxed: the secondary and Endurance.
		{lead: autoGoal{b.Secondary, MaxStatValue}, partner: autoGoal{"endurance", MaxStatValue}},
		// Then the lowest stat, so AUTO never strands a point.
		{lowest: true},
	}
}

// nextAutoStat is the stat AUTO raises next, by autoPhases. A pair alternates
// by the parity of the hero's stat total, which every point flips, so the pair
// still splits 1-for-1 however the points are batched; an even total serves
// the lead.
func nextAutoStat(m *character.MMCharacter, build config.AutoStatsConfig) *int {
	total := 0
	for _, name := range stats.Names {
		total += *m.BaseStatField(name)
	}
	below := func(stat *int, cap int) bool { return stat != nil && *stat < cap }
	for _, p := range autoPhases(build) {
		if p.lowest {
			var low *int
			for _, name := range stats.Names {
				if stat := m.BaseStatField(name); below(stat, MaxStatValue) && (low == nil || *stat < *low) {
					low = stat
				}
			}
			return low
		}
		a, aCap := m.BaseStatField(p.lead.stat), p.lead.cap
		b, bCap := m.BaseStatField(p.partner.stat), p.partner.cap
		if p.gated && !below(a, aCap) {
			continue
		}
		if total%2 == 1 {
			a, aCap, b, bCap = b, bCap, a, aCap
		}
		switch {
		case below(a, aCap):
			return a
		case below(b, bCap):
			return b
		}
	}
	return nil
}

// autoDistributeMemberStatPoints spends one hero's points by the build chosen
// for their class in Settings.
func (g *MMGame) autoDistributeMemberStatPoints(member *character.MMCharacter) int {
	if member == nil {
		return 0
	}
	return autoDistributeStatPoints(member, g.autoBuildFor(member.Class).AutoStatsConfig, g.config)
}

// autoDistributePartyStatPoints is the party AUTO button.
func (g *MMGame) autoDistributePartyStatPoints() int {
	total := 0
	for _, member := range g.party.Members {
		total += g.autoDistributeMemberStatPoints(member)
	}
	return total
}
