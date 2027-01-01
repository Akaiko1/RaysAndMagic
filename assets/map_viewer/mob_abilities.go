package main

import (
	"image/color"
	"strconv"
	"strings"

	uitext "ugataima/assets/text"
	"ugataima/internal/config"
	"ugataima/internal/game"
	"ugataima/internal/monster"

	"github.com/hajimehoshi/ebiten/v2"
)

// These are cells, not a text convention. The name, roll and effect keep
// their own positions even if the typeface or the authored text changes.
type abilityCells struct {
	value, ready string
	tint         color.Color // the value's own ink, nil for the column's
	legend, move bool
	more         bool // a further line of a wrapped name
}

func abilityRow(name, value string) infoLine {
	return infoLine{text: name, col: overlayMuted, ability: &abilityCells{value: value}}
}

func abilityLegend(name, value, ready string) infoLine {
	return infoLine{text: name, col: overlayText, ability: &abilityCells{value: value, ready: ready, legend: true}}
}

func appendAbility(out []infoLine, move game.CampaignAbility, value, ready string) []infoLine {
	out = append(out, infoLine{text: move.Name, col: overlayText, ability: &abilityCells{value: value, ready: ready, move: true}})
	return appendAbilityNote(out, move.Effect, overlayMuted)
}

func appendAbilityNote(out []infoLine, text string, ink color.Color) []infoLine {
	if text == "" {
		return out
	}
	return append(out, infoLine{text: text, col: ink, ability: &abilityCells{}})
}

// appendEffects lays the monster's own effect lines out like the moves of a
// tier. With moves, a line's name opens an ability and its indented lines
// become the rows below; without, every fact is a plain row. A school tints
// the ability's name, or the value of a plain row.
func appendEffects(out []infoLine, lines []monster.EffectLine, moves bool) []infoLine {
	for _, line := range lines {
		nested := strings.HasPrefix(line.Text, " ")
		var tint color.Color
		if line.School != "" && !nested {
			tint = game.SchoolTextColor(line.School)
		}
		for i, fact := range line.Facts {
			note := color.Color(overlayMuted)
			switch {
			case fact.Name == "":
				if tint != nil {
					note = tint
				}
			case moves && !nested && i == 0:
				out = appendAbility(out, game.CampaignAbility{Name: fact.Name}, fact.Value, "")
				if tint != nil {
					out[len(out)-1].col = tint
				}
			default:
				out = append(out, abilityRow(fact.Name, fact.Value))
				out[len(out)-1].ability.tint = tint
			}
			out = appendAbilityNote(out, fact.Detail, note)
		}
	}
	return out
}

// appendNormalAbilities is the monster as authored, in the layout of the tiers
// that raise it. stats is empty for a champion: its duel tiers hold them.
func appendNormalAbilities(out []infoLine, d monster.MonsterDefinition, stats string, contexts ...monster.CombatEffectContext) []infoLine {
	if !d.HasAttackStats() {
		return out
	}
	out = appendInfoHeader(out, "%s", mobTierHeader(config.Normal))
	if stats != "" {
		out = append(out, abilityRow(campaignStatsLabel(d), stats))
	}
	if attack := d.AttackLines(contexts...); len(attack) > 0 {
		out = append(out, abilityLegend(uitext.Text("challenge.native_attack"), "", ""))
		out = appendEffects(out, attack, false)
	}
	if abilities := d.AbilityLines(); len(abilities) > 0 {
		out = append(out, abilityLegend(uitext.Text("challenge.native_abilities"), "", ""))
		out = appendEffects(out, abilities, true)
	}
	return out
}

func campaignStatsLabel(d monster.MonsterDefinition) string {
	switch {
	case d.Boss:
		return uitext.Text("challenge.boss_label")
	case d.Elite:
		return uitext.Text("challenge.elite_label")
	}
	return uitext.Text("challenge.regular_label")
}

// campaignBonus words a tier's HP and attack; what deals no damage gains HP only.
func campaignBonus(d monster.MonsterDefinition, hp, attack int) string {
	if max(d.DamageMin, d.DamageMax) <= 0 {
		return uitext.Text("challenge.boost", hp)
	}
	return uitext.Text("challenge.regular", hp, attack)
}

// Display the species' own abilities before either pool. Keeping the two
// ordinary rolls together makes the same monster easy to compare by tier.
// called adds the line of the copies a boss brings into its fight.
func appendCampaignAbilities(out []infoLine, d monster.MonsterDefinition, called bool) []infoLine {
	if !d.Boss && !called && !d.CampaignScaled() {
		return out
	}
	for _, level := range config.Difficulties[1:] {
		t := level.Tier()
		ranked := d.CampaignRank(t, d.Level)
		rows := []infoLine{}
		if d.Boss {
			rows = append(rows, abilityRow(campaignStatsLabel(d), uitext.Text("challenge.boost", t.BossPct)))
		} else if d.CampaignScaled() && !(ranked && d.Elite) {
			rows = append(rows, abilityRow(campaignStatsLabel(d), campaignBonus(d, t.RegularHPPct, t.AttackPct)))
		}
		if called {
			rows = append(rows, abilityRow(uitext.Text("challenge.called_label"), campaignBonus(d, t.RegularHPPct, t.AttackPct)))
		}
		if ranked {
			label := uitext.Text("challenge.authored")
			if !d.Elite {
				label = uitext.Text("challenge.opens", t.Rank.Every)
			}
			rows = append(rows, abilityRow(label, campaignBonus(d, t.Rank.HPPct, t.AttackPct)),
				abilityRow(uitext.Text("challenge.shield_label"), uitext.Text("challenge.shield", t.Rank.ReservePct)),
				abilityRow(uitext.Text("challenge.loot_label"), strconv.Itoa(t.Rank.LootRerolls)))
		} else if d.CampaignRegular() && d.Level < t.Rank.MinLevel {
			rows = append(rows, abilityRow(uitext.Text("challenge.elite_label"), uitext.Text("challenge.level_gate", t.Rank.MinLevel)))
		}
		if traits := game.CampaignTraits(d, level); len(traits) > 0 {
			rows = append(rows, abilityLegend(uitext.Text("challenge.moves"), uitext.Text("challenge.traits_all"), ""))
			for _, trait := range traits {
				rows = appendAbility(rows, trait, "", "")
			}
		}
		rows = appendAttackRoll(rows, d, level, ranked)
		if len(rows) > 0 {
			out = append(appendInfoHeader(out, "%s", mobTierHeader(level)), rows...)
		}
	}
	for _, level := range config.Difficulties[1:] {
		t := level.Tier()
		if !d.CampaignRank(t, d.Level) {
			continue
		}
		out = appendInfoHeader(out, "%s", mobTierEliteHeader(level))
		n, b := len(monster.Signatures), &config.Balance().Campaign
		out = append(out,
			abilityLegend(uitext.Text("challenge.pool", n), uitext.Text("challenge.pool_chance", config.NumberText(100.0/float64(n))), ""),
			abilityRow(uitext.Text("challenge.pool_open"), uitext.Text("challenge.pool_assigned")),
			abilityRow(uitext.Text("challenge.pool_warning"), config.DurationText(config.TelegraphSeconds())),
			abilityRow(uitext.Text("challenge.recovery_label"), config.RoundsText(b.Elite.Recovery)),
			abilityRow(uitext.Text("challenge.pool_repeat"), uitext.Text("challenge.pool_roll", t.Rank.SignaturePct, config.RoundsText(1))))
		for _, id := range monster.Signatures {
			out = appendAbility(out, game.CampaignSignature(id, t), "", "")
		}
	}
	return out
}

func appendAttackRoll(out []infoLine, d monster.MonsterDefinition, level config.Difficulty, ranked bool) []infoLine {
	base := d.ActionShares(level, "")
	if len(base) == 1 && !ranked {
		return out
	}
	t := level.Tier()
	// Every possible signature occupies the same final slot. Ask the live
	// roller for its complete ready distribution, including the basic attack.
	var ready []monster.ActionShare
	readyLabel := ""
	if ranked {
		ready = d.ActionShares(level, monster.Signatures[0])
		readyLabel = uitext.Text("challenge.roll_ready")
	}
	// Native skills can replace the attack. The secondary table includes
	// that replacement chance, using the same two columns as the open roll.
	table := func(heading string, open float64, effects bool) {
		out = append(out, abilityLegend(heading, uitext.Text("challenge.roll_default"), readyLabel))
		pct := func(s monster.ActionShare) string {
			if effects {
				return config.NumberText(s.Percent) + "%"
			}
			return game.CampaignAttackPercent(s.Percent, open) + "%"
		}
		add := func(move game.CampaignAbility, value, next string) {
			if effects {
				out = appendAbility(out, move, value, next)
			} else {
				row := abilityRow(move.Name, value)
				row.ability.ready = next
				out = append(out, row)
			}
		}
		if !effects {
			// Both columns include the same native priority. Every displayed
			// roll now accounts for the whole distribution.
			native := game.CampaignAttackPercent(100-open, 100) + "%"
			next := ""
			if ranked {
				next = native
			}
			add(game.CampaignAbility{Name: uitext.Text("challenge.roll_native")}, native, next)
		}
		for i, s := range base {
			next := ""
			if ranked {
				next = pct(ready[i])
			}
			add(game.CampaignMove(s.ID, t), pct(s), next)
		}
		if ranked {
			add(game.CampaignAbility{Name: uitext.Text("challenge.roll_signature")}, "-", pct(ready[len(ready)-1]))
		}
	}
	table(game.CampaignRollTitle(), 100, true)
	if open := game.FirstOpenAttackPercent(d, t, d.MaxHitPoints, d.MaxHitPoints); open < 100 {
		table(uitext.Text("challenge.roll_all"), open, false)
	}
	return out
}

const abilityInset = 24
const abilityRight = 16

func (c abilityCells) columns(w int) (value, ready int) {
	ready = w - abilityRight
	value = ready
	if c.ready != "" {
		value -= game.ShadedTextWidth(uitext.Text("challenge.roll_ready")) + 16
	}
	return
}

func wrapAbility(row infoLine, width int) []infoLine {
	c := *row.ability
	value, _ := c.columns(width)
	space := value - abilityInset
	var below []infoLine
	if own := game.ShadedTextWidth(c.value) + 10; c.value != "" {
		if c.ready == "" && own > space/2 && own+game.ShadedTextWidth(row.text) > space {
			// A long value reads better on its own lines than beside a
			// name squeezed into a few letters.
			ink := c.tint
			if ink == nil {
				ink = overlayText
			}
			below = wrapCatalogInfo(appendAbilityNote(nil, c.value, ink), space)
			c.value = ""
			row.ability = &c
		} else {
			space -= own
		}
	}
	parts := wrapCatalogInfo([]infoLine{row}, space)
	rest := c
	rest.value, rest.ready, rest.more = "", "", true
	for i := 1; i < len(parts); i++ {
		parts[i].ability = &rest
	}
	return append(parts, below...)
}

func (v *viewer) drawMobDetailRow(dst *ebiten.Image, r rect, row infoLine) {
	c := row.ability
	if c == nil {
		drawDetailRow(dst, r, row)
		return
	}
	value, ready := c.columns(r.w)
	ink := color.Color(overlayText)
	if c.legend {
		drawFilledRect(dst, r.x+5, r.y, r.w-14, r.h, overlayInput)
		ink = overlayMuted
	} else if c.move {
		if !c.more {
			drawFilledRect(dst, r.x+6, r.y, r.w-18, 1, overlayBorder)
		}
		ink = overlayAccent
	}
	if c.tint != nil {
		ink = c.tint
	}
	if c.move {
		w := value - abilityInset - game.ShadedTextWidth(c.value) - 10
		v.heading.Draw(dst, row.text, r.x+abilityInset, r.y, w, r.h, row.col)
	} else {
		game.DrawEditorText(dst, row.text, r.x+abilityInset, r.y+3, row.col)
	}
	right := func(text string, x int) {
		if text != "" {
			game.DrawEditorText(dst, text, r.x+x-game.ShadedTextWidth(text), r.y+3, ink)
		}
	}
	right(c.value, value)
	right(c.ready, ready)
}
