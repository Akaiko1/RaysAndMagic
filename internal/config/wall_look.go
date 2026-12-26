package config

import (
	"fmt"

	"ugataima/internal/spritecatalog"
)

// WallLook is what stands on the second tile of a wall, below a ceiling's
// height (CeilingHeight).
type WallLook int

const (
	// WallOtherHeight is any other height: the picture stretches over it.
	WallOtherHeight WallLook = iota
	// WallOneTile ends one tile up; a ceiling mirrors it (MirrorsUp).
	WallOneTile
	// WallMirrored repeats its one-tile picture upside down.
	WallMirrored
	// WallTallPicture draws one picture over both tiles.
	WallTallPicture
	// WallTwoPictures draws WallUpperSprite over Sprite, one to a tile.
	WallTwoPictures
)

// WallHeight is the authored height of a wall in tiles.
func (d *TileData) WallHeight() float64 {
	switch {
	case d.WallUpperSprite != "":
		return CeilingHeight
	case d.WallHeightMultiplier > 0:
		return d.WallHeightMultiplier
	case d.HeightMultiplier > 0:
		return d.HeightMultiplier
	}
	return 1
}

// WallLook is the authored look of a wall.
func (d *TileData) WallLook() WallLook {
	switch {
	case d.WallUpperSprite != "":
		return WallTwoPictures
	case d.WallUpperMirrorY:
		return WallMirrored
	case d.WallHeight() == 1:
		return WallOneTile
	case d.WallHeight() == CeilingHeight:
		return WallTallPicture
	}
	return WallOtherHeight
}

// SetWallOneTile and the setters after it author a look. A wall that has it
// already keeps its fields.
func (d *TileData) SetWallOneTile() {
	if d.WallLook() != WallOneTile {
		d.WallHeightMultiplier, d.WallUpperMirrorY, d.WallUpperSprite = 0, false, ""
		if d.WallHeight() != 1 {
			d.WallHeightMultiplier = 1 // over height_multiplier
		}
	}
}

func (d *TileData) SetWallMirrored() {
	if d.WallLook() != WallMirrored {
		d.WallHeightMultiplier, d.WallUpperMirrorY, d.WallUpperSprite = CeilingHeight, true, ""
	}
}

// SetWallTall stretches the wall's one picture or plain colour over both tiles.
func (d *TileData) SetWallTall() {
	if d.WallLook() != WallTallPicture {
		d.WallHeightMultiplier, d.WallUpperMirrorY, d.WallUpperSprite = CeilingHeight, false, ""
	}
}

func (d *TileData) SetWallUpper(sprite string) {
	d.WallHeightMultiplier, d.WallUpperMirrorY, d.WallUpperSprite = 0, false, sprite
}

// WallPicture names what a wall draws over all its height: its own picture, or
// both of a wall that has two.
func (d *TileData) WallPicture() string {
	if d.WallUpperSprite == "" {
		return d.Sprite
	}
	return spritecatalog.Stacked(d.WallUpperSprite, d.Sprite)
}

// ValidateWall checks that the fields of a second wall tile go together.
func (d *TileData) ValidateWall() error {
	wall := d.RenderType == TileRenderWall && d.Sprite != ""
	switch {
	case d.WallUpperMirrorY && (!wall || d.WallHeightMultiplier != CeilingHeight):
		return fmt.Errorf("wall_upper_mirror_y needs a sprite wall with wall_height_multiplier: 2")
	case d.WallUpperSprite != "" && (!wall || d.WallUpperMirrorY || d.WallHeightMultiplier != 0):
		return fmt.Errorf("wall_upper_sprite needs a sprite wall without wall_upper_mirror_y or wall_height_multiplier")
	case d.WallUpperSprite != "" && !spritecatalog.IsName(d.WallUpperSprite):
		return fmt.Errorf("wall_upper_sprite %q is not the name of a picture", d.WallUpperSprite)
	}
	return nil
}

// MirrorsUp reports a wall whose second tile is its first one upside down: one
// authored so, or a one-tile picture that has to reach a ceiling.
func (d *TileData) MirrorsUp(ceiling bool) bool {
	return d.WallUpperMirrorY || (ceiling && d.RenderType == TileRenderWall &&
		d.Solid && !d.Transparent && d.Sprite != "" && d.WallHeight() == 1)
}
