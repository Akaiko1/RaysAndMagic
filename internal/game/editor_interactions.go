package game

import (
	"fmt"
	"maps"
	"os"
	"slices"
	"strings"

	uitext "ugataima/assets/text"
	"ugataima/internal/character"
	"ugataima/internal/config"
	"ugataima/internal/monster"
	"ugataima/internal/quests"
	"ugataima/internal/world"
)

// EditorDialogueActions derives authorable rows from the actual dispatcher.
// Door-unlock and summon rows are synthesized from their object's configuration.
func EditorDialogueActions() []string {
	keys := make([]string, 0, len(dialogActions))
	for key := range dialogActions {
		if key != "open_door" && key != "summon_dragon" {
			keys = append(keys, key)
		}
	}
	slices.Sort(keys)
	return keys
}

// Source configs are immutable during play. Reloads replace their pointers;
// placement changes also invalidate the projected geometry.
type projectedAdventure struct {
	source                          *config.AdventureConfig
	region                          *world.OpenWorldRegion
	offsetX, offsetY, width, height int
	orient                          string
	value                           *config.AdventureConfig
}

// Source YAML always stores local coordinates. Runtime users receive projected
// copies so drawing, entry, clocks and controlled terrain agree in stitched maps.
func (g *MMGame) projectAdventureConfig(key string, a *config.AdventureConfig) *config.AdventureConfig {
	wm := world.GlobalWorldManager
	if a == nil || !g.openWorldActive() || wm.OpenWorldRegionByKey(key) == nil {
		return a
	}
	region := wm.OpenWorldRegionByKey(key)
	cached := g.projectedAdventures[key]
	if cached.source == a && cached.region == region && cached.offsetX == region.OffsetX && cached.offsetY == region.OffsetY && cached.width == region.LocalWidth && cached.height == region.LocalHeight && cached.orient == region.Orient {
		return cached.value
	}
	result := *a
	project := func(x, y int) (int, int) { return wm.ProjectTile(key, x, y) }
	box := func(r [4]int) [4]int {
		x0, y0 := project(r[0], r[1])
		x1, y1 := project(r[2], r[3])
		return [4]int{min(x0, x1), min(y0, y1), max(x0, x1), max(y0, y1)}
	}
	result.Notices = slices.Clone(a.Notices)
	for i := range result.Notices {
		n := &result.Notices[i]
		n.Tiles = slices.Clone(n.Tiles)
		for j, t := range n.Tiles {
			n.Tiles[j][0], n.Tiles[j][1] = project(t[0], t[1])
		}
	}
	result.Effects = slices.Clone(a.Effects)
	for i := range result.Effects {
		e := &result.Effects[i]
		e.Rect = box(e.Rect)
		if e.Kind == config.EffectTransfer {
			e.Destination[0], e.Destination[1] = project(e.Destination[0], e.Destination[1])
		}
	}
	result.Controls = slices.Clone(a.Controls)
	for i := range result.Controls {
		c := &result.Controls[i]
		c.Tiles = slices.Clone(c.Tiles)
		for j := range c.Tiles {
			c.Tiles[j].X, c.Tiles[j].Y = project(c.Tiles[j].X, c.Tiles[j].Y)
		}
	}
	result.JumpLinks = slices.Clone(a.JumpLinks)
	for i := range result.JumpLinks {
		r := &result.JumpLinks[i]
		r[0], r[1] = project(r[0], r[1])
		r[2], r[3] = project(r[2], r[3])
	}
	if a.Boss != nil {
		b := *a.Boss
		result.Boss = &b
		if b.Arena != nil {
			r := box(*b.Arena)
			b.Arena = &r
		}
	}
	if g.projectedAdventures == nil {
		g.projectedAdventures = map[string]projectedAdventure{}
	}
	g.projectedAdventures[key] = projectedAdventure{a, region, region.OffsetX, region.OffsetY, region.LocalWidth, region.LocalHeight, region.Orient, &result}
	return &result
}

func EditorTimedBuffIDs() []string {
	g := &MMGame{}
	var ids []string
	for _, b := range g.buildTimedBuffs() {
		ids = append(ids, string(b.id))
	}
	slices.Sort(ids)
	return ids
}

// ValidateNPCCatalog runs the boot's checks on a loaded NPC catalog that need
// no game: presentation, commerce, doors, duel tiers, fights, portraits of the
// speakers and item currencies kept off alchemy recipes. The game adds validateNPCDispatch when it starts.
func ValidateNPCCatalog(npcs map[string]*character.NPCData, classes map[string]float64) error {
	for _, check := range []func(map[string]*character.NPCData) error{ValidateNPCRenderCategories, ValidateNPCCommerce, ValidateDoorNPCs, validateDuelChoices, validateEncounters, validateNPCPortraits} {
		if err := check(npcs); err != nil {
			return npcFileError(err)
		}
	}
	if err := ValidateNPCVisualSizes(npcs, classes); err != nil {
		return npcFileError(err)
	}
	if err := character.ValidateAlchemyTradeMaterials(config.GlobalAlchemy, &character.NPCConfig{NPCs: npcs}); err != nil {
		return npcFileError(fmt.Errorf("alchemy materials: %w", err))
	}
	return nil
}

// validateNPCBoot runs the game start's catalog and dispatch checks on an NPC
// catalog: ValidateNPCCatalog, then validateNPCDispatch with the catalog in
// place. Art, the atlas and the maps are judged by ValidateEditorCampaign.
func validateNPCBoot(npcs map[string]*character.NPCData, classes map[string]float64) error {
	if err := ValidateNPCCatalog(npcs, classes); err != nil {
		return err
	}
	previous := character.NPCConfigInstance
	defer func() { character.NPCConfigInstance = previous }()
	character.NPCConfigInstance = &character.NPCConfig{NPCs: npcs}
	return (&MMGame{}).validateNPCDispatch()
}

// ValidateEditorNPCs runs the loader's rules and validateNPCBoot on draft
// definitions without replacing the active catalog.
func ValidateEditorNPCs(defs map[string]*character.NPCData, classes map[string]float64) error {
	if err := character.ValidateNPCDefinitions(defs); err != nil {
		return npcFileError(err)
	}
	return validateNPCBoot(defs, classes)
}

// validateDuelChoices: a start_arena_duel row names a known tier, and some
// monster carries a champion build for the duel to roll.
func validateDuelChoices(npcs map[string]*character.NPCData) error {
	for _, key := range sortedMapKeys(npcs) {
		n := npcs[key]
		if n == nil {
			continue
		}
		if err := n.Dialogue.WalkChoices(func(c *character.NPCDialogueChoice) error {
			if c.Action != "start_arena_duel" {
				return nil
			}
			if config.GetChampionTier(c.Tier) == nil {
				return fmt.Errorf("NPC %q: start_arena_duel choice %q has unknown tier %q", key, c.Text, c.Tier)
			}
			if monster.MonsterConfig == nil || !slices.ContainsFunc(slices.Collect(maps.Values(monster.MonsterConfig.Monsters)), func(def monster.MonsterDefinition) bool { return def.Champion != "" }) {
				return fmt.Errorf("NPC %q: start_arena_duel but no monster carries a champion build", key)
			}
			return nil
		}); err != nil {
			return err
		}
	}
	return nil
}

// validateEncounters: a fight an NPC starts brings a foe, and one that can be won.
func validateEncounters(npcs map[string]*character.NPCData) error {
	for _, key := range sortedMapKeys(npcs) {
		n := npcs[key]
		if n == nil || n.Encounter == nil {
			continue
		}
		e := n.Encounter
		if len(e.Monsters) == 0 {
			return fmt.Errorf("NPC %q: encounter needs a monster group", key)
		}
		for i, group := range e.Monsters {
			if group == nil || group.CountMin < 1 || group.CountMax < group.CountMin {
				return fmt.Errorf("NPC %q: encounter group %d: count_min must be at least 1, and count_max at least count_min", key, i+1)
			}
			if def, ok := monster.MonsterConfig.Monsters[group.Type]; !ok || !def.JoinsFights() {
				return fmt.Errorf("NPC %q: encounter group %d: %q is no monster that fights", key, i+1, group.Type)
			}
		}
		if r := e.Rewards; r != nil && (r.Gold < 0 || r.Experience < 0) {
			return fmt.Errorf("NPC %q: encounter rewards cannot be negative", key)
		}
	}
	return nil
}

// A mechanism is owned by its source region. Do not let a click across a seam
// operate a same-named control in the party's current region.
func (g *MMGame) sceneInteractionInCurrentRegion(n *character.NPC) bool {
	if n == nil || !g.openWorldActive() {
		return true
	}
	tile := float64(g.config.GetTileSize())
	r := world.GlobalWorldManager.OpenWorldRegionAtTile(TileIndex(n.X, tile), TileIndex(n.Y, tile))
	if r == nil || r.MapKey == currentMapKey() {
		return true
	}
	g.AddCombatMessage(uitext.Text("combat.enter_the_mechanism_s_region_before"))
	return false
}

// ValidateEditorCampaign boots wm, set up from the files an editor save would
// leave, with the npcs.yaml bytes loaded and checked as a game start checks
// them, and runs the boot's checks that read the maps against qm. Every map
// must load: the checks judge the campaign as a whole and would stand down on
// a partial one. The world atlas is judged as loaded at startup. hasSprite
// answers the art checks; nil skips them, as a game without a sprite tree
// does. story holds the beats the editor read at startup (ReadStoryEvents),
// judged against qm and wm as a game start judges them.
func ValidateEditorCampaign(cfg *config.Config, wm *world.WorldManager, npcs []byte, qm *quests.QuestManager, hasSprite func(string) bool, story []StoryEventDef) error {
	previousNPC, previousWM := character.NPCConfigInstance, world.GlobalWorldManager
	defer func() { character.NPCConfigInstance = previousNPC; world.GlobalWorldManager = previousWM }()
	if err := character.ParseNPCConfig(npcs); err != nil {
		return npcFileError(err)
	}
	catalog := character.NPCConfigInstance.NPCs
	if err := ValidateDrops(character.NPCConfigInstance); err != nil {
		return err
	}
	if err := validatePortraitSpeakers(dialogueMotion.Portraits, catalog); err != nil {
		return err
	}
	if err := validateNPCBoot(catalog, cfg.Graphics.SizeClasses); err != nil {
		return err
	}
	if err := loadedAtlasStyle.validateNPCs(loadedAtlasPath, catalog); err != nil {
		return err
	}
	if hasSprite != nil {
		if err := ValidateNPCArt(catalog, hasSprite); err != nil {
			return err
		}
	}
	world.GlobalWorldManager = wm
	if err := wm.LoadAllMaps(); err != nil {
		return err
	}
	if len(wm.FailedMaps) > 0 {
		key := slices.Min(wm.FailedMaps)
		return fmt.Errorf("map %s does not load: %w", key, wm.MapLoadError(key))
	}
	if hasSprite != nil {
		if err := validateConsumableIcons(hasSprite); err != nil {
			return err
		}
		if err := validateCampaignIllustrations(wm.MapConfigs, cfg.Display.Fonts, hasSprite); err != nil {
			return err
		}
		if err := validateQuestOfferPresentation(qm, cfg.Display.Fonts, hasSprite); err != nil {
			return err
		}
		if err := validateStoryIllustrations(story, hasSprite); err != nil {
			return err
		}
	}
	if err := ValidateRewardChests(catalog, wm); err != nil {
		return err
	}
	g := &MMGame{config: cfg, questManager: qm}
	if err := g.validateQuestWorldReferences(qm); err != nil {
		return err
	}
	if err := validateStoryEvents(story, qm, wm); err != nil {
		return fmt.Errorf("%s: %w", StoryEventsFile, err)
	}
	return g.validateCampaignPlacements()
}

// EditorSkies includes panoramas that have not yet been assigned to a map.
// A pair of phase sprites represents a single choice.
func EditorSkies() []string {
	files, _ := os.ReadDir("assets/sprites/sky")
	names := map[string]bool{}
	for _, file := range files {
		name, ok := strings.CutSuffix(file.Name(), ".png")
		if file.IsDir() || !ok {
			continue
		}
		for _, night := range []bool{true, false} {
			if base, found := strings.CutSuffix(name, skyVariantName("", night)); found {
				name = base
				break
			}
		}
		names[name] = true
	}
	return slices.Sorted(maps.Keys(names))
}

// ValidateEditorSky checks a newly selected panorama. The map-only boot
// path can otherwise run without sky files, which are not sprite assets.
func ValidateEditorSky(key string, m *config.MapConfig) error {
	if m.SkyTexture != "" && !skyHasDayNightVariants(m.SkyTexture) && !skyTextureExists(m.SkyTexture) {
		return fmt.Errorf("map %q: unknown sky %q", key, m.SkyTexture)
	}
	return validateCeilingPanoramas(map[string]*config.MapConfig{key: m})
}

// EditorVisit evaluates a draft against the game's existing conditions. Its
// only actor is a private HP reference, never a party member or a live boss.
type EditorVisit struct {
	AdventureVisit
	scene *MMGame
	boss  *monster.Monster3D
}

func NewEditorVisit() EditorVisit {
	boss := &monster.Monster3D{MaxHitPoints: 100}
	return EditorVisit{
		AdventureVisit: AdventureVisit{Controls: map[string]bool{}, Effects: map[string]*EnvironmentState{}},
		scene:          &MMGame{world: &world.World3D{Monsters: []*monster.Monster3D{boss}}},
		boss:           boss,
	}
}

// TriggerNotice uses the same one-shot gate in the private preview world.
func (v *EditorVisit) TriggerNotice(key string, a *config.AdventureConfig, index int) bool {
	// A fresh scene starts with every one-use object available.
	return v.scene.adventure.queueNotice(key, a, index, nil)
}

func (v *EditorVisit) NoticeTriggered(key, id string) bool {
	return v.scene.adventure.noticeTriggered(mapNoticeRef{Map: key, ID: id})
}

// SetBoss stands the private HP reference in for the draft's boss at percent
// HP. Without a boss, HP-gated effects stay off.
func (v *EditorVisit) SetBoss(a *config.AdventureConfig, percent int) {
	v.boss.Key, v.boss.HitPoints = "", percent
	if a.Boss != nil {
		v.boss.Key = a.Boss.Monster
	}
}

// EffectEnabled is the game's condition for e in this visit.
func (v *EditorVisit) EffectEnabled(a *config.AdventureConfig, e config.EnvironmentEffect) bool {
	return v.scene.effectEnabled(a, &v.AdventureVisit, e)
}

// EffectArmed is the game's armed condition for e in this visit (effectArmed).
func (v *EditorVisit) EffectArmed(a *config.AdventureConfig, e config.EnvironmentEffect) bool {
	return v.scene.effectArmed(a, &v.AdventureVisit, e)
}

// NextVolley is the boss's lane turn on a landed attack (laneTurn): nil
// while its lane cooldown runs, or when there is no boss or the pattern
// cannot fire.
func (v *EditorVisit) NextVolley(a *config.AdventureConfig, tps int) []string {
	if a.Boss == nil {
		return nil
	}
	return v.scene.laneTurn(v.boss, a, &v.AdventureVisit, tps)
}

// VolleyDue: the lane cooldown the last volley armed is over.
func (v *EditorVisit) VolleyDue() bool { return !v.boss.LaneCD.Active() }

// VolleyFrames is the RT frames left on that cooldown.
func (v *EditorVisit) VolleyFrames() int { return v.boss.LaneCD.Frames }

// Warning: effect id's warning runs.
func (v *EditorVisit) Warning(id string) bool {
	s := v.Effects[id]
	return s != nil && s.Warning.Active()
}

// ThresholdsPending: an enabled HP-gated effect has yet to run out its
// warning, charged or due to charge.
func (v *EditorVisit) ThresholdsPending(a *config.AdventureConfig) bool {
	return slices.ContainsFunc(a.Effects, func(e config.EnvironmentEffect) bool {
		return e.BossBelowPercent > 0 && v.EffectEnabled(a, e) && !v.Effects[e.ID].pastThreshold(e)
	})
}

// EffectEvent is a change a frame made to an effect's state.
type EffectEvent struct {
	ID   string
	Step EffectStep
}

// Advance runs the visit as a fight's RT frames do - the boss's lane
// cooldown, then every enabled effect in declaration order (advance) - until
// done reports true or no clock runs. Frames in which no clock runs out pass
// in one step, so an authored span of any length costs a few steps. It
// returns the frames spent and every change but a clock running on.
func (v *EditorVisit) Advance(a *config.AdventureConfig, tps int, done func() bool) (frames int, events []EffectEvent) {
	for !done() {
		n := v.boss.LaneCD.Frames
		for _, e := range a.Effects {
			if !v.EffectEnabled(a, e) {
				continue
			}
			if q := v.effectState(e.ID).quiet(e); q > 0 && (n == 0 || q < n) {
				n = q
			}
		}
		if n == 0 {
			break
		}
		if n > 1 {
			v.boss.LaneCD.TickFrames(n - 1)
			for _, e := range a.Effects {
				if !v.EffectEnabled(a, e) {
					continue
				}
				if c := v.effectState(e.ID).running(e); c != nil {
					c.TickFrames(n - 1)
				}
			}
		}
		v.boss.LaneCD.TickFrame()
		for _, e := range a.Effects {
			if !v.EffectEnabled(a, e) {
				continue
			}
			if step, _ := v.effectState(e.ID).advance(e, false, tps); step != EffectSteady && step != EffectWarning {
				events = append(events, EffectEvent{e.ID, step})
			}
		}
		frames += n
	}
	return frames, events
}

// quiet is how many RT frames an enabled effect's state runs before advance
// changes it: one when its threshold is due, else what its running clock has
// left; 0 when no clock runs.
func (s *EnvironmentState) quiet(e config.EnvironmentEffect) int {
	if s.thresholdDue(e) {
		return 1
	}
	if c := s.running(e); c != nil {
		return c.Frames
	}
	return 0
}

// EditorZone resolves the inspector's single selected zone at native level.
func EditorZone(s config.AdventureScalingConfig, a *config.AdventureConfig, e config.EnvironmentEffect) config.EnvironmentEffect {
	lo, hi := adventureBossAttack(s, a, &AdventureVisit{})
	return effectDamage(e, lo, hi)
}

// EditorServiceGate reports whether a draft definition owns a service that
// requires_quest can withhold.
func EditorServiceGate(key string, data *character.NPCData) bool {
	if character.IsWalkUpPropType(data.Type) || data.Type == character.NPCTypeDoor {
		return false
	}
	npc := character.NewNPCFromData(key, data, 0, 0)
	return npcOwnsGatedService(npc, npcDialogKindUngated(npc))
}

// EditorDialogueRows keeps the candidate rows a draft definition may gain under
// parent (row indices from the first level; nil adds there): those the game
// draws, after which the definition still passes editorDialogueError. A door
// opens no authored dialogue.
func EditorDialogueRows(key string, data *character.NPCData, parent []int, rows []*character.NPCDialogueChoice) []*character.NPCDialogueChoice {
	if data == nil || data.Type == character.NPCTypeDoor {
		return nil
	}
	g := &MMGame{}
	npc := character.NewNPCFromData(key, data, 0, 0)
	var out []*character.NPCDialogueChoice
	for _, row := range rows {
		dialogue, ok := withDialogueRow(data.Dialogue, parent, row)
		if !ok {
			continue
		}
		next := *data
		next.Dialogue = dialogue
		npc.DialogueData = dialogue
		if g.editorDialogueError(key, &next, openedNPC(npc), row) == nil {
			out = append(out, row)
		}
	}
	return out
}

// EditorCanSummon reports whether a draft definition still passes
// editorDialogueError once it summons.
func EditorCanSummon(key string, data *character.NPCData) bool {
	next := *data
	next.Summons = []*character.NPCSummon{{}}
	return (&MMGame{}).editorDialogueError(key, &next, openedNPC(character.NewNPCFromData(key, &next, 0, 0)), nil) == nil
}

// EditorReadsQuestGreeting reports whether the game ever shows a definition's
// quest_greeting (npcDialogueText): while its services or its way in wait for a
// quest, or on the second tab of a service that keeps its conversation there.
func EditorReadsQuestGreeting(key string, data *character.NPCData) bool {
	if data.RequiresQuest != "" || passageQuest(data.Dialogue) != "" {
		return true
	}
	npc := character.NewNPCFromData(key, data, 0, 0)
	switch npcDialogKindUngated(npc) {
	case dialogKindSpellTrader, dialogKindBuffService:
		return npc.DialogueData != nil && slices.ContainsFunc(npc.DialogueData.Choices, rowInTalk)
	}
	return false
}

// editorDialogueError judges one definition's dialogue structure as the boot
// does: every action dispatched, every row drawn, every service reachable and
// its cast rows within the dialog. A row's own settings (the buff it casts, a
// reply) are filled in after it is added and checked on save. mustDraw, a row
// being added, must itself be drawn.
func (g *MMGame) editorDialogueError(key string, data *character.NPCData, npc *character.NPC, mustDraw *character.NPCDialogueChoice) error {
	if err := dialogueActionsDispatchedFor(key, data); err != nil {
		return err
	}
	if err := g.dialogueRowsDrawableFor(key, data, npc, mustDraw); err != nil {
		return err
	}
	if err := g.servicesReachableFor(key, data, npc); err != nil {
		return err
	}
	return castBuffRowsFit(key, data.Dialogue)
}

// withDialogueRow is d with row appended under parent, copying only the path.
func withDialogueRow(d *character.NPCDialogue, parent []int, row *character.NPCDialogueChoice) (*character.NPCDialogue, bool) {
	var out character.NPCDialogue
	if d != nil {
		out = *d
	}
	list := &out.Choices
	for _, i := range parent {
		if i < 0 || i >= len(*list) || (*list)[i] == nil {
			return nil, false
		}
		copied := slices.Clone(*list)
		c := *copied[i]
		copied[i] = &c
		*list = copied
		list = &c.Choices
	}
	*list = append(slices.Clone(*list), row)
	return &out, true
}
