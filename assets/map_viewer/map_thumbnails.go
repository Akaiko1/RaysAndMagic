package main

import (
	"maps"
	"math"
	"strings"

	"ugataima/internal/character"
	"ugataima/internal/config"
	"ugataima/internal/game"
	"ugataima/internal/graphics"
	"ugataima/internal/world"

	"github.com/hajimehoshi/ebiten/v2"
)

const mapThumbnailSize = 128

// Retain compact, owned first frames for the editor session. The finite content
// catalog bounds the key set; each image uses at most 64 KiB instead of keeping
// a full source sheet alive. Map and palette share these images across scrolling
// and map changes. Never retain a full animation sheet here.
func (v *viewer) tileSpriteThumbnail(sprite string) *ebiten.Image {
	sprite = strings.TrimSuffix(sprite, ".png")
	if sprite == "" {
		return nil
	}
	if img, ok := v.mapThumbnails[sprite]; ok {
		return img
	}
	source, ready := v.iconImages.Get(sprite)
	if !ready {
		return nil
	}
	return v.retainThumbnail(sprite, firstFrame(source))
}

func (v *viewer) retainThumbnail(sprite string, source *ebiten.Image) *ebiten.Image {
	if v.mapThumbnails == nil {
		v.mapThumbnails = make(map[string]*ebiten.Image)
	}
	var thumbnail *ebiten.Image
	if source != nil {
		b := source.Bounds()
		scale := math.Min(1, float64(mapThumbnailSize)/float64(max(b.Dx(), b.Dy())))
		w, h := max(1, int(math.Round(float64(b.Dx())*scale))), max(1, int(math.Round(float64(b.Dy())*scale)))
		thumbnail = ebiten.NewImage(w, h)
		graphics.DrawImageScaled(thumbnail, source, 0, 0, float64(w), float64(h), nil)
	}
	// A settled missing image is cached too, so scrolling cannot requeue it.
	v.mapThumbnails[sprite] = thumbnail
	return thumbnail
}

// Only map cells use the atlas portrait. The brush, inspector and Shift
// preview show the creature's actual artwork.
func (v *viewer) monsterMarker(key string) *ebiten.Image {
	return v.tileSpriteThumbnail(game.MonsterMiniature(key))
}

// Keep only a compact first cell per creature. Loading every full movement
// sheet on every draw would churn the shared cache as the palette scrolls.
func (v *viewer) paletteMonster(key string, hover bool) *ebiten.Image {
	source, animated := v.monsterArt(key)
	if !animated {
		return v.tileSpriteThumbnail(source)
	}
	still := v.mapThumbnails[source]
	if !hover && still != nil {
		return still
	}
	if still == nil {
		first := v.iconImages.Frame(source, 0)
		if first == nil {
			return nil
		}
		still = v.retainThumbnail(source, first)
	}
	if hover {
		if img := v.movingFrame(source); img != nil {
			return img
		}
	}
	return still
}

func (v *viewer) movingFrame(sheet string) *ebiten.Image {
	period := config.SecondsToFrames(v.cfg.Graphics.Monster.WalkFrameSeconds, ebiten.TPS())
	return v.iconImages.Frame(sheet, ebiten.Tick()/int64(max(1, period)))
}

// legendThumbnail is the picture of a palette row, nil for one shown as a
// colour.
func (v *viewer) legendThumbnail(e legendEntry) *ebiten.Image {
	return v.paletteThumbnail(e, false)
}

func (v *viewer) paletteThumbnail(e legendEntry, hover bool) *ebiten.Image {
	switch e.Kind {
	case brushTile, brushGeneral, brushSpecialTile:
		tile := v.tileDataByKey[e.TileKey]
		if img := v.abyssPicture(tile); img != nil || tile == nil {
			return img
		}
		return v.tilePicture(tile)
	case brushMonster:
		return v.paletteMonster(e.MonsterKey, hover)
	case brushNPC:
		return v.npcPicture(world.LoadedNPC(e.NPCKey))
	}
	return nil
}

// drawnPictureSize is the side of a picture the editor draws itself: a hole or
// a 3D model.
const drawnPictureSize = 256

// maxModelPictures is how many pictures of models are kept before those no longer
// on screen go: every edit of a model leaves one behind.
const maxModelPictures = 64

// npcPicture is how an object looks: its 3D model if that shape has no flat form,
// else its sprite.
func (v *viewer) npcPicture(n *character.NPCData) *ebiten.Image {
	return v.npcPictureAt(n, nil, world.NPCSpawn{})
}

// npcPictureAt is npcPicture of one placement among a map's.
func (v *viewer) npcPictureAt(n *character.NPCData, spawns []world.NPCSpawn, at world.NPCSpawn) *ebiten.Image {
	if n == nil {
		return nil
	}
	if img := v.modelPicture(n, at.Turn); img != nil {
		return img
	}
	return v.tileSpriteThumbnail(npcSpriteAt(n, spawns, at))
}

// npcSpriteAt names the flat picture of one placement among a map's.
func npcSpriteAt(n *character.NPCData, spawns []world.NPCSpawn, at world.NPCSpawn) string {
	if n.Site == nil || len(n.Site.Variants) == 0 {
		return n.Sprite
	}
	var cells [][2]int
	for _, s := range spawns {
		if s.NPCKey == at.NPCKey {
			cells = append(cells, [2]int{s.X, s.Y})
		}
	}
	return n.Site.Picture(n.Sprite, n.Site.PictureIndex(cells, at.X, at.Y))
}

// modelPicture is an object whose shape has no flat form (AlwaysSolid) as it
// stands turned by so many degrees, nil for any other. It follows every edit of
// the model and of the object's quest rows.
func (v *viewer) modelPicture(n *character.NPCData, turn float64) *ebiten.Image {
	model := game.SampleModel(n, turn, v.overlay.questDefs)
	if model == (game.ModelSample{}) {
		return nil
	}
	now := ebiten.Tick()
	img := v.modelPictures[model]
	if img == nil {
		if len(v.modelPictures) >= maxModelPictures {
			freePictures(v.modelPictures, func(m game.ModelSample) bool {
				shown := now-v.modelAsked[m] <= int64(ebiten.TPS()) // within a second
				if !shown {
					delete(v.modelAsked, m)
				}
				return shown
			})
		}
		if v.modelPictures == nil {
			v.modelPictures, v.modelAsked = make(map[game.ModelSample]*ebiten.Image), make(map[game.ModelSample]int64)
		}
		img = model.Picture(drawnPictureSize, v.gameSprites)
		v.modelPictures[model] = img
	}
	v.modelAsked[model] = now
	return img
}

// freePictures frees the pictures of a cache but those keep holds back; nil
// holds back none.
func freePictures[K comparable](pictures map[K]*ebiten.Image, keep func(K) bool) {
	maps.DeleteFunc(pictures, func(key K, img *ebiten.Image) bool {
		if keep != nil && keep(key) {
			return false
		}
		if img != nil {
			img.Deallocate()
		}
		return true
	})
}

// abyssPicture is the hole a tile opens on this map, nil for solid ground.
func (v *viewer) abyssPicture(tile *config.TileData) *ebiten.Image {
	hole := game.SampleAbyss(tile, v.currentBiome())
	if hole.Look == nil {
		return nil
	}
	img := v.abyssPictures[hole]
	if img == nil {
		if v.abyssPictures == nil {
			v.abyssPictures = make(map[game.AbyssSample]*ebiten.Image)
		}
		img = ebiten.NewImage(drawnPictureSize, drawnPictureSize)
		v.abysses.DrawPicture(img, hole)
		v.abyssPictures[hole] = img
	}
	return img
}

func (v *viewer) closeEditorArt() {
	v.abysses.Close()
	v.waterSamples.Close()
	freePictures(v.abyssPictures, nil)
	freePictures(v.modelPictures, nil)
	freePictures(v.beamPictures, nil)
	freePictures(v.mapThumbnails, nil)
	v.iconImages.Close()
}
