package main

import (
	"cmp"
	"fmt"
	"reflect"
	"slices"
	"strconv"
	"strings"
	uitext "ugataima/assets/text"
	"ugataima/internal/config"
	"ugataima/internal/game"
	"ugataima/internal/world"
)

// Patch only edited fields, not the entire map (which may have comments,
// anchors and unrelated, deliberately explicit defaults).
func (d *overlayDocument) patchScene(raw []byte) ([]byte, error) {
	if d.state.FlowMaterial != d.saved.FlowMaterial {
		path := []string{"biomes", d.state.Settings.Biome, "flow_material"}
		current, present, err := overlayValueAt(raw, path)
		if err != nil {
			return nil, err
		}
		if !present {
			current = ""
		}
		if current != d.saved.FlowMaterial {
			return nil, fmt.Errorf("Water material for %s changed on disk; reload before saving", d.state.Settings.Biome)
		}
		if raw, err = overlayPatch(raw, path, d.state.FlowMaterial); err != nil {
			return nil, err
		}
	}
	next, err := overlayPatch(raw, []string{"maps", d.key, "adventure"}, d.state.Adventure)
	if err != nil {
		return nil, err
	}
	return patchOverlayFields(next, []string{"maps", d.key}, d.saved.Settings, d.state.Settings)
}

// A quest also owns placement data, patched independently of its objectives.
// Only write fields the inspector edited, including across saves and undo.
func patchOverlayFields(next []byte, path []string, before, after any) ([]byte, error) {
	var err error
	a, b := reflect.ValueOf(after), reflect.ValueOf(before)
	for i := range a.NumField() {
		val := a.Field(i).Interface()
		if reflect.DeepEqual(val, b.Field(i).Interface()) {
			continue
		}
		name, _, _ := strings.Cut(a.Type().Field(i).Tag.Get("yaml"), ",")
		if next, err = overlayPatch(next, append(path, name), val); err != nil {
			return nil, err
		}
	}
	return next, nil
}

func (v *viewer) validateSceneSettings(d *overlayDocument, data *world.MapData) error {
	m := &d.state.Settings
	if _, ok := (config.BiomeConfig{FlowMaterial: d.state.FlowMaterial}).FlowMaterialID(); !ok {
		return fmt.Errorf("Unknown water material %q", d.state.FlowMaterial)
	}
	// The YAML writer omits empty blocks. Never report an unfinished
	// reward as saved when the game would receive no encounter.
	if !reflect.DeepEqual(m.ClearEncounter, d.saved.Settings.ClearEncounter) && m.ClearEncounter != nil && overlayZero(m.ClearEncounter.Rewards) {
		return fmt.Errorf("Map-clear rewards: add a reward or remove the whole-map encounter")
	}
	if !reflect.DeepEqual(m.ClearEncounters, d.saved.Settings.ClearEncounters) {
		for i, group := range m.ClearEncounters {
			if overlayZero(group.Rewards) {
				return fmt.Errorf("Map-clear rewards: add a reward or remove group %d", i+1)
			}
		}
	}
	if a := m.Duel; a != nil {
		if err := cmp.Or(v.duelTile(data, a.PartyTile, a.ChampionTile), v.duelTile(data, a.ChampionTile, a.PartyTile)); err != nil {
			return fmt.Errorf("Duel: %w", err)
		}
	}
	if m.SkyTexture != d.saved.Settings.SkyTexture || m.Ceiling != nil && d.saved.Settings.Ceiling == nil {
		if err := game.ValidateEditorSky(d.key, m); err != nil {
			return err
		}
	}
	if c := m.Ceiling; c != nil {
		if err := c.Validate(data.Width, data.Height); err != nil {
			return err
		}
	}
	if c := m.CanopyShade; c != nil {
		if err := c.Validate(); err != nil {
			return err
		}
	}
	return nil
}

func groundAppearance(e *config.EnvironmentEffect) []overlayField {
	style := ""
	if e.Visual != nil {
		style = e.Visual.Style
	}
	f := overlayString("Ground style", &style, "None: normal school effect. Transfers also need a landing marker.", append([]string{""}, config.GroundStyles(e.Kind)...)...)
	f.apply = func(s string) error {
		if s == "" {
			e.Visual = nil
			return nil
		}
		n := &config.GroundVisual{Style: s}
		if n.Material() == 0 || !n.FitsKind(e.Kind) {
			return fmt.Errorf("Select a compatible style")
		}
		if config.GroundStyleTraits(n.Material()).Tinted {
			n.Color = &[3]int{255, 255, 255}
			if e.Visual != nil && e.Visual.Color != nil {
				n.Color = e.Visual.Color
			}
		}
		e.Visual = n
		return nil
	}
	out := []overlayField{overlayHeading("Appearance"), f}
	if e.Visual != nil {
		if rgb := e.Visual.Color; rgb != nil {
			out = append(out, overlayRGB("Ground RGB", rgb, "Visible red, green, blue channels, 0 to 255."))
		} else {
			out = append(out, overlayNote("This material has fixed colors."))
		}
	}
	return out
}

var sceneTitle = map[string]string{"environment": "Light, sky and ceiling", "water": "Water bodies", "crossings": "Crossing surfaces", "duels": "Duel positions", "victory": "Map-clear rewards"}

func (v *viewer) sceneLinks(d *overlayDocument) []overlayField {
	m := &d.state.Settings
	out := []overlayField{overlayHeading("Map settings")}
	link := func(key, summary string) {
		out = append(out, overlayNavigate(sceneTitle[key], summary, "Edit "+strings.ToLower(sceneTitle[key])+" on this map.", func() { v.overlaySelect(key, 0) }))
	}
	link("environment", "Ambient light, fixtures and shade")
	link("water", d.waterView().summary())
	duel := "Not configured"
	if m.Duel != nil {
		duel = fmt.Sprintf("Party %v   Champion %v", m.Duel.PartyTile, m.Duel.ChampionTile)
	}
	link("duels", duel)
	n := len(m.ClearEncounters)
	summary := fmt.Sprintf("Monster groups: %d", n)
	if m.WholeMapClear() != nil {
		summary = "All monsters on this map"
	}
	link("victory", summary)
	return out
}

func (v *viewer) sceneFields(d *overlayDocument) []overlayField {
	out := []overlayField{overlayAction("< Map rules", "Back to this map's settings.", func() { v.overlaySelect("settings", 0) })}
	switch v.overlay.section {
	case "environment":
		return append(out, v.environmentFields(d)...)
	case "water":
		return append(out, v.waterFields(d)...)
	case "duels":
		return append(out, v.duelFields(d)...)
	case "victory":
		return append(out, v.victoryFields(d)...)
	}
	return nil
}

// A compound inspector edit is one undo step.
func (d *overlayDocument) change(label, help string, apply func()) overlayField {
	return overlayAction(label, help, func() { d.checkpoint(); apply() })
}
func (v *viewer) environmentFields(d *overlayDocument) []overlayField {
	m := &d.state.Settings
	torch := overlayBool("Wall fixtures", &m.WallTorches, "Lights at inner corners. Disabling them clears the style.")
	set := torch.apply
	torch.apply = func(s string) error {
		if s == "No" {
			m.WallTorchStyle = ""
		}
		return set(s)
	}
	out := []overlayField{overlayHeading("Light and sky"), overlayString("Sky panorama", &m.SkyTexture, "Day and night pairs enable outdoor lighting. Use an indoor sky with ceilings.", v.overlayCatalog("skies")...),
		overlayFloat("Ambient light", &m.AmbientLight, "Indoor brightness. 0 uses normal daylight. Outdoor maps follow the clock."),
		overlayRGB("Sky RGB", &m.SkyColor, "Red, green, blue. Each from 0 to 255."), overlayRGB("Floor RGB", &m.DefaultFloorColor, "Base floor color."), torch}
	if m.WallTorches {
		out = append(out, overlayString("Fixture style", &m.WallTorchStyle, "None: use the default torch.", append([]string{""}, config.WallTorchStyles()...)...))
	}
	out = append(out, overlayHeading("Ceiling"))
	style := ""
	if m.Ceiling != nil {
		style = m.Ceiling.Style
	}
	ceiling := overlayString("Ceiling style", &style, "None removes the ceiling. Changing material clears incompatible lights and formations.", append([]string{""}, config.CeilingStyles()...)...)
	ceiling.apply = func(s string) error {
		if s == "" {
			m.Ceiling = nil
			return nil
		}
		if m.Ceiling == nil {
			m.Ceiling = &config.CeilingConfig{Center: &[2]float64{float64(d.state.Data.Width) / 2, float64(d.state.Data.Height) / 2}}
		}
		c := m.Ceiling
		c.Style = s
		if !c.SupportsLight() {
			c.Light = nil
		}
		if c.Material() != config.CeilingLava {
			c.Stalactites = nil
		}
		return nil
	}
	out = append(out, ceiling)
	if c := m.Ceiling; c != nil {
		coord := func(name string, at *[2]float64) overlayField {
			return overlayNumbers(name, []*float64{&at[0], &at[1]}, "Column, row in map tiles. Fractional positions supported.", 0, float64(max(d.state.Data.Width, d.state.Data.Height)))
		}
		if c.Center != nil {
			out = append(out, coord("Center", c.Center))
		}
		if c.SupportsLight() && c.Center != nil {
			if c.Light == nil {
				out = append(out, d.change("+ Light shaft", "Start at the center.", func() { point := *c.Center; c.Light = &point }))
			} else {
				out = append(out, coord("Light shaft", c.Light), d.change("Remove light shaft", "Keep the ceiling.", func() { c.Light = nil }))
			}
		}
		if c.Material() == config.CeilingLava {
			out = append(out, d.change("+ Stalactites", "Add a formation, then set its location.", func() { c.Stalactites = append(c.Stalactites, [3]int{0, 0, 1}) }))
			for i := range c.Stalactites {
				out = append(out, overlayIntTuple(fmt.Sprintf("Formation %d", i+1), c.Stalactites[i][:], "Column, row, points (1 to 3)."), d.change(fmt.Sprintf("Remove formation %d", i+1), "Remove only this formation.", func() { c.Stalactites = slices.Delete(c.Stalactites, i, i+1) }))
			}
		}
	}
	out = append(out, overlayHeading("Canopy shade"))
	if c := m.CanopyShade; c == nil {
		out = append(out, d.change("+ Canopy shade", "Reduce light under dense trees.", func() { m.CanopyShade = &config.MapCanopyShadeConfig{MinAmbient: 0.5} }))
	} else {
		usual := config.MapCanopyShadeConfig{}.Effective()
		out = append(out, overlaySignedFloat("Minimum light", &c.MinAmbient, "Fraction of ambient light under full shade. Between 0 and 1.", 0, 1), overlayFloat("Radius (tiles)", &c.RadiusTiles, fmt.Sprintf("Search radius. 0 uses %g.", usual.RadiusTiles)), overlayInt("Start density", &c.StartDensity, fmt.Sprintf("Tree count where shade starts. 0 uses %d.", usual.StartDensity)), overlayInt("Full density", &c.FullDensity, fmt.Sprintf("Tree count where shade is strongest. 0 uses %d.", usual.FullDensity)), d.change("Remove canopy shade", "Restore uniform light.", func() { m.CanopyShade = nil }))
	}
	return v.objectSections(out)
}

func overlayIntTuple(label string, values []int, help string) overlayField {
	parts := make([]string, len(values))
	for i, n := range values {
		parts[i] = strconv.Itoa(n)
	}
	return overlayField{label: label, value: strings.Join(parts, ", "), help: help, apply: func(s string) error {
		fields := strings.FieldsFunc(s, func(r rune) bool { return r == ' ' || r == ',' })
		if len(fields) != len(values) {
			return fmt.Errorf("Enter %d whole numbers", len(values))
		}
		for i, f := range fields {
			n, err := strconv.Atoi(f)
			if err != nil || n < 0 {
				return fmt.Errorf("Enter non-negative whole numbers")
			}
			values[i] = n
		}
		return nil
	}}
}

func (v *viewer) waterFields(d *overlayDocument) []overlayField {
	m := &d.state.Settings
	wmap := d.waterView()
	note := "Click water to inspect. Gold: selected. Coral: unmarked. Diagonals connect."
	if wmap.unmarked > 0 {
		note = fmt.Sprintf("%d unmarked (coral). Mark one tile per body. Diagonals connect.", wmap.unmarked)
	}
	if len(wmap.sizes) <= 1 {
		note = "No water here. Paint water tiles in Maps, then mark each body here."
	}
	out := []overlayField{overlayNote(note)}
	if len(v.crossings(d)) > 0 {
		out = append(out, v.crossingLink(d, ""))
	}
	out = append(out, overlayString("Inland material / biome: "+m.Biome, &d.state.FlowMaterial, "Applies to all maps of this biome. None uses the default; seas are separate.", config.FlowMaterialNames()...),
		overlayAction("+ Mark water on map", "Click one water tile, then choose its kind.", func() { v.overlay.tool = "water-add" }))
	for i := range m.WaterBodies {
		w := &m.WaterBodies[i]
		start := len(out)
		n := fmt.Sprintf("Water %d", i+1)
		kind := overlayString(n+" kind", (*string)(&w.Kind), "Lakes and seas have surf.", config.KindNames(config.WaterBodyKinds)...)
		kind.apply = func(value string) error {
			if w.SeabedLampsUntil != "" && !config.WaterBodyKind(value).SupportsSeabedLamps() {
				return fmt.Errorf("Set Seabed lamps until to None before changing the sea type")
			}
			w.Kind = config.WaterBodyKind(value)
			return nil
		}
		out = append(out, overlayHeading(fmt.Sprintf("%s  %s  /  %s  %v", n, w.Kind, uitext.Count(wmap.size(w.At), "tile", "tiles"), w.At)), kind,
			overlayField{kind: "water-preview", help: "Surface sample at the marker. Inland water inherits the biome material above. Seas use their own surface."},
			overlayBool(n+" original art", &w.OriginalSurface, "Use this body's floor art instead of animated water. Floor bridges are separate."))
		if w.OriginalSurface {
			out = append(out, overlayNote("Animated water, crossings and lamps are off here. Shore effects and settings stay."))
		}
		if w.Kind.SupportsSeabedLamps() {
			out = append(out, overlayString("Seabed lamps until", &w.SeabedLampsUntil, "Rows of teal lamps go dark when this quest is complete. None: no lamps.", v.overlayGateQuests("", w.SeabedLampsUntil)...))
		}
		out = append(out, overlayNavigate("Move marker", fmt.Sprint(w.At), "Click another water tile.", func() { v.overlay.pointIndex = i; v.overlay.tool = "water-move" }),
			d.change("Remove "+strings.ToLower(n), "Remove this marker, not the terrain.", func() { m.WaterBodies = slices.Delete(m.WaterBodies, i, i+1); v.overlay.fieldFocus = -1 }))
		for j := start; j < len(out); j++ {
			out[j].waterBody = i + 1
		}
	}
	return v.objectSections(out)
}
func (v *viewer) duelFields(d *overlayDocument) []overlayField {
	m := &d.state.Settings
	if m.Duel == nil {
		if v.overlayInOpenWorld(d.key) {
			return []overlayField{overlayNote("Duel staging requires a standalone map. This region is part of the open world.")}
		}
		return []overlayField{overlayNote("Choose two walkable starting tiles. Then add a duel action to an object."), overlayAction("+ Place duel on map", "Click the party tile, then the champion tile.", func() { v.overlay.tool = "duel-party" })}
	}
	a := m.Duel
	return []overlayField{overlayNote("Mint: party. Violet: champion. Select either to reposition it on the map."),
		overlayNavigate("Party tile", fmt.Sprint(a.PartyTile), "Click walkable ground.", func() { v.overlay.tool = "duel-party" }),
		overlayNavigate("Champion tile", fmt.Sprint(a.ChampionTile), "Click walkable ground.", func() { v.overlay.tool = "duel-champion" }),
		overlaySignedFloat("Facing (degrees)", &a.FacingDeg, "Party heading on arrival. 0 faces east.", -360, 360),
		d.change("Remove duel", "Remove duel actions from this map before saving.", func() { m.Duel = nil })}
}

// noDuelTile stands for the other side of a duel while only one is chosen.
var noDuelTile = [2]int{-1, -1}

// duelTile checks one side's starting tile against the ground and the other side.
func (v *viewer) duelTile(data *world.MapData, at, other [2]int) error {
	if !data.HasCell(at[0], at[1]) || !v.tileManager.IsWalkable(data.Tiles[at[1]][at[0]]) {
		return fmt.Errorf("Choose walkable ground, not %v", at)
	}
	if at == other {
		return fmt.Errorf("Choose a different tile for each side")
	}
	return nil
}

func (v *viewer) placeScenePoint(d *overlayDocument, at [2]int) {
	p, m := &v.overlay, &d.state.Settings
	data := d.state.Data
	if !data.HasCell(at[0], at[1]) {
		return
	}
	switch p.tool {
	case "water-add", "water-move":
		w := d.waterView()
		id := w.at(at)
		if id == 0 {
			d.err = "Choose water."
			return
		}
		if number := w.entries[id]; number > 0 && (p.tool == "water-add" || number != p.pointIndex+1) {
			d.err = fmt.Sprintf("This body already has marker %d. Choose unmarked water.", number)
			return
		}
		if p.tool == "water-add" {
			d.checkpoint()
			m.WaterBodies = append(m.WaterBodies, config.MapWaterBody{At: at, Kind: config.WaterBodyRiver})
			v.revealWater(d, len(m.WaterBodies))
		} else if i := p.pointIndex; i >= 0 && i < len(m.WaterBodies) {
			d.checkpoint()
			m.WaterBodies[i].At = at
			v.revealWater(d, i+1)
		}
	case "duel-party", "duel-champion":
		if m.Duel == nil && p.tool == "duel-party" {
			if err := v.duelTile(data, at, noDuelTile); err != nil {
				d.err = err.Error()
				return
			}
			p.anchor = at
			p.anchorSet = true
			p.tool = "duel-champion"
			d.err = ""
			return
		}
		if m.Duel == nil && !p.anchorSet {
			return
		}
		var duel config.MapDuelConfig
		if m.Duel != nil {
			duel = *m.Duel
		} else {
			duel.PartyTile = p.anchor
		}
		side, other := &duel.ChampionTile, duel.PartyTile
		if p.tool == "duel-party" {
			side, other = &duel.PartyTile, duel.ChampionTile
		}
		if err := v.duelTile(data, at, other); err != nil {
			d.err = err.Error()
			return
		}
		*side = at
		d.checkpoint()
		m.Duel = &duel
	}
	p.tool = ""
	p.anchorSet = false
}
