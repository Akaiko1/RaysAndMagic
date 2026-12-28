package config

import "strings"

// WaterBodyKind classifies one connected body of water tiles on a map.
type WaterBodyKind string

const (
	WaterBodyRiver  WaterBodyKind = "river"
	WaterBodyLake   WaterBodyKind = "lake"
	WaterBodySea    WaterBodyKind = "sea"
	WaterBodyPool   WaterBodyKind = "pool"
	WaterBodyStream WaterBodyKind = "stream"
)

// WaterBodyKinds is the closed set, in the order error messages list it.
var WaterBodyKinds = []WaterBodyKind{WaterBodyRiver, WaterBodyLake, WaterBodySea, WaterBodyPool, WaterBodyStream}

// Surf reports whether waves break on the bank: lakes and seas only.
func (k WaterBodyKind) Surf() bool {
	return k == WaterBodyLake || k == WaterBodySea
}

// SupportsCrossing reports which bodies can show a causeway or a stone
// on a water tile. Dry plank decks are independent of the water surface.
func (k WaterBodyKind) SupportsCrossing() bool {
	return k == WaterBodyRiver || k == WaterBodyLake
}

// SupportsSeabedLamps reports which bodies can carry rows of lamps on the floor.
func (k WaterBodyKind) SupportsSeabedLamps() bool { return k == WaterBodySea }

// WaterBodyKindList is the closed set as "river|lake|..." for messages.
func WaterBodyKindList() string {
	names := make([]string, len(WaterBodyKinds))
	for i, k := range WaterBodyKinds {
		names[i] = string(k)
	}
	return strings.Join(names, "|")
}

// The water shader reads these ids from each inland water cell.
// Biomes without a material use woodland water.
const (
	FlowWoodland byte = iota
	FlowAlpine
	FlowBasalt
	FlowRainforest
	FlowMasonry
	FlowOasis
	FlowBlossom
	FlowSeafloor
)

var flowMaterials = map[string]byte{
	"": FlowWoodland, "woodland": FlowWoodland, "alpine": FlowAlpine,
	"basalt": FlowBasalt, "rainforest": FlowRainforest, "masonry": FlowMasonry,
	"oasis": FlowOasis, "blossom": FlowBlossom, "seafloor": FlowSeafloor,
}

func (b BiomeConfig) FlowMaterialID() (byte, bool) {
	id, ok := flowMaterials[b.FlowMaterial]
	return id, ok
}

// MapWaterBody names one body by any of its cells (map-local tile).
type MapWaterBody struct {
	At               [2]int        `yaml:"at"`
	Kind             WaterBodyKind `yaml:"kind"`
	OriginalSurface  bool          `yaml:"original_surface,omitempty"`   // use the original floor art for this body
	SeabedLampsUntil string        `yaml:"seabed_lamps_until,omitempty"` // rows of Alien lights on the sea floor
}
