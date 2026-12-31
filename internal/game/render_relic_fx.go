package game

import (
	"math"

	"ugataima/internal/monster"

	"github.com/hajimehoshi/ebiten/v2"
)

// stormView is what the renderer knows of the last storm mark: the frames it
// was laid and struck on (0 = not yet) and the foe the lightning found.
type stormView struct {
	tile         [2]int
	laid, struck int64
	span         float64 // seconds from the mark to the strike
	victim       *monster.Monster3D
	x, y         float64 // the foot of the lightning
}

const (
	stormStrikeSeconds = .9
	stormDialSeconds   = .69 // the mark fades sooner
	stormDialReach     = .75 // tiles from the middle of the mark
)

// The room of the gathering charge and of the lightning itself, in tile
// heights around the foot: left, top, right, bottom. storm_strike.kage fades
// towards its edges.
var (
	stormCharge = [4]float64{-.77, -1.05, .77, .143}
	stormBolt   = [4]float64{-1.1, -3.4, 1.1, .3}
)

func (g *MMGame) strikeStorm(tile [2]int, m *monster.Monster3D) {
	x, y := TileCenterFromTile(tile[0], tile[1], g.config.GetTileSize())
	if m != nil {
		x, y = g.combat.monsterVisualPos(m)
	}
	g.stormView = &stormView{tile: tile, struck: g.frameCount, span: 1, victim: m, x: x, y: y}
}

// stormAge is the mark on show and its seconds from the strike, negative before it.
func (g *MMGame) stormAge() (v stormView, age float64, ok bool) {
	if g.stormView != nil {
		v = *g.stormView
	}
	if mark := g.relicGear.Storm; mark.Delay.Active() {
		if v.tile != mark.Tile || v.struck != 0 { // a loaded mark was laid long ago
			v = stormView{tile: mark.Tile, laid: g.frameCount - int64(g.framesForSeconds(stormStrikeSeconds))}
		}
		v.span = max(1, float64(mark.Seconds))
		v.x, v.y = TileCenterFromTile(v.tile[0], v.tile[1], g.config.GetTileSize())
		return v, g.strikeAge(mark.Delay, v.span, .1), true
	}
	age = float64(g.frameCount-v.struck) / float64(g.tickRate())
	return v, age, v.struck != 0 && age < stormStrikeSeconds
}

// drawStormDial lays the mark on the floor of its tile.
func (r *Renderer) drawStormDial(dst *ebiten.Image, view floorViewport, vertices []ebiten.Vertex, indices []uint16) {
	g := r.game
	v, age, ok := g.stormAge()
	if !ok || age >= stormDialSeconds {
		return
	}
	limit := r.groundReach()
	cx, cy := float64(v.tile[0])+.5, float64(v.tile[1])+.5
	span, ok := r.groundAreaSpan([4]float64{cx - stormDialReach, cy - stormDialReach, cx + stormDialReach, cy + stormDialReach}, g.config.GetTileSize(), limit)
	if !ok || !view.clip(span, limit, vertices) {
		return
	}
	for i := range vertices {
		vertices[i].ColorA = 1
	}
	un := r.fieldUniforms(limit)
	un["Mark"] = []float32{float32(cx), float32(cy), float32(age), float32(g.frameCount-v.laid) / float32(g.tickRate())}
	un["Span"], un["Fade"] = float32(v.span), float32(stormDialSeconds)
	worldDrawFloorShader(dst, vertices, indices, shaderProgram("storm_dial.kage"), &ebiten.DrawTrianglesShaderOptions{Uniforms: un})
}

func (r *Renderer) collectStorm(sprites []UnifiedSpriteRenderData) []UnifiedSpriteRenderData {
	g := r.game
	v, _, ok := g.stormAge()
	if !ok {
		return sprites
	}
	sx, depth, ok := g.renderHelper.projectToScreenXF(v.x, v.y)
	if !ok || depth < auraMinDepth {
		return sprites
	}
	return append(sprites, UnifiedSpriteRenderData{spriteType: SpriteTypeStorm, screenXF: sx, depthPerp: depth, monster: r.flashOn(v.victim, v.x, v.y)})
}

// drawStorm raises the charge over the dial, then the lightning itself.
func (r *Renderer) drawStorm(dst *ebiten.Image, s UnifiedSpriteRenderData) {
	g := r.game
	v, age, _ := g.stormAge()
	foot := g.renderHelper.calculateFloorScreenYF(s.depthPerp)
	unit := (foot - g.viewHorizon()) / eyeHeightTiles
	room := stormBolt
	if age < 0 {
		room = stormCharge
	}
	r.drawUprightShader(dst, "storm_strike.kage", s, foot, unit, room, 1, map[string]any{
		"Age": float32(age), "Span": float32(v.span), "Room": []float32{float32(room[0]), float32(room[1]), float32(room[2]), float32(room[3])}, "Unit": float32(unit), "Seed": float32(math.Mod(float64(v.tile[0]*17+v.tile[1]*31), 97)),
	})
}
