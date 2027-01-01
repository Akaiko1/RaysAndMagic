package main

import (
	"fmt"
	"image"
	"image/color"
	"slices"

	uitext "ugataima/assets/text"
	"ugataima/internal/character"
	"ugataima/internal/config"
	"ugataima/internal/game"
	"ugataima/internal/graphics"
	"ugataima/internal/world"

	"github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/vector"
)

func (d *overlayDocument) wardAt(x, y int) int {
	return d.state.Adventure.WardIndexAt(x, y)
}

func (d *overlayDocument) oneUseObjectLabel(i int) string {
	s := d.state.Data.NPCSpawns[i]
	n := d.npc(s.NPCKey)
	if n == nil || !character.IsWalkUpPropType(n.Type) {
		return ""
	}
	verb := "Use"
	if n.Type == character.NPCTypeSpellLectern {
		verb = "Learn from"
	}
	return fmt.Sprintf("%s %s  (%d, %d)", verb, n.Name, s.X, s.Y)
}

// The list is per placement. A repeated library key is never a trigger ID.
func (d *overlayDocument) oneUseObjects(allow func(world.NPCSpawn) bool) ([]string, map[string]int) {
	var labels []string
	targets := map[string]int{}
	for i, s := range d.state.Data.NPCSpawns {
		if allow != nil && !allow(s) {
			continue
		}
		if label := d.oneUseObjectLabel(i); label != "" {
			labels = append(labels, label)
			targets[label] = i
		}
	}
	slices.Sort(labels)
	return labels, targets
}

func (v *viewer) overlayPickWard(d *overlayDocument, replace int) {
	labels, targets := d.oneUseObjects(func(s world.NPCSpawn) bool {
		j := d.wardAt(s.X, s.Y)
		return j < 0 || j == replace
	})
	if len(labels) == 0 {
		d.err = "Place a free lectern or loot object first with + Object."
		return
	}
	v.overlayChoose("Choose the object that breaks the ward", "Only a successful use breaks the ward. Select a particular placement, even if several share a name.", labels, func(label string) error {
		idx, ok := targets[label]
		if !ok {
			return fmt.Errorf("Select one placement")
		}
		v.overlaySetWard(d, idx, replace)
		return nil
	})
}

func (v *viewer) overlaySetWard(d *overlayDocument, object, replace int) {
	s := d.state.Data.NPCSpawns[object]
	d.checkpoint()
	a := &d.state.Adventure
	if replace < 0 {
		replace = len(a.Wards)
		a.Wards = append(a.Wards, config.ObjectWard{Name: uitext.Text("ui.ward_default_name"), Effect: config.WardEffects[0], Title: d.npc(s.NPCKey).Name, Warning: uitext.Text("ui.ward_default_warning"), Confirm: uitext.Text("ui.ward_default_confirm")})
	}
	a.Wards[replace].At = [2]int{s.X, s.Y}
	delete(v.overlay.collapsed, "wards")
	v.overlaySelect("ward", replace)
}

func (v *viewer) overlayWardFields(d *overlayDocument) []overlayField {
	i := v.overlay.selected
	wards := d.state.Adventure.Wards
	if i < 0 || i >= len(wards) {
		return nil
	}
	w := &wards[i]
	data := d.state.Data
	count := 0
	// Keep invalidated selections removable when map placements change.
	keys := slices.Clone(w.Guardians)
	claimed := make(map[string]bool)
	for _, ward := range wards {
		for _, key := range ward.Guardians {
			claimed[key] = true
		}
	}
	for _, m := range data.MonsterSpawns {
		if slices.Contains(w.Guardians, m.MonsterKey) {
			count++
		}
		if !claimed[m.MonsterKey] && world.CanGuardObject(m.MonsterKey) {
			claimed[m.MonsterKey] = true
			keys = append(keys, m.MonsterKey)
		}
	}
	slices.Sort(keys)
	source := "Missing object - choose another"
	if idx := data.WardPlacement(w); idx >= 0 {
		source = d.oneUseObjectLabel(idx)
	}
	fields := []overlayField{
		overlayNavigate("Break ward on", source, "Change the object. Cancelling or failing to learn keeps the ward intact.", func() { v.overlayPickWard(d, i) }),
		overlayList("Guardians on this map ("+uitext.Count(count, "spawn", "spawns")+")", &w.Guardians, "Every monster of these kinds whose home is this map, except summoned ones, keeps its usual patrol. Using the object ends their neutrality and invulnerability. They then detect the party normally.", keys),
		overlayString("Particle effect", &w.Effect, "Preview the same effect on both the object and its guardians.", config.WardEffects...),
		{kind: "ward-preview", help: "Live game shader. Gold marks the source, mint marks its guardians."},
		overlayString("Status name", &w.Name, "Appears on the object and the monster report."),
		overlayHeading("Before use"),
	}
	return append(fields, v.overlayIllustrationFields(&w.Title, &w.Illustration, &w.Quote, &w.Warning, &w.Confirm, func() { v.previewWardWindow(d, i) })...)
}

func (v *viewer) previewWardWindow(d *overlayDocument, i int) {
	w := d.state.Adventure.Wards[i]
	if v.gameSprites == nil {
		d.err = "Illustrations are unavailable."
		return
	}
	if err := game.ValidateWardPresentation([]config.ObjectWard{w}, v.cfg.Display.Fonts, v.gameSprites.HasSprite); err != nil {
		d.err = err.Error()
		return
	}
	v.overlay.modal = &overlayModal{preview: game.WardPreview(v.gameSprites, w)}
}

func (v *viewer) drawStoryArt(dst *ebiten.Image, name string, r rect) {
	if name == "" {
		game.DrawShadedText(dst, "Choose an illustration above.", r.x, r.y+8, overlayMuted)
		return
	}
	img, _ := v.iconImages.Get(name)
	if img == nil {
		return
	}
	width, height := float64(img.Bounds().Dx()), float64(img.Bounds().Dy())
	k := min(float64(r.w)/width, float64(r.h-12)/height)
	graphics.DrawImageScaled(dst, img, float64(r.x)+(float64(r.w)-width*k)/2, float64(r.y), width*k, height*k, nil)
}

var overlaySourceColor = color.RGBA{255, 196, 88, 255}

func (v *viewer) drawWardPreview(dst *ebiten.Image, d *overlayDocument, r rect) {
	area := image.Rect(r.x, r.y, r.x+r.w, r.y+r.h-6).Intersect(dst.Bounds())
	if area.Empty() {
		return
	}
	clip := dst.SubImage(area).(*ebiten.Image)
	drawFilledRect(clip, r.x, r.y, r.w, r.h-6, overlayInput)
	var pictures [2]*ebiten.Image
	labels := [2]string{"OBJECT", "GUARDIANS"}
	var effect string
	if v.overlay.section == "object" {
		site := d.npc(d.state.Data.NPCSpawns[v.overlay.selected].NPCKey).Site
		labels = [2]string{"TARGET", "GUARDIANS"}
		effect = site.Effect
		if q := v.overlayQuestDefs()[site.Quest]; q != nil && q.TargetMonster != "" {
			pictures[0] = v.paletteMonster(q.TargetMonster, false)
		}
		if site.Guard != "" {
			pictures[1] = v.paletteMonster(site.Guard, false)
		}
	} else {
		w := &d.state.Adventure.Wards[v.overlay.selected]
		effect = w.Effect
		if idx := d.state.Data.WardPlacement(w); idx >= 0 {
			pictures[0] = v.npcPicture(d.npc(d.state.Data.NPCSpawns[idx].NPCKey))
		}
		if len(w.Guardians) > 0 {
			pictures[1] = v.paletteMonster(w.Guardians[0], false)
		}
	}
	seconds := v.overlaySeconds()
	for i, img := range pictures {
		if img != nil {
			v.overlay.particles.Preview(clip, img, effect, float64(r.x+r.w*(2*i+1)/4), float64(r.y+94), 76, seconds+float64(i))
		}
	}
	for i, label := range labels {
		ink := overlaySourceColor
		if i == 1 {
			ink = overlayAccent
		}
		game.DrawShadedText(clip, label, r.x+r.w*(2*i+1)/4-game.ShadedTextWidth(label)/2, r.y+103, ink)
	}
}

func (v *viewer) drawWardLinks(clip *ebiten.Image, d *overlayDocument, l layout) {
	p := &v.overlay
	size := l.tileSize
	center := func(x, y int) (int, int) { return tileCenter(l.originX, l.originY, size, x, y) }
	for i, w := range d.state.Adventure.Wards {
		x, y := center(w.At[0], w.At[1])
		selected := p.section == "ward" && p.selected == i || p.section == "object" && p.selected == d.state.Data.WardPlacement(&w)
		if selected {
			for _, m := range d.state.Data.MonsterSpawns {
				if !slices.Contains(w.Guardians, m.MonsterKey) {
					continue
				}
				u, z := center(m.X, m.Y)
				vector.StrokeLine(clip, float32(x), float32(y), float32(u), float32(z), 1, overlayAccent, false)
				vector.StrokeCircle(clip, float32(u), float32(z), float32(max(5, size/2)), 2, overlayAccent, false)
			}
		}
		rad := max(5, size/2)
		drawRectBorder(clip, x-rad, y-rad, rad*2, rad*2, 2, overlaySourceColor)
	}
}
