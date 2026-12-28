package sound

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"math/rand"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"ugataima/internal/damage"
	"ugataima/internal/strictyaml"

	"github.com/hajimehoshi/ebiten/v2/audio"
	"github.com/hajimehoshi/ebiten/v2/audio/vorbis"
)

// Catalog is the data-driven sound registry. Game code refers only to the
// keys in Sounds; file names, variants, routing, and playback limits live in
// assets/audio.yaml.
type Catalog struct {
	SampleRate            int                        `yaml:"sample_rate"`
	Buses                 map[string]float64         `yaml:"buses"`
	SchoolSounds          map[string]string          `yaml:"school_sounds"`
	OffensiveSchoolSounds map[string]string          `yaml:"offensive_school_sounds"`
	WeaponCategorySounds  map[string]string          `yaml:"weapon_category_sounds"`
	Music                 MusicDefinition            `yaml:"music"`
	Sounds                map[string]SoundDefinition `yaml:"sounds"`

	samples     map[string][][]byte
	musicAssets map[string]musicAsset
}

// SoundDefinition configures one logical sound event.
type SoundDefinition struct {
	Files        []string `yaml:"files"`
	Bus          string   `yaml:"bus"`
	Volume       float64  `yaml:"volume"`
	CooldownMS   int      `yaml:"cooldown_ms"`
	MaxInstances int      `yaml:"max_instances"`
	// DuckMusicDB lowers the music by this many dB while the sound plays.
	DuckMusicDB float64 `yaml:"duck_music_db"`
}

// MusicDefinition configures location transitions and seamless loop handoffs.
type MusicDefinition struct {
	CrossfadeMS     int                             `yaml:"crossfade_ms"`
	BossCrossfadeMS int                             `yaml:"boss_crossfade_ms"`
	LoopCrossfadeMS int                             `yaml:"loop_crossfade_ms"`
	DuckAttackMS    int                             `yaml:"duck_attack_ms"`
	DuckReleaseMS   int                             `yaml:"duck_release_ms"`
	BossTrack       string                          `yaml:"boss_track"`
	MenuTrack       string                          `yaml:"menu_track"`
	Tracks          map[string]MusicTrackDefinition `yaml:"tracks"`
}

// MusicTrackDefinition describes a streamed track for a scene, a set of biomes
// or the fight with one of the named bosses (monster keys), which plays it
// instead of boss_track.
// The optional loop window skips an authored intro on repeats (loop_start_ms)
// and an authored outro (loop_end_ms, where the loop crossfade ends).
type MusicTrackDefinition struct {
	File        string   `yaml:"file"`
	Biomes      []string `yaml:"biomes"`
	Bosses      []string `yaml:"bosses"`
	Volume      float64  `yaml:"volume"`
	LoopStartMS int      `yaml:"loop_start_ms"`
	LoopEndMS   int      `yaml:"loop_end_ms"`
}

type musicAsset struct {
	// data is the shared backing store for the lazy Vorbis streams owned by the
	// two music players. It must stay alive for the lifetime of those players.
	data     []byte
	duration time.Duration
	loop     musicLoop
}

// musicLoop is a track's resolved loop window: the whole file unless authored.
type musicLoop struct {
	start, end time.Duration
}

type decodedStream interface {
	io.Reader
	SampleRate() int
}

// CatalogContractError marks static catalog/content violations separately from
// runtime audio device/player failures, which may degrade to silent gameplay.
type CatalogContractError struct {
	err error
}

func (e *CatalogContractError) Error() string { return e.err.Error() }
func (e *CatalogContractError) Unwrap() error { return e.err }

func IsCatalogContractError(err error) bool {
	var contractErr *CatalogContractError
	return errors.As(err, &contractErr)
}

// CatalogPath is the shipped catalog, from the game's folder.
const CatalogPath = "assets/audio.yaml"

// ReadCatalog parses and validates a catalog without opening its sounds.
func ReadCatalog(path string) (*Catalog, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("open sound catalog: %w", err)
	}
	var catalog Catalog
	if err := strictyaml.Decode(raw, &catalog); err != nil {
		return nil, fmt.Errorf("decode sound catalog: %w", err)
	}
	if err := validateCatalog(&catalog); err != nil {
		return nil, err
	}
	return &catalog, nil
}

// LoadCatalog is ReadCatalog with every short sound effect pre-decoded.
// Pre-decoding keeps gameplay playback free of disk IO and decoder work.
func LoadCatalog(path string) (catalog *Catalog, err error) {
	defer func() {
		if err != nil && !IsCatalogContractError(err) {
			catalog, err = nil, &CatalogContractError{err: err}
		}
	}()

	catalog, err = ReadCatalog(path)
	if err != nil {
		return nil, err
	}
	baseDir := filepath.Dir(path)
	catalog.samples, err = decodeCatalogSoundsF32(baseDir, catalog.SampleRate, catalog.Sounds)
	if err != nil {
		return nil, err
	}
	catalog.musicAssets = make(map[string]musicAsset, len(catalog.Music.Tracks))
	for _, key := range sortedMusicKeys(catalog.Music.Tracks) {
		def := catalog.Music.Tracks[key]
		fullPath, err := catalogAssetPath(baseDir, def.File)
		if err != nil {
			return nil, fmt.Errorf("music %q: %w", key, err)
		}
		raw, err := os.ReadFile(fullPath)
		if err != nil {
			return nil, fmt.Errorf("music %q file %q: %w", key, def.File, err)
		}
		stream, err := vorbis.DecodeF32(bytes.NewReader(raw))
		if err != nil {
			return nil, fmt.Errorf("music %q file %q: %w", key, def.File, err)
		}
		if stream.SampleRate() != catalog.SampleRate {
			return nil, fmt.Errorf("music %q file %q sample rate is %d, want %d", key, def.File, stream.SampleRate(), catalog.SampleRate)
		}
		if stream.Length() <= 0 {
			return nil, fmt.Errorf("music %q file %q has unknown or empty decoded length", key, def.File)
		}
		duration := pcmDuration(int(stream.Length()), catalog.SampleRate)
		loop := musicLoop{start: time.Duration(def.LoopStartMS) * time.Millisecond, end: duration}
		if def.LoopEndMS > 0 {
			loop.end = time.Duration(def.LoopEndMS) * time.Millisecond
		}
		if loop.end > duration {
			return nil, fmt.Errorf("music %q loop_end_ms %v is past the end of the file (%v)", key, loop.end, duration)
		}
		// The repeat must reach full volume before its own loop crossfade.
		loopFade := time.Duration(catalog.Music.LoopCrossfadeMS) * time.Millisecond
		if loop.end-loop.start < 2*loopFade {
			return nil, fmt.Errorf("music %q loop window %v must hold two loop crossfades (%v)", key, loop.end-loop.start, 2*loopFade)
		}
		catalog.musicAssets[key] = musicAsset{data: raw, duration: duration, loop: loop}
	}
	return catalog, nil
}

// pcmDuration is the length of interleaved stereo float32 PCM.
func pcmDuration(bytes, sampleRate int) time.Duration {
	return time.Duration(float64(bytes) / float64(sampleRate*2*4) * float64(time.Second))
}

const maxParallelSoundDecoders = 8

// maxDuckMusicDB keeps a duck a dip, never a mute.
const maxDuckMusicDB = 24.0

type soundDecodeResult struct {
	variants [][]byte
	err      error
}

func decodeCatalogSoundsF32(baseDir string, sampleRate int, sounds map[string]SoundDefinition) (map[string][][]byte, error) {
	keys := sortedSoundKeys(sounds)
	results := make([]soundDecodeResult, len(keys))
	jobs := make(chan int, len(keys))
	for i := range keys {
		jobs <- i
	}
	close(jobs)

	var workers sync.WaitGroup
	workers.Add(min(len(keys), maxParallelSoundDecoders))
	for range min(len(keys), maxParallelSoundDecoders) {
		go func() {
			defer workers.Done()
			for i := range jobs {
				key := keys[i]
				results[i].variants, results[i].err = decodeSoundVariantsF32(baseDir, sampleRate, key, sounds[key])
			}
		}()
	}
	workers.Wait()

	samples := make(map[string][][]byte, len(keys))
	for i, key := range keys {
		if results[i].err != nil {
			return nil, results[i].err
		}
		samples[key] = results[i].variants
	}
	return samples, nil
}

func decodeSoundVariantsF32(baseDir string, sampleRate int, key string, def SoundDefinition) ([][]byte, error) {
	variants := make([][]byte, len(def.Files))
	for i, relativePath := range def.Files {
		fullPath, err := catalogAssetPath(baseDir, relativePath)
		if err != nil {
			return nil, fmt.Errorf("sound %q: %w", key, err)
		}
		pcm, decodedSampleRate, err := decodeFileF32(fullPath)
		if err != nil {
			return nil, fmt.Errorf("sound %q file %q: %w", key, relativePath, err)
		}
		if decodedSampleRate != sampleRate {
			return nil, fmt.Errorf("sound %q file %q sample rate is %d, want %d", key, relativePath, decodedSampleRate, sampleRate)
		}
		if len(pcm) == 0 {
			return nil, fmt.Errorf("sound %q file %q decoded to no samples", key, relativePath)
		}
		variants[i] = pcm
	}
	return variants, nil
}

func validateCatalog(catalog *Catalog) error {
	if catalog.SampleRate <= 0 {
		return fmt.Errorf("sound catalog sample_rate must be > 0")
	}
	if len(catalog.Buses) == 0 {
		return fmt.Errorf("sound catalog buses must not be empty")
	}
	if _, ok := catalog.Buses["master"]; !ok {
		return fmt.Errorf("sound catalog must define the master bus")
	}
	for bus, volume := range catalog.Buses {
		if strings.TrimSpace(bus) == "" {
			return fmt.Errorf("sound catalog contains an empty bus name")
		}
		if volume < 0 || volume > 1 {
			return fmt.Errorf("sound bus %q volume must be between 0 and 1", bus)
		}
	}
	if len(catalog.Sounds) == 0 {
		return fmt.Errorf("sound catalog sounds must not be empty")
	}
	for _, key := range sortedSoundKeys(catalog.Sounds) {
		def := catalog.Sounds[key]
		if strings.TrimSpace(key) == "" {
			return fmt.Errorf("sound catalog contains an empty sound key")
		}
		if len(def.Files) == 0 {
			return fmt.Errorf("sound %q must define at least one file", key)
		}
		if _, ok := catalog.Buses[def.Bus]; !ok || def.Bus == "master" || def.Bus == "music" {
			return fmt.Errorf("sound %q references invalid bus %q", key, def.Bus)
		}
		if def.Volume <= 0 || def.Volume > 1 {
			return fmt.Errorf("sound %q volume must be > 0 and <= 1", key)
		}
		if def.CooldownMS < 0 {
			return fmt.Errorf("sound %q cooldown_ms must be >= 0", key)
		}
		if def.MaxInstances <= 0 {
			return fmt.Errorf("sound %q max_instances must be > 0", key)
		}
		if def.DuckMusicDB < 0 || def.DuckMusicDB > maxDuckMusicDB {
			return fmt.Errorf("sound %q duck_music_db must be between 0 and %g", key, maxDuckMusicDB)
		}
		if def.DuckMusicDB > 0 && (catalog.Music.DuckAttackMS <= 0 || catalog.Music.DuckReleaseMS <= 0) {
			return fmt.Errorf("sound %q ducks the music: music duck_attack_ms and duck_release_ms must be > 0", key)
		}
		for _, file := range def.Files {
			if strings.TrimSpace(file) == "" {
				return fmt.Errorf("sound %q contains an empty file path", key)
			}
		}
	}
	if len(catalog.SchoolSounds) > 0 {
		normalized, err := normalizeSoundRouteMap("school_sounds", catalog.SchoolSounds, catalog.Sounds)
		if err != nil {
			return err
		}
		catalog.SchoolSounds = normalized
	}
	if len(catalog.OffensiveSchoolSounds) > 0 {
		normalized, err := normalizeSoundRouteMap("offensive_school_sounds", catalog.OffensiveSchoolSounds, catalog.Sounds)
		if err != nil {
			return err
		}
		catalog.OffensiveSchoolSounds = normalized
	}
	if len(catalog.WeaponCategorySounds) > 0 {
		normalized, err := normalizeSoundRouteMap("weapon_category_sounds", catalog.WeaponCategorySounds, catalog.Sounds)
		if err != nil {
			return err
		}
		catalog.WeaponCategorySounds = normalized
	}
	if err := validateCatalogSchoolKeys(catalog); err != nil {
		return err
	}
	music := &catalog.Music
	music.BossTrack = strings.TrimSpace(music.BossTrack)
	music.MenuTrack = strings.TrimSpace(music.MenuTrack)
	for _, ref := range []struct{ field, key string }{
		{"boss_track", music.BossTrack}, {"menu_track", music.MenuTrack},
	} {
		if _, ok := music.Tracks[ref.key]; ref.key != "" && !ok {
			return fmt.Errorf("music %s references unknown track %q", ref.field, ref.key)
		}
	}
	if music.MenuTrack != "" && music.MenuTrack == music.BossTrack {
		return fmt.Errorf("music menu_track and boss_track must be distinct")
	}
	if len(catalog.Music.Tracks) > 0 {
		if _, ok := catalog.Buses["music"]; !ok {
			return fmt.Errorf("sound catalog with music tracks must define the music bus")
		}
		if catalog.Music.CrossfadeMS <= 0 {
			return fmt.Errorf("music crossfade_ms must be > 0")
		}
		if catalog.Music.LoopCrossfadeMS <= 0 {
			return fmt.Errorf("music loop_crossfade_ms must be > 0")
		}
		if music.BossTrack != "" {
			if catalog.Music.BossCrossfadeMS <= 0 {
				return fmt.Errorf("music boss_crossfade_ms must be > 0 when boss_track is set")
			}
		} else if catalog.Music.BossCrossfadeMS < 0 {
			return fmt.Errorf("music boss_crossfade_ms must be >= 0")
		}
		seenBiomes, seenBosses := make(map[string]string), make(map[string]string)
		for _, key := range sortedMusicKeys(catalog.Music.Tracks) {
			def := catalog.Music.Tracks[key]
			if strings.TrimSpace(key) == "" {
				return fmt.Errorf("music contains an empty track key")
			}
			if strings.TrimSpace(def.File) == "" {
				return fmt.Errorf("music %q must define a file", key)
			}
			if strings.ToLower(filepath.Ext(def.File)) != ".ogg" {
				return fmt.Errorf("music %q file must be Ogg/Vorbis", key)
			}
			if def.Volume <= 0 || def.Volume > 1 {
				return fmt.Errorf("music %q volume must be > 0 and <= 1", key)
			}
			if def.LoopStartMS < 0 || def.LoopEndMS < 0 {
				return fmt.Errorf("music %q loop_start_ms and loop_end_ms must be >= 0", key)
			}
			sceneTrack := key == music.BossTrack || key == music.MenuTrack
			if sceneTrack && len(def.Biomes) > 0 {
				return fmt.Errorf("scene music %q must not define biomes", key)
			}
			if len(def.Bosses) > 0 && (sceneTrack || len(def.Biomes) > 0 || music.BossTrack == "") {
				return fmt.Errorf("music %q: a track with bosses needs boss_track, no biomes and no scene of its own", key)
			}
			if !sceneTrack && len(def.Biomes)+len(def.Bosses) == 0 {
				return fmt.Errorf("music %q must define at least one biome or boss", key)
			}
			if err := claimMusicRoutes("biome", key, def.Biomes, seenBiomes); err != nil {
				return err
			}
			if err := claimMusicRoutes("boss", key, def.Bosses, seenBosses); err != nil {
				return err
			}
			catalog.Music.Tracks[key] = def
		}
	}
	return nil
}

// claimMusicRoutes normalizes a track's biomes or bosses and gives each to that
// track alone.
func claimMusicRoutes(kind, track string, routes []string, seen map[string]string) error {
	for i, raw := range routes {
		route := strings.ToLower(strings.TrimSpace(raw))
		if route == "" {
			return fmt.Errorf("music %q contains an empty %s", track, kind)
		}
		if previous, exists := seen[route]; exists {
			return fmt.Errorf("music %s %q is assigned to both %q and %q", kind, route, previous, track)
		}
		seen[route], routes[i] = track, route
	}
	return nil
}

func normalizeSoundRouteMap(field string, routes map[string]string, sounds map[string]SoundDefinition) (map[string]string, error) {
	normalized := make(map[string]string, len(routes))
	for rawRoute, soundKey := range routes {
		route := strings.ToLower(strings.TrimSpace(rawRoute))
		if route == "" {
			return nil, fmt.Errorf("sound catalog contains an empty %s key", field)
		}
		if _, exists := normalized[route]; exists {
			return nil, fmt.Errorf("sound catalog contains duplicate %s key %q", field, route)
		}
		if _, exists := sounds[soundKey]; !exists {
			return nil, fmt.Errorf("%s %q references unknown sound %q", field, route, soundKey)
		}
		normalized[route] = soundKey
	}
	return normalized, nil
}

func validateCatalogSchoolKeys(catalog *Catalog) error {
	known := make(map[string]struct{}, len(damage.Types())-1)
	for _, school := range damage.Types() {
		if school != damage.Physical {
			known[school.String()] = struct{}{}
		}
	}
	for field, routes := range map[string]map[string]string{
		"school_sounds":           catalog.SchoolSounds,
		"offensive_school_sounds": catalog.OffensiveSchoolSounds,
	} {
		for school := range routes {
			if _, ok := known[school]; !ok {
				return fmt.Errorf("%s contains unknown magic school %q", field, school)
			}
		}
	}
	return nil
}

func sortedSoundKeys(sounds map[string]SoundDefinition) []string {
	keys := make([]string, 0, len(sounds))
	for key := range sounds {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

func sortedMusicKeys(tracks map[string]MusicTrackDefinition) []string {
	keys := make([]string, 0, len(tracks))
	for key := range tracks {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

func catalogAssetPath(baseDir, relativePath string) (string, error) {
	if filepath.IsAbs(relativePath) {
		return "", fmt.Errorf("file path %q must be relative", relativePath)
	}
	fullPath := filepath.Clean(filepath.Join(baseDir, filepath.FromSlash(relativePath)))
	rel, err := filepath.Rel(baseDir, fullPath)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("file path %q escapes the catalog directory", relativePath)
	}
	return fullPath, nil
}

func decodeFileF32(path string) ([]byte, int, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, 0, err
	}
	var stream decodedStream
	switch strings.ToLower(filepath.Ext(path)) {
	case ".ogg":
		// Keep the float32 path: Ebitengine recommends NewPlayerF32 for new code,
		// and pre-decoded PCM avoids decoder and disk latency on first combat use.
		stream, err = vorbis.DecodeF32(bytes.NewReader(raw))
	default:
		return nil, 0, fmt.Errorf("sound file must be Ogg/Vorbis, got %q", filepath.Ext(path))
	}
	if err != nil {
		return nil, 0, err
	}
	pcm, err := io.ReadAll(stream)
	if err != nil {
		return nil, 0, err
	}
	return pcm, stream.SampleRate(), nil
}

// VolumeChannel identifies one user-facing volume slider.
type VolumeChannel string

const (
	VolumeMaster VolumeChannel = "master"
	VolumeSFX    VolumeChannel = "sfx"
	VolumeMusic  VolumeChannel = "music"
)

// VolumeSettings are player preferences, separate from authored asset levels.
type VolumeSettings struct {
	Master float64 `json:"master"`
	SFX    float64 `json:"sfx"`
	Music  float64 `json:"music"`
}

func defaultVolumeSettings() VolumeSettings {
	// Product default: every user-facing slider starts at 50%. Master and the
	// selected channel intentionally compose like a conventional mixer.
	return VolumeSettings{Master: 0.5, SFX: 0.5, Music: 0.5}
}

type musicTrack struct {
	definition MusicTrackDefinition
	loop       musicLoop
	players    []musicPlayer
	resume     musicPlayer
}

// ramp moves a level between two values over a duration: music crossfades on
// the equal-power curve, the music duck (a dB depth) in a straight line.
type ramp struct {
	value, from, to float64
	started         time.Time
	duration        time.Duration
}

func (r *ramp) start(to float64, duration time.Duration, now time.Time) {
	r.from, r.to, r.started, r.duration = r.value, to, now, duration
}

// advance moves the level to now on the equal-power curve and reports whether
// the ramp has finished.
func (r *ramp) advance(now time.Time) bool { return r.advanceOn(now, equalPowerGain) }

// advanceLinear is advance in a straight line: an even dB slope for the duck.
func (r *ramp) advanceLinear(now time.Time) bool { return r.advanceOn(now, linearGain) }

func (r *ramp) advanceOn(now time.Time, curve func(from, to, progress float64) float64) bool {
	if r.duration <= 0 {
		return true
	}
	progress := float64(now.Sub(r.started)) / float64(r.duration)
	r.value = curve(r.from, r.to, progress)
	if progress < 1 {
		return false
	}
	r.duration = 0
	r.from = r.to
	return true
}

type musicVoice struct {
	trackKey  string
	player    musicPlayer
	fade      ramp
	stopAfter bool
}

type musicPlayer interface {
	IsPlaying() bool
	Pause()
	PauseAndStopReading()
	Play()
	Position() time.Duration
	SetPosition(time.Duration) error
	SetVolume(float64)
}

type musicStartMode uint8

const (
	musicStartResume musicStartMode = iota
	musicStartFresh                 // from the top: the intro plays
	musicStartLoop                  // a loop repeat: from the loop start
)

// Manager owns the single Ebiten audio context, reusable short-sound players,
// and the two-voice music crossfader.
type Manager struct {
	mu           sync.Mutex
	context      *audio.Context
	catalog      *Catalog
	pools        map[string][][]*audio.Player
	playerGains  map[*audio.Player]float64
	musicTracks  map[string]*musicTrack
	musicVoices  []*musicVoice
	musicBiome   map[string]string
	musicBoss    map[string]string // the track of a boss's own fight
	desiredMusic string
	// duck is the music's dip in dB; ducks are the cues still sounding, and
	// the dip follows the deepest of them.
	duck         ramp
	ducks        []duckCue
	volumes      VolumeSettings
	settingsPath string
	lastPlayed   map[string]time.Time
	lastVariant  map[string]int
	random       *rand.Rand
	closed       bool
}

var global *Manager

// LoadGlobal loads the catalog, restores user volume preferences, and installs
// the process-wide sound manager.
func LoadGlobal(path, settingsPath string) (*Manager, error) {
	catalog, err := LoadCatalog(path)
	if err != nil {
		return nil, err
	}
	context := audio.CurrentContext()
	if context == nil {
		context = audio.NewContext(catalog.SampleRate)
	} else if context.SampleRate() != catalog.SampleRate {
		return nil, fmt.Errorf("audio context sample rate is %d, catalog requires %d", context.SampleRate(), catalog.SampleRate)
	}
	volumes := loadVolumeSettings(settingsPath)
	manager := &Manager{
		context:      context,
		catalog:      catalog,
		pools:        make(map[string][][]*audio.Player, len(catalog.Sounds)),
		playerGains:  make(map[*audio.Player]float64),
		musicTracks:  make(map[string]*musicTrack, len(catalog.Music.Tracks)),
		musicBiome:   make(map[string]string),
		musicBoss:    make(map[string]string),
		volumes:      volumes,
		settingsPath: settingsPath,
		lastPlayed:   make(map[string]time.Time),
		lastVariant:  make(map[string]int),
		random:       rand.New(rand.NewSource(time.Now().UnixNano())),
	}
	manager.preparePlayers()
	if err := manager.prepareMusicPlayers(); err != nil {
		manager.Close()
		return nil, err
	}
	global = manager
	return manager, nil
}

// preparePlayers creates all short-sound players during startup. Every variant
// gets at least one player, while extra players are shared across variants up
// to the event's total concurrency cap.
func (m *Manager) preparePlayers() {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, key := range sortedSoundKeys(m.catalog.Sounds) {
		def := m.catalog.Sounds[key]
		variants := m.catalog.samples[key]
		variantPools := make([][]*audio.Player, len(variants))
		volume := m.soundVolumeLocked(def, 1)
		counts := variantPlayerCounts(len(variants), def.MaxInstances)
		for variant, pcm := range variants {
			players := make([]*audio.Player, 0, counts[variant])
			for range counts[variant] {
				player := m.context.NewPlayerF32FromBytes(pcm)
				player.SetVolume(volume)
				m.playerGains[player] = 1
				players = append(players, player)
			}
			variantPools[variant] = players
		}
		m.pools[key] = variantPools
	}
}

func variantPlayerCounts(variantCount, maxInstances int) []int {
	if variantCount <= 0 {
		return nil
	}
	// A Player owns one immutable PCM source. Keep one ready player for every
	// variant, then add capacity only when the concurrency limit is larger.
	// The global playingCountLocked cap still limits simultaneous playback.
	total := max(variantCount, maxInstances)
	counts := make([]int, variantCount)
	for i := range total {
		counts[i%variantCount]++
	}
	return counts
}

func (m *Manager) prepareMusicPlayers() error {
	for _, key := range sortedMusicKeys(m.catalog.Music.Tracks) {
		def := m.catalog.Music.Tracks[key]
		asset := m.catalog.musicAssets[key]
		track := &musicTrack{definition: def, loop: asset.loop}
		for range 2 {
			stream, err := vorbis.DecodeF32(bytes.NewReader(asset.data))
			if err != nil {
				return fmt.Errorf("prepare music %q: %w", key, err)
			}
			player, err := m.context.NewPlayerF32(stream)
			if err != nil {
				return fmt.Errorf("prepare music player %q: %w", key, err)
			}
			player.SetVolume(0)
			track.players = append(track.players, player)
		}
		m.musicTracks[key] = track
		for _, biome := range def.Biomes {
			m.musicBiome[biome] = key
		}
		for _, boss := range def.Bosses {
			m.musicBoss[boss] = key
		}
	}
	return nil
}

func loadVolumeSettings(path string) VolumeSettings {
	settings := defaultVolumeSettings()
	if strings.TrimSpace(path) == "" {
		return settings
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return settings
	}
	var saved VolumeSettings
	if err := json.Unmarshal(raw, &saved); err != nil {
		return settings
	}
	settings.Master = clampVolume(saved.Master)
	settings.SFX = clampVolume(saved.SFX)
	settings.Music = clampVolume(saved.Music)
	return settings
}

func clampVolume(volume float64) float64 {
	if math.IsNaN(volume) || volume < 0 {
		return 0
	}
	if volume > 1 {
		return 1
	}
	return volume
}

func (m *Manager) saveVolumeSettings(settings VolumeSettings) error {
	if strings.TrimSpace(m.settingsPath) == "" {
		return nil
	}
	dir := filepath.Dir(m.settingsPath)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(settings, "", "  ")
	if err != nil {
		return err
	}
	raw = append(raw, '\n')
	tmp, err := os.CreateTemp(dir, ".audio_settings_*.tmp")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	ok := false
	defer func() {
		_ = tmp.Close()
		if !ok {
			_ = os.Remove(tmpPath)
		}
	}()
	if err := tmp.Chmod(0o600); err != nil {
		return err
	}
	if _, err := tmp.Write(raw); err != nil {
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpPath, m.settingsPath); err != nil {
		return err
	}
	ok = true
	return nil
}

// Volume returns the persisted user volume for one slider.
func (m *Manager) Volume(channel VolumeChannel) float64 {
	if m == nil {
		return 0
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	switch channel {
	case VolumeMaster:
		return m.volumes.Master
	case VolumeSFX:
		return m.volumes.SFX
	case VolumeMusic:
		return m.volumes.Music
	default:
		return 0
	}
}

// SetVolume updates one user slider and applies it to ready players immediately.
// Call SaveVolumes at the end of a keyboard adjustment or pointer drag.
func (m *Manager) SetVolume(channel VolumeChannel, volume float64) bool {
	if m == nil {
		return false
	}
	volume = clampVolume(volume)
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return false
	}
	changed := false
	switch channel {
	case VolumeMaster:
		changed = m.volumes.Master != volume
		m.volumes.Master = volume
	case VolumeSFX:
		changed = m.volumes.SFX != volume
		m.volumes.SFX = volume
	case VolumeMusic:
		changed = m.volumes.Music != volume
		m.volumes.Music = volume
	default:
		m.mu.Unlock()
		return false
	}
	if !changed {
		m.mu.Unlock()
		return false
	}
	m.refreshPlayerVolumesLocked()
	m.mu.Unlock()
	return true
}

// SaveVolumes atomically persists the current user volume settings.
func (m *Manager) SaveVolumes() error {
	if m == nil {
		return nil
	}
	m.mu.Lock()
	settings := m.volumes
	m.mu.Unlock()
	err := m.saveVolumeSettings(settings)
	if err != nil {
		fmt.Fprintf(os.Stderr, "[sound] failed to save volume settings: %v\n", err)
	}
	return err
}

func (m *Manager) soundVolumeLocked(def SoundDefinition, gain float64) float64 {
	// Effects is the user-facing channel for every non-music cue. The catalog's
	// ui/sfx bus remains an authored trim group, not another persisted slider.
	return m.catalog.Buses["master"] * m.catalog.Buses[def.Bus] * def.Volume * m.volumes.Master * m.volumes.SFX * clampVolume(gain)
}

func (m *Manager) musicVolumeLocked(trackKey string, gain float64) float64 {
	track := m.musicTracks[trackKey]
	if track == nil {
		return 0
	}
	duck := math.Pow(10, -m.duck.value/20)
	return m.catalog.Buses["master"] * m.catalog.Buses["music"] * track.definition.Volume * m.volumes.Master * m.volumes.Music * duck * gain
}

func (m *Manager) refreshPlayerVolumesLocked() {
	for key, variantPools := range m.pools {
		def := m.catalog.Sounds[key]
		for _, players := range variantPools {
			for _, player := range players {
				player.SetVolume(m.soundVolumeLocked(def, m.playerGains[player]))
			}
		}
	}
	m.refreshMusicVolumesLocked()
}

func (m *Manager) refreshMusicVolumesLocked() {
	for _, voice := range m.musicVoices {
		voice.player.SetVolume(m.musicVolumeLocked(voice.trackKey, voice.fade.value))
	}
}

// Global returns the loaded manager, or nil in tests/tools that do not load it.
func Global() *Manager {
	return global
}

// ValidateSoundKeys checks the contract between gameplay events and the loaded
// data-driven catalog before the game starts.
func (m *Manager) ValidateSoundKeys(keys []string) error {
	if m == nil {
		return fmt.Errorf("sound manager is unavailable")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return fmt.Errorf("sound manager is closed")
	}
	return m.catalog.ValidateSoundKeys(keys)
}

// ValidateSoundKeys fails on a key the catalog defines no sound for.
func (c *Catalog) ValidateSoundKeys(keys []string) error {
	missing := make([]string, 0)
	for _, key := range keys {
		if _, ok := c.Sounds[key]; !ok {
			missing = append(missing, key)
		}
	}
	if len(missing) > 0 {
		sort.Strings(missing)
		return fmt.Errorf("sound catalog missing required gameplay keys: %s", strings.Join(missing, ", "))
	}
	return nil
}

// ValidateSchoolSounds checks that every magic school used by gameplay has a
// catalog route to a validated sound event.
func (m *Manager) ValidateSchoolSounds(schools []string) error {
	if m == nil {
		return fmt.Errorf("sound manager is unavailable")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return fmt.Errorf("sound manager is closed")
	}
	missing := make([]string, 0)
	for _, rawSchool := range schools {
		school := strings.ToLower(strings.TrimSpace(rawSchool))
		if m.catalog.SchoolSounds[school] == "" {
			missing = append(missing, school)
		}
	}
	if len(missing) > 0 {
		sort.Strings(missing)
		return fmt.Errorf("sound catalog missing magic school routes: %s", strings.Join(missing, ", "))
	}
	return nil
}

// ValidateWeaponCategories checks that every non-magic projectile weapon
// category used by gameplay has an explicit catalog route.
func (m *Manager) ValidateWeaponCategories(categories []string) error {
	if m == nil {
		return fmt.Errorf("sound manager is unavailable")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return fmt.Errorf("sound manager is closed")
	}
	missing := make([]string, 0)
	for _, rawCategory := range categories {
		category := strings.ToLower(strings.TrimSpace(rawCategory))
		if m.catalog.WeaponCategorySounds[category] == "" {
			missing = append(missing, category)
		}
	}
	if len(missing) > 0 {
		sort.Strings(missing)
		return fmt.Errorf("sound catalog missing ranged weapon category routes: %s", strings.Join(missing, ", "))
	}
	return nil
}

// ValidateMusicBiomes rejects catalog typos while allowing known biomes to
// intentionally have no soundtrack.
func (m *Manager) ValidateMusicBiomes(knownBiomes []string) error {
	return m.validateMusicRoutes("biomes", knownBiomes, func() map[string]string { return m.musicBiome })
}

// ValidateMusicBosses rejects a track of a monster that is no boss.
func (m *Manager) ValidateMusicBosses(knownBosses []string) error {
	return m.validateMusicRoutes("bosses", knownBosses, func() map[string]string { return m.musicBoss })
}

func (m *Manager) validateMusicRoutes(kind string, knownRoutes []string, routes func() map[string]string) error {
	if m == nil {
		return fmt.Errorf("sound manager is unavailable")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return fmt.Errorf("sound manager is closed")
	}
	known := make(map[string]struct{}, len(knownRoutes))
	for _, route := range knownRoutes {
		known[strings.ToLower(strings.TrimSpace(route))] = struct{}{}
	}
	unknown := make([]string, 0)
	for route := range routes() {
		if _, ok := known[route]; !ok {
			unknown = append(unknown, route)
		}
	}
	if len(unknown) > 0 {
		sort.Strings(unknown)
		return fmt.Errorf("sound catalog references unknown music %s: %s", kind, strings.Join(unknown, ", "))
	}
	return nil
}

// PlaySchoolWithGain resolves normal or offensive school routing and applies a
// per-play gain used by distance-attenuated world sounds.
func (m *Manager) PlaySchoolWithGain(school string, offensive bool, gain float64) bool {
	if m == nil {
		return false
	}
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return false
	}
	normalized := strings.ToLower(strings.TrimSpace(school))
	key := ""
	if offensive {
		key = m.catalog.OffensiveSchoolSounds[normalized]
	}
	if key == "" {
		key = m.catalog.SchoolSounds[normalized]
	}
	m.mu.Unlock()
	if key == "" {
		return false
	}
	return m.PlayWithGain(key, gain)
}

// PlayWeaponCategoryWithGain resolves an explicitly authored ranged weapon
// category route and applies a per-play gain.
func (m *Manager) PlayWeaponCategoryWithGain(category string, gain float64) bool {
	if m == nil {
		return false
	}
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return false
	}
	key := m.catalog.WeaponCategorySounds[strings.ToLower(strings.TrimSpace(category))]
	m.mu.Unlock()
	if key == "" {
		return false
	}
	return m.PlayWithGain(key, gain)
}

// Play starts one variant of key if its cooldown and concurrency cap allow it.
func (m *Manager) Play(key string) bool {
	return m.PlayWithGain(key, 1)
}

// PlayWithGain starts one variant with an additional per-play gain.
func (m *Manager) PlayWithGain(key string, gain float64) bool {
	if m == nil {
		return false
	}
	gain = clampVolume(gain)
	if gain <= 0 {
		return false
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return false
	}
	def, ok := m.catalog.Sounds[key]
	if !ok {
		return false
	}
	now := time.Now()
	if last := m.lastPlayed[key]; !last.IsZero() && now.Sub(last) < time.Duration(def.CooldownMS)*time.Millisecond {
		return false
	}
	if m.playingCountLocked(key) >= def.MaxInstances {
		return false
	}
	variantPools := m.pools[key]
	variant, player := m.pickIdleVariantPlayerLocked(key, variantPools)
	if player == nil {
		return false
	}
	if err := player.Rewind(); err != nil {
		return false
	}
	m.playerGains[player] = gain
	volume := m.soundVolumeLocked(def, gain)
	player.SetVolume(volume)
	player.Play()
	m.lastPlayed[key] = now
	m.duckForCueLocked(def, volume, now.Add(pcmDuration(len(m.catalog.samples[key][variant]), m.catalog.SampleRate)), now)
	return true
}

// duckForCueLocked ducks the music under a cue that is heard: one silenced by
// the Effects or Master slider leaves the music alone.
func (m *Manager) duckForCueLocked(def SoundDefinition, volume float64, until, now time.Time) {
	if def.DuckMusicDB > 0 && volume > 0 {
		m.duckMusicLocked(def.DuckMusicDB, until, now)
	}
}

// duckCue is one ducking cue still sounding: its depth in dB and its end.
type duckCue struct {
	db    float64
	until time.Time
}

// duckMusicLocked lowers the music by db while the cue plays, until until.
// Update releases it.
func (m *Manager) duckMusicLocked(db float64, until, now time.Time) {
	before := m.duck.value
	m.ducks = append(m.ducks, duckCue{db: db, until: until})
	m.retargetDuckLocked(now)
	if m.duck.value != before {
		m.refreshMusicVolumesLocked() // the dip moved since the last update
	}
}

// retargetDuckLocked heads the dip for the deepest cue still sounding (0 once
// none is), from where it is, never jumping. It falls at that cue's attack
// pace and rises at the pace of the release under way, or of releasing the
// dip it leaves; a full attack or release takes the authored time.
func (m *Manager) retargetDuckLocked(now time.Time) {
	m.duck.advanceLinear(now)
	target := 0.0
	for _, c := range m.ducks {
		target = max(target, c.db)
	}
	if target == m.duck.to {
		return
	}
	value := m.duck.value
	if target == value {
		m.duck.start(target, 0, now)
		return
	}
	var perDB float64 // nanoseconds per dB of this move
	switch {
	case target > value:
		perDB = float64(time.Duration(m.catalog.Music.DuckAttackMS)*time.Millisecond) / target
	case m.duck.duration > 0 && m.duck.to < m.duck.from:
		perDB = float64(m.duck.duration) / (m.duck.from - m.duck.to) // keep the rise under way
	default:
		perDB = float64(time.Duration(m.catalog.Music.DuckReleaseMS)*time.Millisecond) / value
	}
	m.duck.start(target, time.Duration(math.Abs(target-value)*perDB), now)
}

// updateDuckLocked drops the cues that ended and applies the dip to music.
func (m *Manager) updateDuckLocked(now time.Time) {
	if len(m.ducks) == 0 && m.duck.value == 0 {
		return
	}
	before := m.duck.value
	sounding := m.ducks[:0]
	for _, c := range m.ducks {
		if now.Before(c.until) {
			sounding = append(sounding, c)
		}
	}
	m.ducks = sounding
	m.retargetDuckLocked(now)
	m.duck.advanceLinear(now)
	if m.duck.value != before {
		m.refreshMusicVolumesLocked()
	}
}

func (m *Manager) pickIdleVariantPlayerLocked(key string, variantPools [][]*audio.Player) (int, *audio.Player) {
	if len(variantPools) == 0 {
		return 0, nil
	}
	start := m.pickVariantLocked(key, len(variantPools))
	for offset := range len(variantPools) {
		variant := (start + offset) % len(variantPools)
		if player := firstIdlePlayer(variantPools[variant]); player != nil {
			m.lastVariant[key] = variant
			return variant, player
		}
	}
	return 0, nil
}

func (m *Manager) playingCountLocked(key string) int {
	count := 0
	for _, players := range m.pools[key] {
		for _, player := range players {
			if player.IsPlaying() {
				count++
			}
		}
	}
	return count
}

func firstIdlePlayer(players []*audio.Player) *audio.Player {
	for _, player := range players {
		if !player.IsPlaying() {
			return player
		}
	}
	return nil
}

func (m *Manager) pickVariantLocked(key string, count int) int {
	if count <= 1 {
		return 0
	}
	last, seen := m.lastVariant[key]
	pick := m.random.Intn(count)
	if seen && pick == last {
		pick = (pick + 1 + m.random.Intn(count-1)) % count
	}
	return pick
}

// MusicScene selects which part of the soundtrack owns playback.
type MusicScene uint8

const (
	MusicLocation MusicScene = iota
	MusicBoss
	MusicMainMenu
)

// SetMusicState resumes location music or starts a new menu or boss theme: in
// MusicBoss the track of that boss (a monster key), else boss_track.
// A voice still fading out is reused on a quick return. An unassigned
// location or menu fades to silence.
func (m *Manager) SetMusicState(biome string, scene MusicScene, boss string) {
	if m == nil {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return
	}
	trackKey := m.musicBiome[strings.ToLower(strings.TrimSpace(biome))]
	fadeDuration := time.Duration(m.catalog.Music.CrossfadeMS) * time.Millisecond
	startMode := musicStartResume
	switch {
	case scene == MusicMainMenu:
		trackKey = m.catalog.Music.MenuTrack
		startMode = musicStartFresh
	case scene == MusicBoss && m.catalog.Music.BossTrack != "":
		trackKey = m.catalog.Music.BossTrack
		if own := m.musicBoss[strings.ToLower(boss)]; own != "" {
			trackKey = own
		}
		fadeDuration = time.Duration(m.catalog.Music.BossCrossfadeMS) * time.Millisecond
		startMode = musicStartFresh
	}
	if trackKey == m.desiredMusic {
		return
	}
	m.desiredMusic = trackKey
	now := time.Now()
	var reused *musicVoice
	var bestRemaining time.Duration
	track := m.musicTracks[trackKey]
	if track != nil {
		for _, voice := range m.musicVoices {
			if voice.trackKey != trackKey || !voice.player.IsPlaying() {
				continue
			}
			remaining := track.loop.end - voice.player.Position()
			if remaining > bestRemaining {
				reused = voice
				bestRemaining = remaining
			}
		}
	}
	for _, voice := range m.musicVoices {
		if voice == reused {
			continue
		}
		m.fadeMusicVoiceLocked(voice, 0, fadeDuration, true, now)
	}
	if reused != nil {
		m.fadeMusicVoiceLocked(reused, 1, fadeDuration, false, now)
		return
	}
	if trackKey != "" {
		_ = m.startMusicVoiceLocked(trackKey, fadeDuration, now, startMode)
	}
}

func (m *Manager) startMusicVoiceLocked(trackKey string, fadeDuration time.Duration, now time.Time, mode musicStartMode) *musicVoice {
	track := m.musicTracks[trackKey]
	if track == nil {
		return nil
	}
	inUse := func(candidate musicPlayer) bool {
		for _, voice := range m.musicVoices {
			if voice.player == candidate {
				return true
			}
		}
		return false
	}
	var player musicPlayer
	if mode == musicStartResume && track.resume != nil && !inUse(track.resume) {
		player = track.resume
	}
	for _, candidate := range track.players {
		if player == nil && !inUse(candidate) {
			player = candidate
			break
		}
	}
	if player == nil {
		return nil
	}
	player.Pause()
	loopFade := time.Duration(m.catalog.Music.LoopCrossfadeMS) * time.Millisecond
	switch {
	case mode == musicStartFresh:
		if err := player.SetPosition(0); err != nil {
			return nil
		}
	case mode == musicStartLoop || player.Position() >= track.loop.end-loopFade:
		// A repeat, or a resume too close to the loop end to be heard.
		if err := player.SetPosition(track.loop.start); err != nil {
			return nil
		}
	}
	if track.resume == player {
		track.resume = nil
	}
	voice := &musicVoice{trackKey: trackKey, player: player}
	voice.fade.start(1, fadeDuration, now)
	player.SetVolume(0)
	player.Play()
	m.musicVoices = append(m.musicVoices, voice)
	return voice
}

func (m *Manager) fadeMusicVoiceLocked(voice *musicVoice, target float64, duration time.Duration, stopAfter bool, now time.Time) {
	m.advanceMusicVoiceLocked(voice, now)
	voice.fade.start(target, duration, now)
	voice.stopAfter = stopAfter
}

func linearGain(from, to, progress float64) float64 {
	return from + (to-from)*min(1, max(0, progress))
}

func equalPowerGain(from, to, progress float64) float64 {
	if progress <= 0 {
		return from
	}
	if progress >= 1 {
		return to
	}
	return math.Sqrt((1-progress)*from*from + progress*to*to)
}

func (m *Manager) advanceMusicVoiceLocked(voice *musicVoice, now time.Time) bool {
	before := voice.fade.value
	done := voice.fade.advance(now)
	if voice.fade.value != before {
		voice.player.SetVolume(m.musicVolumeLocked(voice.trackKey, voice.fade.value))
	}
	return done
}

func (m *Manager) beginLoopCrossfadeLocked(now time.Time) {
	if m.desiredMusic == "" {
		return
	}
	var current *musicVoice
	for _, voice := range m.musicVoices {
		if voice.trackKey == m.desiredMusic && !voice.stopAfter {
			current = voice
			break
		}
	}
	if current == nil {
		_ = m.startMusicVoiceLocked(m.desiredMusic, time.Duration(m.catalog.Music.CrossfadeMS)*time.Millisecond, now, musicStartFresh)
		return
	}
	track := m.musicTracks[m.desiredMusic]
	loopFade := time.Duration(m.catalog.Music.LoopCrossfadeMS) * time.Millisecond
	if track == nil || current.player.Position() < track.loop.end-loopFade {
		return
	}
	if m.startMusicVoiceLocked(m.desiredMusic, loopFade, now, musicStartLoop) == nil {
		return
	}
	m.fadeMusicVoiceLocked(current, 0, loopFade, true, now)
}

// Update advances music envelopes and starts the standby player before a track
// reaches its end. Short SFX players remain pooled and need no per-tick work.
func (m *Manager) Update() {
	if m == nil {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return
	}
	now := time.Now()
	kept := m.musicVoices[:0]
	for _, voice := range m.musicVoices {
		fadeComplete := m.advanceMusicVoiceLocked(voice, now)
		if fadeComplete && voice.stopAfter {
			voice.player.Pause()
			if voice.trackKey != m.desiredMusic {
				m.rememberMusicResumeLocked(voice)
			}
			continue
		}
		kept = append(kept, voice)
	}
	m.musicVoices = kept
	m.beginLoopCrossfadeLocked(now)
	m.updateDuckLocked(now)
}

func (m *Manager) rememberMusicResumeLocked(voice *musicVoice) {
	track := m.musicTracks[voice.trackKey]
	if track == nil || voice.player == nil {
		return
	}
	candidateRemaining := musicResumeRemaining(track, voice.player, m.catalog.Music.LoopCrossfadeMS)
	savedRemaining := musicResumeRemaining(track, track.resume, m.catalog.Music.LoopCrossfadeMS)
	if track.resume == nil || candidateRemaining > savedRemaining {
		track.resume = voice.player
	}
}

func musicResumeRemaining(track *musicTrack, player musicPlayer, loopCrossfadeMS int) time.Duration {
	if track == nil || player == nil {
		return 0
	}
	position := player.Position()
	loopFade := time.Duration(loopCrossfadeMS) * time.Millisecond
	if position < 0 || position >= track.loop.end-loopFade {
		return 0
	}
	return track.loop.end - position
}

// Close stops every pooled player and drops the pools; Ebitengine frees a
// player once nothing references it (Player.Close is deprecated as of v2.10).
// The process-wide context is owned by Ebiten and intentionally remains alive
// until process exit.
func (m *Manager) Close() {
	if m == nil {
		return
	}
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return
	}
	for _, variantPools := range m.pools {
		for _, players := range variantPools {
			for _, player := range players {
				player.PauseAndStopReading()
			}
		}
	}
	for _, track := range m.musicTracks {
		for _, player := range track.players {
			player.PauseAndStopReading()
		}
	}
	m.pools = nil
	m.playerGains = nil
	m.musicTracks = nil
	m.musicVoices = nil
	m.closed = true
	if global == m {
		global = nil
	}
	settings := m.volumes
	m.mu.Unlock()
	if err := m.saveVolumeSettings(settings); err != nil {
		fmt.Fprintf(os.Stderr, "[sound] failed to save volume settings on close: %v\n", err)
	}
}
