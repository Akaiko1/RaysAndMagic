package game

import (
	"errors"
	"fmt"
	"sync"

	"github.com/hajimehoshi/ebiten/v2"

	"ugataima/internal/shaders"
)

// shaderPrograms compiles every embedded Kage program once. The sources ship
// inside the binary, so a compile error is a build defect: LoadShaders reports
// it at boot with every broken file named.
var shaderPrograms = sync.OnceValues(func() (map[string]*ebiten.Shader, error) {
	names := shaders.Names()
	programs := make(map[string]*ebiten.Shader, len(names))
	var errs []error
	for _, name := range names {
		shader, err := ebiten.NewShader([]byte(shaders.Source(name)))
		if err != nil {
			errs = append(errs, fmt.Errorf("shader %s: %w", name, err))
			continue
		}
		programs[name] = shader
	}
	if len(errs) > 0 {
		return nil, errors.Join(errs...)
	}
	return programs, nil
})

// LoadShaders compiles every embedded shader; the game and the editor call it
// at boot and stop when it fails.
func LoadShaders() error {
	_, err := shaderPrograms()
	return err
}

// shaderProgram returns the named embedded program, never nil.
func shaderProgram(name string) *ebiten.Shader {
	programs, err := shaderPrograms()
	if err != nil {
		panic(err)
	}
	shader := programs[name]
	if shader == nil {
		panic(fmt.Sprintf("unknown shader %q", name))
	}
	return shader
}
