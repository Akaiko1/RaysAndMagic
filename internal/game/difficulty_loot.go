package game

import (
	"fmt"

	"ugataima/internal/config"
	"ugataima/internal/items"
	"ugataima/internal/monster"
)

// rollDifficultyLoot rolls the relics a credited kill leaves on this campaign's
// difficulty. They keep their own chance: an elite gets no second one here, or
// it would pass relic_drop_cap.
func (g *MMGame) rollDifficultyLoot(m *monster.Monster3D) []items.Item {
	if !killOfCampaign(m) {
		return nil
	}
	return rollLootEntries(config.DifficultyDrops(g.CampaignDifficulty(), m.Key), 0)
}

// validateDifficultyDrops gives every difficulty relic a kill that leaves it: a
// known enemy, within the limit of its kind. Travellers, wildlife and fish are
// no enemies of the campaign (killOfCampaign).
func validateDifficultyDrops() error {
	listed := map[string]bool{}
	for _, d := range config.Difficulties {
		for _, drop := range config.GlobalLoots.DifficultyLoot[d] {
			def, ok := monster.MonsterConfig.Monsters[drop.Monster]
			if !ok || def.IsAmbient() {
				return fmt.Errorf("difficulty_loot.%s %q: no enemy %q to leave it", d, drop.Item, drop.Monster)
			}
			limit, key := config.GlobalLoots.RelicDropCap, "relic_drop_cap"
			if def.Boss {
				limit, key = config.GlobalLoots.BossDropCaps.Item, "boss_drop_caps.item"
			}
			if drop.Chance > limit {
				return fmt.Errorf("difficulty_loot.%s %q: chance %g is above %s %g", d, drop.Item, drop.Chance, key, limit)
			}
			listed[drop.Item] = true
		}
	}
	for _, key := range sortedMapKeys(config.GlobalItems.Items) {
		if config.GlobalItems.Items[key].DifficultyRelic() && !listed[key] {
			return fmt.Errorf("item %q is a difficulty relic, but difficulty_loot in loots.yaml gives it to no monster", key)
		}
	}
	return nil
}
