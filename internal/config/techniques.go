package config

import (
	"fmt"
	"iter"
	"maps"
	"math"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"

	uitext "ugataima/assets/text"
	"ugataima/internal/items"
	"ugataima/internal/mathutil"
	"ugataima/internal/strictyaml"
)

// Techniques are class actions, independent of magic schools and spell learning.
// Key is the content identity; Kind picks the engine behavior.
type TechniqueDefinition struct {
	Key  string `yaml:"key"`
	Kind string `yaml:"kind"`
	// Book is the class key whose technique book holds this technique.
	Book            string  `yaml:"book"`
	Name            string  `yaml:"name"`
	Description     string  `yaml:"description"`
	Trigger         string  `yaml:"trigger"`
	Icon            string  `yaml:"icon"`
	Visual          string  `yaml:"visual"`
	Level           int     `yaml:"level"`
	SPCost          [4]int  `yaml:"sp_cost"`
	Duration        [4]int  `yaml:"duration_seconds"`
	Power           [4]int  `yaml:"power"`
	TBPower         [4]int  `yaml:"tb_power"`
	Range           [4]int  `yaml:"range_tiles"`
	MinRange        int     `yaml:"min_range_tiles"`
	CooldownSeconds float64 `yaml:"cooldown_seconds"`
	// ReuseSeconds limits free actions: party-wide for spatial steps,
	// otherwise personal to the hero and technique.
	ReuseSeconds int  `yaml:"reuse_seconds"`
	Automatic    bool `yaml:"automatic"`
	// AutoCooldownSeconds holds back an on-action AUTO after it fired; the
	// trigger text names it as {auto_cooldown}. A manual use ignores it.
	AutoCooldownSeconds int `yaml:"auto_cooldown_seconds"`
	// Autocast is the numbers of an automatic dodge's trigger; the trigger
	// text names them as {enemies}, {enemy_tiles} and {ally_hp_pct}.
	Autocast *TechniqueAutocast `yaml:"autocast"`
	// Strike is a strike technique's weapon action; Power is its share of the
	// weapon's normal damage on the primary foe, in percent.
	Strike *StrikeRule `yaml:"strike"`
	// ReachTiles is how far a targeted or area kind reaches: the foe's
	// distance, a nova's radius, a lane's or a cone's length.
	ReachTiles float64 `yaml:"reach_tiles"`
	// Damage is a damaging kind's school and riders; Power is its base
	// damage, to which the lore's Intellect share is added.
	Damage *TechniqueDamage `yaml:"damage"`
	// TargetCursor is the cursor art of a hero-targeted kind's picker, and
	// the seal its effect wears on the hero.
	TargetCursor string `yaml:"target_cursor"`
	// Page makes the technique a Monster Lore page: known from the start
	// (starter) or recorded by studying one of its source monsters.
	Page *LorePage `yaml:"page"`
}

// TechniqueDamage: a damaging technique's school and the riders each foe it
// hits takes.
type TechniqueDamage struct {
	School string `yaml:"school"`
	// BurnSeconds sets every foe hit burning (statuses.yaml burn).
	BurnSeconds int `yaml:"burn_seconds"`
	// SlowPct and SlowSeconds slow every foe hit (weapons.yaml slow_pct and
	// slow_seconds, same units).
	SlowPct     [4]int `yaml:"slow_pct"`
	SlowSeconds int    `yaml:"slow_seconds"`
	// ConeDegrees is a cone's full opening angle; WidthTiles a lane's width.
	ConeDegrees float64 `yaml:"cone_degrees"`
	WidthTiles  float64 `yaml:"width_tiles"`
}

// LorePage: how a Monster Lore page is learned.
type LorePage struct {
	// Sources are the monster keys whose study records the page.
	Sources []string `yaml:"sources"`
	// Starter pages are known from the start; their sources record nothing.
	Starter bool `yaml:"starter"`
}

// LoreConfig is the Monster Lore row of a book that holds pages.
type LoreConfig struct {
	Title     string `yaml:"title"`
	Icon      string `yaml:"icon"`
	BlankIcon string `yaml:"blank_icon"`
	// IntellectDivisor: every page adds effective Intellect / this to its
	// damage or absorb.
	IntellectDivisor int `yaml:"intellect_divisor"`
}

// StrikeRule: the weapon a strike rides and what it does to its primary foe
// on a clean hit.
type StrikeRule struct {
	// Weapon is the weapon category the main hand must hold.
	Weapon string `yaml:"weapon"`
	// Opening is the strike's rule for the foe's opening (StrikeOpening*).
	Opening string `yaml:"opening"`
	// GrandmasterOpening replaces Opening at Grandmaster of the book's skill;
	// "" keeps it. A strike whose Opening is not any still needs a foe in the
	// fight.
	GrandmasterOpening string `yaml:"grandmaster_opening"`
	// MissingHPPct adds this percent of weapon damage at a foe with no HP
	// left, in proportion to the share of HP it is missing.
	MissingHPPct [4]int `yaml:"missing_hp_pct"`
	// WeakenPct and WeakenSeconds: the Weaken the hit leaves (weapons.yaml
	// weaken_pct and weaken_seconds, same units).
	WeakenPct     int `yaml:"weaken_pct"`
	WeakenSeconds int `yaml:"weaken_seconds"`
	// KillRefund: a direct kill gives the action back, on the shared refund
	// lock (StrikesConfig.RefundLockSeconds).
	KillRefund bool `yaml:"kill_refund"`
	// AutoFoe is the foe an automatic strike takes the hero's weapon action
	// on (StrikeAuto*): "" any, else healthy or wounded by
	// StrikesConfig.AutoWoundedHPPct, worded in the trigger as {foe_hp}.
	AutoFoe string `yaml:"auto_foe"`
}

// Automatic strike foe sides: the closed set of StrikeRule.AutoFoe.
const (
	StrikeAutoHealthy = "healthy" // at or above the wounded line
	StrikeAutoWounded = "wounded" // below it
)

// strikeAutoFoeTexts is the closed set of foe sides and the wording of each
// in a trigger's {foe_hp}, given the wounded line.
var strikeAutoFoeTexts = map[string]func(pct int) string{
	StrikeAutoHealthy: func(pct int) string { return uitext.Text("technique.auto_foe_healthy", pct) },
	StrikeAutoWounded: func(pct int) string { return uitext.Text("technique.auto_foe_wounded", pct) },
}

// StrikesConfig is what every strike shares.
type StrikesConfig struct {
	// RefundLockSeconds: a strike's direct-kill refunds (its action, Second
	// Wind's Grandmaster SP) arm one lock this long; none pays while it runs.
	RefundLockSeconds int `yaml:"refund_lock_seconds"`
	// AutoWoundedHPPct is the foe's HP share that splits healthy from
	// wounded for automatic strikes.
	AutoWoundedHPPct int `yaml:"auto_wounded_hp_pct"`
}

// AutoFitsFoeHP: an automatic strike's foe side admits a foe at hp of
// maxHP; a foe exactly on the line is healthy.
func (s *StrikeRule) AutoFitsFoeHP(hp, maxHP int) bool {
	healthy := mathutil.PercentCmp(hp, maxHP, Strikes().AutoWoundedHPPct) >= 0
	switch s.AutoFoe {
	case StrikeAutoHealthy:
		return healthy
	case StrikeAutoWounded:
		return !healthy
	}
	return true
}

// OpeningAt is the strike's opening rule below or at Grandmaster.
func (s *StrikeRule) OpeningAt(grandmaster bool) string {
	if s.GrandmasterOpening != "" && grandmaster {
		return s.GrandmasterOpening
	}
	return s.Opening
}

// strikeOpeningTexts is the closed set of opening rules and their wording:
// line on the technique card, one and many in a pitch for one strike or
// several, foe in an automatic strike's trigger (nil when no opening is
// needed).
var strikeOpeningTexts = map[string]struct{ line, one, many, foe func() string }{
	StrikeOpeningAny: {
		line: func() string { return uitext.Text("technique.strike_any") },
		one:  func() string { return uitext.Text("technique.opening_needs_none") },
		many: func() string { return uitext.Text("technique.opening_need_none") },
	},
	StrikeOpeningSpend: {
		line: func() string { return uitext.Text("technique.strike_spend") },
		one:  func() string { return uitext.Text("technique.opening_spends") },
		many: func() string { return uitext.Text("technique.opening_spend") },
		foe:  func() string { return uitext.Text("technique.opening_foe_open") },
	},
	StrikeOpeningReopen: {
		line: func() string { return uitext.Text("technique.strike_reopen") },
		one:  func() string { return uitext.Text("technique.opening_reopens") },
		many: func() string { return uitext.Text("technique.opening_reopen") },
		foe:  func() string { return uitext.Text("technique.opening_foe_spent") },
	},
}

// StrikeOpeningText says what a strike under opening rule does with the
// foe's opening.
func StrikeOpeningText(opening string) string {
	return strikeOpeningTexts[opening].line()
}

// StrikeOpeningClause is a pitch's verb phrase for n strikes under opening
// rule: "spends an opening", "spend an opening".
func StrikeOpeningClause(opening string, n int) string {
	if n > 1 {
		return strikeOpeningTexts[opening].many()
	}
	return strikeOpeningTexts[opening].one()
}

// Spends: below or at Grandmaster the strike spends the foe's opening.
func (s *StrikeRule) Spends(grandmaster bool) bool {
	return s.OpeningAt(grandmaster) == StrikeOpeningSpend
}

// Reopens: below or at Grandmaster the strike opens the foe again.
func (s *StrikeRule) Reopens(grandmaster bool) bool {
	return s.OpeningAt(grandmaster) == StrikeOpeningReopen
}

// ReopensAtSomeRank: the strike opens the foe again at one rank or both.
func (s *StrikeRule) ReopensAtSomeRank() bool { return s.Reopens(false) || s.Reopens(true) }

// Weakens: the strike's hit leaves a Weaken.
func (s *StrikeRule) Weakens() bool { return s.WeakenPct > 0 && s.WeakenSeconds > 0 }

// RefundsKill: the strike's direct kill gives the action back.
func (s *StrikeRule) RefundsKill() bool { return s.KillRefund }

// Strike opening rules: the closed set of what a strike does with the foe's
// opening.
const (
	StrikeOpeningAny    = "any"    // ignores it
	StrikeOpeningSpend  = "spend"  // needs it open; a clean hit spends it
	StrikeOpeningReopen = "reopen" // needs it spent or held; a clean hit opens it again
)

// TechniqueAutocast: the party is hard pressed when this many enemies press
// it within the distance, or a living ally is under the HP share.
type TechniqueAutocast struct {
	Enemies    int     `yaml:"enemies"`
	EnemyTiles float64 `yaml:"enemy_tiles"`
	AllyHPPct  int     `yaml:"ally_hp_pct"`
}
type TechniqueConfig struct {
	// Books are the class technique books, keyed by class key.
	Books      map[string]*TechniqueBook `yaml:"books"`
	Lore       *LoreConfig               `yaml:"lore"`
	Strikes    StrikesConfig             `yaml:"strikes"`
	Techniques []TechniqueDefinition     `yaml:"techniques"`
}

// TechniqueBook is one class's book: its page title and panel art, the skill
// that grades every technique in it, and the key hint under the page.
type TechniqueBook struct {
	Title string `yaml:"title"`
	Panel string `yaml:"panel"`
	Skill string `yaml:"skill"`
	Hint  string `yaml:"hint"`
	Metal []int  `yaml:"metal"` // RGB 0-255 of the frame around its icons
}

// Technique kinds: the closed set of behaviors the engine implements.
const (
	TechniqueFoldStep   = "fold_step"   // forward step that leaves a return anchor
	TechniqueReturnStep = "return_step" // back to the fold anchor
	TechniqueDodge      = "dodge"       // timed party dodge buff
	TechniqueHaste      = "haste"       // timed recovery cut and TB bonus actions
	TechniquePurify     = "purify"      // cleanses afflictions, root and slow
	TechniqueStrike     = "strike"      // one weapon action with a bonus on its primary foe
	TechniqueStudy      = "study"       // marks a foe: a timed damage bonus; records its page
	TechniquePredict    = "predict"     // marks a foe: its next attack on the party deals less
	TechniqueNotes      = "notes"       // gives a hero charges of the caster's study bonus
	TechniqueSingleHit  = "single_hit"  // damages one foe within reach
	TechniqueNova       = "nova"        // damages every foe in sight within reach of the party
	TechniqueLane       = "lane"        // damages the foes along a lane ahead
	TechniqueCone       = "cone"        // damages the foes in a cone ahead
	TechniqueWard       = "ward"        // an absorb pool on one hero
)

type techniqueKindRule struct {
	// step moves the party: no action cost, no cooldown, a shared reuse lock.
	step bool
	// personalReuse replaces the hero's recovery and action cost with a
	// lock on this technique alone.
	personalReuse                        bool
	rangeTiles, duration, power, tbPower bool // tier ladders the kind reads
	// autocastRank orders automatic techniques (lower first); 0 never autocasts.
	autocastRank int
	// onePerBook: a book holds one technique of the kind, which the game
	// finds by kind (BookTechniqueOfKind).
	onePerBook bool
	// onAction: the kind's AUTO rides the hero's own actions, off the
	// autocast budget: a strike takes her weapon action, a study runs
	// before each action.
	onAction bool
	// pressTrigger: the kind autocasts when the party is hard pressed, by the
	// technique's autocast numbers.
	pressTrigger bool
	// strike: the kind rides the hero's weapon action (its strike block).
	strike bool
	// reach: the kind reads reach_tiles; damage: its damage block.
	reach, damage bool
	// foeTarget and heroTarget: the hero picks a foe or a hero first.
	foeTarget, heroTarget bool
}

// AutocastTechniqueKinds lists the technique kinds that may cast themselves;
// the game owns one trigger for each.
func AutocastTechniqueKinds() []string {
	var out []string
	for kind, rule := range techniqueKindRules {
		if rule.autocastRank > 0 {
			out = append(out, kind)
		}
	}
	slices.Sort(out)
	return out
}

var techniqueKindRules = map[string]techniqueKindRule{
	TechniqueFoldStep:   {step: true, rangeTiles: true, duration: true},
	TechniqueReturnStep: {step: true},
	TechniquePurify:     {autocastRank: 1},
	TechniqueDodge:      {duration: true, power: true, autocastRank: 2, pressTrigger: true},
	TechniqueHaste:      {duration: true, power: true, tbPower: true, autocastRank: 3},
	TechniqueStrike:     {power: true, strike: true, onAction: true},
	TechniqueStudy:      {duration: true, power: true, reach: true, foeTarget: true, personalReuse: true, onAction: true, onePerBook: true},
	TechniquePredict:    {duration: true, power: true, reach: true, foeTarget: true},
	TechniqueNotes:      {power: true, heroTarget: true, onePerBook: true},
	TechniqueSingleHit:  {power: true, reach: true, damage: true},
	TechniqueNova:       {power: true, reach: true, damage: true},
	TechniqueLane:       {power: true, reach: true, damage: true},
	TechniqueCone:       {power: true, reach: true, damage: true},
	TechniqueWard:       {power: true, heroTarget: true},
}

// AutoOnAction: d's AUTO toggle rides the hero's own actions instead of
// casting on the autocast budget (AutomaticTechniques).
func (d *TechniqueDefinition) AutoOnAction() bool {
	return d.Automatic && techniqueKindRules[d.Kind].onAction
}

// IsStrike reports a technique riding the hero's weapon action.
func (d *TechniqueDefinition) IsStrike() bool { return techniqueKindRules[d.Kind].strike }

// IsStep reports a spatial step (Fold Step, Return Step).
func (d *TechniqueDefinition) IsStep() bool { return techniqueKindRules[d.Kind].step }

// FreeAction techniques use a reuse clock instead of the hero's RT recovery
// or TB action budget. They are explicit commands, never part of a repeat.
func (d *TechniqueDefinition) FreeAction() bool {
	rule := techniqueKindRules[d.Kind]
	return rule.step || rule.personalReuse
}

// TargetsFoe and TargetsHero report a kind the hero aims at a picked foe or
// hero before it is paid for.
func (d *TechniqueDefinition) TargetsFoe() bool  { return techniqueKindRules[d.Kind].foeTarget }
func (d *TechniqueDefinition) TargetsHero() bool { return techniqueKindRules[d.Kind].heroTarget }

// PicksTarget reports a kind whose manual use opens a target picker.
func (d *TechniqueDefinition) PicksTarget() bool { return d.TargetsFoe() || d.TargetsHero() }

// Damaging reports a damaging Monster Lore kind: a hit, nova, lane or cone.
func (d *TechniqueDefinition) Damaging() bool { return techniqueKindRules[d.Kind].damage }

// Attacks reports a kind that damages foes: a strike or a damaging page.
func (d *TechniqueDefinition) Attacks() bool { return d.IsStrike() || d.Damaging() }

// IsPage reports a Monster Lore page.
func (d *TechniqueDefinition) IsPage() bool { return d.Page != nil }

// TechniquesPath is the technique catalog file.
const TechniquesPath = "assets/techniques.yaml"

var GlobalTechniques *TechniqueConfig

func LoadTechniques(filename string) error {
	b, err := os.ReadFile(filename)
	if err != nil {
		return err
	}
	var c TechniqueConfig
	if err = strictyaml.Decode(b, &c); err != nil {
		return err
	}
	if k := c.Strikes; k.AutoWoundedHPPct < 1 || k.AutoWoundedHPPct > 99 {
		return fmt.Errorf("strikes.auto_wounded_hp_pct must be 1..99")
	} else if err := ValidateEffectSeconds("strikes.refund_lock_seconds", k.RefundLockSeconds); err != nil {
		return err
	}
	seen := map[string]bool{}
	type bookContent struct{ filled, study, needsStudy bool }
	content := map[string]bookContent{}
	sources := map[string]string{}
	for i := range c.Techniques {
		d := &c.Techniques[i]
		if err := validateTechnique(d, seen, c.Strikes); err != nil {
			return err
		}
		if c.Books[d.Book] == nil {
			return fmt.Errorf("technique %q: book %q is not one of books", d.Key, d.Book)
		}
		if k := "book:" + d.Book + ":" + d.Kind; techniqueKindRules[d.Kind].onePerBook {
			if seen[k] {
				return fmt.Errorf("technique %q: book %s holds one %s technique only", d.Key, d.Book, d.Kind)
			}
			seen[k] = true
		}
		if err := validateLorePage(d, c.Lore, sources); err != nil {
			return err
		}
		book := content[d.Book]
		book.filled = true
		book.study = book.study || d.Kind == TechniqueStudy
		book.needsStudy = book.needsStudy || d.IsPage() && !d.Page.Starter
		content[d.Book] = book
	}
	if l := c.Lore; l != nil && (l.Title == "" || l.Icon == "" || l.BlankIcon == "" || l.IntellectDivisor < 1) {
		return fmt.Errorf("lore needs title, icon, blank_icon and intellect_divisor >= 1")
	}
	for class, b := range c.Books {
		if b == nil || b.Title == "" || b.Panel == "" || b.Skill == "" || b.Hint == "" {
			return fmt.Errorf("books.%s needs title, panel, skill and hint", class)
		}
		if !IsRGB(b.Metal) {
			return fmt.Errorf("books.%s.metal: %v is not RGB in 0-255", class, b.Metal)
		}
		if !content[class].filled {
			return fmt.Errorf("books.%s holds no technique", class)
		}
		if book := content[class]; book.needsStudy && !book.study {
			return fmt.Errorf("books.%s needs a study technique to record nonstarter pages", class)
		}
	}
	GlobalTechniques = &c
	return nil
}

// TechniqueBookOf is the technique book of a class key; nil for a class
// without one.
func TechniqueBookOf(class string) *TechniqueBook {
	if GlobalTechniques == nil {
		return nil
	}
	return GlobalTechniques.Books[class]
}

// bookIndex is every book's technique list, built once per catalog: the
// catalog and its technique slice identify it.
type bookIndex struct {
	src    *TechniqueConfig
	first  *TechniqueDefinition
	n      int
	byBook map[string][]*TechniqueDefinition
}

var books atomic.Pointer[bookIndex]

// BookTechniques is a class book's techniques in catalog order, shared:
// callers must not modify the slice.
func BookTechniques(class string) []*TechniqueDefinition {
	c := GlobalTechniques
	if c == nil || len(c.Techniques) == 0 {
		return nil
	}
	idx := books.Load()
	if idx == nil || idx.src != c || idx.first != &c.Techniques[0] || idx.n != len(c.Techniques) {
		idx = &bookIndex{src: c, first: &c.Techniques[0], n: len(c.Techniques), byBook: map[string][]*TechniqueDefinition{}}
		for i := range c.Techniques {
			d := &c.Techniques[i]
			idx.byBook[d.Book] = append(idx.byBook[d.Book], d)
		}
		books.Store(idx)
	}
	return idx.byBook[class]
}

// validateTechnique checks one entry against its kind; seen tracks keys and
// step kinds, which input addresses by kind and must stay unique.
func validateTechnique(d *TechniqueDefinition, seen map[string]bool, strikes StrikesConfig) error {
	rule, ok := techniqueKindRules[d.Kind]
	if d.Key == "" || seen[d.Key] || d.Name == "" || d.Icon == "" || d.Level < 1 || d.CooldownSeconds < 0 {
		return fmt.Errorf("invalid technique %q", d.Key)
	}
	seen[d.Key] = true
	if !ok {
		return fmt.Errorf("technique %q has unknown kind %q", d.Key, d.Kind)
	}
	if rule.step {
		if seen["kind:"+d.Kind] {
			return fmt.Errorf("technique %q: only one %s technique may exist", d.Key, d.Kind)
		}
		seen["kind:"+d.Kind] = true
	}
	if d.Automatic && rule.autocastRank == 0 && !rule.onAction {
		return fmt.Errorf("technique %q: kind %s cannot autocast", d.Key, d.Kind)
	}
	if d.Automatic != (strings.TrimSpace(d.Trigger) != "") {
		return fmt.Errorf("technique %q: trigger text is required on automatic techniques and unsupported elsewhere", d.Key)
	}
	if a := d.Autocast; (a != nil) != (rule.pressTrigger && d.Automatic) {
		return fmt.Errorf("technique %q: autocast (enemies, enemy_tiles, ally_hp_pct) is required on an automatic %s technique and unsupported elsewhere", d.Key, TechniqueDodge)
	} else if a != nil {
		if a.Enemies < 1 || !(a.EnemyTiles > 0) || !WholeTiles(a.EnemyTiles) || a.AllyHPPct < 1 || a.AllyHPPct > 100 {
			return fmt.Errorf("technique %q: autocast needs enemies >= 1, enemy_tiles > 0 (whole tiles) and ally_hp_pct in 1..100", d.Key)
		}
		d.Trigger = strings.NewReplacer(
			"{enemies}", strconv.Itoa(a.Enemies),
			"{enemy_tiles}", NumberText(a.EnemyTiles),
			"{ally_hp_pct}", strconv.Itoa(a.AllyHPPct),
		).Replace(d.Trigger)
	}
	if err := validateTechniqueStrike(d, rule.strike); err != nil {
		return err
	}
	if s := d.Strike; s != nil {
		if s.AutoFoe != "" && !d.Automatic {
			return fmt.Errorf("technique %q: strike.auto_foe is for automatic strikes only", d.Key)
		}
		if (s.AutoFoe != "") != strings.Contains(d.Trigger, "{foe_hp}") {
			return fmt.Errorf("technique %q: the trigger names {foe_hp} exactly when strike sets auto_foe", d.Key)
		}
		if s.AutoFoe != "" {
			d.Trigger = strings.ReplaceAll(d.Trigger, "{foe_hp}", strikeAutoFoeTexts[s.AutoFoe](strikes.AutoWoundedHPPct))
		}
		// An automatic strike's trigger states the foe's opening as its one
		// rule words it.
		if d.Automatic {
			if s.GrandmasterOpening != "" {
				return fmt.Errorf("technique %q: an automatic strike's trigger states one opening rule; grandmaster_opening is unsupported", d.Key)
			}
			foe := strikeOpeningTexts[s.Opening].foe
			if (foe != nil) != strings.Contains(d.Trigger, "{opening}") {
				return fmt.Errorf("technique %q: the trigger names {opening} exactly when the strike needs an opening", d.Key)
			}
			if foe != nil {
				d.Trigger = strings.ReplaceAll(d.Trigger, "{opening}", foe())
			}
		}
	}
	if d.AutoCooldownSeconds != 0 {
		if !d.AutoOnAction() {
			return fmt.Errorf("technique %q: auto_cooldown_seconds is supported on automatic %s and %s techniques only", d.Key, TechniqueStrike, TechniqueStudy)
		}
		if err := ValidateEffectSeconds(fmt.Sprintf("technique %q auto_cooldown_seconds", d.Key), d.AutoCooldownSeconds); err != nil {
			return err
		}
	}
	if (d.AutoCooldownSeconds > 0) != strings.Contains(d.Trigger, "{auto_cooldown}") {
		return fmt.Errorf("technique %q: the trigger names {auto_cooldown} exactly when auto_cooldown_seconds is set", d.Key)
	}
	d.Trigger = strings.ReplaceAll(d.Trigger, "{auto_cooldown}", DurationText(d.AutoCooldownSeconds))
	if strings.ContainsAny(d.Trigger, "{}") {
		return fmt.Errorf("technique %q: trigger text has an unknown placeholder", d.Key)
	}
	if d.IsPage() != (rule.damage || d.Kind == TechniqueWard) {
		return fmt.Errorf("technique %q: page is required for damaging lore techniques and wards only", d.Key)
	}
	if (rule.strike || d.IsPage()) != (d.Visual != "") {
		return fmt.Errorf("technique %q: visual is required only for strikes and lore pages", d.Key)
	}
	if rule.reach != (d.ReachTiles != 0) || !WholeTiles(d.ReachTiles) {
		return fmt.Errorf("technique %q: reach_tiles > 0 (whole tiles) is required on kind %s and unsupported elsewhere", d.Key, d.Kind)
	}
	if err := validateTechniqueDamage(d, rule.damage); err != nil {
		return err
	}
	if rule.heroTarget != (d.TargetCursor != "") {
		return fmt.Errorf("technique %q: target_cursor is required on a hero-targeted kind and unsupported elsewhere", d.Key)
	}
	if d.FreeAction() {
		if d.CooldownSeconds != 0 {
			return fmt.Errorf("technique %q: cooldown_seconds unsupported on free actions", d.Key)
		}
		if err := ValidateEffectSeconds(fmt.Sprintf("technique %q reuse_seconds", d.Key), d.ReuseSeconds); err != nil {
			return err
		}
	} else if d.ReuseSeconds != 0 {
		return fmt.Errorf("technique %q: reuse_seconds requires a free action", d.Key)
	}
	if rule.rangeTiles != (d.MinRange >= 1) || d.MinRange < 0 {
		return fmt.Errorf("technique %q has invalid minimum range", d.Key)
	}
	for _, ladder := range []struct {
		name   string
		used   bool
		values [4]int
	}{{"duration_seconds", rule.duration, d.Duration}, {"power", rule.power, d.Power}, {"tb_power", rule.tbPower, d.TBPower}, {"range_tiles", rule.rangeTiles, d.Range}} {
		if !ladder.used && ladder.values != [4]int{} {
			return fmt.Errorf("technique %q: kind %s does not use %s", d.Key, d.Kind, ladder.name)
		}
	}
	for i := range d.SPCost {
		if d.Kind == TechniquePredict && !validPercent(d.Power[i]) {
			return fmt.Errorf("technique %q: prediction power[%d] must be 1..100", d.Key, i)
		}
		if d.SPCost[i] < 1 || rule.duration != (d.Duration[i] > 0) || rule.power != (d.Power[i] > 0) || rule.tbPower != (d.TBPower[i] > 0) || d.Range[i] < 0 {
			return fmt.Errorf("technique %q has invalid tier values", d.Key)
		}
		if d.Duration[i] > 0 {
			if err := ValidateEffectSeconds(fmt.Sprintf("technique %q duration_seconds[%d]", d.Key, i), d.Duration[i]); err != nil {
				return err
			}
		}
		if rule.rangeTiles && d.Range[i] < d.MinRange {
			return fmt.Errorf("technique %q has range below minimum", d.Key)
		}
	}
	return nil
}

// validateTechniqueStrike: a strike kind needs its strike block (a weapon
// category, a known opening rule, paired Weaken numbers, whole-round
// durations) and rides the weapon's own recovery; no other kind has one.
func validateTechniqueStrike(d *TechniqueDefinition, strike bool) error {
	s := d.Strike
	if strike != (s != nil) {
		return fmt.Errorf("technique %q: strike is required on a %s technique and unsupported elsewhere", d.Key, TechniqueStrike)
	}
	if s == nil {
		return nil
	}
	if d.CooldownSeconds != 0 {
		return fmt.Errorf("technique %q: a strike takes its weapon's recovery; cooldown_seconds unsupported", d.Key)
	}
	if s.Weapon == "" {
		return fmt.Errorf("technique %q: strike.weapon names the weapon category it needs", d.Key)
	}
	for _, f := range []struct{ key, rule string }{{"opening", s.Opening}, {"grandmaster_opening", s.GrandmasterOpening}} {
		if _, ok := strikeOpeningTexts[f.rule]; !ok && (f.rule != "" || f.key == "opening") {
			return fmt.Errorf("technique %q: strike.%s %q is not one of %v", d.Key, f.key, f.rule, slices.Sorted(maps.Keys(strikeOpeningTexts)))
		}
	}
	for i, v := range s.MissingHPPct {
		if v < 0 || i > 0 && v < s.MissingHPPct[i-1] {
			return fmt.Errorf("technique %q: strike.missing_hp_pct must be non-negative and non-decreasing", d.Key)
		}
	}
	if (s.WeakenPct > 0) != (s.WeakenSeconds > 0) || s.WeakenPct < 0 || s.WeakenPct > 100 || s.WeakenSeconds < 0 {
		return fmt.Errorf("technique %q: strike.weaken_pct (1..100) and strike.weaken_seconds go together", d.Key)
	}
	if s.WeakenSeconds > 0 {
		if err := ValidateEffectSeconds(fmt.Sprintf("technique %q strike.weaken_seconds", d.Key), s.WeakenSeconds); err != nil {
			return err
		}
	}
	if _, ok := strikeAutoFoeTexts[s.AutoFoe]; !ok && s.AutoFoe != "" {
		return fmt.Errorf("technique %q: strike.auto_foe %q is not one of %v", d.Key, s.AutoFoe, slices.Sorted(maps.Keys(strikeAutoFoeTexts)))
	}
	return nil
}

// validateTechniqueDamage: a damaging kind names its school; a burn and a
// slow last whole rounds (a slow also whole skip steps), a cone has an angle.
func validateTechniqueDamage(d *TechniqueDefinition, damage bool) error {
	h := d.Damage
	if damage != (h != nil) {
		return fmt.Errorf("technique %q: damage is required on kind %s and unsupported elsewhere", d.Key, d.Kind)
	}
	if h == nil {
		return nil
	}
	if !validDamageSchool(h.School) {
		return fmt.Errorf("technique %q: damage.school %q is not a damage school", d.Key, h.School)
	}
	if h.BurnSeconds < 0 {
		return fmt.Errorf("technique %q: damage.burn_seconds is negative", d.Key)
	}
	if h.BurnSeconds > 0 {
		if err := ValidateEffectSeconds(fmt.Sprintf("technique %q damage.burn_seconds", d.Key), h.BurnSeconds); err != nil {
			return err
		}
	}
	slowed := h.SlowPct != [4]int{}
	if slowed != (h.SlowSeconds > 0) || h.SlowSeconds < 0 {
		return fmt.Errorf("technique %q: damage.slow_pct and damage.slow_seconds go together", d.Key)
	}
	if slowed {
		for _, v := range h.SlowPct {
			if !validPercent(v) {
				return fmt.Errorf("technique %q: damage.slow_pct values are 1..100", d.Key)
			}
		}
		if err := ValidateSlowSeconds(fmt.Sprintf("technique %q damage.slow_seconds", d.Key), h.SlowSeconds); err != nil {
			return err
		}
	}
	if math.IsNaN(h.ConeDegrees) || (d.Kind == TechniqueCone) != (h.ConeDegrees > 0) || h.ConeDegrees < 0 || h.ConeDegrees > 360 {
		return fmt.Errorf("technique %q: damage.cone_degrees (up to 360) is required on a %s and unsupported elsewhere", d.Key, TechniqueCone)
	}
	if (d.Kind == TechniqueLane) != (h.WidthTiles > 0) || h.WidthTiles < 0 || math.IsInf(h.WidthTiles, 0) || math.IsNaN(h.WidthTiles) {
		return fmt.Errorf("technique %q: damage.width_tiles is required on a %s and unsupported elsewhere", d.Key, TechniqueLane)
	}
	return nil
}

// validateLorePage: a page needs the lore row and at least one source
// monster, and each source records one page only.
func validateLorePage(d *TechniqueDefinition, lore *LoreConfig, sources map[string]string) error {
	p := d.Page
	if p == nil {
		return nil
	}
	if lore == nil {
		return fmt.Errorf("technique %q: a page needs the lore block", d.Key)
	}
	if len(p.Sources) == 0 {
		return fmt.Errorf("technique %q: a page needs at least one source monster", d.Key)
	}
	for _, key := range p.Sources {
		if other, ok := sources[key]; ok {
			return fmt.Errorf("technique %q: source %q already records page %q", d.Key, key, other)
		}
		sources[key] = d.Key
	}
	return nil
}

// ValidateLoreSources holds every page source to a monster key.
func ValidateLoreSources(known func(key string) bool) error {
	if GlobalTechniques == nil {
		return nil
	}
	for _, d := range GlobalTechniques.Techniques {
		if d.Page == nil {
			continue
		}
		for _, key := range d.Page.Sources {
			if !known(key) {
				return fmt.Errorf("%s: page %q source %q is not a monster key", TechniquesPath, d.Key, key)
			}
		}
	}
	return nil
}

// LorePageFrom is the page that studying monster key records; nil for none.
func LorePageFrom(key string) *TechniqueDefinition {
	if GlobalTechniques == nil {
		return nil
	}
	for i := range GlobalTechniques.Techniques {
		if d := &GlobalTechniques.Techniques[i]; d.Page != nil && slices.Contains(d.Page.Sources, key) {
			return d
		}
	}
	return nil
}

// Lore is the Monster Lore row; nil when no book holds pages.
func Lore() *LoreConfig {
	if GlobalTechniques == nil {
		return nil
	}
	return GlobalTechniques.Lore
}

// Strikes is what every strike shares.
func Strikes() StrikesConfig {
	if GlobalTechniques == nil {
		return StrikesConfig{}
	}
	return GlobalTechniques.Strikes
}

// WholeTiles: v is a finite, non-negative whole number of tiles (user rule:
// tile radii and reaches never take fractions).
func WholeTiles(v float64) bool { return v >= 0 && !math.IsInf(v, 0) && v == math.Trunc(v) }

func Technique(key string) *TechniqueDefinition {
	if GlobalTechniques != nil {
		for i := range GlobalTechniques.Techniques {
			if GlobalTechniques.Techniques[i].Key == key {
				return &GlobalTechniques.Techniques[i]
			}
		}
	}
	return nil
}

// TechniqueAs is technique key when it is of kind; nil otherwise.
func TechniqueAs(key, kind string) *TechniqueDefinition {
	if d := Technique(key); d != nil && d.Kind == kind {
		return d
	}
	return nil
}

// TechniqueOfKind returns the catalog's technique of a step kind, which
// validation keeps unique; nil when the catalog has none.
func TechniqueOfKind(kind string) *TechniqueDefinition {
	if GlobalTechniques != nil {
		for i := range GlobalTechniques.Techniques {
			if GlobalTechniques.Techniques[i].Kind == kind {
				return &GlobalTechniques.Techniques[i]
			}
		}
	}
	return nil
}

var maxAutocastRank = func() int {
	n := 0
	for _, r := range techniqueKindRules {
		n = max(n, r.autocastRank)
	}
	return n
}()

// AutomaticTechniques yields the autocast-capable techniques in trigger order:
// kind rank, then catalog order.
func AutomaticTechniques() iter.Seq[*TechniqueDefinition] {
	return func(yield func(*TechniqueDefinition) bool) {
		if GlobalTechniques == nil {
			return
		}
		for rank := 1; rank <= maxAutocastRank; rank++ {
			for i := range GlobalTechniques.Techniques {
				d := &GlobalTechniques.Techniques[i]
				if d.Automatic && techniqueKindRules[d.Kind].autocastRank == rank && !yield(d) {
					return
				}
			}
		}
	}
}

const techniquePrefix = "technique:"

// TechniqueID scopes a technique in the shared buff and personal reuse registries.
func TechniqueID(key string) string { return techniquePrefix + key }

// TechniqueFromID resolves a TechniqueID; nil for any other source.
func TechniqueFromID(id string) *TechniqueDefinition {
	key, ok := strings.CutPrefix(id, techniquePrefix)
	if !ok {
		return nil
	}
	return Technique(key)
}

// PersonalReuseSeconds resolves the icon and save limit for one hero's
// reuse clock. The party's shared spatial clock never belongs here.
func PersonalReuseSeconds(id string) int {
	if d := TechniqueFromID(id); d != nil && techniqueKindRules[d.Kind].personalReuse {
		return d.ReuseSeconds
	}
	if d, ok := GetSpellDefinition(id); ok {
		return d.ReuseSeconds
	}
	return 0
}

// AutoCooldownSeconds is the lock technique key's on-action AUTO holds after
// it fired; 0 for none.
func AutoCooldownSeconds(key string) int {
	if d := Technique(key); d != nil {
		return d.AutoCooldownSeconds
	}
	return 0
}

func TechniqueItem(key string) (items.Item, bool) {
	d := Technique(key)
	if d == nil {
		return items.Item{}, false
	}
	return items.Item{Name: d.Name, Type: items.ItemTechnique, Technique: key, Description: d.Description}, true
}

func TierValue(values [4]int, tier int) int { return values[max(0, min(3, tier))] }

// masteryTiers are the mastery steps, as YAML and the player read them.
var masteryTiers = [4]struct{ key, name string }{
	{"novice", "Novice"}, {"expert", "Expert"}, {"master", "Master"}, {"grandmaster", "Grandmaster"},
}

// MasteryTier is the tier (0..3) a YAML mastery key names.
func MasteryTier(key string) (int, bool) {
	for tier, m := range masteryTiers {
		if m.key == key {
			return tier, true
		}
	}
	return 0, false
}

// MasteryKey is the tier's YAML key, empty for a number that is no tier.
func MasteryKey(tier int) string {
	if tier < 0 || tier >= len(masteryTiers) {
		return ""
	}
	return masteryTiers[tier].key
}

// MasteryKeys lists every YAML mastery key, for an error message.
func MasteryKeys() string {
	keys := make([]string, len(masteryTiers))
	for tier := range masteryTiers {
		keys[tier] = MasteryKey(tier)
	}
	return strings.Join(keys, ", ")
}

// MasteryName is the tier's display name.
func MasteryName(tier int) string {
	if tier < 0 || tier >= len(masteryTiers) {
		return "Unknown"
	}
	return masteryTiers[tier].name
}
