package main

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"ugataima/internal/boot"
	"ugataima/internal/world"
)

func TestEditorReplacementCells(t *testing.T) {
	t.Chdir(filepath.Join("..", ".."))
	cfg, _ := boot.LoadGameData()
	maps, err := loadMaps(cfg)
	if err != nil {
		t.Fatal(err)
	}
	var fixture mapInfo
	for _, m := range maps {
		if m.Key == "forest" {
			fixture = m
			break
		}
	}
	if fixture.Data == nil {
		t.Fatal("forest fixture missing")
	}
	// The Open World save is judged and published in the Overlay sandbox
	// (TestOverlayEveryMapValidatesUntouched): it needs the whole campaign.
	dir := t.TempDir()
	t.Chdir(dir)
	v := &viewer{maps: []mapInfo{fixture}, tileManager: world.GlobalTileManager, savePath: filepath.Join(dir, "fixture.map")}
	path := v.savePath
	var first []byte
	for _, revision := range []string{"first", "replacement"} {
		v.maps[0].Header = []string{"# " + revision}
		v.maps[0].EOL = "\r\n"
		if err := v.saveCurrentMap(); err != nil {
			t.Fatal(err)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if revision == "first" {
			first = data
		} else if bytes.Equal(first, data) {
			t.Fatal("replacement did not publish new content")
		}
		if !bytes.HasPrefix(data, []byte("# "+revision+"\r\n")) {
			t.Fatal("header or line endings changed")
		}
		got, err := world.NewMapLoaderWithBiome(cfg, fixture.Config.Biome).LoadMap(path)
		if err != nil {
			t.Fatal(err)
		}
		compareMapData(t, fixture.Data, got)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(path, 0700); err != nil {
		t.Fatal(err)
	}
	sentinel := filepath.Join(path, "previous")
	if err := os.WriteFile(sentinel, first, 0600); err != nil {
		t.Fatal(err)
	}
	if err := v.saveCurrentMap(); err == nil {
		t.Fatal("invalid target accepted")
	}
	if got, err := os.ReadFile(sentinel); err != nil || !bytes.Equal(got, first) {
		t.Fatal("failed replacement changed target")
	}
	leftovers, err := filepath.Glob(filepath.Join(filepath.Dir(path), "."+filepath.Base(path)+"-*.tmp"))
	if err != nil || len(leftovers) != 0 {
		t.Fatalf("temporary siblings leaked: %v %v", leftovers, err)
	}
}
