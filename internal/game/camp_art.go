package game

import (
	"fmt"
	"image"
	"image/color"
	"math"
	"os"
	"path/filepath"
	"strings"

	"github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/vector"
	"ugataima/internal/character"
	"ugataima/internal/config"
	"ugataima/internal/graphics"
	"ugataima/internal/spritecatalog"
	"ugataima/internal/strictyaml"
	"ugataima/internal/world"
)

// Coordinates of the fire are fractions of the full background. Seat offsets
// and figure sizes are fractions of the visible stage width, relative to it.
type campArtScene struct {
	FireX      float64   `yaml:"fire_x"`
	FireY      float64   `yaml:"fire_y"`
	FlameY     float64   `yaml:"flame_y"`
	FlameTop   float64   `yaml:"flame_top"`
	RingRadius float64   `yaml:"ring_radius"`
	RingTop    float64   `yaml:"ring_top"`
	Ambient    []float64 `yaml:"ambient"`
}
type campSeat struct {
	X    float64 `yaml:"x"`
	Y    float64 `yaml:"y"`
	Size float64 `yaml:"size"`
}
type campArtCatalog struct {
	FigureDir      string                  `yaml:"figure_dir"`
	PortraitDir    string                  `yaml:"portrait_dir"`
	FacingLeft     map[string]bool         `yaml:"facing_left"`
	FigureScales   map[string]float64      `yaml:"figure_scales"`
	FaceCenters    map[string][]float64    `yaml:"face_centers"`
	ClassPortraits map[string]string       `yaml:"class_portraits"`
	Scenes         map[string]campArtScene `yaml:"scenes"`
	Figures        map[string]string       `yaml:"figures"`
	Seats          map[int][]campSeat      `yaml:"seats"`
	Layout         campLayout              `yaml:"layout"`
	Lighting       campLighting            `yaml:"lighting"`
}

// campLayout places the scene and the seated party on screen.
type campLayout struct {
	FireBand      [2]float64        `yaml:"fire_band"`
	FlamePatch    campFlamePatch    `yaml:"flame_patch"`
	SeatGap       campSeatGap       `yaml:"seat_gap"`
	ContactShadow campContactShadow `yaml:"contact_shadow"`
	PortraitRow   campPortraitRow   `yaml:"portrait_row"`
}

// campPortraitRow is the row of framed portraits that stands in for a party
// larger than any seat layout.
type campPortraitRow struct {
	Columns int      `yaml:"columns"`
	Height  float64  `yaml:"height"`
	Gap     float64  `yaml:"gap"`
	GapMin  float64  `yaml:"gap_min_px"`
	Border  float64  `yaml:"border_px"`
	Frame   [3]uint8 `yaml:"frame"`
}

type campFlamePatch struct {
	HalfWidth float64 `yaml:"half_width"`
	Height    float64 `yaml:"height"`
	Bottom    float64 `yaml:"bottom"`
}

type campSeatGap struct {
	Gap       float64 `yaml:"gap"`
	StoneBand float64 `yaml:"stone_band"`
	Relief    float64 `yaml:"relief"`
}

type campContactShadow struct {
	Feet   float64 `yaml:"feet"`
	Height float64 `yaml:"height"`
	Width  float64 `yaml:"width"`
	Follow float64 `yaml:"follow"`
}

func (l campLayout) validate() error {
	if !(l.FireBand[0] > 0 && l.FireBand[0] < l.FireBand[1] && l.FireBand[1] < 1) {
		return fmt.Errorf("layout.fire_band: %v must rise inside (0, 1)", l.FireBand)
	}
	for _, f := range []struct {
		name     string
		value    float64
		min, max float64
	}{
		{"flame_patch.half_width", l.FlamePatch.HalfWidth, 0.01, 2}, {"flame_patch.height", l.FlamePatch.Height, 0.1, 4},
		{"flame_patch.bottom", l.FlamePatch.Bottom, 0, 1},
		{"seat_gap.gap", l.SeatGap.Gap, 0, 0.2}, {"seat_gap.stone_band", l.SeatGap.StoneBand, 0.001, 0.5},
		{"seat_gap.relief", l.SeatGap.Relief, 0, 1},
		{"contact_shadow.feet", l.ContactShadow.Feet, 0.01, 1}, {"contact_shadow.height", l.ContactShadow.Height, 0.01, 1},
		{"contact_shadow.width", l.ContactShadow.Width, 0.01, 2}, {"contact_shadow.follow", l.ContactShadow.Follow, 0, 1},
		{"portrait_row.columns", float64(l.PortraitRow.Columns), 1, 32}, {"portrait_row.height", l.PortraitRow.Height, 0.01, 0.5},
		{"portrait_row.gap", l.PortraitRow.Gap, 0, 0.5}, {"portrait_row.gap_min_px", l.PortraitRow.GapMin, 0, 32},
		{"portrait_row.border_px", l.PortraitRow.Border, 0, 16},
	} {
		if !(f.value >= f.min && f.value <= f.max) {
			return fmt.Errorf("layout.%s: %v must lie in [%v, %v]", f.name, f.value, f.min, f.max)
		}
	}
	return nil
}

var campArt *campArtCatalog

func LoadCampArt(path string, cfg *config.Config, wm *world.WorldManager) error {
	raw, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	bad := func(key, format string, args ...any) error {
		return fmt.Errorf("%s: %s: %s", path, key, fmt.Sprintf(format, args...))
	}
	var art campArtCatalog
	if err := strictyaml.Decode(raw, &art); err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	if err := art.Layout.validate(); err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	if err := art.Lighting.validate(); err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	paths, _ := spritecatalog.BuildIndex()
	unit := func(n float64) bool { return n > 0 && n <= 1 }
	for key, scene := range art.Scenes {
		at := "scenes." + key
		switch {
		case paths[key] == "":
			return bad(at, "no such background sprite")
		case !unit(scene.FireX):
			return bad(at+".fire_x", "%v must lie in (0, 1]", scene.FireX)
		case !unit(scene.FireY):
			return bad(at+".fire_y", "%v must lie in (0, 1]", scene.FireY)
		case !unit(scene.FlameY) || scene.FlameY >= scene.FireY:
			return bad(at+".flame_y", "%v must lie in (0, fire_y)", scene.FlameY)
		case !unit(scene.RingTop) || scene.RingTop >= scene.FireY:
			return bad(at+".ring_top", "%v must lie in (0, fire_y)", scene.RingTop)
		case !unit(scene.RingRadius) || scene.RingRadius >= min(scene.FireX, 1-scene.FireX):
			return bad(at+".ring_radius", "%v must fit between the fire and the picture's sides", scene.RingRadius)
		case !unit(scene.FlameTop) || scene.FlameTop >= min(scene.FlameY, scene.RingTop):
			return bad(at+".flame_top", "%v must lie above flame_y and ring_top", scene.FlameTop)
		case len(scene.Ambient) != 3:
			return bad(at+".ambient", "%v must be an RGB triple", scene.Ambient)
		}
		for _, c := range scene.Ambient {
			if !unit(c) {
				return bad(at+".ambient", "%v must lie in (0, 1]", scene.Ambient)
			}
		}
	}
	for name, biome := range wm.Biomes {
		key := biome.CampScene
		if key == "" {
			key = cfg.Camping.DefaultScene
		}
		if _, ok := art.Scenes[key]; !ok {
			return bad("scenes", "no layout for %q, the camp scene of biome %q", key, name)
		}
	}
	if _, ok := art.Scenes[cfg.Camping.DefaultScene]; !ok {
		return bad("scenes", "no layout for %q, camping.default_scene", cfg.Camping.DefaultScene)
	}
	figureDir, portraitDir := spritecatalog.Root+"/"+art.FigureDir, spritecatalog.Root+"/"+art.PortraitDir
	if info, err := os.Stat(figureDir); art.FigureDir == "" || err != nil || !info.IsDir() {
		return bad("figure_dir", "%q is not a folder under %s", art.FigureDir, spritecatalog.Root)
	}
	if info, err := os.Stat(portraitDir); art.PortraitDir == "" || err != nil || !info.IsDir() {
		return bad("portrait_dir", "%q is not a folder under %s", art.PortraitDir, spritecatalog.Root)
	}
	seated := map[string]bool{}
	for key, figure := range art.Figures {
		switch {
		case paths[key] == "":
			return bad("figures."+key, "no such portrait sprite")
		case paths[figure] == "":
			return bad("figures."+key, "no such figure sprite %q", figure)
		case filepath.ToSlash(filepath.Dir(paths[figure])) != figureDir:
			return bad("figures."+key, "%q must be a seated hero in %s", figure, figureDir)
		}
		face := art.FaceCenters[figure]
		if len(face) != 2 || !unit(face[0]) || !unit(face[1]) {
			return bad("face_centers."+figure, "%v must be a UV pair in (0, 1]", face)
		}
		seated[figure] = true
	}
	for key := range art.FacingLeft {
		if !seated[key] {
			return bad("facing_left."+key, "not a seated figure of figures")
		}
	}
	for key, scale := range art.FigureScales {
		if !seated[key] {
			return bad("figure_scales."+key, "not a seated figure of figures")
		}
		if !(scale > 0 && scale <= 1) {
			return bad("figure_scales."+key, "%v must lie in (0, 1]", scale)
		}
	}
	for class := range cfg.Characters.Classes {
		if art.Figures[art.ClassPortraits[class]] == "" {
			return bad("class_portraits."+class, "%q has no seated figure", art.ClassPortraits[class])
		}
	}
	// Named, class-fallback and promoted portraits all participate in camping.
	for key, sprite := range paths {
		if filepath.ToSlash(filepath.Dir(sprite)) == portraitDir && !strings.HasSuffix(key, "_full") && art.Figures[key] == "" {
			return bad("figures", "hero portrait %q has no seated figure", key)
		}
	}
	for count := 1; count <= len(partyCreateState{}.slots); count++ {
		seats := art.Seats[count]
		if len(seats) != count {
			return bad(fmt.Sprintf("seats.%d", count), "%d seats for %d heroes", len(seats), count)
		}
		lastY := -1.0
		for i, seat := range seats {
			at := fmt.Sprintf("seats.%d[%d]", count, i)
			switch {
			case seat.X == 0 || math.Abs(seat.X) > .5:
				return bad(at+".x", "%v must lie in [-0.5, 0.5] and not be 0: a hero sits left or right of the fire", seat.X)
			case math.Abs(seat.Y) > .5 || seat.Y < lastY:
				return bad(at+".y", "%v must lie in [-0.5, 0.5], from the furthest seat to the nearest", seat.Y)
			case !unit(seat.Size):
				return bad(at+".size", "%v must lie in (0, 1]", seat.Size)
			}
			lastY = seat.Y
		}
	}
	campArt = &art
	campForms = map[string][]byte{}
	return nil
}

type campPartyArt struct {
	scene     campArtScene
	figures   []string
	seats     []campSeat
	portraits int
	loaded    []*ebiten.Image
	normals   []*ebiten.Image // each seated figure's form (campFigureNormals)
	forms     chan [][]byte   // the forms being derived off the main thread
}

func (g *MMGame) campPartyArtwork(background string) *campPartyArt {
	if campArt == nil || g.party == nil {
		return nil
	}
	scene, ok := campArt.Scenes[background]
	if !ok {
		return nil
	}
	a := &campPartyArt{scene: scene}
	for _, m := range g.party.Members {
		if m != nil {
			figure := campArt.Figures[g.portraitSpriteName(m)]
			if figure == "" {
				base := campArt.ClassPortraits[m.GetClassKey()]
				figure = campArt.Figures[base]
				if promoted := campArt.Figures[base+"_"+m.Promotion.Key()]; promoted != "" {
					figure = promoted
				}
			}
			a.figures = append(a.figures, figure)
		}
	}
	a.seats = campArt.Seats[len(a.figures)]
	// Legacy or edited saves may exceed the current creation screen's size.
	// Keep their identities visible without indexing a nonexistent layout.
	if len(a.seats) != len(a.figures) {
		a.figures = a.figures[:0]
		for _, m := range g.party.Members {
			if m != nil {
				a.figures = append(a.figures, g.campRowPortrait(m))
			}
		}
		a.seats = nil
		a.portraits = len(a.figures)
	}
	return a
}

// campRowPortrait is a hero's largest portrait for the stand-in row, through
// the catalog's class portraits when the hero's own is missing (a custom-named
// knight has neither a named nor a class sprite).
func (g *MMGame) campRowPortrait(m *character.MMCharacter) string {
	if portrait := g.bigPortraitName(m); g.sprites.HasSprite(portrait) {
		return portrait
	}
	return g.largePortraitSpriteName(campArt.ClassPortraits[m.GetClassKey()])
}

// Request every participant in the same streaming interval. A failed or absent
// asset must never block the rest timer indefinitely. Then the figures' forms
// are derived off the main thread before the scene shows.
func (a *campPartyArt) images(g *MMGame) ([]*ebiten.Image, bool) {
	if a.loaded == nil {
		images := make([]*ebiten.Image, len(a.figures))
		ready := true
		for i, key := range a.figures {
			if key == "" {
				continue
			}
			images[i] = g.sprites.GetSprite(key)
			if images[i] == nil && g.sprites.HasSprite(key) {
				ready = false
			}
		}
		if !ready {
			return images, false
		}
		a.loaded = images
	}
	if a.normals == nil {
		if a.forms == nil {
			a.forms = a.deriveForms()
		}
		select {
		case forms := <-a.forms:
			a.normals = a.uploadForms(forms)
		default:
			return a.loaded, false
		}
	}
	return a.loaded, true
}

var campFirelight *ebiten.Shader
var campFlame *ebiten.Shader

// A soft contact shadow pins every seated pose to the same ground plane. Its
// offset follows the fire as the same hero moves between seats.
func drawCampGroundShadow(dst *ebiten.Image, x, y, width, height, opacity float64) {
	op := &ebiten.DrawImageOptions{Filter: ebiten.FilterLinear}
	op.GeoM.Scale(width/64, height/64)
	op.GeoM.Translate(x-width/2, y-height/2)
	op.ColorScale.Scale(0, 0, 0, float32(opacity))
	dst.DrawImage(campDisc(), op)
}

// Only the small patch above the ring needs animated sampling. The remaining
// plate keeps its normal minification filter and the actors occlude the fire.
func (a *campPartyArt) drawFlame(dst, plate *ebiten.Image, x, y, dw, dh float64, phases [4]float64, level float64) {
	if compileShader(&campFlame, "camp_flame.kage") != nil {
		return
	}
	b := plate.Bounds()
	iw, ih := float64(b.Dx()), float64(b.Dy())
	center := a.scene.FireX * iw
	// The flame can be much taller than its light source. Include the
	// painted tips and some stationary scenery beyond their travel.
	patch := campArt.Layout.FlamePatch
	bottom := (patch.Bottom*a.scene.RingTop + (1-patch.Bottom)*a.scene.FireY) * ih
	rise := bottom - a.scene.FlameTop*ih
	halfWidth := patch.HalfWidth * a.scene.RingRadius * iw
	rect := image.Rect(int(center-halfWidth), int(bottom-patch.Height*rise), int(math.Ceil(center+halfWidth)), int(math.Ceil(bottom))).Add(b.Min).Intersect(b)
	if rect.Empty() {
		return
	}
	op := &ebiten.DrawRectShaderOptions{Uniforms: map[string]any{
		"Phases":   []float32{float32(phases[0]), float32(phases[1]), float32(phases[2]), float32(phases[3])},
		"Strength": float32(level),
		"Scale":    []float32{float32(dw / iw), float32(dh / ih)},
	}}
	op.Images[0] = plate.SubImage(rect).(*ebiten.Image)
	op.GeoM.Scale(dw/iw, dh/ih)
	op.GeoM.Translate(x+float64(rect.Min.X-b.Min.X)*dw/iw, y+float64(rect.Min.Y-b.Min.Y)*dh/ih)
	dst.DrawRectShader(rect.Dx(), rect.Dy(), campFlame, op)
}

func (a *campPartyArt) draw(dst, plate *ebiten.Image, images []*ebiten.Image, x, y, dw, dh, seconds float64) {
	w, h := float64(dst.Bounds().Dx()), float64(dst.Bounds().Dy())
	fireX, fireY := x+a.scene.FireX*dw, y+a.scene.FireY*dh
	stage := min(w, h*2)
	// One fire drives everything: its light wanders with the flame and rises
	// with a flare, its colour warms and cools with its brightness.
	light := campArt.Lighting
	fire := light.flicker(seconds)
	tint := light.lightColor(fire.level)
	lightX := fireX + fire.sway*a.scene.RingRadius*dw
	lightY := y + a.scene.FlameY*dh - light.Lift*(fire.level-1)*(a.scene.FireY-a.scene.FlameTop)*dh
	// The pool changes everything painted round the ring, the flame patch
	// included: drawn under it, the patch would show the unchanged plate.
	a.drawFlame(dst, plate, x, y, dw, dh, fire.phases, fire.level)
	drawCampGroundPool(dst, fireX, fireY, stage, fire.level, tint, light.Pool)
	layout := campArt.Layout
	seatIndex, portraitIndex := 0, 0
	for i, key := range a.figures {
		src := images[i]
		if len(a.seats) == 0 {
			// Keep portraits grouped at the edge of the illustration. The camp
			// ground and lighting are reserved for the available seated poses.
			row := layout.PortraitRow
			side := min(w/float64(max(row.Columns, a.portraits+2)), h*row.Height)
			gap := max(row.GapMin, side*row.Gap)
			right := w - gap - float64(a.portraits-1-portraitIndex)*(side+gap)
			bottom := h - gap
			portraitIndex++
			if src != nil {
				border := row.Border
				frame := color.RGBA{row.Frame[0], row.Frame[1], row.Frame[2], 255}
				vector.DrawFilledRect(dst, float32(right-side-border), float32(bottom-side-border), float32(side+2*border), float32(side+2*border), frame, false)
				graphics.DrawImageScaled(dst, src, right-side, bottom-side, side, side, nil)
			}
			continue
		}
		seat := a.seats[seatIndex]
		seatIndex++
		if src == nil {
			continue
		}
		b := src.Bounds()
		height := seat.Size * stage
		if scale, ok := campArt.FigureScales[key]; ok {
			height *= scale
		}
		width := height * float64(b.Dx()) / float64(b.Dy())
		top := fireY + seat.Y*stage - height
		// Rear seats above the back stones only need to clear the flames.
		// Test the entire sprite, including boots, cloaks and held equipment.
		gap := layout.SeatGap.Gap * stage
		aboveStones := (y + a.scene.RingTop*dh - (top + height + gap)) / (layout.SeatGap.StoneBand * stage)
		clearance := a.scene.RingRadius * dw * (1 - layout.SeatGap.Relief*max(0, min(1, aboveStones)))
		offset := max(math.Abs(seat.X)*stage, clearance+gap+width/2)
		left := fireX + math.Copysign(offset, seat.X) - width/2
		contact := layout.ContactShadow
		feetY := top + height*contact.Feet
		drawCampCastShadow(dst, left+width/2, feetY, fireX, fireY, width, height, fire.level, light)
		drawCampGroundShadow(dst, left+width/2+seat.X*width*contact.Follow, feetY, width*contact.Width, height*contact.Height, light.Shadow.Contact)
		// Reflect the entire pose about its seat when its authored gaze points
		// away from the fire. Keep the screen-space source of light fixed.
		mirror := (seat.X > 0) != campArt.FacingLeft[key]
		sourceFireX := (lightX - left) / width
		var transform ebiten.GeoM
		transform.Scale(width/float64(b.Dx()), height/float64(b.Dy()))
		if mirror {
			transform.Scale(-1, 1)
			transform.Translate(width, 0)
			sourceFireX = 1 - sourceFireX
		}
		transform.Translate(left, top)
		if compileShader(&campFirelight, "camp_firelight.kage") != nil || a.normals[i] == nil {
			dst.DrawImage(src, &ebiten.DrawImageOptions{GeoM: transform, Filter: ebiten.FilterLinear})
			continue
		}
		ambient := a.scene.Ambient
		// A seat behind the ring (negative y) has the fire before it; one in
		// front has the fire at its back.
		opts := &ebiten.DrawRectShaderOptions{
			GeoM: transform,
			Uniforms: map[string]any{
				"Fire":      []float32{float32(sourceFireX), float32((lightY - top) / height), float32(-seat.Y * light.SeatDepth)},
				"Extent":    []float32{float32(width / stage), float32(height / stage)},
				"FireColor": []float32{float32(tint[0]), float32(tint[1]), float32(tint[2])},
				"Strength":  float32(light.Key * fire.level),
				"Ambient":   []float32{float32(ambient[0]), float32(ambient[1]), float32(ambient[2])},
				"Look": []float32{
					float32(light.Wrap), float32(light.Falloff), float32(light.Rim), float32(light.RimPower),
					float32(light.RimFront), float32(light.Terminator), float32(light.Shoulder), float32(light.BodyTurn),
					float32(light.ShadowTint[0]), float32(light.ShadowTint[1]), float32(light.ShadowTint[2]), 0,
				},
			},
		}
		opts.Images[0], opts.Images[1] = src, a.normals[i]
		dst.DrawRectShader(b.Dx(), b.Dy(), campFirelight, opts)
	}
}
