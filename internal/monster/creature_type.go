package monster

import (
	"slices"
	"strings"

	uitext "ugataima/assets/text"
	"ugataima/internal/config"
)

// Creature types the code asks about by name (Bind, Turn and Destroy Undead,
// the boss-only formless). What a type is immune to: balance.yaml
// combat.type_immunities.
const (
	TypeUndead   = "undead"
	TypeDragon   = "dragon"
	TypeFormless = "formless"
)

// CanonicalMonsterType is the one spelling every type comparison uses; the
// catalog stores it from load on.
func CanonicalMonsterType(t string) string { return strings.ToLower(strings.TrimSpace(t)) }

// BonusTargets reports whether a bonus_vs selector of a weapon or a card means
// this creature: by its display name, its key or its type, in any case.
func BonusTargets(selector, name, key, creatureType string) bool {
	return selector != "" && (strings.EqualFold(selector, name) ||
		strings.EqualFold(selector, key) || strings.EqualFold(selector, creatureType))
}

// TypeLine names the creature type, for spells and bonuses that ask about it;
// "" for a creature without one.
func (d MonsterDefinition) TypeLine() string {
	switch {
	case d.Type == "":
		return ""
	case d.Boss:
		return uitext.Text("monster.type_boss", uitext.Capitalize(d.Type))
	}
	return uitext.Text("monster.type", uitext.Capitalize(d.Type))
}

// BeyondHold: a boss and a creature that never walks (a fixed gun, an idol) are
// never taken under the party's will, by a spell or by Dark Elf Binding.
func (m *Monster3D) BeyondHold() bool { return m.IsBoss() || m.IsStationary() }

// ImmunityLine names the effects the creature never takes, by its type or
// because it is beyond hold; "" for none.
func (d MonsterDefinition) ImmunityLine() string {
	effects := slices.Clone(config.Balance().Combat.TypeImmunities[d.Type])
	if (&Monster3D{Boss: d.Boss, Speed: d.Speed}).BeyondHold() {
		for _, hold := range config.HoldEffects {
			if !slices.Contains(effects, hold) {
				effects = append(effects, hold)
			}
		}
	}
	if len(effects) == 0 {
		return ""
	}
	return uitext.Text("monster.immune_to", strings.ReplaceAll(strings.Join(effects, ", "), "_", " "))
}
