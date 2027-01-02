package game

import (
	"fmt"
	"sort"
	"strconv"
	"strings"

	"ugataima/internal/character"
	"ugataima/internal/spells"
)

type npcDialogVars struct {
	Name  string
	Spell string
	Cost  int
}

type trainerOption struct {
	Label     string
	Current   character.SkillMastery
	Next      character.SkillMastery
	Cost      int
	IsMagic   bool
	SkillType character.SkillType
	School    character.MagicSchoolID
}

func npcHasSpellTrading(npc *character.NPC) bool {
	return npc != nil && len(npc.SpellData) > 0
}

func npcHasMerchant(npc *character.NPC) bool {
	return npc != nil && (npc.FreeGoods || npc.SellAvailable || len(npc.MerchantStock) > 0)
}

func npcHasSkillTraining(npc *character.NPC) bool {
	return npc != nil && npc.Type == character.NPCTypeSkillTrainer
}

// probeUngatedNPC builds an authored NPC for a BOOT CHECK, with its gate cleared:
// the question these checks ask is what the NPC would be with its service open.
// The real dispatch is production code and may read party or world state, so the
// probe hands it a real NPC rather than a zero value.
func probeUngatedNPC(npcKey string) (*character.NPC, error) {
	npc, err := character.CreateNPCFromConfig(npcKey, 0, 0)
	if err != nil {
		return nil, err
	}
	if npc == nil {
		return nil, fmt.Errorf("NPC %q could not be built", npcKey)
	}
	return openedNPC(npc), nil
}

// openedNPC is a freshly built NPC as the party finds it once its service is
// open: with no gate, and a summoner with the rows buildStatueChoices lays, of
// which it always has the Leave.
func openedNPC(npc *character.NPC) *character.NPC {
	npc.RequiresQuest = ""
	if len(npc.Summons) > 0 && npc.DialogueData != nil {
		npc.DialogueData = npc.DialogueData.WithChoices([]*character.NPCDialogueChoice{{Action: "leave"}})
	}
	return npc
}

// npcDataHasGatedService reports whether an authored NPC owns a service
// requires_quest can withhold. It asks the two things the gate itself acts on -
// isGatedService (the kind dispatch's own downgrade rule) and the service
// dialogue actions - so anything the runtime withholds is accepted here. The
// probe clears the gate (the question is what the NPC would be with the shop
// open) and returns a build failure rather than reporting it as "owns no
// service".
func (g *MMGame) npcDataHasGatedService(npcKey string) (bool, error) {
	npc, err := probeUngatedNPC(npcKey)
	if err != nil {
		return false, err
	}
	return npcOwnsGatedService(npc, g.npcDialogKindFor(npc)), nil
}

func npcOwnsGatedService(npc *character.NPC, kind npcDialogKind) bool {
	if kind.isGatedService() {
		return true
	}
	// A service is not always a tabbed dialog: a duel master offers its bout as a
	// plain choice and resolves to dialogKindChoices. The gate withholds those by
	// ACTION, so the probe asks the same set - two definitions of "service" would
	// mean authoring that the runtime withholds and the validator calls unguarded.
	// At any depth - that is where the choice filter strips them.
	gated := false
	_ = npc.DialogueData.WalkChoices(func(c *character.NPCDialogueChoice) error {
		if dialogActions[c.Action].service {
			gated = true
		}
		return nil
	})
	return gated
}

// npcDialogHasTalkTab reports whether a tabbed dialog carries its conversation
// tab RIGHT NOW - "Quests" on a spell trader, "Talk" on a buff service. ONE
// predicate for the strip, Tab key and click router. It uses filtered root
// rows, while retaining a live branch until the player returns from it.
func (g *MMGame) npcDialogHasTalkTab(npc *character.NPC) bool {
	// From the ROOT rows, not from whatever info branch the player stands in: a
	// node whose rows all filter out would make the strip - and the Tab key gated
	// on it - vanish mid-conversation. Asked from the draw pass, so it reads state
	// and never writes it.
	if npc == nil || npc.DialogueData == nil {
		return false
	}
	// A branch already on screen retains its route back even if quest state
	// changes and filters out the last root topic. It retires on return to root.
	return (g.dialogNPC == npc && g.currentDialogNode() != nil) ||
		len(g.npcChoiceRows(npc, npc.DialogueData.Choices, true)) > 0
}

// validateNPCDispatch checks that the game can run and draw every authored
// row and service: paid buffs name real party buffs, a service shows in the
// dialog its kind dispatches to, a fixed-layout dialog draws its rows, and
// every action name is dispatched.
func (g *MMGame) validateNPCDispatch() error {
	for _, check := range []func() error{g.validateNPCCastBuffs, g.validateServicesAreReachable, g.validateDialogueRowsAreDrawable, g.validateDialogueActionsAreDispatched} {
		if err := check(); err != nil {
			return npcFileError(err)
		}
	}
	return nil
}

// npcFileError names the file of an NPC catalog check, for the author who has to
// open it.
func npcFileError(err error) error {
	if err != nil {
		return fmt.Errorf("assets/npcs.yaml: %w", err)
	}
	return nil
}

// mapConfigError is the same for a check of one map's configuration.
func mapConfigError(mapKey string, err error) error {
	return fmt.Errorf("assets/map_configs.yaml: map %q: %w", mapKey, err)
}

// validateServicesAreReachable fails the boot when an NPC carries a service
// that no dialog will ever show. Authoring only COPIES the data; what draws a
// service is the kind dispatch, and tavern / buff service / card collector /
// spell trader / trainer each win before the shop - so a trader that also
// rents rooms, or a trainer with stock, sells nothing and says nothing about it.
func (g *MMGame) validateServicesAreReachable() error {
	if character.NPCConfigInstance == nil {
		return nil
	}
	for _, npcKey := range sortedMapKeys(character.NPCConfigInstance.NPCs) {
		data := character.NPCConfigInstance.NPCs[npcKey]
		if data == nil {
			continue
		}
		npc, err := probeUngatedNPC(npcKey)
		if err != nil {
			return fmt.Errorf("NPC %q cannot be built: %w", npcKey, err)
		}
		if err := g.servicesReachableFor(npcKey, data, npc); err != nil {
			return err
		}
	}
	return nil
}

// servicesReachableFor is the rule above for one definition; npc is its build,
// opened (openedNPC).
func (g *MMGame) servicesReachableFor(npcKey string, data *character.NPCData, npc *character.NPC) error {
	kind := g.npcDialogKindFor(npc)
	switch {
	case len(data.Spells) > 0 && kind != dialogKindSpellTrader:
		return fmt.Errorf("NPC %q authors %d spell rows but resolves to the %s dialog - its spell shop would never be drawn",
			npcKey, len(data.Spells), kind)
	case len(data.Training) > 0 && kind != dialogKindSkillTrainer:
		return fmt.Errorf("NPC %q offers training but resolves to the %s dialog - its training would never be drawn", npcKey, kind)
	case npcHasMerchant(npc) && !kind.drawsShop():
		hint := ""
		if character.IsLockedDoor(npc) {
			hint = "; an opened door is gone, so give the shop to another NPC"
		} else if kind == dialogKindChoices {
			hint = "; set shop_dialogue to give the shop its own tab"
		}
		return fmt.Errorf("NPC %q has shop stock but resolves to the %s dialog - its shop would never be drawn%s", npcKey, kind, hint)
	case data.ShopDisplay != "" && !kind.drawsShop():
		return fmt.Errorf("NPC %q has shop_display but resolves to the %s dialog - its shop display would never be drawn", npcKey, kind)
	case data.ArenaBoard && kind != dialogKindArenaGladiator:
		return fmt.Errorf("NPC %q has arena_board but resolves to the %s dialog - its champions' board would never be drawn; it needs a shop and a dialogue row", npcKey, kind)
	case data.HideWhenVisited && npcOwnsGatedService(npc, kind):
		return fmt.Errorf("NPC %q has hide_when_visited, which takes its services away for good once it is done: drop hide_when_visited", npcKey)
	}
	return nil
}

// ShopOffer tells the editor how a shop of an authored NPC would show.
type ShopOffer struct {
	Drawn     bool   // stock on it would be on the screen
	Tabbed    bool   // the shop shares its dialog with the conversation, a champions' board too
	NeedsFlag bool   // sharing takes shop_dialogue, which nothing else on the NPC stands in for
	Dialog    string // the dialog it would open
}

// NPCShopOffer answers it for this definition.
func NPCShopOffer(key string, data *character.NPCData) ShopOffer {
	if data == nil {
		return ShopOffer{}
	}
	npc := openedNPC(character.NewNPCFromData(key, data, 0, 0))
	npc.SellAvailable, npc.ShopDialogue = true, false
	alone := npcDialogKindUngated(npc).drawsShop()
	npc.ShopDialogue = true
	kind := npcDialogKindUngated(npc)
	tabbed := kind == dialogKindArenaGladiator
	return ShopOffer{kind.drawsShop() && !data.HideWhenVisited, tabbed, tabbed && !alone, kind.String()}
}

// sortedMapKeys orders any keyed catalog for VALIDATION: a boot check that
// returns on the first bad entry must name the same one every run, or a fixed
// error looks unfixed when the next one takes its place.
func sortedMapKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for key := range m {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

// validateDialogueActionsAreDispatched fails the boot on an action name nothing
// runs. Every gate that classifies rows - the service gate, the conclusion rule,
// the prop route - keys off this string, and a typo currently draws a row that
// does nothing at all. Every service action must also be dispatched: a paid row
// the switch does not know about takes the money nowhere.
func (g *MMGame) validateDialogueActionsAreDispatched() error {
	if character.NPCConfigInstance == nil {
		return nil
	}
	for _, npcKey := range sortedMapKeys(character.NPCConfigInstance.NPCs) {
		if err := dialogueActionsDispatchedFor(npcKey, character.NPCConfigInstance.NPCs[npcKey]); err != nil {
			return err
		}
	}
	return nil
}

// dialogueActionsDispatchedFor is the rule above for one definition.
func dialogueActionsDispatchedFor(npcKey string, data *character.NPCData) error {
	if data == nil || data.Dialogue == nil {
		return nil
	}
	var offender error
	_ = data.Dialogue.WalkChoices(func(c *character.NPCDialogueChoice) error {
		if offender != nil || c == nil {
			return nil
		}
		if len(c.Choices) > 0 && c.Action != "info" {
			offender = fmt.Errorf("NPC %q dialogue row %q carries nested choices under action %q; only info opens child rows",
				npcKey, c.Text, c.Action)
			return nil
		}
		if _, ok := dialogActions[c.Action]; !ok {
			offender = fmt.Errorf("NPC %q dialogue row %q declares action %q, which nothing dispatches - the row would draw and do nothing",
				npcKey, c.Text, c.Action)
		}
		return nil
	})
	return offender
}

// validateDialogueRowsAreDrawable fails the boot when an NPC authors dialogue
// rows that no surface will ever draw. The kind dispatch decides the surface, and
// a fixed-layout kind (mastery grid, card grid, shop grid) has none - a row on one
// of those is silently dead.
//
// Two shapes are legitimate and must keep passing:
//   - a SERVICE row the kind draws itself: the tavern reads its rest/food/roster/
//     stash rows by action (they are service actions);
//   - a row that lives only BEHIND the gate: while requires_quest is unpaid the
//     dispatch downgrades to dialogKindChoices, which draws everything. Nadira's
//     errand is authored exactly this way, and her rows stop being reachable at
//     the same moment they stop being kept (conclusion).
//
// So for a fixed-layout kind, every quest row must name the GATE's own quest. A
// second chained errand - the pattern used freely on other givers - would open
// behind the paid gate and be unreachable forever, with nothing at boot to say so.
func (g *MMGame) validateDialogueRowsAreDrawable() error {
	if character.NPCConfigInstance == nil {
		return nil
	}
	for _, npcKey := range sortedMapKeys(character.NPCConfigInstance.NPCs) {
		data := character.NPCConfigInstance.NPCs[npcKey]
		if data == nil || len(data.Summons) == 0 && (data.Dialogue == nil || len(data.Dialogue.Choices) == 0) {
			continue
		}
		npc, err := probeUngatedNPC(npcKey)
		if err != nil {
			return fmt.Errorf("NPC %q authors dialogue rows or summons but cannot be built: %w", npcKey, err)
		}
		if err := g.dialogueRowsDrawableFor(npcKey, data, npc, nil); err != nil {
			return err
		}
	}
	return nil
}

// dialogueRowsDrawableFor is the rule above for one definition; npc is its
// build, opened (openedNPC). A leave row passes in any dialog, since a fixed one
// closes itself, except mustDraw: a row being added must actually be drawn.
func (g *MMGame) dialogueRowsDrawableFor(npcKey string, data *character.NPCData, npc *character.NPC, mustDraw *character.NPCDialogueChoice) error {
	kind, locked := g.npcDialogKindFor(npc), character.IsLockedDoor(npc)
	if len(data.Summons) > 0 {
		if data.Dialogue == nil {
			return fmt.Errorf("NPC %q summons, which needs a dialogue to choose the summons in", npcKey)
		}
		if locked || !kind.drawsDialogueRows() {
			return fmt.Errorf("NPC %q summons, but opens no dialog that would draw the summons", npcKey)
		}
	}
	// Summons (buildStatueChoices) and a lock (lockedDoorChoices) lay their own
	// rows, a Leave included, over the authored ones.
	if len(data.Summons) > 0 || locked {
		return data.Dialogue.WalkChoices(func(c *character.NPCDialogueChoice) error {
			if c.Action == "leave" && c != mustDraw {
				return nil
			}
			return fmt.Errorf("NPC %q: its dialog shows nothing but its summons or its lock, so its %q row %q is never drawn", npcKey, c.Action, c.Text)
		})
	}
	if kind.drawsDialogueRows() || data.Dialogue == nil {
		return nil
	}
	drawn := func(c *character.NPCDialogueChoice, atRoot bool) bool {
		if kind == dialogKindSerpentPortal {
			return atRoot && c.Action == "enter_map"
		}
		return kind.questPanel() && atRoot && c.Prop != nil // the device is these rows
	}
	var offender error
	var walk func([]*character.NPCDialogueChoice, bool)
	walk = func(choices []*character.NPCDialogueChoice, atRoot bool) {
		for _, c := range choices {
			if offender != nil || c == nil || drawn(c, atRoot) {
				continue
			}
			if dialogActions[c.Action].service {
				// Fixed taverns consume these four ROOT rows directly. No other
				// fixed-layout kind, and no nested row, has such a surface.
				if !(kind == dialogKindTavern && atRoot && tavernDrawsAction(c.Action)) {
					offender = fmt.Errorf("NPC %q resolves to the %s dialog, which never draws its %q service row %q at this dialogue depth",
						npcKey, kind, c.Action, c.Text)
				} else if first := data.Dialogue.TopLevelChoice(c.Action); first != c {
					// The tavern reads one row per service: the first.
					offender = fmt.Errorf("NPC %q resolves to the tavern dialog, which draws only its first %q row %q, never %q",
						npcKey, c.Action, first.Text, c.Text)
				}
			} else if c.Action != "leave" || c == mustDraw || character.IsWalkUpPropType(npc.Type) {
				// Everything else needs a gate to be reachable at all: while
				// requires_quest is unpaid the dispatch downgrades to choices.
				if data.RequiresQuest == "" {
					offender = fmt.Errorf("NPC %q resolves to the %s dialog, which draws no authored rows, so its %q row %q is never drawn anywhere",
						npcKey, kind, c.Action, c.Text)
				} else if (c.Action == "give_quest" || c.Action == "turn_in_quest" || c.Prop != nil) && c.QuestID != data.RequiresQuest {
					offender = fmt.Errorf("NPC %q resolves to the %s dialog, which draws no authored rows, so its %q row for quest %q could only ever be reached while requires_quest %q is unpaid - it would be unreachable for the rest of the run",
						npcKey, kind, c.Action, c.QuestID, data.RequiresQuest)
				}
			}
			walk(c.Choices, false)
		}
	}
	walk(data.Dialogue.Choices, true)
	return offender
}

// npcHasChoiceDialog reports whether the NPC presents a choice prompt - either
// an encounter (combat / quest pickup), a locked door with its derived unlock
// options, or a pure dialogue with authored selectable options. Both flow
// through the same encounter-style UI and input handler.
func npcHasChoiceDialog(npc *character.NPC) bool {
	return npc != nil && (npc.EncounterData != nil || lockedDoorClosed(npc) ||
		(npc.DialogueData != nil && len(npc.DialogueData.Choices) > 0))
}

func npcSpellKeys(npc *character.NPC) []string {
	if npc == nil || npc.SpellData == nil {
		return []string{}
	}
	keys := make([]string, 0, len(npc.SpellData))
	for key := range npc.SpellData {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

func trainerOptions(char *character.MMCharacter, npc *character.NPC) []trainerOption {
	if char == nil {
		return nil
	}
	options := make([]trainerOption, 0, len(char.Skills)+len(char.MagicSchools))
	for skillType, skill := range char.Skills {
		if skill == nil || !skillType.UsesMastery() || skill.Mastery >= character.MasteryGrandMaster {
			continue
		}
		next := skill.Mastery + 1
		cost, offered := npc.TrainingCost(skill.Mastery)
		if !offered {
			continue
		}
		options = append(options, trainerOption{
			Label:     skillType.String(),
			Current:   skill.Mastery,
			Next:      next,
			Cost:      cost,
			SkillType: skillType,
		})
	}
	for school, skill := range char.MagicSchools {
		if skill == nil || skill.Mastery >= character.MasteryGrandMaster {
			continue
		}
		next := skill.Mastery + 1
		cost, offered := npc.TrainingCost(skill.Mastery)
		if !offered {
			continue
		}
		options = append(options, trainerOption{
			Label:   school.DisplayName() + " Magic",
			Current: skill.Mastery,
			Next:    next,
			Cost:    cost,
			IsMagic: true,
			School:  school,
		})
	}
	sort.Slice(options, func(i, j int) bool {
		if options[i].IsMagic != options[j].IsMagic {
			return !options[i].IsMagic
		}
		return options[i].Label < options[j].Label
	})
	return options
}

// canCharacterLearnNPCSpell gates a shop row by its CATALOG KEY (the spell id,
// validated at load) and asks the CHARACTER - never the display name, and never
// one school string: a dual-school page sells to a holder of either school.
func canCharacterLearnNPCSpell(char *character.MMCharacter, spellKey string) bool {
	if char == nil || spellKey == "" {
		return false
	}
	return char.HasSchoolOpenFor(spells.SpellID(spellKey))
}

func formatNPCDialogue(template string, vars npcDialogVars) string {
	if template == "" {
		return ""
	}

	replaced := strings.ReplaceAll(template, "{name}", vars.Name)
	replaced = strings.ReplaceAll(replaced, "{spell}", vars.Spell)
	replaced = strings.ReplaceAll(replaced, "{cost}", strconv.Itoa(vars.Cost))

	if !strings.Contains(replaced, "%") {
		return replaced
	}

	args := make([]interface{}, 0)
	usedName := false
	usedSpell := false
	for i := 0; i < len(replaced); i++ {
		if replaced[i] != '%' || i+1 >= len(replaced) {
			continue
		}
		verb := replaced[i+1]
		if verb == '%' {
			i++
			continue
		}
		switch verb {
		case 's':
			if !usedName {
				args = append(args, vars.Name)
				usedName = true
			} else if !usedSpell {
				args = append(args, vars.Spell)
				usedSpell = true
			} else {
				args = append(args, "")
			}
		case 'd':
			args = append(args, vars.Cost)
		}
		i++
	}
	if len(args) == 0 {
		return replaced
	}
	return fmt.Sprintf(replaced, args...)
}
