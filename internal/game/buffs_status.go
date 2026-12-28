package game

import (
	"fmt"
	"strings"

	"ugataima/internal/config"
	"ugataima/internal/graphics"
	"ugataima/internal/spells"
)

// BuffStatus is one party buff on the HUD status bar. ID is the buff's source
// id: a spell, config.TechniqueID, config.CrateID or a draught item key.
type BuffStatus struct {
	ID          string
	Icon        string
	Fallback    string
	Label       string
	Duration    int
	MaxDuration int
}

func (g *MMGame) setBuffStatus(id string, duration int) {
	if duration == 0 {
		return
	}
	var iconToken, label string
	if d := config.TechniqueFromID(id); d != nil {
		iconToken, label = d.Key, d.Name
	}
	if def, err := spells.GetSpellDefinitionByID(spells.SpellID(id)); err == nil {
		iconToken, label = def.StatusIcon, def.Name
	} else if def, ok := config.GetItemDefinition(id); ok && def.HasTimedBuff() {
		iconToken, label = def.StatusIcon, def.Name
	}
	if b := config.CrateBuff(id); b != nil {
		iconToken, label = b.StatusIcon, b.Name
	}
	if iconToken == "" {
		return
	}
	if g.buffStatuses == nil {
		g.buffStatuses = make(map[string]*BuffStatus)
	}
	icon, fallback := g.resolveStatusIconSprite(iconToken)
	status, exists := g.buffStatuses[id]
	if !exists {
		status = &BuffStatus{ID: id}
		g.buffStatuses[id] = status
	}
	status.Icon = icon
	status.Fallback = fallback
	status.Label = label
	status.Duration = duration
	status.MaxDuration = duration
}

func (g *MMGame) updateBuffStatus(id string, duration int, active bool) {
	if !active || duration == 0 {
		if g.buffStatuses != nil {
			delete(g.buffStatuses, id)
		}
		return
	}
	if g.buffStatuses == nil {
		g.setBuffStatus(id, duration)
		return
	}
	status, exists := g.buffStatuses[id]
	if !exists {
		g.setBuffStatus(id, duration)
		return
	}
	status.Duration = duration
	if duration > status.MaxDuration {
		status.MaxDuration = duration
	}
}

// resolveStatusIconSprite picks the HUD status-bar icon for a token
// (statusIconSprite), a content icon without its frame, and the text label for
// a token without a picture.
func (g *MMGame) resolveStatusIconSprite(token string) (icon, fallback string) {
	_, fallback = resolveStatusIcon(token)
	icon, framed := statusIconSprite(token, g.sprites.HasSprite)
	if framed {
		icon = g.sprites.HUDIconName(icon)
	}
	return icon, fallback
}

const statusIconPrefix = "status_"

// statusIconSprite is the picture shown for a token: that of an old name (bless,
// torch), a technique's icon, the badge status_<token>, a spell's icon, an
// item's, and else the sprite of the token's own name. framed: an icon with a
// content frame.
func statusIconSprite(token string, has func(string) bool) (name string, framed bool) {
	if icon, _ := resolveStatusIcon(token); icon != token {
		return icon, false // known legacy token, already mapped to a status_* sprite
	}
	if d := config.Technique(token); d != nil && has(d.Icon) {
		return d.Icon, true
	}
	if status := statusIconPrefix + token; has(status) {
		return status, false
	}
	// An ITEM-backed buff (a draught) shows its own bottle: without this the
	// only match left was a spell icon, so a fire-resist potion sat in the
	// status bar wearing the Fire Shield spell's icon.
	for _, prefix := range []string{config.SpellIconPrefix, config.ItemIconPrefix} {
		if icon := prefix + token; has(icon) {
			return icon, true
		}
	}
	return token, false
}

// StatusIconTokens lists the tokens to choose a picture by: every status badge,
// technique, spell and item by its key, and the old names.
func StatusIconTokens(sprites *graphics.SpriteManager) []string {
	tokens := map[string]bool{}
	for token := range namedStatusIcons {
		tokens[token] = true
	}
	if config.GlobalTechniques != nil {
		for i := range config.GlobalTechniques.Techniques {
			if t := &config.GlobalTechniques.Techniques[i]; sprites.HasSprite(t.Icon) {
				tokens[t.Key] = true
			}
		}
	}
	for _, prefix := range []string{statusIconPrefix, config.SpellIconPrefix, config.ItemIconPrefix} {
		for _, name := range sprites.SpriteNamesWithPrefix(prefix) {
			tokens[strings.TrimPrefix(name, prefix)] = true
		}
	}
	return sortedMapKeys(tokens)
}

// validateCrateIcons fails on a container buff whose icon has no picture.
func validateCrateIcons(has func(string) bool) error {
	if config.GlobalLoots == nil {
		return nil
	}
	for _, key := range sortedMapKeys(config.GlobalLoots.Crates) {
		if buff := config.GlobalLoots.Crates[key].Buff; buff != nil {
			if icon, _ := statusIconSprite(buff.StatusIcon, has); !has(icon) {
				return fmt.Errorf("crate %q: status_icon %q not found under assets/sprites", key, buff.StatusIcon)
			}
		}
	}
	return nil
}

func resolveStatusIcon(token string) (string, string) {
	if named, ok := namedStatusIcons[token]; ok {
		return named[0], named[1]
	}
	return token, token
}

// namedStatusIcons are the tokens with a badge and a short label of their own.
var namedStatusIcons = map[string][2]string{
	"torch":           {"status_torch_light", "TL"},
	"eye":             {"status_wizard_eye", "WE"},
	"water_walk":      {"status_walk_on_water", "WW"},
	"water_breathing": {"status_water_breathing", "WB"},
	"bless":           {"status_bless", "BL"},
}
