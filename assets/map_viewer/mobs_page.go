package main

import (
	"fmt"
	"image/color"
	"sort"
	"strings"

	uitext "ugataima/assets/text"
	"ugataima/internal/config"
	"ugataima/internal/game"
	"ugataima/internal/items"
	"ugataima/internal/monster"
)

// Mobs page: pick a monster, see its full stat sheet, drop table and a live
// animated preview - the game's own AI + renderer via game.MobPreview, so a
// banding mob shows its whole flock patrolling.

// infoLine is one stat-sheet row with its tint (the game's line-color idiom:
// whole lines carry meaning colors - damage red, HP green, resists by school,
// drops by rarity). Header lines render on a filled band (the editor/game
// section-header convention). Shared by every detail sheet (mobs page, saves
// page); rows that show an item carry it for the hover tooltip.
type infoLine struct {
	ability *abilityCells
	text    string
	col     color.Color
	item    *items.Item
	header  bool
	depth   int // nesting depth in the authored-source inspector
}

// appendInfoHeader appends a section-header row, inserting a blank spacer row
// first unless the sheet is empty or already ends blank - THE single place
// encoding the "headers never touch the text above" spacing convention.
func appendInfoHeader(rows []infoLine, format string, args ...any) []infoLine {
	if n := len(rows); n > 0 && rows[n-1].text != "" {
		rows = append(rows, infoLine{col: color.White}) // spacer row (never drawn, but keep col non-nil)
	}
	return append(rows, infoLine{text: fmt.Sprintf(format, args...), col: color.White, header: true})
}

var mobsPage struct {
	preview    *game.MobPreview
	keys       []string // sorted monster keys
	selIdx     int
	scroll     int
	initErr    string
	infoOffset int
	info       []infoLine // flowing stat lines for the selected mob
}

// Meaning tints for the stat sheet (school/rarity tints come from the game).
var (
	mobStatDefault = color.RGBA{215, 215, 225, 255}
	mobStatHeader  = color.RGBA{150, 150, 175, 255}
	mobStatDamage  = color.RGBA{255, 95, 75, 255}
	mobStatHP      = color.RGBA{110, 230, 110, 255}
	mobStatGold    = color.RGBA{255, 210, 80, 255}
)

// ensureMobsPage lazily builds the sandbox and the monster catalog on first
// tab open, so editor startup cost is unchanged and an init failure degrades
// to an on-page message.
func (v *viewer) ensureMobsPage() {
	if mobsPage.preview != nil || mobsPage.initErr != "" {
		return
	}
	defer func() {
		if r := recover(); r != nil {
			mobsPage.initErr = fmt.Sprintf("mob sandbox failed to start: %v", r)
		}
	}()
	p, err := game.NewMobPreview(config.GlobalConfig)
	if err != nil {
		mobsPage.initErr = err.Error()
		return
	}
	mobsPage.preview = p

	keys := make([]string, 0, len(v.monsterCfg.Monsters))
	for k := range v.monsterCfg.Monsters {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		a, b := v.monsterCfg.Monsters[keys[i]], v.monsterCfg.Monsters[keys[j]]
		if a.Level != b.Level {
			return a.Level < b.Level
		}
		return a.Name < b.Name
	})
	mobsPage.keys = keys
	if len(keys) > 0 {
		v.selectMob(0)
		rows := v.mobCatalogRows()
		if i := catalogSelectedRow(rows, v.browser.mobSelection, mobsPage.selIdx); i >= 0 {
			mobsPage.scroll = catalogScrollTo(v.mobCatalogLayout().list, len(rows), i)
		}
	}
}

func (v *viewer) selectMob(idx int) {
	if idx < 0 || idx >= len(mobsPage.keys) {
		return
	}
	mobsPage.selIdx = idx
	mobsPage.infoOffset = 0
	key := mobsPage.keys[idx]
	mobsPage.preview.Select(key)
	var runtime *monster.Monster3D
	if staged := mobsPage.preview.Monsters(); len(staged) > 0 {
		runtime = staged[0]
	}
	def := v.monsterCfg.Monsters[key]
	var tiers []game.ChampionTierSheet
	if def.Champion != "" {
		tiers = mobsPage.preview.ChampionTierSheets(key)
	}
	mobsPage.info = buildMobInfoRuntime(key, def, runtime, tiers, v.cfg.GetTileSize(), game.MonsterCatalogEffectContext(v.cfg))
}

// buildMobInfoRuntime uses a staged monster when available so the editor shows
// effective values after the same setup/mirroring paths the game runs. The
// definition remains the source for authored behavior and loot.
func buildMobInfoRuntime(key string, def monster.MonsterDefinition, runtime *monster.Monster3D, tiers []game.ChampionTierSheet, tileSize float64, contexts ...monster.CombatEffectContext) []infoLine {
	var out []infoLine
	addc := func(col color.Color, format string, args ...any) {
		line := fmt.Sprintf(format, args...)
		// Retain authored nesting as layout data, not whitespace that wrapping
		// discards. Text is wrapped once, at the actual pane width.
		trimmed := strings.TrimLeft(line, " ")
		out = append(out, infoLine{text: trimmed, col: col, depth: (len(line) - len(trimmed)) / 2})
	}
	add := func(format string, args ...any) { addc(mobStatDefault, format, args...) }
	// addRow is a line of the Abilities tab, its name and value in columns.
	addRow := func(name, format string, args ...any) {
		out = append(out, abilityRow(name, fmt.Sprintf(format, args...)))
	}
	addHeader := func(format string, args ...any) {
		out = appendInfoHeader(out, format, args...)
	}

	level, xp := def.Level, def.Experience
	hp, armor, dodge := def.MaxHitPoints, def.ArmorClass, def.PerfectDodge
	damageMin, damageMax, trueDamage := def.DamageMin, def.DamageMax, def.TrueDamage
	cooldownMult := def.AttackCooldownMult
	speed, alertTiles, attackTiles := def.Speed, def.AlertRadius, def.AttackRadius
	rangedTiles := def.RangedAttackRange
	effectDef := def
	resistances := make(map[string]int, len(def.Resistances))
	for school, value := range def.Resistances {
		resistances[school] = value
	}
	if runtime != nil {
		level, xp = runtime.Level, runtime.Experience
		hp, armor, dodge = runtime.MaxHitPoints, runtime.ArmorClass, runtime.PerfectDodge
		damageMin, damageMax, trueDamage = runtime.DamageMin, runtime.DamageMax, runtime.TrueDamage
		cooldownMult = runtime.AttackCooldownMultiplier
		speed = runtime.Speed
		if tileSize > 0 {
			alertTiles = runtime.AlertRadius / tileSize
			attackTiles = runtime.AttackRadius / tileSize
			if runtime.HasRangedAttack() {
				rangedTiles = runtime.GetAttackRangePixels() / tileSize
			}
		}
		effectDef.ProjectileSpell = runtime.ProjectileSpell
		effectDef.ProjectileWeapon = runtime.ProjectileWeapon
		effectDef.DamageMin, effectDef.DamageMax = runtime.DamageMin, runtime.DamageMax
		resistances = make(map[string]int, len(runtime.Resistances))
		for school, value := range runtime.Resistances {
			resistances[school.String()] = value
		}
	}

	addHeader("IDENTITY")
	add("%s  (key: %s)", def.Name, key)
	if kind := def.TypeLine(); kind != "" {
		add("%s", kind)
	}
	if def.Disposition != "" {
		add("Disposition: %s", def.Disposition)
	}
	add("Level %d   XP %d", level, xp)
	if def.ReflectionColor != "" {
		paint := def.ReflectionColor
		if def.ReflectionReach != nil {
			paint += fmt.Sprintf("  (reach x%g)", *def.ReflectionReach)
		}
		add("Elite reflection: %s", paint)
	}
	out = appendChampionTierLines(out, tiers)
	if def.Champion != "" {
		addHeader("CHAMPION")
		if champion := config.GetChampionDefinition(def.Champion); champion != nil {
			race := titleCase(strings.ReplaceAll(champion.Race, "_", " "))
			if cfg := config.GlobalConfig; cfg != nil {
				race = cfg.Characters.Races["human"].Name
				if r, ok := cfg.Characters.Races[champion.Race]; ok {
					race = r.Name
				}
			}
			addRow("Champion", "%s", champion.Name)
			addRow("Class", "%s", titleCase(strings.ReplaceAll(champion.Class, "_", " ")))
			addRow("Race", "%s", race)
			if len(champion.Skills) > 0 {
				addRow("Skills", "%s", strings.Join(champion.Skills, ", "))
			}
			if champion.SpellCastChance > 0 {
				addRow("Spell cast", "%.0f%%", champion.SpellCastChance*100)
				addRow("Spell schools", "%s", strings.Join(champion.SpellSchools, ", "))
			}
			if champion.OpeningSpell != "" {
				addRow("Opening spell", "%s", champion.OpeningSpell)
				if len(champion.OpeningSpellTiers) > 0 {
					addRow("Opening spell tiers", "%s", strings.Join(champion.OpeningSpellTiers, ", "))
				}
			}
			if len(champion.ExtraSpells) > 0 {
				addRow("Extra spells", "%s", strings.Join(champion.ExtraSpells, ", "))
			}
		}
	}

	addHeader("COMBAT")
	addc(mobStatHP, "HP %d", hp)
	add("Armor Class %d", armor)
	if dodge > 0 {
		add("Perfect dodge: %d%%", dodge)
	}
	dmg := config.SpanText(damageMin, damageMax)
	if trueDamage > 0 {
		dmg += fmt.Sprintf(" +%d true", trueDamage)
	}
	if def.HasAttackStats() {
		addc(mobStatDamage, "Damage %s", dmg)
		out = appendAttackTempo(out, def, cooldownMult)
		// AttackRadius is not a ranged monster's melee reach. Combat selects
		// adjacent melee for ordinary ranged actors, but not ranged champions.
		ranged := effectDef.HasProjectile()
		switch {
		case def.Champion != "" && runtime == nil:
			add("Attack reach: tier/loadout-dependent")
		case ranged:
			if effectDef.MeleesAdjacent() {
				add("Melee: adjacent tiles")
			}
			if rangedTiles > 0 {
				add("Ranged attack range: %.1f tiles", rangedTiles)
			} else {
				add("Ranged attack range: resolved in preview")
			}
		case def.Champion != "":
			add("Melee weapon reach: %.1f tiles", attackTiles)
		default:
			add("Melee reach: %.1f tiles", attackTiles)
		}
	} else {
		add("Does not attack")
	}
	add("Speed %.2f   Alert %.0f tiles", speed, alertTiles)
	out = appendTurnBasedMoveLines(out, def, speed)

	// The monster as authored, the behaviour it keeps on every difficulty,
	// then what each raised tier adds.
	native := ""
	if def.Champion == "" {
		native = uitext.Text("challenge.native_stats", hp, dmg)
	}
	out = appendNormalAbilities(out, effectDef, native, contexts...)
	behavior := effectDef.BehaviorLines()

	// Behaviour flags.
	var flags []string
	if def.Banding {
		flags = append(flags, "banding")
	}
	if def.AnimateWhenIdle || def.IdleLoop != nil {
		flags = append(flags, "animated idle")
	}
	if def.Flying {
		flags = append(flags, "flying")
	}
	if def.PassiveUntilHit {
		flags = append(flags, "passive until hit")
	}
	if def.AggroWholeMap {
		flags = append(flags, "aggro whole map")
	}
	if def.WardedByIdols {
		flags = append(flags, "warded by idols")
	}
	if def.WarlordIdol {
		flags = append(flags, "ward idol")
	}
	if len(behavior) > 0 || len(flags) > 0 || def.BandGroup != "" || len(def.Prey) > 0 || def.Arboreal != nil {
		addHeader("BEHAVIOR")
	}
	out = appendEffects(out, behavior, false)
	if len(flags) > 0 {
		addRow("Flags", "%s", strings.Join(flags, ", "))
	}
	if def.BandGroup != "" {
		addRow("Shared aggro group", "%s", def.BandGroup)
	}
	if len(def.Prey) > 0 {
		addRow("Prey", "%s (%.1f tiles)", strings.Join(def.Prey, ", "), def.PreyRadius)
	}
	if a := def.Arboreal; a != nil {
		addRow("Canopy height", "%.1f tiles", a.HeightTiles)
		addRow("Leap", "%.1f tiles", a.JumpRangeTiles)
		addRow("Climb, jump, rest", "%gs, %gs, %gs", a.ClimbSeconds, a.JumpSeconds, a.RestSeconds)
		addRow("Trees", "%s", strings.Join(a.TreeTiles, ", "))
	}
	out = appendCampaignAbilities(out, def, monster.MonsterConfig.CalledByBoss(key))

	// Resistances: one line per school in the school's tint, sorted for a
	// stable sheet.
	immune := def.ImmunityLine()
	if len(resistances) > 0 || immune != "" {
		addHeader("RESISTS")
		if immune != "" {
			add("  %s", immune)
		}
		resKeys := make([]string, 0, len(resistances))
		for r := range resistances {
			resKeys = append(resKeys, r)
		}
		sort.Strings(resKeys)
		for _, r := range resKeys {
			addc(game.SchoolTextColor(r), "  %s %d%%", titleCase(r), resistances[r])
		}
	}

	addHeader("PLACEMENT")
	if len(def.Biomes) > 0 {
		add("Biomes: %s", strings.Join(def.Biomes, ", "))
	}
	if len(def.WalkableTileOverrides) > 0 {
		add("Walkable tile overrides: %s", strings.Join(def.WalkableTileOverrides, ", "))
	}
	add("Letter '%s'   sprite %s   size %.1f", def.Letter, def.Sprite, def.GetSizeGameMultiplier())

	return out
}
