package game

import (
	"fmt"

	"ugataima/internal/config"
)

// Spell materials are selected by graphics.projectile_fx in spells.yaml.
// Every entry owns its silhouette; side and end-on views share one shader.

// spellFxStyleKinds maps graphics.projectile_fx to its material silhouette.
var spellFxStyleKinds = map[string]int{
	"fireball":      spellFireball,
	"lightning":     spellLightning,
	"harm":          spellHarm,
	"psyshock":      spellPsyshock,
	"starburst":     spellStarburst,
	"disintegrate":  spellDisintegrate,
	"ray_of_light":  spellLight,
	"rock":          spellRock,
	"stone_bud":     spellStoneBud,
	"swarm":         spellSwarm,
	"ice_shard":     spellIce,
	"fire_dart":     spellFireDart,
	"sparks":        spellSparks,
	"shadow_bolt":   spellShadow,
	"void_needle":   spellVoidNeedle,
	"shackle":       spellShackle,
	"charm_bloom":   spellCharm,
	"psi_lance":     spellPsiLance,
	"lash":          spellLash,
	"acid_burst":    spellAcid,
	"flying_fist":   spellFlyingFist,
	"shrapmetal":    spellShrapmetal,
	"soul_wisp":     spellSoulWisp,
	"prismatic_ray": spellPrismaticRay,
}

// validateProjectileFxStyles fails fast on a projectile_fx naming a style with
// no renderer, or an effect that cannot be driven by this spell.
func validateProjectileFxStyles() {
	if c := config.GlobalTechniques; c != nil {
		for _, d := range c.Techniques {
			if d.Visual != "" && spellWorldStyles[d.Visual].technique != d.Kind {
				panic(fmt.Sprintf("%s: technique %q: visual %q is incompatible with kind %q", config.TechniquesPath, d.Key, d.Visual, d.Kind))
			}
		}
	}
	if config.GlobalSpells == nil {
		return
	}
	for key, def := range config.GlobalSpells.Spells {
		if err := validateSpellArt(def); err != nil {
			panic(fmt.Sprintf("assets/spells.yaml: spell %q: %v", key, err))
		}
	}
}

// validateSpellArt checks that everything the spell names to be drawn has a
// renderer, and that the spell delivers what that renderer needs.
func validateSpellArt(def *config.SpellDefinitionConfig) error {
	art := def.Graphics
	if art == nil {
		art = &config.ProjectileRenderConfig{} // a mechanic can still demand its own art
	}
	if style := art.WorldFx; style != "" {
		entry, ok := spellWorldStyles[style]
		valid := ok && entry.mechanic != "" && def.Mechanic != nil && entry.mechanic == string(def.Mechanic.Kind)
		if entry.accept != nil {
			valid = entry.accept(def)
		}
		if !valid {
			return fmt.Errorf("incompatible world_fx %q", style)
		}
	}
	if flights := art.TargetFlights; flights != nil && flights.ProjectileFx != "" {
		kind, ok := spellFxStyleKinds[flights.ProjectileFx]
		if !ok || kind == spellPrismaticRay && flights.ReturnToParty || kind == spellSoulWisp && !flights.ReturnToParty {
			return fmt.Errorf("target_flights.projectile_fx %q is unknown or cannot fly with return_to_party %t", flights.ProjectileFx, flights.ReturnToParty)
		}
	}
	overlay, known := castOverlayStyles[art.CastOverlay]
	if (known && overlay.material == castStyleBeacon) != (def.Mechanic != nil && def.Mechanic.Kind == config.MechanicVvoidBeacon) {
		return fmt.Errorf("cast_overlay vvoid_beacon goes with the waypoint mechanic, and the mechanic with it")
	}
	if style := art.CastOverlay; style != "" {
		if !known {
			return fmt.Errorf("unknown cast_overlay style %q", style)
		}
		if def.IsProjectile() && (def.Mechanic == nil || def.Mechanic.Kind != config.MechanicShrapmetal) {
			return fmt.Errorf("cast_overlay requires a non-projectile spell or shrapmetal")
		}
		if overlay.card != castCardNone && art.CastOverlayScale != 0 {
			return fmt.Errorf("cast_overlay_scale: %q is sized by the party cards", style)
		}
		if overlay.weapon != (art.CastOverlayWeapon != "") {
			return fmt.Errorf("cast_overlay_weapon is required exactly for weapon enchantment overlays")
		}
	} else if art.CastOverlayWeapon != "" {
		return fmt.Errorf("cast_overlay_weapon needs a weapon enchantment overlay")
	}
	if style := art.ProjectileFx; style != "" {
		kind, ok := spellFxStyleKinds[style]
		if !ok || kind == spellSoulWisp || kind == spellPrismaticRay {
			return fmt.Errorf("unknown projectile_fx style %q", style)
		}
		if (kind == spellStarburst) != (def.Starfall != nil) || (kind == spellStoneBud) != (def.MortarRangeTiles > 0) {
			return fmt.Errorf("projectile_fx starburst goes with starfall and stone_bud with mortar_range_tiles, got %q", style)
		}
		// A control takes hold of its target (controlContact) instead of
		// bursting on it, so the two need materials of their own.
		control := spellWorldStyles[style].material == actorSpellControl
		if control != (def.BindUndead || def.Pacify) || control && !def.DealsNoDamage {
			return fmt.Errorf("projectile_fx %q: a control material goes with bind_undead or pacify and deals_no_damage, and they with it", style)
		}
	}
	if style := art.NovaFx; style != "" {
		if _, ok := novaFxSpawn[style]; !ok {
			return fmt.Errorf("unknown nova_fx style %q", style)
		}
	}
	return nil
}
