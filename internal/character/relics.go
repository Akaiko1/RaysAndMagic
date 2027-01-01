package character

import "ugataima/internal/config"

// RelicPowers resolves one effect per kind, even with two copies of a ring.
// Ordinary loadouts need no map.
func (c *MMCharacter) RelicPowers() (out map[config.PowerKind]*config.ItemDefinitionConfig) {
	c.EachRelicPower(func(d *config.ItemDefinitionConfig) {
		if out == nil {
			out = make(map[config.PowerKind]*config.ItemDefinitionConfig)
		}
		out[d.RelicPower.Kind] = d
	})
	return
}

// EachRelicPower visits the worn items that hold a power, for the checks of
// every frame.
func (c *MMCharacter) EachRelicPower(visit func(*config.ItemDefinitionConfig)) {
	c.forEachEquippedItemDefinition(func(d *config.ItemDefinitionConfig) {
		if d.RelicPower != nil {
			visit(d)
		}
	})
}

// WornPower is for a single event (a rescue, a party shot or a badge).
func (c *MMCharacter) WornPower(kind config.PowerKind) (found *config.ItemDefinitionConfig) {
	c.EachRelicPower(func(d *config.ItemDefinitionConfig) {
		if d.RelicPower.Kind == kind {
			found = d
		}
	})
	return
}
