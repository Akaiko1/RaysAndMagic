package character

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	uitext "ugataima/assets/text"
	"ugataima/internal/config"
	"ugataima/internal/items"
	"ugataima/internal/status"
)

// RareClassState travels with the hero, including while benched. Its timers are
// status.DualClock: a frame per RT frame, a turn per resolved TB round.
type RareClassState struct {
	FlowDistance float64         `json:"flow_distance,omitempty"`
	KitGranted   bool            `json:"kit_granted,omitempty"`
	Automatic    map[string]bool `json:"automatic,omitempty"`
	AutoFrames   int             `json:"auto_frames,omitempty" ticks:"frames"` // Legacy input, migrated to MMCharacter.AutocastCD on load.
	FlowFrames   int             `json:"flow_frames,omitempty" ticks:"frames"` // Legacy save field; migrated to one persistent charge on load.
	FlowCharges  int             `json:"flow_charges,omitempty"`
	Anchor       SpatialAnchor   `json:"anchor,omitempty"`
	// SpentOpenings are the foes (spawn IDs) whose opening this hero spent.
	// Every living foe starts open; its own attack on the party opens it again.
	SpentOpenings map[string]bool `json:"spent_openings,omitempty"`
	// RefundLock holds back a strike's kill refund until it runs out.
	RefundLock status.DualClock `json:"refund_lock,omitzero"`
	// AutoLocks hold back a technique's on-action AUTO (technique key) after
	// it fired; a manual use ignores them.
	AutoLocks Lockouts `json:"auto_locks,omitempty"`
	// reserved are openings held by strikes in flight: foe ID -> strike
	// serial. Never saved: a save drops projectiles, so they never flew.
	reserved map[string]int64
	// Pages are the lore pages this hero recorded; a starter page needs none.
	Pages map[string]bool `json:"pages,omitempty"`
	// Studies are this hero's studies, one mark per foe; Prediction is her
	// mark on one foe.
	Studies    FoeMarks `json:"studies,omitempty"`
	Prediction FoeMark  `json:"prediction,omitzero"`
	// LegacyStudy is an older save's single study, moved into Studies on load.
	LegacyStudy FoeMark `json:"study,omitzero"`
	// Notes are another hero's study notes this hero carries.
	Notes LoreNotes `json:"notes,omitzero"`
	// Ward absorbs the damage of blows on this hero.
	Ward WardPool `json:"ward,omitzero"`
	// GhostForm is the one Perfect Dodge a collected card granted this hero.
	GhostForm GhostFormState `json:"ghost_form,omitzero"`
}

// GhostFormState is one Ghost Form. Its clock is both the effect's lifetime
// and the wait before the next: a spent or lost form keeps it running.
type GhostFormState struct {
	Clock status.DualClock `json:"clock,omitzero"`
	Spent bool             `json:"spent,omitempty"`
	// Late are the unused forms whose turn-based round is over, by the party
	// turn each ended at: it still answers one shot loosed before that turn. A
	// new form may already run beside them.
	Late []int `json:"-"`
}

// Holds: the running form is not used up.
func (s GhostFormState) Holds() bool { return s.Clock.Active() && !s.Spent }

// Ready: a form is held, or a late one still waits for a shot of its turn.
func (s GhostFormState) Ready() bool { return s.Holds() || len(s.Late) > 0 }

// Spend uses a form up on a hit and reports whether there was one: a late one
// on a shot loosed before its turn, else the running one.
func (s *GhostFormState) Spend(loosedBefore func(turn int) bool) bool {
	if i := slices.IndexFunc(s.Late, loosedBefore); i >= 0 {
		s.Late = slices.Delete(s.Late, i, i+1)
		return true
	}
	held := s.Holds()
	s.Spent = s.Spent || held
	return held
}

// End takes the hero out of the form, keeping its wait.
func (s *GhostFormState) End() { s.Spent, s.Late = s.Clock.Active(), nil }

// FoeMark is a hero's timed mark on one foe (spawn ID). Value is the mark's
// size, fixed when it was set.
type FoeMark struct {
	Target string           `json:"target,omitempty"`
	Value  int              `json:"value,omitempty"`
	Clock  status.DualClock `json:"clock,omitzero"`
}

// On reports the mark is live on foe id.
func (m FoeMark) On(id string) bool { return id != "" && m.Target == id && m.Clock.Active() }

// Set marks foe id for seconds, replacing any earlier mark.
func (m *FoeMark) Set(id string, value, seconds, tps int) {
	*m = FoeMark{Target: id, Value: value}
	m.Clock.Arm(seconds, tps)
}

func (m *FoeMark) tick(turn bool) {
	m.Clock.Tick(turn)
	if !m.Clock.Active() {
		*m = FoeMark{}
	}
}

// FoeMarks are a hero's live marks of one kind, at most one per foe.
type FoeMarks []FoeMark

// Of is the live mark on foe id.
func (ms FoeMarks) Of(id string) (FoeMark, bool) {
	for _, m := range ms {
		if m.On(id) {
			return m, true
		}
	}
	return FoeMark{}, false
}

// On reports a live mark on foe id.
func (ms FoeMarks) On(id string) bool {
	_, ok := ms.Of(id)
	return ok
}

// Set marks foe id for seconds, replacing an earlier mark on it.
func (ms *FoeMarks) Set(id string, value, seconds, tps int) {
	ms.Keep(func(m FoeMark) bool { return m.Target != id })
	var m FoeMark
	m.Set(id, value, seconds, tps)
	*ms = append(*ms, m)
}

// Range is the smallest and largest value of the live marks, 0 and 0 for none.
func (ms FoeMarks) Range() (low, high int) {
	found := false
	for _, m := range ms {
		if !m.Clock.Active() {
			continue
		}
		if !found {
			low, high, found = m.Value, m.Value, true
		}
		low, high = min(low, m.Value), max(high, m.Value)
	}
	return low, high
}

// Keep drops the marks keep rejects.
func (ms *FoeMarks) Keep(keep func(FoeMark) bool) {
	*ms = slices.DeleteFunc(*ms, func(m FoeMark) bool { return !keep(m) })
}

func (ms *FoeMarks) tick(turn bool) {
	for i := range *ms {
		(*ms)[i].tick(turn)
	}
	ms.Keep(func(m FoeMark) bool { return m.Target != "" })
}

// LoreNotes are charges of the study of the hero From (ActorID): they ride
// the carrier's hits on whatever foe From studies at the moment, and an
// action spends one when its normal damage takes HP from that foe.
type LoreNotes struct {
	Key     string `json:"key,omitempty"` // the technique that shared them
	From    uint64 `json:"from,omitempty"`
	Charges int    `json:"charges,omitempty"`
}

// Technique is the notes technique that shared them; nil when the key no
// longer names one.
func (n LoreNotes) Technique() *config.TechniqueDefinition {
	return config.TechniqueAs(n.Key, config.TechniqueNotes)
}

// WardPool lasts until enemy blows deplete it, a new ward replaces it or its
// hero falls (ClearReactiveCombat).
type WardPool struct {
	Key    string `json:"key,omitempty"` // the technique that laid it
	Absorb int    `json:"absorb,omitempty"`
}

// Technique is the ward technique that laid the pool; nil when the key no
// longer names one.
func (w WardPool) Technique() *config.TechniqueDefinition {
	return config.TechniqueAs(w.Key, config.TechniqueWard)
}

// Take absorbs what the pool holds of amount and returns the rest.
func (w *WardPool) Take(amount int) int {
	if w.Absorb <= 0 || amount <= 0 {
		return amount
	}
	taken := min(w.Absorb, amount)
	w.Absorb -= taken
	if w.Absorb == 0 {
		*w = WardPool{}
	}
	return amount - taken
}

type SpatialAnchor struct {
	MapKey string           `json:"map_key,omitempty"`
	X      float64          `json:"x,omitempty"`
	Y      float64          `json:"y,omitempty"`
	Clock  status.DualClock `json:"clock,omitzero"`
	// LegacyFrames is an older save's lifetime, moved into Clock on load.
	LegacyFrames int `json:"frames,omitempty" ticks:"frames"`
}

// Clone is the state a save keeps. It holds no opening for a strike in
// flight: a save keeps no projectiles, so those strikes never flew.
func (r RareClassState) Clone() RareClassState {
	r.Automatic = maps.Clone(r.Automatic)
	r.SpentOpenings = maps.Clone(r.SpentOpenings)
	r.Pages = maps.Clone(r.Pages)
	r.Studies = slices.Clone(r.Studies)
	r.AutoLocks = maps.Clone(r.AutoLocks)
	r.reserved = nil
	return r
}

// Tick advances the state's clocks and drops spent anchors and marks.
func (r *RareClassState) Tick(turn bool) {
	r.Anchor.Clock.Tick(turn)
	if !r.Anchor.Clock.Active() {
		r.Anchor = SpatialAnchor{}
	}
	r.RefundLock.Tick(turn)
	r.AutoLocks.tick(turn)
	r.Studies.tick(turn)
	r.Prediction.tick(turn)
	r.GhostForm.Clock.Tick(turn)
	r.GhostForm.Spent = r.GhostForm.Spent && r.GhostForm.Clock.Active()
}

// OpenTo reports whether foe id is open to this hero: not spent, and not
// held by a strike in flight.
func (r *RareClassState) OpenTo(id string) bool {
	return !r.SpentOpenings[id] && r.reserved[id] == 0
}

// OpeningHeld: a strike of this hero in flight holds foe id's opening.
func (r *RareClassState) OpeningHeld(id string) bool { return r.reserved[id] != 0 }

// ReserveOpening holds foe id's opening for the strike serial until it lands.
func (r *RareClassState) ReserveOpening(id string, serial int64) {
	if r.reserved == nil {
		r.reserved = map[string]int64{}
	}
	r.reserved[id] = serial
}

// SettleOpening ends strike serial's hold on foe id: a clean hit spends the
// opening, anything else gives it back. A hold the foe's own attack already
// cleared stays open.
func (r *RareClassState) SettleOpening(id string, serial int64, spent bool) {
	if r.reserved[id] != serial {
		return
	}
	delete(r.reserved, id)
	if spent {
		if r.SpentOpenings == nil {
			r.SpentOpenings = map[string]bool{}
		}
		r.SpentOpenings[id] = true
	}
}

// Reopen opens foe id to this hero again: its own attack on the party, or a
// Feint. A strike in flight at it then spends nothing (SettleOpening).
func (r *RareClassState) Reopen(id string) {
	r.ReopenSpent(id)
	delete(r.reserved, id)
}

// ReopenSpent opens foe id again if this hero spent it; a strike in flight at
// it keeps its hold.
func (r *RareClassState) ReopenSpent(id string) { delete(r.SpentOpenings, id) }

// HoldsOpeningMarks: this hero spent or holds some foe's opening.
func (r *RareClassState) HoldsOpeningMarks() bool {
	return len(r.SpentOpenings)+len(r.reserved) > 0
}

// KeepOpeningMarks drops this hero's marks on every foe keep refuses.
func (r *RareClassState) KeepOpeningMarks(keep func(id string) bool) {
	maps.DeleteFunc(r.SpentOpenings, func(id string, _ bool) bool { return !keep(id) })
	maps.DeleteFunc(r.reserved, func(id string, _ int64) bool { return !keep(id) })
}

// MigrateLegacyClocks moves an older save's frame counts onto the clocks.
func (r *RareClassState) MigrateLegacyClocks(tps int) {
	status.MigrateFrames(&r.Anchor.Clock, &r.Anchor.LegacyFrames, tps)
	if s := r.LegacyStudy; s.Clock.Active() && s.Target != "" && !r.Studies.On(s.Target) {
		r.Studies = append(r.Studies, s)
	}
	r.LegacyStudy = FoeMark{}
}

// DropOrphanPools drops notes or a ward whose technique left the catalog or
// changed kind since the save: no badge could show it, yet it would still act.
func (r *RareClassState) DropOrphanPools() {
	if r.Notes.Technique() == nil {
		r.Notes = LoreNotes{}
	}
	if r.Ward.Technique() == nil {
		r.Ward = WardPool{}
	}
}

// TechniqueBook is the technique book c's class owns; nil without one.
func (c *MMCharacter) TechniqueBook() *config.TechniqueBook {
	if c == nil {
		return nil
	}
	return config.TechniqueBookOf(c.Class.Key())
}

// techniqueSkill is the skill grading c's technique book (ValidateTechniqueBooks
// holds it to a known key in the class kit).
func (c *MMCharacter) techniqueSkill() (SkillType, bool) {
	b := c.TechniqueBook()
	if b == nil {
		return 0, false
	}
	return SkillTypeFromKey(b.Skill)
}

// TechniqueTier is c's mastery tier in the skill grading its technique book:
// every cost, ladder and number of the book reads it.
func (c *MMCharacter) TechniqueTier() int {
	if st, ok := c.techniqueSkill(); ok {
		return c.SkillTier(st)
	}
	return 0
}

// TechniqueInBook: d is in c's class book and c has the book's grading skill,
// whatever c's level.
func (c *MMCharacter) TechniqueInBook(d *config.TechniqueDefinition) bool {
	st, ok := c.techniqueSkill()
	return ok && d != nil && d.Book == c.Class.Key() && c.HasSkill(st)
}

// TechniqueGap is what keeps a hero from owning a technique.
type TechniqueGap int

const (
	TechniqueOwned       TechniqueGap = iota
	TechniqueNotInBook                // not in the hero's book (TechniqueInBook)
	TechniqueBelowLevel               // the hero has not reached its level
	TechniquePageUnknown              // a lore page the hero does not know
)

// TechniqueGap is why c does not own d, TechniqueOwned when c does: the
// first of the gaps below.
func (c *MMCharacter) TechniqueGap(d *config.TechniqueDefinition) TechniqueGap {
	switch {
	case !c.TechniqueInBook(d):
		return TechniqueNotInBook
	case c.BelowTechniqueLevel(d):
		return TechniqueBelowLevel
	case c.PageUnrecorded(d):
		return TechniquePageUnknown
	}
	return TechniqueOwned
}

// BelowTechniqueLevel: c has not reached technique d's level.
func (c *MMCharacter) BelowTechniqueLevel(d *config.TechniqueDefinition) bool {
	return c.Level < d.Level
}

// PageUnrecorded: d is a lore page c has not recorded.
func (c *MMCharacter) PageUnrecorded(d *config.TechniqueDefinition) bool {
	return d.IsPage() && !c.KnowsPage(d)
}

// OwnsTechnique: nothing keeps c from d (TechniqueGap). Slots, the book and
// every use gate on it.
func (c *MMCharacter) OwnsTechnique(d *config.TechniqueDefinition) bool {
	return c.TechniqueGap(d) == TechniqueOwned
}

// KnowsPage: d is a starter page or one c recorded.
func (c *MMCharacter) KnowsPage(d *config.TechniqueDefinition) bool {
	return d.Page != nil && (d.Page.Starter || c.RareClass.Pages[d.Key])
}

// RecordPage records page d for c; false when c already knew it. A new page
// can raise Bestiary's Intellect: max SP follows, current SP is not refilled.
func (c *MMCharacter) RecordPage(d *config.TechniqueDefinition) bool {
	if c.KnowsPage(d) {
		return false
	}
	if c.RareClass.Pages == nil {
		c.RareClass.Pages = map[string]bool{}
	}
	c.RareClass.Pages[d.Key] = true
	c.RecalculateMaxStatsKeepingCurrent(nil)
	return true
}

// KnownPages counts the pages of c's book that c knows, starters included.
func (c *MMCharacter) KnownPages() int {
	n := 0
	for _, d := range config.BookTechniques(c.Class.Key()) {
		if d.IsPage() && c.KnowsPage(d) {
			n++
		}
	}
	return n
}

// bestiaryIntellect is the Intellect Bestiary gives for c's known pages.
func (c *MMCharacter) bestiaryIntellect() int {
	if !c.HasSkill(SkillBestiary) {
		return 0
	}
	return config.Skills().Bestiary.Intellect(c.KnownPages(), c.SkillTier(SkillBestiary))
}

// BookTechniqueOfKind is the first technique of that kind in c's book,
// whatever c's level; nil for none.
func (c *MMCharacter) BookTechniqueOfKind(kind string) *config.TechniqueDefinition {
	for _, d := range config.BookTechniques(c.Class.Key()) {
		if d.Kind == kind {
			return d
		}
	}
	return nil
}

// StrikeOpeningAt is strike d's opening rule at mastery tier of its book's
// skill: the Grandmaster rule from that rank.
func StrikeOpeningAt(d *config.TechniqueDefinition, tier int) string {
	return d.Strike.OpeningAt(tier >= int(MasteryGrandMaster))
}

// StrikeOpening is strike d's opening rule at c's mastery of its book.
func (c *MMCharacter) StrikeOpening(d *config.TechniqueDefinition) string {
	return StrikeOpeningAt(d, c.TechniqueTier())
}

// skillWeapon is the weapon category skill s works with ("" for none).
func skillWeapon(s SkillType) string {
	k := config.Skills()
	switch s {
	case SkillJewelersEye:
		return k.JewelersEye.Weapon
	case SkillCrosscut:
		return k.Crosscut.Weapon
	case SkillSecondWind:
		return k.SecondWind.Weapon
	case SkillFieldInk:
		return k.FieldInk.Weapon
	}
	return ""
}

// WeaponSkillTier is c's tier in skill s when def is the weapon s works with;
// ok is false without the skill or with another weapon.
func (c *MMCharacter) WeaponSkillTier(s SkillType, def *config.WeaponDefinitionConfig) (tier int, ok bool) {
	if c == nil || def == nil || !c.HasSkill(s) || def.Category != skillWeapon(s) {
		return 0, false
	}
	return c.SkillTier(s), true
}

// ValidateSkillWeapons refuses a skills.yaml whose skill weapon is not a
// weapon category.
func ValidateSkillWeapons() error {
	for _, s := range AllSkills {
		if w := skillWeapon(s); w != "" {
			if _, ok := WeaponSkillForCategory(w); !ok {
				return fmt.Errorf("%s: %s.weapon %q is not a weapon category", config.SkillsPath, s.Key(), w)
			}
		}
	}
	return nil
}

// ValidateTechniqueBooks checks every technique book against the classes: its
// key is a class with a kit, and its grading skill is a known skill of that kit.
func ValidateTechniqueBooks(cfg *config.Config) error {
	if config.GlobalTechniques == nil {
		return fmt.Errorf("technique books: load %s first", config.TechniquesPath)
	}
	for class, b := range config.GlobalTechniques.Books {
		kit, ok := cfg.Characters.Classes[class]
		if _, known := ClassFromKey(class); !known || !ok {
			return fmt.Errorf("%s books.%s: not a class key", config.TechniquesPath, class)
		}
		if _, known := SkillTypeFromKey(b.Skill); !known || !slices.Contains(kit.Skills, b.Skill) {
			return fmt.Errorf("%s books.%s.skill: %q is not a skill of the %s kit", config.TechniquesPath, class, b.Skill, class)
		}
	}
	for _, d := range config.GlobalTechniques.Techniques {
		if d.Strike == nil {
			continue
		}
		if _, ok := WeaponSkillForCategory(d.Strike.Weapon); !ok {
			return fmt.Errorf("%s %s.strike.weapon: %q is not a weapon category", config.TechniquesPath, d.Key, d.Strike.Weapon)
		}
	}
	return nil
}

// AlchemyYield is the items one batch of a family's recipe brews.
func AlchemyYield(tier int, family string) int {
	return config.Skills().Alchemy.Yield[family].At(tier)
}

// BatchYield is how many items one batch of recipe r gives when c brews it.
func (c *MMCharacter) BatchYield(r *config.AlchemyRecipe) int {
	return AlchemyYield(c.SkillTier(SkillAlchemy), r.Family)
}

// The best capable active guide leads the shared party; guides do not stack.
func (p *Party) PathfindingTier() int {
	best := -1
	if p != nil {
		for _, c := range p.Members {
			if c != nil && c.CanAct() && c.HasSkill(SkillPathfinding) {
				best = max(best, c.SkillTier(SkillPathfinding))
			}
		}
	}
	return best
}

func (c *MMCharacter) FlowingStaffCharges() int {
	if c == nil || !c.HasSkill(SkillFlowingStaff) {
		return 0
	}
	return min(config.Skills().FlowingStaff.Charges.At(c.SkillTier(SkillFlowingStaff)), max(0, c.RareClass.FlowCharges))
}

func (c *MMCharacter) ConsumeFlowingStaffCharge() {
	if n := c.FlowingStaffCharges(); n > 0 {
		c.RareClass.FlowCharges = n - 1
	}
}

// Flowing Staff enhances only staff weapon attacks, including ranged staves.
// Damage, critical chance and tooltips share the same charge eligibility.
func (c *MMCharacter) HasChargedStaffAttack(def *config.WeaponDefinitionConfig) bool {
	return def != nil && def.Category == "staff" && c.FlowingStaffCharges() > 0
}

// alchemyFamilies is the line order of the skill.alchemy text, one line per
// recipe family; ValidateAlchemyFamilies holds it to skills.yaml's yields.
var alchemyFamilies = []string{"common", "protective", "empowering", "revival"}

// ValidateAlchemyFamilies refuses a skills.yaml whose alchemy yields name
// other families than the skill text has lines for.
func ValidateAlchemyFamilies() error {
	yields := config.Skills().Alchemy.Yield
	for _, family := range alchemyFamilies {
		if !config.HasAlchemyFamily(family) {
			return fmt.Errorf("%s: alchemy.yield has no %q, which the skill.alchemy text lists", config.SkillsPath, family)
		}
	}
	if len(yields) != len(alchemyFamilies) {
		return fmt.Errorf("%s: alchemy.yield names families beyond %v, which the skill.alchemy text lists", config.SkillsPath, alchemyFamilies)
	}
	return nil
}

// rareSkillDescription is the effect text of a class skill without a common
// rule (books, flasks, rare-class masteries); "" for any other skill.
func rareSkillDescription(skill SkillType) string {
	k := config.Skills()
	switch skill {
	case SkillAlchemy:
		var yields []string
		for _, family := range alchemyFamilies {
			yields = append(yields, masteryProgression(func(tier int) int { return AlchemyYield(tier, family) }))
		}
		return uitext.Text("skill.alchemy", yields[0], yields[1], yields[2], yields[3])
	case SkillPharmacology:
		return uitext.Text("skill.pharmacology", masteryProgression(config.Skills().Pharmacology.HP.At), config.Skills().Pharmacology.HPIntellectDivisor, masteryProgression(config.Skills().Pharmacology.SP.At))
	case SkillBombThrowing:
		return bombThrowingDescription()
	case SkillTranslocation, SkillKnifeWork, SkillFieldcraft:
		return bookSkillDescription(skill)
	case SkillFlowingStaff:
		return uitext.Text("skill.flowing_staff", masteryProgression(config.Skills().FlowingStaff.Charges.At), masteryProgression(config.Skills().FlowingStaff.DamagePct.At))
	case SkillPathfinding:
		return uitext.Text("skill.pathfinding", masteryProgression(config.Skills().Pathfinding.SpeedPct.At))
	case SkillJewelersEye:
		return uitext.Text("skill.jewelers_eye", skillWeapon(skill), masteryProgression(k.JewelersEye.ArmorPiercePct.At))
	case SkillCrosscut:
		return uitext.Text("skill.crosscut", skillWeapon(skill), masteryProgression(k.Crosscut.DamagePct.At), k.Crosscut.ReachTiles)
	case SkillSecondWind:
		return uitext.Text("skill.second_wind", skillWeapon(skill), masteryProgression(k.SecondWind.SP.At))
	case SkillBestiary:
		return uitext.Text("skill.bestiary", MasteryLadder(func(tier int) string { return config.NumberText(k.Bestiary.PerPage(tier)) }))
	case SkillReadTheSigns:
		return uitext.Text("skill.read_the_signs", masteryProgression(k.ReadTheSigns.DamageCutPct.At))
	case SkillFieldInk:
		return uitext.Text("skill.field_ink", masteryProgression(k.FieldInk.IntellectPct.At), skillWeapon(skill))
	}
	return ""
}

// rareSkillGrandmaster is the Grandmaster section of a rare class's skill;
// "" when the rank adds nothing or the skill is not one of them.
func rareSkillGrandmaster(skill SkillType) string {
	k := config.Skills()
	switch skill {
	case SkillTranslocation, SkillKnifeWork:
		return bookSkillGrandmaster(skill)
	case SkillFieldcraft:
		lecture := uitext.Text("skill.fieldcraft_grandmaster", TechniqueName(config.TechniqueStudy), TechniqueName(config.TechniqueNotes), k.Fieldcraft.GrandmasterLectureCharges)
		if line := bookSkillGrandmaster(skill); line != "" {
			return line + "\n" + lecture
		}
		return lecture
	case SkillJewelersEye:
		return uitext.Text("skill.jewelers_eye_grandmaster", strikeNames(skill, func(r *config.StrikeRule) bool { return r.Spends(false) }),
			k.JewelersEye.GrandmasterShredPct, k.JewelersEye.GrandmasterShredSeconds)
	case SkillCrosscut:
		return uitext.Text("skill.crosscut_grandmaster", strikeNames(skill, (*config.StrikeRule).Weakens),
			strikeNames(skill, (*config.StrikeRule).ReopensAtSomeRank))
	case SkillSecondWind:
		return uitext.Text("skill.second_wind_grandmaster", config.Strikes().RefundLockSeconds,
			strikeNames(skill, (*config.StrikeRule).RefundsKill))
	case SkillBestiary:
		return uitext.Text("skill.bestiary_grandmaster")
	case SkillReadTheSigns:
		return uitext.Text("skill.read_the_signs_grandmaster", k.ReadTheSigns.GrandmasterRiderChancePct)
	case SkillFieldInk:
		return uitext.Text("skill.field_ink_grandmaster", skillWeapon(skill), TechniqueName(config.TechniqueStudy))
	}
	return ""
}

// strikeNames names every strike riding the weapon skill works with whose
// rule matches (JoinOr).
func strikeNames(skill SkillType, match func(*config.StrikeRule) bool) string {
	var names []string
	if config.GlobalTechniques != nil {
		for i := range config.GlobalTechniques.Techniques {
			if d := &config.GlobalTechniques.Techniques[i]; d.IsStrike() && d.Strike.Weapon == skillWeapon(skill) && match(d.Strike) {
				names = append(names, d.Name)
			}
		}
	}
	return JoinOr(names)
}

// booksGradedBy is the class keys of the books skill grades, sorted.
func booksGradedBy(skill SkillType) []string {
	var classes []string
	if config.GlobalTechniques != nil {
		for class, b := range config.GlobalTechniques.Books {
			if b.Skill == skill.Key() {
				classes = append(classes, class)
			}
		}
	}
	slices.Sort(classes)
	return classes
}

// bookSkillGrandmaster lists what Grandmaster of skill changes in the book it
// grades: each strike whose opening rule changes at that rank.
func bookSkillGrandmaster(skill SkillType) string {
	var lines []string
	for _, class := range booksGradedBy(skill) {
		for _, d := range config.BookTechniques(class) {
			if d.IsStrike() && d.Strike.OpeningAt(true) != d.Strike.Opening {
				lines = append(lines, uitext.Text("skill.strike_grandmaster_opening", d.Name, config.StrikeOpeningText(d.Strike.OpeningAt(true))))
			}
		}
	}
	return strings.Join(lines, "\n")
}

// TechniqueName names the catalog's technique of that kind; the kind itself
// when none is loaded.
func TechniqueName(kind string) string {
	if d := config.TechniqueOfKind(kind); d != nil {
		return d.Name
	}
	return kind
}

// Read the same definitions used by thrown projectiles. A reference without
// loaded content must not invent a second set of flask balance values.
func bombThrowingDescription() string {
	var lines []string
	keys := config.FlaskKeys()
	if len(keys) == 0 {
		return uitext.Text("skill.bomb_throwing_unloaded", config.Skills().BombThrowing.IntellectDivisor)
	}
	var geometryOrder [][2]int
	geometryNames := map[[2]int][]string{}
	for _, key := range keys {
		d, _ := config.GetItemDefinition(key)
		f := d.Flask
		if f.Reusable {
			continue // Its Alchemy scaling is described on the item itself.
		}
		geometry := [2]int{f.RangeTiles, f.RadiusTiles}
		if len(geometryNames[geometry]) == 0 {
			geometryOrder = append(geometryOrder, geometry)
		}
		geometryNames[geometry] = append(geometryNames[geometry], d.Name)
		line := uitext.Text("skill.flask_damage", d.Name, MasteryValues(f.Damage), config.Skills().BombThrowing.IntellectDivisor, f.Element)
		if f.PoisonSeconds != [4]int{} {
			line += uitext.Text("skill.flask_poison", MasteryValues(f.PoisonSeconds))
		}
		if f.BurnSeconds != [4]int{} {
			line += uitext.Text("skill.flask_burn", MasteryValues(f.BurnSeconds))
		}
		lines = append(lines, line+".")
	}
	for _, geometry := range geometryOrder {
		label := strings.Join(geometryNames[geometry], ", ")
		if len(geometryOrder) == 1 {
			label = uitext.Text("reference.all_flasks")
		}
		lines = append(lines, uitext.Text("skill.flask_geometry", label, geometry[0], geometry[1]))
	}
	return strings.Join(lines, "\n")
}

// bookSkillDescription is the reference text of a skill that grades a
// technique book: each technique from its level, with the ladders it reads.
func bookSkillDescription(skill SkillType) string {
	var lines []string
	title := ""
	for _, class := range booksGradedBy(skill) {
		title = config.GlobalTechniques.Books[class].Title
		for _, d := range config.BookTechniques(class) {
			var effects []string
			switch d.Kind {
			case config.TechniqueFoldStep:
				effects = append(effects, uitext.Text("skill.fold_step", MasteryValues(d.Range), MasteryValues(d.Duration)))
			case config.TechniqueDodge:
				effects = append(effects, uitext.Text("skill.phase_veil", MasteryValues(d.Power), MasteryValues(d.Duration)))
			case config.TechniqueHaste:
				effects = append(effects, uitext.Text("skill.quickening", MasteryValues(d.Power), MasteryValues(d.TBPower), BonusActionCapText(), MasteryValues(d.Duration)))
			case config.TechniqueStrike:
				if !MasteryFlat(d.Power) {
					effects = append(effects, uitext.Text("technique.strike_power", MasteryValues(d.Power)))
				}
				if !MasteryFlat(d.Strike.MissingHPPct) {
					effects = append(effects, uitext.Text("technique.strike_missing_hp", MasteryValues(d.Strike.MissingHPPct)))
				}
			case config.TechniqueStudy:
				effects = append(effects, uitext.Text("technique.study_power", MasteryValues(d.Power)))
				if !MasteryFlat(d.Duration) {
					effects = append(effects, uitext.Text("technique.seconds", MasteryValues(d.Duration)))
				}
			case config.TechniquePredict:
				effects = append(effects, uitext.Text("technique.predict_power", MasteryValues(d.Power)))
			case config.TechniqueNotes:
				effects = append(effects, uitext.Text("technique.notes_power", MasteryValues(d.Power)))
			case config.TechniqueWard:
				effects = append(effects, uitext.Text("technique.ward_power", LoreLadder(d, MasteryValues)))
			default:
				if d.Damaging() {
					effects = append(effects, uitext.Text("technique.lore_power", LoreLadder(d, MasteryValues), d.Damage.School))
					if !MasteryFlat(d.Damage.SlowPct) {
						effects = append(effects, uitext.Text("technique.lore_slow", MasteryValues(d.Damage.SlowPct), d.Damage.SlowSeconds))
					}
				}
			}
			if !MasteryFlat(d.SPCost) {
				effects = append(effects, uitext.Text("reference.sp_cost", MasteryValues(d.SPCost)))
			}
			if len(effects) > 0 {
				lines = append(lines, uitext.Text("skill.technique", d.Name, d.Level, strings.Join(effects, "; ")))
			}
		}
	}
	if len(lines) == 0 {
		return uitext.Text("reference.technique_mastery")
	}
	return uitext.Text("reference.book_techniques", title, strings.Join(lines, "\n"))
}

// LoreLadder is page d's damage or absorb with no hero: its power at every
// tier, printed by ladder, plus the lore's Intellect share.
func LoreLadder(d *config.TechniqueDefinition, ladder func([4]int) string) string {
	return uitext.Text("technique.lore_intellect", ladder(d.Power), config.Lore().IntellectDivisor)
}

// GrantClassItems grants only active heroes' initial supplies. Benching/loading a
// hero never repeats this transaction. Missing catalogs in minimal fixtures defer it.
func (p *Party) GrantClassItems(cfg *config.Config) {
	if p == nil || cfg == nil || config.GlobalItems == nil {
		return
	}
	for _, ch := range p.Members {
		if ch == nil || ch.RareClass.KitGranted {
			continue
		}
		kit := cfg.Characters.Classes[ch.GetClassKey()].Items
		if len(kit) == 0 {
			continue
		}
		ready := make([]items.Item, 0, len(kit))
		for _, entry := range kit {
			item, err := items.TryCreateItemFromYAML(entry.Key)
			if err != nil {
				panic(fmt.Sprintf("class %s supplies: %v", ch.GetClassKey(), err))
			}
			item.Quantity = entry.Count
			ready = append(ready, item)
		}
		for _, item := range ready {
			p.AddItem(item)
		}
		ch.RareClass.KitGranted = true
	}
}

// Purifiable reports removable afflictions without treating a life state as a
// cleanse target. Timers count even when an older save lost its condition icon.
func (c *MMCharacter) Purifiable() bool {
	if c == nil || c.IsGone() {
		return false
	}
	if c.PoisonFramesRemaining > 0 || c.BurnFramesRemaining > 0 || c.IsStunned() || c.ArmorMelted() {
		return true
	}
	for _, condition := range c.Conditions {
		if purifiableCondition(condition) {
			return true
		}
	}
	return false
}

// purifiableCondition is every condition except death, unconsciousness and
// eradication, which need revival rather than a cleanse. A new affliction is
// purifiable without being listed here.
func purifiableCondition(c Condition) bool {
	switch c {
	case ConditionNormal, ConditionUnconscious, ConditionDead, ConditionEradicated:
		return false
	}
	return true
}

// Purify clears afflictions and their clocks, preserving HP/SP and unconsciousness.
func (c *MMCharacter) Purify() bool {
	if !c.Purifiable() {
		return false
	}
	c.clearAfflictionClocks()
	kept := c.Conditions[:0]
	for _, condition := range c.Conditions {
		if !purifiableCondition(condition) {
			kept = append(kept, condition)
		}
	}
	c.Conditions = kept
	return true
}
