package game

import (
	"fmt"
	"math"
	"math/rand"

	uitext "ugataima/assets/text"
	"ugataima/internal/character"
	"ugataima/internal/collision"
	"ugataima/internal/config"
	damagecalc "ugataima/internal/damage"
	monsterPkg "ugataima/internal/monster"
	"ugataima/internal/spells"
	"ugataima/internal/status"
	"ugataima/internal/world"
)

// PersistentDamageZone is one fixed-position field cast, shared by radial zones
// such as Hot Steam and wall-cell zones such as Firewall.
type PersistentDamageZone struct {
	visualStart    int64 // transient flame and steam onset, independent of damage ticks
	SpellID        string
	FieldID        uint64  // logical cast; all cells of one wall share it
	MapKey         string  // map the zone was cast on - it never follows the party
	X, Y           float64 // world center (fixed at cast)
	Radius         float64 // pixels
	FramesLeft     int     // total lifetime remaining (frames)
	TickDamage     int
	TrueTickDamage int
	ResistPierce   int // snapshotted from the caster's school mastery
	// Caster is the hero who laid the field, nil when that hero is gone: its
	// damage is that hero's (a judgment boss weighs it). Saved by its ActorID.
	// Proxy: Caster is a weapon proc's stand-in (zoneProxyCaster), saved with
	// its Intellect.
	Caster         *character.MMCharacter
	Proxy          bool
	IntervalFrames int // RT damage cadence
	tickCounter    int // frames since last RT tick
	// AxisX/AxisY is the unit vector a WALL zone runs along (Firewall). Zero for
	// a radial zone (Hot Steam). Fire renders its flames along this axis, so the
	// curtain stays flat instead of filling the tile.
	AxisX, AxisY float64
	// entered stamps monsters billed since this cell's last tick. Entry checks
	// combine stamps across cells sharing FieldID, so one wall acts as one field
	// while separate casts keep independent cadence. Transient: reload re-arms it.
	entered map[string]bool
}

func (g *MMGame) allocatePersistentDamageZoneFieldID() uint64 {
	g.nextPersistentDamageZoneFieldID++
	if g.nextPersistentDamageZoneFieldID == 0 {
		g.nextPersistentDamageZoneFieldID = 1
	}
	return g.nextPersistentDamageZoneFieldID
}

// ensurePersistentDamageZoneFieldIDs migrates legacy/test cells that predate field IDs.
// A zero-ID cell becomes its own field; released saves never contained a
// multi-cell wall, so this preserves the old single-zone contract.
func (g *MMGame) ensurePersistentDamageZoneFieldIDs() {
	for i := range g.persistentDamageZones {
		if id := g.persistentDamageZones[i].FieldID; id > g.nextPersistentDamageZoneFieldID {
			g.nextPersistentDamageZoneFieldID = id
		}
	}
	for i := range g.persistentDamageZones {
		if g.persistentDamageZones[i].FieldID == 0 {
			g.persistentDamageZones[i].FieldID = g.allocatePersistentDamageZoneFieldID()
		}
	}
}

func (g *MMGame) reseedPersistentDamageZoneFieldIDs() {
	g.nextPersistentDamageZoneFieldID = 0
	g.ensurePersistentDamageZoneFieldIDs()
}

// tryCastPersistentDamageZone handles every persistent-zone spell. It creates
// one radial cell or a fixed wall of cells and snapshots the caster identity.
func (cs *CombatSystem) tryCastPersistentDamageZone(spellID spells.SpellID, def spells.SpellDefinition, caster *character.MMCharacter) spellCastOutcome {
	return cs.castPersistentDamageZone(spellID, def, caster, false)
}

func (cs *CombatSystem) castPersistentDamageZone(spellID spells.SpellID, def spells.SpellDefinition, caster *character.MMCharacter, automatic bool) spellCastOutcome {
	if def.ZoneRadiusTiles <= 0 {
		return castNotHandled
	}
	tile := float64(cs.game.config.GetTileSize())
	interval := cs.game.framesForSeconds(def.ZoneTickSeconds)
	// Duration scales with mastery (CalculateSpellDurationFrames), matching the
	// in-game tooltip - same source of truth as every other timed spell.
	frames := cs.CalculateSpellDurationFrames(spellID, caster)
	// Every tick repeats the cast's hit; its damage class decides the crit.
	tickParts, _ := cs.spellHit(def, caster)
	newZone := PersistentDamageZone{
		visualStart:    cs.game.frameCount,
		SpellID:        string(spellID),
		FieldID:        cs.game.allocatePersistentDamageZoneFieldID(),
		MapKey:         currentMapKey(),
		X:              cs.game.camera.X,
		Y:              cs.game.camera.Y,
		Radius:         def.ZoneRadiusTiles * tile,
		FramesLeft:     frames,
		TickDamage:     tickParts.Normal,
		TrueTickDamage: tickParts.True,
		ResistPierce:   cs.spellResistPierce(caster, string(spellID)),
		Caster:         caster,
		IntervalFrames: interval,
	}

	cells := cs.zoneCastCells(newZone, def, tile)
	if len(cells) == 0 {
		cs.game.AddCombatMessage(uitext.Text("combat.there_is_no_open_ground_for", def.Name))
		return castNoEffect
	}
	cs.mergeZoneCastWithPolicy(cells, automatic)
	cs.game.AddCombatMessage(spellCastMessage(def))
	cs.game.setBuffStatus(string(spellID), frames)
	return castCommitted
}

// zoneCastCells builds the cells one cast occupies: a wall spell
// (zone_width_tiles) lays one per tile across the party's facing,
// zone_ahead_tiles ahead; any other zone is a single cell on the party. Cells
// snap to tile centres - a zone covers TILES, and tiles decide what a re-cast
// refreshes.
func (cs *CombatSystem) zoneCastCells(proto PersistentDamageZone, def spells.SpellDefinition, tile float64) []PersistentDamageZone {
	g := cs.game
	snap := func(cell PersistentDamageZone) PersistentDamageZone {
		cell.X, cell.Y = TileCenterFromTile(TileIndex(cell.X, tile), TileIndex(cell.Y, tile), tile)
		return cell
	}
	blocked := func(cell PersistentDamageZone) bool {
		return g.world != nil && g.world.IsTileBlockingTerrainAt(TileIndex(cell.X, tile), TileIndex(cell.Y, tile))
	}
	if def.ZoneWidthTiles <= 1 {
		cell := snap(proto)
		if blocked(cell) {
			return nil
		}
		return []PersistentDamageZone{cell}
	}

	ahead := def.ZoneAheadTiles
	if ahead <= 0 {
		ahead = 1
	}
	fx, fy := math.Cos(cs.partyAttackAngle()), math.Sin(cs.partyAttackAngle())
	rx, ry := -fy, fx // camera right, in world space
	// The wall runs along the GRID AXIS nearest the facing's right vector. Laying
	// it on the raw diagonal instead leaves cells sharing a tile (a 3-wide wall
	// becoming 2 cells) or sitting corner-to-corner with a gap between them.
	stepX, stepY := 0, 1
	if math.Abs(rx) > math.Abs(ry) {
		stepX, stepY = 1, 0
	}
	if (stepX == 1 && rx < 0) || (stepY == 1 && ry < 0) {
		stepX, stepY = -stepX, -stepY
	}
	centerTX := TileIndex((g.camera.X + fx*ahead*tile), tile)
	centerTY := TileIndex((g.camera.Y + fy*ahead*tile), tile)
	half := (def.ZoneWidthTiles - 1) / 2
	cells := make([]PersistentDamageZone, 0, def.ZoneWidthTiles)
	for i := 0; i < def.ZoneWidthTiles; i++ {
		off := i - half
		cell := proto
		cell.X, cell.Y = TileCenterFromTile(centerTX+stepX*off, centerTY+stepY*off, tile)
		cell.AxisX, cell.AxisY = float64(stepX), float64(stepY)
		if blocked(cell) {
			continue
		}
		cells = append(cells, cell)
	}
	return cells
}

// mergeZoneCastWithPolicy lays a cast's cells in by TILE. A cell on ground the
// same spell already covers replaces that cell (refresh, never extend); a cell
// on fresh ground is appended. Tiles the cast does NOT lay are untouched - a
// shifted wall must not refresh the old edge tile. Cells compare by WORLD, since
// two region keys share one map on the unified world.
func (cs *CombatSystem) mergeZoneCastWithPolicy(cells []PersistentDamageZone, automatic bool) {
	if len(cells) == 0 {
		return
	}
	tile := float64(cs.game.config.GetTileSize())
	sameWorldZone := func(a, b string) bool {
		if wm := world.GlobalWorldManager; wm != nil {
			return wm.SameWorldKey(a, b)
		}
		return a == b
	}
	sameTile := func(a, b PersistentDamageZone) bool {
		return TileIndex(a.X, tile) == TileIndex(b.X, tile) && TileIndex(a.Y, tile) == TileIndex(b.Y, tile)
	}

	live := cs.game.persistentDamageZones
	for _, cell := range cells {
		matched := false
		for i := range live {
			z := &live[i]
			if z.SpellID != cell.SpellID || !sameWorldZone(z.MapKey, cell.MapKey) {
				continue
			}
			if sameTile(*z, cell) {
				matched = true
				// An involuntary proc cannot downgrade an active cast or reset
				// its cadence/entry stamps. Manual recasts still replace cells.
				if automatic && z.FramesLeft > 0 && (z.TickDamage > cell.TickDamage || z.TrueTickDamage > cell.TrueTickDamage || z.ResistPierce > cell.ResistPierce || z.FramesLeft > cell.FramesLeft) {
					continue
				}
				cell.tickCounter, cell.entered = 0, nil // relaid: fresh cadence
				*z = cell
			}
		}
		if !matched {
			live = append(live, cell)
		}
	}
	cs.game.persistentDamageZones = live
}

// zoneSourceName is the zone's display name for combat messages - the spell's
// authored name, falling back to the raw id for a stub/legacy zone.
func zoneSourceName(spellID string) string {
	if def, err := spells.GetSpellDefinitionByID(spells.SpellID(spellID)); err == nil && def.Name != "" {
		return def.Name
	}
	return spellID
}

// firingZoneCell is one cell that reached its tick interval, plus how many ticks
// it owes this pass.
type firingZoneCell struct {
	cell  PersistentDamageZone
	ticks int
}

// zoneStampedAny: the monster is stamped somewhere in the spell's live cells,
// i.e. already paid this spell and is still inside the stamping field.
func zoneStampedAny(view []*PersistentDamageZone, monsterID string) bool {
	for _, z := range view {
		if z.entered[monsterID] {
			return true
		}
	}
	return false
}

// dropStaleZoneStamps forgets monsters a FIELD no longer covers: a stamp means
// "paid AND still inside that field". Per field, not per cell - standing on one
// tile of a wall keeps the whole wall paid. only limits the check to those
// monsters' stamps (a walker's crossed tile); nil checks every stamp.
func (cs *CombatSystem) dropStaleZoneStamps(cells []*PersistentDamageZone, only []*monsterPkg.Monster3D) {
	tile := float64(cs.game.config.GetTileSize())
	roster := only
	if roster == nil {
		roster = cs.game.world.Monsters
	}
	pos := map[string][2]float64{}
	for _, m := range roster {
		if m != nil && m.IsAlive() {
			pos[m.ID] = [2]float64{m.X, m.Y}
		}
	}
	byField := map[uint64][]*PersistentDamageZone{}
	for _, z := range cells {
		byField[z.FieldID] = append(byField[z.FieldID], z)
	}
	for _, field := range byField {
		stamped := map[string]bool{}
		for _, z := range field {
			for id := range z.entered {
				stamped[id] = true
			}
		}
		for id := range stamped {
			covered := false
			p, ok := pos[id]
			if !ok && only != nil {
				continue // not one of the given monsters
			}
			if ok {
				for _, z := range field {
					if cs.zoneDamageBand(z, p[0], p[1], tile) > 0 {
						covered = true
						break
					}
				}
			}
			if !covered {
				for _, z := range field {
					delete(z.entered, id)
				}
			}
		}
	}
}

// isWallCell: only a wall zone (Firewall) carries a run axis.
func (z *PersistentDamageZone) isWallCell() bool { return z.AxisX != 0 || z.AxisY != 0 }

// coversMonster is the zone hit test. A wall cell covers exactly its TILE (it is
// laid and merged in tile terms; its 0.55 radius is render spread only); a radial
// field covers its circle.
func (z *PersistentDamageZone) coversMonster(mx, my, tile float64) bool {
	if z.isWallCell() {
		return TileIndex(mx, tile) == TileIndex(z.X, tile) && TileIndex(my, tile) == TileIndex(z.Y, tile)
	}
	dx, dy := z.X-mx, z.Y-my
	return dx*dx+dy*dy <= z.Radius*z.Radius // squared: runs cells x monsters every frame
}

// zoneCoveredMonsters maps each of monsters to every supplied cell covering it.
// The caller bills the monster once, then stamps every logical field it
// occupies.
func (cs *CombatSystem) zoneCoveredMonsters(cells []*PersistentDamageZone, monsters []*monsterPkg.Monster3D) map[*monsterPkg.Monster3D][]*PersistentDamageZone {
	covered := map[*monsterPkg.Monster3D][]*PersistentDamageZone{}
	tile := float64(cs.game.config.GetTileSize())
	for _, z := range cells {
		if z.TickDamage <= 0 && z.TrueTickDamage <= 0 {
			continue
		}
		// A zone lives on the map it was cast on: same coordinates on another map
		// would scald that map's monsters out of thin air.
		if z.MapKey != "" && !mapKeyOnCurrentWorld(z.MapKey) {
			continue
		}
		for _, m := range monsters {
			// An invulnerable boss (sealed or idol-warded) is unscathed by the zone.
			if m == nil || !m.IsAlive() || !partyAreaHurts(m) {
				continue
			}
			if cs.zoneDamageBand(z, m.X, m.Y, tile) == 0 {
				continue
			}
			covered[m] = append(covered[m], z)
		}
	}
	return covered
}

// billZoneTicks charges the ticks owed by the cells that just fired, per tick
// index and per spell. A firing cell clears its own stamps first, so its
// occupants are re-billed; a monster still stamped by ANOTHER cell of the spell
// (an overlapping cast that billed it last) is skipped - overlap never stacks.
func (cs *CombatSystem) billZoneTicks(firing []firingZoneCell) {
	maxTicks := 0
	for i := range firing {
		if firing[i].ticks > maxTicks {
			maxTicks = firing[i].ticks
		}
	}
	for t := 0; t < maxTicks; t++ {
		bySpell := map[string][]*PersistentDamageZone{}
		var order []string
		for i := range firing {
			if firing[i].ticks <= t {
				continue
			}
			cell := &firing[i].cell
			cell.entered = nil // this cell's fresh tick bills everyone inside it again
			if bySpell[cell.SpellID] == nil {
				order = append(order, cell.SpellID)
			}
			bySpell[cell.SpellID] = append(bySpell[cell.SpellID], cell)
		}
		for _, id := range order {
			cs.damageZoneMonsters(id, bySpell[id], cs.zoneTickView(id, bySpell[id]))
		}
		// The firing copies own the stamps; hand them back to the live cells.
		cs.syncZoneStamps(firing)
	}
}

// zoneTickView is the stamp authority during a tick pass: the firing copies plus
// the spell's live cells that are not firing (a firing cell's live counterpart
// holds stale stamps until syncZoneStamps).
func (cs *CombatSystem) zoneTickView(spellID string, firingCells []*PersistentDamageZone) []*PersistentDamageZone {
	tile := float64(cs.game.config.GetTileSize())
	type cellKey struct {
		field  uint64
		tx, ty int
	}
	fired := map[cellKey]bool{}
	view := append([]*PersistentDamageZone(nil), firingCells...)
	for _, z := range firingCells {
		fired[cellKey{z.FieldID, TileIndex(z.X, tile), TileIndex(z.Y, tile)}] = true
	}
	for i := range cs.game.persistentDamageZones {
		z := &cs.game.persistentDamageZones[i]
		if z.SpellID != spellID || fired[cellKey{z.FieldID, TileIndex(z.X, tile), TileIndex(z.Y, tile)}] {
			continue
		}
		view = append(view, z)
	}
	return view
}

// syncZoneStamps copies burn stamps from firing cell copies back to their live
// cells. FieldID separates identical tile coordinates on different maps.
func (cs *CombatSystem) syncZoneStamps(firing []firingZoneCell) {
	tile := float64(cs.game.config.GetTileSize())
	for i := range firing {
		src := &firing[i].cell
		for j := range cs.game.persistentDamageZones {
			live := &cs.game.persistentDamageZones[j]
			if live.SpellID != src.SpellID || live.FieldID != src.FieldID {
				continue
			}
			if TileIndex(live.X, tile) == TileIndex(src.X, tile) && TileIndex(live.Y, tile) == TileIndex(src.Y, tile) {
				live.entered = src.entered
				break
			}
		}
	}
}

// applyZoneEntrySpell bills whatever has ENTERED the spell since its last tick.
// Runs every RT frame and once at the end of a TB monster round, so crossing a
// zone always costs at least one tick's damage. Stale stamps are dropped first,
// so walking out of one cast and into another pays a fresh entry hit.
func (cs *CombatSystem) applyZoneEntrySpell(spellID string) {
	cs.applyZoneEntrySpellTo(spellID, nil)
}

// applyZoneEntrySpellTo is applyZoneEntrySpell for the given monsters only
// (nil: every monster), their stamps and coverage alone.
func (cs *CombatSystem) applyZoneEntrySpellTo(spellID string, monsters []*monsterPkg.Monster3D) {
	cs.game.ensurePersistentDamageZoneFieldIDs()
	var cells []*PersistentDamageZone
	for i := range cs.game.persistentDamageZones {
		if z := &cs.game.persistentDamageZones[i]; z.SpellID == spellID && z.FramesLeft > 0 {
			cells = append(cells, z)
		}
	}
	cs.dropStaleZoneStamps(cells, monsters)
	if monsters == nil {
		monsters = cs.game.world.Monsters
	}
	cs.damageZoneMonstersIn(spellID, cells, cells, monsters)
}

// stampCoveredZoneFields marks every cell belonging to a field the monster
// currently occupies. This is what lets a mob cross a multi-cell wall without
// paying a second entry hit.
func stampCoveredZoneFields(cells, covering []*PersistentDamageZone, monsterID string) {
	fields := map[uint64]bool{}
	for _, z := range covering {
		fields[z.FieldID] = true
	}
	for _, z := range cells {
		if !fields[z.FieldID] {
			continue
		}
		if z.entered == nil {
			z.entered = map[string]bool{}
		}
		z.entered[monsterID] = true
	}
}

// damageZoneMonsters bills every monster covered by a coverage cell and not
// stamped anywhere in view - ONE hit per spell per pass, however many cells or
// casts overlap it. The snapshot comes from the first covering cell (stable
// slice order); the hit stamps every covering field in view.
func (cs *CombatSystem) damageZoneMonsters(spellID string, coverage, view []*PersistentDamageZone) {
	cs.damageZoneMonstersIn(spellID, coverage, view, cs.game.world.Monsters)
}

// damageZoneMonstersIn is damageZoneMonsters for the given monsters only.
func (cs *CombatSystem) damageZoneMonstersIn(spellID string, coverage, view []*PersistentDamageZone, monsters []*monsterPkg.Monster3D) {
	if len(coverage) == 0 {
		return
	}
	// Element = the spell's authored school, so resistance matches the flames.
	damageTypeStr := spellDamageTypeStr(spellID)
	covered := cs.zoneCoveredMonsters(coverage, monsters)
	for _, m := range monsters {
		covering := covered[m]
		if len(covering) == 0 {
			continue
		}
		if zoneStampedAny(view, m.ID) {
			continue
		}
		stampCoveredZoneFields(view, covering, m.ID)
		z := covering[0]
		band := cs.zoneDamageBand(z, m.X, m.Y, float64(cs.game.config.GetTileSize()))
		for _, candidate := range covering[1:] {
			next := cs.zoneDamageBand(candidate, m.X, m.Y, float64(cs.game.config.GetTileSize()))
			if next > band {
				z, band = candidate, next
			}
		}
		raw := damagecalc.Parts{Normal: z.TickDamage, True: z.TrueTickDamage}
		def, _ := config.GetSpellDefinition(spellID)
		if band == 1 {
			raw = raw.Scaled(def.ZoneEdgeDamagePercent)
		}
		attack := cs.spellAttack(z.Caster, spellID, raw, z.ResistPierce)
		cs.reportIndirectHit(m, cs.applyPartyMonsterAttack(m, attack).DealtDamage, zoneSourceName(spellID), damageTypeStr)
		if damageTypeStr == damagecalc.Water.String() {
			cs.game.spawnSteamPuff(m.X, m.Y) // scalding steam keeps its own puff
		}
		if def != nil && def.ZoneBurnSeconds > 0 && m.IsAlive() {
			cs.afflictMonster(m, z.Caster, monsterBurn, cs.game.framesForSeconds(def.ZoneBurnSeconds), logToneGood, false)
		}
		cs.finishIndirectKill(m)
	}
}

// updatePersistentDamageZonesRT advances zones only in real time. TB owns the same clock at
// the monster-round boundary in tickPersistentDamageZonesTB.
func (gl *GameLoop) updatePersistentDamageZonesRT() {
	if gl.game.turnBasedMode {
		return
	}
	gl.applyZoneEntryDamageAll()
	gl.advancePersistentDamageZones(1)
}

// applyZoneEntryDamageAll gives every live spell field its entry pass.
func (gl *GameLoop) applyZoneEntryDamageAll() {
	for _, spellID := range gl.game.liveZoneSpellIDs() {
		gl.game.combat.applyZoneEntrySpell(spellID)
	}
}

// applyZoneEntryDamageFor is applyZoneEntryDamageAll for the given monsters.
func (gl *GameLoop) applyZoneEntryDamageFor(monsters ...*monsterPkg.Monster3D) {
	if len(monsters) == 0 {
		return
	}
	for _, spellID := range gl.game.liveZoneSpellIDs() {
		gl.game.combat.applyZoneEntrySpellTo(spellID, monsters)
	}
}

// liveZoneSpellIDs lists the spells with at least one live cell, in a stable
// order so damage never depends on map iteration.
func (g *MMGame) liveZoneSpellIDs() []string {
	var ids []string
	seen := map[string]bool{}
	for i := range g.persistentDamageZones {
		if z := &g.persistentDamageZones[i]; z.FramesLeft > 0 && !seen[z.SpellID] {
			seen[z.SpellID] = true
			ids = append(ids, z.SpellID)
		}
	}
	return ids
}

// advancePersistentDamageZones advances lifetime and cadence by elapsedFrames. It is the
// single RT/TB implementation: one RT frame passes 1; one TB monster round
// passes the configured three-second equivalent. Damage is resolved before
// final-turn expiry, matching poison/burn's final active tick.
func (gl *GameLoop) advancePersistentDamageZones(elapsedFrames int) {
	gl.game.ensurePersistentDamageZoneFieldIDs()
	zones := gl.game.persistentDamageZones
	if len(zones) == 0 || elapsedFrames <= 0 {
		return
	}
	// Several zones can share one spell id (recasts at different spots), but
	// the HUD has ONE status per id - aggregate to the LONGEST-lived survivor,
	// and clear an id only when its last zone expired (per-zone updates let a
	// short zone wipe the icon of a longer one, order-dependent).
	expired := map[string]bool{}
	// Cells that fire this pass, captured BY VALUE: an expiring cell still owes its
	// last tick, and only the cells that actually reached their interval may bill.
	var firing []firingZoneCell
	w := 0
	for i := range zones {
		z := &zones[i]
		if z.FramesLeft <= 0 {
			expired[z.SpellID] = true
			continue
		}

		interval := z.IntervalFrames
		if interval <= 0 {
			interval = config.RoundFrames(1, gl.game.config.GetTPS())
		}
		ticks, _ := status.TickDoT(&z.FramesLeft, &z.tickCounter, elapsedFrames, interval)
		if ticks > 0 {
			firing = append(firing, firingZoneCell{cell: *z, ticks: ticks})
		}

		if z.FramesLeft <= 0 {
			z.FramesLeft = 0
			expired[z.SpellID] = true
			continue
		}
		// Ambient steam is now a per-tile procedural bubble field drawn each
		// frame through the sorted sprite pass - no sparse particle spawns here.
		zones[w] = *z
		w++
	}
	gl.game.persistentDamageZones = zones[:w]
	gl.game.combat.billZoneTicks(firing)
	maxLeft := gl.game.syncPersistentDamageZoneStatuses()
	for id := range expired {
		if maxLeft[id] == 0 {
			gl.game.updateBuffStatus(id, 0, false)
		}
	}
}

// tickPersistentDamageZonesTB fires a round's periodic ticks. The entry pass belongs at the
// END of the monster turn (updateMonstersTurnBased), once the mobs have moved.
//
// tickPersistentDamageZonesTB advances Hot Steam by the same three seconds one TB round
// represents for poison/burn. With its authored three-second interval this is
// exactly one damage tick, and no time passes while the player deliberates.
func (gl *GameLoop) tickPersistentDamageZonesTB() {
	gl.advancePersistentDamageZones(config.RoundFrames(1, gl.game.config.GetTPS()))
}

// syncPersistentDamageZoneStatuses rebuilds the one-HUD-icon-per-spell view without
// advancing zone time. Load uses it because a restored TB game may deliberate
// indefinitely before the next monster round updates the zone. Returns each
// spell's longest remaining zone, in frames.
func (g *MMGame) syncPersistentDamageZoneStatuses() map[string]int {
	maxLeft := map[string]int{}
	for i := range g.persistentDamageZones {
		z := &g.persistentDamageZones[i]
		if z.FramesLeft > maxLeft[z.SpellID] {
			maxLeft[z.SpellID] = z.FramesLeft
		}
	}
	for id, left := range maxLeft {
		g.updateBuffStatus(id, left, left > 0)
	}
	return maxLeft
}

// spawnSteamPuff emits a small cluster of rising, fading whitish-gray particles
// at a point - the look of scalding steam.
func (g *MMGame) spawnSteamPuff(x, y float64) {
	g.hitEffectsMu.Lock()
	defer g.hitEffectsMu.Unlock()
	g.appendSteamPuffLocked(x, y, 5)
}

// appendSteamPuffLocked builds one rising steam puff. Caller holds hitEffectsMu.
func (g *MMGame) appendSteamPuffLocked(x, y float64, count int) {
	base := [3]int{220, 225, 230} // pale gray-white steam
	particles := make([]SpellHitParticle, 0, count)
	for i := 0; i < count; i++ {
		tint := mixColor(base, [3]int{255, 255, 255}, rand.Float64()*0.5)
		life := g.framesBetween(SpellParticleLifeSeconds, .25)
		particles = append(particles, SpellHitParticle{
			X:        x,
			Y:        y,
			OffsetX:  (rand.Float64() - 0.5) * 10,
			OffsetY:  (rand.Float64() - 0.5) * 6,
			VelX:     (rand.Float64() - 0.5) * 60,
			VelY:     -(96 + rand.Float64()*120), // rise like steam
			Gravity:  -288,
			Color:    tint,
			LifeTime: life,
			MaxLife:  life, // the fade starts at once, like every other particle
			Size:     SpellParticleSize,
			Active:   true,
		})
	}
	g.spellHitEffects = append(g.spellHitEffects, SpellHitEffect{Particles: particles, Active: true})
}

// PersistentDamageZoneSave is the JSON form of a PersistentDamageZone for save files.
type PersistentDamageZoneSave struct {
	SpellID        string  `json:"spell_id"`
	FieldID        uint64  `json:"field_id,omitempty"`
	MapKey         string  `json:"map_key,omitempty"`
	X              float64 `json:"x"`
	Y              float64 `json:"y"`
	Radius         float64 `json:"radius"`
	FramesLeft     int     `json:"frames_left" ticks:"frames"`
	TickDamage     int     `json:"tick_damage"`
	TrueTickDamage int     `json:"true_tick_damage,omitempty"`
	ResistPierce   int     `json:"resist_pierce,omitempty"`
	CasterID       uint64  `json:"caster_id,omitempty"` // the casting hero's ActorID
	Caster         string  `json:"caster,omitempty"`    // its name, read from saves without caster_id
	Proxy          bool    `json:"proxy,omitempty"`     // a weapon proc's stand-in with ProxyIntellect
	ProxyIntellect int     `json:"proxy_intellect,omitempty"`
	IntervalFrames int     `json:"interval_frames" ticks:"frames"`
	TickCounter    int     `json:"tick_counter,omitempty" ticks:"frames"`
	AxisX          float64 `json:"axis_x,omitempty"`
	AxisY          float64 `json:"axis_y,omitempty"`
}

func buildPersistentDamageZoneSaves(zones []PersistentDamageZone) []PersistentDamageZoneSave {
	if len(zones) == 0 {
		return nil
	}
	out := make([]PersistentDamageZoneSave, len(zones))
	for i, z := range zones {
		out[i] = PersistentDamageZoneSave{
			SpellID: z.SpellID, FieldID: z.FieldID, MapKey: z.MapKey, X: z.X, Y: z.Y, Radius: z.Radius,
			FramesLeft: z.FramesLeft, TickDamage: z.TickDamage, TrueTickDamage: z.TrueTickDamage, ResistPierce: z.ResistPierce,
			IntervalFrames: z.IntervalFrames, TickCounter: z.tickCounter,
			AxisX: z.AxisX, AxisY: z.AxisY,
		}
		if z.Caster != nil {
			out[i].CasterID, out[i].Caster = relicActorID(z.Caster), z.Caster.Name
			if z.Proxy {
				out[i].Proxy, out[i].ProxyIntellect = true, z.Caster.Intellect
			}
		}
	}
	return out
}

// restorePersistentDamageZones rebuilds zones from a save; legacy entries without a map
// are pinned to the map the save was made on (same migration as loot bags).
func restorePersistentDamageZones(saves []PersistentDamageZoneSave, saveMapKey string, party *character.Party) []PersistentDamageZone {
	if len(saves) == 0 {
		return nil
	}
	out := make([]PersistentDamageZone, len(saves))
	for i, s := range saves {
		mapKey := s.MapKey
		if mapKey == "" {
			mapKey = saveMapKey
		}
		caster := party.SavedHero(s.CasterID, s.Caster)
		if s.Proxy {
			// The stand-in keeps its hero's identity; a save without the ID
			// finds the hero by name.
			id := s.CasterID
			if caster != nil {
				id = relicActorID(caster)
			}
			caster = zoneProxyCaster(s.Caster, id, s.ProxyIntellect)
		}
		out[i] = PersistentDamageZone{
			SpellID: s.SpellID, FieldID: s.FieldID, MapKey: mapKey, X: s.X, Y: s.Y, Radius: s.Radius,
			FramesLeft: s.FramesLeft, TickDamage: s.TickDamage, TrueTickDamage: s.TrueTickDamage, ResistPierce: s.ResistPierce,
			Caster: caster, Proxy: s.Proxy, IntervalFrames: s.IntervalFrames, tickCounter: s.TickCounter,
			AxisX: s.AxisX, AxisY: s.AxisY,
		}
	}
	return out
}

// spellCastMessage is the authored cast line, falling back to a generic one.
func spellCastMessage(def spells.SpellDefinition) string {
	if def.Message != "" {
		return def.Message
	}
	return fmt.Sprintf("%s takes hold!", def.Name)
}

// zoneDamageBand derives adjacent heat from the parent flame. It owns no extra
// clock or stamps: crossing bands cannot buy a second entry hit.
func (cs *CombatSystem) zoneDamageBand(z *PersistentDamageZone, x, y, tile float64) int {
	if z.coversMonster(x, y, tile) {
		return 2
	}
	def, _ := config.GetSpellDefinition(z.SpellID)
	if def == nil || def.ZoneEdgeTiles == 0 || !z.isWallCell() {
		return 0
	}
	dx, dy := TileIndex(x, tile)-TileIndex(z.X, tile), TileIndex(y, tile)-TileIndex(z.Y, tile)
	reach := def.ZoneEdgeTiles
	if dx < -reach || dx > reach || dy < -reach || dy > reach {
		return 0
	}
	if !cs.game.zoneEdgeReaches(z, x, y) {
		return 0
	}
	return 1
}
func (g *MMGame) zoneEdgeReaches(z *PersistentDamageZone, x, y float64) bool {
	if g.world == nil {
		return false
	}
	if !g.sightLineClear(z.X, z.Y, x, y) {
		return false
	}
	return collision.CheckMovementLine(rewardReachTerrain{World3D: g.world}, g.config.GetTileSize(), z.X, z.Y, x, y)
}
