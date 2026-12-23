package main

import (
	"slices"
	"strings"
	"testing"
)

type stages = struct{ Vertex, Fragment string }

func collected(id string) shader {
	return shader{
		Source: "kage " + id, SourceID: strings.Repeat(id[:1], 26),
		GLSL: &stages{"v", "f"}, GLSLES: &stages{"v", "f"},
		MSL:  &struct{ Shader string }{"metal " + id},
		HLSL: &struct{ Vertex, Pixel string }{"vertex " + id, "pixel " + id},
	}
}

// A host keeps the binaries of a compiler it does not have, but only those
// the present sources and commands would give.
func TestKeepBinariesOnlyForTheSameInput(t *testing.T) {
	for _, tc := range []struct {
		name        string
		change      func(old *shader)
		metal, dxbc bool
	}{
		{"same input, built elsewhere", func(*shader) {}, true, true},
		{"another shader", func(old *shader) { old.SourceID = "other" }, false, false},
		{"another key", func(old *shader) { old.DXBCBuild.Key = "other" }, true, false},
		{"no key", func(old *shader) { old.MetalBuild = build{} }, false, true},
		{"empty library", func(old *shader) { old.Metal = nil }, false, true},
		{"one stage of two", func(old *shader) { old.DXBCPixel = nil }, true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			old := collected("a")
			old.Metal, old.DXBCVertex, old.DXBCPixel = []byte{1}, []byte{2}, []byte{3}
			for _, b := range backends {
				*b.built(&old) = build{b.key(&old), b.name + " compiler"}
			}
			old.MSL, old.HLSL = nil, nil // the archive leaves these sources out
			tc.change(&old)
			shaders := []shader{collected("a")}
			keepBinaries(shaders, []shader{old})
			got := shaders[0]
			if (len(got.Metal) == 1) != tc.metal || (got.MetalBuild.Compiler != "") != tc.metal {
				t.Errorf("Metal kept: %v, %+v", got.Metal, got.MetalBuild)
			}
			if (len(got.DXBCVertex) == 1 && len(got.DXBCPixel) == 1) != tc.dxbc || (got.DXBCBuild.Compiler != "") != tc.dxbc {
				t.Errorf("DirectX kept: %v %v, %+v", got.DXBCVertex, got.DXBCPixel, got.DXBCBuild)
			}
			for name, kept := range map[string]bool{"Metal": tc.metal, "DXBC": tc.dxbc} {
				if err := requireBinaries(shaders, []string{name}); (err == nil) != kept {
					t.Errorf("a release that needs %s: %v", name, err)
				}
			}
		})
	}
	if requireBinaries(nil, []string{"Vulkan"}) == nil {
		t.Error("an unknown backend passed the release check")
	}
}

// Every argument and every stage's source is an input of the binary.
func TestKeyCoversTheWholeCompile(t *testing.T) {
	for _, b := range backends {
		s := collected("a")
		want := b.key(&s)
		for i, call := range b.calls {
			for j := range call {
				changed := b
				changed.calls = slices.Clone(b.calls)
				changed.calls[i] = slices.Clone(call)
				changed.calls[i][j] += "x"
				if changed.key(&s) == want {
					t.Errorf("%s: argument %q is not in the key", b.name, call[j])
				}
			}
		}
		for i := range b.sources {
			changed := b
			changed.texts = func(s *shader) []string {
				texts := b.texts(s)
				texts[i] += "x"
				return texts
			}
			if changed.key(&s) == want {
				t.Errorf("%s: %s is not in the key", b.name, b.sources[i])
			}
		}
	}
}

func TestPartialCollectionIsRefused(t *testing.T) {
	whole, noSource, noStage, noBackend := collected("a"), collected("b"), collected("b"), collected("b")
	sameID, badID := collected("a"), collected("b")
	sameID.Source += "\n"
	badID.SourceID = "b"
	noSource.Source = ""
	noStage.HLSL.Pixel = ""
	noBackend.GLSLES = nil
	listed := map[string]string{"a.kage": whole.Source}
	// The engine's own shaders come beside the listed ones.
	if err := checkCollected([]shader{whole, collected("engine")}, listed); err != nil {
		t.Error(err)
	}
	for name, shaders := range map[string][]shader{
		"nothing":               nil,
		"a shader left out":     {collected("engine")},
		"the same shader twice": {whole, sameID},
		"a malformed ID":        {whole, badID},
		"no source":             {whole, noSource},
		"an empty stage":        {whole, noStage},
		"a missing backend":     {whole, noBackend},
	} {
		if checkCollected(shaders, listed) == nil {
			t.Errorf("%s was accepted", name)
		}
	}
}
