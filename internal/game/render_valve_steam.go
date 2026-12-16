package game

import (
	"ugataima/internal/character"
	"ugataima/internal/config"

	"github.com/hajimehoshi/ebiten/v2"
)

type valveEffect uint8

const (
	valveNone valveEffect = iota
	valveCondensation
	valveSteam
)

// Both draw passes read the same saved state, including on map re-entry.
func valveEffectFor(n *character.NPC) valveEffect {
	if n == nil || !n.SteamWhenVisited {
		return valveNone
	}
	if n.Visited {
		return valveSteam
	}
	return valveCondensation
}

const (
	valveSteamRiseFraction = 1.1
	valveSteamBaseAlpha    = 0.6
)

var valveSteamColor = [3]int{240, 249, 255}

// drawValveCondensation: moisture clings to a valve wheel until its first
// turn; a closed valve shows steam on its tile instead. It blurs the hover
// silhouette (the mask is shared) at graphics.npc.valve_condensation's width.
func (r *Renderer) drawValveCondensation(screen *ebiten.Image, n *character.NPC, x, bottom, size float64, flat *hoverHaloFlat, cols hoverHaloColumns, drawMask func(*ebiten.Image)) {
	if valveEffectFor(n) != valveCondensation || size <= 0 {
		return
	}
	vc := r.game.config.Graphics.NPC.ValveCondensation
	r.hoverHalo.condensation = [4]float32{float32(x), float32(bottom), float32(size), r.fieldClock()}
	r.drawHoverHalo(screen, config.HoverHaloConfig{WidthPx: vc.WidthPx, Strength: vc.Strength}, n, flat, cols, drawMask)
	r.hoverHalo.condensation = [4]float32{}
}

func (r *Renderer) collectClosedValveAuroras() {
	if r.game.world == nil {
		return
	}
	ts := float64(r.game.config.GetTileSize())
	for _, n := range r.game.world.NPCs {
		if valveEffectFor(n) != valveSteam {
			continue
		}
		tx, ty := TileIndex(n.X, ts), TileIndex(n.Y, ts)
		for _, edge := range tileEdges(tx, ty) {
			x0, y0, x1, y1 := edge.points(ts)
			r.collectAuraSegment(x0, y0, x1, y1, ts, valveSteamRiseFraction, 0,
				valveSteamBaseAlpha, r.game.camera.ViewDist, valveSteamColor).setGroundStyle(config.GroundSteam)
		}
	}
}
