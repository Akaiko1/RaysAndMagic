// Package boot is the single startup sequence for every binary that consumes
// the game's content configs (game, map editor). Load order is dependency
// order: item/weapon defs before bridges, tile manager before monsters and
// map loading, spells before NPCs.
package boot

import (
	"log"
	uitext "ugataima/assets/text"

	"ugataima/internal/bridge"
	"ugataima/internal/character"
	"ugataima/internal/config"
	"ugataima/internal/game"
	"ugataima/internal/monster"
	"ugataima/internal/spritecatalog"
	"ugataima/internal/storage"
	"ugataima/internal/world"
)

// LoadGameData resolves the runtime working directory and fail-fast loads the
// shared content configs. Binary-specific configs (quests, level-up choices,
// maps) stay with their binary's main.
func LoadGameData() (*config.Config, *monster.MonsterYAMLConfig) {
	if err := storage.EnsureRuntimeCWD(); err != nil {
		log.Fatalf("Runtime data: %v", err)
	}
	if err := uitext.LoadDirectory("assets/text"); err != nil {
		log.Fatalf("UI text: %v", err)
	}

	cfg := config.MustLoadConfig("config.yaml")
	if err := config.LoadBalance(config.BalancePath); err != nil {
		log.Fatalf("Balance: %v", err)
	}
	if err := config.LoadSkills(config.SkillsPath); err != nil {
		log.Fatalf("Skills: %v", err)
	}
	// Statuses first: every catalog below validates its durations against them.
	config.MustLoadStatuses("assets/statuses.yaml")
	config.MustLoadSpellConfig("assets/spells.yaml")
	config.MustLoadWeaponConfig("assets/weapons.yaml")
	if err := config.ValidateWeaponSpellReferences(config.GlobalWeapons, config.GlobalSpells); err != nil {
		log.Fatalf("Weapon spells: %v", err)
	}
	config.MustLoadItemConfig("assets/items.yaml")
	if err := config.ValidateDeviceSpellReferences(config.GlobalItems, config.GlobalSpells); err != nil {
		log.Fatalf("Device actions: %v", err)
	}
	if err := config.ValidateClassItems(cfg); err != nil {
		log.Fatalf("Class supplies: %v", err)
	}
	if _, err := config.LoadAlchemyConfig("assets/alchemy_recipes.yaml"); err != nil {
		log.Fatalf("Alchemy: %v", err)
	}
	if _, err := config.LoadAlchemySpawns("assets/alchemy_spawns.yaml"); err != nil {
		log.Fatalf("Alchemy spawns: %v", err)
	}
	config.MustLoadLootTables("assets/loots.yaml")
	if err := config.LoadEcology("assets/ecology.yaml"); err != nil {
		log.Fatalf("Ecology: %v", err)
	}

	bridge.SetupWeaponBridge()
	bridge.SetupItemBridge()

	world.GlobalTileManager = world.NewTileManager(cfg.Graphics.SizeClasses)
	if err := world.GlobalTileManager.LoadTileConfig("assets/tiles.yaml"); err != nil {
		log.Fatalf("Failed to load tile config: %v", err)
	}
	if err := world.GlobalTileManager.LoadSpecialTileConfig("assets/special_tiles.yaml"); err != nil {
		log.Fatalf("Failed to load special tile config: %v", err)
	}

	config.MustLoadTrapConfig("assets/traps.yaml")
	if err := config.LoadTechniques(config.TechniquesPath); err != nil {
		log.Fatalf("Techniques: %v", err)
	}
	if err := config.LoadIconFrames("assets/icon_frames.yaml"); err != nil {
		log.Fatalf("Icon frames: %v", err)
	}
	if err := config.LoadStackBadges("assets/stack_badges.yaml"); err != nil {
		log.Fatalf("Stack badges: %v", err)
	}
	if err := config.ValidateStackBadges(config.GlobalWeapons); err != nil {
		log.Fatalf("Stack badges: %v", err)
	}
	monster.SetSizeClassHeights(cfg.Graphics.SizeClasses)
	if err := monster.ValidateSizeClassHeights(); err != nil {
		log.Fatalf("Size class config: %v", err)
	}
	monsterCfg := monster.MustLoadMonsterConfig("assets/monsters.yaml")
	if err := monster.ValidateCatalogReferences(monsterCfg, cfg); err != nil {
		log.Fatalf("Monster catalog links: %v", err)
	}
	character.MustLoadNPCConfig("assets/npcs.yaml")
	spritePaths, _ := spritecatalog.BuildIndex()
	if err := game.ValidateMonsterIdleSheets(monsterCfg, spritePaths); err != nil {
		log.Fatalf("Monster idle sheets: %v", err)
	}
	if err := game.LoadWorldAtlas("assets/world_atlas.yaml", spritePaths); err != nil {
		log.Fatalf("World atlas: %v", err)
	}
	if err := character.ValidateAlchemyTradeMaterials(config.GlobalAlchemy, character.NPCConfigInstance); err != nil {
		log.Fatalf("Alchemy materials: %v", err)
	}
	if err := character.ValidateAlchemyFamilies(); err != nil {
		log.Fatalf("Alchemy families: %v", err)
	}
	if err := character.ValidateSkillWeapons(); err != nil {
		log.Fatalf("Skill weapons: %v", err)
	}
	if err := character.ValidateRaceSkills(cfg); err != nil {
		log.Fatalf("Race skills: %v", err)
	}
	if err := character.ValidateHeroPitches(cfg); err != nil {
		log.Fatalf("Hero pitches: %v", err)
	}
	if err := character.ValidateRoster(cfg); err != nil {
		log.Fatalf("Roster: %v", err)
	}
	if err := character.ValidateTechniqueBooks(cfg); err != nil {
		log.Fatalf("Technique books: %v", err)
	}
	config.MustLoadChampionConfig("assets/champions.yaml")
	var mechanicsErr error
	config.GlobalBossMechanics, mechanicsErr = config.ReadBossMechanics(config.BossMechanicsPath)
	if mechanicsErr != nil {
		log.Fatalf("Boss mechanics: %v", mechanicsErr)
	}

	// Build every champion once so a bad class/skill/equipment key fails loud at
	// startup instead of mid-combat (needs the class, weapon and item catalogs
	// loaded above).
	if err := game.PrimeChampions(cfg); err != nil {
		log.Fatalf("Champion build: %v", err)
	}
	// Fail fast on champion/monster link integrity: a monster naming an unknown
	// champion, a champion no monster carries (the duel roller would dead-end on
	// it), two monsters sharing one build (ambiguous duel identity), and a tier
	// HP above the mob's authored ceiling (the champion would spawn wounded).
	links := map[string]string{}
	for key, def := range monsterCfg.Monsters {
		if def.Champion == "" {
			continue
		}
		if config.GetChampionDefinition(def.Champion) == nil {
			log.Fatalf("monster %q references unknown champion %q", key, def.Champion)
		}
		if prev, dup := links[def.Champion]; dup {
			log.Fatalf("champion %q is carried by both %q and %q - one mob per build", def.Champion, prev, key)
		}
		links[def.Champion] = key
		if config.GlobalChampionConfig != nil {
			for tierName, tier := range config.GlobalChampionConfig.Tiers {
				if tier != nil && tier.HP > def.MaxHitPoints {
					log.Fatalf("champion mob %q max_hit_points %d is below tier %q hp %d - it would spawn wounded", key, def.MaxHitPoints, tierName, tier.HP)
				}
			}
		}
	}
	for _, championKey := range config.ChampionKeys() {
		if _, ok := links[championKey]; !ok {
			log.Fatalf("champion %q has no monsters.yaml mob carrying it (champion: %s)", championKey, championKey)
		}
	}

	for key, npc := range character.NPCConfigInstance.NPCs {
		validateDuelChoices(key, npc.Dialogue, monsterCfg)
	}
	if err := game.ValidateNPCRenderCategories(character.NPCConfigInstance.NPCs); err != nil {
		log.Fatalf("%v", err)
	}
	if err := game.ValidateNPCVisualSizes(character.NPCConfigInstance.NPCs, cfg.Graphics.SizeClasses); err != nil {
		log.Fatalf("%v", err)
	}
	if err := game.ValidateNPCCommerce(character.NPCConfigInstance.NPCs); err != nil {
		log.Fatalf("%v", err)
	}
	if err := game.ValidateDoorNPCs(character.NPCConfigInstance.NPCs); err != nil {
		log.Fatalf("%v", err)
	}

	return cfg, monsterCfg
}

// validateDuelChoices fails fast on a start_arena_duel choice naming an
// unknown difficulty tier, and requires at least one champion-linked monster
// to exist (the duel rolls a random champion from the registry). Walks the
// nested choice tree.
func validateDuelChoices(npcKey string, dlg *character.NPCDialogue, monsterCfg *monster.MonsterYAMLConfig) {
	if dlg == nil {
		return
	}
	var walk func(choices []*character.NPCDialogueChoice)
	walk = func(choices []*character.NPCDialogueChoice) {
		for _, c := range choices {
			if c == nil {
				continue
			}
			if c.Action == "start_arena_duel" {
				if config.GetChampionTier(c.Tier) == nil {
					log.Fatalf("NPC %q: start_arena_duel choice %q has unknown tier %q", npcKey, c.Text, c.Tier)
				}
				found := false
				for _, def := range monsterCfg.Monsters {
					if def.Champion != "" {
						found = true
						break
					}
				}
				if !found {
					log.Fatalf("NPC %q: start_arena_duel but no monster carries a champion build", npcKey)
				}
			}
			walk(c.Choices)
		}
	}
	walk(dlg.Choices)
}
