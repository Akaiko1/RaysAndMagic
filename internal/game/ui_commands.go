package game

import (
	"ugataima/internal/character"
	"ugataima/internal/items"
	"ugataima/internal/quests"
	"ugataima/internal/world"
)

// UI commands retain the geometry and content of a completed display. Their
// model adapters run during Update, before keyboard handling and world pause.
// The adapters reuse the existing transaction rules; Draw never invokes them.
type uiCommandKind uint8

const (
	uiCommandClick uiCommandKind = iota
	uiCommandDrag
	uiCommandHold
	uiCommandPointer // Screen gestures tick once per Update, including release.
)

type uiInputCommand struct {
	kind   uiCommandKind
	bounds layoutRect
	apply  func()
}

type uiDisplayIdentity struct {
	world        *world.World3D
	party        *character.Party
	modal        modalLayerSnapshot
	screen       uiScreenIdentity
	state        [16]int
	items        uint64
	partyCreate  *partyCreateState
	questManager *quests.QuestManager
	questState   uint64
	rosterSwap   *rosterSwapRequest
	atlasRegion  string
	atlasPage    int
}

// Screen ownership is shared by the display barrier and raw pointer gestures.
// The gesture owner survives Draw, unlike the displayed-command snapshot.
type uiScreenIdentity struct {
	app           AppScreen
	entry         EntryMenuMode
	choosing      bool // party creation is on its difficulty page
	width, height int
}

func (ui *UISystem) inputScreenIdentity() uiScreenIdentity {
	g := ui.game
	choosing := g.partyCreate != nil && g.partyCreate.choosing
	return uiScreenIdentity{g.appScreen, g.entryMenuMode, choosing, g.config.GetScreenWidth(), g.config.GetScreenHeight()}
}

type uiDisplayedInput struct {
	building, suspended  bool
	processingClick      bool
	capturedGameplay     bool
	audioSelection       int // Last presented keyboard target; not a gesture owner.
	quickDrag, stashDrag uiDragIdentity
	holdIdentity         uiDisplayIdentity
	holdActor            *character.MMCharacter
	commands             []uiInputCommand
	identity             uiDisplayIdentity
	actors               []*character.MMCharacter
	sequence             uint64
	ready                bool
	pointerScreen        uiScreenIdentity
	pointerScreenSet     bool
}

func (ui *UISystem) syncPointerScreen() {
	d := &ui.displayedInput
	screen := ui.inputScreenIdentity()
	if d.pointerScreenSet && d.pointerScreen != screen ||
		ui.game.audioSliderDrag >= 0 && !ui.audioSettingsOwnsInput() {
		ui.cancelScreenPointerGestures()
	}
	if d.pointerScreenSet && d.pointerScreen != screen {
		// A held thumb belongs to its screen. A stale display after the
		// drag's own scroll must not drop it, so only a screen change does.
		ui.scrollDrag = scrollbarDrag{}
	}
	d.pointerScreen, d.pointerScreenSet = screen, true
}

func (ui *UISystem) cancelScreenPointerGestures() {
	g := ui.game
	if g.gameLoop != nil && g.gameLoop.inputHandler != nil {
		g.gameLoop.inputHandler.cancelMouseAttack()
	}
	ui.cancelWidgetPointerGestures()
}

func (ui *UISystem) cancelWidgetPointerGestures() {
	g := ui.game
	ui.atlas.dragging, ui.atlas.pointerReady = false, false
	g.entryMenuRootPressArmed = false
	g.device.drag = dragGesture{}
	if g.partyCreate != nil {
		g.partyCreate.clearPending()
		g.partyCreate.clearDrag()
	}
	if g.audioSliderDrag >= 0 {
		g.saveAudioSettings()
		g.audioSliderDrag = -1
	}
}

func (ui *UISystem) displayIdentity() uiDisplayIdentity {
	g := ui.game
	id := uiDisplayIdentity{world: g.world, party: g.party, partyCreate: g.partyCreate, modal: ui.topModalSnapshot(), screen: ui.inputScreenIdentity()}
	id.rosterSwap = g.pendingRosterSwap
	if g.mapOverlayOpen {
		id.atlasRegion, id.atlasPage = ui.atlas.region, ui.atlas.page
	}
	id.state = [16]int{g.savePage,
		boolInt(g.menuOpen), int(g.currentTab), g.selectedChar, ui.inventoryPage, ui.inventoryTab, ui.spellPage, ui.questPage,
		boolInt(ui.inventoryContextOpen), ui.inventoryContextIndex, g.selectedSchool, g.selectedSpell, g.statisticsTab, g.statisticsRevision, g.achievementsScroll, g.statisticsScroll}
	hash := uint64(14695981039346656037)
	mix := func(v uint64) { hash ^= v; hash *= 1099511628211 }
	mix(uint64(g.selectedRare))
	mix(uint64(g.selectedLorePage))
	mix(uint64(g.alchemyBatches))
	mix(ui.alchemyRevision)
	mix(uint64(uiFontGeneration)) // a new font moves every measured label
	mix(uint64(boolInt(ui.questChronicle)))
	mix(uint64(boolInt(g.fontListOpen)))
	mix(uint64(boolInt(g.brewAnimation != nil)))
	mix(uint64(g.settingsTab))
	mix(uint64(g.highScoreDifficulty.Order())) // the tab rebinds every run's row
	// A page switch rebinds every control below the tabs.
	mix(uint64(g.settingsPage()))
	mix(uint64(g.buildsSettingsClass))
	mix(uint64(g.buildsRosterScroll))
	mix(uint64(ui.personalInventoryPage))
	mix(uint64(ui.personalInventoryTab))
	for _, offset := range g.potionSettingsScroll {
		mix(uint64(offset))
	}
	item := func(it items.Item) { mix(uiItemIdentity(it)) }
	if g.party != nil {
		mix(g.party.ContentRevision())
		mix(uint64(len(g.party.Inventory)))
		for _, it := range g.party.Inventory {
			item(it)
		}
		for _, group := range [][]*character.MMCharacter{g.party.Members, g.party.Reserve} {
			mix(uint64(len(group)))
			for _, ch := range group {
				if ch == nil {
					mix(0)
					continue
				}
				mix(uint64(len(ch.Inventory)))
				for _, it := range ch.Inventory {
					item(it)
				}
				for schoolIndex, school := range character.AllMagicSchools {
					mix(uint64(schoolIndex))
					if skill := ch.MagicSchools[school]; skill != nil {
						mix(uint64(skill.Mastery) + 1)
						for _, spell := range skill.KnownSpells {
							for i := 0; i < len(spell); i++ {
								mix(uint64(spell[i]))
							}
							mix(0)
						}
					} else {
						mix(0)
					}
				}
				for slot := items.EquipSlot(0); slot <= items.SlotQuickAction; slot++ {
					it, ok := ch.Equipment[slot]
					mix(uint64(slot))
					mix(uint64(boolInt(ok)))
					if ok {
						item(it)
					}
				}
				for _, it := range ch.QuickSlots {
					if it == nil {
						mix(0)
					} else {
						mix(1)
						item(*it)
					}
				}
				mix(uint64(boolInt(ch.QuickSecondRow))) // moves the tabs' bars and pager
			}
		}
	}
	if g.stash != nil {
		// Every chest cell by position (empty ones too); the collections as an
		// order-free sum, since map order is random and sorting would allocate
		// every frame.
		for _, it := range g.stash.Slots {
			item(it)
		}
		var sum uint64
		for _, places := range [2]map[string][]items.Item{g.stash.Collection, g.stash.Album} {
			for _, place := range places {
				for i, it := range place {
					sum += uiItemIdentity(it) ^ uint64(i+1)*0x9e3779b97f4a7c15
				}
			}
		}
		mix(sum)
	}
	if g.dialogActive && g.dialogNPC != nil {
		for _, entry := range g.merchantVisibleStock() {
			if entry == nil {
				mix(0)
				continue
			}
			item(entry.Item)
			mix(uint64(entry.Quantity))
			mix(uint64(entry.Cost))
			mix(uint64(entry.GoldCost))
		}
	}
	mix(uint64(g.rosterScroll))
	if g.partyCreate != nil {
		mix(uint64(g.partyCreate.poolScroll))
	}
	id.items = hash
	// Quest progress changes card order, claim buttons and NPC branches without
	// necessarily changing inventory or gold (including zero-reward quests).
	if g.questManager != nil && (g.dialogActive || g.menuOpen && g.currentTab == TabQuests) {
		id.questManager = g.questManager
		g.questManager.EachQuest(func(q *quests.Quest) {
			if q == nil {
				return
			}
			h := uint64(14695981039346656037)
			add := func(v uint64) { h ^= v; h *= 1099511628211 }
			for i := range q.ID {
				add(uint64(q.ID[i]))
			}
			for _, ch := range []byte(q.Status()) {
				add(uint64(ch))
			}
			add(uint64(q.CurrentCount))
			add(uint64(q.DynamicTarget))
			add(uint64(boolInt(q.Completed)))
			add(uint64(boolInt(q.RewardsClaimed)))
			add(uint64(len(q.Activity.Collected)))
			for _, set := range [...]quests.PlateSet{q.Activity.Plates.Dead, q.Activity.Plates.Pressed, q.Activity.Plates.Marked} {
				add(uint64(set))
			}
			// EachQuest walks a map: combine independently hashed entries so
			// iteration order cannot invalidate an unchanged display.
			id.questState ^= h
		})
	}
	return id
}

func (ui *UISystem) beginDisplayedInput() {
	d := &ui.displayedInput
	d.building = true
	ui.scrollDragShown = false
	ui.hoverDwell.seen = false
	d.suspended = false
	d.audioSelection = -1
	// Release captured references from the previous layout before reuse.
	clear(d.commands)
	d.commands = d.commands[:0]
	d.actors = d.actors[:0]
	if ui.game.party != nil {
		d.actors = append(d.actors, ui.game.party.Members...)
		d.actors = append(d.actors, ui.game.party.Reserve...)
	}
	// First command: a right click anywhere dismisses a target picker.
	layer := ui.topModalLayer()
	if cancel := ui.game.pickerCancel(layer); cancel != nil {
		ui.registerDisplayedModalMouse(func(ih *InputHandler) {
			if ih.game.consumeRightClickMatching(func(queuedClick) bool { return true }) {
				cancel()
			}
		}, layer)
	}
}

func (ui *UISystem) endDisplayedInput() {
	d := &ui.displayedInput
	d.building = false
	d.ready = true
	if !ui.scrollDragShown {
		// The held thumb's list is gone from the frame - its menu closed,
		// another tab or a modal took over - so the grab ends with it.
		ui.scrollDrag = scrollbarDrag{}
	}
	if !ui.hoverDwell.seen {
		// Nothing drawn this frame is under a resting pointer.
		ui.hoverDwell = hoverDwell{}
	}
	// Presentation may clamp a page; identity describes the layout just drawn.
	d.identity = ui.displayIdentity()
}

func (ui *UISystem) displayedInputCurrent() bool {
	d := &ui.displayedInput
	if ui.game.appScreen == AppScreenInGame && ui.game.classicBusy() && !ui.game.gameplayPausedByOverlay() {
		return false
	}
	if !d.ready || d.identity != ui.displayIdentity() {
		return false
	}
	g := ui.game
	if g.party == nil {
		return len(d.actors) == 0
	}
	if len(d.actors) != len(g.party.Members)+len(g.party.Reserve) {
		return false
	}
	i := 0
	for _, group := range [][]*character.MMCharacter{g.party.Members, g.party.Reserve} {
		for _, ch := range group {
			if d.actors[i] != ch {
				return false
			}
			i++
		}
	}
	return true
}

// onDisplayedInput is also usable from direct Update/model adapters: only a
// Draw registration defers execution. Closures capture displayed slot indices,
// item values and layout coordinates, protected by the frame identity check.
func (ui *UISystem) onDisplayedInput(kind uiCommandKind, bounds layoutRect, apply func()) {
	if !ui.displayedInput.building {
		apply()
		return
	}
	if !ui.displayedInput.suspended {
		ui.displayedInput.commands = append(ui.displayedInput.commands, uiInputCommand{kind: kind, bounds: bounds, apply: apply})
	}
}

// onClick registers a click over r: when the queued left click lands in r
// and enabled holds, it is consumed and run - the rect is stated once.
func (ui *UISystem) onClick(r layoutRect, enabled bool, run func()) {
	ui.onGatedClick(r, func() bool { return enabled }, run)
}

// onGatedClick is onClick with a gate read at dispatch, for state an earlier
// click in the same Update can change (modal ownership, the hub).
func (ui *UISystem) onGatedClick(r layoutRect, gate func() bool, run func()) {
	ui.onDisplayedInput(uiCommandClick, r, func() {
		if gate() && ui.game.consumeLeftClickIn(r.x, r.y, r.right(), r.bottom()) {
			run()
		}
	})
}

// Register existing Update mouse adapters only for the modal being displayed.
// Keyboard, wheel and hover polling still run once in InputHandler.HandleInput.
func (ui *UISystem) registerDisplayedModalMouse(handle func(*InputHandler), layers ...modalLayerID) {
	if !ui.displayedInput.building {
		return
	}
	for _, layer := range layers {
		if ui.topModalLayer() == layer {
			// A trainer popup is drawn inside the otherwise suspended overlay
			// group. Its explicit top-layer match still owns this adapter.
			ui.displayedInput.commands = append(ui.displayedInput.commands, uiInputCommand{apply: func() {
				handler := InputHandler{game: ui.game}
				handle(&handler)
			}})
			return
		}
	}
}

func (ui *UISystem) displayedDragPending() bool {
	g := ui.game
	return g.drag.armed || g.drag.active || g.dragPickedUp || g.dragDropAt == 1 ||
		g.stashDrag.armed || g.stashDrag.active || g.stashDragPickedUp || g.stashDragDrop
}

func (ui *UISystem) dispatchDisplayedInput() {
	d := &ui.displayedInput
	g := ui.game
	d.capturedGameplay = false
	if ui.topModalLayer() != modalLayerStat || ui.statHoldStat != "" &&
		(d.holdIdentity != ui.displayIdentity() || d.holdActor != ui.statHoldMember()) {
		ui.statHoldStat = ""
		ui.statHoldFrames = 0
	}
	defer func() {
		if ui.statHoldStat != "" {
			d.holdIdentity, d.holdActor = ui.displayIdentity(), ui.statHoldMember()
		}
	}()
	if !d.ready {
		return
	}
	ui.validateDisplayedDrags()
	dragPending := ui.displayedDragPending()
	holdPending := ui.topModalLayer() == modalLayerStat && (pointerLeftPressed() || ui.statHoldStat != "")
	pointerPending := false
	for _, cmd := range d.commands {
		pointerPending = pointerPending || cmd.kind == uiCommandPointer
	}
	if len(g.mouseLeftClicks) == 0 && len(g.mouseRightClicks) == 0 && !dragPending && !holdPending && !pointerPending {
		return
	}
	if !ui.displayedInputCurrent() {
		ui.dropQueuedClicks()
		// A hero advancing or inventory changing invalidates widget commands,
		// not a held world attack. Screen/modal changes have their own barrier.
		ui.cancelWidgetPointerGestures()
		ui.suspendDisplayedDrags()
		return
	}
	ui.syncCharacterHubClickContext()
	// Hold timers, drag edges and screen gestures tick once per Update, regardless of queued
	// clicks. Click adapters then see one event at a time in timestamp order.
	left, right := g.mouseLeftClicks, g.mouseRightClicks
	g.mouseLeftClicks, g.mouseRightClicks = nil, nil
	for _, cmd := range d.commands {
		if !(cmd.kind == uiCommandDrag && dragPending || cmd.kind == uiCommandHold && holdPending || cmd.kind == uiCommandPointer) {
			continue
		}
		if cmd.kind == uiCommandPointer && pointerCancelJustPress() {
			continue
		}
		if cmd.kind == uiCommandDrag && cmd.bounds.w > 0 && cmd.bounds.h > 0 {
			hit := func(x, y int) bool {
				return isMouseHoveringBox(x, y, cmd.bounds.x, cmd.bounds.y, cmd.bounds.right(), cmd.bounds.bottom())
			}
			if !(g.drag.armed && hit(g.drag.startX, g.drag.startY) || g.dragDropAt == 1 && hit(g.drag.curX, g.drag.curY) ||
				g.stashDrag.armed && hit(g.stashDrag.startX, g.stashDrag.startY) || g.stashDragDrop && hit(g.stashDrag.curX, g.stashDrag.curY)) {
				continue
			}
		}
		if !ui.displayedInputCurrent() {
			break
		}
		cmd.apply()
	}
	ui.captureDisplayedDrags()
	remainingLeft, remainingRight := []queuedClick(nil), []queuedClick(nil)
	d.processingClick = true
	for len(left) > 0 || len(right) > 0 {
		if !ui.displayedInputCurrent() {
			break
		}
		isLeft := len(left) > 0 && (len(right) == 0 || left[0].at <= right[0].at)
		d.sequence++
		if isLeft {
			g.mouseLeftClicks = []queuedClick{left[0]}
			left = left[1:]
		} else {
			g.mouseRightClicks = []queuedClick{right[0]}
			right = right[1:]
		}
		for _, cmd := range d.commands {
			if len(g.mouseLeftClicks) == 0 && len(g.mouseRightClicks) == 0 {
				break
			}
			if cmd.kind == uiCommandDrag || cmd.kind == uiCommandPointer {
				continue
			}
			if cmd.bounds.w > 0 && cmd.bounds.h > 0 {
				queue := g.mouseRightClicks
				if isLeft {
					queue = g.mouseLeftClicks
				}
				if len(queue) == 0 || !isMouseHoveringBox(queue[0].x, queue[0].y, cmd.bounds.x, cmd.bounds.y, cmd.bounds.right(), cmd.bounds.bottom()) {
					continue
				}
			}
			if !ui.displayedInputCurrent() {
				break
			}
			cmd.apply()
		}
		// Only exploration has downstream world hit tests. Unmatched clicks
		// on any interface belong to its background and must not be replayed
		// against a widget that appears or moves there on a later Draw.
		if g.appScreen == AppScreenInGame && ui.topModalLayer() == modalLayerNone && g.worldClickAllowed() && ui.displayedInputCurrent() {
			remainingLeft = append(remainingLeft, g.mouseLeftClicks...)
			remainingRight = append(remainingRight, g.mouseRightClicks...)
		}
		g.mouseLeftClicks, g.mouseRightClicks = nil, nil
	}
	d.processingClick = false
	g.mouseLeftClicks, g.mouseRightClicks = remainingLeft, remainingRight
	if g.dragDropAt == 1 {
		g.clearDrag()
	}
	if g.stashDragDrop {
		g.clearStashDrag()
	}
	if !ui.displayedInputCurrent() {
		ui.dropQueuedClicks()
	}
}

func (ui *UISystem) statHoldMember() *character.MMCharacter {
	g := ui.game
	if g.party == nil || g.statPopupCharIdx < 0 || g.statPopupCharIdx >= len(g.party.Members) {
		return nil
	}
	return g.party.Members[g.statPopupCharIdx]
}

// uiItemIdentity includes provenance and count, including legacy untracked
// items. It does not assign IDs or otherwise mutate items while rendering.
func uiItemIdentity(it items.Item) uint64 {
	hash := uint64(14695981039346656037)
	mix := func(v uint64) { hash ^= v; hash *= 1099511628211 }
	mix(it.InstanceID)
	mix(uint64(it.Type))
	mix(uint64(it.Count()))
	for _, text := range []string{it.Name, string(it.SpellEffect), it.Technique, it.Trap, it.Flask} {
		for i := 0; i < len(text); i++ {
			mix(uint64(text[i]))
		}
		mix(0)
	}
	for _, part := range it.Lineages {
		mix(part.ID)
		mix(uint64(part.Quantity))
	}
	return hash
}

// Gesture identity survives Draws: a newly rendered bag must not silently
// retarget an already carried item after reorder, stack merge or roster swap.
type uiDragIdentity struct {
	active      bool
	screen      uiScreenIdentity
	modal       modalLayerSnapshot
	menuOpen    bool
	tab         int
	world       *world.World3D
	party       *character.Party
	actor       *character.MMCharacter
	bagOwner    *character.MMCharacter
	kind, index int
	item        uint64
}

func (ui *UISystem) currentDragIdentity(stashDrag bool) uiDragIdentity {
	g := ui.game
	id := uiDragIdentity{
		world: g.world, party: g.party, screen: ui.inputScreenIdentity(),
		modal: ui.topModalSnapshot(), menuOpen: g.menuOpen, tab: int(g.currentTab),
	}
	if g.party == nil {
		return id
	}
	var it items.Item
	if stashDrag {
		if !g.stashDrag.armed && !g.stashDrag.active && !g.stashDragPickedUp && !g.stashDragDrop {
			return id
		}
		addr, ok := decodeStashFrom(g.stashDragFrom)
		if !ok {
			return id
		}
		id.kind, id.index = int(addr.kind), addr.idx
		switch addr.kind {
		case stashKindBag:
			if addr.idx < 0 || addr.idx >= len(g.party.Inventory) {
				return id
			}
			it = g.party.Inventory[addr.idx]
		case stashKindShop:
			stock := g.merchantVisibleStock()
			if addr.idx < 0 || addr.idx >= len(stock) || stock[addr.idx] == nil {
				return id
			}
			it = stock[addr.idx].Item
		default:
			if g.stash == nil {
				return id
			}
			p := g.stashCellPtr(addr)
			if p == nil {
				return id
			}
			it = *p
		}
	} else {
		if g.dragSrc == dragNone {
			return id
		}
		id.kind = int(g.dragSrc)
		charIdx := g.selectedChar
		switch g.dragSrc {
		case dragFromInventory:
			id.index = g.dragInvIndex
			id.bagOwner = g.dragInvOwner
			if id.index < 0 || id.index >= len(g.inventoryDragBag().Items()) {
				return id
			}
			it = g.inventoryDragBag().Items()[id.index]
		case dragFromQuickSlot:
			charIdx = g.dragQuickChar
			id.index = g.dragQuickSlot
		case dragFromEquip:
			charIdx = g.dragEquipChar
			id.index = int(g.dragEquipSlot)
		default:
			it = g.dragItem
		}
		if charIdx < 0 || charIdx >= len(g.party.Members) {
			return id
		}
		id.actor = g.party.Members[charIdx]
		if id.actor == nil {
			return id
		}
		if g.dragSrc == dragFromQuickSlot {
			if id.index < 0 || id.index >= len(id.actor.QuickSlots) || id.actor.QuickSlots[id.index] == nil {
				return id
			}
			it = *id.actor.QuickSlots[id.index]
		}
		if g.dragSrc == dragFromEquip {
			var ok bool
			it, ok = id.actor.Equipment[g.dragEquipSlot]
			if !ok {
				return id
			}
		}
	}
	id.item = uiItemIdentity(it)
	id.active = true
	return id
}

func (ui *UISystem) validateDisplayedDrags() {
	d := &ui.displayedInput
	if d.quickDrag.active && d.quickDrag != ui.currentDragIdentity(false) {
		ui.game.clearDrag()
		d.quickDrag = uiDragIdentity{}
	}
	if d.stashDrag.active && d.stashDrag != ui.currentDragIdentity(true) {
		ui.game.clearStashDrag()
		d.stashDrag = uiDragIdentity{}
	}
}

func (ui *UISystem) captureDisplayedDrags() {
	d := &ui.displayedInput
	if !d.quickDrag.active {
		d.quickDrag = ui.currentDragIdentity(false)
	}
	if !d.stashDrag.active {
		d.stashDrag = ui.currentDragIdentity(true)
	}
}

// A presentation stall invalidates drop geometry, not a captured source. Keep
// held gestures until a complete frame can accept their release. Selection
// highlights may change between Updates without changing that source's owner.
func (ui *UISystem) suspendDisplayedDrags() {
	ui.validateDisplayedDrags()
	g, d := ui.game, &ui.displayedInput
	if !g.dragPickedUp && (!g.drag.armed || !d.quickDrag.active) {
		g.clearDrag()
	}
	if !g.stashDragPickedUp && (!g.stashDrag.armed || !d.stashDrag.active) {
		g.clearStashDrag()
	}
	// Never replay a drop against a layout that was not shown at release.
	g.dragDropAt = 0
	g.stashDragDrop = false
}
