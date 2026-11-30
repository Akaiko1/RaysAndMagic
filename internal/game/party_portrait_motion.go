package game

import (
	"fmt"
	"maps"
	"math"
	"os"
	"slices"
	"strings"

	"ugataima/internal/character"
	"ugataima/internal/spritecatalog"
	"ugataima/internal/strictyaml"
)

// A hero's HUD portrait is layered: <hero>_hud_background behind one of
// <hero>_hud_<pose>. A hero with no layers keeps the flat <hero> portrait.
const (
	portraitLayerInfix    = "_hud_"
	portraitBackdropLayer = "background"
	portraitNeutralPose   = "neutral"
)

// portraitPoses is the closed set of poses a clip may name; neutral is the
// layer a portrait rests on.
var portraitPoses = []string{portraitNeutralPose, "blink", "alert", "glance", "ready", "strike", "recover", "flinch", "pain"}

// portraitLayerName is the sprite of a hero portrait's layer: its backdrop or
// one of portraitPoses.
func portraitLayerName(base, layer string) string {
	return base + portraitLayerInfix + layer
}

type portraitBeat struct {
	Pose string `yaml:"pose"`
	MS   int    `yaml:"ms"`
}

type portraitClip []portraitBeat

func (c portraitClip) duration() int {
	total := 0
	for _, beat := range c {
		total += beat.MS
	}
	return total
}

func (c portraitClip) poseAt(ms int) string {
	for _, beat := range c {
		if ms < beat.MS {
			return beat.Pose
		}
		ms -= beat.MS
	}
	return portraitNeutralPose
}

type portraitMotionCatalog struct {
	NearTiles float64 `yaml:"near_tiles"`
	// StaggerMS puts each party slot's loops this far behind the slot before.
	StaggerMS  int          `yaml:"stagger_ms"`
	Calm       portraitClip `yaml:"calm"`
	CloseEnemy portraitClip `yaml:"close_enemy"`
	Attack     portraitClip `yaml:"attack"`
	Hurt       portraitClip `yaml:"hurt"`
}

var portraitMotion portraitMotionCatalog

func LoadPartyPortraitMotion(path string) error {
	raw, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	var clips portraitMotionCatalog
	if err := strictyaml.Decode(raw, &clips); err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	if !(clips.NearTiles > 0) || math.IsInf(clips.NearTiles, 0) {
		return fmt.Errorf("%s: near_tiles must be finite and positive", path)
	}
	if clips.StaggerMS < 0 || clips.StaggerMS > 60000 {
		return fmt.Errorf("%s: stagger_ms must be 0..60000", path)
	}
	for name, clip := range map[string]portraitClip{"calm": clips.Calm, "close_enemy": clips.CloseEnemy, "attack": clips.Attack, "hurt": clips.Hurt} {
		if len(clip) == 0 {
			return fmt.Errorf("%s: empty %s clip", path, name)
		}
		for _, beat := range clip {
			if !slices.Contains(portraitPoses, beat.Pose) {
				return fmt.Errorf("%s: %s: pose %q must be one of %v", path, name, beat.Pose, portraitPoses)
			}
			if beat.MS < 1 || beat.MS > 60000 {
				return fmt.Errorf("%s: %s: pose duration must be 1..60000 ms", path, name)
			}
		}
	}
	sprites, _ := spritecatalog.BuildIndex()
	if err := clips.validateLayers(sprites); err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	portraitMotion = clips
	return nil
}

// validateLayers: a hero's HUD portrait is layered whole or not at all. One
// that ships any layer needs the backdrop, the neutral layer and every pose
// the clips play, or a card would show a cutout over an empty recess. sprites
// is the sprite index, by name.
func (c portraitMotionCatalog) validateLayers(sprites map[string]string) error {
	needed := map[string]bool{portraitBackdropLayer: true, portraitNeutralPose: true}
	for _, clip := range []portraitClip{c.Calm, c.CloseEnemy, c.Attack, c.Hurt} {
		for _, beat := range clip {
			needed[beat.Pose] = true
		}
	}
	heroes := map[string]bool{}
	for name := range sprites {
		base, layer, layered := strings.Cut(name, portraitLayerInfix)
		if layered && (layer == portraitBackdropLayer || slices.Contains(portraitPoses, layer)) {
			heroes[base] = true
		}
	}
	for _, hero := range slices.Sorted(maps.Keys(heroes)) {
		for _, layer := range slices.Sorted(maps.Keys(needed)) {
			if name := portraitLayerName(hero, layer); sprites[name] == "" {
				return fmt.Errorf("portrait %q is layered but has no %s.png under %s", hero, name, spritecatalog.Root)
			}
		}
	}
	return nil
}

// A slot can acquire a different hero at a tavern or after loading a save.
type heroPortraitMotion struct {
	hero                   *character.MMCharacter
	hp                     int
	attackUntil, hurtUntil int64
}

func (g *MMGame) portraitSlot(i int) *heroPortraitMotion {
	for len(g.portraitSlots) <= i {
		g.portraitSlots = append(g.portraitSlots, heroPortraitMotion{})
	}
	p := &g.portraitSlots[i]
	hero := g.party.Members[i]
	if p.hero != hero {
		*p = heroPortraitMotion{hero: hero, hp: hero.HitPoints}
	}
	return p
}

func (g *MMGame) portraitDeadline(c portraitClip) int64 {
	return g.uiFrameCount + int64(g.framesForSeconds(float64(c.duration())/1000))
}

func (g *MMGame) portraitAttack(hero *character.MMCharacter) {
	if g.party == nil || hero == nil {
		return
	}
	for i, m := range g.party.Members {
		if m == hero {
			g.portraitSlot(i).attackUntil = g.portraitDeadline(portraitMotion.Attack)
			return
		}
	}
}

// portraitHurt plays the hurt clip on a party slot's portrait.
func (g *MMGame) portraitHurt(i int) {
	p := g.portraitSlot(i)
	p.hurtUntil = g.portraitDeadline(portraitMotion.Hurt)
	p.hp = p.hero.HitPoints
}

// updatePortraitHealth plays the hurt clip for hit points lost outside a
// direct hit: poison, burning, spell backlash. An effect that moves life
// without hurting calls settlePortraitHealth.
func (g *MMGame) updatePortraitHealth() {
	if g.party == nil {
		return
	}
	for i, m := range g.party.Members {
		if m == nil {
			continue
		}
		p := g.portraitSlot(i)
		// A lowered maximum clamps hit points without hurting.
		if m.HitPoints < min(p.hp, m.MaxHitPoints) {
			p.hurtUntil = g.portraitDeadline(portraitMotion.Hurt)
		}
		p.hp = m.HitPoints
	}
}

// settlePortraitHealth takes the heroes' hit points as they stand, with no
// hurt clip: for an effect that moves life between heroes (life sharing).
func (g *MMGame) settlePortraitHealth() {
	if g.party == nil {
		return
	}
	for i, m := range g.party.Members {
		if m != nil {
			g.portraitSlot(i).hp = m.HitPoints
		}
	}
}

// portraitEnemyClose: the party's fight has a foe within near_tiles of it.
func (g *MMGame) portraitEnemyClose() bool {
	if g.camera == nil || g.world == nil || g.config == nil {
		return false
	}
	return g.partyTargetedWithin(portraitMotion.NearTiles)
}

// portraitStill: a hero who cannot act holds the plain portrait - down,
// stunned, asleep, paralyzed or turned to stone.
func portraitStill(hero *character.MMCharacter) bool {
	return !hero.CanUseCombatAction() || hero.HasCondition(character.ConditionAsleep) ||
		hero.HasCondition(character.ConditionParalyzed) || hero.HasCondition(character.ConditionStone)
}

// hudPortraitName is the portrait layer party slot i shows now: the pose its
// clip stands on, or base at rest and for a hero who cannot act.
func (g *MMGame) hudPortraitName(i int, enemyClose bool, base string) string {
	hero := g.party.Members[i]
	if portraitStill(hero) || len(portraitMotion.Calm) == 0 {
		return base
	}
	clip := portraitMotion.Calm
	if enemyClose {
		clip = portraitMotion.CloseEnemy
	}
	// Stagger ambient loops so the party does not blink in unison.
	elapsed := int(g.uiSeconds()*1000) + i*portraitMotion.StaggerMS
	if i < len(g.portraitSlots) && g.portraitSlots[i].hero == hero {
		p := g.portraitSlots[i]
		var until int64
		switch {
		case p.hurtUntil > g.uiFrameCount:
			clip, until = portraitMotion.Hurt, p.hurtUntil
		case p.attackUntil > g.uiFrameCount:
			clip, until = portraitMotion.Attack, p.attackUntil
		}
		if until != 0 {
			elapsed = max(0, clip.duration()-int((until-g.uiFrameCount)*1000/int64(g.tickRate())))
		}
	}
	pose := clip.poseAt(elapsed % clip.duration())
	if pose != portraitNeutralPose {
		if name := portraitLayerName(base, pose); g.sprites.HasSprite(name) {
			return name
		}
	}
	return base
}
