package main

import (
	"fmt"
	"maps"
	"slices"
	"sort"
	"strings"

	"ugataima/internal/character"
	"ugataima/internal/config"
	"ugataima/internal/game"
	"ugataima/internal/monster"

	"github.com/hajimehoshi/ebiten/v2"
)

// The object inspector shows every authored npcs.yaml field, grouped as the
// game uses it and only for the object types where the game reads it.

var overlayPresentations = []string{"npc", "scenery", "wall_mounted", "landmark", "wide_landmark", "invisible"}

func overlayPresentationHelp() string {
	return "npc: a person who turns to face the party. scenery: a prop that slowly spins in place. wall_mounted: hangs on the nearest wall. landmark: a tall solid monument. wide_landmark: a facade spanning several tiles. invisible: no sprite, only an interaction point."
}

// overlayPresentationDefaults keeps size, sprite and facade fields valid for the
// chosen presentation, as the game's visual-size check requires.
func overlayPresentationDefaults(n *character.NPCData, category string) {
	switch category {
	case "npc":
		n.SizeClass = config.SizeClassPerson
	case "invisible":
		n.SizeClass, n.Sprite = "", ""
		overlayDropDormantArt(n)
	default:
		if n.SizeClass == "" || n.SizeClass == config.SizeClassPerson {
			n.SizeClass = "full_tile"
		}
	}
	if category == "wide_landmark" {
		if n.GridSpanTiles < 2 {
			n.GridSpanTiles, n.GridSpanDir = 2, "e"
		}
		n.NoSpin = false
	} else {
		n.GridSpanTiles, n.GridSpanDir, n.WallBacked, n.CrystalShimmer, n.FacadeModel = 0, "", false, nil, ""
	}
}

func (v *viewer) overlaySprites() []string {
	sprites := map[string]bool{}
	for _, def := range character.NPCConfigInstance.NPCs {
		if def != nil {
			sprites[def.Sprite], sprites[def.VisitedSprite] = true, true
			if site := def.Site; site != nil {
				sprites[site.Perched] = true
				for _, name := range site.Variants {
					sprites[name] = true
				}
			}
			_ = def.Dialogue.WalkChoices(func(c *character.NPCDialogueChoice) error {
				if c.Prop != nil {
					sprites[c.Prop.DormantSprite] = true
				}
				return nil
			})
		}
	}
	delete(sprites, "")
	return slices.Sorted(maps.Keys(sprites))
}

// overlayUnused is what an "+ Add" offers: choosing a key the object already has
// would reset what is authored for it.
func overlayUnused[V any](keys []string, has map[string]V) []string {
	return slices.DeleteFunc(slices.Clone(keys), func(k string) bool { _, ok := has[k]; return ok })
}

// overlayItemCountFields edits an item-key -> count map: one field per key on
// the private copy (0 removes the key) and an action that adds a key to the
// live draft at seed(key).
func (v *viewer) overlayItemCountFields(m map[string]int, label, help, addLabel, addHelp string, items []string, seed func(string) int,
	edit func(func(*character.NPCData)) func(), target func(*character.NPCData) *map[string]int) []overlayField {
	var out []overlayField
	for _, k := range slices.Sorted(maps.Keys(m)) {
		value := m[k]
		f := overlayInt(label+k, &value, help)
		apply := f.apply
		f.apply = func(s string) error {
			if err := apply(s); err != nil {
				return err
			}
			if value <= 0 {
				delete(m, k)
			} else {
				m[k] = value
			}
			return nil
		}
		out = append(out, f)
	}
	return append(out, overlayAction(addLabel, addHelp, func() {
		v.overlayChoose("Choose an item", addHelp, overlayUnused(items, m), func(k string) error {
			edit(func(x *character.NPCData) {
				dst := target(x)
				if *dst == nil {
					*dst = map[string]int{}
				}
				(*dst)[k] = seed(k)
			})()
			return nil
		})
	}))
}

// overlayShopDisplays lists the shop display art the catalog already uses:
// names known to exist, since the game's boot check panics on a missing sprite.
func (v *viewer) overlayShopDisplays() []string {
	displays := []string{""}
	for _, def := range character.NPCConfigInstance.NPCs {
		if def != nil && def.ShopDisplay != "" && !slices.Contains(displays, def.ShopDisplay) {
			displays = append(displays, def.ShopDisplay)
		}
	}
	sort.Strings(displays)
	return displays
}

func (v *viewer) overlayBiomes() []string {
	biomes := []string{}
	for _, m := range v.maps {
		if m.Config != nil && m.Config.Biome != "" && !slices.Contains(biomes, m.Config.Biome) {
			biomes = append(biomes, m.Config.Biome)
		}
	}
	sort.Strings(biomes)
	return biomes
}

// overlayDoorKeys lists only items the game accepts as door keys (door_key > 0).
func overlayDoorKeys() []string {
	keys := []string{}
	if config.GlobalItems != nil {
		for key, it := range config.GlobalItems.Items {
			if it != nil && it.DoorKey > 0 {
				keys = append(keys, key)
			}
		}
	}
	sort.Strings(keys)
	return keys
}

// overlayWeaponRarities are the rarities a shop's general weapon rack can hold.
func (v *viewer) overlayWeaponRarities() []string {
	return v.overlay.weaponRarities.get(config.GlobalWeapons, func() []string {
		out := []string{""}
		for _, key := range config.GeneratedWeaponKeys("") {
			if w, _ := config.GetWeaponDefinition(key); w.Rarity != "" && !slices.Contains(out, w.Rarity) {
				out = append(out, w.Rarity)
			}
		}
		sort.Strings(out)
		return out
	})
}

// overlayEncounterMonsters are the monsters a fight group may name.
func (v *viewer) overlayEncounterMonsters() []string {
	keys := []string{}
	for k, m := range v.monsterCfg.Monsters {
		if m.JoinsFights() {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	return keys
}

// overlayDropShop takes everything the Shop section edits off an object that has
// none.
func overlayDropShop(n *character.NPCData) {
	n.Inventory, n.StockWeaponsRarity, n.StockWeaponsCost, n.StockRefreshWeeks = nil, "", 0, 0
	n.Currency, n.Buys, n.SellAvailable = "", nil, false
	n.ShopDialogue, n.ShopDisplay, n.ArenaBoard = false, "", false
}

// overlayHasShop reports whether an object has a Shop section: a merchant always,
// any other object while it trades.
func overlayHasShop(n *character.NPCData) bool {
	return n.Type == character.NPCTypeMerchant || n.Trades()
}

// overlaySettleShop leaves of a shop just edited what the game accepts: the
// restock interval goes with the last of the stock, buying where the shop cannot
// buy and the special offers with buying. The display art goes with the last
// thing traded, and so does all the rest unless the object is a merchant, whose
// currency waits for the first of the stock.
func overlaySettleShop(n *character.NPCData) {
	if len(n.Inventory) == 0 {
		n.StockRefreshWeeks = 0
	}
	n.SellAvailable = n.SellAvailable && game.ShopBuysError("", n) == nil
	if !n.SellAvailable {
		n.Buys = nil
	}
	if !n.Trades() {
		n.ShopDisplay = ""
	}
	if !overlayHasShop(n) {
		overlayDropShop(n)
	}
}

// overlayDropDormantArt takes the art for the other half of the day off an
// object that never shows it.
func overlayDropDormantArt(n *character.NPCData) {
	_ = n.Dialogue.WalkChoices(func(c *character.NPCDialogueChoice) error {
		if c.Prop != nil {
			c.Prop.DormantSprite = ""
		}
		return nil
	})
}

// screenPanel is an object of the catalog whose screens show pictures, or nil:
// all such panels share its sheet.
func (d *overlayDocument) screenPanel() *character.NPCData {
	for _, key := range d.npcKeys() {
		if n := d.npc(key); n.PropModel != nil && n.PropModel.Screens() && n.Sprite != "" {
			return n
		}
	}
	return nil
}

// propShapes lists the shapes an object can take here: screens need a sheet of the
// catalog to show.
func (d *overlayDocument) propShapes(n *character.NPCData) []string {
	return slices.DeleteFunc(n.PropShapes(), func(shape string) bool {
		return (&character.NPCPropModel{Shape: shape}).Screens() && d.screenPanel() == nil
	})
}

// takePropShape gives an object's model a shape and the art that goes with it: a
// device stands without a sprite, or shows the shared sheet on its screens.
func (d *overlayDocument) takePropShape(n *character.NPCData, shape string) {
	panel := d.screenPanel()
	n.PropModel.Shape = shape
	n.HideWhenVisited = n.PropModel.Gathered() // the only value the loader takes
	if !n.PropModel.AlwaysSolid() {
		return
	}
	sheet := ""
	if n.PropModel.Screens() && panel != nil {
		sheet, n.SizeClass = panel.Sprite, panel.SizeClass
	}
	n.Sprite, n.VisitedSprite = sheet, ""
	overlayDropDormantArt(n)
}

// overlayDropLock takes a locked door's requirements off an object that is none.
func overlayDropLock(n *character.NPCData) {
	n.LockLabel, n.DoorKeyItemKeys, n.DoorStatReqs = "", nil, nil
}

// overlayBecomeGuild leaves a valid guild after a type switch. The guild owns its
// ledger and membership-gated portal, so ordinary stock, spells, the service gate,
// all dialogue but the greeting and the Town Portal anchor go; missing terms,
// picture, art and greeting come from an authored guild.
func overlayBecomeGuild(n *character.NPCData) {
	n.RenderCategory = "landmark"
	overlayPresentationDefaults(n, n.RenderCategory)
	n.NoSpin, n.TownPortal, n.HideWhenVisited, n.Spells = true, false, false, nil
	overlayDropShop(n)
	template := overlayAuthoredGuild()
	if n.Guild == nil {
		n.Guild = &character.GuildServiceConfig{}
		if template != nil {
			*n.Guild = *template.Guild
		}
	}
	n.RequiresQuest = ""
	greeting := ""
	if n.Dialogue != nil {
		greeting = n.Dialogue.Greeting
	}
	if greeting == "" && template != nil && template.Dialogue != nil {
		greeting = template.Dialogue.Greeting
	}
	n.Dialogue = &character.NPCDialogue{Greeting: greeting}
	if n.Sprite == "" && template != nil {
		n.Sprite = template.Sprite
	}
	if n.PropModel != nil {
		n.PropModel.Shape = character.NPCPropShapes(character.NPCTypeThievesGuild)[0]
		if n.PropModel.UseSeconds == 0 {
			n.PropModel.UseSeconds = overlayPropUseSeconds
		}
	}
}

// overlayPropUseSeconds is how long using a freshly added 3D model takes.
const overlayPropUseSeconds = 1.2

// overlayAuthoredGuild is the first catalog guild by key, or nil.
func overlayAuthoredGuild() *character.NPCData {
	if character.NPCConfigInstance == nil {
		return nil
	}
	for _, key := range slices.Sorted(maps.Keys(character.NPCConfigInstance.NPCs)) {
		if n := character.NPCConfigInstance.NPCs[key]; n != nil && n.Type == character.NPCTypeThievesGuild && n.Guild != nil {
			return n
		}
	}
	return nil
}

func (v *viewer) overlayObjectFields(d *overlayDocument) []overlayField {
	p := &v.overlay
	if p.selected < 0 || p.selected >= len(d.state.Data.NPCSpawns) {
		return nil
	}
	spawn := d.state.Data.NPCSpawns[p.selected]
	key := spawn.NPCKey
	n := overlayClone(d.npc(key))
	if n == nil {
		return nil
	}
	hadShop := overlayHasShop(n)
	settleShop := func(x *character.NPCData) {
		if hadShop {
			overlaySettleShop(x)
		}
	}
	// Actions edit the draft directly; field edits commit the private copy below.
	edit := func(fn func(x *character.NPCData)) func() {
		return func() {
			d.checkpoint()
			x := d.editNPC(key)
			fn(x)
			settleShop(x)
		}
	}
	var fields []overlayField
	add := func(fs ...overlayField) { fields = append(fields, fs...) }
	nested := func(f overlayField) overlayField { f.depth = 1; return f }
	quests := append([]string{""}, v.overlayQuestIDs()...)
	items := v.overlayCatalog("items")
	opensDialog := !character.IsWalkUpPropType(n.Type)
	canGate := game.EditorServiceGate(key, n)
	here, elsewhere := v.objectUses(d, key)
	locked := v.sharedKeys(d, []string{key}) // the rule the save applies
	isCrate := n.Type == character.NPCTypeLootCrate
	ownQuests := overlayOwnQuests(n)[1:]

	add(overlayField{kind: "token-preview", picture: func() *ebiten.Image { return v.npcPictureAt(n, d.state.Data.NPCSpawns, spawn) }, help: fmt.Sprintf("%s. %s at %d, %d. %s", n.Name, n.Type, spawn.X, spawn.Y, key)})
	for i, c := range d.state.Adventure.Controls {
		if overlayHasAction(n, "adventure_control", c.ID) {
			add(overlayNavigate("Operates switch", c.ID, "Edit the zones, terrain and boss effects.", func() { v.overlaySelect("control", i) }))
		}
	}
	for i, e := range d.state.Adventure.Effects {
		if e.Kind == config.EffectTrap && overlayHasAction(n, "disarm_environment", e.ID) {
			add(overlayNavigate("Disarms trap", e.Name, "Edit the affected pressure plate.", func() { v.overlaySelect("effect", i) }))
		}
	}
	add(overlayAction("Move object", "Click empty walkable ground.", func() { p.tool = "object-move" }))
	if isCrate {
		add(overlayNavigate("Loot object", n.Name, "Change the object and its reward for this tile only.", func() { v.chooseLootObject(d, p.selected) }), v.sharedLink(d, "Edit shared loot", "crates", key), overlayNote(overlayLootDetails(d, key)))
	}

	if idx := d.wardAt(spawn.X, spawn.Y); idx >= 0 {
		add(overlayNavigate("Guardian ward", d.state.Adventure.Wards[idx].Name, "Edit the protection on this placement only.", func() { v.overlaySelect("ward", idx) }))
	} else if !opensDialog && n.Site == nil {
		add(overlayAction("+ Guardian ward", "Protect this placement and choose its guardians.", func() { v.overlaySetWard(d, p.selected, -1) }))
	}
	questPart := game.ActivityRow(n.Dialogue) != nil
	if elsewhere > 0 || here > 1 {
		summary := fmt.Sprintf("Shared definition. Local placements %d. Other maps %d.", here, elsewhere)
		if isCrate {
			summary += " Rewards follow the catalog key in loots.yaml."
		} else if !questPart {
			summary += " Make a local copy to edit this placement alone."
		}
		add(overlayNote(summary))
	}
	if questPart && locked == nil {
		add(overlayNote("This object is one part of a quest, so it has one definition. Edit it here."))
	}
	if !isCrate && !questPart && (elsewhere > 0 || here > 1 || n.EditorOwnerMap != d.key) {
		add(overlayAction("Make local copy", "Give this placement a separate definition without altering the other copies.", func() {
			d.checkpoint()
			newKey := d.newObjectKey()
			d.state.NPCs[newKey] = overlayClone(n)
			d.state.NPCs[newKey].EditorOwnerMap = d.key
			if e := d.state.NPCs[newKey].Encounter; e != nil && e.QuestID != "" {
				e.QuestID = newKey + "_encounter"
			}
			v.overlayRedefine(d, func() { d.state.Data.NPCSpawns[p.selected].NPCKey = newKey })
			v.overlayRemoveUnusedLocalNPC(d, key)
		}))
	}
	// A tile override belongs to the placement even for a shared definition.
	tiles := []string{""}
	for name, t := range v.tileDataByKey {
		if t != nil && t.RenderType == config.TileRenderFloor && !t.IsTeleporter() {
			tiles = append(tiles, name)
		}
	}
	if !slices.Contains(tiles, spawn.GroundTile) {
		tiles = append(tiles, spawn.GroundTile)
	}
	slices.Sort(tiles)
	placementEnd := len(fields)
	ground := overlayField{label: "Ground on this tile", value: spawn.GroundTile, choices: tiles, help: "Overrides the definition for this placement only. Clear to inherit its default floor.", apply: func(value string) error {
		if !slices.Contains(tiles, value) {
			return fmt.Errorf("Select an existing floor")
		}
		if value == spawn.GroundTile {
			return nil
		}
		v.overlayRedefine(d, func() { d.state.Data.NPCSpawns[p.selected].GroundTile = value })
		return nil
	}}

	types := slices.DeleteFunc(slices.Clone(character.NPCTypeOrder), func(kind string) bool {
		return kind == character.NPCTypeLootCrate && config.GetCrateConfig(key) == nil
	})
	typeField := overlayString("Object type", &n.Type, "What using the object does. Crates and spell books never open a dialog; doors use the Door section.", types...)
	applyType := typeField.apply
	typeField.apply = func(s string) error {
		was := n.Type
		if err := applyType(s); err != nil {
			return err
		}
		if was == s {
			return nil
		}
		if !slices.Contains(types, s) {
			return fmt.Errorf("Use + Object and choose a catalog loot object")
		}
		if !character.IsWalkUpPropType(s) && d.wardAt(spawn.X, spawn.Y) >= 0 {
			return fmt.Errorf("Remove the guardian ward before changing its trigger type")
		}
		if !character.IsWalkUpPropType(s) && d.state.Adventure.NoticeForObject([2]int{spawn.X, spawn.Y}) != nil {
			return fmt.Errorf("Clear the notice's Skip after use condition before changing the object type")
		}
		if s != character.NPCTypeSpellLectern {
			n.Lectern = nil
		}
		if s != character.NPCTypeSpellTrader {
			n.Spells = nil
		}
		if s != character.NPCTypeSkillTrainer {
			n.Training = nil
		}
		if s != character.NPCTypeEncounter {
			n.Summons = nil
			n.Site = nil
			n.SteamWhenVisited = false
			n.QuestPanel = ""
		}
		if s == character.NPCTypeSpellLectern {
			n.Lectern = &character.NPCLectern{}
		}
		if s == character.NPCTypeDoor || character.IsWalkUpPropType(s) {
			overlayDropShop(n)
			n.RequiresQuest = ""
			n.Dialogue = nil
		}
		if s == character.NPCTypeDoor {
			n.Dialogue = &character.NPCDialogue{}
			overlayPresentationDefaults(n, "door")
			n.NoSpin = false
			n.RenderCategory, n.SizeClass, n.GridSpanTiles, n.GridSpanDir = "door", "full_tile", 0, ""
			if n.DoorBehavior == "" {
				n.DoorBehavior = character.NPCDoorBehaviorLocked
			}
		} else if was == character.NPCTypeDoor {
			n.RenderCategory = "scenery"
			n.DoorBehavior, n.DoorControl = "", ""
			overlayDropLock(n)
		}
		if s != character.NPCTypeEncounter {
			n.Encounter = nil
		}
		if s == character.NPCTypeThievesGuild {
			overlayBecomeGuild(n)
		} else {
			n.Guild = nil
			// The new type cannot carry a model of another type's shape.
			if n.PropModel != nil && !slices.Contains(character.NPCPropShapes(s), n.PropModel.Shape) {
				n.PropModel = nil
			}
		}
		return nil
	}

	if !isCrate || config.GetCrateConfig(key) == nil {
		add(typeField)
	}
	add(overlayHeading("Identity"),
		overlayInfo("Definition key", key, "The catalog key this placement uses."),
		overlayString("Name", &n.Name, "Shown in the interaction prompt and the dialog title."),
		overlayString("Prompt verb", &n.PromptVerb, "The words between Press SPACE to and the name. Leave empty for the game's default."),
		overlayString("Palette description", &n.Description, "Shown only in the Maps palette tooltip."),
		overlayList("Palette biomes", &n.Biomes, "Biomes whose Maps palette offers this object. Empty offers it everywhere.", v.overlayBiomes()))

	// Appearance.
	add(overlayHeading("Appearance"))
	if n.Type == character.NPCTypeDoor {
		add(overlayInfo("Presentation", "door", "Doors always stand across their doorway."))
	} else if only := n.OnlyRenderCategory(); only != "" && only == n.RenderCategory {
		why := "A 3D model is always scenery. Remove the model to choose another presentation."
		switch {
		case n.Type == character.NPCTypeThievesGuild:
			why = "A guild is always a landmark."
		case n.QuestPanel == character.QuestPanelReceiver:
			why = "A receiver is always its 3D model. Clear Quest device panel first to choose another presentation."
		}
		add(overlayInfo("Presentation", only, why))
	} else {
		f := overlayString("Presentation", &n.RenderCategory, overlayPresentationHelp(), overlayPresentations...)
		apply := f.apply
		f.apply = func(s string) error {
			if err := apply(s); err != nil {
				return err
			}
			overlayPresentationDefaults(n, s)
			return nil
		}
		add(f)
	}
	alwaysSolid := n.PropModel != nil && n.PropModel.AlwaysSolid()
	if n.RenderCategory != "invisible" {
		if !alwaysSolid {
			sprites := v.overlaySprites()
			add(overlayString("Sprite", &n.Sprite, "Art shown in the world.", sprites...),
				overlayString("Sprite after use", &n.VisitedSprite, "Optional art once the object has been used, for example an emptied barrel.", append([]string{""}, sprites...)...))
		} else if n.PropModel.Screens() {
			add(overlayString("Sprite", &n.Sprite, "The pictures on its screens: one sheet, four across and two down.", v.overlaySprites()...))
		}
		sizes, fits := []string{}, []string{}
		for _, size := range slices.Sorted(maps.Keys(v.cfg.Graphics.SizeClasses)) {
			if n.RenderCategory == "npc" || !config.IsPropSizeClass(size) {
				continue
			}
			sizes = append(sizes, size)
			sized := *n
			sized.SizeClass = size
			if game.ValidateNPCVisualSizes(map[string]*character.NPCData{key: &sized}, v.cfg.Graphics.SizeClasses) == nil {
				fits = append(fits, size)
			}
		}
		help := "Full tile is exactly one tile high."
		// Where none fits, the size is not what is wrong.
		if len(fits) > 0 && len(fits) < len(sizes) {
			sizes, help = fits, help+" The list holds the sizes this object can have: the party must see the disc over a plates panel from above."
		}
		if len(sizes) > 0 {
			add(overlayString("Size", &n.SizeClass, help, sizes...))
		}
	}
	if !slices.Contains(tiles, n.GroundTile) {
		tiles = append(tiles, n.GroundTile)
	}
	add(overlayString("Default ground", &n.GroundTile, "Used where a placement has no ground override.", tiles...))
	hung := n.Site != nil && n.Site.Kind == character.SiteDrape // turned by its tree
	if (n.RenderCategory == "scenery" || n.RenderCategory == "landmark") && n.PropModel == nil && !hung {
		add(overlayBool("Keep still (no spin)", &n.NoSpin, "Scenery and landmark sprites slowly turn around their own axis. Turn this on to keep the object at its fixed angle. People always turn to face the party."))
	}
	if n.RenderCategory == "wide_landmark" {
		dir := map[string]string{"e": "east", "s": "south"}[n.GridSpanDir]
		dirField := overlayString("Facade direction", &dir, "The facade spans from this tile toward the east or the south.", "east", "south")
		applyDir := dirField.apply
		dirField.apply = func(s string) error {
			if err := applyDir(s); err != nil {
				return err
			}
			n.GridSpanDir = map[string]string{"east": "e", "south": "s"}[s]
			return nil
		}
		width := overlayInt("Facade width (tiles)", &n.GridSpanTiles, "2 to 4 tiles.")
		applyWidth := width.apply
		width.apply = func(s string) error {
			err := applyWidth(s)
			if !slices.Contains(game.FacadeModels(n.GridSpanTiles), n.FacadeModel) {
				n.FacadeModel = ""
			}
			return err
		}
		add(width, dirField,
			overlayBool("Backed by a wall", &n.WallBacked, "Draw the facade flush against the wall behind it."))
		if models := game.FacadeModels(n.GridSpanTiles); len(models) > 0 {
			add(overlayString("3D building", &n.FacadeModel, "The solid building that stands here while 3D Props is on, as deep as it is wide. Walls and scenery it covers are not drawn then. (none): the flat picture.", append([]string{""}, models...)...))
		}
		if s := n.CrystalShimmer; s == nil {
			add(overlayAction("Add crystal shimmer", "Animated glints on crystals in the facade art.", edit(func(x *character.NPCData) {
				x.CrystalShimmer = &character.CrystalShimmer{IntervalSeconds: 6, DurationSeconds: 1.5, Crystals: []character.FacadeCrystal{{Center: [2]float64{0.5, 0.5}, Radius: [2]float64{0.1, 0.1}, Color: [3]int{200, 230, 255}}}}
			})))
		} else {
			add(overlayFloat("Shimmer interval (seconds)", &s.IntervalSeconds, "Time between glints."), overlayFloat("Shimmer duration (seconds)", &s.DurationSeconds, "Length of one glint; at most the interval."))
			for i := range s.Crystals {
				c := &s.Crystals[i]
				add(nested(overlayNumbers(fmt.Sprintf("Crystal %d centre (x, y)", i+1), []*float64{&c.Center[0], &c.Center[1]}, "Position in the sprite, 0 to 1 on each axis.", 0, 1)),
					nested(overlayNumbers(fmt.Sprintf("Crystal %d radius (x, y)", i+1), []*float64{&c.Radius[0], &c.Radius[1]}, "Size in the sprite, 0 to 1; must stay inside the art.", 0, 1)),
					nested(overlayRGB(fmt.Sprintf("Crystal %d colour (r, g, b)", i+1), &c.Color, "Glint colour, 0 to 255 per channel.")),
					nested(overlayAction(fmt.Sprintf("Remove crystal %d", i+1), "Remove this glint area.", edit(func(x *character.NPCData) {
						x.CrystalShimmer.Crystals = slices.Delete(x.CrystalShimmer.Crystals, i, i+1)
					}))))
			}
			add(overlayAction("Add crystal", "Add another glint area.", edit(func(x *character.NPCData) {
				x.CrystalShimmer.Crystals = append(x.CrystalShimmer.Crystals, character.FacadeCrystal{Center: [2]float64{0.5, 0.5}, Radius: [2]float64{0.1, 0.1}, Color: [3]int{200, 230, 255}})
			})), overlayAction("Remove crystal shimmer", "Remove the glint animation.", edit(func(x *character.NPCData) { x.CrystalShimmer = nil })))
		}
	}
	// A model the chosen presentation cannot carry stays here to be removed.
	shapes, panelShape := d.propShapes(n), character.QuestPanelShape(n.QuestPanel)
	if panelShape != "" {
		shapes = []string{panelShape}
	}
	if n.PropModel != nil || len(shapes) > 0 && (n.RenderCategory == "scenery" || n.Type == character.NPCTypeThievesGuild || n.Type == character.NPCTypeDoor) {
		if m := n.PropModel; m == nil {
			add(overlayAction("Add 3D model", "Draw the object as a lit 3D model instead of a flat sprite.", edit(func(x *character.NPCData) {
				x.PropModel = &character.NPCPropModel{Body: [3]int{133, 88, 48}, Trim: [3]int{80, 79, 75}}
				d.takePropShape(x, shapes[0])
				if x.PropModel.UsedUp() {
					x.PropModel.UseSeconds = overlayPropUseSeconds
				}
			})))
		} else {
			afterModel := "Draw the flat sprite again."
			if alwaysSolid {
				afterModel = "This shape has no flat form: choose a sprite afterwards."
			}
			shape := overlayString("Model shape", &m.Shape, "Built-in model.", shapes...)
			shape.apply = func(s string) error { d.takePropShape(n, s); return nil }
			add(overlayHeading("3D model"), shape)
			if n.Site == nil || n.Site.Kind != character.SiteDisguise { // a disguise leans on the tree beside it
				add(overlaySignedFloat("Rotation (degrees)", &m.YawDegrees, "Turns the model around its vertical axis as this map lies; the open world turns it with the map. A door counts from its doorway.", -360, 360))
			}
			add(overlayRGB("Body colour (r, g, b)", &m.Body, "Main colour, 0 to 255 per channel."),
				overlayRGB("Trim colour (r, g, b)", &m.Trim, "Accent colour, 0 to 255 per channel."))
			if m.UsedUp() {
				add(overlayFloat("Use time (seconds)", &m.UseSeconds, "How long using the object takes. Must be positive."))
			}
			add(overlayFloat("Light radius (tiles)", &m.LightRadiusTiles, "0 for no light. Light radius and strength are set together."),
				overlayFloat("Light strength (0 to 1)", &m.LightIntensity, "0 for no light."))
			if n.QuestPanel != character.QuestPanelReceiver {
				add(overlayAction("Remove 3D model", afterModel, edit(func(x *character.NPCData) { x.PropModel = nil })))
			}
		}
	}
	if n.Type == character.NPCTypeEncounter {
		panel := overlayString("Quest device panel", &n.QuestPanel, "Optional. Opens a panel worked with the mouse: receiver takes one shape per element and needs the receiver 3D model, plates is the board of the quest's plates objective.", append([]string{""}, character.QuestPanels...)...)
		setPanel := panel.apply
		panel.apply = func(s string) error {
			if err := setPanel(s); err != nil {
				return err
			}
			if shape := character.QuestPanelShape(s); shape != "" && n.PropModel != nil {
				d.takePropShape(n, shape)
			}
			return nil
		}
		add(panel,
			overlayBool("Steam after use", &n.SteamWhenVisited, "Show a pale steam plume once the object has been used, like a closed valve."),
			overlayBool("Transparent (activity prop)", &n.Transparent, "Required for quest activity scenery. No other effect."))
	}

	if canEditSite(n) {
		add(v.questSiteFields(d, n)...)
	}

	// Availability. A condition the game does not take here, as none on a quest
	// site, is on the page only to be cleared.
	free := n.Site == nil
	add(overlayHeading("Availability"))
	if free || n.MinPartyLevel != 0 {
		add(overlayInt("Minimum party level", &n.MinPartyLevel, "Hidden until the party reaches this level. 0: no requirement."))
	}
	if free || n.AppearsAfter != "" {
		add(overlayString("Appears after quest", &n.AppearsAfter, "Hidden until this quest is done. Empty: always present.", v.overlayGateQuests("", n.AppearsAfter)...))
	}
	if n.NightOnly || free && n.Dialogue.FirstChoice(func(c *character.NPCDialogueChoice) bool { return game.PartCountsByDay(c, v.overlayQuestDefs()) }) == nil {
		night := overlayBool("Night only", &n.NightOnly, "Present only at night.")
		setNight := night.apply
		night.apply = func(s string) error {
			if err := setNight(s); err != nil {
				return err
			}
			if n.NightOnly {
				overlayDropDormantArt(n)
			}
			return nil
		}
		add(night)
	}
	// With a 3D model the shape decides: offered only to clear what does not fit it.
	gathered := n.PropModel != nil && n.PropModel.Gathered()
	if n.HideWhenVisited != gathered || free && n.PropModel == nil && n.Type != character.NPCTypeThievesGuild && !canGate {
		add(overlayBool("Hide after use", &n.HideWhenVisited, "Disappears once used. Use only when its action records a visit."))
	}
	if canGate || n.RequiresQuest != "" {
		add(overlayString("Requires completed quest", &n.RequiresQuest, "Services stay closed until this quest is done.", v.overlayGateQuests("", n.RequiresQuest)...))
	}
	if free || n.TalkTag != "" {
		add(overlayString("Interaction tag", &n.TalkTag, "Optional quest objective tag credited when the player interacts, even before a refusal."))
	}
	if free || n.RejectsLich {
		add(overlayBool("Refuses a Lich", &n.RejectsLich, "Will not speak to a party that includes a Lich."))
	}
	if n.Type == character.NPCTypeThievesGuild {
		add(overlayInfo("Town Portal", "Unlocked with membership", "Guild entrances appear separately from ordinary region destinations."))
	} else {
		add(overlayBool("Town Portal arrival point", &n.TownPortal, "Town Portal brings the party to this object in its region."))
	}

	// Dialogue.
	if opensDialog && n.Site == nil {
		if n.Dialogue == nil {
			n.Dialogue = &character.NPCDialogue{}
		}
		g := n.Dialogue
		add(overlayHeading("Dialogue"), overlayString("Greeting", &g.Greeting, "Text shown when the dialog opens."))
		if n.Type == character.NPCTypeSerpentPortal {
			add(overlayString("Line above the input", &g.ChoicePrompt, "Tells the player to type a destination. The portal needs it and a greeting."))
		} else if len(g.Choices) > 0 || g.ChoicePrompt != "" || n.DoorBehavior == character.NPCDoorBehaviorLocked || len(n.Summons) > 0 {
			add(overlayString("Question before actions", &g.ChoicePrompt, "Optional line above the action list."))
		}
		if g.VisitedMessage != "" || (!n.HideWhenVisited && n.Type != character.NPCTypeSerpentPortal && (len(g.Choices) > 0 || n.Encounter != nil)) {
			add(overlayString("Message after use", &g.VisitedMessage, "Shown once the object has been used."))
		}
		if len(ownQuests) > 0 || n.QuestPanel != "" || g.ActiveMessage != "" {
			add(overlayString("Message while a quest is active", &g.ActiveMessage, "Shown while this object's quest is in progress. A receiver panel needs it."))
		}
		if len(ownQuests) > 0 || g.CompletedMessage != "" {
			add(overlayString("Message after the quest", &g.CompletedMessage, "Shown once its quest is completed."))
		}
		if g.QuestGreeting != "" || game.EditorReadsQuestGreeting(key, n) {
			add(overlayString("Greeting before the quest", &g.QuestGreeting, "Shown while the services or the way in still wait for a completed quest, and over the quests of a shop with its own Quests or Talk tab."))
		}
		if len(v.overlayDialogueRows(d, key, nil)) > 0 {
			add(overlayAction("+ Add dialogue action", "Choose an action for this object.", func() { v.overlayAddChoice(d, nil) }))
		}
		for i, c := range g.Choices {
			if c == nil {
				continue
			}
			path := []int{i}
			add(nested(overlayNavigate(c.Text, "Action: "+c.Action, "Edit this dialogue action and its settings.", func() { v.overlaySelect("choice", p.selected); p.choicePath = path })))
		}
		if len(ownQuests) > 0 || len(g.QuestMessages) > 0 {
			add(overlayHeading("Quest messages"))
			ids := make([]string, 0, len(g.QuestMessages))
			for id := range g.QuestMessages {
				ids = append(ids, id)
			}
			sort.Strings(ids)
			for _, id := range ids {
				msg := g.QuestMessages[id]
				set := func(label string, field *string, help string) overlayField {
					f := overlayString(id+": "+label, field, help)
					apply := f.apply
					f.apply = func(s string) error {
						if err := apply(s); err != nil {
							return err
						}
						g.QuestMessages[id] = msg
						return nil
					}
					return nested(f)
				}
				add(set("offer", &msg.Offer, "Shown when the quest is offered."))
				if msg.ConfirmationArt+msg.ConfirmationQuote+msg.ConfirmationBody != "" || game.QuestTakesConfirmation(g, id, v.overlayQuestDefs()[id]) {
					add(set("confirmation art", &msg.ConfirmationArt, "Illustration sprite for the decision before accepting. Set all three confirmation fields together."),
						set("confirmation quote", &msg.ConfirmationQuote, "The giver's line above the objective."),
						set("confirmation body", &msg.ConfirmationBody, "Objective. Use {target_count}, {item_count} for a single delivery, or {gold} for the reward."))
				}
				add(set("accepted", &msg.Accepted, "The giver's parting words, said in the open conversation as the party accepts. Required for a quest given here. Skipped when taking it completes it at once."),
					set("in progress", &msg.Active, "Shown while it is in progress."),
					set("completed", &msg.Completed, "Shown after it is completed."),
					set("ineligible", &msg.Ineligible, "Shown when the party cannot take it yet."),
					set("party too young", &msg.LevelLocked, "Shown when the party is below the quest's minimum level."),
					set("refuses undead", &msg.RejectedUndead, "Shown when the quest refuses an undead party."),
					nested(overlayAction("Remove messages for "+id, "Use the default quest texts. A quest given here still needs its parting words.", edit(func(x *character.NPCData) { delete(x.Dialogue.QuestMessages, id) }))))
			}
			if len(ownQuests) > 0 {
				add(overlayAction("+ Add quest messages", "Custom texts for one quest this object offers or takes in.", func() {
					v.overlayChoose("Quest messages", "Choose a quest offered or accepted by this object.", ownQuests, func(id string) error {
						d.checkpoint()
						x := d.editNPC(key)
						if x.Dialogue.QuestMessages == nil {
							x.Dialogue.QuestMessages = map[string]character.NPCQuestMessages{}
						}
						if _, ok := x.Dialogue.QuestMessages[id]; !ok {
							x.Dialogue.QuestMessages[id] = character.NPCQuestMessages{}
						}
						return nil
					})
				}))
			}
		}
	}

	// Services.
	if s := n.Guild; s != nil {
		add(overlayHeading("Guild membership"),
			overlayInt("One-time gold fee", &s.MembershipGold, "Paid once by the party."),
			overlayInt("Doors opened without keys", &s.NonKeyDoorsOpened, "Successful force or lockpick openings required before joining. Keys do not count."),
			overlayString("Merchant miniature", &s.Art.Merchant, "Guild report art."),
			overlayString("Town miniature", &s.Art.Town, "Guild location art."),
			overlayString("Dungeon miniature", &s.Art.Dungeon, "Guild report art."),
			overlayString("Creature miniature", &s.Art.Creature, "Guild report art."),
			overlayString("Wildlife miniature", &s.Art.Wildlife, "Guild report art."),
			overlayString("Caravan miniature", &s.Art.Caravan, "Guild report art."))
	}
	// The game's own dialog dispatch decides whether a shop here is ever drawn.
	shop := game.NPCShopOffer(key, n)
	if opensDialog && hadShop {
		add(overlayHeading("Shop"))
		switch {
		case !shop.Drawn && n.HideWhenVisited:
			add(overlayInfo("Shop is hidden", "Hide after use is on", "The object would leave for good and take its shop along. Turn off Hide after use."))
		case !shop.Drawn:
			add(overlayInfo("Shop is hidden", "Opens the "+shop.Dialog+" dialog", "That dialog has no shop. Remove the stock, or the service that takes priority."))
		case shop.NeedsFlag && !n.ShopDialogue:
			add(overlayInfo("Shop is hidden", "Dialogue actions open first", "Turn on Shop together with dialogue."))
		}
		moneys := v.overlayCatalog("currencies")
		add(
			overlayString("Currency", &n.Currency, "Empty: gold. arena_points: the arena victory currency. item:<key>: prices are counts of that item. Only a gold shop buys from the party.", append([]string{"", character.CurrencyArenaPoints}, overlayPrefixed(character.CurrencyItemPrefix, moneys)...)...))
		if n.Trades() || n.ShopDisplay != "" {
			add(overlayString("Shop display art", &n.ShopDisplay, "Decorative art over the shop's top rail. Empty: none.", v.overlayShopDisplays()...))
		}
		if n.SellAvailable || game.ShopBuysError(key, n) == nil {
			add(overlayBool("Buys from the party", &n.SellAvailable, "The party can sell items here."))
		}
		if n.SellAvailable {
			add(v.overlayItemCountFields(n.Buys, "Pays for ", "Flat gold per unit, paid instead of the value price. 0 removes the offer.",
				"+ Add special offer", "A good this merchant pays a fixed price for; it glows in the bag at this shop.", items,
				func(k string) int {
					if def, ok := config.GetItemDefinition(k); ok && def.Value > 0 {
						return def.Value // start from the ordinary offer
					}
					return 1
				}, edit, func(x *character.NPCData) *map[string]int { return &x.Buys })...)
		}
		if len(n.Inventory) > 0 {
			add(overlayInt("Restock every (weeks)", &n.StockRefreshWeeks, "0 keeps stock until sold out."))
		}
		together := "Gives the shop and the dialogue actions a tab each."
		if shop.NeedsFlag {
			together += " Required here: without it the actions hide the shop."
		}
		add(overlayBool("Shop together with dialogue", &n.ShopDialogue, together))
		if n.ArenaBoard || shop.Tabbed {
			add(overlayBool("Arena champions board", &n.ArenaBoard, "Adds the champions' leaderboard tab, as the arena gladiators have. Shows beside dialogue actions only."))
		}
		// The rack is priced and untabbed: it goes with no tab and no barter.
		apart := slices.ContainsFunc(n.Inventory, func(it *character.NPCItem) bool { return it != nil && (it.Tab != "" || len(it.Barter) > 0) })
		if n.StockWeaponsRarity != "" || !apart {
			add(overlayString("General weapons by rarity", &n.StockWeaponsRarity, "Also sells the weapons of this rarity from the general catalog group, at the price below. Not for a shop with tabs or barter.", v.overlayWeaponRarities()...),
				overlayInt("Price of those weapons", &n.StockWeaponsCost, "Required with a rarity."))
		}
		for i, it := range n.Inventory {
			if it == nil {
				continue
			}
			label := fmt.Sprintf("Stock %d", i+1)
			add(nested(overlayString(label+" ware", &it.Key, "weapons.yaml or items.yaml key of the ware. Gathering ingredients sell only for other ingredients.", v.overlayWares(it)...)),
				nested(overlayInt(label+" price", &it.Cost, "In the shop's currency, or a count of the item it is paid in. 0 uses the ware's own value; a price paid in an item needs its count.")),
				nested(overlayInt(label+" quantity", &it.Quantity, "-1 never sells out; 0 means one copy.")),
				nested(overlayString(label+" tab", &it.Tab, "Optional shop tab. Use tabs for every entry or none, and none beside weapons sold by rarity; a tab is all barter or all priced.")),
				nested(overlayString(label+" paid in item", &it.CurrencyItem, "Optional item key used as the price instead of the shop currency.", append([]string{""}, moneys...)...)),
				nested(overlayInt(label+" extra gold", &it.GoldCost, "Gold surcharge on top of an item price.")),
				nested(overlayString(label+" requires quest", &it.RequiresQuest, "Optional: on the shelf only after this quest is finished and its rewards claimed.", v.overlayGateQuests("", it.RequiresQuest)...)))
			for _, f := range v.overlayItemCountFields(it.Barter, label+" barter: ", "Goods paid for one unit instead of any price. 0 removes the good.",
				"+ Add barter good to "+strings.ToLower(label), "Price this entry in goods (at most two); leave price, currency and extra gold empty.", items,
				func(string) int { return 1 }, edit, func(x *character.NPCData) *map[string]int { return &x.Inventory[i].Barter }) {
				add(nested(f))
			}
			add(nested(overlayAction("Remove "+strings.ToLower(label), "Remove this stock entry.", edit(func(x *character.NPCData) { x.Inventory = slices.Delete(x.Inventory, i, i+1) }))))
		}
		add(overlayAction("+ Add stock", "Add an item to the shop.", edit(func(x *character.NPCData) {
			x.Inventory = append(x.Inventory, &character.NPCItem{Quantity: 1})
		})))
	} else if opensDialog && n.Type != character.NPCTypeDoor && shop.Drawn {
		add(overlayAction("+ Add shop", "Let this object sell items.", edit(func(x *character.NPCData) {
			x.Inventory = append(x.Inventory, &character.NPCItem{Quantity: 1})
			x.ShopDialogue = shop.NeedsFlag
		})))
	}
	if n.Type == character.NPCTypeSpellTrader {
		add(overlayHeading("Spells for sale"))
		ids := make([]string, 0, len(n.Spells))
		for id := range n.Spells {
			ids = append(ids, id)
		}
		sort.Strings(ids)
		for _, id := range ids {
			sp := n.Spells[id]
			if sp == nil {
				continue
			}
			add(nested(overlayInt(id+" price", &sp.Cost, "Gold price. Name and description come from spells.yaml.")),
				nested(overlayAction("Remove "+id, "Stop selling this spell.", edit(func(x *character.NPCData) { delete(x.Spells, id) }))))
		}
		if unsold := overlayUnused(v.overlayCatalog("spells"), n.Spells); len(unsold) > 0 { // a chooser with no list takes free text
			add(overlayAction("+ Add spell", "Sell another spell.", func() {
				v.overlayChoose("Spell for sale", "Choose a spell.", unsold, func(id string) error {
					d.checkpoint()
					x := d.editNPC(key)
					if x.Spells == nil {
						x.Spells = map[string]*character.NPCSpell{}
					}
					x.Spells[id] = &character.NPCSpell{Cost: 500}
					return nil
				})
			}))
		}
		if g := n.Dialogue; g != nil {
			add(overlayString("Not enough gold", &g.InsufficientGold, "Shown when the party cannot pay."),
				overlayString("Spell already known", &g.AlreadyKnown, "Shown when the buyer already knows the spell."),
				overlayString("Purchase done", &g.Success, "Shown after a purchase."))
		}
	}
	if n.Type == character.NPCTypeSkillTrainer {
		add(overlayHeading("Training"))
		for next := character.MasteryExpert; next <= character.MasteryGrandMaster; next++ {
			tier := config.MasteryKey(int(next))
			cost := n.Training[tier]
			f := overlayInt(next.String()+" training price", &cost, "Gold price to reach this mastery. 0: not offered.")
			apply := f.apply
			f.apply = func(s string) error {
				if err := apply(s); err != nil {
					return err
				}
				if n.Training == nil {
					n.Training = map[string]int{}
				}
				if cost <= 0 {
					delete(n.Training, tier)
				} else {
					n.Training[tier] = cost
				}
				return nil
			}
			add(f)
		}
	}
	if n.Type == character.NPCTypeDoor {
		var controls []string
		for _, c := range d.state.Adventure.Controls {
			controls = append(controls, c.ID)
		}
		kind := overlayString("Door kind", &n.DoorBehavior, "locked: opens with a key or a stat check. champion_portcullis: opens after the arena duel. control_shield: a switch on this map opens it for the rest of the run; a map that opens on a schedule closes it again at each fresh visit.", character.NPCDoorBehaviorLocked, character.NPCDoorBehaviorChampionPortcullis, character.NPCDoorBehaviorControlShield)
		set := kind.apply
		kind.apply = func(value string) error {
			shield := value == character.NPCDoorBehaviorControlShield
			if shield && len(controls) == 0 {
				return fmt.Errorf("Use + Switch above the map to place this door's switch first")
			}
			if err := set(value); err != nil {
				return err
			}
			if value != character.NPCDoorBehaviorLocked {
				overlayDropLock(n)
			}
			if !shield {
				n.DoorControl = ""
			} else if n.DoorControl == "" {
				n.DoorControl = controls[0]
			}
			return nil
		}
		add(overlayHeading("Door"), kind)
		if n.DoorBehavior == character.NPCDoorBehaviorControlShield {
			add(overlayString("Opened by switch", &n.DoorControl, "The switch on this map that takes the door down.", controls...))
		}
		if n.DoorBehavior == character.NPCDoorBehaviorLocked {
			add(overlayString("Lock word", &n.LockLabel, "One adjective used in door messages: 'The <word> door will not budge'. Empty uses 'locked'."),
				overlayList("Opening keys", &n.DoorKeyItemKeys, "Items that unlock the door. Only items marked door_key are offered.", overlayDoorKeys()))
			for i := range n.DoorStatReqs {
				r := &n.DoorStatReqs[i]
				add(nested(overlayString(fmt.Sprintf("Check %d stat", i+1), &r.Stat, "A party member with enough of this stat can force the door.", "Might", "Intellect")),
					nested(overlayInt(fmt.Sprintf("Check %d value", i+1), &r.Value, "Required stat value.")),
					nested(overlayAction(fmt.Sprintf("Remove check %d", i+1), "Remove this stat check.", edit(func(x *character.NPCData) { x.DoorStatReqs = slices.Delete(x.DoorStatReqs, i, i+1) }))))
			}
			add(overlayAction("+ Add stat check", "Let a strong or clever hero force the door.", edit(func(x *character.NPCData) {
				x.DoorStatReqs = append(x.DoorStatReqs, character.NPCDoorStatReq{Stat: "Might", Value: 30})
			})))
		}
	}
	if n.Type == character.NPCTypeSpellLectern {
		if n.Lectern == nil {
			add(overlayHeading("Spell book"), overlayAction("Set up the spell book", "Choose which spell this book teaches.", edit(func(x *character.NPCData) { x.Lectern = &character.NPCLectern{} })))
		} else {
			spell := overlayString("Teaches spell", &n.Lectern.Spell, "A fixed spell replaces the pool. Clear it to choose a random spell pool.", append([]string{""}, v.overlayCatalog("spells")...)...)
			set := spell.apply
			spell.apply = func(value string) error {
				if err := set(value); err != nil {
					return err
				}
				if value != "" {
					n.Lectern.Pool = nil
				}
				return nil
			}
			add(overlayHeading("Spell book"), spell)
			if n.Lectern.Spell == "" {
				add(overlaySequence("Random spell pool", &n.Lectern.Pool, "One spell from this list is taught at random.", v.overlayCatalog("spells")))
			}
		}
	}
	if n.Type == character.NPCTypeEncounter && n.Site == nil {
		add(overlayHeading("Combat encounter"))
		add(v.overlayEncounterFields(d, n, edit)...)
		// The game lays the summons over any other dialogue action.
		canSummon := game.EditorCanSummon(key, n)
		if canSummon || len(n.Summons) > 0 {
			add(overlayHeading("Statue summons"))
		}
		monsters := v.overlayEncounterMonsters()
		for i, s := range n.Summons {
			if s == nil {
				continue
			}
			label := fmt.Sprintf("Summon %d", i+1)
			add(nested(overlayString(label+" statuette", &s.Statuette, "Quest item placed on the statue.", v.overlayCatalog("quest_items")...)),
				nested(overlayString(label+" monster", &s.Monster, "Creature that answers.", monsters...)),
				nested(overlayString(label+" choice text", &s.Label, "Dialog choice for this summon.")),
				nested(overlayString(label+" quest", &s.QuestID, "Optional quest that must be active.", quests...)),
				nested(overlayString(label+" locked reply", &s.LockedResponse, "Shown while the quest condition is not met.")),
				nested(overlayAction("Remove "+strings.ToLower(label), "Remove this summon.", edit(func(x *character.NPCData) { x.Summons = slices.Delete(x.Summons, i, i+1) }))))
		}
		if canSummon {
			add(overlayAction("+ Add summon", "Placing a statuette on this object summons a creature.", edit(func(x *character.NPCData) {
				x.Summons = append(x.Summons, &character.NPCSummon{Label: "Place the statuette."})
			})))
		}
	}
	if locked != nil {
		for i := placementEnd; i < len(fields); i++ {
			f := &fields[i]
			if f.interactive() && f.kind != "navigation" {
				f.disabled = true
				f.help = locked.Error()
				if isCrate && elsewhere > 0 {
					f.help = "Use Loot object to switch catalog entries for this placement."
				}
			}
		}
	}
	// Field reads stay pure: commit the private copy only after a successful edit.
	for i := range fields {
		if apply := fields[i].apply; apply != nil {
			fields[i].apply = func(value string) error {
				if err := apply(value); err != nil {
					return err
				}
				settleShop(n)
				v.overlayRedefine(d, func() { d.state.NPCs[key] = n })
				return nil
			}
		}
	}
	fields = append(fields, overlayHeading("Placement"), ground)
	if can, quarters := n.Turnable(); can || spawn.Turn != 0 {
		turned := spawn
		turn := overlaySignedFloat("Rotation on this tile (degrees)", &turned.Turn, "Rotates only this object, clockwise from the way it stands at 0. Others of its kind stay as they are. On the Maps page R does the same.", -360, 360)
		if quarters {
			turn.choices = []string{"0", "90", "180", "270"}
		}
		typed := turn.apply
		turn.apply = func(value string) error {
			if err := typed(value); err != nil {
				return err
			}
			if err := v.turnFits(d.state.Data, d.state.Laid, &turned, d.npc, p.selected); err != nil {
				return err
			}
			v.overlayRedefine(d, func() { d.state.Data.NPCSpawns[p.selected].Turn = turned.Turn })
			return nil
		}
		fields = append(fields, turn)
	}
	return v.objectSections(fields)
}

func (v *viewer) overlayEncounterFields(d *overlayDocument, n *character.NPCData, edit func(func(*character.NPCData)) func()) []overlayField {
	key := d.state.Data.NPCSpawns[v.overlay.selected].NPCKey
	if n.Encounter == nil {
		return []overlayField{overlayAction("Add combat encounter", "Configure monsters and rewards, then add a Fight action.", edit(func(x *character.NPCData) {
			x.Encounter = &character.NPCEncounter{Type: "combat", QuestID: key + "_encounter", FirstVisitOnly: true, Rewards: &monster.EncounterRewards{}}
		}))}
	}
	e := n.Encounter
	once := overlayBool("Offer only once", &e.FirstVisitOnly, "The fight is offered once: the object counts as used as soon as the fight starts, win or lose.")
	if e.FirstVisitOnly && e.ComesOnce() {
		once = overlayInfo(once.label, "Yes", "A fight with a quest log ID or captured heroes is always offered once: the object counts as used as soon as the fight starts, win or lose.")
	}
	out := []overlayField{once, overlayString("Quest log ID", &e.QuestID, "Unique save identity for this fight."), overlayString("Quest log title", &e.QuestName, "Name in the quest log."), overlayString("Quest log description", &e.QuestDescription, "Objective text in the quest log."), overlayString("Fight announcement", &e.StartMessage, "Message when the fight begins.")}
	keys := v.overlayEncounterMonsters()
	for i, m := range e.Monsters {
		if m == nil {
			continue
		}
		out = append(out, overlayString(fmt.Sprintf("Group %d monster", i+1), &m.Type, "Monster to spawn.", keys...), overlayInt(fmt.Sprintf("Group %d minimum", i+1), &m.CountMin, "Minimum count."), overlayInt(fmt.Sprintf("Group %d maximum", i+1), &m.CountMax, "Maximum count."), overlayAction(fmt.Sprintf("Remove group %d", i+1), "Remove this monster group.", edit(func(x *character.NPCData) {
			x.Encounter.Monsters = slices.Delete(x.Encounter.Monsters, i, i+1)
		})))
	}
	out = append(out, overlayAction("Add monster group", "Adds one monster; choose its kind and count.", edit(func(x *character.NPCData) {
		x.Encounter.Monsters = append(x.Encounter.Monsters, &character.EncounterMonster{Type: keys[0], CountMin: 1, CountMax: 1})
	})))
	if e.Rewards == nil {
		e.Rewards = &monster.EncounterRewards{}
	}
	r := e.Rewards
	out = append(out, overlayHeading("Victory rewards"), overlayInt("Gold", &r.Gold, "Gold awarded on victory."), overlayInt("Experience", &r.Experience, "Experience awarded on victory."), overlayString("Victory message", &r.CompletionMessage, "Shown after every monster of the fight is defeated."), overlayBool("Frees captured heroes", &r.FreesCaptives, "On victory, imprisoned heroes join the reserve roster."))
	chests := []*monster.TreasureChestReward{}
	if r.TreasureChest != nil {
		chests = append(chests, r.TreasureChest)
	}
	for i := range r.TreasureChests {
		chests = append(chests, &r.TreasureChests[i])
	}
	for i, c := range chests {
		label := fmt.Sprintf("Chest %d", i+1)
		out = append(out, v.chestFields(d, label, (*config.MapTreasureChestRewardConfig)(c))...)
		out = append(out, overlayAction("Remove "+strings.ToLower(label), "Remove this chest reward.", edit(func(x *character.NPCData) {
			rw := x.Encounter.Rewards
			if rw.TreasureChest != nil {
				if i == 0 {
					rw.TreasureChest = nil
					return
				}
				i--
			}
			rw.TreasureChests = slices.Delete(rw.TreasureChests, i, i+1)
		})))
		out[len(out)-1].depth = 1
	}
	out = append(out, overlayAction("+ Add reward chest", "A chest appears when the fight is won.", edit(func(x *character.NPCData) {
		if x.Encounter.Rewards == nil {
			x.Encounter.Rewards = &monster.EncounterRewards{}
		}
		x.Encounter.Rewards.TreasureChests = append(x.Encounter.Rewards.TreasureChests, monster.TreasureChestReward{ID: v.overlayFreeChestID(d, key)})
	})))
	return out
}

func (v *viewer) chestFields(d *overlayDocument, label string, c *config.MapTreasureChestRewardConfig) []overlayField {
	nested := func(f overlayField) overlayField { f.depth = 1; return f }
	tables := append([]string{""}, v.poolKeys(d)...)
	items := v.overlayCatalog("grants")
	weapons := v.overlayCatalog("weapons")
	maps := append([]string{""}, v.mapKeys()...)

	return []overlayField{nested(overlayString(label+" ID", &c.ID, "Unique save identity for the chest.")),
		nested(overlayString(label+" map", &c.Map, "Empty: this map.", maps...)),
		nested(overlayInt(label+" column", &c.TileX, "Tile where the chest appears.")),
		nested(overlayInt(label+" row", &c.TileY, "Tile where the chest appears.")),
		nested(overlayString(label+" sprite", &c.Sprite, "Optional chest art.", append([]string{""}, v.overlaySprites()...)...)),
		nested(overlayFloat(label+" size (tiles)", &c.SizeTiles, "0 uses the default chest size.")),
		nested(overlayInt(label+" gold", &c.Gold, "Gold inside.")),
		nested(overlaySequence(label+" items", &c.Items, "Item keys inside.", items)),
		nested(overlaySequence(label+" weapons", &c.Weapons, "Weapon keys inside.", weapons)),
		nested(overlayString(label+" loot table", &c.LootTable, "Optional loot table rolled into the chest.", tables...)),
		nested(overlayString(label+" message", &c.CompletionMessage, "Shown when the chest appears.")),
	}
}

// overlayFreeChestID names a new reward chest after its object, skipping every
// chest ID the game knows: chests share one world-wide list keyed by ID.
func (v *viewer) overlayFreeChestID(d *overlayDocument, key string) string {
	configs := map[string]*config.MapConfig{}
	for _, m := range v.maps {
		configs[m.Key] = m.Config
	}
	configs[d.key] = &d.state.Settings
	npcs, _ := d.catalog() // unreadable npcs.yaml: the save's merged check still refuses a clash
	used := game.RewardChestIDs(npcs, configs)
	id := key + "_chest"
	for i := 2; used[id]; i++ {
		id = fmt.Sprintf("%s_chest_%d", key, i)
	}
	return id
}

func overlayPrefixed(prefix string, keys []string) []string {
	out := make([]string, len(keys))
	for i, k := range keys {
		out[i] = prefix + k
	}
	return out
}
