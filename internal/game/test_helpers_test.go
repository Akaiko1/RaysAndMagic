package game

import (
	"maps"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/hajimehoshi/ebiten/v2"

	"ugataima/internal/bridge"
	"ugataima/internal/character"
	"ugataima/internal/collision"
	"ugataima/internal/config"
	"ugataima/internal/monster"
	"ugataima/internal/world"
)

// testTileSizeClasses is the game's own visual size table, read from the
// shipped config.yaml: every test world draws its props at game size. A
// uniform table once made the city fountain half its height in scratch
// captures, which hid a real occlusion bug. Each caller gets its own copy.
func testTileSizeClasses() map[string]float64 {
	return maps.Clone(shippedTileSizeClasses())
}

// testRepoRoot is the repository root, resolved before any test changes directory.
var testRepoRoot = func() string {
	root, err := filepath.Abs("../..")
	if err != nil {
		panic(err)
	}
	return root
}()

// testRepoPath resolves a repository-relative path without a working-directory lookup.
func testRepoPath(rel string) string { return filepath.Join(testRepoRoot, rel) }

var shippedTileSizeClasses = sync.OnceValue(func() map[string]float64 {
	// The loader publishes what it loads as the global config: put the
	// caller's back.
	previous := config.GlobalConfig
	cfg, err := config.LoadConfig(testRepoPath("config.yaml"))
	config.GlobalConfig = previous
	if err != nil {
		panic(err)
	}
	return cfg.Graphics.SizeClasses
})

// Shared fixtures for internal/game tests. Keep scenario-specific setup next to
// its test; only reusable game, world, party, and champion setup belongs here.
func loadTestConfig(t testing.TB) *config.Config {
	t.Helper()

	cfg := testConfigCatalog(t, testRepoPath("config.yaml"))
	config.GlobalConfig = cfg
	config.GlobalSpells = testSpellCatalog(t, testRepoPath("assets/spells.yaml"))
	if _, err := config.LoadWeaponConfig("../../assets/weapons.yaml"); err != nil {
		t.Fatalf("load weapons: %v", err)
	}
	if _, err := config.LoadItemConfig("../../assets/items.yaml"); err != nil {
		t.Fatalf("load items: %v", err)
	}
	config.GlobalTechniques = testTechniqueCatalog(t, testRepoPath("assets/techniques.yaml"))
	config.GlobalAlchemy = testAlchemyCatalog(t, testRepoPath("assets/alchemy_recipes.yaml"))
	bridge.SetupWeaponBridge()
	bridge.SetupItemBridge()
	config.GlobalTrapConfig = testTrapCatalog(t, testRepoPath("assets/traps.yaml"))
	loadTestMonsters(t, cfg)
	return cfg
}

// loadTestMonsters installs the shipped monster catalog, sized by cfg.
func loadTestMonsters(t testing.TB, cfg *config.Config) {
	t.Helper()
	monster.SetSizeClassHeights(cfg.Graphics.SizeClasses)
	monster.MonsterConfig = testMonsterCatalog(t, testRepoPath("assets/monsters.yaml"))
}

// setTestWorldManager isolates tests from the process-wide world registry.
// Tests built around MMGame.world should pass nil; integration-style tests can
// install their own manager without leaking it into whichever test runs next.
func setTestWorldManager(t *testing.T, manager *world.WorldManager) {
	t.Helper()
	previous := world.GlobalWorldManager
	world.GlobalWorldManager = manager
	t.Cleanup(func() {
		world.GlobalWorldManager = previous
	})
}

// catalogMonsterKeys lists every loaded monster key in a stable order.
func catalogMonsterKeys() []string {
	return slices.Sorted(maps.Keys(monster.MonsterConfig.Monsters))
}

func newTestWorld(cfg *config.Config) *world.World3D {
	return newTestWorldSized(cfg, 2, 2)
}

func newTestWorldSized(cfg *config.Config, width, height int) *world.World3D {
	w := world.NewWorld3D(cfg)
	w.Width = width
	w.Height = height
	w.Tiles = make([][]world.TileType3D, w.Height)
	for y := range w.Tiles {
		w.Tiles[y] = make([]world.TileType3D, w.Width)
		for x := range w.Tiles[y] {
			w.Tiles[y][x] = world.TileEmpty
		}
	}
	return w
}

func newTestGame(cfg *config.Config, w *world.World3D) *MMGame {
	game := &MMGame{
		config: cfg,
		world:  w,
		party:  character.NewParty(cfg),
		camera: &FirstPersonCamera{
			X: 64, Y: 64, Angle: 1.25,
			FOV: squareProjectionFOV(cfg.GetScreenWidth(), cfg.GetScreenHeight()),
		},
		skyImg:           ebiten.NewImage(2, 2),
		collisionSystem:  collision.NewCollisionSystem(w, float64(cfg.World.TileSize)),
		sessionStartTime: time.Now(),
	}
	stripNewClassSkillsForLegacyFixtures(game.party)
	game.collisionSystem.RegisterEntity(newPlayerCollisionEntity(game.camera.X, game.camera.Y))
	return game
}

// Most legacy combat tests use the starting roster as neutral stat fixtures,
// not as class-integration subjects. Keep their old baseline stable; dedicated
// tests add and exercise each new class skill explicitly.
func stripNewClassSkillsForLegacyFixtures(party *character.Party) {
	if party == nil {
		return
	}
	newSkills := []character.SkillType{
		character.SkillBlaster,
		character.SkillElementalMastery,
		character.SkillAnimalBonding,
		character.SkillSacrifice,
		character.SkillImpenetrableDefense,
		character.SkillLockpicking,
		character.SkillNaturalHealer,
	}
	for _, roster := range [][]*character.MMCharacter{party.Members, party.Reserve, party.Captive} {
		for _, member := range roster {
			if member == nil {
				continue
			}
			for _, skill := range newSkills {
				delete(member.Skills, skill)
			}
		}
	}
}

func tbBehaviorGame(t *testing.T, width, height int) (*MMGame, *GameLoop, float64) {
	t.Helper()
	cfg := loadTestConfig(t)
	game := newTestGame(cfg, newTestWorldSized(cfg, width, height))
	game.turnBasedMode = true
	game.combat = NewCombatSystem(game)
	for _, c := range game.party.Members {
		c.Luck = 0
	}
	return game, &GameLoop{game: game}, float64(cfg.GetTileSize())
}

// useShippedTiles gives the test both shipped tile catalogs, as the game boots
// them, and puts back what stood before. Safe before and after a t.Chdir.
func useShippedTiles(t *testing.T) *world.TileManager {
	t.Helper()
	previous := world.GlobalTileManager
	t.Cleanup(func() { world.GlobalTileManager = previous })
	tm := world.NewTileManager(testTileSizeClasses())
	if err := tm.LoadTileConfig(testRepoPath("assets/tiles.yaml")); err != nil {
		t.Fatalf("load tiles: %v", err)
	}
	if err := tm.LoadSpecialTileConfig(testRepoPath("assets/special_tiles.yaml")); err != nil {
		t.Fatalf("load special tiles: %v", err)
	}
	world.GlobalTileManager = tm
	return tm
}

// summonTileWorld is the harness for anything that SPAWNS or MOVES allies: it
// primes the tile manager the free-tile search needs, and the world is roomy
// enough to park an ally a dozen tiles out and still be INSIDE the map (out of
// bounds reads as blocked and opaque, which breaks line of sight and makes an
// ally close in for the wrong reason - it hid a broken follow rule once).
func summonTileWorld(t *testing.T) (*MMGame, float64) {
	t.Helper()
	useShippedTiles(t)
	game, _, ts := tbBehaviorGame(t, 40, 40)
	placePlayerAtTile(game, 8, 10, ts)
	return game, ts
}

// inGameQuickSlotBarLayout is row I of the in-game quick bar, as the action
// rail lays it out, and whether the bar shows.
func inGameQuickSlotBarLayout(g *MMGame) (layoutRect, bool) {
	layout, visible := inGameActionBarLayout(g)
	return layout.quick, visible && layout.hasQuick
}

func placePlayerAtTile(game *MMGame, tx, ty int, tileSize float64) {
	game.camera.X = float64(tx)*tileSize + tileSize/2
	game.camera.Y = float64(ty)*tileSize + tileSize/2
	game.collisionSystem.UpdateEntity("player", game.camera.X, game.camera.Y)
}

func runOneMonsterTurn(game *MMGame, gl *GameLoop) {
	game.currentTurn = 1
	game.monsterTurnResolved = false
	gl.updateMonstersTurnBased()
}

func primeTestChampions(t *testing.T, g *MMGame) {
	t.Helper()
	monster.MustLoadMonsterConfig("../../assets/monsters.yaml")
	if _, err := config.LoadChampionConfig("../../assets/champions.yaml"); err != nil {
		t.Fatalf("load champions: %v", err)
	}
	championTemplates = map[string]*character.MMCharacter{}
	if err := PrimeChampions(g.config); err != nil {
		t.Fatalf("prime champions: %v", err)
	}
}

func fillTestParty(t *testing.T, g *MMGame) {
	t.Helper()
	class, ok := character.ClassFromKey("knight")
	if !ok {
		t.Fatal("knight class missing")
	}
	g.party.Members = g.party.Members[:0]
	for i := 0; i < 4; i++ {
		ch := character.CreateCharacter("T", class, g.config)
		ch.HitPoints = ch.MaxHitPoints
		g.party.Members = append(g.party.Members, ch)
	}
	stripNewClassSkillsForLegacyFixtures(g.party)
}

// tickZoneSpellOnce fires exactly one tick of every live cell of a spell, through
// the production billing path.
func tickZoneSpellOnce(cs *CombatSystem, spellID string) {
	cs.game.ensurePersistentDamageZoneFieldIDs()
	var firing []firingZoneCell
	for i := range cs.game.persistentDamageZones {
		if z := &cs.game.persistentDamageZones[i]; z.SpellID == spellID && z.FramesLeft > 0 {
			firing = append(firing, firingZoneCell{cell: *z, ticks: 1})
		}
	}
	cs.billZoneTicks(firing)
}
