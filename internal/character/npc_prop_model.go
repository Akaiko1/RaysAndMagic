package character

import (
	"fmt"
	"math"
	"slices"
	"ugataima/internal/config"
	"ugataima/internal/strictyaml"

	"gopkg.in/yaml.v3"
)

// NPCPropModel is visual authoring only. Visited still owns consumption,
// rewards and persistence; animation never advances gameplay state.
type NPCPropModel struct {
	Dishes           int     `yaml:"-"` // derived from the site
	LightRadiusTiles float64 `yaml:"light_radius_tiles,omitempty"`
	LightIntensity   float64 `yaml:"light_intensity,omitempty"`
	Shape            string  `yaml:"shape"`
	Body             [3]int  `yaml:"body"`
	Trim             [3]int  `yaml:"trim"`
	YawDegrees       float64 `yaml:"yaw_degrees"`
	UseSeconds       float64 `yaml:"use_seconds,omitempty"`
}

const (
	propShapeReceiver  = "receiver"
	propShapeWideStand = "wide_stand"
	PropShapeShip      = "ship"
	PropShapeMonitors  = "monitors"
)

// AlwaysSolid: the shape has no flat form, so it is drawn as its model
// whatever the 3D props setting.
func (p *NPCPropModel) AlwaysSolid() bool { return npcPropShapeOf(p.Shape).use == propDevice }

// Overhead: the prop hangs over the party's head. It is looked at and never
// acted on, and whatever stands under it is drawn over it.
func (p *NPCPropModel) Overhead() bool { return p.Shape == PropShapeShip }

// Screens: its screens show the NPC's sprite, a sheet of pictures.
func (p *NPCPropModel) Screens() bool { return p.Shape == PropShapeMonitors }

// TakesSprite: the NPC needs a sprite, for its flat form or for its screens.
func (p *NPCPropModel) TakesSprite() bool { return !p.AlwaysSolid() || p.Screens() }

// UsedUp: using the prop once changes it for good, over UseSeconds.
func (p *NPCPropModel) UsedUp() bool {
	use := npcPropShapeOf(p.Shape).use
	return use == propOpened || use == propGathered
}

// Gathered: using the prop takes it away, so its NPC hides once visited.
func (p *NPCPropModel) Gathered() bool { return npcPropShapeOf(p.Shape).use == propGathered }

// Yaw is how the model is turned about its vertical axis, in radians.
func (p *NPCPropModel) Yaw() float64 { return p.YawDegrees * math.Pi / 180 }

// propUse is what using a prop does to it.
type propUse int

const (
	propOpened   propUse = iota // it stays as it was left: open boxes, a burnt-out fire
	propGathered                // it is taken away
	propReusable                // it keeps its flat form and can be used again
	propDevice                  // nothing: a device is not spent, and it has no flat form
)

// npcPropShape is a procedural prop and the NPC type it is for.
type npcPropShape struct {
	shape, npcType string
	use            propUse
	// front is the side of the map an unturned model looks to (mapSides), "" for
	// one that looks alike from all round.
	front string
}

// npcPropShapes: the first of a type is its usual one.
var npcPropShapes = []npcPropShape{
	{"crates", NPCTypeLootCrate, propOpened, ""},
	{"campfire", NPCTypeLootCrate, propOpened, ""},
	{"petals", NPCTypeLootCrate, propGathered, ""},
	{"thieves_guild", NPCTypeThievesGuild, propOpened, "n"},
	{NPCTypeSerpentPortal, NPCTypeSerpentPortal, propReusable, "s"},
	{"stand", NPCTypeEncounter, propDevice, ""},
	{"pond_dishes", NPCTypeEncounter, propDevice, ""},
	{"furled_parasol", NPCTypeEncounter, propDevice, ""},
	{propShapeWideStand, NPCTypeEncounter, propDevice, ""},
	{propShapeReceiver, NPCTypeEncounter, propDevice, ""},
	{PropShapeShip, NPCTypeEncounter, propDevice, ""},
	{"power_switch", NPCTypeEncounter, propDevice, "e"},
	{"reactor", NPCTypeEncounter, propDevice, ""},
	{"helm", NPCTypeEncounter, propDevice, "e"},
	{"bunk", NPCTypeEncounter, propDevice, "e"},
	{"war_table", NPCTypeEncounter, propDevice, ""},
	{"cargo", NPCTypeEncounter, propDevice, "e"},
	{"drone_rack", NPCTypeEncounter, propDevice, "e"},
	{"pylon", NPCTypeEncounter, propDevice, ""},
	{"capsule_armour", NPCTypeEncounter, propDevice, "e"},
	{"capsule_sapling", NPCTypeEncounter, propDevice, ""},
	{PropShapeMonitors, NPCTypeEncounter, propDevice, "e"},
	{"laser_gate", NPCTypeDoor, propDevice, ""},
}

func npcPropShapeOf(shape string) npcPropShape {
	for _, p := range npcPropShapes {
		if p.shape == shape {
			return p
		}
	}
	return npcPropShape{}
}

// IsNPCPropShape is the shared vocabulary for procedural props and their UI.
func IsNPCPropShape(shape string) bool { return npcPropShapeOf(shape).npcType != "" }

// NPCPropShapes lists the shapes an NPC of this type can stand as, the usual
// one first.
func NPCPropShapes(npcType string) (shapes []string) {
	for _, p := range npcPropShapes {
		if p.npcType == npcType {
			shapes = append(shapes, p.shape)
		}
	}
	return shapes
}

// OnlyRenderCategory is the one render_category a guild or an NPC with a 3D
// model can have, or "" for any other. A door without a model is
// ValidateDoorNPCs' to check.
func (n *NPCData) OnlyRenderCategory() string {
	switch {
	case n.PropModel != nil && n.Type == NPCTypeDoor:
		return "door"
	case n.Type == NPCTypeThievesGuild:
		return "landmark"
	case n.PropModel != nil:
		return "scenery"
	}
	return ""
}

// actedOn reports an NPC the party talks to, trades with or fights.
func (n *NPCData) actedOn() bool {
	return n.Dialogue != nil || n.TalkTag != "" || n.Encounter != nil || n.Trades() || len(n.Spells)+len(n.Training)+len(n.Summons) > 0
}

// PropShapes lists the shapes this NPC can stand as, the usual one first.
func (n *NPCData) PropShapes() []string {
	return slices.DeleteFunc(NPCPropShapes(n.Type), func(shape string) bool {
		return n.actedOn() && (&NPCPropModel{Shape: shape}).Overhead()
	})
}

func validateNPCPropModel(key string, npc *NPCData) error {
	if npc == nil || npc.PropModel == nil {
		return nil
	}
	p := npc.PropModel
	if !IsNPCPropShape(p.Shape) {
		return fmt.Errorf("NPC %q: unknown prop_model.shape %q", key, p.Shape)
	}
	category := npc.OnlyRenderCategory()
	if npcPropShapeOf(p.Shape).npcType != npc.Type || npc.RenderCategory != category || npc.GridSpanTiles != 0 {
		return fmt.Errorf("NPC %q: prop_model.shape %q needs type %q, render_category %q and no grid_span_tiles", key, p.Shape, npcPropShapeOf(p.Shape).npcType, category)
	}
	if npc.HideWhenVisited != p.Gathered() {
		return fmt.Errorf("NPC %q: prop_model.shape %q needs hide_when_visited %t", key, p.Shape, p.Gathered())
	}
	if p.Overhead() && npc.actedOn() {
		return fmt.Errorf("NPC %q: prop_model.shape %q hangs over the party's head, out of its reach: it takes no dialogue, trade, spells, training or fight", key, p.Shape)
	}
	if !p.UsedUp() {
		if p.UseSeconds != 0 {
			return fmt.Errorf("NPC %q: prop_model.use_seconds does not apply to shape %q", key, p.Shape)
		}
	} else if math.IsNaN(p.UseSeconds) || math.IsInf(p.UseSeconds, 0) || p.UseSeconds <= 0 {
		return fmt.Errorf("NPC %q: prop_model.use_seconds must be finite and positive, got %g", key, p.UseSeconds)
	}
	if math.IsNaN(p.YawDegrees) || math.IsInf(p.YawDegrees, 0) {
		return fmt.Errorf("NPC %q: prop_model.yaw_degrees must be finite", key)
	}
	if math.IsNaN(p.LightRadiusTiles) || math.IsInf(p.LightRadiusTiles, 0) || p.LightRadiusTiles < 0 || math.IsNaN(p.LightIntensity) || math.IsInf(p.LightIntensity, 0) || p.LightIntensity < 0 || p.LightIntensity > 1 || (p.LightRadiusTiles == 0) != (p.LightIntensity == 0) {
		return fmt.Errorf("NPC %q: prop_model light requires a finite positive radius in tiles and intensity in (0,1], or both zero", key)
	}
	for _, rgb := range [][3]int{p.Body, p.Trim} {
		if !config.IsRGB(rgb[:]) {
			return fmt.Errorf("NPC %q: prop_model colors must be RGB bytes", key)
		}
	}
	return nil
}

// Turnable reports whether a placement of the object can stand turned on its own,
// and whether only by quarters, as the tiles of a building do. A door lies across
// its doorway and a disguise leans on the tree beside it; a flat picture turns to
// the party by itself.
func (n *NPCData) Turnable() (ok, quarters bool) {
	if n.GridSpanTiles >= 2 {
		return true, true
	}
	return n.PropModel != nil && n.Type != NPCTypeDoor && (n.Site == nil || n.Site.Kind != SiteDisguise), false
}

// CheckTurn refuses a turn no placement of the object can stand in.
func (n *NPCData) CheckTurn(degrees float64) error {
	if degrees == 0 {
		return nil
	}
	ok, quarters := n.Turnable()
	switch {
	case !ok && n.PropModel != nil:
		return fmt.Errorf("what it stands by decides which way it faces")
	case !ok:
		return fmt.Errorf("only a 3D model or a building can be turned")
	case quarters && math.Mod(degrees, 90) != 0:
		return fmt.Errorf("a building turns by quarters: 90, 180 or 270")
	}
	return nil
}

// mapSides are the sides of a map in degrees clockwise from south.
var mapSides = map[string]float64{"s": 0, "w": 90, "n": 180, "e": 270}

// Front is where the object looks as its definition stands it, in degrees
// clockwise from the south of the map, and whether its look tells one side from
// another. A building that leans on a wall looks away from it instead.
func (n *NPCData) Front() (degrees float64, told bool) {
	if n.GridSpanTiles >= 2 {
		return mapSides[n.GridSpanDir] + 90, true // one that runs east looks south
	}
	if n.PropModel == nil {
		return 0, false
	}
	front := npcPropShapeOf(n.PropModel.Shape).front
	return mapSides[front] + n.PropModel.YawDegrees, front != ""
}

// Reorient turns what the NPC's definition authors along its map's axes: the run
// of a building's tiles by dir and the side a 3D model looks to by heading, in
// radians clockwise from the east of the map. A door's heading counts from its
// doorway, which the map has turned already.
func (npc *NPC) Reorient(dir func(string) string, heading func(float64) float64) {
	if npc.GridSpanTiles >= 2 {
		npc.GridSpanDir = dir(npc.GridSpanDir)
	}
	if npc.PropModel != nil && !IsDoor(npc) {
		turned := *npc.PropModel // the definition's own serves every placement
		front := math.Pi/2 + mapSides[npcPropShapeOf(turned.Shape).front]*math.Pi/180
		turned.YawDegrees = (heading(front+turned.Yaw()) - front) * 180 / math.Pi
		npc.PropModel = &turned
	}
}

// RGB zero is valid black; omission is not an authored color. Check presence
// and channel count during YAML decoding, leaving value ranges to validation.
func (p *NPCPropModel) UnmarshalYAML(node *yaml.Node) error {
	type plain NPCPropModel
	var value plain
	if err := strictyaml.DecodeNode(node, &value); err != nil {
		return err
	}
	var colors struct {
		Body *[]int `yaml:"body"`
		Trim *[]int `yaml:"trim"`
	}
	if err := node.Decode(&colors); err != nil {
		return err
	}
	for name, rgb := range map[string]*[]int{"body": colors.Body, "trim": colors.Trim} {
		if rgb == nil || len(*rgb) != 3 {
			return fmt.Errorf("prop_model.%s requires exactly three RGB channels", name)
		}
	}
	*p = NPCPropModel(value)
	return nil
}
