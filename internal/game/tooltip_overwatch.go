package game

import (
	uitext "ugataima/assets/text"
	"ugataima/internal/character"
	"ugataima/internal/config"
)

func (ui *UISystem) queueOverwatchTooltip(member *character.MMCharacter, x, y int) {
	chance := config.Skills().Overwatch.ChancePct.At(member.SkillTier(character.SkillOverwatch))
	ui.queueTooltip([]string{
		uitext.Text("ui.overwatch_ready"),
		uitext.Text("ui.overwatch_chances", chance, float64(chance)*config.Skills().Overwatch.AttackChanceScale),
	}, x, y)
}
