package game

import (
	"fmt"
	"io/fs"
	"math/rand/v2"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"

	uitext "ugataima/assets/text"
	"ugataima/internal/character"
	"ugataima/internal/config"
	"ugataima/internal/monster"
	"ugataima/internal/quests"
	"ugataima/internal/spritecatalog"
	"ugataima/internal/strictyaml"
	"ugataima/internal/world"
)

// Camp talk: the heroes speak at rest (assets/camp_talk/,
// docs/camp-talk-plan.md). A rest carries at most one scene of 1-4 lines,
// after the captain's words: a reaction to what he said, else a scene about a
// kill, a fall, a level or a promotion since the last rest, else an event
// scene a story beat, a quest or a region opened, else - by chance - ordinary
// talk. A scene plays once a run.

type campTalkKind string

const (
	campTalkOruun campTalkKind = "oruun"
	campTalkEvent campTalkKind = "event"
	campTalkSolo  campTalkKind = "solo"
	campTalkPair  campTalkKind = "pair"
	campTalkGroup campTalkKind = "group"
)

// campTalkFact is a kind of event the heroes can talk about at the next rests.
type campTalkFact string

const (
	campFactKilled   campTalkFact = "killed"
	campFactFell     campTalkFact = "fell"
	campFactLevelUp  campTalkFact = "level_up"
	campFactPromoted campTalkFact = "promoted"
	campFactOruun    campTalkFact = "oruun_line" // a kill line he said
)

// campTalkBoss is the killed key any boss answers.
const campTalkBoss = "boss"

// campTalkNoForm is the form condition's value for an unpromoted hero; the
// others are the promotion keys.
const campTalkNoForm = "none"

func campTalkForms() []string { return append(character.PromotionKeys(), campTalkNoForm) }

type campTalkHeader struct {
	// Traits is the closed set roles and voices pick from.
	Traits []string `yaml:"traits"`
	// Coverage is what the shipped talk must reach per hero and pair
	// (enforced by a test, raised with each content batch).
	Coverage campTalkCoverage `yaml:"coverage"`
	// MaxTextChars caps a line's length with names filled in: two rows of the
	// camp strip at its narrowest.
	MaxTextChars int                      `yaml:"max_text_chars"`
	Voices       map[string]campTalkVoice `yaml:"voices"`
}

type campTalkCatalog struct {
	campTalkHeader
	Scenes []campTalkScene

	pronouns    map[string]string // roster key -> its set of pronounSets
	pronounSets map[string]config.PronounForms
	classes     map[string]string // roster key -> class key
	killed      map[string]bool   // monster keys (and boss) some scene waits for
	sceneIDs    map[string]bool
}

type campTalkCoverage struct {
	Solo  int `yaml:"solo"`
	Oruun int `yaml:"oruun"`
	Pair  int `yaml:"pair"`
}

type campTalkVoice struct {
	Traits []string `yaml:"traits"`
}

// campTalkRole is a cast slot filled by trait instead of by name.
type campTalkRole struct {
	Trait    string `yaml:"trait,omitempty"`
	NotTrait string `yaml:"not_trait,omitempty"`
}

type campTalkScene struct {
	ID    string                  `yaml:"id"`
	Kind  campTalkKind            `yaml:"kind"`
	Cast  []string                `yaml:"cast,omitempty"`
	Roles map[string]campTalkRole `yaml:"roles,omitempty"`
	If    campTalkIf              `yaml:"if,omitempty"`
	// After lists scenes, story events or captain lines that must all be
	// seen; Until lists those of which any one closes the scene.
	After []string       `yaml:"after,omitempty"`
	Until []string       `yaml:"until,omitempty"`
	Lines []campTalkLine `yaml:"lines"`

	source  string   // file for validation errors
	index   int      // position in that file's scenes list
	roles   []string // role names in a fixed order
	chained bool     // a chain links it to another scene: a hero's or a pair's story
}

// campTalkIf holds the conditions a scene needs, all of them. A list of keys
// holds when any one does; a list of participants needs every one.
type campTalkIf struct {
	Night      bool              `yaml:"night,omitempty"`
	Hurt       bool              `yaml:"hurt,omitempty"`
	Scene      []string          `yaml:"scene,omitempty"`
	Region     []string          `yaml:"region,omitempty"`
	QuestDone  []string          `yaml:"quest_done,omitempty"`
	QuestPaid  []string          `yaml:"quest_claimed,omitempty"`
	Killed     []string          `yaml:"killed,omitempty"`
	Fell       []string          `yaml:"fell,omitempty"`
	LevelUp    []string          `yaml:"level_up,omitempty"`
	Promoted   []string          `yaml:"promoted,omitempty"`
	Form       map[string]string `yaml:"form,omitempty"`
	WasCaptive []string          `yaml:"was_captive,omitempty"`
	OruunLine  []string          `yaml:"oruun_line,omitempty"`
	OruunTopic []string          `yaml:"oruun_topic,omitempty"`
	RestsMin   int               `yaml:"rests_min,omitempty"`
}

// answersEvent: the scene answers an event that passes (a kill, a fall, a
// level, a promotion). An event scene without one waits on a gate - a story
// beat, a quest, a region.
func (f campTalkIf) answersEvent() bool {
	return len(f.Killed) > 0 || len(f.Fell) > 0 || len(f.LevelUp) > 0 || len(f.Promoted) > 0
}

// storyBeat: a story event in after, or a quest done or claimed, gates the scene.
func (s *campTalkScene) storyBeat() bool {
	return len(s.If.QuestDone) > 0 || len(s.If.QuestPaid) > 0 || slices.ContainsFunc(s.After, func(id string) bool { return storyEvent(id) != nil })
}

type campTalkLine struct {
	By       string            `yaml:"by"`
	Text     string            `yaml:"text"`
	Variants map[string]string `yaml:"variants,omitempty"`
}

var globalCampTalk *campTalkCatalog

// campHeroKey is a hero's key in camp talk (character.HeroNameKey).
func campHeroKey(c *character.MMCharacter) string {
	return character.HeroNameKey(c.Name)
}

const (
	CampTalkDir        = "assets/camp_talk"
	campTalkIndexFile  = "catalog.yaml"
	campTalkSharedFile = "shared.yaml"
)

func readCampTalkFile(path string, dst any) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("camp talk: %w", err)
	}
	if err := strictyaml.Decode(data, dst); err != nil {
		return fmt.Errorf("camp talk: %s: %w", path, err)
	}
	return nil
}

// LoadCampTalk assembles the whole catalog before resolving any scene IDs.
// Story events and the captain load first, since scenes gate on them.
func LoadCampTalk(dir string, cfg *config.Config, qm *quests.QuestManager, wm *world.WorldManager) error {
	path := filepath.Join(dir, campTalkIndexFile)
	var cat campTalkCatalog
	if err := readCampTalkFile(path, &cat.campTalkHeader); err != nil {
		return err
	}
	if err := cat.loadScenes(dir, campTalkRoster(cfg)); err != nil {
		return err
	}
	return cat.install(path, cfg, qm, wm)
}

func campTalkRoster(cfg *config.Config) []config.RosterEntry {
	active, captives, recruits := character.StartingRoster(cfg)
	return slices.Concat(active, captives, recruits)
}

func (cat *campTalkCatalog) install(path string, cfg *config.Config, qm *quests.QuestManager, wm *world.WorldManager) error {
	if err := cat.validate(path, cfg, qm, wm); err != nil {
		return err
	}
	globalCampTalk = cat
	return nil
}

// A pair belongs to the later roster entry, regardless of speaking order.
// Appending a recruit never moves existing scenes or adds a second file list.
func (cat *campTalkCatalog) loadScenes(dir string, roster []config.RosterEntry) error {
	files := []string{campTalkSharedFile}
	owners := make(map[string]campTalkOwner, len(roster))
	for i, hero := range roster {
		key := character.HeroNameKey(hero.Name)
		// A dot name would be skipped as metadata (rejectUnreadCampTalkFiles).
		if !filepath.IsLocal(key) || filepath.Base(key) != key || strings.HasPrefix(key, ".") {
			return fmt.Errorf("camp talk: invalid hero filename %q", key)
		}
		owner := campTalkOwner{rank: i, hero: filepath.Join("heroes", key+".yaml")}
		files = append(files, owner.hero)
		if i > 0 {
			owner.pairs = filepath.Join("pairs", key+".yaml")
			files = append(files, owner.pairs)
		}
		owners[key] = owner
	}
	if err := rejectUnreadCampTalkFiles(dir, append(files, campTalkIndexFile)); err != nil {
		return err
	}
	for _, file := range files {
		path := filepath.Join(dir, file)
		var part struct {
			Scenes []campTalkScene `yaml:"scenes"`
		}
		if err := readCampTalkFile(path, &part); err != nil {
			return err
		}
		if len(part.Scenes) == 0 {
			return fmt.Errorf("camp talk: %s: missing or empty scenes", path)
		}
		for i := range part.Scenes {
			s := &part.Scenes[i]
			s.source, s.index = path, i
			if want := s.file(owners); want != "" && file != want {
				return fmt.Errorf("camp talk: %s: scenes.%s belongs in %s", path, s.ID, want)
			}
		}
		cat.Scenes = append(cat.Scenes, part.Scenes...)
	}
	return nil
}

// Every YAML file in the folder is one the roster reads. A misspelled hero or
// a pair filed under the first roster entry would otherwise ship unread. Dot
// files are editor and OS metadata, never content. Links inside the folder are
// refused: the walk would not enter a linked folder, but the reads would.
func rejectUnreadCampTalkFiles(dir string, read []string) error {
	root, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return fmt.Errorf("camp talk: %w", err)
	}
	return filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return fmt.Errorf("camp talk: %w", err)
		}
		if path == root {
			return nil
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return fmt.Errorf("camp talk: %w", err)
		}
		if strings.HasPrefix(entry.Name(), ".") {
			if entry.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if entry.Type()&fs.ModeSymlink != 0 {
			return fmt.Errorf("camp talk: %s: links are not read here; use a real file or folder", filepath.Join(dir, rel))
		}
		if ext := filepath.Ext(path); entry.IsDir() || ext != ".yaml" && ext != ".yml" {
			return nil
		}
		if !slices.Contains(read, rel) {
			return fmt.Errorf("camp talk: %s: no roster hero reads this file", filepath.Join(dir, rel))
		}
		return nil
	})
}

type campTalkOwner struct {
	rank        int
	hero, pairs string
}

func (s *campTalkScene) file(owners map[string]campTalkOwner) string {
	if len(s.Roles) == 0 {
		switch len(s.Cast) {
		case 1:
			return owners[s.Cast[0]].hero
		case 2:
			a, b := owners[s.Cast[0]], owners[s.Cast[1]]
			if a.rank > b.rank {
				return a.pairs
			}
			return b.pairs
		}
	}
	return campTalkSharedFile
}

var campTalkPlaceholder = regexp.MustCompile(`\{([^{}.]*)\.([^{}]*)\}`)

var campTalkRoleName = regexp.MustCompile(`^[a-z][a-z0-9_]*$`)

func (cat *campTalkCatalog) validate(source string, cfg *config.Config, qm *quests.QuestManager, wm *world.WorldManager) error {
	bad := func(key, format string, args ...any) error {
		return fmt.Errorf("camp talk: %s: %s: %s", source, key, fmt.Sprintf(format, args...))
	}
	traits := map[string]bool{}
	for i, trait := range cat.Traits {
		if !campTalkRoleName.MatchString(trait) || traits[trait] {
			return bad(fmt.Sprintf("traits[%d]", i), "%q is not a lowercase word or repeats", trait)
		}
		traits[trait] = true
	}
	if c := cat.Coverage; c.Solo < 0 || c.Oruun < 0 || c.Pair < 0 {
		return bad("coverage", "quotas must not be negative")
	}
	if cat.MaxTextChars < 1 {
		return bad("max_text_chars", "must be at least 1, got %d", cat.MaxTextChars)
	}

	cat.pronouns, cat.classes = map[string]string{}, map[string]string{}
	cat.pronounSets = cfg.Characters.PronounSets
	longest := 0
	// Every roster hero has a name of its own (character.ValidateRoster).
	for _, e := range campTalkRoster(cfg) {
		key := character.HeroNameKey(e.Name)
		if _, ok := cat.pronounSets[e.Pronouns]; !ok {
			return bad("voices", "roster hero %q names no set of config.yaml characters.pronoun_sets", e.Name)
		}
		cat.pronouns[key] = e.Pronouns
		cat.classes[key] = e.Class
		longest = max(longest, len(e.Name))
	}
	for key := range cat.pronouns {
		if _, ok := cat.Voices[key]; !ok {
			return bad("voices", "roster hero %q has no voice", key)
		}
	}
	for key, v := range cat.Voices {
		if _, ok := cat.pronouns[key]; !ok {
			return bad("voices."+key, "not a roster hero")
		}
		if len(v.Traits) == 0 {
			return bad("voices."+key+".traits", "a voice needs at least one trait")
		}
		for i, trait := range v.Traits {
			if !traits[trait] || slices.Contains(v.Traits[:i], trait) {
				return bad("voices."+key+".traits", "%q is not in traits or repeats", trait)
			}
		}
	}

	cat.sceneIDs = map[string]bool{}
	for _, s := range cat.Scenes {
		source = s.source
		if !campTalkRoleName.MatchString(s.ID) || cat.sceneIDs[s.ID] {
			return bad(fmt.Sprintf("scenes[%d].id", s.index), "%q is not a lowercase id or repeats", s.ID)
		}
		// after/until resolve an id against the three catalogs: it must mean one thing.
		if storyEvent(s.ID) != nil || watcherLine(s.ID) != nil {
			return bad("scenes."+s.ID, "the id is also a story event or a captain line")
		}
		cat.sceneIDs[s.ID] = true
	}

	// A hero can be promoted only with promoted art (canPromote); without an
	// asset tree (headless fixtures) the check is skipped.
	art, _ := spritecatalog.BuildIndex()
	promotable := func(hero string, kind character.Promotion) bool {
		if len(art) == 0 {
			return true
		}
		keys := promotionArtKeys(hero, cat.classes[hero], kind)
		return art[keys[0]] != "" || art[keys[1]] != ""
	}
	campScenes := map[string]bool{cfg.Camping.DefaultScene: true}
	if wm != nil {
		for _, biome := range wm.Biomes {
			if biome.CampScene != "" {
				campScenes[biome.CampScene] = true
			}
		}
	}
	cat.killed = map[string]bool{}
	for i := range cat.Scenes {
		s := &cat.Scenes[i]
		source = s.source
		at := "scenes." + s.ID
		s.roles = make([]string, 0, len(s.Roles))
		for name := range s.Roles {
			s.roles = append(s.roles, name)
		}
		sort.Strings(s.roles)
		participants := map[string]bool{}
		for _, key := range s.Cast {
			if _, ok := cat.pronouns[key]; !ok || participants[key] {
				return bad(at+".cast", "%q is not a roster hero or repeats", key)
			}
			participants[key] = true
		}
		for _, name := range s.roles {
			role := s.Roles[name]
			if !campTalkRoleName.MatchString(name) {
				return bad(at+".roles", "%q is not a lowercase name", name)
			}
			if _, hero := cat.pronouns[name]; hero {
				return bad(at+".roles."+name, "a role cannot take a hero's name")
			}
			for _, trait := range []string{role.Trait, role.NotTrait} {
				if trait != "" && !traits[trait] {
					return bad(at+".roles."+name, "trait %q is not in traits", trait)
				}
			}
			if role.Trait != "" && role.Trait == role.NotTrait {
				return bad(at+".roles."+name, "trait and not_trait are the same")
			}
			participants[name] = true
		}
		count := len(participants)
		if count < 1 || count > 4 {
			return bad(at, "a scene casts 1 to 4 heroes, not %d", count)
		}
		f := s.If
		oruun := len(f.OruunLine) > 0 || len(f.OruunTopic) > 0
		event := f.answersEvent()
		storyGate := s.storyBeat() || len(f.Region) > 0
		switch s.Kind {
		case campTalkOruun:
			if !oruun || event {
				return bad(at+".kind", "an oruun scene answers oruun_line or oruun_topic and no event")
			}
		case campTalkEvent:
			if oruun || !event && !storyGate {
				return bad(at+".kind", "an event scene needs killed, fell, level_up, promoted, quest_done, quest_claimed, region or a story event in after, and no oruun condition")
			}
		case campTalkSolo, campTalkPair, campTalkGroup:
			if oruun || event {
				return bad(at+".kind", "%s talk takes no oruun or event condition; use kind oruun or event", s.Kind)
			}
			if want := map[campTalkKind]bool{campTalkSolo: count == 1, campTalkPair: count == 2, campTalkGroup: count >= 3}; !want[s.Kind] {
				return bad(at+".kind", "%s does not fit %d heroes", s.Kind, count)
			}
		default:
			return bad(at+".kind", "unknown kind %q", s.Kind)
		}
		for _, scene := range f.Scene {
			if !campScenes[scene] {
				return bad(at+".if.scene", "%q is no biome's camp scene", scene)
			}
		}
		for _, key := range f.Region {
			if wm == nil || wm.MapConfigs[key] == nil {
				return bad(at+".if.region", "unknown map %q", key)
			}
		}
		for key, ids := range map[string][]string{"quest_done": f.QuestDone, "quest_claimed": f.QuestPaid} {
			for _, id := range ids {
				if qm == nil || qm.Definitions()[id] == nil {
					return bad(at+".if."+key, "unknown quest %q", id)
				}
			}
		}
		for _, key := range f.Killed {
			if key != campTalkBoss {
				if err := validateMonsterKeys(at+".if.killed", []string{key}); err != nil {
					return bad(at+".if.killed", "%v", err)
				}
			}
			cat.killed[key] = true
		}
		for _, id := range f.OruunLine {
			if watcherLine(id) == nil {
				return bad(at+".if.oruun_line", "%q is not a captain line", id)
			}
		}
		for _, topic := range f.OruunTopic {
			if globalWatcher == nil || !slices.Contains(globalWatcher.Topics, topic) {
				return bad(at+".if.oruun_topic", "%q is not a captain topic", topic)
			}
		}
		for key, list := range map[string][]string{"fell": f.Fell, "level_up": f.LevelUp, "promoted": f.Promoted, "was_captive": f.WasCaptive} {
			for _, who := range list {
				if !participants[who] {
					return bad(at+".if."+key, "%q is not in the scene's cast or roles", who)
				}
			}
		}
		for who, form := range f.Form {
			if !participants[who] || !slices.Contains(campTalkForms(), form) {
				return bad(at+".if.form", "%s: %s must be a participant and one of %v", who, form, campTalkForms())
			}
			if kind, ok := character.PromotionByKey(form); ok && slices.Contains(s.Cast, who) && !promotable(who, kind) {
				return bad(at+".if.form", "%s can never become %s: no promoted art", who, form)
			}
		}
		for _, who := range f.Promoted {
			if slices.Contains(s.Cast, who) && !promotable(who, character.PromotionArchmage) && !promotable(who, character.PromotionLich) {
				return bad(at+".if.promoted", "%s can never be promoted: no promoted art", who)
			}
		}
		if f.RestsMin < 0 {
			return bad(at+".if.rests_min", "must not be negative")
		}
		known := func(id string) bool {
			return id != s.ID && (cat.sceneIDs[id] || storyEvent(id) != nil || watcherLine(id) != nil)
		}
		for key, ids := range map[string][]string{"after": s.After, "until": s.Until} {
			for _, id := range ids {
				if !known(id) {
					return bad(at+"."+key, "%q is not another scene, a story event or a captain line", id)
				}
			}
		}
		if len(s.Lines) < 1 || len(s.Lines) > 4 {
			return bad(at+".lines", "a scene has 1 to 4 lines")
		}
		for j, l := range s.Lines {
			lat := fmt.Sprintf("%s.lines[%d]", at, j)
			if !participants[l.By] {
				return bad(lat+".by", "%q is not in the scene's cast or roles", l.By)
			}
			texts := map[string]string{"text": l.Text}
			for hero, text := range l.Variants {
				role, isRole := s.Roles[l.By]
				if !isRole {
					return bad(lat+".variants", "only a role's line takes variants")
				}
				if _, ok := cat.pronouns[hero]; !ok || !cat.fitsRole(hero, role) || slices.Contains(s.Cast, hero) {
					return bad(lat+".variants."+hero, "not a hero who can fill role %s", l.By)
				}
				texts["variants."+hero] = text
			}
			for key, text := range texts {
				if err := campTalkTextError(text, participants, longest, cat.MaxTextChars); err != nil {
					return bad(lat+"."+key, "%v", err)
				}
			}
		}
	}
	// A chain that loops back on itself would never open.
	byID := make(map[string]*campTalkScene, len(cat.Scenes))
	for i := range cat.Scenes {
		byID[cat.Scenes[i].ID] = &cat.Scenes[i]
	}
	for i := range cat.Scenes {
		for _, id := range cat.Scenes[i].After {
			if next := byID[id]; next != nil {
				cat.Scenes[i].chained, next.chained = true, true
			}
		}
	}
	state := map[string]int{}
	var visit func(id string) bool
	visit = func(id string) bool {
		switch state[id] {
		case 1:
			return false
		case 2:
			return true
		}
		state[id] = 1
		for _, next := range byID[id].After {
			if cat.sceneIDs[next] && !visit(next) {
				return false
			}
		}
		state[id] = 2
		return true
	}
	for _, s := range cat.Scenes {
		if !visit(s.ID) {
			source = s.source
			return bad("scenes."+s.ID+".after", "the chain loops back to this scene")
		}
	}
	return nil
}

// campTalkTextError checks one line: ASCII, at most maxText characters once
// every placeholder holds its longest value, and each placeholder known.
func campTalkTextError(text string, participants map[string]bool, longestName, maxText int) error {
	var bad error
	expanded := campTalkPlaceholder.ReplaceAllStringFunc(text, func(p string) string {
		m := campTalkPlaceholder.FindStringSubmatch(p)
		if !participants[m[1]] {
			bad = fmt.Errorf("placeholder %s names no participant", p)
		} else if !campTalkField(m[2]) {
			bad = fmt.Errorf("placeholder %s: the field is name or a pronoun form (he, him, his; capitalized to start a sentence)", p)
		}
		return strings.Repeat("x", max(longestName, 5))
	})
	switch {
	case bad != nil:
		return bad
	case strings.TrimSpace(text) == "" || !config.IsASCII(text) || strings.ContainsAny(expanded, "{}"):
		return fmt.Errorf("text must be ASCII with whole placeholders")
	case len(expanded) > maxText:
		return fmt.Errorf("text runs to %d characters with names filled in, past max_text_chars %d", len(expanded), maxText)
	}
	return nil
}

// campTalkField: a placeholder's field is name or a pronoun form, the form
// capitalized to start a sentence.
func campTalkField(f string) bool {
	if f == "name" {
		return true
	}
	lower := strings.ToLower(f)
	_, ok := config.PronounForms{}.Form(lower)
	return ok && (f == lower || f == uitext.Capitalize(lower))
}

func (cat *campTalkCatalog) fitsRole(hero string, role campTalkRole) bool {
	traits := cat.Voices[hero].Traits
	return (role.Trait == "" || slices.Contains(traits, role.Trait)) &&
		(role.NotTrait == "" || !slices.Contains(traits, role.NotTrait))
}

// CampTalkState is the talk's run state, persisted whole.
type CampTalkState struct {
	// Seen lists the scenes played, in order, with the rest they played at.
	Seen []CampTalkSeen `json:"seen,omitempty"`
	// Events are what happened since the rests began to wait on them.
	Events []CampTalkEvent `json:"events,omitempty"`
	// Rests counts the run's rests.
	Rests int `json:"rests,omitempty"`
	// Captives are the heroes freed from the Mountain Prison this run.
	Captives []string `json:"captives,omitempty"`
}

type CampTalkSeen struct {
	ID   string `json:"id"`
	Rest int    `json:"rest"`
}

// CampTalkEvent is one thing that happened, waiting for a scene.
type CampTalkEvent struct {
	Fact      campTalkFact `json:"fact"`
	Key       string       `json:"key"` // a monster, a hero, or a captain line
	RestsLeft int          `json:"rests_left"`
}

func (s CampTalkState) clone() CampTalkState {
	return CampTalkState{Seen: slices.Clone(s.Seen), Events: slices.Clone(s.Events), Rests: s.Rests, Captives: slices.Clone(s.Captives)}
}

func (g *MMGame) resetCampTalk() { g.campTalk = CampTalkState{} }

// campTalkSaveState is the state for a save, nil when nothing happened yet.
func (g *MMGame) campTalkSaveState() *CampTalkState {
	s := g.campTalk.clone()
	if len(s.Seen) == 0 && len(s.Events) == 0 && s.Rests == 0 && len(s.Captives) == 0 {
		return nil
	}
	return &s
}

// restoreCampTalk takes a save's state, dropping scenes no longer authored.
// A save from before camp talk has no record of who the Mountain Prison held
// (a custom party jails any two heroes): its was_captive scenes wait for a
// new run.
func (g *MMGame) restoreCampTalk(save *GameSave) {
	g.resetCampTalk()
	if save.CampTalk == nil {
		return
	}
	g.campTalk = save.CampTalk.clone()
	if cat := globalCampTalk; cat != nil {
		g.campTalk.Seen = slices.DeleteFunc(g.campTalk.Seen, func(s CampTalkSeen) bool { return !cat.sceneIDs[s.ID] })
	}
}

// noteCampTalk records an event for the next rests; a repeat waits afresh.
func (g *MMGame) noteCampTalk(fact campTalkFact, key string) {
	if globalCampTalk == nil {
		return
	}
	wait := g.config.CampTalk.EventWaitRests
	for i := range g.campTalk.Events {
		if e := &g.campTalk.Events[i]; e.Fact == fact && e.Key == key {
			e.RestsLeft = wait
			return
		}
	}
	g.campTalk.Events = append(g.campTalk.Events, CampTalkEvent{Fact: fact, Key: key, RestsLeft: wait})
}

// noteCampTalkHero records a hero's own event (fell, level_up, promoted).
func (g *MMGame) noteCampTalkHero(fact campTalkFact, c *character.MMCharacter) {
	if c != nil {
		g.noteCampTalk(fact, campHeroKey(c))
	}
}

// noteCampTalkKill records a kill that counts for progress, when a scene
// waits for that monster or for any boss.
func (g *MMGame) noteCampTalkKill(m *monster.Monster3D) {
	cat := globalCampTalk
	if cat == nil {
		return
	}
	if cat.killed[m.Key] {
		g.noteCampTalk(campFactKilled, m.Key)
	}
	if m.IsBoss() && cat.killed[campTalkBoss] {
		g.noteCampTalk(campFactKilled, campTalkBoss)
	}
}

// noteCampTalkCaptives remembers the heroes the Mountain Prison held.
func (g *MMGame) noteCampTalkCaptives(freed []*character.MMCharacter) {
	for _, c := range freed {
		if key := campHeroKey(c); !slices.Contains(g.campTalk.Captives, key) {
			g.campTalk.Captives = append(g.campTalk.Captives, key)
		}
	}
}

func (g *MMGame) campTalkEvent(fact campTalkFact, key string) bool {
	return slices.ContainsFunc(g.campTalk.Events, func(e CampTalkEvent) bool { return e.Fact == fact && e.Key == key })
}

// campTalkSeenIndex answers campTalkSeenAt without walking CampTalkState.Seen:
// the rest each scene played at, for the list it was built from.
type campTalkSeenIndex struct {
	rest  map[string]int
	first *CampTalkSeen // the list's first entry: a reset or a load brings another
	count int
}

// campTalkSeenAt is the rest scene id played at. A rest's pick asks for every
// authored scene and its gates, so the answer comes from an index, rebuilt
// whenever Seen is another list or has grown.
func (g *MMGame) campTalkSeenAt(id string) (int, bool) {
	seen, ix := g.campTalk.Seen, &g.campTalkSeen
	var first *CampTalkSeen
	if len(seen) > 0 {
		first = &seen[0]
	}
	if ix.rest == nil || ix.count != len(seen) || ix.first != first {
		ix.rest, ix.first, ix.count = make(map[string]int, len(seen)), first, len(seen)
		for _, s := range seen {
			if _, earlier := ix.rest[s.ID]; !earlier {
				ix.rest[s.ID] = s.Rest
			}
		}
	}
	rest, played := ix.rest[id]
	return rest, played
}

// campTalkHasSeen answers a gate: a scene played, a story event shown or a
// captain line spoken.
func (g *MMGame) campTalkHasSeen(id string) bool {
	_, played := g.campTalkSeenAt(id)
	return played || g.watcherHasSeen(id)
}

// campTalkRest is what a rest can talk about.
type campTalkRest struct {
	hurt    bool   // the party lay down wounded
	scene   string // the camp picture
	region  string // the map the party camps in
	captain *WatcherLine
}

// campTalkCast is a scene with its heroes chosen.
type campTalkCast struct {
	scene  *campTalkScene
	heroes map[string]*character.MMCharacter // participant -> hero
}

// campTalkForRest counts the rest and picks the scene it carries; the waiting
// events age when the rest's talk is over (endCampTalkRest).
func (g *MMGame) campTalkForRest(rest campTalkRest) *campTalkCast {
	if globalCampTalk == nil {
		return nil
	}
	g.campTalk.Rests++
	return g.pickCampTalk(rest)
}

// endCampTalkRest ages the waiting events when a rest's talk is over. A rest
// counts against an event's wait only when its talk had its chance: the
// captain was silent - a rest where he spoke answers only him - and the scene
// it picked, if any, was spent; one skipped before its first line keeps its
// event for a later rest.
func (g *MMGame) endCampTalkRest(captainSpoke, talkSpent bool) {
	if globalCampTalk == nil || captainSpoke || !talkSpent {
		return
	}
	events := g.campTalk.Events[:0]
	for _, e := range g.campTalk.Events {
		if e.RestsLeft--; e.RestsLeft > 0 {
			events = append(events, e)
		}
	}
	g.campTalk.Events = events
}

// pickCampTalk: a reaction to the captain first, then an event, then a scene
// a gate opened, then - by chance - ordinary talk. A reaction or an event
// answers a moment that passes, so it takes the most specific scene; a gate
// scene waits for its heroes, the one most at risk of being lost first
// (campTalkGateTier), and like ordinary talk comes in no fixed order. When he
// spoke at this rest the heroes answer what he said or keep quiet: everything
// else waits for the next rest.
func (g *MMGame) pickCampTalk(rest campTalkRest) *campTalkCast {
	specific := func(s *campTalkScene) int { return g.campTalkWeight(s, rest) }
	if pick := g.bestCampTalk(rest, func(s *campTalkScene) bool { return s.Kind == campTalkOruun }, specific); pick != nil || rest.captain != nil {
		return pick
	}
	if pick := g.bestCampTalk(rest, func(s *campTalkScene) bool { return s.Kind == campTalkEvent && s.If.answersEvent() }, specific); pick != nil {
		return pick
	}
	if pick := g.bestCampTalk(rest, func(s *campTalkScene) bool { return s.Kind == campTalkEvent && !s.If.answersEvent() }, campTalkGateTier); pick != nil {
		return pick
	}
	if rand.Float64() >= g.config.CampTalk.IdleChance {
		return nil
	}
	return g.bestCampTalk(rest, func(s *campTalkScene) bool {
		return s.Kind == campTalkSolo || s.Kind == campTalkPair || s.Kind == campTalkGroup
	}, func(*campTalkScene) int { return 0 })
}

// campTalkGateTier orders the scenes a gate opened by what they can lose: one
// an until can close for good first, then a story beat or a quest, whose
// moment fades, then a region's talk, which keeps until the party is back.
func campTalkGateTier(s *campTalkScene) int {
	switch {
	case len(s.Until) > 0:
		return 2
	case s.storyBeat():
		return 1
	}
	return 0
}

// bestCampTalk is the open scene of those taken that weighs the most; ties,
// so all of them when the weight is flat, are random.
func (g *MMGame) bestCampTalk(rest campTalkRest, take func(*campTalkScene) bool, weight func(*campTalkScene) int) *campTalkCast {
	var best *campTalkCast
	bestWeight, ties := -1, 0
	for i := range globalCampTalk.Scenes {
		s := &globalCampTalk.Scenes[i]
		if !take(s) {
			continue
		}
		cast := g.castCampTalk(s, rest)
		if cast == nil {
			continue
		}
		w := weight(s)
		switch {
		case w > bestWeight:
			best, bestWeight, ties = cast, w, 1
		case w == bestWeight:
			if ties++; rand.IntN(ties) == 0 {
				best = cast
			}
		}
	}
	return best
}

// campTalkWeight ranks reactions or events. A scene that names its heroes
// beats one cast only by roles (the fallback any party can hold), and a scene
// in a chain - a hero's or a pair's story - beats one outside it, so a thread
// keeps its moment against other talk about the same kill. Then a reaction to
// the line said at this rest beats one to an earlier kill line, and a line
// beats its topic; among events a kill beats a fall, a fall a level or a
// promotion. Then a scene with more named heroes, trait roles and conditions
// is the more specific.
func (g *MMGame) campTalkWeight(s *campTalkScene, rest campTalkRest) int {
	f := s.If
	rank := 0
	switch s.Kind {
	case campTalkOruun:
		rank = g.campTalkHeard(f, rest)
	case campTalkEvent:
		switch {
		case len(f.Killed) > 0:
			rank = 3
		case len(f.Fell) > 0:
			rank = 2
		case len(f.LevelUp) > 0 || len(f.Promoted) > 0:
			rank = 1
		}
	}
	specific := 2 * len(s.Cast)
	for _, role := range s.Roles {
		if role.Trait != "" || role.NotTrait != "" {
			specific++
		}
	}
	for _, set := range []bool{f.Night, f.Hurt, len(f.Scene) > 0, len(f.Region) > 0, len(f.QuestDone) > 0, len(f.QuestPaid) > 0, len(f.Killed) > 0,
		len(f.Fell) > 0, len(f.LevelUp) > 0, len(f.Promoted) > 0, len(f.Form) > 0, len(f.WasCaptive) > 0, f.RestsMin > 0} {
		if set {
			specific++
		}
	}
	named, chained := 0, 0
	if len(s.Cast) > 0 {
		named = 1
	}
	if s.chained {
		chained = 1
	}
	return named*1000000 + chained*100000 + rank*1000 + specific
}

// campTalkHeard is how directly a scene answers what the captain said: 4 the
// line said at this rest, 3 its topic, 2 an earlier kill line, 1 its topic,
// 0 nothing he said. With his words fresh only an answer to them counts.
func (g *MMGame) campTalkHeard(f campTalkIf, rest campTalkRest) int {
	answers := func(l *WatcherLine) (line, topic bool) {
		if l == nil {
			return false, false
		}
		return slices.Contains(f.OruunLine, l.ID), slices.ContainsFunc(f.OruunTopic, func(t string) bool { return slices.Contains(l.Topics, t) })
	}
	if line, topic := answers(rest.captain); line {
		return 4
	} else if topic {
		return 3
	}
	if rest.captain != nil || g.watcherGone() {
		return 0
	}
	heard := 0
	for _, e := range g.campTalk.Events {
		if e.Fact != campFactOruun {
			continue
		}
		if line, topic := answers(watcherLine(e.Key)); line {
			return 2
		} else if topic {
			heard = 1
		}
	}
	return heard
}

// campTalkOpen: unplayed, its gates hold, and a chain's previous scene is far
// enough behind. A reaction or an event answers its moment at once: it cannot
// outwait a moment that expires. A gate scene waits like ordinary talk.
func (g *MMGame) campTalkOpen(s *campTalkScene) bool {
	if _, played := g.campTalkSeenAt(s.ID); played {
		return false
	}
	paced := s.Kind != campTalkOruun && !(s.Kind == campTalkEvent && s.If.answersEvent())
	for _, id := range s.After {
		if !g.campTalkHasSeen(id) {
			return false
		}
		if rest, played := g.campTalkSeenAt(id); paced && played && g.campTalk.Rests-rest < g.config.CampTalk.ChainGapRests {
			return false
		}
	}
	return !slices.ContainsFunc(s.Until, g.campTalkHasSeen)
}

// campTalkHolds: the scene's conditions that read no participant hold now.
func (g *MMGame) campTalkHolds(s *campTalkScene, rest campTalkRest) bool {
	f := s.If
	switch {
	case f.Night && !g.dayNightIsNight, f.Hurt && !rest.hurt,
		len(f.Scene) > 0 && !slices.Contains(f.Scene, rest.scene),
		len(f.Region) > 0 && !slices.Contains(f.Region, rest.region),
		g.campTalk.Rests < f.RestsMin:
		return false
	case len(f.QuestDone) > 0 && !slices.ContainsFunc(f.QuestDone, g.questManager.ObjectiveMet),
		len(f.QuestPaid) > 0 && !slices.ContainsFunc(f.QuestPaid, g.questManager.Concluded):
		return false
	case len(f.Killed) > 0 && !slices.ContainsFunc(f.Killed, func(key string) bool { return g.campTalkEvent(campFactKilled, key) }):
		return false
	case (len(f.OruunLine) > 0 || len(f.OruunTopic) > 0) && g.campTalkHeard(f, rest) == 0:
		return false
	}
	return true
}

// campTalkFits: the hero can stand as this participant.
func (g *MMGame) campTalkFits(s *campTalkScene, who string, c *character.MMCharacter) bool {
	key, f := campHeroKey(c), s.If
	if role, ok := s.Roles[who]; ok && !globalCampTalk.fitsRole(key, role) {
		return false
	}
	for fact, list := range map[campTalkFact][]string{campFactFell: f.Fell, campFactLevelUp: f.LevelUp, campFactPromoted: f.Promoted} {
		if slices.Contains(list, who) && !g.campTalkEvent(fact, key) {
			return false
		}
	}
	if slices.Contains(f.WasCaptive, who) && !slices.Contains(g.campTalk.Captives, key) {
		return false
	}
	if form, ok := f.Form[who]; ok {
		have := c.Promotion.Key()
		if have == "" {
			have = campTalkNoForm
		}
		if have != form {
			return false
		}
	}
	return true
}

// castCampTalk casts an open scene from the living active party, or nil.
// Named heroes take their own places; roles take any fitting heroes, one
// fitting assignment at random.
func (g *MMGame) castCampTalk(s *campTalkScene, rest campTalkRest) *campTalkCast {
	if !g.campTalkOpen(s) || !g.campTalkHolds(s, rest) {
		return nil
	}
	// Only living roster heroes speak: a hero the talk does not know (a
	// custom name from an old save) has no voice and no pronouns.
	known := func(m *character.MMCharacter) bool {
		_, ok := globalCampTalk.pronouns[campHeroKey(m)]
		return m.IsLiving() && ok
	}
	heroes := map[string]*character.MMCharacter{}
	var free []*character.MMCharacter
	for _, m := range g.party.Members {
		if known(m) {
			heroes[campHeroKey(m)] = m
		}
	}
	cast := &campTalkCast{scene: s, heroes: map[string]*character.MMCharacter{}}
	for _, key := range s.Cast {
		c := heroes[key]
		if c == nil || !g.campTalkFits(s, key, c) {
			return nil
		}
		cast.heroes[key] = c
	}
	for _, m := range g.party.Members {
		if known(m) && !slices.Contains(s.Cast, campHeroKey(m)) {
			free = append(free, m)
		}
	}
	var options [][]*character.MMCharacter
	var fill func(i int, chosen []*character.MMCharacter)
	fill = func(i int, chosen []*character.MMCharacter) {
		if i == len(s.roles) {
			options = append(options, slices.Clone(chosen))
			return
		}
		for _, c := range free {
			if !slices.Contains(chosen, c) && g.campTalkFits(s, s.roles[i], c) {
				fill(i+1, append(chosen, c))
			}
		}
	}
	fill(0, nil)
	if len(options) == 0 {
		return nil
	}
	for i, c := range options[rand.IntN(len(options))] {
		cast.heroes[s.roles[i]] = c
	}
	return cast
}

// text is a line as its cast speaks it: the speaker's variant, placeholders
// filled with names and pronouns.
func (c *campTalkCast) text(l campTalkLine) string {
	text := l.Text
	if v, ok := l.Variants[campHeroKey(c.heroes[l.By])]; ok {
		text = v
	}
	return campTalkPlaceholder.ReplaceAllStringFunc(text, func(p string) string {
		m := campTalkPlaceholder.FindStringSubmatch(p)
		hero := c.heroes[m[1]]
		if m[2] == "name" {
			return hero.Name
		}
		word, _ := globalCampTalk.pronounSets[globalCampTalk.pronouns[campHeroKey(hero)]].Form(strings.ToLower(m[2]))
		if m[2] != strings.ToLower(m[2]) {
			word = uitext.Capitalize(word)
		}
		return word
	})
}

// markCampTalkSeen spends a scene: it never plays again this run.
func (g *MMGame) markCampTalkSeen(s *campTalkScene) {
	if _, played := g.campTalkSeenAt(s.ID); !played {
		g.campTalk.Seen = append(g.campTalk.Seen, CampTalkSeen{ID: s.ID, Rest: g.campTalk.Rests})
	}
}

// logCampTalkLine writes a hero's words to the combat log.
func (g *MMGame) logCampTalkLine(c *character.MMCharacter, text string) {
	g.logCombatLine(logToneCampTalk, uitext.Text("combat.hero_says", logSlot, logSlot), logHeroName(c), logColored(text, logPlain))
}
