package game

import (
	"bytes"
	"encoding/json"
	"fmt"
	"image"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"

	"ugataima/internal/config"
	"ugataima/internal/graphics"
	"ugataima/internal/monster"
	"ugataima/internal/strictyaml"
	"ugataima/internal/testutil"
)

// Only immutable SHIPPED fixture inputs are cached. Every fixture gets a deep
// copy; the cached prototype is never installed as a mutable process global.
// Loaders that publish private indexes (items, weapons, level-up) keep running
// for every fixture; testDecodes below spares them only the YAML parse.
var (
	testConfigCatalog = cachedTestCatalog(func(path string) (*config.Config, error) {
		cfg, err := config.LoadConfig(path)
		if err == nil && suiteUIFont != "" {
			cfg.Display.DefaultFont = suiteUIFont
		}
		return cfg, err
	})
	testSpellCatalog     = cachedTestCatalog(config.LoadSpellConfig)
	testTrapCatalog      = cachedTestCatalog(config.LoadTrapConfig)
	testMonsterCatalog   = cachedTestCatalog(monster.LoadMonsterConfig)
	testAlchemyCatalog   = cachedTestCatalog(config.LoadAlchemyConfig)
	testTechniqueCatalog = cachedTestCatalog(func(path string) (*config.TechniqueConfig, error) {
		err := config.LoadTechniques(path)
		return config.GlobalTechniques, err
	})
)

func cachedTestCatalog[T any](load func(string) (*T, error)) func(testing.TB, string) *T {
	var mu sync.Mutex
	prototypes := make(map[string]*T)
	return func(t testing.TB, path string) *T {
		t.Helper()
		// An absolute key needs no working-directory lookup per call.
		if !filepath.IsAbs(path) {
			t.Fatalf("fixture path %s must be absolute: use testRepoPath", path)
		}
		mu.Lock()
		defer mu.Unlock()
		prototype := prototypes[path]
		if prototype == nil {
			loaded, err := load(path)
			if err != nil {
				t.Fatalf("load fixture %s: %v", path, err)
			}
			if err := testutil.CheckCatalog(reflect.ValueOf(loaded)); err != nil {
				t.Fatalf("fixture %s cannot be copied: %v", path, err)
			}
			// The loader publishes loaded globally; do not retain that object.
			prototype = testutil.CloneCatalog(reflect.ValueOf(loaded)).Interface().(*T)
			prototypes[path] = prototype
		}
		return testutil.CloneCatalog(reflect.ValueOf(prototype)).Interface().(*T)
	}
}

// testImages serves every shipped image this test binary decodes more than
// once; each caller gets its own copy. Temporary files, unsupported image
// types and images past the byte budget decode every time.
var testImages = &testImageCache{images: map[string]image.Image{}}

const testImageBudget = 384 << 20 // decoded bytes kept

type testImageCache struct {
	mu     sync.Mutex
	images map[string]image.Image
	bytes  int
}

// shippedAsset is path made absolute; only repository assets qualify for the
// test caches.
func shippedAsset(path string) (string, bool) {
	abs, err := filepath.Abs(path)
	return abs, err == nil && strings.HasPrefix(abs, testRepoPath("assets")+string(filepath.Separator))
}

func (c *testImageCache) Get(path string) (image.Image, bool) {
	key, ok := shippedAsset(path)
	if !ok {
		return nil, false
	}
	c.mu.Lock()
	img, ok := c.images[key]
	c.mu.Unlock()
	if !ok {
		return nil, false
	}
	return cloneTestImage(img)
}

func (c *testImageCache) Put(path string, img image.Image) {
	key, ok := shippedAsset(path)
	if !ok {
		return
	}
	kept, ok := cloneTestImage(img)
	if !ok {
		return
	}
	size := reflect.ValueOf(kept).Elem().FieldByName("Pix").Len()
	c.mu.Lock()
	defer c.mu.Unlock()
	if _, seen := c.images[key]; !seen && c.bytes+size <= testImageBudget {
		c.images[key], c.bytes = kept, c.bytes+size
	}
}

// cloneTestImage copies a decoded image and keeps its concrete type: colour
// keying and alpha handling differ between NRGBA and RGBA sources.
func cloneTestImage(img image.Image) (image.Image, bool) {
	switch m := img.(type) {
	case *image.NRGBA:
		c := *m
		c.Pix = slices.Clone(m.Pix)
		return &c, true
	case *image.RGBA:
		c := *m
		c.Pix = slices.Clone(m.Pix)
		return &c, true
	case *image.NRGBA64:
		c := *m
		c.Pix = slices.Clone(m.Pix)
		return &c, true
	case *image.RGBA64:
		c := *m
		c.Pix = slices.Clone(m.Pix)
		return &c, true
	case *image.Gray:
		c := *m
		c.Pix = slices.Clone(m.Pix)
		return &c, true
	case *image.Gray16:
		c := *m
		c.Pix = slices.Clone(m.Pix)
		return &c, true
	case *image.Paletted:
		c := *m
		c.Pix, c.Palette = slices.Clone(m.Pix), slices.Clone(m.Palette)
		return &c, true
	}
	return nil, false
}

// testDecodes reuses checked strict YAML decodes into fresh targets
// (testutil.DecodeCache).
var testDecodes = testutil.NewDecodeCache()

func init() {
	strictyaml.DecodeCache = testDecodes
	graphics.DecodedImages = testImages
	graphics.PreparedSprites = testSprites
}

// testSprites serves every shipped static sprite this test binary prepares
// more than once (each game a test builds loads the same interface art).
// Graphics copies the pixels on both sides; sprites past the budget prepare
// every time.
var testSprites = &testSpriteCache{sprites: map[graphics.PreparedSpriteKey]graphics.PreparedSprite{}}

const testSpriteBudget = 256 << 20 // prepared bytes kept

type testSpriteCache struct {
	mu      sync.Mutex
	sprites map[graphics.PreparedSpriteKey]graphics.PreparedSprite
	bytes   int
}

func (c *testSpriteCache) Get(key graphics.PreparedSpriteKey) (graphics.PreparedSprite, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	s, ok := c.sprites[key]
	return s, ok
}

func (c *testSpriteCache) Put(key graphics.PreparedSpriteKey, s graphics.PreparedSprite) {
	if _, ok := shippedAsset(key.Path); !ok {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if _, seen := c.sprites[key]; !seen && c.bytes+s.Bytes() <= testSpriteBudget {
		c.sprites[key], c.bytes = s, c.bytes+s.Bytes()
	}
}

// Case table: cold/warm fixtures, pointer/map/slice/array edits and added map
// entries. Drive the shared fixture entry point so this catches aliasing in
// the installed globals, not just in a copy utility. Save/load is unchanged:
// only test setup is cached, never a live game or a save-derived value.
func TestCatalogFixturesAreIsolated(t *testing.T) {
	loadTestConfig(t)
	// Freeze the oracle independently of the copy implementation: keeping
	// pointers here would let a shared-map bug corrupt both got and want.
	snapshot := func() []byte {
		t.Helper()
		data, err := json.Marshal([]any{config.GlobalConfig, config.GlobalSpells,
			monster.MonsterConfig, config.GlobalTrapConfig, config.GlobalTechniques, config.GlobalAlchemy,
			config.GlobalItems, config.GlobalWeapons})
		if err != nil {
			t.Fatal(err)
		}
		return data
	}
	want := snapshot()
	for round := range 2 {
		t.Run(fmt.Sprint(round), func(t *testing.T) {
			cfg := loadTestConfig(t)
			if !bytes.Equal(snapshot(), want) {
				t.Fatal("catalogs inherited another fixture's edits")
			}
			if cfg != config.GlobalConfig {
				t.Fatal("fixture and global config disagree")
			}
			// Name lookups, legacy names included, resolve into this load's catalog.
			for key, def := range config.GlobalItems.Items {
				for _, name := range append([]string{def.Name}, def.LegacyNames...) {
					if got, gotKey, ok := config.GetItemDefinitionByName(name); !ok || got != def || gotKey != key {
						t.Fatalf("item name %q resolves outside the live catalog", name)
					}
				}
			}
			for key, def := range config.GlobalWeapons.Weapons {
				for _, name := range append([]string{def.Name}, def.LegacyNames...) {
					if got, gotKey, ok := config.GetWeaponDefinitionByName(name); !ok || got != def || gotKey != key {
						t.Fatalf("weapon name %q resolves outside the live catalog", name)
					}
				}
			}
			// Edit nested data in place: a shallow copy would poison the next load.
			for _, def := range config.GlobalItems.Items {
				if len(def.LegacyNames) > 0 {
					def.LegacyNames[0] = "fixture edit"
				}
				for school := range def.Resistances {
					def.Resistances[school]++
				}
			}
			for _, def := range config.GlobalWeapons.Weapons {
				if def.Graphics != nil {
					def.Graphics.SlashFx = "fixture edit"
				}
				for kind := range def.BonusVs {
					def.BonusVs[kind]++
				}
			}
			cfg.Graphics.SizeClasses[config.SizeClassPerson]++
			cfg.Display.Fonts[0].Label = "fixture edit"
			config.GlobalSpells.Spells["fire_aura"].Mechanic.PowerByMastery[0]++
			delete(config.GlobalSpells.Spells, "fireball")
			monster.MonsterConfig.Monsters["fixture_only"] = monster.MonsterDefinition{}
			for _, trap := range config.GlobalTrapConfig.Traps {
				trap.BorderColor[0]++
			}
			config.GlobalTechniques.Techniques[0].SPCost[0]++
			config.GlobalAlchemy.Recipes[0].Ingredients[0].Alternatives[0].Items[0] = "fixture edit"
		})
	}
	loadTestConfig(t) // Do not leave the last deliberately corrupted fixture live.
	if skipped := testDecodes.Skipped(); len(skipped) > 0 {
		t.Fatalf("decoded documents that cannot be cached: %v", skipped)
	}
}

// A shipped image is remembered once and every caller gets its own copy of the
// same concrete type; a file outside the assets is never remembered.
func TestDecodedImageFixturesAreIsolated(t *testing.T) {
	cache := &testImageCache{images: map[string]image.Image{}}
	shipped := testRepoPath("assets/fixture_only.png")
	src := image.NewNRGBA(image.Rect(0, 0, 2, 2))
	src.Pix[0] = 7
	cache.Put(shipped, src)
	clear(src.Pix) // the decoder's image stays its caller's
	first, ok := cache.Get(shipped)
	got, nrgba := first.(*image.NRGBA)
	if !ok || !nrgba || got.Pix[0] != 7 {
		t.Fatal("shipped image not remembered as an independent NRGBA copy")
	}
	clear(got.Pix)
	if second, _ := cache.Get(shipped); second.(*image.NRGBA).Pix[0] != 7 {
		t.Fatal("a caller's edit reached the next copy")
	}
	temp := filepath.Join(t.TempDir(), "art.png")
	cache.Put(temp, src)
	if _, ok := cache.Get(temp); ok {
		t.Fatal("a file outside the assets was remembered")
	}
}
