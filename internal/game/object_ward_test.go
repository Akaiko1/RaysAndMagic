package game

import (
	"strings"
	"testing"

	"ugataima/internal/config"
)

// A ward window is checked at the narrowest frame in every configured font,
// whichever one is active: a label that fits Classic but not a wider face is
// refused under every active font and names that face, as the editor and the
// boot both call this check.
func TestWardPresentationFitsEveryConfiguredFont(t *testing.T) {
	fonts := shippedUIFonts(t)
	budget := layoutIllustratedChoice(MinimumWindowSize()).yes.w - 2*choiceLabelPad
	words := strings.Fields("Break the ward and read the tome before the keepers wake up")
	label, wide := "", ""
	for n := 1; n <= len(words); n++ {
		cand := strings.Join(words[:n], " ")
		if uiFontAtlases["classic"].width(cand) > budget {
			break
		}
		label = cand
	}
	for _, f := range fonts {
		if uiFontAtlases[f.Key].width(label) > budget {
			wide = f.Key
			break
		}
	}
	if label == "" || wide == "" {
		t.Fatalf("fixture: need a label that fits classic but not another font (budget %d)", budget)
	}
	ward := config.ObjectWard{Name: "Watch", Title: "Keepers", Illustration: "plate", Warning: "Short warning.", Confirm: label}
	has := func(string) bool { return true }
	for _, f := range fonts {
		withUIFont(t, f.Key)
		err := ValidateWardPresentation([]config.ObjectWard{ward}, fonts, has)
		if err == nil || !strings.Contains(err.Error(), wide) {
			t.Fatalf("active font %s: %v, want a refusal naming %s", f.Key, err, wide)
		}
	}
	ward.Confirm = "Read"
	if err := ValidateWardPresentation([]config.ObjectWard{ward}, fonts, has); err != nil {
		t.Fatalf("a short label must pass every font: %v", err)
	}
	// The body wraps in each font too: a warning that fits Classic's line
	// budget but not a wider face is refused under every active font.
	width := layoutIllustratedChoice(MinimumWindowSize()).body.w
	filler := strings.Fields(strings.Repeat("The keepers wake when the seal breaks and they will not forgive the reader. ", 12))
	warning := ""
	for n := 1; n <= len(filler); n++ {
		cand := strings.Join(filler[:n], " ")
		if len(uiFontAtlases["classic"].wrap(cand, width)) > ChoiceMaxBodyLines {
			break
		}
		for _, f := range fonts {
			if len(uiFontAtlases[f.Key].wrap(cand, width)) > ChoiceMaxBodyLines {
				warning, wide = cand, f.Key
				break
			}
		}
	}
	if warning == "" {
		t.Fatal("fixture: need a warning within Classic's line budget but over another font's")
	}
	ward.Warning = warning
	for _, f := range fonts {
		withUIFont(t, f.Key)
		err := ValidateWardPresentation([]config.ObjectWard{ward}, fonts, has)
		if err == nil || !strings.Contains(err.Error(), "lines") || !strings.Contains(err.Error(), "in the "+wide+" font") {
			t.Fatalf("active font %s: %v, want a line-budget refusal naming %s", f.Key, err, wide)
		}
	}
}
