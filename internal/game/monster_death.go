package game

import (
	"math"
	"math/rand"

	"ugataima/internal/collision"
	"ugataima/internal/items"
	"ugataima/internal/monster"
	"ugataima/internal/world"
)

// monsterCorpse is presentation only. Dead actors leave AI, collision, combat
// targeting and save rosters immediately; rewards are never tied to this timer.
type monsterCorpse struct {
	key, spriteName, animation string
	model                      string // it breaks down as this model instead of a death strip
	x, y, sizeTiles, yaw       float64
	mirror                     bool
	flying                     bool
	arborealHeight             float64
	lift, dip                  float64
	started                    int64
	frameCount                 int
	promoted                   bool    // a campaign elite fell: its corpse keeps the reflection
	gleam                      float64 // gleam phase the live body was last drawn with
}

type lootHop struct {
	fromX, fromY float64
	started      int64
	duration     int64
	heightTiles  float64
}

func (h lootHop) progress(tick int64) float64 {
	if h.duration <= 0 {
		return 1
	}
	return math.Max(0, math.Min(1, float64(tick-h.started)/float64(h.duration)))
}
func (h lootHop) active(tick int64) bool  { return h.duration > 0 && h.progress(tick) < 1 }
func (h lootHop) waiting(tick int64) bool { return h.duration > 0 && tick < h.started }

func (g *MMGame) monsterDeathAnimation(m *monster.Monster3D) (string, int) {
	if g == nil || g.sprites == nil || m == nil {
		return "", 0
	}
	if g.usesMonsterModel(m) {
		return monsterDeathKind, 1 // no strip: it breaks down over death.model_seconds
	}
	for _, facing := range monsterFacings {
		name := monsterDeathKind + facing
		if count := g.sprites.AnimationFrameCount(m.GetSpriteType(), name); count > 0 {
			return name, count
		}
	}
	return "", 0
}

func (g *MMGame) beginMonsterDeath(m *monster.Monster3D) {
	animation, frames := g.monsterDeathAnimation(m)
	if animation == "" {
		return
	}
	x, y := m.X, m.Y
	if g.combat != nil {
		x, y = g.combat.monsterVisualPos(m)
	}
	yaw := m.StandeeYaw
	if m.StandeeYawTick == 0 {
		yaw = math.Atan2(y-g.camera.Y, x-g.camera.X) + math.Pi/2
	}
	var model string
	if animation == monsterDeathKind {
		model = m.Model
		yaw = m.ModelYaw
	}
	mirror := m.StandeeMirror
	// A frozen frontal heading has no decisive mirror. Preserve its previous
	// facing while accounting for a death sheet authored in the opposite direction.
	liveLeft, deathLeft := false, animation == monsterDeathKind+monsterFacings[1]
	kinds := []string{monsterWalkKind}
	if m.AttackAnimFrames > 0 {
		kinds = []string{monsterAttackKind, monsterWalkKind}
	}
	for _, kind := range kinds {
		if g.sprites.AnimationFrameCount(m.GetSpriteType(), kind+monsterFacings[0]) > 0 {
			break
		}
		if g.sprites.AnimationFrameCount(m.GetSpriteType(), kind+monsterFacings[1]) > 0 {
			liveLeft = true
			break
		}
	}
	mirror = mirror != (liveLeft != deathLeft)
	// Resolve facing from the death sheet itself, including left-only assets.
	if resolved, decisive := standeeMirrorFor(g.cameraBasis(), yaw, m.Direction, deathLeft); decisive {
		mirror = resolved
	}
	g.monsterCorpses = append(g.monsterCorpses, monsterCorpse{
		key: m.Key, spriteName: m.GetSpriteType(), animation: animation, model: model,
		x: x, y: y, sizeTiles: m.GetSizeGameMultiplier(), yaw: yaw,
		mirror: mirror, flying: m.Flying,
		arborealHeight: m.VisualHeightTiles(),
		lift:           m.Dodge.Lift, dip: m.Dodge.Dip,
		started: g.frameCount, frameCount: frames,
		promoted: m.Challenge.Promoted, gleam: m.GleamPhase,
	})
}

// corpseAge is how long ago it fell, in seconds, and corpsePlays how long its
// death takes before it starts to fade.
func (g *MMGame) corpseAge(c *monsterCorpse) float64 {
	return math.Max(0, float64(g.frameCount-c.started)/float64(g.config.GetTPS()))
}

func (g *MMGame) corpsePlays(c *monsterCorpse) float64 {
	if c.model != "" {
		return g.config.Graphics.Monster.Death.ModelSeconds
	}
	return float64(max(0, c.frameCount-1)) / float64(g.config.Graphics.Monster.Death.FPS)
}

func (g *MMGame) corpseFrameAndOpacity(c *monsterCorpse) (int, float32) {
	settings := g.config.Graphics.Monster.Death
	age, fadeStart := g.corpseAge(c), g.corpsePlays(c)
	frame := min(max(0, c.frameCount-1), int(age*float64(settings.FPS)))
	if monster.Airborne(c.flying, c.arborealHeight) {
		fadeStart = math.Max(fadeStart, settings.FallSeconds)
	}
	fadeAge := math.Max(0, age-fadeStart)
	return frame, float32(math.Max(0, 1-fadeAge/settings.FadeSeconds))
}

// World ticks advance in both RT and TB, but stop behind loading and modals.
func (g *MMGame) updateMonsterDeaths() {
	kept := g.monsterCorpses[:0]
	for _, corpse := range g.monsterCorpses {
		if _, opacity := g.corpseFrameAndOpacity(&corpse); opacity > 0 {
			kept = append(kept, corpse)
		}
	}
	clear(g.monsterCorpses[len(kept):])
	g.monsterCorpses = kept
}

func (g *MMGame) monsterLootLanding(m *monster.Monster3D) (float64, float64) {
	if m.IsFish() {
		return g.fishLootLanding(m)
	}
	if m.Arbor.Phase != "" && g.world != nil && g.world.CanMoveTo(m.Arbor.GroundX, m.Arbor.GroundY) {
		return m.Arbor.GroundX, m.Arbor.GroundY
	}
	w := g.GetCurrentWorld()
	if w == nil {
		return m.X, m.Y
	}
	ts := g.config.GetTileSize()
	tx, ty := TileIndex(m.X, ts), TileIndex(m.Y, ts)
	// Cardinal neighbors avoid throwing loot diagonally through wall corners.
	offsets := [4][2]int{{1, 0}, {0, 1}, {-1, 0}, {0, -1}}
	start := rand.Intn(len(offsets))
	for i := range offsets {
		off := offsets[(start+i)%len(offsets)]
		nx, ny := tx+off[0], ty+off[1]
		if nx < 0 || ny < 0 || nx >= w.Width || ny >= w.Height || !w.CanMoveTo((float64(nx)+0.5)*ts, (float64(ny)+0.5)*ts) {
			continue
		}
		x, y := TileCenterFromTile(nx, ny, ts)
		// Use the party's collision rule as well, so closed doors and authored
		// solid props cannot receive a bag. Terrain above ignores active Fly.
		if g.collisionSystem != nil && g.collisionSystem.GetEntityByID("player") != nil && !g.collisionSystem.CanMoveTo("player", x, y) {
			continue
		}
		return x, y
	}
	return m.X, m.Y
}

// A death sheet controls the hop, not whether loot may land inside a blocker.
// Keep existing valid destinations (including water, Fly-accessible pits and
// walkable ground on the map border, all within a hand's reach). Otherwise
// search cardinally out of fly-over scenery, landing by that same reach rule
// but never crossing walls, the map border or closed solid entities. This
// also handles clusters wider than one tile.
func (g *MMGame) reachableMonsterLootLanding(x, y float64) (float64, float64) {
	w := g.GetCurrentWorld()
	if w == nil {
		return x, y
	}
	ts := g.config.GetTileSize()
	terrain := rewardReachTerrain{World3D: w, passage: true}
	var entities []*collision.Entity
	if g.collisionSystem != nil {
		entities = g.collisionSystem.GetAllEntities()
	}
	blockedByEntity := func(x, y float64) bool {
		box := collision.NewBoundingBox(x, y, partyCollisionBoxSize, partyCollisionBoxSize)
		for _, e := range entities {
			if e.Solid && e.CollisionType != collision.CollisionTypePlayer && box.Intersects(e.BoundingBox) {
				return true
			}
		}
		return false
	}
	start := [2]int{TileIndex(x, ts), TileIndex(y, ts)}
	if !terrain.IsTileBlocking(start[0], start[1]) && !blockedByEntity(x, y) {
		return x, y
	}
	queue := [][2]int{start}
	seen := map[[2]int]bool{start: true}
	for head := 0; head < len(queue); head++ {
		for _, offset := range [4][2]int{{1, 0}, {0, 1}, {-1, 0}, {0, -1}} {
			cell := [2]int{queue[head][0] + offset[0], queue[head][1] + offset[1]}
			if seen[cell] {
				continue
			}
			seen[cell] = true
			wx, wy := TileCenterFromTile(cell[0], cell[1], ts)
			if blockedByEntity(wx, wy) {
				continue
			}
			if !terrain.IsTileBlocking(cell[0], cell[1]) {
				return wx, wy
			}
			if w.IsTileBlockingForTerrainPassage(cell[0], cell[1]) {
				continue
			}
			if tm := world.GlobalTileManager; tm != nil && tm.CanFlyOver(w.Tiles[cell[1]][cell[0]]) {
				queue = append(queue, cell)
			}
		}
	}
	return x, y
}

// Both ordinary rewards and champion trophies use this path. The persistent
// container is placed at its destination immediately, even during the hop.
func (g *MMGame) addMonsterLootDrop(m *monster.Monster3D, drops []items.Item, gold int) {
	if m == nil || (len(drops) == 0 && gold <= 0) {
		return
	}
	x, y := m.X, m.Y
	if m.IsFish() {
		x, y = g.monsterLootLanding(m)
	}
	hop := lootHop{}
	if animation, _ := g.monsterDeathAnimation(m); animation != "" {
		x, y = g.monsterLootLanding(m)
		sx, sy := m.X, m.Y
		if g.combat != nil {
			sx, sy = g.combat.monsterVisualPos(m)
		}
		settings := g.config.Graphics.Monster.Death
		hop = lootHop{fromX: sx, fromY: sy, started: g.frameCount,
			duration: int64(g.framesForSeconds(settings.LootHopSeconds)), heightTiles: settings.LootHopHeightTiles}
		if m.Airborne() {
			hop.started += int64(g.framesForSeconds(settings.FallSeconds))
		}
	}
	x, y = g.reachableMonsterLootLanding(x, y)
	before := len(g.groundContainers)
	g.addLootBagDrop(x, y, drops, gold)
	if len(g.groundContainers) > before {
		g.groundContainers[before].hop = hop
	}
}

func (g *MMGame) lootHopHeight(c *GroundContainer) float64 {
	t := c.hop.progress(g.frameCount)
	return 4 * t * (1 - t) * c.hop.heightTiles
}
