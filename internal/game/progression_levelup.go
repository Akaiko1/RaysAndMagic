package game

import (
	"fmt"
	"math/rand"
	"slices"
	"strings"
	uitext "ugataima/assets/text"
	"ugataima/internal/character"
	"ugataima/internal/config"
	"ugataima/internal/spells"
)

type levelUpChoiceOption struct {
	choice         config.LevelUpChoice
	label          string
	masteryPrefix  string
	masteryCurrent string
	masteryNext    string
	masteryRank    int // held rank (character.SkillMastery) while hasMastery
	hasMastery     bool
	skillType      character.SkillType
	school         character.MagicSchoolID
	spellID        spells.SpellID
}

type levelUpChoiceRequest struct {
	charIndex int
	level     int
	options   []levelUpChoiceOption
	selection int
	// Multi-select support. maxSelections == 1 (or 0) is the classic single-pick
	// level-up flow. maxSelections > 1 turns the popup into a "pick K of N"
	// picker (used by Archmage/Lich promotions): rows toggle into `selected`, and
	// a Confirm row applies them all at once, then runs onComplete.
	maxSelections int
	selected      []bool
	title         string
	onComplete    func()
	// padToMinimum keeps this request topped up to MinLevelUpOptions with random
	// mastery upgrades, both when built and when it becomes the active popup.
	// Level-ups set it; the promotion spell picker deliberately does not (its
	// options are that school's spells, and a mastery row would not belong).
	padToMinimum bool
}

// isMultiSelect reports whether this request is a "pick K of N" picker.
func (r *levelUpChoiceRequest) isMultiSelect() bool { return r.maxSelections > 1 }

// selectedCount returns how many options are currently toggled on.
func (r *levelUpChoiceRequest) selectedCount() int {
	n := 0
	for _, s := range r.selected {
		if s {
			n++
		}
	}
	return n
}

// confirmRowIndex is the cursor index of the Confirm row (only for multi-select),
// drawn just below the last option.
func (r *levelUpChoiceRequest) confirmRowIndex() int { return len(r.options) }

func (g *MMGame) queueLevelUpChoices(char *character.MMCharacter, level int, choices []config.LevelUpChoice) {
	if char == nil || g.party == nil {
		return
	}
	charIndex := g.partyIndex(char)
	if charIndex == -1 {
		// Benched (non-active) hero: bank the owed choice on the character; it
		// surfaces when they're swapped into the active party.
		bankOwedLevelChoice(char, level)
		return
	}

	options := buildLevelUpChoiceOptions(char, choices)
	// Always offer at least MinLevelUpOptions: when level_up.yaml specifies fewer
	// (or none, e.g. levels 6/9/12), pad with random upgrades of skills the
	// character already owns so the player still gets a meaningful choice.
	options = padLevelUpOptions(char, options)
	if len(options) == 0 {
		return
	}
	g.levelUpChoiceQueue = append(g.levelUpChoiceQueue, levelUpChoiceRequest{
		charIndex:     charIndex,
		level:         level,
		options:       options,
		selection:     0,
		maxSelections: 1,
		selected:      make([]bool, len(options)),
		padToMinimum:  true,
	})
}

// xpShare is each hero's part of a kill's experience: the kill is split by
// the active party, and every living hero then gains that share.
func (g *MMGame) xpShare(xp int) int {
	if g.party == nil || len(g.party.Members) == 0 {
		return 0
	}
	return xp / len(g.party.Members)
}

// grantSharedXP gives `amount` experience to every LIVING hero - active party,
// tavern reserve, and imprisoned captives - and applies any level-ups. Benched
// heroes thus "train alongside the party" (their stat points / L3 choice bank
// unspent). The living-only rule is uniform, so a downed hero (even benched)
// gains nothing. Single source for all XP-award sites. No-op without combat.
func (g *MMGame) grantSharedXP(amount int) {
	g.grantSharedXPFromMap(amount, "")
}

// Only monster awards supply a map key; scripted rewards have no kill budget.
func (g *MMGame) grantSharedXPFromMap(amount int, mapKey string) {
	defer g.updatePartyLevelUnlocks()
	if amount <= 0 || g.combat == nil || g.party == nil {
		return
	}
	// A Grandmaster of Learning teaches the whole party: a flat % to everyone,
	// on top of each hero's own per-tier bonus.
	teacherPct := g.learningTeacherBonusPct()
	totalGain := 0
	g.forEachLivingXPRecipient(func(m *character.MMCharacter, announce bool) {
		gain := experienceWithLearning(m, amount, teacherPct)
		gain = g.capAdventureExperience(m, mapKey, gain)
		m.Experience += gain
		totalGain += gain
		g.combat.checkLevelUp(m, announce)
	})
	g.totalExperienceEarned += totalGain
}

// Awarding and previewing XP share the same living recipients and bench policy.
func (g *MMGame) forEachLivingXPRecipient(visit func(*character.MMCharacter, bool)) {
	if g.party == nil {
		return
	}
	for i, roster := range [][]*character.MMCharacter{g.party.Members, g.party.Reserve, g.party.Captive} {
		for _, hero := range roster {
			if hero != nil && hero.HitPoints > 0 {
				visit(hero, i == 0)
			}
		}
	}
}

// experienceWithLearning applies personal and party bonuses with one rounding
// step. Callers provide a living hero and apply any map budget afterwards.
func experienceWithLearning(hero *character.MMCharacter, amount, teacherPct int) int {
	pct := config.Skills().Learning.XPPctPerTier.At(hero.SkillTier(character.SkillLearning)) + teacherPct
	return amount + amount*pct/100
}

// learningTeacherBonusPct returns the party-wide XP percentage contributed by a
// living Grandmaster of Learning ("teacher"). Counted once for the whole party.
func (g *MMGame) learningTeacherBonusPct() int {
	if g.party == nil {
		return 0
	}
	for m := range g.party.Heroes() {
		if m.HitPoints > 0 && m.SkillTier(character.SkillLearning) >= int(character.MasteryGrandMaster) {
			return config.Skills().Learning.GrandmasterPartyXPPct
		}
	}
	return 0
}

// bankOwedLevelChoice records a level-up choice owed to a benched character
// (dedup), to be surfaced when they next enter the active party.
func bankOwedLevelChoice(char *character.MMCharacter, level int) {
	for _, l := range char.OwedLevelChoices {
		if l == level {
			return
		}
	}
	char.OwedLevelChoices = append(char.OwedLevelChoices, level)
}

// swapRosterMember exchanges an active party member with a reserve member and
// reconciles the level-up choice queue: the outgoing member's un-consumed
// queued choices are banked back onto them, and the incoming member's banked
// choices are queued for their new slot. The outgoing member's fight clocks
// close (character.ClockworkGearState.LeaveParty), and the notes of its
// study end on every hero (endNotesOf).
func (g *MMGame) swapRosterMember(activeIdx, reserveIdx int) bool {
	if g.party == nil || activeIdx < 0 || activeIdx >= len(g.party.Members) ||
		reserveIdx < 0 || reserveIdx >= len(g.party.Reserve) {
		return false
	}
	outgoing := g.party.Members[activeIdx]
	g.benchQueuedChoices(activeIdx, outgoing)
	// Fight clocks stay with the active party: what the hero owes lands now,
	// while still a member, as it would have in the fight.
	g.landHeroDebts(outgoing, outgoing.Clockwork.LeaveParty())
	if !g.party.SwapActiveReserve(activeIdx, reserveIdx) {
		return false
	}
	g.endNotesOf(outgoing)
	g.clearFocusMode()
	// Buffs (Bless) belong to the ACTIVE party: the incoming hero picks up the
	// current bonuses, the benched one sheds them - otherwise a swap freezes a
	// buff on the bench forever (or the newcomer fights unbuffed). Route through
	// applyPartyStatBonuses (not a partial hand-roll) so the incoming member also
	// picks up card-granted BonusMaxHP/BonusRegenPct - a member benched before the
	// party found a Jungle Idol/Troll Card would otherwise swap back in with
	// stale (zero) values until some unrelated change happened to recompute them.
	outgoing.BuffBonuses = character.StatBonuses{}
	outgoing.BonusMaxHP = 0
	outgoing.BonusWeaponBaseDamage = 0
	outgoing.BonusRegenPct = 0
	outgoing.BuffHPRegenPct, outgoing.BuffManaRegenPct = 0, 0
	outgoing.RecalculateMaxStatsKeepingCurrent(g.config)
	g.applyPartyStatBonuses()
	g.drainOwedChoices(activeIdx)
	return true
}

// benchQueuedChoices removes any queued level-up choices for the given active
// slot and banks their levels back onto the character (they're leaving the party).
func (g *MMGame) benchQueuedChoices(charIndex int, char *character.MMCharacter) {
	if char == nil {
		return
	}
	kept := g.levelUpChoiceQueue[:0]
	for _, req := range g.levelUpChoiceQueue {
		if req.charIndex == charIndex {
			bankOwedLevelChoice(char, req.level)
			continue
		}
		kept = append(kept, req)
	}
	g.levelUpChoiceQueue = kept
	g.levelUpChoiceOpen = false
	g.levelUpChoiceIdx = 0
}

// drainOwedChoices queues every choice owed to the character now occupying the
// given active slot, then clears their owed list.
func (g *MMGame) drainOwedChoices(charIndex int) {
	if charIndex < 0 || charIndex >= len(g.party.Members) {
		return
	}
	char := g.party.Members[charIndex]
	if char == nil || len(char.OwedLevelChoices) == 0 {
		return
	}
	owed := char.OwedLevelChoices
	char.OwedLevelChoices = nil
	for _, lvl := range owed {
		// Queue unconditionally: even levels with no explicit level_up.yaml entry
		// (6/9/12/...) still get padded to MinLevelUpOptions random upgrades.
		if lvl == 0 && char.Promotion == character.PromotionArchmage {
			g.openPromotionSpellPicker(charIndex, character.MagicSchoolLight, "Archmage: Choose Light Spells")
		} else if lvl == 0 && char.Promotion == character.PromotionLich {
			g.openPromotionSpellPicker(charIndex, character.MagicSchoolDark, "Lich: Choose Dark Spells")
		} else if lvl > 0 {
			g.queueLevelUpChoices(char, lvl, config.GetLevelUpChoices(char.GetClassKey(), lvl))
		}
	}
}

func (g *MMGame) currentLevelUpChoice() *levelUpChoiceRequest {
	if !g.levelUpChoiceOpen || len(g.levelUpChoiceQueue) == 0 {
		return nil
	}
	if g.levelUpChoiceIdx < 0 || g.levelUpChoiceIdx >= len(g.levelUpChoiceQueue) {
		g.levelUpChoiceOpen = false
		return nil
	}
	return &g.levelUpChoiceQueue[g.levelUpChoiceIdx]
}

func (g *MMGame) hasLevelUpChoiceForChar(charIndex int) bool {
	for _, req := range g.levelUpChoiceQueue {
		if req.charIndex == charIndex {
			return true
		}
	}
	return false
}

func (g *MMGame) openLevelUpChoiceForChar(charIndex int) {
	if g.levelUpChoiceOpen {
		return
	}
	for i, req := range g.levelUpChoiceQueue {
		if req.charIndex == charIndex {
			if !g.pruneLevelUpOptions(&g.levelUpChoiceQueue[i]) {
				// Every option went stale: nothing left to pick, dissolve the request.
				g.levelUpChoiceQueue = append(g.levelUpChoiceQueue[:i], g.levelUpChoiceQueue[i+1:]...)
				return
			}
			g.levelUpChoiceIdx = i
			g.levelUpChoiceOpen = true
			g.levelUpChoiceQueue[i].selection = 0
			return
		}
	}
}

func (g *MMGame) closeLevelUpChoice() {
	g.levelUpChoiceOpen = false
	g.levelUpChoiceIdx = 0
}

// applyLevelUpOption applies a single chosen option to the character.
func (g *MMGame) applyLevelUpOption(char *character.MMCharacter, option levelUpChoiceOption) {
	switch option.choice.Type {
	case "spell":
		if char.LearnSpell(option.spellID) {
			g.AddCombatMessage(uitext.Text("dialog.learned", char.Name, spellName(option.spellID)))
		} else {
			g.AddCombatMessage(uitext.Text("combat.already_knows", char.Name, spellName(option.spellID)))
		}
	case "weapon_mastery", "armor_mastery":
		if g.trainSkill(char, option.skillType) {
			g.AddCombatMessage(uitext.Text("combat.s_mastery_increased", char.Name, option.skillType.String()))
		} else {
			g.AddCombatMessage(uitext.Text("combat.s_mastery_is_already_at_maximum", char.Name, option.skillType.String()))
		}
	case "magic_mastery":
		if upgradeMagicMastery(char, option.school) {
			g.AddCombatMessage(uitext.Text("combat.s_magic_mastery_increased", char.Name, option.school.DisplayName()))
		} else {
			g.AddCombatMessage(uitext.Text("combat.s_magic_mastery_is_already_at", char.Name, option.school.DisplayName()))
		}
	}
}

// popLevelUpChoice removes the active request from the queue and closes the popup.
func (g *MMGame) popLevelUpChoice() {
	idx := g.levelUpChoiceIdx
	if idx < 0 || idx >= len(g.levelUpChoiceQueue) {
		g.closeLevelUpChoice()
		return
	}
	if len(g.levelUpChoiceQueue) == 1 {
		g.levelUpChoiceQueue = g.levelUpChoiceQueue[:0]
	} else {
		g.levelUpChoiceQueue = append(g.levelUpChoiceQueue[:idx], g.levelUpChoiceQueue[idx+1:]...)
	}
	g.closeLevelUpChoice()
}

// levelUpOptionPickable reports whether picking the option would still change
// the character - an option goes stale when an earlier stacked popup already
// maxed the same skill or taught the same spell.
func levelUpOptionPickable(char *character.MMCharacter, opt *levelUpChoiceOption) bool {
	switch strings.ToLower(opt.choice.Type) {
	case "spell":
		return !characterKnowsSpellByID(char, opt.spellID)
	case "weapon_mastery", "armor_mastery", "magic_mastery":
		return opt.hasMastery
	}
	return true
}

// consumeLevelUpChoice applies a single-select choice and pops the request.
// Used by the classic level-up flow (maxSelections == 1). A stale option
// ("(Max)" / "(Already Known)") is refused without spending the choice.
func (g *MMGame) consumeLevelUpChoice(choiceIdx int) {
	req := g.currentLevelUpChoice()
	if req == nil {
		return
	}
	if choiceIdx < 0 || choiceIdx >= len(req.options) {
		return
	}
	charIndex := req.charIndex
	if charIndex < 0 || charIndex >= len(g.party.Members) {
		return
	}
	char := g.party.Members[charIndex]
	opt := &req.options[choiceIdx]
	setLevelUpOptionDisplay(char, opt)
	if !levelUpOptionPickable(char, opt) {
		return
	}
	g.applyLevelUpOption(char, *opt)
	g.popLevelUpChoice()
}

// toggleLevelUpSelection flips option `idx` on/off in a multi-select picker,
// enforcing the maxSelections cap (a new toggle past the cap is ignored).
func (g *MMGame) toggleLevelUpSelection(idx int) {
	req := g.currentLevelUpChoice()
	if req == nil || idx < 0 || idx >= len(req.options) || idx >= len(req.selected) {
		return
	}
	if req.selected[idx] {
		req.selected[idx] = false
		return
	}
	if req.selectedCount() >= req.maxSelections {
		return // already picked the maximum
	}
	req.selected[idx] = true
}

// confirmLevelUpSelections applies every toggled option in a multi-select
// picker, runs onComplete, and pops the request. No-op until exactly
// maxSelections are chosen.
func (g *MMGame) confirmLevelUpSelections() {
	req := g.currentLevelUpChoice()
	if req == nil || !req.isMultiSelect() {
		return
	}
	if req.selectedCount() != req.maxSelections {
		return
	}
	charIndex := req.charIndex
	if charIndex < 0 || charIndex >= len(g.party.Members) {
		return
	}
	char := g.party.Members[charIndex]
	for i, on := range req.selected {
		if on && i < len(req.options) {
			g.applyLevelUpOption(char, req.options[i])
		}
	}
	onComplete := req.onComplete
	g.popLevelUpChoice()
	if onComplete != nil {
		onComplete()
	}
}

// setLevelUpOptionDisplay (re)computes an option's display fields (label and
// mastery prefix/current/next) from the character's CURRENT state. Single source
// for building, padding, and refreshing options so a stacked second popup can't
// show a stale "Novice -> Expert" after the first popup already raised mastery.
// hasMastery ends false for a maxed (Grandmaster) skill/school.
func setLevelUpOptionDisplay(char *character.MMCharacter, opt *levelUpChoiceOption) {
	switch strings.ToLower(opt.choice.Type) {
	case "spell":
		def, err := spells.GetSpellDefinitionByID(opt.spellID)
		if err != nil {
			return
		}
		if characterKnowsSpellByID(char, opt.spellID) {
			opt.label = fmt.Sprintf("Learn Spell: %s (Already Known)", def.Name)
		} else {
			opt.label = fmt.Sprintf("Learn Spell: %s", def.Name)
		}
	case "weapon_mastery", "armor_mastery":
		label, current, next, ok := masteryOptionLabel(char, opt.skillType)
		opt.label, opt.masteryCurrent, opt.masteryNext, opt.hasMastery = label, current, next, ok
		opt.masteryRank = 0
		if skill, held := char.Skills[opt.skillType]; held {
			opt.masteryRank = int(skill.Mastery)
		}
		if ok {
			opt.masteryPrefix = fmt.Sprintf("%s Mastery: ", opt.skillType.String())
		} else {
			opt.masteryPrefix = ""
		}
	case "magic_mastery":
		label, current, next, ok := magicMasteryOptionLabel(char, opt.school)
		opt.label, opt.masteryCurrent, opt.masteryNext, opt.hasMastery = label, current, next, ok
		opt.masteryRank = 0
		if skill, held := char.MagicSchools[opt.school]; held {
			opt.masteryRank = int(skill.Mastery)
		}
		if ok {
			opt.masteryPrefix = fmt.Sprintf("%s Magic Mastery: ", opt.school.DisplayName())
		} else {
			opt.masteryPrefix = ""
		}
	}
}

func buildLevelUpChoiceOptions(char *character.MMCharacter, choices []config.LevelUpChoice) []levelUpChoiceOption {
	var options []levelUpChoiceOption
	add := func(opt levelUpChoiceOption) {
		setLevelUpOptionDisplay(char, &opt)
		// SAME pickability rule as pruneLevelUpOptions: a maxed mastery or an
		// already-known spell is not an offer, and must not occupy a slot that
		// padLevelUpOptions would otherwise fill (level_up.yaml repeats some
		// spells across levels - the Archer is offered Lightning at 3 AND 9).
		if !levelUpOptionPickable(char, &opt) {
			return
		}
		options = append(options, opt)
	}
	for _, choice := range choices {
		switch strings.ToLower(choice.Type) {
		case "spell":
			if choice.Spell == "" {
				continue
			}
			spellID := spells.SpellID(choice.Spell)
			if _, err := spells.GetSpellDefinitionByID(spellID); err != nil {
				continue
			}
			add(levelUpChoiceOption{choice: choice, spellID: spellID})
		case "weapon_mastery", "armor_mastery":
			skillType, ok := skillTypeFromKey(choice.Skill)
			if !ok {
				continue
			}
			add(levelUpChoiceOption{choice: choice, skillType: skillType})
		case "magic_mastery":
			if strings.ToLower(choice.School) == "any" {
				for school := range char.MagicSchools {
					add(levelUpChoiceOption{
						choice: config.LevelUpChoice{Type: choice.Type, School: string(school)},
						school: school,
					})
				}
			} else {
				school := character.MagicSchoolID(choice.School)
				if _, ok := char.MagicSchools[school]; !ok {
					continue
				}
				add(levelUpChoiceOption{choice: choice, school: school})
			}
		}
	}
	return options
}

// padLevelUpOptions ensures a level-up choice presents at least MinLevelUpOptions
// entries. It appends random "upgrade an existing skill/school" options for
// skills the character already owns (and hasn't maxed), skipping any already in
// the list, until the minimum is met or candidates run out.
func padLevelUpOptions(char *character.MMCharacter, options []levelUpChoiceOption) []levelUpChoiceOption {
	if char == nil || len(options) >= MinLevelUpOptions {
		return options
	}

	// Skills/schools already represented (don't re-offer the same upgrade).
	usedSkills := make(map[character.SkillType]bool)
	usedSchools := make(map[character.MagicSchoolID]bool)
	for _, opt := range options {
		switch strings.ToLower(opt.choice.Type) {
		case "weapon_mastery", "armor_mastery":
			usedSkills[opt.skillType] = true
		case "magic_mastery":
			usedSchools[opt.school] = true
		}
	}

	var candidates []levelUpChoiceOption
	addCandidate := func(opt levelUpChoiceOption) {
		setLevelUpOptionDisplay(char, &opt)
		if !opt.hasMastery { // already Grandmaster -> not a real upgrade
			return
		}
		candidates = append(candidates, opt)
	}
	for skillType := range char.Skills {
		if !usedSkills[skillType] {
			addCandidate(levelUpChoiceOption{choice: config.LevelUpChoice{Type: "weapon_mastery"}, skillType: skillType})
		}
	}
	for school := range char.MagicSchools {
		if !usedSchools[school] {
			addCandidate(levelUpChoiceOption{choice: config.LevelUpChoice{Type: "magic_mastery", School: string(school)}, school: school})
		}
	}

	rand.Shuffle(len(candidates), func(i, j int) {
		candidates[i], candidates[j] = candidates[j], candidates[i]
	})
	for _, cand := range candidates {
		if len(options) >= MinLevelUpOptions {
			break
		}
		options = append(options, cand)
	}
	return options
}

// pruneLevelUpOptions recomputes option labels against the character's current
// state and DROPS options that no longer upgrade anything (an earlier stacked
// popup may have maxed the same skill or taught the same spell). Runs when a
// request becomes the active popup; reports whether any options remain.
func (g *MMGame) pruneLevelUpOptions(req *levelUpChoiceRequest) bool {
	if req == nil || req.charIndex < 0 || req.charIndex >= len(g.party.Members) {
		return false
	}
	char := g.party.Members[req.charIndex]
	if char == nil {
		return false
	}
	kept := req.options[:0]
	selected := make([]bool, 0, len(req.options))
	for i := range req.options {
		setLevelUpOptionDisplay(char, &req.options[i])
		if levelUpOptionPickable(char, &req.options[i]) {
			kept = append(kept, req.options[i])
			selected = append(selected, i < len(req.selected) && req.selected[i])
		}
	}
	req.options = kept
	if req.padToMinimum {
		// A dropped option must be REPLACED, not silently missing: state can
		// change between building the request and showing it (stacked popups, a
		// trader purchase, a lectern), so re-pad with random mastery upgrades.
		req.options = padLevelUpOptions(char, req.options)
	}
	if len(req.selected) > 0 {
		req.selected = append(selected, make([]bool, len(req.options)-len(selected))...)
	}
	if req.maxSelections > len(req.options) {
		req.maxSelections = len(req.options)
	}
	return len(req.options) > 0
}

func masteryOptionLabel(char *character.MMCharacter, skillType character.SkillType) (string, string, string, bool) {
	name := skillType.String()
	if !skillType.UsesMastery() {
		return name + " (Racial Passive)", "", "", false
	}
	current := character.MasteryNovice
	if skill, ok := char.Skills[skillType]; ok {
		current = skill.Mastery
	}
	if current >= character.MasteryGrandMaster {
		return fmt.Sprintf("%s Mastery: %s (Max)", name, current.String()), "", "", false
	}
	next := current + 1
	return fmt.Sprintf("%s Mastery: %s -> %s", name, current.String(), next.String()), current.String(), next.String(), true
}

func magicMasteryOptionLabel(char *character.MMCharacter, school character.MagicSchoolID) (string, string, string, bool) {
	name := school.DisplayName()
	if skill, ok := char.MagicSchools[school]; ok {
		if skill.Mastery >= character.MasteryGrandMaster {
			return fmt.Sprintf("%s Magic Mastery: %s (Max)", name, skill.Mastery.String()), "", "", false
		}
		next := skill.Mastery + 1
		return fmt.Sprintf("%s Magic Mastery: %s -> %s", name, skill.Mastery, next),
			skill.Mastery.String(), next.String(), true
	}
	return fmt.Sprintf("%s Magic Mastery: Novice -> Expert", name), character.MasteryNovice.String(), character.MasteryExpert.String(), true
}

// skillTypeFromKey resolves authored mastery choices through the character
// skill catalog, including misc and class skills. "weapon_mastery" is the
// historical choice tag; it must not restrict the lookup to weapon categories.
func skillTypeFromKey(key string) (character.SkillType, bool) {
	skill, ok := character.SkillTypeFromKey(strings.ToLower(strings.TrimSpace(key)))
	return skill, ok && skill.UsesMastery()
}

func characterKnowsSpellByID(char *character.MMCharacter, spellID spells.SpellID) bool {
	return char != nil && char.KnowsSpell(spellID)
}

// spellName is a spell's display name, or its id when the catalog lacks it.
func spellName(id spells.SpellID) string {
	if def, err := spells.GetSpellDefinitionByID(id); err == nil {
		return def.Name
	}
	return string(id)
}

// buffSourceName names any timed-status source: spell, crate buff, technique or draught.
func buffSourceName(id string) string {
	if def, err := spells.GetSpellDefinitionByID(spells.SpellID(id)); err == nil {
		return def.Name
	}
	if b := config.CrateBuff(id); b != nil {
		return b.Name
	}
	if d := config.TechniqueFromID(id); d != nil {
		return d.Name
	}
	if def, ok := config.GetItemDefinition(id); ok {
		return def.Name
	}
	return id
}

func upgradeSkillMastery(char *character.MMCharacter, skillType character.SkillType) bool {
	if !skillType.UsesMastery() {
		return false
	}
	skill, ok := char.Skills[skillType]
	if !ok {
		skill = &character.Skill{Mastery: character.MasteryNovice}
		char.Skills[skillType] = skill
	}
	return skill.IncreaseMastery()
}

// trainSkill raises a skill's mastery and refreshes derived stats so any
// stat-feeding skill (e.g. Bodybuilding -> Max HP) updates immediately, just
// like spending an Endurance point. Single entry point for both the level-up
// choice and the NPC trainer. Returns false if already at max mastery.
func (g *MMGame) trainSkill(char *character.MMCharacter, skillType character.SkillType) bool {
	if !upgradeSkillMastery(char, skillType) {
		return false
	}
	char.RecalculateMaxStatsGrantingGain(g.config)
	return true
}

func upgradeMagicMastery(char *character.MMCharacter, school character.MagicSchoolID) bool {
	skill, ok := char.MagicSchools[school]
	if !ok {
		return false
	}
	return skill.IncreaseMastery()
}

// levelUpChoicePanel is the level-up popup's geometry, shared by drawing,
// hover selection and clicks. Targets are the option rows, then (multi-select)
// the Confirm button at index len(options).
type levelUpChoicePanel struct {
	panel, emblem, confirm layoutRect
	options                int
	rowH                   int
	multi                  bool
	footerY                int
}

const (
	levelUpChoiceW      = 480
	levelUpChoiceRule   = 54 // hairline under the header
	levelUpChoiceTop    = 64 // first option row
	levelUpChoiceRowH   = 30
	levelUpChoiceRowGap = 4
	levelUpChoiceFooter = 34
	levelUpConfirmW     = 140
)

func makeLevelUpChoicePanel(req *levelUpChoiceRequest, screenW, screenH int) levelUpChoicePanel {
	p := levelUpChoicePanel{rowH: levelUpChoiceRowH}
	if req != nil {
		p.options, p.multi = len(req.options), req.isMultiSelect()
		// A mastery names its ranks under the skill, as at the trainer's.
		if slices.ContainsFunc(req.options, func(o levelUpChoiceOption) bool { return o.hasMastery }) {
			p.rowH = skillTrainerRowH
		}
	}
	const confirmH = levelUpChoiceRowH + levelUpChoiceRowGap + 6
	listH := p.options * (p.rowH + levelUpChoiceRowGap)
	h := levelUpChoiceTop + listH + levelUpChoiceFooter
	if p.multi {
		h += confirmH
	}
	p.panel = centeredRect(screenW, screenH, levelUpChoiceW, h)
	p.emblem = layoutRect{p.panel.x + 16, p.panel.y + 16, 24, 24}
	y := p.panel.y + levelUpChoiceTop + listH
	if p.multi {
		p.confirm = layoutRect{p.panel.right() - 16 - levelUpConfirmW, y + 2, levelUpConfirmW, levelUpChoiceRowH}
		y += confirmH
	}
	p.footerY = y + (levelUpChoiceFooter-uiTextCharHeight)/2 - 4
	return p
}

// target is option row i, or the Confirm button at index len(options).
func (p levelUpChoicePanel) target(i int) layoutRect {
	if p.multi && i == p.options {
		return p.confirm
	}
	return layoutRect{p.panel.x + 16, p.panel.y + levelUpChoiceTop + i*(p.rowH+levelUpChoiceRowGap), p.panel.w - 32, p.rowH}
}

// targetAt is the row or button under (x, y), -1 for none.
func (p levelUpChoicePanel) targetAt(x, y int) int {
	n := p.options
	if p.multi {
		n++
	}
	for i := 0; i < n; i++ {
		if r := p.target(i); isMouseHoveringBox(x, y, r.x, r.y, r.right(), r.bottom()) {
			return i
		}
	}
	return -1
}
