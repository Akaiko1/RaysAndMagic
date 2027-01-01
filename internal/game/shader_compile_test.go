package game

import (
	"go/ast"
	"go/parser"
	"go/token"
	"image"
	"image/color"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"ugataima/internal/config"
	"ugataima/internal/shaders"

	"github.com/hajimehoshi/ebiten/v2"
)

// Kage sources compile at runtime, so a Go build can't catch shader syntax
// errors - the boot check runs here so a broken shader fails the suite first.
func TestKageShadersCompile(t *testing.T) {
	mask := "var Rows [" + strconv.Itoa(warningDiameter) + "]float"
	if !strings.Contains(shaders.Source("telegraph_floor.kage"), mask) {
		t.Errorf("telegraph floor needs %q", mask)
	}
	if err := LoadShaders(); err != nil {
		t.Error(err)
	}
}

// Arrays stay where FXC (the DirectX compiler) can address them: no
// function takes an array parameter, and no array or vector element is
// written at a computed index. Otherwise FXC must unroll every loop around
// the access and fails once the body is large (X3511); only the Windows
// release precompile and Windows players meet that compiler.
func TestShadersKeepArraysAddressable(t *testing.T) {
	write := regexp.MustCompile(`\b[A-Za-z_]\w*\s*\[\s*([^\]]+?)\s*\]\s*[-+*/]?=[^=]`)
	literal := regexp.MustCompile(`^\d+$`)
	param := regexp.MustCompile(`func\s+(\w+)\s*\(([^)]*)\)`)
	arrayType := regexp.MustCompile(`\[\s*\w+\s*\]\s*\w`)
	for _, name := range shaders.Names() {
		code := kageCode(name)
		for _, m := range write.FindAllStringSubmatch(code, -1) {
			if !literal.MatchString(m[1]) {
				t.Errorf("%s writes %q at a computed index", name, strings.TrimSpace(m[0]))
			}
		}
		for _, m := range param.FindAllStringSubmatch(code, -1) {
			if arrayType.MatchString(m[2]) {
				t.Errorf("%s: func %s takes an array parameter", name, m[1])
			}
		}
	}
}

// A shader branch on a Go-side id compares against a named const, never a
// bare number. Each branch variable lists the Go const blocks whose ids it
// reads (by one member's name): the shader declares every member of those
// blocks with its Go value, the variable is compared only with those names
// or with the same field of another value, a flag reader decodes only those
// names from it, it is never compared with a number or folded into
// arithmetic with one, and the values it meets are distinct. Every integer
// const a shader declares at top level repeats a Go constant, and a const
// block line the test cannot read fails.
// A value inserted into or appended to a Go iota list then fails here instead
// of recolouring later ids or drawing nothing.
func TestShaderConstantsMatchGo(t *testing.T) {
	goValues, goBlocks := goIntConsts(t)
	// Each flag reader decodes one bit of the named branch variable.
	flagReaders := map[string]string{"floorHasFlag": "a"}
	branches := map[string]map[string][]string{
		"telegraph_edge.kage":     {"fx": {"fxFlameStrip"}},
		"telegraph_floor.kage":    {"fx": {"fxFlameStrip"}, "shape": {"castLane"}},
		"ceiling.kage":            {"roof": {"CeilingGlass"}},
		"abyss.kage":              {"kind": {"AbyssForge"}},
		"sunshaft.kage":           {"roof": {"CeilingGlass"}},
		"weather.kage":            {"weather": {"WeatherCodeRain"}},
		"ground_edge.kage":        {"style": {"GroundWhirlpool"}},
		"ground_surface.kage":     {"style": {"GroundWhirlpool"}},
		"magic_floor.kage":        {"k": {"fxGlow"}},
		"magic_arcane.kage":       {"k": {"fxGlow"}},
		"magic_mind.kage":         {"k": {"fxGlow"}},
		"magic_motif.kage":        {"k": {"fxGlow"}},
		"magic_flame.kage":        {"k": {"fxGlow"}},
		"party_impact.kage":       {"k": {"fxGlow"}},
		"spell_body.kage":         {"kind": {"spellFireball"}},
		"spell_bolt.kage":         {"kind": {"spellFireball", "boltMaterialGauntlet"}},
		"weapon_body.kage":        {"material": {"meshMetal"}, "DepthStage": {"depthStageOff"}},
		"boss_relic.kage":         {"material": {"meshMetal"}},
		"gold_silver_swords.kage": {"material": {"meshMetal"}},
		"weapon_ribbon.kage":      {"material": {"weaponMetal"}},
		worldProgram:              {"mat": {"worldIron"}},
		worldShipProgram:          {"mat": {"worldIron"}, "look": {"fitPaint"}},
		"status_glyphs.kage":      {"kind": {"statusShapeDisc"}},
		"impact_material.kage":    {"kind": {"impactCloudHot"}, "marker": {"impactCloudHot"}},
		"actor_spell.kage":        {"style": {"actorSpellMindWeb"}},
		"collection_slot.kage":    {"Mode": {"collectionModeNiche"}},
		"bell_wraith.kage":        {"Mode": {"bellFXWhisper"}},
		"fallen_portrait.kage":    {"Mode": {"portraitAwake"}},
		"water.kage":              {"kind": {"waterDry"}, "material": {"FlowWoodland"}},
		portableFloor:             {"b": {"floorBlendHard"}, "a": {"floorOpenWater", "floorWaterGroupEdge", "floorSurfWater", "floorFrozenWater", "floorBlendBoundary", "floorBlendShore"}},
		"standee_trilinear.kage":  {"surface": {"standeeLayerNearSticker"}},
		"standee_sheet.kage":      {"surface": {"standeeLayerNearSticker"}},
		"cast_object.kage":        {"mat": {"castMatPlain"}},
		"zone_plume.kage":         {"look": {"firePlumeTongues"}},
		"element_shape.kage":      {"kind": {"ElementFire"}},
		"shift_mark.kage":         {"kind": {"markSun"}},
		"receiver_panel.kage":     {"i": {"ElementFire"}, "k": {"ElementFire"}},
		"schedule_disc.kage":      {"part": {"discPartRing"}, "state": {"plateShut"}, "mark": {"plateMarkNone"}},
	}
	for _, name := range castPrograms {
		branches[name] = map[string][]string{"Style": {"castStyleTownPortal"}, "Pass": {"castPassBack"}}
	}
	// Each program's castMaterial dispatches every style the table gives it;
	// a missing branch draws nothing. A bound waypoint swaps its id at draw time.
	programs := map[int]int{castStyleBeaconBind: castOverlayStyles["vvoid_beacon"].program}
	for _, style := range castOverlayStyles {
		programs[style.material] = style.program
	}
	for _, id := range goBlocks["castStyleTownPortal"] {
		program, used := programs[goValues[id]]
		if !used {
			t.Errorf("no cast overlay uses %s", id)
			continue
		}
		dispatch := regexp.MustCompile(`(?s)func castMaterial\(.*?\n}`).FindString(kageCode(castPrograms[program]))
		if !regexp.MustCompile(`Style\s*==\s*` + id + `\b`).MatchString(dispatch) {
			t.Errorf("%s: castMaterial has no %s branch", castPrograms[program], id)
		}
	}
	// Fractional constants a shader repeats from Go, one per line (the integer
	// reader above skips them).
	floats := map[string]map[string]float64{
		"abyss.kage": {"columnTop": columnTop, "columnReach": columnReach, "columnStep": columnStep, "columnClear": columnClear},
		"standee_volume.kage": {"standeeCoreShade": standeeCoreShade, "standeeCoreShadeFar": standeeCoreShadeFar,
			"standeeVolumeFilterAt": standeeVolumeFilterAt, "standeeVolumeBlendBase": standeeVolumeBlendBase, "standeeVolumeBlendSpan": standeeVolumeBlendSpan},
		"standee_sheet.kage": {"standeeSheetLayerBase": standeeSheetLayerBase, "standeeSheetLayerStep": standeeSheetLayerStep,
			"standeeSheetBlendBase": standeeSheetBlendBase, "standeeSheetBlendSpan": standeeSheetBlendSpan, "standeeTapSpan": standeeTapSpan,
			"standeeGrainDepth": standeeGrainDepth, "standeeGrainRate": standeeGrainRate},
		"standee_trilinear.kage": {"standeeStripBlendBase": standeeStripBlendBase, "standeeStripBlendSpan": standeeStripBlendSpan},
		worldProgram: {"coverShadeBase": coverShadeBase, "coverShadeSpan": coverShadeSpan,
			"worldWallDepthSlack": worldWallDepthSlack, "fireBoxBase": fireBoxBase, "fireBoxHalf": fireBoxHalf, "fireBoxTop": fireBoxTop},
		worldShipProgram:      {"laserRows": laserBars, "chartStep": chartStep},
		"ship_beam.kage":      {"beamFoot": beamFoot, "beamPool": beamPool},
		"receiver_panel.kage": {"receiverEdgeR": receiverEdgeR, "receiverBowlAt": receiverBowlAt, "receiverRimR": receiverRimR},
		"schedule_disc.kage":  {"boardHalf": boardHalf},
		"hover_disc.kage":     {"top": discTop, "foot": discFoot},
		"gate_sand.kage":      {"courseRise": courseRise, "courseInset": courseInset, "stairRise": stairRise},
		"gate_clock.kage":     {"dialHeight": dialHeight, "lampAcross": lampAcross, "lampDepth": lampDepth},
		"gate_solstice.kage": {"sunHeight": sunHeight, "sunFront": sunFront, "sunStep": sunStep, "jewelAcross": jewelAcross,
			"jewelLow": jewelLow, "jewelHigh": jewelHigh, "jewelFace": jewelFace, "railHigh": railHigh},
	}
	for name, consts := range floats {
		for id, want := range consts {
			m := regexp.MustCompile(`(?m)^const\s+` + id + `\s*=\s*(-?[\d.]+)\s*$`).FindStringSubmatch(kageCode(name))
			if m == nil {
				t.Errorf("%s does not declare const %s", name, id)
			} else if got, err := strconv.ParseFloat(m[1], 64); err != nil || got != want {
				t.Errorf("%s: const %s = %s, Go has %g", name, id, m[1], want)
			}
		}
	}
	// world_material.kageinc reads the packed cover layout for exactly the
	// materials worldProjectiveCover sends through appendCoverTriangle. Red
	// means something else to other materials.
	if cover := regexp.MustCompile(`if \(([^)]*)\) && color\.r < 0\. \{`).FindStringSubmatch(kageCode(worldProgram)); cover == nil {
		t.Error("world_material.kageinc: no cover layout branch")
	} else {
		var named, want []string
		term := regexp.MustCompile(`^mat == (\w+)$`)
		for _, s := range strings.Split(cover[1], "||") {
			if m := term.FindStringSubmatch(strings.TrimSpace(s)); m != nil {
				named = append(named, m[1])
			} else {
				t.Errorf("world_material.kageinc cover layout term %q is not mat == <material>", s)
			}
		}
		for _, id := range goBlocks["worldIron"] {
			if worldProjectiveCover(goValues[id]) {
				want = append(want, id)
			}
		}
		slices.Sort(named)
		slices.Sort(want)
		if len(want) == 0 || !slices.Equal(named, want) {
			t.Errorf("world_material.kageinc cover layout reads %v, worldProjectiveCover sends %v", named, want)
		}
	}
	for _, name := range shaders.Names() {
		source := shaders.Source(name)
		declared, unread := kageIntConsts(source)
		for _, line := range unread {
			t.Errorf("%s: const line %q is not an integer id the test can read", name, line)
		}
		for id, value := range declared {
			if want, ok := goValues[id]; !ok || want != value {
				t.Errorf("%s: const %s = %d does not repeat a Go constant (Go: %d, found: %v)", name, id, value, want, ok)
			}
		}
		code := kageCode(name)
		for branch, anchors := range branches[name] {
			family, seen := map[string]bool{}, map[int]string{}
			for _, anchor := range anchors {
				block, ok := goBlocks[anchor]
				if !ok {
					t.Fatalf("%s: no Go const %s", name, anchor)
				}
				for _, id := range block {
					family[id] = true
					if _, ok := declared[id]; !ok {
						t.Errorf("%s: %s reads %s, which the shader does not declare", name, branch, id)
					}
					if other, dup := seen[goValues[id]]; dup {
						t.Errorf("%s: %s meets %s and %s, both %d", name, branch, other, id, goValues[id])
					}
					seen[goValues[id]] = id
				}
			}
			v := regexp.QuoteMeta(branch)
			compare := `\s*(?:==|!=|<=?|>=?)\s*`
			for _, pattern := range []string{`\b` + v + compare + `([A-Za-z_]\w*(?:\.\w+)?|-?[\d.]+)`, `\b([A-Za-z_]\w*|[\d.]+)` + compare + v + `\b`} {
				for _, m := range regexp.MustCompile(pattern).FindAllStringSubmatch(code, -1) {
					if !family[m[1]] && !strings.HasSuffix(m[1], "."+branch) {
						t.Errorf("%s compares %s with %s, outside its ids", name, branch, m[1])
					}
				}
			}
			for reader, of := range flagReaders {
				if of != branch {
					continue
				}
				for _, m := range regexp.MustCompile(`\b`+reader+`\(\s*[^,()]+,\s*([A-Za-z_]\w*|-?[\d.]+)\s*\)`).FindAllStringSubmatch(code, -1) {
					if !family[m[1]] {
						t.Errorf("%s reads %s flag %s, outside its ids", name, branch, m[1])
					}
				}
			}
			if regexp.MustCompile(`\b` + v + `\s*[-+*/]\s*[\d.]|[\d.]\s*[-+*/]\s*` + v + `\b`).MatchString(code) {
				t.Errorf("%s folds %s into arithmetic with a bare number", name, branch)
			}
		}
	}
}

// kageCode is a shader's source without its comments.
func kageCode(name string) string {
	return regexp.MustCompile(`//[^\n]*`).ReplaceAllString(shaders.Source(name), "")
}

// goIntConsts evaluates the integer constants this package declares (integer
// literals, iota blocks with + - * and implicit repetition, and constants
// read before them) and maps each name to every name of its const declaration.
func goIntConsts(t *testing.T) (map[string]int, map[string][]string) {
	t.Helper()
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	// Authored abyss, ground and warning materials are shared with content
	// validation, the standee layer limit with the config, the elements with
	// the NPC props; the telegraph reach comes from the monster package.
	files = append([]string{filepath.Join("..", "monster", "telegraphed_attack.go"), filepath.Join("..", "config", "abyss.go"), filepath.Join("..", "config", "water_bodies.go"), filepath.Join("..", "config", "ground_visual.go"), filepath.Join("..", "config", "scenery.go"), filepath.Join("..", "config", "standee_layers.go"), filepath.Join("..", "character", "npc_element.go")}, files...)
	values, blocks := map[string]int{}, map[string][]string{}
	fset := token.NewFileSet()
	for _, file := range files {
		if strings.HasSuffix(file, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(fset, file, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, decl := range f.Decls {
			gen, ok := decl.(*ast.GenDecl)
			if !ok || gen.Tok != token.CONST {
				continue
			}
			var last ast.Expr
			var names []string
			for i, spec := range gen.Specs {
				vs := spec.(*ast.ValueSpec)
				if len(vs.Values) > 0 {
					last = vs.Values[0]
				}
				if v, ok := evalIntConst(last, i, values); ok && len(vs.Names) == 1 {
					values[vs.Names[0].Name] = v
					names = append(names, vs.Names[0].Name)
				}
			}
			for _, name := range names {
				blocks[name] = names
			}
		}
	}
	return values, blocks
}
func evalIntConst(e ast.Expr, iota int, known map[string]int) (int, bool) {
	switch x := e.(type) {
	case *ast.BasicLit:
		if x.Kind != token.INT {
			return 0, false
		}
		v, err := strconv.Atoi(x.Value)
		return v, err == nil
	case *ast.Ident:
		if x.Name == "iota" {
			return iota, true
		}
		v, ok := known[x.Name]
		return v, ok
	case *ast.SelectorExpr: // monster.MaxTelegraphRange
		v, ok := known[x.Sel.Name]
		return v, ok
	case *ast.ParenExpr:
		return evalIntConst(x.X, iota, known)
	case *ast.UnaryExpr:
		v, ok := evalIntConst(x.X, iota, known)
		return -v, ok && x.Op == token.SUB
	case *ast.BinaryExpr:
		a, okA := evalIntConst(x.X, iota, known)
		b, okB := evalIntConst(x.Y, iota, known)
		switch {
		case !okA || !okB:
		case x.Op == token.ADD:
			return a + b, true
		case x.Op == token.SUB:
			return a - b, true
		case x.Op == token.MUL:
			return a * b, true
		}
	}
	return 0, false
}

// kageIntConsts returns the integer constants a Kage source declares at top
// level, in const blocks or single const lines; a function's local const (a
// loop count) is not an id. A const block holds ids only, so any other entry
// there comes back unread. A single const line may be a tuning value.
func kageIntConsts(source string) (map[string]int, []string) {
	assignment := regexp.MustCompile(`^(?:const\s+)?([A-Za-z_]\w*)\s*=\s*(-?\d+)\s*(?://.*)?$`)
	opener := regexp.MustCompile(`^const\s*\(\s*(?://.*)?$`)
	out := map[string]int{}
	var unread []string
	inBlock := false
	for _, line := range strings.Split(source, "\n") {
		trimmed := strings.TrimSpace(line)
		switch {
		case opener.MatchString(line):
			inBlock = true
			continue
		case inBlock && line == ")":
			inBlock = false
			continue
		case inBlock && (trimmed == "" || strings.HasPrefix(trimmed, "//")):
			continue
		case !inBlock && !strings.HasPrefix(line, "const "):
			continue
		}
		if m := assignment.FindStringSubmatch(trimmed); m != nil {
			out[m[1]], _ = strconv.Atoi(m[2])
		} else if inBlock {
			unread = append(unread, trimmed)
		}
	}
	return out, unread
}

func TestWrapPanoramaOffsetBoundsLargeAngles(t *testing.T) {
	const width = 1774.0
	for _, offset := range []float64{-1e12 - 0.25, -width, -0.25, 0, width, 1e12 + 0.25} {
		got := wrapPanoramaOffset(offset, width)
		if got < 0 || got >= width {
			t.Fatalf("wrapPanoramaOffset(%g, %g) = %g, want [0,%g)", offset, width, got, width)
		}
	}
	if got := wrapPanoramaOffset(-0.25, width); math.Abs(got-(width-0.25)) > 1e-9 {
		t.Fatalf("negative wrap = %g, want %g", got, width-0.25)
	}
}

func TestSkyShaderWrapKeepsEveryColumnCovered(t *testing.T) {
	if os.Getenv("RAM_DEBUG_SIM") == "" {
		t.Skip("GPU readback requires the live Ebitengine debug-sim loop")
	}
	t.Chdir("../..")
	source, err := decodePNG("assets/sprites/sky/highlands_panorama_night.png")
	if err != nil {
		t.Fatal(err)
	}
	panorama := ebiten.NewImageFromImage(source)
	shader, err := ebiten.NewShader([]byte(shaders.Source("sky.kage")))
	if err != nil {
		t.Fatal(err)
	}

	const dstW, dstH = 1024, 384
	srcW, srcH := float32(panorama.Bounds().Dx()), float32(panorama.Bounds().Dy())
	srcSpan := float32(dstW) * srcH / dstH
	dst := ebiten.NewImage(dstW, dstH)
	pixels := make([]byte, 4*dstW*dstH)
	opts := &ebiten.DrawTrianglesShaderOptions{}
	opts.Images[0] = panorama

	// Exercise positive, negative and exact-boundary phases. The large values
	// also guard against a long unnormalised RT camera angle losing enough
	// float precision to expose the texture atlas between panorama repetitions.
	for _, center := range []float32{0, 0.25, srcW - 0.25, srcW, -srcW, 1e6 + 0.25, -1e6 - 0.25} {
		wrappedCenter := float32(wrapPanoramaOffset(float64(center), float64(srcW)))
		sx0, sx1 := wrappedCenter-srcSpan/2, wrappedCenter+srcSpan/2
		vertices := []ebiten.Vertex{
			{DstX: 0, DstY: 0, SrcX: sx0, SrcY: 0, ColorR: 1, ColorG: 1, ColorB: 1, ColorA: 1},
			{DstX: dstW, DstY: 0, SrcX: sx1, SrcY: 0, ColorR: 1, ColorG: 1, ColorB: 1, ColorA: 1},
			{DstX: 0, DstY: dstH, SrcX: sx0, SrcY: srcH, ColorR: 1, ColorG: 1, ColorB: 1, ColorA: 1},
			{DstX: dstW, DstY: dstH, SrcX: sx1, SrcY: srcH, ColorR: 1, ColorG: 1, ColorB: 1, ColorA: 1},
		}
		dst.Clear()
		dst.DrawTrianglesShader(vertices, quadIndices, shader, opts)
		dst.ReadPixels(pixels)
		for x := 0; x < dstW; x++ {
			var alphaSum, lumaSum int
			for y := 0; y < dstH; y++ {
				i := 4 * (y*dstW + x)
				alphaSum += int(pixels[i+3])
				lumaSum += 3*int(pixels[i]) + 6*int(pixels[i+1]) + int(pixels[i+2])
			}
			if alphaSum != 255*dstH {
				t.Fatalf("phase %.2f column %d alpha average %.2f: panorama wrap sampled outside its atlas region", center, x, float64(alphaSum)/dstH)
			}
			if avg := float64(lumaSum) / (10 * dstH); math.IsNaN(avg) || avg < 5 {
				t.Fatalf("phase %.2f column %d luma average %.2f: black panorama gap", center, x, avg)
			}
		}
	}
}

// Kage's pixel unit allows differently-sized images, but imageSrcNAt keeps
// image-0 pixel coordinates rather than scaling them to image N. Exercise the
// actual GPU path so a bad mapping cannot shrink a distant standee into the
// upper-left part of its quad (which also makes a floor-anchored token float).
func TestStandeeTrilinearShaderFillsOriginalQuad(t *testing.T) {
	if os.Getenv("RAM_DEBUG_SIM") == "" {
		t.Skip("GPU readback requires the live Ebitengine debug-sim loop")
	}
	shader, err := ebiten.NewShader([]byte(shaders.Source("standee_trilinear.kage")))
	if err != nil {
		t.Fatal(err)
	}
	level0 := ebiten.NewImage(8, 8)
	level1 := ebiten.NewImage(4, 4)
	level2 := ebiten.NewImage(2, 2)
	coreLevel := ebiten.NewImage(4, 4)
	level1.Fill(color.RGBA{R: 0xff, A: 0xff})
	level2.Fill(color.RGBA{B: 0xff, A: 0xff})
	coreLevel.Fill(color.RGBA{G: 0xff, A: 0xff})

	// The quad ends a row past the image both ways: its first and last rows
	// take a share of their pixels (TestStandeeGroundContact).
	vertices := []ebiten.Vertex{
		{DstX: 0, DstY: -1, SrcX: 0.5, SrcY: 0.5, ColorR: 1, ColorG: 1, ColorB: 1, ColorA: 1, Custom0: 0.5, Custom2: 1},
		{DstX: 8, DstY: -1, SrcX: 7.5, SrcY: 0.5, ColorR: 1, ColorG: 1, ColorB: 1, ColorA: 1, Custom0: 0.5, Custom2: 1},
		{DstX: 0, DstY: 9, SrcX: 0.5, SrcY: 7.5, ColorR: 1, ColorG: 1, ColorB: 1, ColorA: 1, Custom0: 0.5, Custom2: 1},
		{DstX: 8, DstY: 9, SrcX: 7.5, SrcY: 7.5, ColorR: 1, ColorG: 1, ColorB: 1, ColorA: 1, Custom0: 0.5, Custom2: 1},
	}
	dst := ebiten.NewImage(8, 8)
	opts := &ebiten.DrawTrianglesShaderOptions{}
	opts.Images[0] = level0
	opts.Images[1] = level1
	opts.Images[2] = level2
	opts.Images[3] = coreLevel
	dst.DrawTrianglesShader(vertices, quadIndices, shader, opts)

	for y := 0; y < 8; y++ {
		for x := 0; x < 8; x++ {
			got := color.RGBAModel.Convert(dst.At(x, y)).(color.RGBA)
			if got.A < 250 || got.R < 125 || got.R > 130 || got.B < 125 || got.B > 130 {
				t.Fatalf("pixel (%d,%d) = %#v; mip blend must fill the opaque 8x8 quad", x, y, got)
			}
		}
	}

	// Core shells use one tap from their prefiltered mip. Exercise its
	// differently-sized coordinate mapping across the complete destination too.
	for i := range vertices {
		vertices[i].Custom1 = 1
	}
	dst.Clear()
	dst.DrawTrianglesShader(vertices, quadIndices, shader, opts)
	for y := 0; y < 8; y++ {
		for x := 0; x < 8; x++ {
			got := color.RGBAModel.Convert(dst.At(x, y)).(color.RGBA)
			if got != (color.RGBA{G: 0xff, A: 0xff}) {
				t.Fatalf("core pixel (%d,%d) = %#v; selected mip must fill the opaque 8x8 quad", x, y, got)
			}
		}
	}

	// The far sticker blends the same adjacent mip levels as the near sticker.
	// Its level-space mapping must also cover the complete destination.
	for i := range vertices {
		vertices[i].Custom1 = 2
	}
	dst.Clear()
	dst.DrawTrianglesShader(vertices, quadIndices, shader, opts)
	for y := 0; y < 8; y++ {
		for x := 0; x < 8; x++ {
			got := color.RGBAModel.Convert(dst.At(x, y)).(color.RGBA)
			if got.A != 0xff || got.G != 0 || got.R < 125 || got.R > 130 || got.B < 125 || got.B > 130 {
				t.Fatalf("far-sticker pixel (%d,%d) = %#v; adjacent mip blend must fill the opaque 8x8 quad", x, y, got)
			}
		}
	}

	// At 1:1 or magnification the visible sticker bypasses mip sampling and
	// retains the authored base pixels.
	level0.Fill(color.RGBA{R: 0xff, G: 0xff, A: 0xff})
	for i := range vertices {
		vertices[i].Custom1 = 0
		vertices[i].Custom2 = 0
	}
	dst.Clear()
	dst.DrawTrianglesShader(vertices, quadIndices, shader, opts)
	for y := 0; y < 8; y++ {
		for x := 0; x < 8; x++ {
			got := color.RGBAModel.Convert(dst.At(x, y)).(color.RGBA)
			if got != (color.RGBA{R: 0xff, G: 0xff, A: 0xff}) {
				t.Fatalf("base pixel (%d,%d) = %#v; level 0 must fill the opaque 8x8 quad", x, y, got)
			}
		}
	}

	// Animation frames are non-zero-origin SubImages. Their level 0 must still
	// occupy the complete normalized mip image instead of retaining sheet-space
	// coordinates and being drawn outside it.
	sheet := ebiten.NewImage(12, 10)
	frame := sheet.SubImage(image.Rect(4, 2, 12, 10)).(*ebiten.Image)
	frame.Fill(color.RGBA{G: 0xff, A: 0xff})
	r := &Renderer{}
	chain := r.standeeMipChainFor(standeeMipKey{}, frame)
	for _, point := range []image.Point{image.Pt(0, 0), image.Pt(7, 7)} {
		got := color.RGBAModel.Convert(chain.levels[0].At(point.X, point.Y)).(color.RGBA)
		if got != (color.RGBA{G: 0xff, A: 0xff}) {
			t.Fatalf("normalized SubImage mip at %v = %#v; want opaque green", point, got)
		}
	}
}

func TestStandeeVolumeShaderPreservesLayersAndWallClip(t *testing.T) {
	if os.Getenv("RAM_DEBUG_SIM") == "" {
		t.Skip("GPU readback requires the live Ebitengine debug-sim loop")
	}
	shader, err := ebiten.NewShader([]byte(shaders.Source("standee_volume.kage")))
	if err != nil {
		t.Fatal(err)
	}

	sticker := ebiten.NewImage(8, 8)
	stickerMip := ebiten.NewImage(8, 8)
	stickerNextMip := ebiten.NewImage(8, 8)
	core := ebiten.NewImage(8, 8)
	sticker.Fill(color.RGBA{R: 0xff, A: 0xff})
	stickerMip.Fill(color.RGBA{R: 0xff, A: 0xff})
	stickerNextMip.Fill(color.RGBA{R: 0xff, A: 0xff})
	core.Fill(color.RGBA{G: 0xff, A: 0xff})

	// Horizon 2 deliberately differs from half the destination height. At
	// near depth 8 these invariants produce a face from y=-2 through y=6.
	// Far depth 10 is slightly smaller, just like a real thick slab.
	const heightScale = 64
	const bottomScale = 32
	vertices := []ebiten.Vertex{
		{DstX: 0, DstY: 0, SrcX: heightScale, SrcY: bottomScale, ColorR: 1, ColorG: 1.0 / 100, ColorB: 0, ColorA: 6 + standeeVolumeUnfiltered, Custom0: 0.1, Custom1: 0.125, Custom2: 0, Custom3: 0},
		{DstX: 8, DstY: 0, SrcX: heightScale, SrcY: bottomScale, ColorR: 1, ColorG: 1.0 / 100, ColorB: 0, ColorA: 6 + standeeVolumeUnfiltered, Custom0: 0.1, Custom1: 0.125, Custom2: 0.1, Custom3: 0.125},
		{DstX: 0, DstY: 8, SrcX: heightScale, SrcY: bottomScale, ColorR: 1, ColorG: 1.0 / 100, ColorB: 0, ColorA: 6 + standeeVolumeUnfiltered, Custom0: 0.1, Custom1: 0.125, Custom2: 0, Custom3: 0},
		{DstX: 8, DstY: 8, SrcX: heightScale, SrcY: bottomScale, ColorR: 1, ColorG: 1.0 / 100, ColorB: 0, ColorA: 6 + standeeVolumeUnfiltered, Custom0: 0.1, Custom1: 0.125, Custom2: 0.1, Custom3: 0.125},
	}
	opts := &ebiten.DrawTrianglesShaderOptions{Uniforms: map[string]any{"Horizon": float32(2)}}
	opts.Images[0] = sticker
	opts.Images[1] = stickerMip
	opts.Images[2] = stickerNextMip
	opts.Images[3] = core
	dst := ebiten.NewImage(8, 8)

	draw := func() []byte {
		dst.Clear()
		dst.DrawTrianglesShader(vertices, quadIndices, shader, opts)
		pixels := make([]byte, 8*8*4)
		dst.ReadPixels(pixels)
		return pixels
	}
	pixel := func(pixels []byte, x, y int) color.RGBA {
		i := (y*8 + x) * 4
		return color.RGBA{R: pixels[i], G: pixels[i+1], B: pixels[i+2], A: pixels[i+3]}
	}

	pixels := draw()
	if got := pixel(pixels, 4, 7); got.A != 0 {
		t.Fatalf("face ignored the authored horizon: bottom pixel = %#v", got)
	}
	if got := pixel(pixels, 4, 4); got.R < 250 || got.G != 0 || got.A < 250 {
		t.Fatalf("near sticker = %#v, want opaque red front face", got)
	}

	// A transparent sticker must reveal the virtual wooden shell stack rather
	// than flattening the standee to a single face.
	sticker.Clear()
	stickerMip.Clear()
	stickerNextMip.Clear()
	pixels = draw()
	if got := pixel(pixels, 4, 4); got.G < 150 || got.R != 0 || got.A < 250 {
		t.Fatalf("core shell = %#v, want visible opaque green volume", got)
	}

	// Exercise the full Go-validated capacity with translucent shells: opaque
	// shells would hide a shortened shader loop after its first iteration.
	core.Fill(color.RGBA{G: 16, A: 16})
	for i := range vertices {
		vertices[i].ColorA = float32(config.MaxStandeeCoreLayers) + standeeVolumeUnfiltered
	}
	pixels = draw()
	wantAlpha := 255 * (1 - math.Pow(1-16.0/255, config.MaxStandeeCoreLayers))
	// Row 3 lies clear of every layer's soft last row.
	if got := pixel(pixels, 4, 3); math.Abs(float64(got.A)-wantAlpha) > 1 {
		t.Fatalf("volume shader must composite all %d core layers: alpha=%d, want %.1f", config.MaxStandeeCoreLayers, got.A, wantAlpha)
	}
	core.Fill(color.RGBA{G: 0xff, A: 0xff})

	// A wall at depth 7 is in front of every slab layer. Its top at y=4 keeps
	// the canopy visible above it and clips the lower half, matching the general
	// per-surface standee path.
	sticker.Fill(color.RGBA{R: 0xff, A: 0xff})
	for i := range vertices {
		vertices[i].ColorG = 1.0 / 7
		vertices[i].ColorB = 4
	}
	pixels = draw()
	if got := pixel(pixels, 4, 2); got.R < 250 || got.A < 250 {
		t.Fatalf("canopy above wall = %#v, want visible sticker", got)
	}
	if got := pixel(pixels, 4, 6); got.A != 0 {
		t.Fatalf("slab below wall top = %#v, want transparent clipped pixel", got)
	}
}

// Tall surfaces need curved-diagonal subdivision as well as horizontal strips.
// This catches a visible texture-to-picking mismatch without a golden image.
func TestDirectPaniniMaterialCoordinatesMatchPicking(t *testing.T) {
	if os.Getenv("RAM_DEBUG_SIM") == "" {
		t.Skip("GPU")
	}
	source, err := os.ReadFile("../shaders/testdata/panini_coordinates.kage")
	if err != nil {
		t.Fatal(err)
	}
	var worst float64
	var problem error
	runOnDrawFrame(func(_ *ebiten.Image) {
		dst := ebiten.NewImage(1280, 720)
		defer dst.Deallocate()
		projection := newPaniniProjection(640, 390, 640/math.Tan(54*math.Pi/180), 1)
		var raster paniniRasterizer
		raster.configure(dst, projection)
		shader, err := ebiten.NewShader(source)
		if err != nil {
			problem = err
			return
		}
		defer shader.Deallocate()
		vertices := []ebiten.Vertex{{DstX: 0, DstY: 0, SrcX: 0, SrcY: 0}, {DstX: 1280, DstY: 0, SrcX: 1280, SrcY: 0}, {DstX: 0, DstY: 720, SrcX: 0, SrcY: 720}, {DstX: 1280, DstY: 720, SrcX: 1280, SrcY: 720}}
		previous := activeWorldRaster
		defer func() { activeWorldRaster = previous }()
		activeWorldRaster = &raster
		worldDrawTrianglesShader(dst, vertices, quadIndices, shader, nil)
		activeWorldRaster = previous
		px := make([]byte, 1280*720*4)
		dst.ReadPixels(px)
		worst = 0.0
		for y := 2; y < 718; y += 3 {
			for x := 2; x < 1278; x += 3 {
				sx, sy := projection.sourcePoint(float64(x)+.5, float64(y)+.5)
				i := (y*1280 + x) * 4
				for c, v := range []float64{sx, sy} {
					delta := math.Abs(float64(px[i+c])*16/255 - math.Mod(v, 16))
					delta = math.Min(delta, 16-delta)
					worst = max(worst, delta)
				}
			}
		}

	})
	if problem != nil {
		t.Fatal(problem)
	}
	if worst > .2 {
		t.Fatalf("rendered material differs from picking coordinates by %.3f pixels", worst)
	}
}

func TestPaniniDefersBlurWarmupUntilPerspectiveDraw(t *testing.T) {
	if os.Getenv("RAM_DEBUG_SIM") == "" {
		t.Skip("requires live GPU draw")
	}
	cfg := setupPreviewSandboxTest(t)
	t.Chdir("../..")
	p := fxPreviewForTest(t, cfg)
	g := p.g
	runOnDrawFrame(func(_ *ebiten.Image) {
		g.handleResize(image.Pt(1280, 720), image.Pt(1280, 720))
		dst := ebiten.NewImage(1280, 720)
		defer dst.Deallocate()
		g.combatPreferences.WideView = true
		g.turnBlurWarm = false
		g.gameLoop.drawExplorationScene(dst)
		if g.turnBlurWarm {
			t.Error("Panini consumed perspective blur warm-up")
		}
		g.combatPreferences.PaniniDisabled = true
		g.gameLoop.drawExplorationScene(dst)
		if !g.turnBlurWarm || g.turnBlurUniform == nil {
			t.Error("first idle perspective frame did not submit blur pipeline")
		}
	})
}
