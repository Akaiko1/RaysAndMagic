package main

import (
	"bytes"
	"fmt"
	"maps"
	"os"
	"slices"
	"ugataima/internal/character"
	"ugataima/internal/config"
	"ugataima/internal/game"
	"ugataima/internal/monster"
	"ugataima/internal/quests"
	"ugataima/internal/world"
)

func overlayHasAction(n *character.NPCData, action, id string) bool {
	found := false
	if n != nil && n.Dialogue != nil {
		_ = n.Dialogue.WalkChoices(func(c *character.NPCDialogueChoice) error {
			if c.Action == action && c.Control == id {
				found = true
			}
			return nil
		})
	}
	return found
}
func overlayRemoveActions(list []*character.NPCDialogueChoice, action, id string) []*character.NPCDialogueChoice {
	list = slices.DeleteFunc(list, func(c *character.NPCDialogueChoice) bool { return c != nil && c.Action == action && c.Control == id })
	for _, c := range list {
		if c != nil {
			c.Choices = overlayRemoveActions(c.Choices, action, id)
		}
	}
	return list
}

// validateOverlayObjects judges the draft's objects; sharing reads other maps
// as validateOverlay last refreshed them.
func (v *viewer) validateOverlayObjects(d *overlayDocument) error {
	if err := v.sharedKeys(d, slices.Sorted(maps.Keys(d.npcChanges()))); err != nil {
		return err
	}
	defs := map[string]*character.NPCData{}
	for _, s := range d.state.Data.NPCSpawns {
		if n := d.npc(s.NPCKey); n != nil { // validateMapSettings refuses undefined ones
			defs[s.NPCKey] = overlayClone(n)
		}
	}
	if err := game.ValidateEditorNPCs(defs, v.cfg.Graphics.SizeClasses); err != nil {
		return err
	}
	for key, n := range defs {
		if n.Encounter != nil {
			e := n.Encounter
			if len(e.Monsters) == 0 {
				return fmt.Errorf("%s: encounter needs a monster group", key)
			}
			for _, group := range e.Monsters {
				if group == nil {
					return fmt.Errorf("%s: empty monster group", key)
				}
				if !slices.Contains(v.overlayEncounterMonsters(), group.Type) || group.CountMin < 1 || group.CountMax < group.CountMin {
					return fmt.Errorf("%s: invalid encounter monster or count (fish and arena champions cannot be fight groups)", key)
				}
			}
			if e.Rewards != nil && (e.Rewards.Gold < 0 || e.Rewards.Experience < 0) {
				return fmt.Errorf("%s: rewards cannot be negative", key)
			}
		}
		if n.Dialogue == nil {
			continue
		}
		for _, root := range n.Dialogue.Choices {
			if c := overlayNestedAction(root, "enter_schedule"); c != nil {
				return fmt.Errorf("%s / %s: put the schedule entrance on the first dialogue level so the greeting can show it", key, c.Text)
			}
		}
		if err := n.Dialogue.WalkChoices(func(c *character.NPCDialogueChoice) error {
			fail := func(msg string) error { return fmt.Errorf("%s / %s: %s", key, c.Text, msg) }
			if c.Text == "" {
				return fail("choice text is required")
			}
			a := &d.state.Adventure
			switch c.Action {
			case "adventure_control":
				if a.Control(c.Control) == nil {
					return fail("select an existing control")
				}
			case "disarm_environment":
				if e := a.Effect(c.Control); e == nil || e.Kind != config.EffectTrap {
					return fail("select an existing pressure trap")
				}
			case "enter_map", "enter_schedule":
				if v.loadedMap(c.Map) == nil {
					return fail("select an existing destination map")
				}
				if c.Action == "enter_schedule" && (c.Map != d.key || a.Schedule == nil) {
					return fail("schedule must belong to this map")
				}
			case "combat":
				if n.Type != character.NPCTypeEncounter {
					return fail("only objects of type encounter can start a fight")
				}
				if n.Encounter == nil || len(n.Encounter.Monsters) == 0 {
					return fail("configure this object's encounter monster groups")
				}
			case "give_quest", "turn_in_quest", "prop":
				if !slices.Contains(v.overlayQuestIDs(), c.QuestID) {
					return fail("select an existing quest")
				}
			case "start_arena_duel": // ValidateEditorNPCs checks the tier
				if mc := v.overlayMapConfig(d.key); mc == nil || mc.Duel == nil {
					return fail("this map has no duel arena; add a duel: block to its map_configs.yaml entry first")
				}
			}
			for _, q := range []string{c.RequiresQuest, c.QuestStep} {
				if q != "" && !slices.Contains(v.overlayQuestIDs(), q) {
					return fail("unknown quest condition")
				}
			}
			// Activity tokens, loot and the quest's tag are checked by the game's
			// own quest validation below.
			if c.Prop != nil && c.Action != "prop" || c.Action == "prop" && (c.Prop == nil || c.Prop.Tag == "") {
				return fail("a quest object needs the prop action and its quest's tag")
			}
			return nil
		}); err != nil {
			return err
		}
	}
	return nil
}

// validateMapSettings judges map key's grounded grid against its settings as
// the game loads the map: every placed object defined (npc resolves the
// definitions), its clear rewards filled by its monsters, its water listed,
// its adventure rule, and every switch operated by an object placed on it;
// stitched as well when the open world merges it (validateMerged). A save
// renaming the boss from -> to carries its rewards along. Other maps are read
// as the caller's refreshSavedGrids left them.
func (v *viewer) validateMapSettings(key string, mc *config.MapConfig, a *config.AdventureConfig, data *world.MapData, npc world.NPCLookup, from, to string) error {
	for _, s := range data.NPCSpawns {
		if npc(s.NPCKey) == nil {
			return fmt.Errorf("Object %s at (%d,%d) has no definition in npcs.yaml", s.NPCKey, s.X, s.Y)
		}
	}
	rewards := *mc
	rewards.ClearEncounters = slices.Clone(mc.ClearEncounters)
	for i := range rewards.ClearEncounters {
		enc := &rewards.ClearEncounters[i]
		enc.Monsters = slices.Clone(enc.Monsters)
		for j := range enc.Monsters {
			if from != "" && enc.Monsters[j].Type == from {
				enc.Monsters[j].Type = to
			}
		}
	}
	placed := map[string]int{}
	for _, s := range data.MonsterSpawns {
		placed[s.MonsterKey]++
	}
	if err := world.ValidateClearEncounters(&rewards, placed); err != nil {
		return fmt.Errorf("Clear reward: %w", err)
	}
	if err := data.ValidateWaterBodies(key, mc.WaterBodies); err != nil {
		return err
	}
	var defs map[string]monster.MonsterDefinition
	if v.monsterCfg != nil {
		defs = v.monsterCfg.Monsters
	}
	if err := data.ValidateAdventure(a, v.tileManager, defs, npc); err != nil {
		return fmt.Errorf("Adventure: %w", err)
	}
	if err := switchesOperated(a, data, npc); err != nil {
		return err
	}
	return v.validateMerged(key, mc, a, data, npc)
}

// switchesOperated fails when a switch of a has no object on data operating it.
func switchesOperated(a *config.AdventureConfig, data *world.MapData, npc world.NPCLookup) error {
	if a == nil {
		return nil
	}
	for _, c := range a.Controls {
		if !slices.ContainsFunc(data.NPCSpawns, func(s world.NPCSpawn) bool { return overlayHasAction(npc(s.NPCKey), "adventure_control", c.ID) }) {
			return fmt.Errorf("Switch %s: no object on this map operates it", c.ID)
		}
	}
	return nil
}

// validateMerged judges map key as the unified world stitches it when
// open_world.yaml places it: every object and tile its removals list is on
// it, its switches keep an operating object without them, and no other
// merged region shares its boss archetype, either way round. The boot judges
// its wards on the stitched world.
func (v *viewer) validateMerged(key string, mc *config.MapConfig, a *config.AdventureConfig, data *world.MapData, npc world.NPCLookup) error {
	if !v.overlayInOpenWorld(key) {
		return nil
	}
	floor, ok := v.tileManager.BiomeFloor(mc.Biome)
	if !ok {
		return fmt.Errorf("Open world: biome %q has no '.' floor tile", mc.Biome)
	}
	stitched, err := data.WithoutOpenWorldRemovals(key, v.diskOpenWorld.cfg.Removals[key], floor, npc)
	if err != nil {
		return fmt.Errorf("%w; keep it here or edit %s", err, openWorldConfigPath)
	}
	if err := stitched.ValidateNoticePlacements(a, v.tileManager, npc); err != nil {
		return fmt.Errorf("Open world removals: %w", err)
	}
	if err := switchesOperated(a, stitched, npc); err != nil {
		return fmt.Errorf("Open world removals: %w", err)
	}
	for _, other := range slices.Sorted(maps.Keys(v.diskGrids)) {
		g := v.diskGrids[other]
		if other == key || !v.overlayInOpenWorld(other) {
			continue
		}
		if a != nil && a.Boss != nil {
			if g.data == nil {
				return fmt.Errorf("Merged region %s does not load (%v); fix it before saving a boss here", other, g.err)
			}
			if g.data.HasMonsterSpawn(a.Boss.Monster) {
				return fmt.Errorf("Boss archetype %s is also placed in merged region %s; use a distinct boss archetype", a.Boss.Monster, other)
			}
		}
		if g.boss != "" && data.HasMonsterSpawn(g.boss) {
			return fmt.Errorf("%s is the boss of merged region %s; place another archetype here", g.boss, other)
		}
	}
	return nil
}

// validateBoot starts the campaign as the game would from the files writes
// leave, each write in place of its file and every other file it writes as
// on disk, and runs the boot's checks on npcs.yaml, the maps and the story's
// references. The files serve both world settings, so the campaign boots
// split and, when open_world.yaml exists, stitched as well; the file must
// exist while config.yaml plays the stitched world. Files the editor never
// writes count as it loaded them at startup: config.yaml, the other catalogs,
// the story, the world atlas and the sprites. A write whose file no longer
// holds its before bytes is refused first: the boot would judge other bytes.
func (v *viewer) validateBoot(writes []overlayWrite) error {
	if err := overlayStale(writes); err != nil {
		return err
	}
	// A read takes a write's bytes when it passes through the entry the write
	// replaces, as the ownership checks resolve it: through links and case.
	read := func(path string) ([]byte, error) {
		for _, w := range writes {
			if bytes.Equal(w.before, w.after) {
				continue
			}
			dst, err := destinationEntry(w.path)
			if err != nil {
				return nil, fmt.Errorf("%s, which this save writes: %w", w.path, err)
			}
			switch match, _ := readsThrough(path, dst); match {
			case entrySame:
				return w.after, nil
			case entryUnsure:
				return nil, fmt.Errorf("may read %s, which this save writes, and its folder cannot tell", w.path)
			}
		}
		return os.ReadFile(path)
	}
	// The game plays the stitched world while config.yaml says so, and then
	// needs the layout file.
	layouts := []*config.OpenWorldConfig{nil}
	if raw, err := read(openWorldConfigPath); err == nil {
		owc, err := config.ParseOpenWorldConfig(raw)
		if err != nil {
			return fmt.Errorf("%s: %w", openWorldConfigPath, err)
		}
		layouts = append(layouts, owc)
	} else if !os.IsNotExist(err) || v.cfg.World.OpenWorld {
		return fmt.Errorf("%s: %w", openWorldConfigPath, err)
	}
	for _, owc := range layouts {
		if _, err := v.bootCampaign(read, owc); err != nil {
			return err
		}
	}
	return nil
}

// bootCampaign starts the campaign as the game would from the files read
// returns, stitched by owc (nil: split maps), and runs the boot's checks. The
// world manager holds what loaded, also when a later check failed; nil when
// a file failed first.
func (v *viewer) bootCampaign(read func(string) ([]byte, error), owc *config.OpenWorldConfig) (*world.WorldManager, error) {
	readAll := func(path string) ([]byte, error) {
		raw, err := read(path)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", path, err)
		}
		return raw, nil
	}
	raw, err := read(config.BossMechanicsPath)
	if err != nil && !os.IsNotExist(err) {
		return nil, fmt.Errorf("%s: %w", config.BossMechanicsPath, err)
	}
	rules, err := config.ParseBossMechanics(raw)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", config.BossMechanicsPath, err)
	}
	settings, err := readAll(overlayConfigPath)
	if err != nil {
		return nil, err
	}
	npcs, err := readAll(overlayNPCPath)
	if err != nil {
		return nil, err
	}
	if raw, err = readAll(overlayQuestsPath); err != nil {
		return nil, err
	}
	catalog, err := quests.ParseQuestConfig(raw)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", overlayQuestsPath, err)
	}
	var hasSprite func(string) bool
	if v.gameSprites != nil {
		hasSprite = v.gameSprites.HasSprite
	}
	wm := world.NewWorldManager(v.cfg)
	wm.ReadFile = read
	previous := config.GlobalBossMechanics
	config.GlobalBossMechanics = rules
	err = wm.ParseMapConfigs(overlayConfigPath, settings)
	config.GlobalBossMechanics = previous
	if err != nil {
		return nil, err
	}
	layout := "split maps"
	if owc != nil {
		wm.SetOpenWorldConfig(owc)
		layout = "unified world"
	}
	if err := game.ValidateEditorCampaign(v.cfg, wm, npcs, quests.NewQuestManager(catalog), hasSprite, v.story); err != nil {
		return wm, fmt.Errorf("Campaign validation failed (%s): %w", layout, err)
	}
	return wm, nil
}

func (v *viewer) overlayMapConfig(key string) *config.MapConfig {
	if m := v.loadedMap(key); m != nil {
		return m.Config
	}
	return nil
}

// loadedMap is the Maps entry of key, nil when none is loaded.
func (v *viewer) loadedMap(key string) *mapInfo {
	for i := range v.maps {
		if v.maps[i].Key == key {
			return &v.maps[i]
		}
	}
	return nil
}

// overlayNestedAction finds action below (not at) a first-level choice.
func overlayNestedAction(root *character.NPCDialogueChoice, action string) *character.NPCDialogueChoice {
	if root == nil {
		return nil
	}
	for _, c := range root.Choices {
		if c != nil && c.Action == action {
			return c
		}
		if found := overlayNestedAction(c, action); found != nil {
			return found
		}
	}
	return nil
}
