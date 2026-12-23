// Shadergen must run from the repository root with this module's Ebitengine.
// Regenerating also collects engine built-ins, avoiding a second shader list.
package main

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"github.com/hajimehoshi/ebiten/v2/exp/shaderprecomp"
	shadersource "ugataima/internal/shaders"
)

type shader struct {
	Source                       string
	SourceID                     string
	GLSL, GLSLES                 *struct{ Vertex, Fragment string }
	HLSL                         *struct{ Vertex, Pixel string } `json:",omitempty"`
	MSL                          *struct{ Shader string }        `json:",omitempty"`
	Metal, DXBCVertex, DXBCPixel []byte                          `json:",omitempty"`
	MetalBuild, DXBCBuild        build                           `json:",omitzero"`
}

// build records what a shader's binaries were compiled from (backend.key)
// and with which compiler.
type build struct{ Key, Compiler string }

// backend compiles a shader's generated source into one platform's binaries.
// The calls name their files relative to the work directory, so they are both
// what runs and what the key is made of.
type backend struct {
	name, host        string // host is the system its compiler ships with
	sources, binaries []string
	calls             [][]string
	compiler          func() string // its identity, empty when it is not installed
	texts             func(*shader) []string
	results           func(*shader) []*[]byte
	built             func(*shader) *build
}

var backends = []backend{
	{
		name: "Metal", host: "darwin", sources: []string{"shader.metal"}, binaries: []string{"shader.metallib"},
		calls: [][]string{
			{"xcrun", "-sdk", "macosx", "metal", "-mmacosx-version-min=10.15", "-c", "shader.metal", "-o", "shader.air"},
			{"xcrun", "-sdk", "macosx", "metallib", "shader.air", "-o", "shader.metallib"},
		},
		compiler: metalCompiler,
		texts:    func(s *shader) []string { return []string{s.MSL.Shader} },
		results:  func(s *shader) []*[]byte { return []*[]byte{&s.Metal} },
		built:    func(s *shader) *build { return &s.MetalBuild },
	},
	{
		name: "DXBC", host: "windows", sources: []string{"vertex.hlsl", "pixel.hlsl"}, binaries: []string{"vertex.dxbc", "pixel.dxbc"},
		calls: [][]string{
			{"fxc.exe", "/nologo", "/O3", "/T", "vs_4_0", "/E", "VSMain", "/Fo", "vertex.dxbc", "vertex.hlsl"},
			{"fxc.exe", "/nologo", "/O3", "/T", "ps_4_0", "/E", "PSMain", "/Fo", "pixel.dxbc", "pixel.hlsl"},
		},
		compiler: fxcCompiler,
		texts:    func(s *shader) []string { return []string{s.HLSL.Vertex, s.HLSL.Pixel} },
		results:  func(s *shader) []*[]byte { return []*[]byte{&s.DXBCVertex, &s.DXBCPixel} },
		built:    func(s *shader) *build { return &s.DXBCBuild },
	},
}

func metalCompiler() string {
	xcrun := func(args ...string) string {
		out, err := exec.Command("xcrun", slices.Concat([]string{"-sdk", "macosx"}, args)...).Output()
		if err != nil {
			return ""
		}
		return strings.TrimSpace(string(out))
	}
	// Without the toolchain xcrun still finds a metal, a stub that cannot run.
	// Below the first line the version names a mounted folder, which moves.
	version, _, _ := strings.Cut(xcrun("metal", "--version"), "\n")
	if version == "" {
		return ""
	}
	return fingerprint(version+" "+xcrun("--show-sdk-version"), xcrun("-f", "metal"), xcrun("-f", "metallib"))
}

func fxcCompiler() string {
	path, err := exec.LookPath("fxc.exe")
	if err != nil {
		return ""
	}
	// fxc is a front end: the compiler is the library Windows loads for it,
	// from its own folder first.
	const library = "d3dcompiler_47.dll"
	dll := filepath.Join(filepath.Dir(path), library)
	if _, err := os.Stat(dll); err != nil {
		dll = filepath.Join(os.Getenv("SystemRoot"), "System32", library)
	}
	return fingerprint("", path, dll)
}

// fingerprint names a compiler by its version and the contents of its files:
// an update may keep the path. A compiler with an unreadable file has no
// identity and counts as not installed.
func fingerprint(version string, files ...string) string {
	h := sha256.New()
	fmt.Fprintf(h, "%q", version)
	for _, path := range files {
		data, err := os.ReadFile(path)
		if err != nil {
			return ""
		}
		fmt.Fprintf(h, "%x", sha256.Sum256(data))
	}
	return fmt.Sprintf("%x", h.Sum(nil))
}

func (b backend) key(s *shader) string {
	return fmt.Sprintf("%x", sha256.Sum256(fmt.Appendf(nil, "%q%q", b.calls, b.texts(s))))
}

func (b backend) complete(s *shader) bool {
	return !slices.ContainsFunc(b.results(s), func(binary *[]byte) bool { return len(*binary) == 0 })
}

func (b backend) compile(dir string, s *shader) error {
	for i, text := range b.texts(s) {
		if err := os.WriteFile(filepath.Join(dir, b.sources[i]), []byte(text), 0600); err != nil {
			return err
		}
	}
	for _, call := range b.calls {
		cmd := exec.Command(call[0], call[1:]...)
		cmd.Dir, cmd.Stderr = dir, os.Stderr
		if err := cmd.Run(); err != nil {
			return fmt.Errorf("%s: %w", b.name, err)
		}
	}
	for i, result := range b.results(s) {
		binary, err := os.ReadFile(filepath.Join(dir, b.binaries[i]))
		if err != nil {
			return err
		}
		*result = binary
	}
	return nil
}

func main() {
	compiler := flag.String("compiler", "", "print the identity of this backend's compiler (Metal, DXBC) and stop")
	flag.Parse()
	if *compiler != "" {
		b, err := backendNamed(*compiler)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		fmt.Println(b.compiler())
		return
	}
	required := strings.FieldsFunc(os.Getenv(requireEnv), func(r rune) bool { return r == ',' })
	if err := generate(required); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

// requireEnv lists the backends that every shader must have a binary for,
// comma-separated. The release sets it, so the build scripts need no option.
const requireEnv = "RAM_REQUIRE_SHADERS"

const artifactPath = "internal/shadercache/data/shaders.json.gz"

// keepBinaries carries over the earlier binaries that these shaders would
// compile to again, on any host. A build compiles only the rest; CI prepares
// DXBC on Windows, then adds Metal on the macOS release host.
func keepBinaries(shaders, previous []shader) {
	byID := make(map[string]*shader, len(previous))
	for i := range previous {
		byID[previous[i].SourceID] = &previous[i]
	}
	for i := range shaders {
		s := &shaders[i]
		old := byID[s.SourceID]
		if old == nil {
			continue
		}
		for _, b := range backends {
			if b.built(old).Key != b.key(s) || !b.complete(old) {
				continue
			}
			*b.built(s) = *b.built(old)
			for j, binary := range b.results(old) {
				*b.results(s)[j] = *binary
			}
		}
	}
}

// requireBinaries refuses an archive with a gap in a backend the caller ships.
func requireBinaries(shaders []shader, names []string) error {
	for _, name := range names {
		b, err := backendNamed(name)
		if err != nil {
			return err
		}
		if n := b.count(shaders); n != len(shaders) {
			return fmt.Errorf("%s binaries for %d of %d shaders", name, n, len(shaders))
		}
	}
	return nil
}

func backendNamed(name string) (backend, error) {
	i := slices.IndexFunc(backends, func(b backend) bool { return b.name == name })
	if i < 0 {
		return backend{}, fmt.Errorf("unknown shader backend %q", name)
	}
	return backends[i], nil
}

func (b backend) count(shaders []shader) int {
	n := 0
	for i := range shaders {
		if b.complete(&shaders[i]) {
			n++
		}
	}
	return n
}

func previousArtifacts() []shader {
	data, err := os.ReadFile(artifactPath)
	if err != nil {
		return nil
	}
	z, err := gzip.NewReader(bytes.NewReader(data))
	if err != nil {
		return nil
	}
	defer z.Close()
	var shaders []shader
	if json.NewDecoder(z).Decode(&shaders) != nil {
		return nil
	}
	return shaders
}

// checkCollected refuses a collection without one of the listed sources or
// with an incomplete or repeated shader: requireBinaries sees only what was
// collected, and the game rejects a whole archive for one bad entry.
func checkCollected(shaders []shader, listed map[string]string) error {
	if len(shaders) == 0 {
		return errors.New("no shaders found")
	}
	sources, ids := make(map[string]bool, len(shaders)), make(map[shaderprecomp.ShaderSourceID]bool, len(shaders))
	for i := range shaders {
		s := &shaders[i]
		if s.Source == "" {
			return fmt.Errorf("%s has no source", s.SourceID)
		}
		sources[s.Source] = true
		// Sources that differ in outer white space share an ID.
		id, err := shaderprecomp.ParseShaderSourceID(s.SourceID)
		if err != nil {
			return err
		}
		if ids[id] {
			return fmt.Errorf("%s is collected twice", s.SourceID)
		}
		ids[id] = true
		if s.GLSL == nil || s.GLSLES == nil || s.HLSL == nil || s.MSL == nil {
			return fmt.Errorf("%s lacks a backend source", s.SourceID)
		}
		texts := []string{s.GLSL.Vertex, s.GLSL.Fragment, s.GLSLES.Vertex, s.GLSLES.Fragment}
		for _, b := range backends {
			texts = append(texts, b.texts(s)...)
		}
		if slices.Contains(texts, "") {
			return fmt.Errorf("%s has an empty backend source", s.SourceID)
		}
	}
	for name, source := range listed {
		if !sources[source] {
			return fmt.Errorf("%s was not collected", name)
		}
	}
	return nil
}

func generate(require []string) error {
	dir, err := os.MkdirTemp("", "raysandmagic-shaders-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	// The manifest uses exactly the expanded sources embedded at runtime.
	// Package discovery below still collects Ebitengine's built-in shaders.
	var names []string
	listed := map[string]string{}
	for _, name := range shadersource.Names() {
		// The archive is portable and its probe draws every entry on every
		// backend. The looped floor must never be submitted to FXC.
		if name == shadersource.LoopedFloor {
			continue
		}
		names = append(names, name)
		listed[name] = shadersource.Source(name)
		if err := os.WriteFile(filepath.Join(dir, name), []byte(listed[name]), 0600); err != nil {
			return err
		}
	}
	manifest, err := json.Marshal(struct{ ShaderFiles []string }{names})
	if err != nil {
		return err
	}
	manifestPath := filepath.Join(dir, "manifest.json")
	if err := os.WriteFile(manifestPath, manifest, 0600); err != nil {
		return err
	}
	cmd := exec.Command("go", "run", "github.com/hajimehoshi/ebiten/v2/internal/shadercollector", "-target", "glsl,hlsl,msl", "-manifest", manifestPath, "./internal/game", "./assets/map_viewer")
	cmd.Stderr = os.Stderr
	out, err := cmd.Output()
	if err != nil {
		return fmt.Errorf("collect shaders: %w", err)
	}
	var shaders []shader
	if err := json.Unmarshal(out, &shaders); err != nil {
		return err
	}
	if err := checkCollected(shaders, listed); err != nil {
		return fmt.Errorf("collect shaders: %w", err)
	}
	keepBinaries(shaders, previousArtifacts())
	for _, b := range backends {
		compiler := b.compiler()
		if compiler == "" {
			if runtime.GOOS == b.host {
				fmt.Fprintf(os.Stderr, "%s compiler unavailable: shaders without a kept binary compile at run time.\n", b.name)
			}
			continue
		}
		for i := range shaders {
			s := &shaders[i]
			made := build{b.key(s), compiler}
			if *b.built(s) == made {
				continue
			}
			if err := b.compile(dir, s); err != nil {
				return err
			}
			*b.built(s) = made
		}
	}
	if err := requireBinaries(shaders, require); err != nil {
		return err
	}
	for i := range shaders {
		shaders[i].HLSL, shaders[i].MSL = nil, nil
	}
	var buf bytes.Buffer
	z := gzip.NewWriter(&buf)
	if err := json.NewEncoder(z).Encode(shaders); err != nil {
		return err
	}
	if err := z.Close(); err != nil {
		return err
	}
	// Publish only after every compiler succeeded. A failed build keeps the old
	// valid artifacts; plain go build also works with runtime compilation.
	if err := os.WriteFile(artifactPath+".tmp", buf.Bytes(), 0644); err != nil {
		return err
	}
	if err := os.Rename(artifactPath+".tmp", artifactPath); err != nil {
		return err
	}
	fmt.Printf("Prepared %d shaders: GLSL=%d", len(shaders), len(shaders))
	for _, b := range backends {
		fmt.Printf(" %s=%d", b.name, b.count(shaders))
	}
	fmt.Println()
	return nil
}
