package game

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A wrong value in camp_art.yaml refuses to load, naming the file and the key.
func TestCampArtRejectsBadValues(t *testing.T) {
	t.Chdir("../..")
	_, wm, cfg := bootOpenWorldGame(t, false)
	old := campArt
	t.Cleanup(func() { campArt = old })
	shipped, err := os.ReadFile("assets/camp_art.yaml")
	if err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct{ good, bad, key string }{
		{"flicker: 0.18", "flicker: 0.9", "lighting.flicker"},
		{"temperature_bright: 2400", "temperature_bright: 1500", "lighting.temperature_dim"},
		{"flame_rates: [4.3, 10.6, 6.9, 12.2]", "flame_rates: [4.3, 10.6, -1, 12.2]", "lighting.flame_rates[2]"},
		{"strength: 1.3", "strength: 11", "lighting.height.strength"},
		{"cast: 0.4", "cast: 1.5", "lighting.shadow.cast"},
		{"listener: 0.72", "listener: 0", "lighting.talk.listener"},
		{"fire_band: [0.64, 0.74]", "fire_band: [0.8, 0.74]", "layout.fire_band"},
		{"half_width: 0.70", "half_width: 0", "layout.flame_patch.half_width"},
		{"columns: 9", "columns: 0", "layout.portrait_row.columns"},
		{"ring_top: 0.576", "ring_top: 0.9", "scenes.camp_forest.ring_top"},
		{"    - {x: -0.18, y: 0.018, size: 0.32}", "    - {x: 0, y: 0.018, size: 0.32}", "seats.1[0].x"},
		{"camp_hero_gareth: true", "gareth: true", "facing_left.gareth"},
		{"camp_hero_brinna: 0.78", "brinna: 0.78", "figure_scales.brinna"},
		{"figure_dir: interface/camping/heroes", "figure_dir: interface/nowhere", "figure_dir"},
	} {
		if !strings.Contains(string(shipped), tt.good) {
			t.Fatalf("camp_art.yaml no longer has %q", tt.good)
		}
		path := filepath.Join(t.TempDir(), "camp_art.yaml")
		if err := os.WriteFile(path, []byte(strings.Replace(string(shipped), tt.good, tt.bad, 1)), 0o600); err != nil {
			t.Fatal(err)
		}
		err := LoadCampArt(path, cfg, wm)
		if err == nil || !strings.Contains(err.Error(), path) || !strings.Contains(err.Error(), tt.key) {
			t.Errorf("%s: error %v, want the file and %s", tt.bad, err, tt.key)
		}
	}
}
