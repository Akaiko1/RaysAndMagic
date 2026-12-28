package game

import (
	"image/color"
	"math"
	"strconv"

	uitext "ugataima/assets/text"
	"ugataima/internal/character"
	"ugataima/internal/quests"

	"github.com/hajimehoshi/ebiten/v2"
)

// The panels of quest devices: the device drawn by its shader on the left, a
// column of text beside it. deviceLayout owns every place on them, for drawing
// and for the pointer alike.

const (
	deviceRadius   = 168
	deviceMidX     = 204 // from the panel's corner
	deviceMidY     = 234
	deviceMargin   = 24
	deviceTextX    = 404
	deviceTextY    = 64
	deviceTrayGap  = 12
	deviceGlideSec = .22 // a shape let go: into its hollow, or back to the tray
)

// boardHalf is half the side of the disc's field of plates, in the device's
// radius; schedule_disc.kage repeats it.
const boardHalf = .607

// Radii of the shapes on the receiver's panel, in the device's radius; in the
// tray, in a cell's side.
const (
	shapeLaidR = .185
	shapeHeldR = .24
	shapeTrayR = .30
)

// deviceState is what the pointer is at on a device's panel.
type deviceState struct {
	drag  dragGesture // a shape on its way out of the tray
	held  int         // its element
	note  string      // what the device answered last
	glide struct {    // the shape last let go, on its way to its place
		element int
		x, y    float64
		start   float64
	}
	struck float64 // when a dead plate last went off
}

type deviceLayout struct {
	x, y, r float64 // the device's middle and radius
	text    layoutRect
	tray    [len(character.ElementNames)]layoutRect
	board   layoutRect
	size    int // plates along the board's side
}

func newDeviceLayout(dlg layoutRect, size int) deviceLayout {
	l := deviceLayout{x: float64(dlg.x + deviceMidX), y: float64(dlg.y + deviceMidY), r: deviceRadius, size: size}
	l.text = layoutRect{dlg.x + deviceTextX, dlg.y + deviceTextY, dlg.w - deviceTextX - deviceMargin, dlg.h - deviceTextY - deviceMargin}
	cell := (l.text.w - deviceTrayGap) / 2
	for i := range l.tray {
		l.tray[i] = layoutRect{l.text.x + i%2*(cell+deviceTrayGap), l.text.bottom() - cell - (1-i/2)*(cell+deviceTrayGap), cell, cell}
	}
	half := int(math.Round(boardHalf * l.r))
	l.board = layoutRect{int(l.x) - half, int(l.y) - half, 2 * half, 2 * half}
	return l
}

// hollow is the middle of an element's hollow; the panel looks at the receiver
// from above, so the drawing's up is away from the party.
func (l deviceLayout) hollow(element int) (x, y float64) {
	sn, cs := math.Sincos(receiverBowlAngle(element))
	k := receiverBowlAt / receiverEdgeR * l.r
	return l.x + cs*k, l.y - sn*k
}

// hollowAt is the hollow under a point, its gilt rim included, or noHollow.
func (l deviceLayout) hollowAt(px, py int) int {
	for element := range l.tray {
		x, y := l.hollow(element)
		if math.Hypot(float64(px)-x, float64(py)-y) <= receiverRimR/receiverEdgeR*l.r {
			return element
		}
	}
	return noHollow
}

const noHollow = -1

// shapeAt is the element whose shape waits in the tray under a point, or
// noHollow.
func (l deviceLayout) shapeAt(px, py int, waiting elementFlags) int {
	for element, cell := range l.tray {
		if waiting[element] && isMouseHoveringBox(px, py, cell.x, cell.y, cell.right(), cell.bottom()) {
			return element
		}
	}
	return noHollow
}

type elementFlags [len(character.ElementNames)]bool

// plate is the middle of a plate and its side; the plates share out the whole
// board, to a fraction of a pixel.
func (l deviceLayout) plate(at int) (x, y, side float64) {
	side = float64(l.board.w) / float64(l.size)
	return float64(l.board.x) + (float64(at%l.size)+.5)*side, float64(l.board.y) + (float64(at/l.size)+.5)*side, side
}

// plateAt is the plate that covers the middle of a pixel, or -1.
func (l deviceLayout) plateAt(px, py int) int {
	x, y := px-l.board.x, py-l.board.y
	if x < 0 || y < 0 || x >= l.board.w || y >= l.board.h {
		return -1
	}
	return (2*y+1)*l.size/(2*l.board.h)*l.size + (2*x+1)*l.size/(2*l.board.w)
}

// DeviceRenderer shares the elemental shapes between quest panels, item
// icons and badges. Each UI owns its mesh and its rendered icon frames.
type DeviceRenderer struct {
	mesh  actorSpellRenderer
	icons [len(character.ElementNames)]relicIcon
}

// deviceQuad paints one square of a device's shader, in units of radius around
// a middle on the panel.
func (r *DeviceRenderer) deviceQuad(dst *ebiten.Image, shader string, x, y, radius, half float64, look ebiten.Vertex) {
	r.addDeviceQuad(uiScaleOf(dst), x, y, radius, half, look)
	r.drawDeviceQuads(dst, shader)
}

func (r *DeviceRenderer) addDeviceQuad(scale, x, y, radius, half float64, look ebiten.Vertex) {
	x, y, radius = x*scale, y*scale, radius*scale
	r.mesh.quad(x-half*radius, y-half*radius, x+half*radius, y+half*radius, x, y, radius, look)
}

func (r *DeviceRenderer) drawDeviceQuads(dst *ebiten.Image, shader string) {
	m := &r.mesh
	dst.DrawTrianglesShader(m.vertices, m.indices, shaderProgram(shader), &m.options)
	m.vertices, m.indices = m.vertices[:0], m.indices[:0]
}

// deviceLook is the four numbers a device's shader reads.
func deviceLook(a, b, c, d float64) ebiten.Vertex {
	v := weaponMaterialVertex(0, 0, 0, 0, [3]int{255, 255, 255}, 1)
	v.Custom0, v.Custom1, v.Custom2, v.Custom3 = float32(a), float32(b), float32(c), float32(d)
	return v
}

// deviceShape draws an element's shape on the panel, seen a little from above.
func (r *DeviceRenderer) deviceShape(dst *ebiten.Image, element int, x, y, radius, now float64) {
	const pitch, spin = -.35, .6
	r.deviceQuad(dst, "element_shape.kage", x, y, radius, elementQuad, elementVertex(element, now, now*spin, pitch))
}

func (ui *UISystem) deviceText(dst *ebiten.Image, l deviceLayout, y int, ink color.RGBA, text string) int {
	for _, line := range wrapUIText(text, l.text.w) {
		drawUITextColored(dst, line, l.text.x, y, ink)
		y += storyLineH
	}
	return y
}

func drawDeviceTitle(dst *ebiten.Image, dlg layoutRect, npc *character.NPC) {
	drawScaledTextSegments(dst, []coloredTextSegment{{npc.Name, gameplayInk.heading}}, dlg.x+deviceMargin, dlg.y+18, readingTextScale)
}

// The receiver.

func (ui *UISystem) drawReceiverPanel(dst *ebiten.Image, dlg layoutRect) {
	g := ui.game
	npc, d := g.dialogNPC, &g.device
	l := newDeviceLayout(dlg, 0)
	drawDeviceTitle(dst, dlg, npc)
	y := ui.deviceText(dst, l, l.text.y, gameplayInk.text, g.npcDialogueText(npc))
	if d.note != "" {
		ui.deviceText(dst, l, y+4, gameplayInk.heading, d.note)
	}
	filled, waiting := g.receiverElements(npc)
	inPlay := g.deviceErrandOf(npc).inPlay

	// The hollow a shape belongs to answers the pointer on that shape.
	px, py := pointerPosition()
	live := ui.topModalLayer() == modalLayerDialog
	asked, under := noHollow, noHollow
	if d.drag.active {
		asked, under = d.held, l.hollowAt(px, py)
	} else if live {
		asked = l.shapeAt(px, py, waiting)
	}
	ui.devices.deviceQuad(dst, "receiver_panel.kage", l.x, l.y, l.r, 1.03, deviceLook(g.uiSeconds(), float64(filled), float64(asked), float64(under)))

	if inPlay {
		for element, cell := range l.tray {
			drawFilledRect(dst, cell.x, cell.y, cell.w, cell.h, color.RGBA{6, 9, 14, 200})
			ui.drawThemeFrameAlpha(dst, frameBronze, cell.x, cell.y, cell.w, cell.h, .55)
			if element == asked {
				in := cell.inset(3)
				drawFilledRect(dst, in.x, in.y, in.w, in.h, color.RGBA{16, 14, 10, 16})
			}
		}
	}
	for element := range l.tray {
		if d.drag.active && d.held == element {
			continue
		}
		var x, y, radius float64
		switch {
		case filled>>element&1 != 0:
			x, y = l.hollow(element)
			radius = shapeLaidR * l.r
		case waiting[element]:
			cell := l.tray[element]
			x, y, radius = float64(cell.x)+float64(cell.w)/2, float64(cell.y)+float64(cell.h)/2, shapeTrayR*float64(cell.w)
		default:
			continue
		}
		if t := (g.uiSeconds() - d.glide.start) / deviceGlideSec; d.glide.element == element && t >= 0 && t < 1 {
			k := (1 - t) * (1 - t) * (1 - t)
			x, y, radius = x+(d.glide.x-x)*k, y+(d.glide.y-y)*k, radius+(shapeHeldR*l.r-radius)*k
		}
		ui.devices.deviceShape(dst, element, x, y, radius, g.uiSeconds())
	}
	if d.drag.active {
		ui.devices.deviceShape(dst, d.held, float64(px), float64(py), shapeHeldR*l.r, g.uiSeconds())
	}
	if live && inPlay {
		ui.onDisplayedInput(uiCommandPointer, layoutRect{}, func() { g.dragDeviceShape(npc, l, waiting) })
	}
}

// dragDeviceShape follows the pointer from the tray to a hollow, once an Update.
func (g *MMGame) dragDeviceShape(npc *character.NPC, l deviceLayout, waiting elementFlags) {
	d := &g.device
	x, y := pointerPosition()
	if pointerLeftJustPressed() {
		if element := l.shapeAt(x, y, waiting); element != noHollow {
			d.drag.press(x, y)
			d.held, d.note = element, ""
		}
	}
	if !d.drag.armed {
		return
	}
	d.drag.follow(x, y)
	if pointerLeftPressed() {
		return
	}
	if d.drag.active {
		d.glide.element, d.glide.x, d.glide.y, d.glide.start = d.held, float64(x), float64(y), g.uiSeconds()
		if hollow := l.hollowAt(x, y); hollow != noHollow && !g.layElement(npc, d.held, hollow) {
			d.note = uitext.Text("dialog.receiver_wrong_hollow")
		}
	}
	d.drag = dragGesture{}
}

// The Schedule Disc. Its two parts, a plate's states and its marks repeat the
// constants of schedule_disc.kage.
const (
	discPartRing = iota
	discPartPlate
)

const (
	plateShut = iota
	platePressed
	plateDead
)

const (
	plateMarkNone = iota
	plateMarkSun
	plateMarkMoon
	plateMarkChalk
)

var (
	// plateInks colour a plate's number, by the number.
	plateInks    = [...]color.RGBA{1: {128, 196, 255, 255}, 2: {130, 226, 140, 255}, 3: {255, 170, 90, 255}, 4: {255, 110, 110, 255}}
	plateSunInk  = color.RGBA{255, 200, 96, 255}
	plateMoonInk = color.RGBA{176, 208, 255, 255}
)

// look is how a plate shows: its state, the mark on it, the number in it.
func (v platesView) look(at int) (state, mark, number int) {
	switch {
	case v.done && !v.Dead.Has(at):
		return platePressed, plateMarkNone, v.number(at)
	case v.Burnt() && v.Dead.Has(at): // the strike runs through every dead plate
		return plateDead, plateMarkNone, 0
	case v.Pressed.Has(at):
		return platePressed, plateMarkNone, v.number(at)
	case v.Marked.Has(at):
		return plateShut, plateMarkChalk, 0
	case v.sun.Has(at):
		return plateShut, plateMarkSun, 0
	case v.moon.Has(at):
		return plateShut, plateMarkMoon, 0
	}
	return plateShut, plateMarkNone, 0
}

func (v platesView) number(at int) int {
	if !v.Dealt() {
		return 0
	}
	return v.Touching(at)
}

func (ui *UISystem) drawPlatesPanel(dst *ebiten.Image, dlg layoutRect) {
	g := ui.game
	npc, v := g.dialogNPC, g.platesOf(g.dialogNPC)
	l := newDeviceLayout(dlg, v.Size)
	pressed, live := v.cleared()
	drawDeviceTitle(dst, dlg, npc)
	ui.drawPlatesText(dst, l, v, pressed, live)

	now, strike := g.uiSeconds(), 0.0
	if v.Burnt() {
		strike = math.Exp(-(now - g.device.struck) * 3)
	}
	ui.devices.deviceQuad(dst, "schedule_disc.kage", l.x, l.y, l.r, 1.06, deviceLook(discPartRing, v.lamps(), now, strike))

	at := -1
	inPlay := v.inPlay && ui.topModalLayer() == modalLayerDialog
	if inPlay {
		at = l.plateAt(pointerPosition())
	}
	scale := uiScaleOf(dst)
	var numbers [quests.MaxPlates]int
	for i := range l.size * l.size {
		state, mark, number := v.look(i)
		numbers[i] = number
		look := deviceLook(discPartPlate, float64(state), float64(mark), float64(i))
		if i == at && state == plateShut && !v.Burnt() {
			look.Custom3 += .5
		}
		look.ColorR = float32(math.Mod(now, 600)) // a plate reads the time here
		x, y, side := l.plate(i)
		ui.devices.addDeviceQuad(scale, x, y, side/2, 1, look)
	}
	ui.devices.drawDeviceQuads(dst, "schedule_disc.kage")
	for i, number := range numbers[:l.size*l.size] {
		if number > 0 {
			midX, midY, side := l.plate(i)
			cell := layoutRect{int(midX - side/2), int(midY - side/2), int(side), int(side)}
			text := strconv.Itoa(number)
			x := cell.x + (cell.w-uiTextWidth(text)*readingTextScale)/2
			drawScaledTextSegments(dst, []coloredTextSegment{{text, plateInks[min(number, len(plateInks)-1)]}}, x, activeUIFont().scaledRowTextY(cell, readingTextScale), readingTextScale)
		}
	}
	if !inPlay {
		return
	}
	ui.onDisplayedInput(uiCommandClick, l.board, func() {
		if click, ok := g.takeLeftClickIn(l.board.x, l.board.y, l.board.right(), l.board.bottom()); ok {
			g.pressPlate(npc, l.plateAt(click.x, click.y))
			return
		}
		g.consumeRightClickMatching(func(click queuedClick) bool {
			at := l.plateAt(click.x, click.y)
			g.markPlate(npc, at)
			return at >= 0
		})
	})
}

// drawPlatesText is the column beside the disc: how it is worked, which plates
// the stands have shown, how far the party has come.
func (ui *UISystem) drawPlatesText(dst *ebiten.Image, l deviceLayout, v platesView, pressed, live int) {
	y := ui.deviceText(dst, l, l.text.y, gameplayInk.text, ui.game.npcDialogueText(ui.game.dialogNPC))
	if !v.inPlay {
		return
	}
	if v.Burnt() {
		ui.deviceText(dst, l, y+10, gameplayInk.heading, uitext.Text("dialog.plates_spent"))
		return
	}
	y = ui.deviceText(dst, l, y+10, gameplayInk.muted, uitext.Text("dialog.plates_mark_hint"))
	y = ui.deviceText(dst, l, y+16, gameplayInk.heading, uitext.Text("dialog.plates_safe"))
	sun, moon := uitext.Text("dialog.plates_sun_unread"), uitext.Text("dialog.plates_moon_unread")
	if v.sun != 0 {
		sun = uitext.Text("dialog.plates_sun", v.sun.Count())
	}
	if v.moon != 0 {
		moon = uitext.Text("dialog.plates_moon", v.moon.Count())
	}
	y = ui.deviceText(dst, l, y+2, plateSunInk, sun)
	y = ui.deviceText(dst, l, y, plateMoonInk, moon)
	if live > 0 {
		ui.deviceText(dst, l, y+16, gameplayInk.text, uitext.Text("dialog.plates_pressed", pressed, live))
	}
}
