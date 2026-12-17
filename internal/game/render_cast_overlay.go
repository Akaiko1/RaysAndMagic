package game

import (
	"math"
	"ugataima/internal/mathutil"

	"github.com/hajimehoshi/ebiten/v2"
)

// Cast overlay styles: cast_overlay.kage and its advanced_*.kageinc branch on
// Style by these names (cast_styles.kageinc), and TestShaderConstantsMatchGo
// keeps the values equal.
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
)

// castNoMaterial is the style of an overlay drawn in magic materials
// (drawCombatOverlay), not by cast_overlay.kage.
const castNoMaterial = -1

// Cast overlay passes: around a weapon model the back half draws before it and
// the front half after it; every other overlay is one unsplit pass.
const (
	castPassBack   float32 = -1
	castPassSingle float32 = 0
	castPassFront  float32 = 1
)

// Shared dispatch for validation and rendering. Presentation only: no spell
// IDs or gameplay behavior.
type castOverlayStyle struct {
	seconds     float64  // Time in the autocast queue, 0 for castOverlaySeconds.
	tailSeconds float64  // Visual playback after release, independent of the autocast queue.
	material    int      // Style branch in cast_overlay.kage, a castStyle* id or castNoMaterial
	object      int      // camera-local mesh drawn with the pass, castNoObject for none
	passInside  bool     // the pass is painted inside the object's depth, between its back and front
	weapon      bool     // back and front flame passes wrap the cast_overlay_weapon model
	partyCards  bool     // drawn on each living hero's card instead of the view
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
	"inferno":               {material: castNoMaterial, tailSeconds: 2.27, contact: contactInferno},
	"shrapmetal":            {material: castNoMaterial, seconds: .79},
	"alien_contact":         {material: castNoMaterial, seconds: 1.17},
	"town_portal":           {material: castStyleTownPortal},
	"fire_aura":             {material: castStyleFireAura, weapon: true},
	"haste":                 {material: castStyleHaste, object: castHourglass},
	"shield":                {material: castStyleShield},
	"fate":                  {material: castStyleFate},
	"shared_life":           {material: castStyleSharedLife},
	"preservation":          {material: castStylePreservation, object: castWing, passInside: true},
	"regeneration":          {material: castStyleRegeneration, partyCards: true},
	"purify":                {material: castStylePurify},
	"protection_from_magic": {material: castStyleProtectionFromMagic},
	"dispel_magic":          {material: castNoMaterial},
	"celestial_armor":       {material: castStyleCelestialArmor, object: castCuirass},
	"vampiric_weapon":       {material: castStyleVampiricWeapon, weapon: true},
	"pain_reflection":       {material: castStylePainReflection},
}

type castOverlayRenderer struct {
	opts     ebiten.DrawTrianglesShaderOptions
	vertices [4]ebiten.Vertex
	phase    [1]float32
	style    [1]float32
	viewport [2]float32
	origin   [2]float32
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
	if r.drawCombatOverlay(dst, a) {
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
	angle := -math.Pi/2 + .10
	roll := .25 + math.Sin(t*math.Pi)*.50
	ca, sa, cr, sr := math.Cos(angle), math.Sin(angle), math.Cos(roll), math.Sin(roll)
	pose := volumeTransform{rotation: [3][3]float64{{ca, -cr * sa, sr * sa}, {sa, cr * ca, -sr * ca}, {0, sr, cr}}, uvY: 1}
	mesh := meleeWeaponMeshes.get(weaponBodyModels[a.weapon], buildMeleeWeaponMesh)
	r.drawCameraVolume(dst, ox+w*.5+h*.024, oy+h*.17, h*.132, alpha, pose, shaderProgram("weapon_body.kage"), &r.weaponMaterialOpts, mesh, [3]int{255, 255, 255}, 0, true)
}

// Every part of a cast object scales about the same camera-space anchor.
func (r *Renderer) castOverlayViewport(a buffFxAnim) (x, y, w, h float64) {
	fullW, fullH := float64(r.game.worldWidth()), float64(r.game.worldHeight())
	w, h = fullW*a.screenScale(), fullH*a.screenScale()
	return (fullW - w) * .5, (fullH - h) * .46, w, h
}

func (r *Renderer) drawCastOverlayPass(dst *ebiten.Image, a buffFxAnim, pass float32) {
	x, y, w, h := r.castOverlayViewport(a)
	r.drawCastOverlayRegion(dst, a, pass, x, y, w, h)
}

func (r *Renderer) drawCastOverlayRegion(dst *ebiten.Image, a buffFxAnim, pass float32, x, y, width, height float64) {
	s := &r.castOverlay
	if s.opts.Uniforms == nil {
		s.opts.Uniforms = map[string]any{"Phase": s.phase[:], "Style": s.style[:], "Viewport": s.viewport[:], "Origin": s.origin[:], "Pass": s.pass[:]}
	}
	w, h := float32(width), float32(height)
	s.phase[0] = float32(a.age) / float32(a.lifetime)
	s.pass[0] = pass
	style := castOverlayStyles[a.overlay]
	s.style[0] = float32(style.material)
	s.viewport = [2]float32{float32(w), float32(h)}
	s.origin = [2]float32{float32(x), float32(y)}
	s.opts.Images[0] = r.ensureFireNoise()
	x0, y0, x1, y1 := float32(0), float32(0), float32(w), float32(h)
	if style.weapon {
		// Match the flame's bounded domain instead of shading two full screens.
		x0, x1 = float32(w)*.5-float32(h)*.26, float32(w)*.5+float32(h)*.26
		y0, y1 = float32(h)*.06, float32(h)*.86
	}
	for i, p := range [4][2]float32{{x0, y0}, {x1, y0}, {x0, y1}, {x1, y1}} {
		s.vertices[i] = ebiten.Vertex{DstX: p[0] + float32(x), DstY: p[1] + float32(y), ColorR: 1, ColorG: 1, ColorB: 1, ColorA: 1}
	}
	// The cast flourish belongs to the party camera and stops at the world/HUD
	// boundary. It neither reads the screen back nor creates an intermediate image.
	dst.DrawTrianglesShader(s.vertices[:], castOverlayIndices[:], shaderProgram("cast_overlay.kage"), &s.opts)
}

var castOverlayIndices = [6]uint16{0, 1, 2, 1, 3, 2}
