package graphics

import (
	"context"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"os"
	"path/filepath"
	"testing"
)

// Case table: mode (default, edge-only, full) x listed name (base or a sheet)
// x base/sheet request x static/every directional action x synchronous/
// background decoding. Similar prefixes and non-animation names stay default.
// Key joined to the image border, or diagonally to a hole, is background in
// every mode; key-close art inside the body (a glowing gem) and the body's
// colour survive unless the family is full; the rim is despilled in both
// despill modes. Save/load is N/A: this is a load-time asset policy.
func TestDespillFamilyResourceLoading(t *testing.T) {
	purple := color.NRGBA{120, 40, 160, 255}
	gray := color.NRGBA{40, 40, 80, 255}
	gem := color.NRGBA{200, 50, 245, 255} // within the key tolerance
	src := image.NewNRGBA(image.Rect(0, 0, 64, 16))
	draw.Draw(src, src.Bounds(), image.NewUniform(purple), image.Point{}, draw.Src)
	src.SetNRGBA(0, 0, color.NRGBA{255, 0, 255, 255})
	src.SetNRGBA(40, 8, gem)
	for x := 54; x < 64; x++ { // a key run from the border deep into the art
		src.SetNRGBA(x, 4, color.NRGBA{255, 0, 255, 255})
	}
	src.SetNRGBA(20, 8, color.NRGBA{}) // a hole; key residue touches it diagonally
	src.SetNRGBA(21, 9, color.NRGBA{250, 50, 230, 255})
	path := filepath.Join(t.TempDir(), "sheet.png")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	err = png.Encode(f, src)
	f.Close()
	if err != nil {
		t.Fatal(err)
	}
	requests := []SpriteResourceRequest{{Name: "lich"}, {Name: "lich_king"}, {Name: "lich_full"}, {Name: "lich_walking_extra_r"}}
	for _, action := range []string{"walking", "idle", "attacking", "dying", "climbing", "descending", "jumping", "perched", "leaping"} {
		for _, direction := range []string{"r", "l"} {
			requests = append(requests, SpriteResourceRequest{Name: "lich", AnimationType: action + "_" + direction})
		}
	}
	listings := []struct{ mode, listed string }{{"default", ""}}
	for _, mode := range []string{"edge", "full"} {
		for _, listed := range []string{"lich", "lich_walking_r", "lich_dying_l"} {
			listings = append(listings, struct{ mode, listed string }{mode, listed})
		}
	}
	for _, listing := range listings {
		for _, request := range requests {
			for _, background := range []bool{false, true} {
				name := request.Name
				if request.AnimationType != "" {
					name += "_" + request.AnimationType
				}
				decode := "immediate"
				if background {
					decode = "background"
				}
				t.Run(fmt.Sprintf("%s/%s/%s/%s", listing.mode, listing.listed, name, decode), func(t *testing.T) {
					sm := NewSpriteManager()
					sm.spritePaths = map[string]string{name: path}
					sm.SetColorKey(true, 255, 0, 255, 60, true)
					switch listing.mode {
					case "edge":
						sm.SetDespillEdgeOnly([]string{listing.listed}, 3)
					case "full":
						sm.SetDespillFull([]string{listing.listed})
					}
					var prepared PreparedSpriteResource
					if background {
						for result := range sm.PrepareResources(context.Background(), []SpriteResourceRequest{request}) {
							prepared = result
						}
					} else {
						prepared = sm.decodePreparedResource(request)
					}
					defer prepared.QueueLease.Release()
					if !prepared.Found || prepared.Image == nil {
						t.Fatal("source was not decoded")
					}
					mode := "default"
					if request.Name == "lich" {
						mode = listing.mode
					}
					body, rim, gemAlpha := purple, purple, uint32(0xffff)
					switch mode {
					case "edge":
						rim = gray
					case "full":
						body, rim, gemAlpha = gray, gray, 0
					}
					if got := color.NRGBAModel.Convert(prepared.Image.At(8, 8)); got != body {
						t.Fatalf("interior: got %v want %v", got, body)
					}
					if got := color.NRGBAModel.Convert(prepared.Image.At(41, 8)); got != body {
						t.Fatalf("beside the gem: got %v want %v", got, body)
					}
					if _, _, _, alpha := prepared.Image.At(40, 8).RGBA(); alpha != gemAlpha {
						t.Fatalf("key-close art inside the body: alpha %#x want %#x", alpha, gemAlpha)
					}
					if _, _, _, alpha := prepared.Image.At(54, 4).RGBA(); alpha != 0 {
						t.Fatal("key joined to the border survived")
					}
					if _, _, _, alpha := prepared.Image.At(21, 9).RGBA(); alpha != 0 {
						t.Fatal("key joined diagonally to a hole survived")
					}
					if got := color.NRGBAModel.Convert(prepared.Image.At(1, 1)); got != rim {
						t.Fatalf("rim: got %v want %v", got, rim)
					}
					if _, _, _, alpha := prepared.Image.At(0, 0).RGBA(); alpha != 0 {
						t.Fatal("key core survived")
					}
				})
			}
		}
	}
}
