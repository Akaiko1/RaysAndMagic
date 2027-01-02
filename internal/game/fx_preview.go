package game

import (
	"fmt"
	"image/color"
	"math"
	"sort"
	"strings"

	"ugataima/internal/character"
	"ugataima/internal/config"
	"ugataima/internal/items"
	"ugataima/internal/monster"
	"ugataima/internal/spells"
	"ugataima/internal/status"
	"ugataima/internal/world"

	"github.com/hajimehoshi/ebiten/v2"
)

// FxPreview is the map editor's window into the game's special effects: a tiny
// sandbox MMGame whose REAL combat/render code casts, shoots and draws into an
// offscreen scene. Single source of truth by construction - the editor never
// re-implements an effect, it plays the game's own.
type FxPreview struct {
	speech    speechTrack
	g         *MMGame
	scene     *ebiten.Image
	portrait  *ebiten.Image
	sel       FxItem
	tick      int
	arena     *world.World3D
	tileItems []FxItem // exhibits placed into the arena at build time
	homeX     float64  // default camera pose (spell/weapon stage)
	homeY     float64
	homeA     float64
	stageX    float64 // where projectiles land / bursts spawn
	stageY    float64
}

// FxKind is the shelf of the catalog an author looks on for an effect.
type FxKind int

const (
	FxSpell FxKind = iota
	FxWeapon
	FxTrap
	FxTile
	FxHeroCard    // what the party strip shows on a hero
	FxMonsterCard // powers of the monster cards a party collects
	FxFlask
	FxTechnique
	FxAbyss
	FxMonster
	FxTelegraph // announced attacks: the warning and the strike
	FxGear
	FxDialogue
)

// FxItem is one selectable effect in the editor's FX tab.
type FxItem struct {
	Kind  FxKind
	Group string // the part of the shelf it stands on, "" for a shelf in one piece
	Key   string
	Label string
	// Tile exhibits: camera pose to view them.
	camX, camY, camA float64
	// Status exhibits: the motif on the hero card, or what puts a state on the
	// stage monster.
	status statusVisuals
	mark   func(*MMGame, *monster.Monster3D)
	impact cardImpact
	onHero bool
	// Charged variants are separate catalog entries; normal attacks stay comparable.
	charged      bool
	beacon       beaconAction
	abyss        *config.Abyss
	portalSprite string // animated object in place of a speaking portrait
	// greeting is what a painted speaker reads out.
	greeting  string
	source    *config.ItemDefinitionConfig
	actor     string
	bell      int
	move      string // campaign attack without a warning
	alternate bool   // wound the victim, or switch from a shot to a swing
	dodge     bool
	campaign  bool // a cast of Hard and Impossible, staged on any actor
	// reflection stages the actor for its shining paint, an elite beside an
	// ordinary copy.
	reflection bool
	fall       character.Condition
}

const fxStageMapKey = "fx_stage"

// fxRespawnSeconds is the minimum interval between preview casts. Finite attack
// visuals and persistent fields finish before the next cast can begin.
const fxRespawnSeconds = 0.625

// fxHeroIdx is the sandbox hero whose party card the card stage represents.
const fxHeroIdx = 0

// fxStatusDummyKey is the preferred stage actor for monster status motifs.
const fxStatusDummyKey = "orc"

// The named parts of the shelves. Spells, techniques and weapons go by their
// school, class and weapon skill.
const (
	fxGroupHits     = "Hits and healing"
	fxGroupStates   = "States"
	fxGroupUnused   = "Not in the game yet"
	fxGroupAttacks  = "Attacks"
	fxGroupGlow     = "Glow"
	fxGroupOwn      = "Monster abilities"
	fxGroupCampaign = "Hard and Impossible"
	fxGroupRelics   = "Relics"
	fxGroupWorn     = "Worn items"
)

// fxCardExhibits is the one list of party-card effects: catalog entry, what
// starts it on the sandbox hero, and the HUD draw call that paints it. A state
// is named by its row of the status table.
var fxCardExhibits = []struct {
	key, state, label string
	start             func(g *MMGame, hero *character.MMCharacter)
	draw              func(ui *UISystem, dst *ebiten.Image, x, y, w, h int)
}{
	{"ignite", "burn", "",
		func(_ *MMGame, h *character.MMCharacter) { h.AddCondition(character.ConditionBurning) },
		func(ui *UISystem, dst *ebiten.Image, x, y, w, h int) { ui.drawCardIgnite(dst, x, y, w, h, fxHeroIdx) }},
	{"poison", "poison", "",
		func(_ *MMGame, h *character.MMCharacter) { h.AddCondition(character.ConditionPoisoned) },
		func(ui *UISystem, dst *ebiten.Image, x, y, w, h int) {
			ui.drawCardPoisonBubbles(dst, x, y, w, h, fxHeroIdx)
		}},
	{"stun", "stun", "",
		func(_ *MMGame, h *character.MMCharacter) { h.AddCondition(character.ConditionStunned) },
		func(ui *UISystem, dst *ebiten.Image, x, y, w, h int) { ui.drawCardStunStars(dst, x, y, w, h) }},
	{"flame", "", "Scorch",
		func(g *MMGame, _ *character.MMCharacter) { g.TriggerPartyFlame(fxHeroIdx) },
		func(ui *UISystem, dst *ebiten.Image, x, y, w, h int) { ui.drawCardFlames(dst, x, y, w, h, fxHeroIdx) }},
	{"spark", "", "Damage taken",
		func(g *MMGame, _ *character.MMCharacter) { g.triggerDamageFx(fxHeroIdx) },
		func(ui *UISystem, dst *ebiten.Image, x, y, w, h int) { ui.drawCardSparks(dst, x, y, w, h, fxHeroIdx) }},
	{"heal", "", "Heal",
		func(g *MMGame, _ *character.MMCharacter) { g.TriggerPartyHeal(fxHeroIdx) },
		func(ui *UISystem, dst *ebiten.Image, x, y, w, h int) { ui.drawCardHealPlus(dst, x, y, w, h, fxHeroIdx) }},
}

// NewFxPreview builds the sandbox: a small flat arena world registered under
// the global world manager (created if the host app never set one), a real
// MMGame on top of it, and a caster/attacker standing at the stage edge.
func NewFxPreview(cfg *config.Config) (*FxPreview, error) {
	if world.GlobalTileManager == nil || config.GlobalSpells == nil {
		return nil, fmt.Errorf("fx preview: game data not loaded (boot.LoadGameData first)")
	}

	p := &FxPreview{}
	p.arena = p.buildArena(cfg)
	// Exhibits must land in the world BEFORE the game/renderer exist: the
	// renderer snapshots tile-driven caches (floor colors, teleporter glow
	// anchors) at construction time.
	p.tileItems = p.fxTileExhibits(cfg)
	if world.GlobalWorldManager == nil {
		world.GlobalWorldManager = world.NewWorldManager(cfg)
	}
	world.GlobalWorldManager.LoadedMaps[fxStageMapKey] = p.arena
	world.GlobalWorldManager.CurrentMapKey = fxStageMapKey

	p.g = newMMGame(cfg, true)
	// A solo start still needs a second portrait for the crossing exhibits.
	if party := p.g.party; len(party.Members) == 1 && len(party.Captive) > 0 {
		party.AddMember(party.Captive[0])
		party.Captive = party.Captive[1:]
	}
	p.g.turnBasedMode = false
	p.g.selectedChar = 0

	ts := float64(cfg.GetTileSize())
	p.homeX, p.homeY, p.homeA = 3.5*ts, 8.5*ts, 0 // stand west, look east down the arena
	p.stageX, p.stageY = 8.5*ts, 8.5*ts
	p.resetCamera()
	return p, nil
}

func (p *FxPreview) resetCamera() {
	p.g.camera.X, p.g.camera.Y = p.homeX, p.homeY
	p.g.snapFacing(p.homeA)
	if e := p.g.collisionSystem.GetEntityByID("player"); e != nil {
		p.g.collisionSystem.UpdateEntity("player", p.g.camera.X, p.g.camera.Y)
	}
}

// buildArena creates a flat 17x17 world with tile exhibits along the north row.
func (p *FxPreview) buildArena(cfg *config.Config) *world.World3D {
	w := buildFlatArena(cfg, 17)
	// Spawn-tile border FX anchors here - kept BEHIND the default camera (which
	// stands at x=3.5 facing east) so exhibits never photobomb the spell stage.
	w.StartX, w.StartY = 1, 12
	return w
}

// buildFlatArena creates an all-floor square world - the empty stage every
// editor preview sandbox (FX, mobs) builds on.
func buildFlatArena(cfg *config.Config, size int) *world.World3D {
	w := world.NewWorld3D(cfg)
	w.Width, w.Height = size, size
	empty, ok := world.GlobalTileManager.GetTileTypeFromKey("empty")
	if !ok {
		// Any walkable non-solid tile works as the floor; scan for one.
		for key, td := range world.GlobalTileManager.ListTiles() {
			if td != nil && td.Walkable && !td.Solid {
				empty, _ = world.GlobalTileManager.GetTileTypeFromKey(key)
				break
			}
		}
	}
	w.Tiles = make([][]world.TileType3D, size)
	for y := 0; y < size; y++ {
		w.Tiles[y] = make([]world.TileType3D, size)
		for x := 0; x < size; x++ {
			w.Tiles[y][x] = empty
		}
	}
	return w
}

// fxTileExhibits places one instance of each tile-driven effect into the arena
// and returns the catalog entries pointing a camera at each. Data-driven: only
// tiles that actually exist in tiles.yaml become exhibits.
func (p *FxPreview) fxTileExhibits(cfg *config.Config) []FxItem {
	ts := float64(cfg.GetTileSize())
	items := []FxItem{}
	// All exhibits live along the WEST edge - behind the default east-facing
	// camera - and are viewed by their own west-facing poses.
	place := func(label string, tx, ty int, candidates ...string) {
		for _, key := range candidates {
			tt, ok := world.GlobalTileManager.GetTileTypeFromKey(key)
			if !ok {
				continue
			}
			p.arena.Tiles[ty][tx] = tt
			items = append(items, FxItem{
				Kind: FxTile, Key: key, Label: label,
				camX: (float64(tx) + 3.5) * ts, camY: (float64(ty) + 0.5) * ts, camA: math.Pi,
			})
			return
		}
	}
	// Match the renderer's authored opt-in rule; rocks no longer imply an aura.
	var auraKeys []string
	for key, td := range world.GlobalTileManager.ListTiles() {
		tt, ok := world.GlobalTileManager.GetTileTypeFromKey(key)
		if ok && tileShowsImpassableAura(td) && !world.GlobalTileManager.IsWalkable(tt) {
			auraKeys = append(auraKeys, key)
		}
	}
	sort.Strings(auraKeys)
	place("Impassable aura", 1, 4, auraKeys...)
	// Teleporter glow + inherit-floor tint.
	place("Teleporter glow", 1, 8, "vteleporter", "rteleporter")
	// Spawn-tile border sits at StartX/StartY - camera-only entry.
	items = append(items, FxItem{
		Kind: FxTile, Key: "spawn", Label: "Spawn tile border",
		camX: (1.0 + 3.5) * ts, camY: 12.5 * ts, camA: math.Pi,
	})
	return items
}

// Items enumerates the full preview catalog from the loaded YAML data.
func (p *FxPreview) Items() []FxItem {
	var out []FxItem

	spellKeys := make([]string, 0, len(config.GlobalSpells.Spells))
	for k := range config.GlobalSpells.Spells {
		// Only spells with a visible world effect: a flying/bursting projectile,
		// a lingering zone, a world effect, a nova, or a buff overlay
		// animation. The rest have nothing to show on the 3D stage and would be
		// an empty preview.
		def := config.GlobalSpells.Spells[k]
		if !def.IsProjectile() && def.ZoneRadiusTiles <= 0 && def.BuffFxSprite == "" &&
			(def.Graphics == nil || (def.Graphics.NovaFx == "" && def.Graphics.CastOverlay == "" && def.Graphics.WorldFx == "" && def.Graphics.TargetFlights == nil)) {
			continue
		}
		spellKeys = append(spellKeys, k)
	}
	sort.Strings(spellKeys)
	for _, k := range spellKeys {
		d := config.GlobalSpells.Spells[k]
		it := FxItem{Kind: FxSpell, Group: character.MagicSchoolID(d.School).DisplayName(), Key: k, Label: d.Name}
		if d.Mechanic != nil && d.Mechanic.Kind == config.MechanicVvoidBeacon {
			back := it
			it.Label, it.beacon = d.Name+" (mark)", beaconMark
			back.Label, back.beacon = d.Name+" (return)", beaconRecall
			out = append(out, it, back)
		} else {
			out = append(out, it)
		}
	}

	if c := config.GlobalTechniques; c != nil {
		for _, d := range c.Techniques {
			if d.Visual != "" {
				class, _ := character.ClassFromKey(d.Book) // checked at load
				out = append(out, FxItem{Kind: FxTechnique, Group: class.String(), Key: d.Key, Label: d.Name, onHero: d.TargetsHero()})
			}
		}
	}
	weaponKeys := make([]string, 0, len(config.GlobalWeapons.Weapons))
	for k := range config.GlobalWeapons.Weapons {
		weaponKeys = append(weaponKeys, k)
	}
	sort.Strings(weaponKeys)
	for _, k := range weaponKeys {
		def := config.GlobalWeapons.Weapons[k]
		it := FxItem{Kind: FxWeapon, Group: weaponClassLabel(def.Category), Key: k, Label: def.Name}
		out = append(out, it)
		if def.Signature != nil && def.Signature.ChargeLimit > 0 {
			it.Label, it.charged = def.Name+" (charged)", true
			out = append(out, it)
		}
	}
	var flaskKeys []string
	for k, d := range config.GlobalItems.Items {
		if d.Flask != nil {
			flaskKeys = append(flaskKeys, k)
		}
	}
	sort.Strings(flaskKeys)
	for _, k := range flaskKeys {
		out = append(out, FxItem{Kind: FxFlask, Key: k, Label: config.GlobalItems.Items[k].Name})
	}

	for _, k := range config.TrapKeysOrdered() {
		if def, ok := config.GetTrapDefinition(k); ok {
			out = append(out, FxItem{Kind: FxTrap, Key: k, Label: def.Name})
		}
	}

	out = append(out, p.tileItems...)
	for _, k := range config.AbyssKeys() {
		look := config.AbyssByKey(k)
		out = append(out, FxItem{Kind: FxAbyss, Key: k, Label: look.Name, abyss: look})
	}

	for _, c := range fxCardExhibits {
		it := FxItem{Kind: FxHeroCard, Group: fxGroupHits, Key: c.key, Label: c.label}
		if c.state != "" {
			it.Group, it.Label = fxGroupStates, config.Status(c.state).Name
		}
		out = append(out, it)
	}
	onMonster := func(key string, flag statusVisuals, mark func(*MMGame, *monster.Monster3D)) {
		if mark != nil && fxStatusDummy() != "" {
			out = append(out, FxItem{Kind: FxMonster, Group: fxGroupStates, Key: "monster_" + key, Label: config.Status(key).Name, status: flag, mark: mark})
		}
	}
	for _, e := range statusVisualCatalog {
		onMonster(e.key, e.flag, e.monster)
		if e.hero != nil {
			it := FxItem{Kind: FxHeroCard, Group: fxGroupStates, Key: "hero_" + e.key, Label: e.label(), status: e.flag, onHero: true}
			if config.Status(e.key).PartyUnused {
				it.Group = fxGroupUnused
			}
			out = append(out, it)
		}
	}
	onMonster("burn", 0, func(g *MMGame, m *monster.Monster3D) { m.ApplyBurn(g.framesForSeconds(statusStageSeconds), 0) })
	onMonster("stun", 0, func(g *MMGame, m *monster.Monster3D) {
		m.Stun.Refresh(g.framesForSeconds(statusStageSeconds), statusStageTurns)
	})
	if catalog := character.NPCConfigInstance; catalog != nil {
		for _, key := range sortedMapKeys(catalog.NPCs) {
			if n := catalog.NPCs[key]; n != nil && n.Type == character.NPCTypeSerpentPortal {
				out = append(out, FxItem{Kind: FxDialogue, Key: key, Label: n.Name, portalSprite: n.Sprite})
			}
		}
		for _, key := range sortedMapKeys(dialogueMotion.Portraits) {
			if npc := catalog.NPCs[key]; npc != nil && npc.Dialogue != nil {
				out = append(out, FxItem{Kind: FxDialogue, Key: key, Label: npc.Name, greeting: npc.Dialogue.Greeting})
			}
		}
	}
	return append(out, p.g.combatExhibits()...)
}

// weaponClassLabel names a weapon class by the skill that wields it.
func weaponClassLabel(category string) string {
	if skill, ok := character.WeaponSkillForCategory(strings.ToLower(category)); ok {
		return skill.String()
	}
	return humanizeKey(category)
}

// fxStatusDummy picks the stage actor for monster motifs: the preferred key,
// else the first ordinary combatant in the catalog.
func fxStatusDummy() string {
	if monster.MonsterConfig == nil {
		return ""
	}
	if _, ok := monster.MonsterConfig.Monsters[fxStatusDummyKey]; ok {
		return fxStatusDummyKey
	}
	keys := make([]string, 0, len(monster.MonsterConfig.Monsters))
	for k, def := range monster.MonsterConfig.Monsters {
		if def.HasAttackStats() && !def.Boss && !def.IsAmbient() && def.Champion == "" {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	if len(keys) == 0 {
		return ""
	}
	return keys[0]
}

// usesCardStage reports whether the selection paints on the party-card box.
func (it FxItem) usesCardStage() bool {
	return it.Kind == FxHeroCard || it.onHero
}

// Select switches the previewed effect and fires it immediately.
func (p *FxPreview) Select(item FxItem) {
	world.GlobalWorldManager.CurrentMapKey = fxStageMapKey
	if item.reflection && item.actor != p.sel.actor {
		// Dozens of species are looked through in a row: keep the art of one.
		p.g.gameLoop.renderer.resetMapRenderResourceResidency()
	}
	p.sel = item
	p.tick = 0
	p.clearTransient()
	holes := &p.g.gameLoop.renderer.abysses
	holes.clear()
	if item.Kind == FxDialogue {
		if item.portalSprite == "" {
			p.speech = dialogueMotion.Portraits[item.Key].Pace.track([]string{item.greeting}, 0, 1)
		}
		return
	}
	if item.Kind == FxAbyss {
		holes.open(p.arena, fxAbyssSample(item.abyss), fxAbyssHole(item.abyss))
	}
	if item.Kind == FxTile {
		p.g.camera.X, p.g.camera.Y = item.camX, item.camY
		p.g.snapFacing(item.camA)
	} else {
		p.resetCamera()
	}
	p.spawn()
}

// fxAbyssSample shows a look at its fullest: with columns on its rim if any
// tile that opens into it has them.
func fxAbyssSample(look *config.Abyss) AbyssSample {
	s := AbyssSample{Look: look}
	for _, tile := range world.GlobalTileManager.ListTiles() {
		s.Columned = s.Columned || tile.TerrainEdge == config.EdgeColumns && tile.Abyss.Names(look)
	}
	return s
}

// fxAbyssHole is the hole the default camera stands before: the deeper it is,
// the longer, two to five tiles. The bottom of a deep one stays out of view.
func fxAbyssHole(look *config.Abyss) [4]int {
	long := min(max(int(math.Ceil(look.DepthTiles*4)), 2), 5)
	side := (long + 1) / 2
	return [4]int{4, 8 - side, 3 + long, 8 + side}
}

// clearTransient wipes leftover projectiles/effects so previews don't overlap.
func (p *FxPreview) clearTransient() {
	p.g.spellWorldVisuals = nil
	g := p.g
	// A previous utility preview (notably Fly) must not change which edges
	// qualify for the next exhibit. Reuse the shared effect reset, without
	// gameplay expiry callbacks such as return teleports.
	g.resetTimedEffects()
	g.world.SetTerrainPassageActive(false)
	g.world.SetWalkOnWaterActive(false)
	g.world.SetWaterBreathingActive(false)
	g.clearProjectiles()
	g.slashEffects = g.slashEffects[:0]
	g.rangedHeld = nil
	g.spellHitEffects = g.spellHitEffects[:0]
	g.impactLights = g.impactLights[:0]
	g.persistentDamageZones = g.persistentDamageZones[:0]
	g.pendingMortars = g.pendingMortars[:0]
	g.starRains = nil
	g.clearBreath()
	g.sharedTelegraphs = nil
	g.pressure = campaignPressure{}
	g.castImpacts = nil
	g.Difficulty = config.Normal
	g.cardSlots[0] = cardSlot{}
	g.traps = g.traps[:0]
	g.trapBursts = g.trapBursts[:0]
	g.buffFxAnims = g.buffFxAnims[:0]
	g.clearCardFx()
	g.elementalAttackEffects = g.elementalAttackEffects[:0]
	g.monsterCorpses = nil
	g.screenShake = 0
	p.clearStage()
}

// clearStage removes staged status actors and every wound and condition an
// exhibit put on the party, so one exhibit never leaks into the next.
func (p *FxPreview) clearStage() {
	g := p.g
	for _, m := range g.world.Monsters {
		g.collisionSystem.UnregisterEntity(m.ID)
	}
	g.world.Monsters = g.world.Monsters[:0]
	g.partyRoot = status.DualClock{}
	g.partyHinder = PartyHinderState{}
	for _, h := range g.party.Members {
		h.Conditions = h.Conditions[:0]
		h.RareClass.GhostForm = character.GhostFormState{}
		h.ArmorMelt = status.DualClock{}
		h.HitPoints = h.MaxHitPoints
	}
}

// caster returns the sandbox hero, topped up so any cast/attack succeeds.
func (p *FxPreview) caster() *character.MMCharacter {
	if len(p.g.party.Members) <= fxHeroIdx {
		return nil
	}
	m := p.g.party.Members[fxHeroIdx]
	m.SpellPoints = 9999
	m.HitPoints = m.MaxHitPoints
	m.RTCooldown = 0
	return m
}

// spawn (re)fires the selected effect through the game's own combat paths.
func (p *FxPreview) spawn() {
	g := p.g
	m := p.caster()
	if m == nil {
		return
	}
	if p.sel.combatExhibit() {
		p.stageCombatExhibit(m)
		return
	}
	if p.sel.status != 0 || p.sel.mark != nil {
		p.stageStatus(m)
		return
	}
	switch p.sel.Kind {
	case FxTechnique:
		d := config.Technique(p.sel.Key)
		p.clearStage()
		if d.TargetsHero() {
			g.startTechniqueWard(d, m)
			return
		}
		p.stageTargets(fxStatusDummy(), [][2]float64{{2.4, 0}})
		if d.IsStrike() && len(g.world.Monsters) > 0 {
			g.startTechniqueHit(d, g.world.Monsters[0])
		} else {
			g.startLoreVisual(d, g.prepareLoreCast(fxHeroIdx, d))
		}
	case FxSpell:
		id := spells.SpellID(p.sel.Key)
		def, err := spells.GetSpellDefinitionByID(id)
		if err != nil {
			return
		}
		cfgDef, ok := config.GetSpellDefinition(p.sel.Key)
		if !ok || cfgDef == nil {
			return
		}
		art := cfgDef.Graphics
		if def.RadarRadiusTiles > 0 || cfgDef.Mechanic != nil && cfgDef.Mechanic.MaxTargets > 0 || art != nil && (art.TargetFlights != nil || art.WorldFx != "") {
			p.stageSpellTargets(cfgDef)
		}
		if def.Mechanic == nil && def.IsHeal() {
			// A replay is a fresh cast in the sandbox. Give an ally a small
			// wound so the normal target picker can distinguish Heal from First Aid.
			delete(m.SpellState.Reuse, p.sel.Key)
			if !def.HealParty && !def.TargetSelf {
				for _, ally := range g.party.Members {
					if ally != m && ally.IsLiving() && ally.MaxHitPoints > 1 {
						ally.HitPoints = ally.MaxHitPoints - 1
						break
					}
				}
			}
		}
		// Preview both waypoint flourishes without moving the sandbox or saving a mark.
		g.beaconConfirming = p.sel.beacon
		defer func() { g.beaconConfirming = beaconIdle }()
		if def.JumpTiles > 0 {
			p.resetCamera()
		}
		// Give Purify a party-wide affliction on every replay. Let the real
		// cleanse choose the portraits instead of falling back to the caster.
		if def.Mechanic != nil && def.Mechanic.Kind == config.MechanicPurify {
			if slow, ok := statusVisualEntryFor(visualSlow); ok && slow.hero != nil {
				slow.hero(g, m)
			}
		}
		buffAnimsBefore := len(g.buffFxAnims)
		worldFxBefore := len(g.spellWorldVisuals)
		g.combat.castResolvedSpell(id, def, m, 0, false, false)
		// A sandbox cast can no-op (buff already active from the previous loop,
		// hero lacks the school) and refund - the gate then skips the overlay.
		// The tab's job is showing the art, so force-play it in that case.
		if len(g.buffFxAnims) == buffAnimsBefore {
			if art != nil && castOverlayStyles[art.CastOverlay].card != castCardNone && !def.HealParty {
				g.playSpellCastFx(cfgDef, m)
			} else {
				g.playSpellCastFx(cfgDef)
			}
		}
		// Same for a nova's ground effect: the stage has no open sky, so an
		// outdoor_only quake refunds itself and paints nothing. Play it anyway -
		// the tab's job is showing the art.
		if art != nil && art.NovaFx != "" && len(g.spellWorldVisuals) == worldFxBefore {
			radius := def.PartyAoeRadiusTiles
			if def.MapWide || radius <= 0 {
				radius = mapWideNovaFxRadiusTiles
			}
			g.spawnNovaFx(p.sel.Key, g.camera.X, g.camera.Y, radius)
		}
		// An ally comes on a random side of the party; the stage shows it in view.
		if def.SummonMonster != "" {
			p.clearStage()
			g.spellWorldVisuals = g.spellWorldVisuals[:0]
			p.stageTargets(def.SummonMonster, [][2]float64{{3, 0}})
			for _, ally := range g.world.Monsters {
				g.spellTileAt(p.sel.Key, ally.X, ally.Y)
			}
		}
	case FxWeapon:
		p.stageWeapon(m, p.sel.Key)
	case FxFlask:
		m.Skills[character.SkillBombThrowing] = &character.Skill{Mastery: character.MasteryGrandMaster}
		m.Skills[character.SkillAlchemy] = &character.Skill{Mastery: character.MasteryGrandMaster}
		m.Inventory = []items.Item{items.CreateItemFromYAML(p.sel.Key)}
		g.equipFlask(0, p.sel.Key)
		g.throwFlask(0, p.sel.Key, false)
	case FxTrap:
		if def, ok := config.GetTrapDefinition(p.sel.Key); ok && def != nil {
			g.traps = g.traps[:0]
			ts := float64(g.config.GetTileSize())
			tx, ty := TileIndex(p.stageX, ts), TileIndex(p.stageY, ts)
			g.traps = append(g.traps, PlacedTrap{
				Key: p.sel.Key, MapKey: fxStageMapKey,
				TileX: tx, TileY: ty,
				X: (float64(tx) + 0.5) * ts, Y: (float64(ty) + 0.5) * ts,
				Owner: m, Life: status.FromFrames(3*g.config.GetTPS(), g.config.GetTPS()),
			})
		}
	case FxTile, FxAbyss:
		// Static world FX - nothing to spawn; the camera already points at it.
	case FxHeroCard:
		if p.sel.impact.style != "" {
			g.triggerCardImpact(fxHeroIdx, p.sel.impact)
			return
		}
		for _, c := range fxCardExhibits {
			if c.key == p.sel.Key {
				c.start(g, m)
			}
		}
	}
}

// The sandbox hero wields the exhibit regardless of class.
func (p *FxPreview) stageWeapon(hero *character.MMCharacter, key string) {
	if def, ok := config.GetWeaponDefinition(key); ok && def != nil {
		it := items.CreateWeaponFromYAML(key)
		if p.sel.charged && def.Signature != nil {
			it.Signature.Charges = def.Signature.ChargeLimit
		}
		hero.Equipment[items.SlotMainHand] = it
		p.g.combat.EquipmentMeleeAttack()
	}
}

// stageSpellTargets gives target-dependent area flights actual recipients. The
// sandbox holds their AI still and refreshes them on each preview loop.
func (p *FxPreview) stageSpellTargets(def *config.SpellDefinitionConfig) {
	p.clearStage()
	key := fxStatusDummy()
	if def.Mechanic != nil && (def.Mechanic.Kind == config.MechanicTurnUndead || def.Mechanic.Kind == config.MechanicDestroyUndead) {
		// Pick a real eligible recipient; a living dummy would make these
		// previews silently no-op. Lowest key makes the stage deterministic.
		key = ""
		for k, m := range monster.MonsterConfig.Monsters {
			if m.Type == monster.TypeUndead && m.HasAttackStats() && !m.Boss && (key == "" || k < key) {
				key = k
			}
		}
	}
	offsets := [][2]float64{{3, -1.2}, {4.5, 0}, {3.5, 1.4}}
	// Scale the whole group together so every stun target is in range.
	if reach := def.StunRadiusTiles; reach > 0 {
		farthest := 0.0
		for _, p := range offsets {
			farthest = max(farthest, math.Hypot(p[0], p[1]))
		}
		factor := min(1, reach*.92/farthest)
		for i, p := range offsets {
			offsets[i] = [2]float64{p[0] * factor, p[1] * factor}
		}
	}
	if def.Mechanic != nil && def.Mechanic.MaxTargets > 0 {
		// The capped fan needs recipients in its authored reach. Twelve is a
		// stage readability limit, not the spell's gameplay target cap.
		count := min(def.Mechanic.MaxTargets, 12)
		radius := def.Mechanic.RadiusTiles
		if def.Physics != nil {
			radius = def.Physics.RangeTiles
		}
		offsets = make([][2]float64, count)
		for i := range offsets {
			a := (float64(i)/float64(max(1, count-1)) - .5) * 1.15
			d := min(4.5, radius*.82) * (1 - .13*float64(i%2))
			offsets[i] = [2]float64{math.Cos(a) * d, math.Sin(a) * d}
		}
	}
	p.stageTargets(key, offsets)
}

func (p *FxPreview) stageTargets(key string, offsets [][2]float64) {
	g := p.g
	ts := g.config.GetTileSize()
	for _, offset := range offsets {
		m := monster.NewMonster3DFromConfig(p.homeX+offset[0]*ts, p.homeY+offset[1]*ts, key, g.config)
		if m == nil {
			continue
		}
		m.HitPoints, m.MaxHitPoints = 100000, 100000
		m.Direction = math.Atan2(p.homeY-m.Y, p.homeX-m.X)
		g.registerSpawnedMonster(m)
	}
}

// refreshStagedStatus re-applies the selected state to the staged actor; every
// setter refreshes rather than stacks.
func (p *FxPreview) refreshStagedStatus() {
	if len(p.g.world.Monsters) != 1 {
		p.stageStatus(p.caster())
		return
	}
	p.sel.mark(p.g, p.g.world.Monsters[0])
}

// stageStatus reproduces the motif from real game state: on the hero for card
// motifs, on a fresh stage monster facing the camera for world motifs.
func (p *FxPreview) stageStatus(hero *character.MMCharacter) {
	p.clearStage()
	g := p.g
	if p.sel.onHero {
		if e, ok := statusVisualEntryFor(p.sel.status); ok {
			e.hero(g, hero)
		}
		return
	}
	key := fxStatusDummy()
	def, err := monster.MonsterConfig.GetMonsterByKey(key)
	if err != nil {
		return
	}
	ts := float64(g.config.GetTileSize())
	m := monster.NewMonster3DFromConfig(p.homeX+previewStageDistanceTiles(def)*ts, p.homeY, key, g.config)
	if m == nil {
		return
	}
	m.Direction = math.Atan2(p.homeY-m.Y, p.homeX-m.X)
	p.sel.mark(g, m)
	g.registerSpawnedMonster(m)
}

// resolveStageImpacts gives the empty preview stage a target plane. A burst
// belongs to the flying projectile and starts only when it reaches that plane.
// Use the game's impact handlers so ranged weapons and spell variants keep
// their normal impact style; utility and zone spells retain their cast visuals.
func (p *FxPreview) resolveStageImpacts() {
	g := p.g
	dx, dy := math.Cos(p.homeA), math.Sin(p.homeA)
	contact := func(x, y, vx, vy, rangeTiles float64) (float64, float64, bool) {
		distance := (p.stageX-p.homeX)*dx + (p.stageY-p.homeY)*dy
		// Short-range shots must reach the exhibit before their lifetime ends.
		if rangeTiles > 0 {
			distance = math.Min(distance, rangeTiles*float64(g.config.GetTileSize())*.8)
		}
		beyond := (x-p.homeX)*dx + (y-p.homeY)*dy - distance
		speed := vx*dx + vy*dy
		if beyond < 0 || speed <= 0 {
			return 0, 0, false
		}
		return x - vx*beyond/speed, y - vy*beyond/speed, true
	}
	for i := range g.magicProjectiles {
		shot := &g.magicProjectiles[i]
		if !shot.Active || shot.NoCollide {
			continue
		}
		def, ok := config.GetSpellDefinition(shot.SpellType)
		if !ok || def == nil || def.DealsNoDamage || def.ZoneRadiusTiles > 0 {
			continue
		}
		physics, err := g.config.GetSpellConfig(shot.SpellType)
		if err != nil || physics == nil {
			continue
		}
		x, y, hit := contact(shot.X, shot.Y, shot.VelX, shot.VelY, physics.RangeTiles)
		if !hit {
			continue
		}
		shot.X, shot.Y = x, y
		wrapper := MagicProjectileWrapper{MagicProjectile: shot, game: g}
		wrapper.OnCollision(x, y)
		wrapper.ApplyCollisionEffects()
		g.collisionSystem.UnregisterEntity(shot.ID)
	}
	for i := range g.arrows {
		shot := &g.arrows[i]
		if !shot.released() || shot.Signature.ReturnLeg {
			continue
		}
		def, ok := config.GetWeaponDefinition(shot.BowKey)
		if !ok || def == nil || def.Physics == nil {
			continue
		}
		x, y, hit := contact(shot.X, shot.Y, shot.VelX, shot.VelY, def.Physics.RangeTiles)
		if !hit {
			continue
		}
		shot.X, shot.Y = x, y
		if shot.Signature.Flare {
			// The common contact plane acts as a hit for this exhibit. Resolve
			// through combat, then remove the recipient before drawing: the
			// weapon stage stays empty like every other ranged preview.
			target := &monster.Monster3D{ID: "fx_contact", X: x, Y: y, HitPoints: 1000000, MaxHitPoints: 1000000, NoKillRewards: true}
			staged := g.world.Monsters
			g.world.Monsters = append(g.world.Monsters, target)
			g.combat.applyProjectileDamage(shot, target, shot.ID)
			g.world.Monsters = staged
		} else {
			wrapper := ArrowWrapper{Arrow: shot, game: g}
			wrapper.OnCollision(x, y)
			wrapper.ApplyCollisionEffects()
		}
	}
	// The stage contact ends shots like a wall does: blades turn back first.
	g.combat.turnSpentBlades()
	for i := range g.arrows {
		if shot := &g.arrows[i]; !shot.Active {
			g.collisionSystem.UnregisterEntity(shot.ID)
		}
	}
}

// Step advances the sandbox one tick - the same sub-updates the game loop runs
// for effects, minus input/monsters.
func (p *FxPreview) Step() {
	// Editor preview sandboxes share the global world manager; re-pin our stage
	// in case another preview tab switched the current map.
	world.GlobalWorldManager.CurrentMapKey = fxStageMapKey
	g := p.g
	gl := g.gameLoop
	g.updateInterfacePresentation()
	if p.sel.Kind == FxDialogue {
		p.tick++
		return
	}
	g.frameCount++
	gl.updateSpecialEffects()
	gl.updateProjectilesAndImpacts()
	p.resolveStageImpacts()

	p.tick++
	if p.sel.combatExhibit() {
		if !p.advanceCombatExhibit() {
			if p.sel.dodge || picturedMoves[p.sel.move].woundedHero {
				p.sel.alternate = !p.sel.alternate
			}
			p.Select(p.sel)
		}
		return
	}
	interval := g.framesForSeconds(fxRespawnSeconds)
	if p.sel.Kind == FxTrap {
		// Show the armed device, then its actual activation and complete fade.
		armedTicks := g.framesForSeconds(1.5)
		if p.tick == armedTicks {
			for _, trap := range g.traps {
				g.startTrapBurst(trap)
			}
			g.traps = g.traps[:0]
		}
		interval = armedTicks + g.framesForSeconds(trapBurstSeconds+.125)
	}
	if p.tick >= interval {
		if (p.sel.Kind == FxSpell || p.sel.Kind == FxWeapon || p.sel.Kind == FxFlask || p.sel.Kind == FxTechnique) && p.attackVisualsActive() {
			return
		}
		p.tick = 0
		// Refresh a staged monster in place: the effects pass ticks control
		// timers (Charm, Bind), and a new actor would reseed its animation.
		if p.sel.mark != nil {
			p.refreshStagedStatus()
			return
		}
		if p.sel.usesCardStage() {
			p.clearStage()
		}
		p.spawn()
	}
}

// attackVisualsActive keeps a full flight, contact burst and fade in one loop.
// Fields keep their authored lifetime instead of stacking a new cast each loop.
func (p *FxPreview) attackVisualsActive() bool {
	g := p.g
	for _, shot := range g.magicProjectiles {
		if shot.Active {
			return true
		}
	}
	for _, shot := range g.arrows {
		if shot.Active {
			return true
		}
	}
	for _, shot := range g.flasks {
		if shot.Active {
			return true
		}
	}
	for _, slash := range g.slashEffects {
		if slash.Active {
			return true
		}
	}
	for _, hit := range g.spellHitEffects {
		if hit.Active {
			return true
		}
	}
	return len(g.buffFxAnims) > 0 || len(g.spellWorldVisuals) > 0 || len(g.elementalAttackEffects) > 0 ||
		len(g.persistentDamageZones) > 0 || len(g.pendingMortars) > 0 || len(g.starRains) > 0
}

// Scene renders the sandbox through the real renderer into an offscreen image
// sized to the game's world resolution (the renderer's projection math reads
// that size, not the target's bounds). The editor scales it into its panel.
func (p *FxPreview) Scene() *ebiten.Image {
	cw, ch := p.g.worldWidth(), p.g.worldHeight()
	if p.scene == nil || p.scene.Bounds().Dx() != cw || p.scene.Bounds().Dy() != ch {
		p.scene = ebiten.NewImage(cw, ch)
	}
	p.scene.Clear()
	if p.sel.Kind == FxDialogue {
		p.scene.Fill(choiceInk)
		// Alternate speaking and listening on the same clock as the dialog.
		ui := p.g.gameLoop.ui
		t := float64(p.tick) / float64(p.g.tickRate())
		if p.sel.portalSprite != "" {
			ui.drawPortalPlate(p.scene, layoutRect{0, 0, cw, ch}, p.sel.portalSprite, t)
			return p.scene
		}
		var jaw, round float32
		if n := len(p.speech.letters); n > 0 {
			jaw, round = p.speech.voice(math.Mod(t, p.speech.letters[n-1]+1))
		}
		ui.drawDialoguePortrait(p.scene, centeredRect(cw, ch, ch/2, ch), p.sel.Key, t, jaw, round)
		return p.scene
	}
	p.g.gameLoop.renderer.RenderFirstPersonView(p.scene)
	// Show only the HUD elements involved in the selected spell.
	if p.sel.Kind == FxSpell {
		if d, ok := config.GetSpellDefinition(p.sel.Key); ok && d.Graphics != nil {
			ui := p.g.gameLoop.ui
			if castOverlayStyles[d.Graphics.CastOverlay].card != castCardNone {
				ui.drawPartyUI(p.scene)
			}
			if d.RadarRadiusTiles > 0 {
				ui.drawCompass(p.scene)
				ui.drawWizardEyeRadar(p.scene)
			}
		}
	}
	if d := p.sel.source; p.sel.move != "" || d != nil && relicCrosses(d) {
		p.g.gameLoop.ui.drawPartyUI(p.scene)
	} else if d != nil && relicPictured(d) || p.sel.onHero && p.sel.combatExhibit() {
		p.drawPortraitExhibit()
	} else if p.sel.usesCardStage() {
		p.drawCardStage(p.scene)
	}
	return p.scene
}

// drawCardStage draws one oversized party-card box centre-screen and plays the
// selected card FX over it - the same UISystem draw calls the HUD uses.
func (p *FxPreview) drawCardStage(screen *ebiten.Image) {
	cw, ch := p.g.worldWidth(), p.g.worldHeight()
	w, h := 220, 300
	if p.sel.impact.style != "" {
		w, h = partyCardPanelNativeWidth, partyCardPanelNativeHeight
	}
	x, y := (cw-w)/2, (ch-h)/2
	drawFilledRect(screen, x, y, w, h, color.RGBA{30, 30, 50, 235})
	drawRectBorder(screen, x, y, w, h, 2, color.RGBA{150, 150, 190, 255})
	ui := p.g.gameLoop.ui
	if p.sel.impact.style != "" {
		effects := ui.partyCardEffects(fxHeroIdx, w, h, true)
		ui.drawCardImpact(effects, w, h, fxHeroIdx)
		op := &ebiten.DrawImageOptions{}
		op.GeoM.Translate(float64(x), float64(y))
		uiDrawImage(screen, effects, op)
		return
	}
	if p.sel.Kind == FxTechnique {
		p.g.gameLoop.renderer.drawTechniqueWard(screen, p.g.party.Members[fxHeroIdx], x, y, w, h)
		return
	}
	if p.sel.status != 0 {
		// Same painter and state derivation as the HUD's party card.
		hero := p.g.party.Members[fxHeroIdx]
		statusCanvas{dst: screen, x: float64(x), y: float64(y), w: float64(w), h: float64(h),
			clock: ui.partyStatusClock(fxHeroIdx)}.drawHUD(&ui.statusGlyphs, p.g.partyStatusVisuals(hero))
		return
	}
	for _, c := range fxCardExhibits {
		if c.key == p.sel.Key {
			c.draw(ui, screen, x, y, w, h)
		}
	}
}
