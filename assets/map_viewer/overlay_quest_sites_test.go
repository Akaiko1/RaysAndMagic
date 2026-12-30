package main

import (
	"strings"
	"testing"

	"ugataima/internal/config"
)

func TestOverlayQuestSiteRoundTrip(t *testing.T) {
	v := overlayTestViewer(t)
	overlaySandbox(t, v, overlayLootPath)
	d := authorMap(t, v, "sakura_garden")
	selectSite := func(key string) {
		t.Helper()
		for i, spawn := range d.state.Data.NPCSpawns {
			if spawn.NPCKey == key {
				v.overlaySelect("object", i)
				return
			}
		}
		t.Fatal("missing site", key)
	}
	selectSite("moon_pond_dishes")
	authorSet(t, v, d, "Respawn days", "5")
	authorSet(t, v, d, "Approach range", "0.95")
	authorSet(t, v, d, "Request", "Bring us {price} cucumbers.")
	selectSite("moon_pond_vine")
	authorSet(t, v, d, "Respawn days", "2")
	selectSite("bamboo_parasol")
	authorSet(t, v, d, "Before quest", "The tassel stirs.")
	selectSite("ridge_lookout")
	authorSet(t, v, d, "Confirm button", "Name your champion")
	authorSet(t, v, d, "After the hunt: request", "The watch is back on the crag.")
	selectSite("orchard_silk")
	authorSet(t, v, d, "Hanging height", "0.48")
	selectSite("orchard_web")
	authorSet(t, v, d, "Burn duration", "2.35")
	authorSet(t, v, d, "Respawn days", "4")
	authorSet(t, v, d, "Particle effect", config.WardSnow)
	d = authorReload(t, v, d)
	if p := d.npc("moon_pond_dishes").Site; p.RespawnDays != 5 || p.Reach != .95 || p.GroupSize != 3 || p.Request != "Bring us {price} cucumbers." || p.Illustration != "quest_pond_bargain" {
		t.Fatalf("pond settings lost after reload: %+v", p)
	}
	if d.npc("moon_pond_vine").Site.RespawnDays != 2 || d.npc("bamboo_parasol").Site.Refusal != "The tassel stirs." || d.npc("ridge_lookout").Site.Accept != "Name your champion" || d.npc("ridge_lookout").Site.AfterRequest != "The watch is back on the crag." || d.npc("orchard_silk").Site.Height != .48 {
		t.Fatal("site edits did not persist")
	}
	if s := d.npc("orchard_web").Site; s.BurnSeconds != 2.35 || s.Effect != config.WardSnow || s.RespawnDays != 4 {
		t.Fatalf("barrier settings lost: %+v", s)
	}
	// The north passage keeps the object's own picture, the west one takes the
	// first alternate, each on all its tiles.
	n, spawns := d.npc("orchard_web"), d.state.Data.NPCSpawns
	for _, s := range spawns {
		want := n.Sprite
		if s.Y > 30 {
			want = "sakura_silk_flower"
		}
		if s.NPCKey == "orchard_web" && npcSpriteAt(n, spawns, s) != want {
			t.Fatalf("the web at %d,%d is not %s", s.X, s.Y, want)
		}
	}
	selectSite("orchard_web")
	authorSet(t, v, d, "Particle effect", config.WardAmulets)
	d = authorReload(t, v, d)
	if d.npc("orchard_web").Site.Effect != config.WardAmulets {
		t.Fatal("amulets missing after reload")
	}
	selectSite("moon_pond_dishes")
	authorSet(t, v, d, "Price per group", "3")
	if err := v.saveOverlay(d); err == nil || !strings.Contains(err.Error(), "needs 6 bound_cucumbers harvests") {
		t.Fatalf("expected harvest shortage, got %v", err)
	}
}

func TestOverlayQuestSiteNewObject(t *testing.T) {
	v := overlayTestViewer(t)
	overlaySandbox(t, v, overlayLootPath)
	d := authorMap(t, v, "sakura_garden")
	if err := v.overlayPlaceObject(d, overlayEmptyCell(t, v, d)); err != nil {
		t.Fatal(err)
	}
	key := d.state.Data.NPCSpawns[v.overlay.selected].NPCKey
	authorSet(t, v, d, "Site behaviour", "gather")
	authorSet(t, v, d, "Site quest", "stolen_water_seal")
	authorSet(t, v, d, "Harvest item", "bound_cucumbers")
	authorSet(t, v, d, "Respawn days", "1")
	if n := d.npc(key); n.Site == nil || n.Dialogue != nil || n.Site.RespawnDays != 1 {
		t.Fatal("starter dialogue not replaced by site")
	}
	v.overlayHistory(d, false)
	if d.npc(key).Site.RespawnDays != 0 {
		t.Fatal("undo did not restore regrowth")
	}
	v.overlayHistory(d, true)
	if d.npc(key).Site.RespawnDays != 1 {
		t.Fatal("redo did not restore regrowth")
	}
}
