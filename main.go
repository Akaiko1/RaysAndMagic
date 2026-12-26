package main

import (
	"errors"
	"log"
	"os"
	"runtime"

	"ugataima/internal/boot"
	"ugataima/internal/config"
	"ugataima/internal/game"
	"ugataima/internal/gpupref"
	"ugataima/internal/monster"
	"ugataima/internal/quests"
	"ugataima/internal/shadercache"
	"ugataima/internal/sound"
	"ugataima/internal/storage"
	"ugataima/internal/world"

	"github.com/hajimehoshi/ebiten/v2"
)

func main() {
	scenario, err := game.TestScenarioArg(os.Args[1:])
	if err != nil {
		log.Fatal(err)
	}
	if scenario != "" {
		if err := storage.UseTestScenarioDirectory(scenario); err != nil {
			log.Fatal(err)
		}
	}
	shadercache.Initialize()
	if err := game.LoadShaders(); err != nil {
		log.Fatal(err)
	}

	// Shared content configs (also loaded by the map editor).
	cfg, _ := boot.LoadGameData()
	minWindowW, minWindowH := game.MinimumWindowSize()
	if cfg.Display.PreferDiscreteGPUOnWindows {
		if stored, err := gpupref.PreferHighPerformance(); err != nil {
			log.Printf("Warning: could not store the GPU preference: %v", err)
		} else if stored {
			log.Printf("Stored the high-performance GPU preference; Windows applies it from the next launch")
		}
	}

	// Game-only configs.
	config.MustLoadLevelUpConfig("assets/level_up.yaml")

	// Load the data-driven achievement catalog and unlock rules.
	if _, err := config.LoadAchievementConfig("assets/achievements.yaml"); err != nil {
		log.Printf("Warning: Failed to load achievements config: %v", err)
	}

	// Load aggro relationships (which party traits enrage passive monsters)
	monster.MustLoadHatesConfig("assets/hates.yaml")

	// Load quest configuration and initialize quest manager
	questConfig, err := quests.LoadQuestConfig("assets/quests.yaml")
	if err != nil {
		log.Fatalf("Failed to load quest config: %v", err)
	}
	quests.GlobalQuestManager = quests.NewQuestManager(questConfig)
	quests.GlobalQuestManager.InitializeStartingQuests()

	// Tavern rumors: the guide-rail hints shown at every tavern.
	if err := game.LoadRumorConfig("assets/rumors.yaml", quests.GlobalQuestManager); err != nil {
		log.Fatalf("Failed to load rumors: %v", err)
	}

	// Initialize and load world manager
	world.GlobalWorldManager = world.NewWorldManager(cfg)
	if err := world.GlobalWorldManager.LoadMapConfigs("assets/map_configs.yaml"); err != nil {
		log.Fatalf("Failed to load map configs: %v", err)
	}
	if err := game.LoadPartyPortraitMotion("assets/party_portrait_motion.yaml"); err != nil {
		log.Fatalf("Failed to load party portrait motion: %v", err)
	}
	if err := game.LoadCampArt("assets/camp_art.yaml", cfg, world.GlobalWorldManager); err != nil {
		log.Fatalf("Failed to load camp art: %v", err)
	}
	if cfg.World.OpenWorld {
		world.GlobalWorldManager.SetOpenWorldConfig(config.MustLoadOpenWorldConfig("assets/open_world.yaml"))
	}
	if err := world.GlobalWorldManager.LoadAllMaps(); err != nil {
		log.Fatalf("Failed to load maps: %v", err)
	}
	// Story events: the main storyline's full-screen beats.
	if err := game.LoadStoryConfig(game.StoryEventsFile, quests.GlobalQuestManager, world.GlobalWorldManager); err != nil {
		log.Fatalf("Failed to load story events: %v", err)
	}
	if err := game.LoadWatcherConfig("assets/watcher.yaml"); err != nil {
		log.Fatalf("Failed to load the watcher: %v", err)
	}
	// The heroes' talk at rest gates on story events and the captain's lines.
	if err := game.LoadCampTalk(game.CampTalkDir, cfg, quests.GlobalQuestManager, world.GlobalWorldManager); err != nil {
		log.Fatalf("Failed to load camp talk: %v", err)
	}
	audioManager, err := sound.LoadGlobal("assets/audio.yaml", storage.AppSavePath("audio_settings.json"))
	if err != nil {
		if sound.IsCatalogContractError(err) {
			log.Fatalf("Invalid audio catalog: %v", err)
		}
		log.Printf("Warning: Failed to load audio; continuing without sound: %v", err)
	} else {
		validators := []struct {
			name string
			run  func() error
		}{
			{name: "gameplay sounds", run: func() error { return audioManager.ValidateSoundKeys(game.RequiredSoundKeys()) }},
			{name: "magic schools", run: func() error { return audioManager.ValidateSchoolSounds(game.RequiredSoundSchools()) }},
			{name: "ranged weapon categories", run: func() error { return audioManager.ValidateWeaponCategories(game.RequiredWeaponSoundCategories()) }},
			{name: "music biomes", run: func() error { return audioManager.ValidateMusicBiomes(knownMusicBiomes(world.GlobalWorldManager)) }},
			{name: "music bosses", run: func() error { return audioManager.ValidateMusicBosses(knownBosses()) }},
		}
		for _, validator := range validators {
			if err := validator.run(); err != nil {
				audioManager.Close()
				log.Fatalf("Invalid audio catalog contract (%s): %v", validator.name, err)
			}
		}
		defer audioManager.Close()
	}

	// Set window properties from config
	ebiten.SetWindowSizeLimits(minWindowW, minWindowH, -1, -1)
	ebiten.SetWindowSize(cfg.GetScreenWidth(), cfg.GetScreenHeight())
	ebiten.SetWindowTitle(cfg.Display.WindowTitle)
	if cfg.Display.Resizable {
		ebiten.SetWindowResizingMode(ebiten.WindowResizingModeEnabled)
	}
	if cfg.Display.Fullscreen {
		ebiten.SetFullscreen(true)
	}
	disableVsync := runtime.GOOS == "darwin" && cfg.Display.DisableVsyncOnMac
	if disableVsync {
		ebiten.SetVsyncEnabled(false)
	}
	// The configured rate, vsync or not: every duration converts from seconds at
	// GetTPS, so the loop must tick at exactly that rate.
	ebiten.SetTPS(cfg.GetTPS())

	g := game.NewMMGame(cfg)
	g.LoadPlayerProfile()
	defer g.Shutdown()

	if scenario != "" {
		if err := g.ApplyTestScenario("assets/test_scenarios.yaml", scenario); err != nil {
			log.Fatal(err)
		}
	}
	if err := ebiten.RunGame(g); err != nil {
		if errors.Is(err, game.ErrExit) {
			// Clean exit requested from game
			return
		}
		log.Fatal(err)
	}
}

func knownBosses() []string {
	var keys []string
	for key, def := range monster.MonsterConfig.Monsters {
		if def.Boss {
			keys = append(keys, key)
		}
	}
	return keys
}

func knownMusicBiomes(manager *world.WorldManager) []string {
	if manager == nil {
		return nil
	}
	biomes := make([]string, 0, len(manager.Biomes))
	for biome := range manager.Biomes {
		biomes = append(biomes, biome)
	}
	return biomes
}
