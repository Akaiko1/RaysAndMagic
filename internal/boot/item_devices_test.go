package boot

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// A broken shipped asset must fail the same startup used by both binaries.
func TestBrokenAssetsFailAtBoot(t *testing.T) {
	if os.Getenv("RAM_TEST_BROKEN_ASSET") == "1" {
		LoadGameData()
		return
	}
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(filepath.Join(root, "assets"))
	if err != nil {
		t.Fatal(err)
	}
	device := func(ref string) func(string) string {
		return func(raw string) string { return strings.Replace(raw, "use_spell: jump", "use_spell: "+ref, 1) }
	}
	for _, tc := range []struct {
		name, file string
		edit       func(string) string
		want       []string
	}{
		// A missing or non-movement spell on a device.
		{"missing_device_spell", "items.yaml", device("missing_device_spell"), []string{"Device actions:", "missing_device_spell"}},
		{"heal", "items.yaml", device("heal"), []string{"Device actions:", "heal"}},
		// Without the spawn tile the start marker would silently vanish.
		{"no_spawn_tile", "tiles.yaml", func(raw string) string {
			lf := strings.ReplaceAll(raw, "\r\n", "\n")
			start := strings.Index(lf, "\n  spawn:\n")
			if start < 0 {
				return raw
			}
			end := strings.Index(lf[start+1:], "\n\n")
			if end < 0 {
				return lf[:start+1]
			}
			return lf[:start] + lf[start+1+end:]
		}, []string{"assets/tiles.yaml", `"spawn"`}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			raw, err := os.ReadFile(filepath.Join(root, "assets", tc.file))
			if err != nil {
				t.Fatal(err)
			}
			dir := t.TempDir()
			if err := os.Mkdir(filepath.Join(dir, "assets"), 0700); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(filepath.Join(root, "config.yaml"), filepath.Join(dir, "config.yaml")); err != nil {
				t.Fatal(err)
			}
			for _, entry := range entries {
				if entry.Name() == tc.file {
					continue
				}
				if err := os.Symlink(filepath.Join(root, "assets", entry.Name()), filepath.Join(dir, "assets", entry.Name())); err != nil {
					t.Fatal(err)
				}
			}
			changed := tc.edit(string(raw))
			if changed == string(raw) {
				t.Fatal("fixture missing")
			}
			if err := os.WriteFile(filepath.Join(dir, "assets", tc.file), []byte(changed), 0600); err != nil {
				t.Fatal(err)
			}
			cmd := exec.Command(os.Args[0], "-test.run=^TestBrokenAssetsFailAtBoot$")
			cmd.Dir = dir
			cmd.Env = append(os.Environ(), "RAM_TEST_BROKEN_ASSET=1")
			output, err := cmd.CombinedOutput()
			for _, want := range tc.want {
				if err == nil || !strings.Contains(string(output), want) {
					t.Fatalf("broken %s was not rejected at boot (want %q): %v\n%s", tc.file, want, err, output)
				}
			}
		})
	}
}
