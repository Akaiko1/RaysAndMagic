package game

import (
	"cmp"
	"image"
	"math"
	"slices"

	"ugataima/internal/character"
	"ugataima/internal/config"
	"ugataima/internal/graphics"
	"ugataima/internal/quests"

	"github.com/hajimehoshi/ebiten/v2"
)

// ModelSample is an object of the catalog whose shape has no flat form, as its
// picture shows it: the model with everything in its place, lit. Zero is any
// other object.
type ModelSample struct {
	model            character.NPCPropModel
	sizeClass, panel string
	sprite           string // what its screens show
	figure           standFigure
	stands           bool  // figure belongs over it
	filled           uint8 // the elements its rows bring to its bowls, a bit each
}

// SampleModel reads the picture of an object from its definition and from how far
// its placement is turned (world.NPCSpawn.Turn); defs are the quests its rows
// belong to.
func SampleModel(npc *character.NPCData, turn float64, defs map[string]*quests.QuestDefinition) (s ModelSample) {
	if npc == nil || npc.PropModel == nil || !npc.PropModel.AlwaysSolid() {
		return s
	}
	s = ModelSample{model: *npc.SitePropModel(), sizeClass: npc.SizeClass, panel: npc.QuestPanel}
	s.model.YawDegrees += turn
	if s.model.Screens() {
		s.sprite = npc.Sprite
	}
	s.figure, _, s.stands = figureOver(npc.Dialogue, npc.QuestPanel, defs)
	if npc.QuestPanel == character.QuestPanelReceiver && npc.Dialogue != nil {
		for _, c := range npc.Dialogue.Choices {
			if element, ok := choiceElement(c); ok {
				s.filled |= 1 << element
			}
		}
	}
	return s
}

// pictureFiner is how much larger a picture is drawn before it is scaled down.
const pictureFiner = 4

// newPictureRenderer is a scene of its own for the still picture of one thing.
func newPictureRenderer(size int, sprites *graphics.SpriteManager) *Renderer {
	g := &MMGame{config: config.GlobalConfig, sprites: sprites, worldFrame: image.Pt(size*pictureFiner, size*pictureFiner)}
	r := &Renderer{game: g, whiteImg: ebiten.NewImage(1, 1)}
	r.whiteImg.Fill(image.White)
	return r
}

// posePicture places the party so many tiles south of that point, facing it.
func (r *Renderer) posePicture(x, y, steps float64) {
	g := r.game
	ts := g.config.GetTileSize()
	g.camera = &FirstPersonCamera{X: x * ts, Y: (y + steps) * ts, Angle: -math.Pi / 2, FOV: 2 * math.Atan(pictureView), ViewDist: 2 * steps * ts}
	g.renderHelper = NewRenderingHelper(g)
}

// cropPicture is what view shows inside shown, in a square of this many pixels,
// foot on the lower edge.
func cropPicture(view *ebiten.Image, size int, shown hoverHaloFlat) *ebiten.Image {
	img := ebiten.NewImage(size, size)
	k := float64(size) / max(shown.right-shown.left, shown.bottom-shown.top)
	var op ebiten.DrawImageOptions
	op.Filter = ebiten.FilterLinear
	op.GeoM.Translate(-(shown.left+shown.right)/2, -shown.bottom)
	op.GeoM.Scale(k, k)
	op.GeoM.Translate(float64(size)/2, float64(size))
	img.DrawImage(view, &op)
	return img
}

// pictureView is how far the view of a picture opens to every side, in tiles for
// each tile ahead.
const pictureView = .5

// pictureDistance is how far, in tiles, all of a thing is in view that comes near
// towards the party, reaches side about its middle and stands top high.
func pictureDistance(near, side, top float64) float64 {
	return max(near+max(eyeHeightTiles, top-eyeHeightTiles)/pictureView, side*math.Hypot(1, 1/pictureView))
}

// pictureSteps is how far south of the object the party stands for its picture,
// in tiles: as near as it can with all of the model and of its figures in view.
func pictureSteps(npc *character.NPC, pose propPose) float64 {
	_, top := facesExtent(pose.model.base) // a ship hangs above its size class
	reach := pose.model.reach * pose.scale
	steps := max(1.5, pictureDistance(reach, reach, max(top, pose.model.height)*pose.scale))
	eachFloatingShape(npc, pose, func(s floatingShape) {
		out, sheds := math.Hypot(s.at.x, s.at.y), elementQuad*s.size
		near := out
		if s.place == discOverStand {
			near += (1 + discGlow) * s.size // it lies level; the others face the party
		}
		steps = max(steps, pictureDistance(near, out+sheds, s.at.z+sheds))
	})
	return steps
}

// Picture draws the object once with the game's own pass, on nothing: as the
// party sees it from the south, in full light. It fills a square of this many
// pixels, foot on the lower edge. The caller frees it.
func (s ModelSample) Picture(size int, sprites *graphics.SpriteManager) *ebiten.Image {
	r := newPictureRenderer(size, sprites)
	g := r.game
	ts := g.config.GetTileSize()
	npc := &character.NPC{PropModel: &s.model, Sprite: s.sprite, SizeClass: s.sizeClass, QuestPanel: s.panel, RenderCategory: "scenery"} // a gate too: no doorway here
	pose := g.poseWith(npc, s.figure, s.stands, s.filled, newGemModel)
	r.posePicture(0, 0, pictureSteps(npc, pose))
	r.placeFloatingShapes(npc, pose)
	m := &r.worldMesh
	ox, oz, _ := g.renderHelper.cameraSpaceXY(0, 0)
	r.queueModel(modelOwner{npc: npc}, pose, r.placedModel(0, 0, ox, oz, ts).modelPlacement, 1, false)
	m.projectProps(g, 0, 1)
	m.paintFaces(&m.projectedProps[0])
	r.prepareWorldMaterial()
	m.sortFaces()

	view := ebiten.NewImage(g.worldFrame.X, g.worldFrame.Y)
	shown := m.projectedProps[0].bounds
	slices.SortStableFunc(r.floatingShapes, func(a, b floatingShape) int { return cmp.Compare(b.paint, a.paint) })
	for _, f := range r.floatingShapes {
		r.drawWorldFacesBefore(view, spritePaintKey{paint: f.paint, depth: f.depth}, paintsLast)
		r.drawFloatingShape(view, f, false)
		left, top, right, bottom := g.floatingBounds(&f, true)
		shown.left, shown.top, shown.right, shown.bottom = min(shown.left, left), min(shown.top, top), max(shown.right, right), max(shown.bottom, bottom)
	}
	r.drawWorldFacesBefore(view, spritePaintKey{paint: math.Inf(-1)}, paintsLast)

	return r.finishPicture(view, size, shown)
}

// EdgeSample is an obstacle with what grows at its foot (tiles.yaml
// terrain_edge), as its picture shows it.
type EdgeSample struct {
	Edge, Sprite string
	Tiles        float64 // how wide the obstacle is drawn
}

// Picture draws a row of the obstacles from the open ground before them: the
// feet, where the edge grows. It fills a square of this many pixels; the caller
// frees it.
func (s EdgeSample) Picture(size int, sprites *graphics.SpriteManager) *ebiten.Image {
	const steps = 2.2 // tiles from the party to the row
	r := newPictureRenderer(size, sprites)
	g, m := r.game, &r.worldMesh
	ts := g.config.GetTileSize()
	r.posePicture(0, 0, steps)
	view := ebiten.NewImage(g.worldFrame.X, g.worldFrame.Y)
	focal, floor := g.viewFocal(), g.renderHelper.calculateFloorScreenYF(steps*ts)
	art := sprites.GetSprite(s.Sprite)
	for i := range 3 {
		x := float64(i-1) * ts
		ox, oz, _ := g.renderHelper.cameraSpaceXY(x, 0)
		w, h := float64(art.Bounds().Dx()), float64(art.Bounds().Dy())
		k := s.Tiles * focal / steps / w
		var op ebiten.DrawImageOptions
		op.Filter = ebiten.FilterLinear
		op.GeoM.Translate(-w/2, -h)
		op.GeoM.Scale(k, k)
		op.GeoM.Translate(float64(g.worldFrame.X)/2+float64(i-1)*focal/steps, floor)
		view.DrawImage(art, &op)
		if s.Edge == "" {
			continue
		}
		b := r.placedModel(x, 0, ox, oz, ts)
		b.fill = edgeFill
		model := m.edgeModel(edgeVariant{s.Edge, i, slices.Index(auraCardinalDirections[:], [2]int{0, 1})})
		b.projectEdge(model.base, 1, 1)
		b.projectEdge(model.detail, 1, 1)
	}
	r.prepareWorldMaterial()
	m.sortFaces()
	r.drawWorldFacesBefore(view, spritePaintKey{paint: math.Inf(-1)}, paintsLast)

	w := float64(g.worldFrame.X)
	return r.finishPicture(view, size, hoverHaloFlat{left: .1 * w, top: .08 * w, right: .9 * w, bottom: .88 * w})
}

// finishPicture is what view shows inside shown (cropPicture); the scene of the
// picture is let go.
func (r *Renderer) finishPicture(view *ebiten.Image, size int, shown hoverHaloFlat) *ebiten.Image {
	img := cropPicture(view, size, shown)
	r.releaseEquipmentLayers()
	for _, used := range []*ebiten.Image{view, r.worldMesh.walls, r.worldMesh.monitors.sheet, r.fireNoise, r.whiteImg} {
		if used != nil {
			used.Deallocate()
		}
	}
	return img
}
