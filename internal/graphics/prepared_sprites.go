package graphics

import (
	"image"
	"path/filepath"
	"slices"
)

// Test-only: PreparedSprites lets a test binary prepare a static sprite once
// per colour-key setting instead of once per SpriteManager: every game a test
// builds loads the same interface art. Nil in the game.
var PreparedSprites interface {
	Get(key PreparedSpriteKey) (PreparedSprite, bool)
	Put(key PreparedSpriteKey, sprite PreparedSprite)
}

// PreparedSpriteKey is every input of a static sprite's preparation.
type PreparedSpriteKey struct {
	Path     string // absolute source path
	Name     string
	mask     bool
	colorKey preparedColorKey
}

type preparedColorKey struct {
	enabled, despill, full, edgeOnly bool
	r, g, b                          uint8
	tolerance, edgeRadius            int
}

// PreparedSprite is a static sprite's prepared pixels and hit metadata.
// Graphics copies it on both sides, so no two managers share pixels.
type PreparedSprite struct {
	cpu     *image.RGBA
	visible spriteVisibleFrameBounds
	alpha   *spriteAlphaMask
}

// Bytes is the memory its pixels and hit mask hold.
func (s PreparedSprite) Bytes() int {
	n := len(s.cpu.Pix)
	if s.alpha != nil {
		n += len(s.alpha.alpha)
	}
	return n
}

func (s PreparedSprite) clone() PreparedSprite {
	cpu := *s.cpu
	cpu.Pix = slices.Clone(s.cpu.Pix)
	s.cpu = &cpu
	if s.alpha != nil {
		alpha := *s.alpha
		alpha.alpha = slices.Clone(alpha.alpha)
		s.alpha = &alpha
	}
	return s
}

// decodeStaticSprite prepares a sprite for a synchronous static load, through
// PreparedSprites when a test installed it. A hit carries no source image:
// the commit reads it only when pixels or metadata are missing.
func (sm *SpriteManager) decodeStaticSprite(name string) PreparedSpriteResource {
	request := SpriteResourceRequest{Name: name}
	key, cacheable := sm.preparedSpriteKey(name)
	if !cacheable {
		return sm.decodePreparedResource(request)
	}
	if s, ok := PreparedSprites.Get(key); ok {
		s = s.clone()
		return PreparedSpriteResource{Request: request, Found: true, CPU: s.cpu, metadataReady: true, visible: s.visible, alpha: s.alpha}
	}
	prepared := sm.decodePreparedResource(request)
	if prepared.Found && prepared.metadataReady && prepared.CPU != nil {
		PreparedSprites.Put(key, PreparedSprite{cpu: prepared.CPU, visible: prepared.visible, alpha: prepared.alpha}.clone())
	}
	return prepared
}

// preparedSpriteKey keys a static sprite for PreparedSprites. Framed icons and
// their HUD aliases read content config, so they always prepare afresh.
func (sm *SpriteManager) preparedSpriteKey(name string) (PreparedSpriteKey, bool) {
	if PreparedSprites == nil {
		return PreparedSpriteKey{}, false
	}
	if _, framed := sm.iconFrames[name]; framed {
		return PreparedSpriteKey{}, false
	}
	if _, hud := sm.HUDIconBase(name); hud {
		return PreparedSpriteKey{}, false
	}
	rel := sm.spritePaths[name]
	if rel == "" {
		return PreparedSpriteKey{}, false
	}
	path, err := filepath.Abs(rel)
	if err != nil {
		return PreparedSpriteKey{}, false
	}
	family := spriteDespillFamily(name)
	return PreparedSpriteKey{
		Path: path,
		Name: name,
		mask: sm.keepsAlphaMask(name, false),
		colorKey: preparedColorKey{
			enabled: sm.keyEnabled, despill: sm.keyDespill,
			full: sm.keyFull[family], edgeOnly: sm.keyEdgeOnly[family],
			r: sm.keyR, g: sm.keyG, b: sm.keyB,
			tolerance: sm.keyTol, edgeRadius: sm.keyEdgeRadius,
		},
	}, true
}
