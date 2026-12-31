package main

import (
	"fmt"
	"image/color"
	"strconv"
	"strings"

	"ugataima/internal/config"
	"ugataima/internal/game"
	"ugataima/internal/monster"
	"ugataima/internal/stats"
)

// tbPreviewTurns is how many turns the sheet plays out below a TB rate.
const tbPreviewTurns = 5

// tbRateText is a turn-based count per action ("moves") to the second
// decimal. Rates are fractional because the remainder accumulates between
// actions (monster/turn_based_cadence.go).
func tbRateText(what string, rate float64) string {
	return fmt.Sprintf("%s per TB turn: %.2f", what, rate)
}

// attackTempoText is how often the monster attacks, in both modes, and its
// rate per TB turn. enraged reads it below the monster's enrage mark.
func attackTempoText(def monster.MonsterDefinition, cooldownMult float64, enraged bool) (string, float64) {
	m := &monster.Monster3D{AttackCooldownMultiplier: cooldownMult, Abilities: def.Abilities, HitPoints: def.Abilities.Enrage.AtHP + 1}
	label := "Attacks"
	if enraged {
		m.HitPoints, label = def.Abilities.Enrage.AtHP, "Enraged attacks"
	}
	rate, seconds := m.TurnBasedAttackRate(), float64(m.AttackCooldownFrames())/float64(config.GetTargetTPS())
	return fmt.Sprintf("%s: every %.3gs / %.3g per TB turn", label, seconds, rate), rate
}

// tbSequenceText plays the first turns from a fresh carry exactly as combat
// deals them, with their total and average.
func tbSequenceText(rate float64) string {
	counts := monster.TurnBasedSequence(rate, tbPreviewTurns)
	parts := make([]string, len(counts))
	total := 0
	for i, n := range counts {
		parts[i] = strconv.Itoa(n)
		total += n
	}
	return fmt.Sprintf("First %d TB turns: %s = %d (avg %.2f)", tbPreviewTurns, strings.Join(parts, " "), total, float64(total)/tbPreviewTurns)
}

// appendTempo adds one rate line and its five-turn preview below it.
func appendTempo(out []infoLine, text string, rate float64) []infoLine {
	return append(out,
		infoLine{text: text, col: mobStatDefault},
		infoLine{text: tbSequenceText(rate), col: overlayMuted, depth: 1})
}

// appendAttackTempo adds the attack tempo, then the same while enraged when
// the monster authors an enrage speed-up. Champions follow their own fixed
// rule in TB and their weapons in RT.
func appendAttackTempo(out []infoLine, def monster.MonsterDefinition, cooldownMult float64) []infoLine {
	if def.Champion != "" {
		return append(out, infoLine{text: fmt.Sprintf("Attacks: its weapon's RT cooldown / %d per TB turn (champion rule)", monster.ChampionTurnBasedSwings), col: mobStatDefault})
	}
	text, rate := attackTempoText(def, cooldownMult, false)
	out = appendTempo(out, text, rate)
	if e := def.Abilities.Enrage; e.AtHP > 0 && e.CooldownMult > 0 {
		text, rate = attackTempoText(def, cooldownMult, true)
		out = appendTempo(out, text, rate)
	}
	return out
}

// tbMoveRate is the monster's TB steps per approach action for a speed, at
// full speed; tbPatrolRate is its calm walk's (patrol, guard round, walk home)
// at the patrol pace. Ambient monsters and calm walks may idle below one step.
func tbMoveRate(def monster.MonsterDefinition, speed float64) float64 {
	return monster.TurnBasedStepRateIn(speed, config.Balance().AI.TurnStepSpeed, monster.StatePursuing, def.Disposition)
}

func tbPatrolRate(def monster.MonsterDefinition, speed float64) float64 {
	return monster.TurnBasedStepRateIn(speed, config.Balance().AI.TurnStepSpeed, monster.StatePatrolling, def.Disposition)
}

// tbStationaryText marks a monster that never moves.
const tbStationaryText = "Moves per TB turn: 0 (stationary)"

// appendTurnBasedMoveLines adds the TB step rates for the movement speed:
// the approach, then the calm walk.
func appendTurnBasedMoveLines(out []infoLine, def monster.MonsterDefinition, speed float64) []infoLine {
	if speed <= 0 {
		return append(out, infoLine{text: tbStationaryText, col: mobStatDefault})
	}
	walk, patrol := tbMoveRate(def, speed), tbPatrolRate(def, speed)
	out = appendTempo(out, tbRateText("Moves", walk), walk)
	return appendTempo(out, tbRateText("Patrol moves", patrol), patrol)
}

// appendChampionTierLines lays a champion's arena tiers side by side, easiest
// first ("20 / 23 / 25"). Every number comes from sheets the game builds
// through the duel spawn path; the loadouts follow, one block per tier.
func appendChampionTierLines(out []infoLine, tiers []game.ChampionTierSheet) []infoLine {
	if len(tiers) == 0 {
		return out
	}
	ladder := func(value func(game.ChampionTierSheet) string) string {
		parts := make([]string, len(tiers))
		for i, t := range tiers {
			parts[i] = value(t)
		}
		return strings.Join(parts, " / ")
	}
	add := func(col color.Color, depth int, format string, args ...any) {
		out = append(out, infoLine{text: fmt.Sprintf(format, args...), col: col, depth: depth})
	}
	itoa := func(n int) string { return strconv.Itoa(n) }

	out = appendInfoHeader(out, "CHAMPION TIERS")
	add(mobStatHeader, 0, "%s", ladder(func(t game.ChampionTierSheet) string { return titleCase(t.Tier) }))
	// One fact per line: a ladder must never wrap in the middle.
	add(mobStatDefault, 0, "Level %s", ladder(func(t game.ChampionTierSheet) string { return itoa(t.Rules.Level) }))
	add(mobStatDefault, 0, "Mastery %s", ladder(func(t game.ChampionTierSheet) string { return t.Rules.Mastery }))
	add(mobStatHP, 0, "HP %s", ladder(func(t game.ChampionTierSheet) string { return itoa(t.Mob.MaxHitPoints) }))
	add(mobStatDefault, 0, "Armor Class %s", ladder(func(t game.ChampionTierSheet) string { return itoa(t.Mob.ArmorClass) }))
	add(mobStatDefault, 0, "Perfect dodge %s", ladder(func(t game.ChampionTierSheet) string { return itoa(t.Mob.PerfectDodge) + "%" }))

	tps := float64(config.GetTargetTPS())
	hands := 0
	for _, t := range tiers {
		hands = max(hands, len(t.Hands))
	}
	for h := 0; h < hands; h++ {
		hand := func(value func(game.ChampionHandSheet) string) string {
			return ladder(func(t game.ChampionTierSheet) string {
				if h >= len(t.Hands) {
					return "-"
				}
				return value(t.Hands[h])
			})
		}
		label := "Main hand"
		if h > 0 {
			label = "Off hand"
		}
		add(mobStatDamage, 0, "%s damage %s", label, hand(func(s game.ChampionHandSheet) string { return itoa(s.Damage) }))
		add(mobStatDefault, 1, "Crit %s", hand(func(s game.ChampionHandSheet) string { return itoa(s.CritChance) + "%" }))
		add(mobStatDefault, 1, "RT cooldown %s", hand(func(s game.ChampionHandSheet) string { return fmt.Sprintf("%.2fs", float64(s.CooldownFrames)/tps) }))
	}

	for i, name := range stats.Names {
		add(mobStatDefault, 0, "%s %s", stats.Title(name), ladder(func(t game.ChampionTierSheet) string {
			eff := t.Build.EffectiveStatBlock()
			return itoa(*eff.At(i))
		}))
	}
	for _, school := range monster.DamageTypes() {
		present := false
		for _, t := range tiers {
			present = present || t.Mob.Resistances[school] != 0
		}
		if present {
			add(mobStatDefault, 0, "Resist %s %s", school, ladder(func(t game.ChampionTierSheet) string { return itoa(t.Mob.Resistances[school]) + "%" }))
		}
	}
	add(mobStatGold, 0, "XP %s", ladder(func(t game.ChampionTierSheet) string { return itoa(t.Rules.Experience) }))
	add(mobStatGold, 0, "Arena points %s", ladder(func(t game.ChampionTierSheet) string { return itoa(t.Rules.ArenaPoints) }))

	out = appendInfoHeader(out, "CHAMPION LOADOUTS")
	for _, t := range tiers {
		add(mobStatHeader, 0, "%s", titleCase(t.Tier))
		for _, it := range t.Loadout {
			add(game.ItemRarityColor(it), 1, "%s", it.Name)
		}
	}
	return out
}
