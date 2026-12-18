package game

import (
	"math"
	"ugataima/internal/mathutil"

	"github.com/hajimehoshi/ebiten/v2"
)

// Cast overlay styles: the castPrograms branch on Style by these names
// (cast_styles.kageinc), and TestShaderConstantsMatchGo keeps the values equal.
const (
	castStyleTownPortal = iota
	castStyleFireAura
	castStyleHaste
	castStyleShield
	castStyleFate
	castStyleSharedLife
	castStylePreservation
	castStyleRegeneration
	castStylePurify
	castStyleProtectionFromMagic
	castStyleCelestialArmor
	castStyleVampiricWeapon
	castStylePainReflection
	castStyleAwaken
	castStyleRaiseDead
	castStyleResurrect
	castStyleHourOfPower
	castStyleFireShield
	castStyleFly
	castStyleJump
	castStyleWalkOnWater
	castStyleWaterBreathing
	castStyleBeacon
	castStyleBeaconBind
	castStyleFirstAid
	castStyleHeal
	castStyleMassHeal
	castStyleTorchLight
	castStyleWizardEye
)

// castNoMaterial is the style of an overlay drawn in magic materials
// (drawCombatOverlay), not by a castPrograms shader.
const castNoMaterial = -1

// The shader programs of the cast overlays, by family: a pixel pays for all a
// program holds, so one for every style would slow each of them.
const (
	castTravel = iota
	castGates
	castWards
	castCards
	castRelics
)

var castPrograms = [...]string{
	castTravel: "cast_travel.kage",
	castGates:  "cast_gates.kage",
	castWards:  "cast_wards.kage",
	castCards:  "cast_cards.kage",
	castRelics: "cast_relics.kage",
}

// Weapon passes wrap the model. A card spell uses the front pass for its
// crest above the party strip and the single pass inside the card.
const (
	castPassBack   float32 = -1
	castPassSingle float32 = 0
	castPassFront  float32 = 1
)

// What a cast overlay shows on its recipients in the party strip.
const (
	castCardNone     = iota // nothing: it plays over the world view
	castCardPortrait        // a light inside the card
	castCardCrest           // and a crest above it, kept off the strip's left edge
	castCardSign            // and a crest centred on the hero: its margins are empty
	castCardHeart           // a jewel in the portrait opening, tied to the shared pool
)

// castOverlayPivot is the overlay's centre, as a share of the view's height.
const castOverlayPivot = .46

// castBounds is the part of the view a style paints, in view heights from its
// centre. An axis left out is painted whole.
type castBounds struct{ half, top, bottom float64 }

// The enchanted sword of both weapon styles, in view heights from the centre:
// its anchor, how far it leans from upright, and what its flames may paint.
const castBladeX, castBladeY, castBladeLean = .024, -.29, .10

var castBladeBounds = castBounds{half: .30, top: -.41, bottom: .40}

// Shared dispatch for validation and rendering. Presentation only: no spell
// IDs or gameplay behavior.
type castOverlayStyle struct {
	seconds     float64 // Time in the autocast queue, 0 for castOverlaySeconds.
	tailSeconds float64 // Visual playback after release, independent of the autocast queue.
	program     int     // the castPrograms shader that paints material
	material    int     // its Style branch, a castStyle* id or castNoMaterial
	object      int     // camera-local mesh drawn with the pass, castNoObject for none
	passInside  bool    // the pass is painted inside the object's depth, between its back and front
	weapon      bool    // back and front flame passes wrap the cast_overlay_weapon model
	card        int     // a castCard* placement on the recipients, castCardNone for the world view
	bounds      castBounds
	wave        castWave // the front it sends over the ground
	contact     int      // what each victim shows, 0 for none (render_magic_contact.go)
}

// castOverlaySeconds is the usual castOverlayStyle.seconds.
const castOverlaySeconds = 1.2

// castWave is a ring of material running out over the ground from where the
// party cast, in step with the overlay's clock. The zero value sends none.
type castWave struct {
	ink            magicInk
	color          int
	rings          int
	delay, travel  float64 // seconds before the front leaves and until it arrives
	fade, fadeEdge float64 // seconds the ring shows, and the share spent on each end
	reach          float64 // of the authored radius, so the painted crest ends on it
	alpha, jag     float64
}

// castWaveStagger is the delay of each further ring, in seconds.
const castWaveStagger = .23

var castOverlayStyles = map[string]castOverlayStyle{
	"turn_light": {material: castNoMaterial, tailSeconds: 1.72, wave: castWave{ink: fxShock, color: magicGold, rings: 2,
		delay: .05, travel: 1.07, fade: 1.07, fadeEdge: .2, reach: 1.27, alpha: .7, jag: .61}},
	"mind_wave": {material: castNoMaterial, wave: castWave{ink: fxWave, color: 0x9955fc, rings: 1,
		delay: .06, travel: .98, fade: 1.18, fadeEdge: .17, reach: 1 / .78, alpha: .81}},
	"fear_wave": {material: castNoMaterial, wave: castWave{ink: fxShock, color: 0x9528ff, rings: 2,
		delay: .05, travel: 1.07, fade: 1.07, fadeEdge: .2, reach: 1.27, alpha: .7, jag: .61}},
	"darkness": {material: castNoMaterial, tailSeconds: 1.92, wave: castWave{ink: fxShock, color: 0x751aca, rings: 1,
		delay: .49, travel: 1.34, fade: 1.34, fadeEdge: .23, reach: 1.36, alpha: .86, jag: .23}},
	"inferno":         {material: castNoMaterial, tailSeconds: 2.27, contact: contactInferno},
	"shrapmetal":      {material: castNoMaterial, seconds: .79},
	"alien_contact":   {material: castNoMaterial, seconds: 1.17},
	"dispel_magic":    {material: castNoMaterial},
	"awaken":          {program: castCards, material: castStyleAwaken, card: castCardCrest},
	"first_aid":       {program: castCards, material: castStyleFirstAid, card: castCardSign},
	"heal":            {program: castCards, material: castStyleHeal, card: castCardSign},
	"mass_heal":       {program: castCards, material: castStyleMassHeal, card: castCardSign},
	"raise_dead":      {program: castCards, material: castStyleRaiseDead, card: castCardCrest},
	"resurrect":       {program: castCards, material: castStyleResurrect, card: castCardCrest},
	"fate":            {program: castCards, material: castStyleFate, card: castCardCrest},
	"shared_life":     {program: castCards, material: castStyleSharedLife, card: castCardHeart},
	"regeneration":    {program: castCards, material: castStyleRegeneration, card: castCardPortrait},
	"purify":          {program: castCards, material: castStylePurify, card: castCardCrest},
	"torch_light":     {program: castRelics, material: castStyleTorchLight, object: castTorch, bounds: castBounds{half: .214, top: -.46, bottom: .14}},
	"wizard_eye":      {program: castRelics, material: castStyleWizardEye, bounds: castBounds{half: .428, top: -.19, bottom: .19}},
	"hour_of_power":   {program: castWards, material: castStyleHourOfPower, bounds: castBounds{half: .405, top: -.445, bottom: .365}},
	"fire_shield":     {program: castWards, material: castStyleFireShield, bounds: castBounds{half: .36, top: -.39, bottom: .33}},
	"fly":             {program: castTravel, material: castStyleFly},
	"jump":            {program: castTravel, material: castStyleJump},
	"walk_on_water":   {program: castTravel, material: castStyleWalkOnWater, bounds: castBounds{top: .01, bottom: 1 - castOverlayPivot}},
	"water_breathing": {program: castTravel, material: castStyleWaterBreathing},
	"vvoid_beacon":    {program: castGates, material: castStyleBeacon, bounds: castBounds{half: .45, top: -.45, bottom: .45}},
	"town_portal":     {program: castGates, material: castStyleTownPortal, bounds: castBounds{half: .4, top: -.45, bottom: .42}},
	"fire_aura":       {program: castRelics, material: castStyleFireAura, weapon: true, bounds: castBladeBounds},
	"vampiric_weapon": {program: castRelics, material: castStyleVampiricWeapon, weapon: true, bounds: castBladeBounds},
	"haste":           {program: castRelics, material: castStyleHaste, object: castHourglass},
	"preservation": {program: castRelics, material: castStylePreservation, object: castWing, passInside: true,
		bounds: castBounds{half: .19, top: -.16, bottom: .345}},
	"celestial_armor": {program: castRelics, material: castStyleCelestialArmor, object: castCuirass,
		bounds: castBounds{half: .345, top: -.45, bottom: .173}},
	"shield":                {program: castWards, material: castStyleShield, bounds: castBounds{half: .63}},
	"protection_from_magic": {program: castWards, material: castStyleProtectionFromMagic},
	"pain_reflection":       {program: castWards, material: castStylePainReflection, bounds: castBounds{half: .6}},
}

type castOverlayRenderer struct {
	opts     ebiten.DrawTrianglesShaderOptions
	vertices [4]ebiten.Vertex
	phase    [1]float32
	style    [1]float32
	viewport [2]float32
	center   [2]float32
	blade    [3]float32
	pass     [1]float32
	object   castObjectRenderer
}

func (a buffFxAnim) objectPhase() (phase, alpha float64) {
	phase = float64(a.age) / float64(a.lifetime)
	alpha = mathutil.SmoothStep(phase/.12) * (1 - mathutil.SmoothStep((phase-.72)/.28))
	return phase, alpha
}

func (r *Renderer) drawCastOverlay(dst *ebiten.Image, a buffFxAnim) {
	style := castOverlayStyles[a.overlay]
	if style.material == castNoMaterial {
		r.drawCombatOverlay(dst, a)
		return
	}
	if style.weapon {
		r.drawCastOverlayPass(dst, a, castPassBack)
		r.drawEnchantedSword(dst, a)
		r.drawCastOverlayPass(dst, a, castPassFront)
		return
	}
	pass := func() { r.drawCastOverlayPass(dst, a, castPassSingle) }
	if style.object == castNoObject {
		pass()
		return
	}
	if !style.passInside {
		pass()
		pass = nil
	}
	r.drawCastObject(dst, a, style.object, pass)
}

func (r *Renderer) drawEnchantedSword(dst *ebiten.Image, a buffFxAnim) {
	t, alpha := a.objectPhase()
	ox, oy, w, h := r.castOverlayViewport(a)
	angle := -math.Pi/2 + castBladeLean
	roll := .25 + math.Sin(t*math.Pi)*.50
	ca, sa, cr, sr := math.Cos(angle), math.Sin(angle), math.Cos(roll), math.Sin(roll)
	pose := volumeTransform{rotation: [3][3]float64{{ca, -cr * sa, sr * sa}, {sa, cr * ca, -sr * ca}, {0, sr, cr}}, uvY: 1}
	mesh := meleeWeaponMeshes.get(weaponBodyModels[a.weapon], buildMeleeWeaponMesh)
	r.drawCameraVolume(dst, ox+w*.5+h*castBladeX, oy+h*(castOverlayPivot+castBladeY), h*.132, alpha, pose, shaderProgram("weapon_body.kage"), &r.weaponMaterialOpts, mesh, [3]int{255, 255, 255}, 0, true)
}

// castOverlayViewport frames the overlay: every part of it scales about one
// camera-space anchor and moves with the whole.
func (r *Renderer) castOverlayViewport(a buffFxAnim) (x, y, w, h float64) {
	fullW, fullH := float64(r.game.worldWidth()), float64(r.game.worldHeight())
	w, h = fullW*a.screenScale(), fullH*a.screenScale()
	x, y = (fullW-w)*.5, (fullH-h)*castOverlayPivot
	t, _ := a.objectPhase()
	switch castOverlayStyles[a.overlay].material {
	case castStyleTorchLight:
		// The model origin is the mouth of the torch: flame and metal rise together.
		lift := spellStep(0, .42, t) - .55*spellStep(.72, 1, t)
		x += h * (.076 - .044*lift)
		y += h * (.032 - .076*lift)
	case castStyleWizardEye:
		// The pair opens together, then rises above the party's sightline.
		y -= h * (.053 + .304*spellStep(.23, 1, t))
	}
	return x, y, w, h
}

func (r *Renderer) drawCastOverlayPass(dst *ebiten.Image, a buffFxAnim, pass float32) {
	x, y, w, h := r.castOverlayViewport(a)
	r.drawCastOverlayRegion(dst, a, pass, x, y, w, h)
}

// drawCastOverlayRegion runs the style's material over a w by h view at x, y,
// shading only the part it paints.
func (r *Renderer) drawCastOverlayRegion(dst *ebiten.Image, a buffFxAnim, pass float32, x, y, w, h float64) {
	s := &r.castOverlay
	if s.opts.Uniforms == nil {
		s.opts.Uniforms = map[string]any{"Phase": s.phase[:], "Style": s.style[:], "Viewport": s.viewport[:], "Center": s.center[:], "Blade": s.blade[:], "Pass": s.pass[:]}
		s.blade = [3]float32{castBladeX, castBladeY, castBladeLean}
	}
	s.phase[0] = float32(a.age) / float32(a.lifetime)
	s.pass[0] = pass
	style := castOverlayStyles[a.overlay]
	s.style[0] = float32(style.material)
	if style.material == castStyleBeacon && a.binding {
		s.style[0] = castStyleBeaconBind
	}
	cx, cy := x+w*.5, y+h*castOverlayPivot
	if style.program == castCards {
		cy = y + h*.5
	}
	s.viewport = [2]float32{float32(w), float32(h)}
	s.center = [2]float32{float32(cx), float32(cy)}
	s.opts.Images[0] = r.ensureFireNoise()
	x0, y0, x1, y1 := x, y, x+w, y+h
	b := style.bounds
	if b.half > 0 {
		x0, x1 = cx-b.half*h, cx+b.half*h
	}
	if b.bottom > b.top {
		y0, y1 = cy+b.top*h, cy+b.bottom*h
	}
	for i, p := range [4][2]float64{{x0, y0}, {x1, y0}, {x0, y1}, {x1, y1}} {
		s.vertices[i] = ebiten.Vertex{DstX: float32(p[0]), DstY: float32(p[1]), ColorR: 1, ColorG: 1, ColorB: 1, ColorA: 1}
	}
	// dst is the world view, a party card or the UI above the strip. Nothing is
	// read back, and no intermediate image is made.
	dst.DrawTrianglesShader(s.vertices[:], castOverlayIndices[:], shaderProgram(castPrograms[style.program]), &s.opts)
}

var castOverlayIndices = [6]uint16{0, 1, 2, 1, 3, 2}

// drawCardSpell draws a cast on one recipient: a light in the card's existing
// effects layer, underneath its text and selection border, and the crest that
// grows out of the portrait above the strip.
func (r *Renderer) drawCardSpell(screen, card *ebiten.Image, a buffFxAnim, portrait layoutRect, panelX, top int) {
	scale := uiScaleOf(card)
	place := castOverlayStyles[a.overlay].card
	cx := float64(panelX+portrait.x) + float64(portrait.w)*.5
	x, y := float64(portrait.x), float64(portrait.y)
	w, h := float64(portrait.w), float64(portrait.h)
	if place == castCardHeart {
		// Keep the jewel square in the centre of the same opening.
		side := min(w, h)
		x, y = x+(w-side)*.5, y+(h-side)*.5
		w, h = side, side
	}
	r.drawCastOverlayRegion(card, a, castPassSingle, x*scale, y*scale, w*scale, h*scale)
	if place == castCardHeart {
		r.drawLifeLink(screen, a, cx, float64(top))
		return
	}
	if place == castCardPortrait {
		return
	}
	scale = uiScaleOf(screen)
	size := partyCardPanelNativeHeight * castCrestSize
	x, y = cx-size*.5, float64(top)-size
	if place == castCardCrest {
		x = max(0, x)
	}
	r.drawCastOverlayRegion(screen, a, castPassFront, x*scale, y*scale, size*scale, size*scale)
}

// castCrestSize is the side of a crest, in card heights.
const castCrestSize = 1.36

// The reservoir is a single point above the middle of the party strip.
// Each participating hero sends one pulse up and receives a second one back.
func (r *Renderer) drawLifeLink(dst *ebiten.Image, a buffFxAnim, x, y float64) {
	t, fade := a.objectPhase()
	if fade <= 0 {
		return
	}
	mid := float64(uiBounds(dst).Dx()) * .5
	b := r.hudMagicBatch(dst, t)
	defer b.flush()
	u := spellStep(0, .46, t) - spellStep(.52, .99, t)
	point := func(f float64) (float64, float64) {
		return x + (mid-x)*f, y - 4 - 108*f - 47*math.Sin(f*math.Pi)
	}
	for i := 0; i < 28; i++ {
		f := float64(i) / 28
		px, py := point(f)
		nx, ny := point(f + 1.0/28)
		strength := math.Exp(-math.Pow((f-u)*6, 2))
		b.line(fxThread, px, py, nx, ny, 5+4*strength, 0xff3355, fade*(.43+.54*strength), t, 0)
	}
	px, py := point(u)
	b.haze(px, py, 27, 0xff303a, fade*.85)
	b.spark(px, py, 14, 0xffe8bc, fade, t)
}
