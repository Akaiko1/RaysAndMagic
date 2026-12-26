package game

import (
	"image"

	"github.com/hajimehoshi/ebiten/v2"
)

// How the screens hang on their wall and their pictures lie on the sheet, the
// upper row first; ship_materials.kageinc has the same.
const (
	monitorColumns = 4
	monitorRows    = 2
	monitorLevels  = 4 // sizes of a picture, each half the last
)

// The panel in tiles: the wall stands behind its tile, heights are over the
// deck and depths out from the wall.
const (
	monitorWall  = -.5
	monitorWide  = .80 // a monitor's case
	monitorHigh  = .56
	monitorGap   = .045
	monitorFoot  = .77 // the lower row's under edge
	monitorPane  = .352
	monitorGlass = .22  // half a picture, wide and high
	monitorBack  = .075 // where a case begins
	monitorFront = .150 // how far its front stands off its back
	monitorLean  = .09  // the upper row looks down at the deck

	monitorTarget = 1 // the screen with a sight bolted over it
)

const (
	monitorPitch = monitorWide + monitorGap
	monitorRise  = monitorHigh + monitorGap
	monitorSpan  = monitorColumns*monitorPitch + .015 // between the frame's cheeks
	monitorHead  = monitorFoot + monitorRise + monitorHigh
)

// buildMonitorsModel is a wall of eight monitors in a steel frame, with the
// NPC's sprite on their screens, a picture each.
func buildMonitorsModel(key propModelKey) *propModel {
	b := key.builder()
	steel, lamp := key.body, key.trim
	wall := facing(worldModelPoint{monitorWall, 0, 0}, 0)
	for i := 1; i < monitorColumns; i++ {
		b.parting(wall.point((float64(i)-monitorColumns/2)*monitorPitch, 1, 0), wall.u)
	}
	b.parting(wall.point(0, monitorFoot+monitorHigh+.008, 0), wall.v)
	b.parting(wall.point(0, monitorFoot-.012, 0), wall.v)
	b.monitorFrame(wall, steel)
	for n := range monitorColumns * monitorRows {
		b.monitor(wall, n, steel, lamp)
	}
	b.monitorCables(wall, steel, lamp)
	return &propModel{height: 1, base: b.triangles, layered: true, backdrop: true}
}

// monitorColumn is the middle of a column of screens along the wall, the first
// one on the left of whoever looks at them.
func monitorColumn(i int) float64 { return ((monitorColumns-1)/2. - float64(i)) * monitorPitch }

// monitorFrame is what the cases hang in: a sunk back with a rib between the
// rows, a rail over and under them and a cheek at either end.
func (b *worldModelBuilder) monitorFrame(wall mount, steel [3]int) {
	dark := shadeRGB(steel, .60)
	middle := (monitorFoot + monitorHead) / 2
	for i := range monitorColumns {
		at := wall.move(monitorColumn(i), 0, 0)
		b.pad(at.move(0, middle, 0), monitorPitch, monitorHead-monitorFoot, .022, .004, dark, fitPaint)
		b.block(at.move(0, monitorFoot+monitorHigh+monitorGap/2, .022), monitorPitch-.02, .026, .066, .006, steel, fitSmooth)
		b.block(at.move(0, monitorHead+.030, 0), monitorPitch-.004, .050, .150, .010, steel, fitPaint)
		b.block(at.move(0, monitorFoot-.042, 0), monitorPitch-.004, .056, .170, .012, steel, fitPaint)
	}
	for _, side := range [2]float64{-1, 1} {
		cheek := wall.move(side*(monitorSpan/2+.030), middle-.006, 0)
		b.block(cheek, .056, monitorHead-monitorFoot+.130, .205, .014, steel, fitWorn)
		for _, z := range [2]float64{-.45, .45} {
			b.nut(cheek.move(0, z, .205), .014, .010, shipBrass)
		}
	}
}

// monitor is a case with a picture behind glass, a rim round it and a row of
// controls under it.
func (b *worldModelBuilder) monitor(wall mount, n int, steel, lamp [3]int) {
	column, row := n%monitorColumns, n/monitorColumns
	m := wall.move(monitorColumn(column), monitorFoot+monitorHigh/2+float64(monitorRows-1-row)*monitorRise, monitorBack)
	if row == 0 {
		m = m.move(0, 0, .012).tip(-monitorLean)
	}
	const deep = .045 // the part of the case in front of its taper
	b.wedge(m, .62, .38, monitorWide-.02, monitorHigh-.02, monitorFront-deep, false, shadeRGB(steel, .85), fitSmooth, fitLouvre)
	b.block(m.move(0, 0, monitorFront-deep), monitorWide, monitorHigh, deep, .012, steel, fitSmooth)

	front := m.move(0, 0, monitorFront)
	glass := front.move(0, .034, 0)
	const rim, lift = .022, .016
	for _, s := range [2]float64{-1, 1} {
		b.pad(glass.move(0, s*(monitorGlass+rim/2), 0), 2*(monitorPane+rim), rim, lift, .4*rim, shadeRGB(steel, .72), fitSmooth)
		b.pad(glass.move(s*(monitorPane+rim/2), 0, 0), rim, 2*monitorGlass, lift, .4*rim, shadeRGB(steel, .72), fitSmooth)
	}
	b.nextPart()
	var o worldModelPoint
	b.screenPane(glass.point(0, 0, .002), o.along(m.u, monitorPane), o.along(m.v, monitorGlass), lamp, worldMonitor, n)

	chin := front.move(0, -monitorHigh/2+.034, 0)
	b.pad(chin.move(-.235, 0, 0), .190, .032, .006, .003, shipBrass, fitBrass)
	b.plate(chin.move(-.235, 0, .0075), .130, .018, shipInk, fitStencil)
	for i := range 3 {
		b.drum(chin.move(.045+.062*float64(i), 0, 0), .0135, .016, .004, 8, shadeRGB(steel, 1.25-.35*float64((i+n)%2)), fitTube)
	}
	eye, ring := lamp, shipBrass
	if n == monitorTarget {
		eye = [3]int{232, 58, 40}
		b.sight(glass.move(0, 0, lift))
	}
	b.drum(chin.move(.310, 0, 0), .0175, .008, .003, 10, ring, fitTube)
	b.nextPart()
	b.lens(chin.point(.310, 0, .0085), o.along(m.u, .0125), o.along(m.v, .0125), .008, b.facets(.0125, 10, 6), eye)
}

// sight is a brass ring with cross wires over a screen, on four stays.
func (b *worldModelBuilder) sight(glass mount) {
	const r, bar, off = .125, .0055, .012
	at := glass.move(0, 0, off)
	b.hoop(at, r, bar, 24, 5, shipBrass, fitTube)
	for _, s := range [2]float64{-1, 1} {
		b.rod(at.point(s*(r+bar), 0, 0), at.point(s*(monitorPane+.004), 0, 0), bar, 5, shipBrass, fitTube)
		b.rod(at.point(0, s*(r+bar), 0), at.point(0, s*(monitorGlass+.004), 0), bar, 5, shipBrass, fitTube)
		b.rod(at.point(s*(r-bar), 0, 0), at.point(s*.026, 0, 0), .0022, 4, shipBrass, fitTube)
		b.rod(at.point(0, s*(r-bar), 0), at.point(0, s*.026, 0), .0022, 4, shipBrass, fitTube)
	}
}

// monitorCables is what feeds the screens: a main along the wall under them, a
// hose up to every lower case, and at either end a duct to the deck with a box
// on it.
func (b *worldModelBuilder) monitorCables(wall mount, steel, lamp [3]int) {
	const main, high, off, r = 1.62, .600, .048, .017
	b.conduit(wall.out, []worldModelPoint{wall.point(-main+.075, high, off), wall.point(main-.075, high, off)}, r, off, .42, 8, shipBrass, steel, fitTube)
	for i := range monitorColumns {
		x := monitorColumn(i)
		for k, dx := range [2]float64{-.13, .17} {
			from, to := wall.point(x+dx, monitorFoot-.070, .115), wall.point(x+dx+.055, high+r, off)
			path := []worldModelPoint{from, wall.point(x+dx, monitorFoot-.100-.02*float64(k), .112), wall.point(x+dx+.05, high+.055, off+.022), to}
			b.pipe(bent(path, .05, 3), .0105, 7, shipRubber, fitHose)
			b.drum(wall.move(x+dx, monitorFoot-.070, .115).side(-1.5707963), .018, .014, .003, 8, shipBrass, fitTube)
		}
	}
	for _, side := range [2]float64{-1, 1} {
		duct := wall.move(side*main, 0, 0)
		b.block(duct.move(0, .030, 0), .200, .060, .130, .012, steel, fitWorn)
		b.block(duct.move(0, .175, 0), .140, .230, .080, .010, steel, fitLouvre)
		b.block(duct.move(0, .610, 0), .140, .160, .090, .010, steel, fitPaint)
		box := duct.move(0, .410, 0)
		b.block(box, .230, .240, .125, .014, steel, fitPaint)
		box = box.move(0, 0, .125)
		if side < 0 {
			b.switchPlate(box, .165, .150, 3, 4)
			continue
		}
		b.gauge(box.move(-.045, .035, 0), .036)
		b.gauge(box.move(.060, .045, 0), .025)
		b.pad(box.move(0, -.070, 0), .160, .040, .006, .003, shipBrass, fitBrass)
		b.lens(box.point(.055, -.018, .002), worldModelPoint{}.along(box.u, .014), worldModelPoint{}.along(box.v, .014), .010, b.facets(.014, 10, 6), lamp)
	}
}

// monitorPictures is the sheet the monitor material reads (shipMonitorLevel).
type monitorPictures struct {
	sprite string        // of the monitors in the frame, if any
	art    *ebiten.Image // the sprite the sheet was made from
	sheet  *ebiten.Image
}

// monitorSheet is the pictures on the frame's monitors in every size, or nil if
// none are about: a picture shrunk on the spot would swim as the party walks.
func (r *Renderer) monitorSheet() *ebiten.Image {
	p := &r.worldMesh.monitors
	if p.sprite == "" {
		return nil
	}
	art := r.game.sprites.GetSprite(p.sprite)
	if art == nil || art == p.art {
		return p.sheet
	}
	if p.sheet != nil {
		p.sheet.Deallocate()
	}
	size := art.Bounds().Size()
	p.art = art
	p.sheet = ebiten.NewImageWithOptions(image.Rect(0, 0, size.X, size.Y*3/2), &ebiten.NewImageOptions{Unmanaged: true})
	level, at := art, image.Point{}
	for k := range monitorLevels {
		var op ebiten.DrawImageOptions
		op.GeoM.Translate(float64(at.X), float64(at.Y))
		p.sheet.DrawImage(level, &op)
		if k == 0 {
			at.Y = size.Y
		} else {
			at.X += size.X >> k
		}
		half := ebiten.NewImage(size.X>>(k+1), size.Y>>(k+1))
		op = ebiten.DrawImageOptions{Filter: ebiten.FilterLinear, DisableMipmaps: true}
		op.GeoM.Scale(.5, .5)
		half.DrawImage(level, &op)
		if level != art {
			level.Deallocate()
		}
		level = half
	}
	level.Deallocate()
	return p.sheet
}
