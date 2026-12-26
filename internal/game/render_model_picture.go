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

// SampleModel reads the picture of an object from its definition; defs are the
// quests its rows belong to.
func SampleModel(npc *character.NPCData, defs map[string]*quests.QuestDefinition) (s ModelSample) {
	if npc == nil || npc.PropModel == nil || !npc.PropModel.AlwaysSolid() {
		return s
	}
	s = ModelSample{model: *npc.PropModel, sizeClass: npc.SizeClass, panel: npc.QuestPanel}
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

// pictureView is how far the view of a picture opens to every side, in tiles for
// each tile ahead.
const pictureView = .5

// pictureSteps is how far south of the object the party stands for its picture,
// in tiles: as near as it can with all of the model and of its figures in view.
func pictureSteps(npc *character.NPC, pose propPose) float64 {
	// All of a thing is in view that comes near towards the party, reaches side
	// about its middle and stands top high.
	see := func(near, side, top float64) float64 {
		return max(near+max(eyeHeightTiles, top-eyeHeightTiles)/pictureView, side*math.Hypot(1, 1/pictureView))
	}
	reach, top := pose.model.reach*pose.scale, pose.model.height
	for _, f := range pose.model.base { // a ship hangs above its size class
		for _, p := range f.points {
			top = max(top, p.z)
		}
	}
	steps := max(1.5, see(reach, reach, top*pose.scale))
	eachFloatingShape(npc, pose, func(s floatingShape) {
		out, sheds := math.Hypot(s.at.x, s.at.y), elementQuad*s.size
		near := out
		if s.place == discOverStand {
			near += (1 + discGlow) * s.size // it lies level; the others face the party
		}
		steps = max(steps, see(near, out+sheds, s.at.z+sheds))
	})
	return steps
}

// Picture draws the object once with the game's own pass, on nothing: as the
// party sees it from the south, in full light. It fills a square of this many
// pixels, foot on the lower edge. The caller frees it.
func (s ModelSample) Picture(size int, sprites *graphics.SpriteManager) *ebiten.Image {
	const finer = 4 // it is drawn so much larger, then scaled down
	cfg := config.GlobalConfig
	ts := cfg.GetTileSize()
	g := &MMGame{config: cfg, sprites: sprites, worldFrame: image.Pt(size*finer, size*finer)}
	npc := &character.NPC{PropModel: &s.model, Sprite: s.sprite, SizeClass: s.sizeClass, QuestPanel: s.panel, RenderCategory: "scenery"} // a gate too: no doorway here
	pose := g.poseWith(npc, s.figure, s.stands, s.filled, newGemModel)
	steps := pictureSteps(npc, pose)
	g.camera = &FirstPersonCamera{Y: steps * ts, Angle: -math.Pi / 2, FOV: 2 * math.Atan(pictureView), ViewDist: 2 * steps * ts}
	g.renderHelper = NewRenderingHelper(g)
	r := &Renderer{game: g, whiteImg: ebiten.NewImage(1, 1)}
	r.whiteImg.Fill(image.White)
	r.placeFloatingShapes(npc, pose)
	m := &r.worldMesh
	ox, oz, _ := g.renderHelper.cameraSpaceXY(0, 0)
	r.queueModel(modelOwner{npc: npc}, pose, r.placedModel(0, 0, ox, oz, ts).modelPlacement, 1, false)
	m.projectProps(g, 0, 1)
	m.faces = m.projectedProps[0].faces
	r.prepareWorldMaterial()
	m.sortFaces()

	view := ebiten.NewImage(size*finer, size*finer)
	shown := m.projectedProps[0].bounds
	slices.SortStableFunc(r.floatingShapes, func(a, b floatingShape) int { return cmp.Compare(b.paint, a.paint) })
	for _, f := range r.floatingShapes {
		r.drawWorldFacesBefore(view, spritePaintKey{paint: f.paint, depth: f.depth})
		r.drawFloatingShape(view, f, false)
		left, top, right, bottom := g.floatingBounds(&f, true)
		shown.left, shown.top, shown.right, shown.bottom = min(shown.left, left), min(shown.top, top), max(shown.right, right), max(shown.bottom, bottom)
	}
	r.drawWorldFacesBefore(view, spritePaintKey{paint: math.Inf(-1)})

	img := ebiten.NewImage(size, size)
	k := float64(size) / max(shown.right-shown.left, shown.bottom-shown.top)
	var op ebiten.DrawImageOptions
	op.Filter = ebiten.FilterLinear
	op.GeoM.Translate(-(shown.left+shown.right)/2, -shown.bottom)
	op.GeoM.Scale(k, k)
	op.GeoM.Translate(float64(size)/2, float64(size))
	img.DrawImage(view, &op)

	r.releaseEquipmentLayers()
	for _, used := range []*ebiten.Image{view, m.walls, m.monitors.sheet, r.fireNoise, r.whiteImg} {
		if used != nil {
			used.Deallocate()
		}
	}
	return img
}
