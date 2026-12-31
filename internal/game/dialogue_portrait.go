package game

import (
	"fmt"
	"image"
	"math"
	"os"

	"github.com/hajimehoshi/ebiten/v2"
	"ugataima/assets"
	"ugataima/internal/character"
	"ugataima/internal/graphics"
	"ugataima/internal/strictyaml"
)

// DialoguePortraitsPath names the portrait catalog in every message about it.
const DialoguePortraitsPath = "assets/dialogue_portraits.yaml"

type dialogueMotionConfig struct {
	Pace        dialoguePace               `yaml:",inline"`
	ReplyHoldMS int                        `yaml:"reply_hold_ms"`
	Portraits   map[string]speakerPortrait `yaml:"portraits"`
}

type speakerPortrait struct {
	Pace   dialoguePace   `yaml:",inline"`
	Looks  []dialogueLook `yaml:"looks"`
	Art    string         `yaml:"art"`
	Left   []float32      `yaml:"left"`
	Right  []float32      `yaml:"right"`
	Mouth  *mouthProfile  `yaml:"mouth"`
	Tilt   []float32      `yaml:"tilt"`
	Petals []float32      `yaml:"petals"`
	Water  []float32      `yaml:"water"`
	Lamp   []float32      `yaml:"lamp"`
	Clouds [][]float32    `yaml:"clouds"`
	Drift  float32        `yaml:"drift_px_per_s"`
	Leaves []float32      `yaml:"leaves"`
	Stars  []float32      `yaml:"stars"`
	Glint  []float32      `yaml:"glint"`
	Breeze []float32      `yaml:"breeze"`
}

type mouthProfile struct {
	Span  []float32 `yaml:"span"`
	Seam  []float32 `yaml:"seam"`
	Open  []float32 `yaml:"open"`
	Upper float32   `yaml:"upper"`
	Beak  bool      `yaml:"beak"`
}

func (p speakerPortrait) validate(height int) error {
	if !p.validLooks() {
		return fmt.Errorf("invalid speech pace, glance or blink timing")
	}
	if p.Art == "" || (p.Left == nil && p.Right == nil) != (p.Mouth == nil) {
		return fmt.Errorf("expected art and either a voice or a face with eyes and mouth")
	}
	if p.Lamp == nil && p.Petals == nil && len(p.Clouds) == 0 && p.Leaves == nil && p.Stars == nil && p.Water == nil {
		return fmt.Errorf("nothing moves in the background: mark a lamp, petals, clouds, leaves, stars or water")
	}
	h := float32(height)
	side := (512 - h/2) / 2
	for name, b := range map[string][]float32{"left": p.Left, "right": p.Right, "glint": p.Glint, "breeze": p.Breeze, "leaves": p.Leaves, "stars": p.Stars, "petals": p.Petals, "lamp": p.Lamp, "water": p.Water} {
		if b == nil {
			continue
		}
		if len(b) != 4 || !(b[2] > 0 && b[0] >= b[2] && b[0]+b[2] <= 512 && b[3] > 0 && b[1] >= b[3] && b[1]+b[3] <= h && b[0] >= side && b[0] < 512-side) {
			return fmt.Errorf("%s marker outside the portrait", name)
		}
	}
	// A tower or tree can divide visible sky into two separate strips.
	if len(p.Clouds) > 2 || (len(p.Clouds) == 0) != (p.Drift == 0) || !(math.Abs(float64(p.Drift)) <= 32) {
		return fmt.Errorf("expected one or two cloud strips with nonzero drift up to 32 px/s")
	}
	for _, r := range p.Clouds {
		if len(r) != 4 || !(r[0] >= 0 && r[2] <= 512 && r[1] >= 0 && r[3] <= h &&
			r[2]-r[0] >= 16 && r[3]-r[1] >= 8 && r[0] < 512-side && r[2] > side) {
			return fmt.Errorf("invalid cloud strip")
		}
	}
	m := p.Mouth
	if m == nil {
		if p.Tilt != nil {
			return fmt.Errorf("eye tilt without eyes")
		}
		return nil
	}
	if len(p.Tilt) != 2 || !(math.Abs(float64(p.Tilt[0])) <= 32 && math.Abs(float64(p.Tilt[1])) <= 32) {
		return fmt.Errorf("invalid eye tilt")
	}
	if len(m.Span) != 2 || !(side <= m.Span[0] && m.Span[0] < m.Span[1] && m.Span[1] <= 512-side) || len(m.Seam) != 13 || len(m.Open) != 5 ||
		!(m.Upper >= 0 && m.Upper <= 1) || m.Open[4] != 0 || (m.Open[0] > 0) != m.Beak {
		return fmt.Errorf("invalid mouth span, seam or articulation")
	}
	var gap float32
	for _, v := range m.Open {
		if !(v >= 0 && v <= 64) {
			return fmt.Errorf("invalid opening")
		}
		gap = max(gap, v)
	}
	for _, v := range m.Seam {
		if !(gap > 0 && v > gap && v+gap < h) {
			return fmt.Errorf("mouth outside painting or immobile")
		}
	}
	return nil
}

var dialogueMotion = func() dialogueMotionConfig {
	cfg, err := decodeDialogueMotion(assets.DialoguePortraitsYAML)
	if err != nil {
		panic(err)
	}
	return cfg
}()

func decodeDialogueMotion(data []byte) (dialogueMotionConfig, error) {
	var cfg dialogueMotionConfig
	if err := strictyaml.Decode(data, &cfg); err != nil {
		return cfg, fmt.Errorf("%s: %w", DialoguePortraitsPath, err)
	}
	if !cfg.Pace.valid() || cfg.ReplyHoldMS < 1 || cfg.ReplyHoldMS > 10000 || len(cfg.Portraits) == 0 {
		return cfg, fmt.Errorf("%s: invalid letters_per_second, pause_ms or reply_hold_ms, or no portraits", DialoguePortraitsPath)
	}
	for _, key := range sortedMapKeys(cfg.Portraits) {
		if err := cfg.Portraits[key].validate(1024); err != nil {
			return cfg, portraitError(key, err)
		}
	}
	return cfg, nil
}

func portraitError(key string, err error) error {
	return fmt.Errorf("%s: %s: %w", DialoguePortraitsPath, key, err)
}

// validateNPCPortraits requires a portrait of everyone who gives or settles an
// errand, and of a person who holds a quest's part: they talk in the portrait
// window. A painted face belongs to a person, nothing else moves its lips.
func validateNPCPortraits(npcs map[string]*character.NPCData) error {
	for _, key := range sortedMapKeys(npcs) {
		npc := npcs[key]
		if npc == nil || npc.Dialogue == nil {
			continue
		}
		person := npc.RenderCategory == "npc"
		p, painted := dialogueMotion.Portraits[key]
		if !painted {
			if npc.Type == character.NPCTypeQuestGiver || len(dialogueQuestChoices(npc.Dialogue)) > 0 || person && npc.Dialogue.HasAction(questPropAction) {
				return fmt.Errorf("NPC %q takes part in a quest and needs an entry in %s", key, DialoguePortraitsPath)
			}
			continue
		}
		if person != (p.Mouth != nil) {
			return fmt.Errorf("NPC %q: its entry in %s must mark eyes and a mouth for render_category npc, and only for it", key, DialoguePortraitsPath)
		}
	}
	return nil
}

// validatePortraitSpeakers requires a conversation of everyone in portraits.
// npcs is the whole catalog.
func validatePortraitSpeakers(portraits map[string]speakerPortrait, npcs map[string]*character.NPCData) error {
	for _, key := range sortedMapKeys(portraits) {
		if npc := npcs[key]; npc == nil || npc.Dialogue == nil {
			return portraitError(key, fmt.Errorf("no NPC of this key has a conversation"))
		}
	}
	return nil
}

// LoadDialoguePortraits reads the portraits and checks their paintings.
func LoadDialoguePortraits(sprites map[string]string) error {
	data, err := os.ReadFile(DialoguePortraitsPath)
	if err != nil {
		return err
	}
	cfg, err := decodeDialogueMotion(data)
	if err != nil {
		return err
	}
	if err := validatePortraitSpeakers(cfg.Portraits, character.NPCConfigInstance.NPCs); err != nil {
		return err
	}
	for _, key := range sortedMapKeys(cfg.Portraits) {
		p := cfg.Portraits[key]
		if sprites[p.Art] == "" {
			return portraitError(key, fmt.Errorf("no picture %q", p.Art))
		}
		size, _ := graphics.PNGSize(sprites[p.Art])
		// Source art may have extra paint beyond the sides of the 1:2 window.
		if size.X != 512 || size.Y > 1024 || size.Y < 768 {
			return portraitError(key, fmt.Errorf("%s.png is not 512 pixels wide and 768 to 1024 tall", p.Art))
		}
		if err := p.validate(size.Y); err != nil {
			return portraitError(key, err)
		}
	}
	dialogueMotion = cfg
	return nil
}

func (ui *UISystem) drawSpeakerPortrait(dst *ebiten.Image, dlg layoutRect) {
	g := ui.game
	ui.drawDialoguePortrait(dst, layoutRect{dlg.x, dlg.y, dlg.h / 2, dlg.h}, g.dialogNPC.Key, g.portraitTime, g.speech.jaw, g.speech.round)
}

func (ui *UISystem) drawDialoguePortrait(dst *ebiten.Image, box layoutRect, key string, seconds float64, jaw, round float32) {
	p, ok := dialogueMotion.Portraits[key]
	if !ok || ui.game.sprites == nil {
		return
	}
	art := ui.game.sprites.GetSprite(p.Art)
	if art == nil {
		return
	}
	area := uiPixelRect(dst, image.Rect(box.x, box.y, box.right(), box.bottom()))
	var op ebiten.DrawRectShaderOptions
	op.Images[0] = art
	size := art.Bounds().Size()
	op.GeoM.Scale(float64(area.Dx())/float64(size.X), float64(area.Dy())/float64(size.Y))
	op.GeoM.Translate(float64(area.Min.X), float64(area.Min.Y))
	marker := func(v []float32) []float32 {
		if len(v) == 0 {
			return []float32{0, 0, 0, 0}
		}
		return v
	}
	op.Uniforms = map[string]any{
		"Petals": marker(p.Petals), "Lamp": marker(p.Lamp), "Water": marker(p.Water),
		"Stars": marker(p.Stars), "Leaves": marker(p.Leaves),
		"Motion": []float32{round, jaw, float32(seconds)},
		"Left":   marker(p.Left), "Right": marker(p.Right),
		"Glint": marker(p.Glint), "Breeze": marker(p.Breeze),
	}
	if len(p.Clouds) != 0 {
		var sky [8]float32
		for i, strip := range p.Clouds {
			copy(sky[i*4:], strip)
		}
		op.Uniforms["Clouds"] = sky[:]
		op.Uniforms["Drift"] = p.Drift
	}
	if m := p.Mouth; m != nil {
		op.Uniforms["Shape"] = []float32{m.Span[0], m.Span[1], m.Upper, float32(boolInt(m.Beak))}
		op.Uniforms["Seam"] = m.Seam
		op.Uniforms["Opening"] = m.Open
		op.Uniforms["Tilt"] = p.Tilt
		op.Uniforms["Eyes"] = p.eyes(seconds)
	}
	dst.DrawRectShader(size.X, size.Y, shaderProgram("dialogue_portrait.kage"), &op)
}
