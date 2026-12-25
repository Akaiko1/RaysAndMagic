package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"ugataima/internal/strictyaml"
)

// The shipped looks load, and each way a row can go wrong stops the boot with
// the file and the key.
func TestAbyssCatalogValidation(t *testing.T) {
	shipped, err := os.ReadFile("../../" + AbyssesPath)
	if err != nil {
		t.Fatal(err)
	}
	previous := globalAbysses
	t.Cleanup(func() { globalAbysses = previous })
	row := func(change ...string) string {
		text := "abysses:\n  pit:\n    name: Pit\n    material: sky\n    depth_tiles: 2\n    wall_color: [1, 2, 3]\n    ledge_color: [1, 2, 3]\n    glow_color: [1, 2, 3]\n    light: 0.5\n    mist: 0.5\n    motes: 0\n    speed: 1\n"
		for i := 0; i < len(change); i += 2 {
			if !strings.Contains(text, change[i]) {
				t.Fatalf("fixture lacks %q", change[i])
			}
			text = strings.Replace(text, change[i], change[i+1], 1)
		}
		return text
	}
	for _, tc := range []struct{ name, text, want string }{
		{"shipped", string(shipped), ""},
		{"plain row", row(), ""},
		{"no rows", "abysses: {}\n", "abysses is empty"},
		{"no name", row("name: Pit", `name: ""`), "abysses.pit.name"},
		{"unknown material", row("material: sky", "material: lava"), `abysses.pit.material: unknown "lava"`},
		{"no depth", row("depth_tiles: 2", "depth_tiles: 0"), "abysses.pit.depth_tiles"},
		{"depth is no number", row("depth_tiles: 2", "depth_tiles: .nan"), "abysses.pit.depth_tiles"},
		{"two channels", row("glow_color: [1, 2, 3]", "glow_color: [1, 2]"), "abysses.pit.glow_color"},
		{"channel out of range", row("wall_color: [1, 2, 3]", "wall_color: [1, 2, 300]"), "abysses.pit.wall_color"},
		{"share above one", row("mist: 0.5", "mist: 1.5"), "abysses.pit.mist"},
		{"runs backwards", row("speed: 1", "speed: -1"), "abysses.pit.speed"},
		{"unknown field", row("speed: 1", "sped: 1"), "sped"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "abysses.yaml")
			if err := os.WriteFile(path, []byte(tc.text), 0o644); err != nil {
				t.Fatal(err)
			}
			err := LoadAbysses(path)
			if tc.want == "" {
				if err != nil {
					t.Fatal(err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tc.want) || !strings.Contains(err.Error(), path) {
				t.Fatalf("error = %v, want %q in %s", err, tc.want, path)
			}
		})
	}
}

// A tile names one look, or one for each biome it lies in; the look replaces
// its floor texture and leaves nobody standing on it.
func TestTileAbyss(t *testing.T) {
	previous := globalAbysses
	t.Cleanup(func() { globalAbysses = previous })
	deep, sky := &Abyss{Name: "Deep"}, &Abyss{Name: "Sky"}
	globalAbysses = map[string]*Abyss{"deep": deep, "sky": sky}
	const hole = "render_type: floor\nfly_over: true\nfloor_color: [1, 1, 1]\nbiomes: [cave, peak]\n"
	for _, tc := range []struct {
		name, text string
		cave, peak *Abyss
		want       string
	}{
		{"one look", hole + "abyss: deep", deep, deep, ""},
		{"a look per biome", hole + "abyss: {cave: deep, peak: sky}", deep, sky, ""},
		{"plain floor", "render_type: floor\nwalkable: true", nil, nil, ""},
		{"bridge", "render_type: floor\nwalkable: true\nspans_abyss: true", nil, nil, ""},
		{"a biome left out", hole + "abyss: {cave: deep}", deep, nil, `biome "peak"`},
		{"a biome the tile does not lie in", hole + "abyss: {cave: deep, peak: sky, moor: sky}", deep, sky, `biome "moor"`},
		{"unknown look", hole + "abyss: depe", nil, nil, `unknown abyss "depe"`},
		{"nothing flies over", "render_type: floor\nfloor_color: [1, 1, 1]\nabyss: deep", deep, deep, "fly_over"},
		{"a texture nobody sees", hole + "floor_texture_group: basalt\nabyss: deep", deep, deep, "floor_texture_group"},
		{"no minimap colour", "render_type: floor\nfly_over: true\nabyss: deep", deep, deep, "floor_color"},
		{"a bridge nobody walks on", "render_type: floor\nspans_abyss: true", nil, nil, "spans_abyss"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tile := &TileData{}
			if err := strictyaml.Decode([]byte(tc.text), tile); err != nil {
				t.Fatal(err)
			}
			err := tile.ValidateAbyss()
			if err == nil {
				err = ValidateTileAbysses(map[string]*TileData{"pit": tile})
			}
			if (err == nil) != (tc.want == "") || err != nil && !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("error = %v, want %q", err, tc.want)
			}
			if cave, peak := tile.AbyssIn("cave"), tile.AbyssIn("peak"); cave != tc.cave || peak != tc.peak {
				t.Errorf("opens into %v and %v, want %v and %v", cave, peak, tc.cave, tc.peak)
			}
		})
	}
}
