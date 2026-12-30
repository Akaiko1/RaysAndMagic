package game

import (
	"fmt"
	"slices"
	"strings"

	"ugataima/internal/character"
	"ugataima/internal/config"
)

// npcRenderCat is the single enum describing HOW an NPC renders - the one
// source of truth for the engine draw dispatch (drawUnifiedNPCSprite) and the
// sprite-metric selection (NPCSpriteMetrics). PURELY about rendering: the
// editor palette classifies by the authored NPC `type:` instead (see
// character.NPCTypeOrder), never by render_category.
//
// The category is AUTHORED in YAML (NPC `render_category`, REQUIRED): every
// npcs.yaml consumer validates via ValidateNPCRenderCategories and fails fast
// on a missing or unknown value, so runtime code can trust it blindly.
//
// Frame ANIMATION is never a category: any sprite sheet (graphics.IsSpriteSheet)
// animates, whatever category it is in (selectAnimatedSpriteFrame). A category
// only decides pose, sizing floor and interaction semantics.
type npcRenderCat int

const (
	catNPC          npcRenderCat = iota // a person/figure: turns to face the party, keeps the readability pixel floor, "talk to"
	catWall                             // flush wall-mounted token (slides to the nearest solid neighbour)
	catDoor                             // doorway blocker: stands ACROSS the opening (yaw from the flanking walls); drawn + solid only while closed
	catLandmark                         // tall crossed monument standee (towers, gates, fountains)
	catWideLandmark                     // grid-aligned flat facade spanning grid_span_tiles (pyramid, clock tower)
	catScenery                          // scenery prop: showcase-spins in place, may recede small at range, "investigate"
	catInvisible                        // no sprite - a pure interaction/anchor point
)

// npcCatName is the canonical YAML value for each category (NPC render_category)
// and the reverse map used to parse it. Editing one keeps both in sync.
var npcCatName = map[npcRenderCat]string{
	catNPC:          "npc",
	catWall:         "wall_mounted",
	catDoor:         "door",
	catLandmark:     character.RenderLandmark,
	catWideLandmark: "wide_landmark",
	catScenery:      "scenery",
	catInvisible:    "invisible",
}

var npcCatByName = func() map[string]npcRenderCat {
	m := make(map[string]npcRenderCat, len(npcCatName))
	for c, n := range npcCatName {
		m[n] = c
	}
	return m
}()

// ValidNPCRenderCategories is the set of accepted render_category YAML values,
// for fail-fast content validation.
var ValidNPCRenderCategories = func() map[string]bool {
	m := make(map[string]bool, len(npcCatByName))
	for n := range npcCatByName {
		m[n] = true
	}
	return m
}()

// resolveNPCRenderCat parses an authored render_category. Content validation
// (ValidateNPCRenderCategories) rejects bad values at load, so an unknown one
// here means a code path bypassed it - fail loud, never guess a render class.
func resolveNPCRenderCat(renderCategory string) npcRenderCat {
	c, ok := npcCatByName[renderCategory]
	if !ok {
		panic(fmt.Sprintf("render_category %q was not validated at content load", renderCategory))
	}
	return c
}

// ValidateNPCRenderCategories fails on the first NPC whose render_category is
// missing or unknown. Every npcs.yaml consumer (game boot, map editor) runs it.
func ValidateNPCRenderCategories(npcs map[string]*character.NPCData) error {
	for _, key := range sortedMapKeys(npcs) {
		npc := npcs[key]
		if npc == nil || !ValidNPCRenderCategories[npc.RenderCategory] {
			got := ""
			if npc != nil {
				got = npc.RenderCategory
			}
			return fmt.Errorf("NPC %q has missing or unknown render_category %q (valid: npc|wall_mounted|landmark|wide_landmark|scenery|door|invisible)", key, got)
		}
	}
	return nil
}

// ValidateNPCVisualSizes keeps authored NPC/prop scale on the same quantized
// class table as monsters and tile standees, and gives each drawn one its art.
// Grid-span facades own their size, while invisible anchors have no visual size
// at all.
func ValidateNPCVisualSizes(npcs map[string]*character.NPCData, classes map[string]float64) error {
	var screens *character.NPCData // the monitors met so far
	for _, key := range sortedMapKeys(npcs) {
		npc := npcs[key]
		if npc == nil {
			continue
		}
		category, ok := npcCatByName[npc.RenderCategory]
		if !ok {
			continue // ValidateNPCRenderCategories owns the category error.
		}
		// The facade path and the category must agree, or one silently wins.
		if category == catWideLandmark && npc.GridSpanTiles < 2 {
			return fmt.Errorf("NPC %q is wide_landmark and requires grid_span_tiles >= 2", key)
		}
		if category != catWideLandmark && npc.GridSpanTiles != 0 {
			return fmt.Errorf("NPC %q sets grid_span_tiles but render_category %q is not wide_landmark", key, npc.RenderCategory)
		}
		if npc.WallBacked && category != catWideLandmark {
			return fmt.Errorf("NPC %q wall_backed requires wide_landmark", key)
		}
		if npc.FacadeModel != "" && !slices.Contains(FacadeModels(npc.GridSpanTiles), npc.FacadeModel) {
			return fmt.Errorf("NPC %q: facade_model %q requires a known model and grid_span_tiles %d", key, npc.FacadeModel, facadeModelTiles)
		}
		if s := npc.CrystalShimmer; s != nil {
			if category != catWideLandmark || s.IntervalSeconds <= 0 || s.DurationSeconds <= 0 || s.DurationSeconds > s.IntervalSeconds || len(s.Crystals) == 0 {
				return fmt.Errorf("NPC %q has invalid crystal_shimmer timing or category", key)
			}
			for _, c := range s.Crystals {
				for axis := range 2 {
					if c.Radius[axis] <= 0 || c.Center[axis]-c.Radius[axis] < 0 || c.Center[axis]+c.Radius[axis] > 1 {
						return fmt.Errorf("NPC %q crystal_shimmer extends outside its sprite", key)
					}
				}
				if !config.IsRGB(c.Color[:]) {
					return fmt.Errorf("NPC %q crystal_shimmer has invalid color", key)
				}
			}
		}
		if category == catInvisible {
			if npc.SizeClass != "" {
				return fmt.Errorf("NPC %q is invisible and must not set size_class", key)
			}
			continue
		}
		if npc.SizeClass == "" {
			return fmt.Errorf("NPC %q render_category %q requires size_class", key, npc.RenderCategory)
		}
		tiles, found := config.ResolveSizeClassTiles(classes, npc.SizeClass)
		if !found {
			return fmt.Errorf("NPC %q has unknown size_class %q", key, npc.SizeClass)
		}
		if npc.QuestPanel == character.QuestPanelPlates && npc.PropModel != nil {
			if top := discTopTiles(tiles); top >= eyeHeightTiles {
				return fmt.Errorf("NPC %q: at size_class %q its disc floats %.2f tiles up, and the party looks down on it from %.2f: use a smaller class", key, npc.SizeClass, top, eyeHeightTiles)
			}
		}
		if category == catNPC {
			if npc.SizeClass != config.SizeClassPerson {
				return fmt.Errorf("NPC %q is a person and must use size_class %q, got %q", key, config.SizeClassPerson, npc.SizeClass)
			}
		} else if !config.IsPropSizeClass(npc.SizeClass) {
			return fmt.Errorf("NPC %q render_category %q requires a prop size_class, got %q", key, npc.RenderCategory, npc.SizeClass)
		}
		if npc.Sprite == "" && (npc.PropModel == nil || npc.PropModel.TakesSprite()) {
			return fmt.Errorf("NPC %q render_category %q is drawn and needs a sprite", key, npc.RenderCategory)
		}
		if npc.PropModel != nil && npc.PropModel.Screens() {
			// The panel reaches from its tile's middle to the wall behind it.
			if tiles != 1 {
				return fmt.Errorf("NPC %q prop_model.shape %q needs a size_class one tile high, got %q", key, npc.PropModel.Shape, npc.SizeClass)
			}
			// The renderer holds the pictures of one sheet.
			if screens != nil && screens.Sprite != npc.Sprite {
				return fmt.Errorf("NPC %q shows sprite %q on its monitors while others show %q: all monitors share one", key, npc.Sprite, screens.Sprite)
			}
			screens = npc
		}
	}
	return nil
}

// npcRenderCatOf resolves the category for a live NPC (engine paths).
func npcRenderCatOf(npc *character.NPC) npcRenderCat {
	return resolveNPCRenderCat(npc.RenderCategory)
}

// npcIsPerson reports whether the NPC is a figure (a person you talk TO), as
// opposed to a prop/landmark/anchor you investigate. Driven by the authored
// render_category, so prompts can never disagree with what is drawn.
func npcIsPerson(npc *character.NPC) bool {
	return npcRenderCatOf(npc) == catNPC
}

// npcSpriteName resolves the base or visited sprite, with the default fallback.
// activityNPCSprite applies activity overrides to this result and supplies the
// displayed sprite for drawing, sizing and standee cache keys.
func npcSpriteName(npc *character.NPC) string {
	name := npc.Sprite
	if npc.Visited && npc.VisitedSprite != "" {
		name = npc.VisitedSprite
	}
	if name == "" {
		return "elf"
	}
	return strings.TrimSuffix(name, ".png")
}
