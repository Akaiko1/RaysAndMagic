package game

import (
	"fmt"
	"sort"
	"strings"
	"testing"

	"ugataima/internal/character"
	"ugataima/internal/config"
	"ugataima/internal/items"
	"ugataima/internal/monster"
	"ugataima/internal/spells"
	"ugataima/internal/world"
)

// TestArenaUniqueWeaponData: every arena unique carries its signature rider,
// so a YAML edit can't silently strip an ability the shop advertises.
func TestArenaUniqueWeaponData(t *testing.T) {
	newTestCombatSystemWithConfig(t)
	checks := []struct {
		key     string
		tooltip string
		ok      func(*config.WeaponDefinitionConfig) bool
	}{
		{"gladius", "Bonus vs stunned targets:", func(w *config.WeaponDefinitionConfig) bool { return w.BonusVsStunned > 1 }},
		{"arena_labrys", "Sunder:", func(w *config.WeaponDefinitionConfig) bool { return w.ArmorShredPct > 0 && w.ArmorShredSeconds > 0 }},
		{"morningstar", "Stun Chance:", func(w *config.WeaponDefinitionConfig) bool { return w.StunChance > 0 && w.StunSeconds > 0 }},
		{"hasta", "Armor Class", func(w *config.WeaponDefinitionConfig) bool { return w.ArmorClassBonus > 0 }},
		{"trident", "Root Chance:", func(w *config.WeaponDefinitionConfig) bool { return w.RootChance > 0 && w.RootSeconds > 0 }},
		{"parry_dagger", "Riposte:", func(w *config.WeaponDefinitionConfig) bool { return w.ThornsPct > 0 }},
		{"lion_warhammer", "of the target's armor", func(w *config.WeaponDefinitionConfig) bool { return w.ArmorPiercePct > 0 }},
		{"arena_shortbow", "Skirmish:", func(w *config.WeaponDefinitionConfig) bool {
			return w.HasSignature(config.SignatureSkirmish) && w.CooldownMultiplier > 0 && w.CooldownMultiplier < 1.2
		}},
		{"arbalest", "Pierces through", func(w *config.WeaponDefinitionConfig) bool { return w.PierceCount > 0 }},
		{"lanista_scepter", "Personality", func(w *config.WeaponDefinitionConfig) bool { return w.EquipPersonalityMin > 0 }},
		{"bronze_cesti", "Strikes per attack: 2", func(w *config.WeaponDefinitionConfig) bool { return w.DoubleStrike }},
	}
	for _, c := range checks {
		def, ok := config.GetWeaponDefinition(c.key)
		if !ok || def == nil {
			t.Fatalf("weapon %q missing", c.key)
		}
		if def.Rarity != "unique" {
			t.Errorf("%s rarity = %q, want unique", c.key, def.Rarity)
		}
		if !c.ok(def) {
			t.Errorf("%s lost its signature rider", c.key)
		}
		// Signatures can live in DAMAGE, ATTACK or EFFECTS. Check the card
		// the player sees instead of requiring one particular section.
		card := GetItemTooltipRows(items.CreateWeaponFromYAML(c.key), nil, nil, true).String()
		if !strings.Contains(card, c.tooltip) {
			t.Errorf("%s lost its tooltip signature %q: %s", c.key, c.tooltip, card)
		}
	}
}

// The Skirmisher Recurve stores a charge per tile the party moves, any way,
// up to one; the charged shot always crits and spends the charge on release,
// hit or miss, and the next shot rolls as usual. A stunned hero does not
// charge, and a stored charge survives a save.
func TestSkirmishChargedShotAlwaysCrits(t *testing.T) {
	step := func(g *MMGame) { (&InputHandler{game: g}).movePlayer(g.config.GetTileSize(), 0) }
	for _, tc := range []struct {
		name    string
		tb      bool
		move    func(*MMGame)
		charged bool
	}{
		{"standing", false, func(*MMGame) {}, false},
		{"one step", false, step, true},
		{"three steps hold one", false, func(g *MMGame) { step(g); step(g); step(g) }, true},
		{"pushed a tile", false, func(g *MMGame) {
			ts := g.config.GetTileSize()
			g.camera.X += ts
			g.partyMoved(g.camera.X-ts, g.camera.Y)
		}, true},
		{"turn-based step", true, step, true},
		{"stunned while moving", false, func(g *MMGame) {
			hero := g.party.Members[0]
			hero.ApplyCharStun(60, 1)
			step(g)
			hero.Stun.Frames, hero.Stun.Turns = 0, 0
			hero.RemoveCondition(character.ConditionStunned)
		}, false},
	} {
		for _, saved := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/saved=%v", tc.name, saved), func(t *testing.T) {
				g, ch := rareClassGame(t, character.ClassArcher, tc.tb)
				g.selectedChar = 0
				isolateTrueDamageMember(ch, 0)
				ch.Equipment[items.SlotMainHand] = items.CreateWeaponFromYAML("arena_shortbow")
				def, _ := config.GetWeaponDefinition("arena_shortbow")
				authored := def.CritChance
				def.CritChance = 0
				t.Cleanup(func() { def.CritChance = authored })
				if chance := g.combat.CalculateWeaponCritChance(ch.Equipment[items.SlotMainHand], ch); chance != 0 {
					t.Fatalf("fixture: an uncharged shot keeps %d%% crit", chance)
				}
				tc.move(g)
				if saved {
					ch = restoreCharacterSave(buildCharacterSave(ch))
					g.party.Members[0] = ch
				}
				want := 0
				if tc.charged {
					want = 1
				}
				if got := ch.Equipment[items.SlotMainHand].Signature.Charges; got != want {
					t.Fatalf("stored %d charges, want %d", got, want)
				}
				// The bow's card counts what the bow holds.
				card := GetItemTooltipRows(ch.Equipment[items.SlotMainHand], ch, g.combat, true).String()
				if line := fmt.Sprintf("Skirmish charges ready: %d / 1", want); !strings.Contains(card, line) {
					t.Fatalf("card lacks %q:\n%s", line, card)
				}
				for shot := 0; shot < 2; shot++ {
					g.arrows = nil
					g.combat.createArrowAttack(100, items.SlotMainHand, "")
					if len(g.arrows) != 1 {
						t.Fatalf("shot %d fired %d arrows", shot, len(g.arrows))
					}
					if wantCrit := tc.charged && shot == 0; g.arrows[0].Crit != wantCrit {
						t.Fatalf("shot %d crit = %v, want %v", shot, g.arrows[0].Crit, wantCrit)
					}
					if left := ch.Equipment[items.SlotMainHand].Signature.Charges; left != 0 {
						t.Fatalf("shot %d left %d charges; the charge goes on release", shot, left)
					}
				}
			})
		}
	}
}

// TestArmorShredAndPierce: the Pit Labrys shred and the warhammer's flat
// pierce both reduce the armor value combat mitigates against.
func TestArmorShredAndPierce(t *testing.T) {
	newTestCombatSystemWithConfig(t)
	m := &monster.Monster3D{ArmorClass: 40}
	m.ApplyArmorShred(20, 100, 1)
	if got := m.EffectiveArmorClass(); got != 32 {
		t.Fatalf("shredded AC = %d, want 32", got)
	}
	hammer, _ := config.GetWeaponDefinition("lion_warhammer")
	if got := armorAfterPierce(m.EffectiveArmorClass(), hammer.ArmorPiercePct); got != 32*(100-hammer.ArmorPiercePct)/100 {
		t.Fatalf("pierced AC = %d, want %d", got, 32*(100-hammer.ArmorPiercePct)/100)
	}
	// Pure RT expiry clears the inactive TB clock too.
	for i := 0; i < 100; i++ {
		m.TickDebuffs(false)
	}
	if got := m.EffectiveArmorClass(); got != 40 {
		t.Fatalf("pure-RT expired shred AC = %d, want 40", got)
	}
	if m.ArmorShred.Turns != 0 || m.ArmorShred.Rate != 0 {
		t.Fatalf("pure-RT expiry left TB clock/rate = %d/%d", m.ArmorShred.Turns, m.ArmorShred.Rate)
	}

	// Pure TB and a mixed RT->TB lifetime expire symmetrically.
	m.ApplyArmorShred(20, 120, 4)
	for range 4 {
		m.TickDebuffs(true)
	}
	if got := m.EffectiveArmorClass(); got != 40 {
		t.Fatalf("pure-TB expired shred AC = %d, want 40", got)
	}

	m.ApplyArmorShred(20, 120, 4)
	for range 30 {
		m.TickDebuffs(false)
	}
	if m.ArmorShred.Frames != 90 || m.ArmorShred.Turns != 3 {
		t.Fatalf("mixed shred after RT = %d frames/%d turns, want 90/3",
			m.ArmorShred.Frames, m.ArmorShred.Turns)
	}
	for range 3 {
		m.TickDebuffs(true)
	}
	if got := m.EffectiveArmorClass(); got != 40 {
		t.Fatalf("mixed-mode expired shred AC = %d, want 40", got)
	}
}

// TestStunnedBonusMultiplier: the Gladius hits stunned targets harder.
func TestStunnedBonusMultiplier(t *testing.T) {
	cs := newTestCombatSystemWithConfig(t)
	gladius, _ := config.GetWeaponDefinition("gladius")
	m := &monster.Monster3D{}
	if got := cs.weaponVictimMultiplier(gladius, m, false); got != 1.0 {
		t.Fatalf("unstunned mult = %v, want 1.0", got)
	}
	m.Stun.Frames = 10
	if got := cs.weaponVictimMultiplier(gladius, m, false); got != gladius.BonusVsStunned {
		t.Fatalf("stunned mult = %v, want %v", got, gladius.BonusVsStunned)
	}
}

// TestScepterPersonalityGate: the Lanista's Scepter equips on Personality
// alone - no staff skill needed - and refuses below the threshold.
func TestScepterPersonalityGate(t *testing.T) {
	cs := newTestCombatSystemWithConfig(t)
	fillTestParty(t, cs.game)
	knight := cs.game.party.Members[0]
	delete(knight.Skills, character.SkillStaff)
	def, _ := config.GetWeaponDefinition("lanista_scepter")
	knight.Personality = def.EquipPersonalityMin
	if !knight.CanEquipWeapon(testWeapon("Lanista's Scepter")) {
		t.Fatal("Personality at threshold must equip the scepter")
	}
	knight.Personality = def.EquipPersonalityMin - 1
	if knight.CanEquipWeapon(testWeapon("Lanista's Scepter")) {
		t.Fatal("below threshold must refuse without the staff skill")
	}
}

// TestArmorSetBonuses: pieces_required equipped pieces complete a set, one
// fewer grants nothing - padded's stun_duration_pct reaches the wearer, and
// ringmail's bonus_endurance feeds effective stats.
func TestArmorSetBonuses(t *testing.T) {
	cs := newTestCombatSystemWithConfig(t)
	fillTestParty(t, cs.game)
	ch := cs.game.party.Members[0]
	ch.Skills[character.SkillLeather] = &character.Skill{}
	ch.Skills[character.SkillChain] = &character.Skill{}

	equip := func(keys []string) {
		ch.Equipment = map[items.EquipSlot]items.Item{}
		for _, k := range keys {
			it, err := items.TryCreateItemFromYAML(k)
			if err != nil {
				t.Fatalf("create %s: %v", k, err)
			}
			ch.Equipment[it.PreferredSlot(items.SlotArmor)] = it
		}
	}
	// One piece per slot, so a full kit occupies pieces_required slots.
	kit := func(setKey string) (*config.ItemSetConfig, []string) {
		set := config.GetItemSet(setKey)
		if set == nil {
			t.Fatalf("set %q missing", setKey)
		}
		bySlot := map[string]string{}
		for key, def := range config.GlobalItems.Items {
			if def.Set == setKey && (bySlot[def.EquipSlot] == "" || key < bySlot[def.EquipSlot]) {
				bySlot[def.EquipSlot] = key
			}
		}
		pieces := make([]string, 0, len(bySlot))
		for _, key := range bySlot {
			pieces = append(pieces, key)
		}
		sort.Strings(pieces)
		if len(pieces) < set.RequiredPieceCount() {
			t.Fatalf("set %q has %d slotted pieces, needs %d", setKey, len(pieces), set.RequiredPieceCount())
		}
		return set, pieces[:set.RequiredPieceCount()]
	}

	padded, pieces := kit("padded")
	if padded.StunDurationPct == 0 {
		t.Fatal("padded set no longer authors stun_duration_pct")
	}
	equip(pieces[:len(pieces)-1])
	if got := ch.SetStunDurationPct(); got != 0 {
		t.Fatalf("%d of %d pieces should grant no set bonus, got %d", len(pieces)-1, len(pieces), got)
	}
	equip(pieces)
	if got := ch.SetStunDurationPct(); got != padded.StunDurationPct {
		t.Fatalf("padded set bonus = %d, want %d", got, padded.StunDurationPct)
	}

	ringmail, pieces := kit("ringmail")
	if ringmail.StatBonus.Endurance == 0 {
		t.Fatal("ringmail set no longer authors bonus_endurance")
	}
	equip(pieces[:len(pieces)-1])
	base := ch.GetEffectiveEndurance()
	completing, _ := config.GetItemDefinition(pieces[len(pieces)-1])
	equip(pieces)
	if got, want := ch.GetEffectiveEndurance(), base+completing.StatBonus.Endurance+ringmail.StatBonus.Endurance; got != want {
		t.Fatalf("ringmail set endurance = %d, want %d", got, want)
	}
}

// TestHastaAndParmaArmor: weapon AC bonus reaches the bearer; the Parma's
// shield wall reaches every OTHER member, never the bearer.
func TestHastaAndParmaArmor(t *testing.T) {
	cs := newTestCombatSystemWithConfig(t)
	fillTestParty(t, cs.game)
	bearer := cs.game.party.Members[0]
	other := cs.game.party.Members[1]

	baseBearer := cs.CalculateTotalArmorClass(bearer)
	baseOther := cs.CalculateTotalArmorClass(other)

	hasta, err := items.TryCreateWeaponFromYAML("hasta")
	if err != nil {
		t.Fatalf("hasta: %v", err)
	}
	bearer.Equipment[items.SlotMainHand] = hasta
	def, _ := config.GetWeaponDefinition("hasta")
	if got := cs.CalculateTotalArmorClass(bearer); got != baseBearer+def.ArmorClassBonus {
		t.Fatalf("hasta AC = %d, want %d", got, baseBearer+def.ArmorClassBonus)
	}
	delete(bearer.Equipment, items.SlotMainHand)

	parma, err := items.TryCreateItemFromYAML("parma_shield")
	if err != nil {
		t.Fatalf("parma: %v", err)
	}
	bearer.Equipment[items.SlotOffHand] = parma
	parmaDef, _, okDef := config.GetItemDefinitionByName("Parma")
	if !okDef || parmaDef.PartyArmorBonus <= 0 {
		t.Fatal("Parma must author a positive party_armor_bonus")
	}
	gotOther := cs.CalculateTotalArmorClass(other)
	if gotOther != baseOther+parmaDef.PartyArmorBonus {
		t.Fatalf("parma aura on ally = %d, want %d", gotOther, baseOther+parmaDef.PartyArmorBonus)
	}
	// The bearer gets the shield's own AC but NOT the aura.
	wantBearer := baseBearer + cs.CalculateArmorClassContribution(parma, bearer)
	if got := cs.CalculateTotalArmorClass(bearer); got != wantBearer {
		t.Fatalf("parma bearer AC = %d, want %d (no self-aura)", got, wantBearer)
	}
	// A character OUTSIDE the party (champion templates run through the same
	// AC math) must never borrow the party's shield wall.
	outsider := character.CreateCharacter("Outsider", bearer.Class, cs.game.config)
	outsiderBase := cs.CalculateTotalArmorClass(outsider)
	if aura := cs.game.partyArmorAuraBonusFor(outsider); aura != 0 {
		t.Fatalf("non-party character got aura %d, want 0", aura)
	}
	if got := cs.CalculateTotalArmorClass(outsider); got != outsiderBase {
		t.Fatalf("non-party AC drifted: %d -> %d", outsiderBase, got)
	}
}

// TestManaPotion: restores SP scaled by Personality; refuses at full SP.
func TestManaPotion(t *testing.T) {
	cs := newTestCombatSystemWithConfig(t)
	fillTestParty(t, cs.game)
	g := cs.game
	ch := g.party.Members[0]
	ch.MaxSpellPoints, ch.SpellPoints = 100, 10

	pot, err := items.TryCreateItemFromYAML("mana_potion")
	if err != nil {
		t.Fatalf("mana potion: %v", err)
	}
	g.party.Inventory = []items.Item{pot}
	if !g.UseConsumableFromInventory(0, 0) {
		t.Fatal("mana potion not consumed")
	}
	def, _ := config.GetItemDefinition("mana_potion")
	if def == nil || def.ManaBase <= 0 || def.ManaPersonalityDivisor <= 0 {
		t.Fatalf("mana_potion lost its mana_base/mana_personality_divisor pair: %+v", def)
	}
	want := min(ch.MaxSpellPoints, 10+def.ManaBase+ch.GetEffectivePersonality()/def.ManaPersonalityDivisor)
	if ch.SpellPoints != want {
		t.Fatalf("SP after potion = %d, want %d", ch.SpellPoints, want)
	}
	// Full SP refuses (potion kept).
	ch.SpellPoints = ch.MaxSpellPoints
	g.party.Inventory = []items.Item{pot}
	if g.UseConsumableFromInventory(0, 0) {
		t.Fatal("full-SP drink must refuse")
	}
	if len(g.party.Inventory) != 1 {
		t.Fatal("refused potion must stay in the bag")
	}
}

// TestFlyTileRules: with Fly active the party passes through interior solids
// but NEVER the border ring.
func TestFlyTileRules(t *testing.T) {
	cfg := loadTestConfig(t)
	w := newTestWorldSized(cfg, 6, 6)
	w.Tiles[3][3] = world.TileWall
	if !w.IsTileBlocking(3, 3) {
		t.Fatal("wall must block without Fly")
	}
	w.SetTerrainPassageActive(true)
	if w.IsTileBlocking(3, 3) {
		t.Fatal("Fly must pass through interior walls")
	}
	for _, edge := range [][2]int{{0, 3}, {5, 3}, {3, 0}, {3, 5}} {
		if !w.IsTileBlocking(edge[0], edge[1]) {
			t.Fatalf("Fly must NOT pass the border tile %v", edge)
		}
	}
	// Projectiles keep REAL terrain collision while the party flies - a bolt
	// must never sail through a wall just because Fly is up.
	w.SetTerrainPassageActive(true)
	ts := float64(cfg.GetTileSize())
	if w.CanProjectileMoveTo(3.5*ts, 3.5*ts) {
		t.Fatal("projectiles must not pass through walls under Fly")
	}
	w.SetTerrainPassageActive(false)
	if !w.IsTileBlocking(3, 3) {
		t.Fatal("expired Fly must restore collision")
	}
}

// TestFlyDropsIndoors: an active Fly ends the moment the party stands on a
// map without an open sky (dungeon entry / indoor load) - a lingering Fly
// indoors lets the party phase into walls and get sealed in on expiry.
func TestFlyDropsIndoors(t *testing.T) {
	game, _, _ := tbBehaviorGame(t, 5, 5)
	t.Chdir("../..") // the sky-variant check stats assets/ from the repo root
	prev := world.GlobalWorldManager
	t.Cleanup(func() { world.GlobalWorldManager = prev })

	// Outdoor map (arena sky ships day/night variants): Fly holds.
	world.GlobalWorldManager = &world.WorldManager{
		MapConfigs:    map[string]*config.MapConfig{"arena": {SkyTexture: "arena_panorama"}},
		CurrentMapKey: "arena",
	}
	game.flyActive, game.flyClock = true, framesClock(999)
	game.dropFlyWithoutOpenSky()
	if !game.flyActive {
		t.Fatal("Fly must survive on an open-sky map")
	}

	// Indoor map (church panorama has no phase variants): Fly fades.
	world.GlobalWorldManager = &world.WorldManager{
		MapConfigs:    map[string]*config.MapConfig{"church": {SkyTexture: "church_panorama"}},
		CurrentMapKey: "church",
	}
	game.dropFlyWithoutOpenSky()
	if game.flyActive || game.flyClock.Frames != 0 {
		t.Fatalf("Fly must fade indoors (active=%v duration=%d)", game.flyActive, game.flyClock.Frames)
	}
}

// TestStoneBlossomMortar: the bloom detonates exactly at its scheduled point,
// damaging and stunning monsters there and sparing everything near the caster.
func TestStoneBlossomMortar(t *testing.T) {
	game, _, ts := tbBehaviorGame(t, 12, 12)
	equipSpellAndPrepareCaster(t, game.combat, "stone_blossom", 200, 30)
	placePlayerAtTile(game, 2, 2, ts)
	game.camera.Angle = 0 // facing +X

	far := monster.NewMonster3DFromConfig(game.camera.X+7*ts, game.camera.Y, "goblin", game.config)
	far.MaxHitPoints, far.HitPoints = 500, 500
	near := monster.NewMonster3DFromConfig(game.camera.X+ts, game.camera.Y+ts, "goblin", game.config)
	near.MaxHitPoints, near.HitPoints = 500, 500
	game.world.Monsters = []*monster.Monster3D{far, near}

	if !game.combat.CastEquippedSpell() {
		t.Fatal("mortar cast failed")
	}
	if len(game.pendingMortars) != 1 {
		t.Fatalf("pendingMortars = %d, want 1", len(game.pendingMortars))
	}
	flight := game.pendingMortars[0].FramesLeft
	for i := 0; i < flight+2 && len(game.pendingMortars) > 0; i++ {
		game.tickPendingMortars()
	}
	if len(game.pendingMortars) != 0 {
		t.Fatal("mortar never detonated")
	}
	if far.HitPoints >= 500 {
		t.Fatal("bloom did not damage the landing-zone monster")
	}
	if !far.Stun.Active() {
		t.Fatal("bloom did not stun the landing-zone monster")
	}
	if near.HitPoints < 500 {
		t.Fatal("bloom must not hit monsters near the caster (7-tile dead zone)")
	}

	// A bloom in flight belongs to ITS map: transitions (map switch/load/new
	// game all run clearTransientCombatState) must drop it.
	if !game.combat.CastEquippedSpell() {
		t.Fatal("second mortar cast failed")
	}
	if len(game.pendingMortars) == 0 {
		t.Fatal("second mortar not scheduled")
	}
	game.clearTransientCombatState()
	if len(game.pendingMortars) != 0 {
		t.Fatal("map transition must clear in-flight mortars")
	}
}

// TestFireShieldBuff: the authored school resist for the party, that school only.
func TestFireShieldBuff(t *testing.T) {
	game, _, _ := tbBehaviorGame(t, 5, 5)
	def, ok := config.GetSpellDefinition("fire_shield")
	if !ok || def.ResistBuffSchoolPct <= 0 || def.ResistBuffSchool != "fire" {
		t.Fatalf("fire_shield lost its fire resist_buff_school_pct: %+v", def)
	}
	equipSpellAndPrepareCaster(t, game.combat, "fire_shield", 200, 30)
	if !game.combat.CastEquippedSpell() {
		t.Fatal("fire shield cast failed")
	}
	if got := game.combatBuffSchoolResistPct("fire"); got != def.ResistBuffSchoolPct {
		t.Fatalf("fire resist buff = %d, want %d", got, def.ResistBuffSchoolPct)
	}
	if got := game.combatBuffSchoolResistPct("water"); got != 0 {
		t.Fatalf("water resist buff = %d, want 0 (fire only)", got)
	}
	saved := buildCombatBuffSaves(game.combatBuffs)
	saved[0].ResistSchoolPct = 50 // original Fire Shield in an older save
	game.combatBuffs = restoreCombatBuffs(saved)
	if b, ok := game.combatBuffByID("fire_shield"); !ok || b.ResistSchoolPct != def.ResistBuffSchoolPct || b.Clock.Frames != saved[0].Frames {
		t.Fatalf("restored Fire Shield = %+v, want current strength with saved time", b)
	}
}

func finishDayNightSkip(t *testing.T, game *MMGame) {
	t.Helper()
	maxFrames := 4 * game.dayNightCycleFrames()
	for frames := 0; game.dayNightSkipActive && frames < maxFrames; frames++ {
		game.updateDayNight()
	}
	if game.dayNightSkipActive {
		t.Fatal("day/night skip did not finish")
	}
}

// TestArenaDayFlips: the arena clock advances at BOTH dusk and dawn, while
// paid waits retain intermediate phases so long skips visibly fade through them.
func TestArenaDayFlips(t *testing.T) {
	game, _, _ := tbBehaviorGame(t, 5, 5)
	day0 := game.dayNightDay
	game.advanceDayNightToPhase(true) // doze until nightfall
	finishDayNightSkip(t, game)
	if !game.dayNightIsNight {
		t.Fatal("expected night after dozing to nightfall")
	}
	if game.dayNightDay != day0+1 {
		t.Fatalf("arena day = %d, want %d (dusk counts)", game.dayNightDay, day0+1)
	}
	game.advanceDayNightToPhase(false) // doze until dawn
	finishDayNightSkip(t, game)
	if game.dayNightIsNight {
		t.Fatal("expected day after dozing to dawn")
	}
	if game.dayNightDay != day0+2 {
		t.Fatalf("arena day = %d, want %d (dawn counts too)", game.dayNightDay, day0+2)
	}
}

func TestArenaDaytimeWaitToNextDawnPlaysThroughNight(t *testing.T) {
	game, _, _ := tbBehaviorGame(t, 5, 5)
	day0 := game.dayNightDay

	game.advanceDayNightToPhase(false) // already day: must pass through the next night first
	if !game.dayNightSkipActive || !game.dayNightIsNight {
		t.Fatal("daytime wait to dawn must start with a visible night transition")
	}
	finishDayNightSkip(t, game)
	if game.dayNightIsNight {
		t.Fatal("daytime wait to dawn must finish in daylight")
	}
	if game.dayNightDay != day0+2 {
		t.Fatalf("arena day = %d, want %d after the intervening night and dawn", game.dayNightDay, day0+2)
	}
}

// TestDayNightDozeNeverRewinds: dozing to a phase the party is ALREADY in must
// fast-forward a full cycle, never wind the clock backward (the paid-rest bug).
func TestDayNightDozeNeverRewinds(t *testing.T) {
	game, _, _ := tbBehaviorGame(t, 5, 5)
	cycle := game.dayNightCycleFrames()
	if cycle <= 0 {
		t.Skip("map has no day/night cycle")
	}
	// Deep into night (frac ~0.6), then doze "until nightfall" - same phase.
	game.dayNightFrames = 3 * cycle / 5
	game.dayNightIsNight = true
	before := game.dayNightFrames
	day0 := game.dayNightDay
	game.advanceDayNightToPhase(true)
	if game.dayNightIsNight {
		t.Fatal("day skip should visibly pass through dawn before the next nightfall")
	}
	finishDayNightSkip(t, game)
	if !game.dayNightIsNight {
		t.Fatal("still night after dozing to the next nightfall")
	}
	// Forward-only: reaching the next nightfall from mid-night wraps through
	// dawn (day) back to dusk (night) - two flips, and the frame lands at the
	// nightfall mark, which is EARLIER in the cycle than `before` (wrapped).
	if game.dayNightDay != day0+2 {
		t.Fatalf("arena day = %d, want %d (dawn+dusk crossed)", game.dayNightDay, day0+2)
	}
	if game.dayNightFrames != cycle/4+1 {
		t.Fatalf("frames = %d, want nightfall %d", game.dayNightFrames, cycle/4+1)
	}
	// The move wrapped forward past the cycle end, not backward within it.
	if game.dayNightFrames >= before {
		t.Fatalf("frames %d did not wrap (was %d) - clock moved backward", game.dayNightFrames, before)
	}
}

// TestDualSchoolTownPortal: learnable through EITHER school; files into the
// school the learner has open and never silently opens the other.
func TestDualSchoolTownPortal(t *testing.T) {
	cs := newTestCombatSystemWithConfig(t)
	fillTestParty(t, cs.game)
	ch := cs.game.party.Members[0]
	ch.MagicSchools = map[character.MagicSchoolID]*character.MagicSkill{
		character.MagicSchoolAir: {},
	}
	id := spells.SpellID("town_portal")
	if !ch.HasSchoolOpenFor(id) {
		t.Fatal("air-open character must qualify for the dual-school spell")
	}
	if !ch.LearnSpell(id) {
		t.Fatal("learn failed")
	}
	if ch.MagicSchools[character.MagicSchoolEarth] != nil {
		t.Fatal("learning through Air must not open Earth")
	}
	if !ch.KnowsSpell(id) {
		t.Fatal("spell not filed under the open school")
	}
	if ch.LearnSpell(id) {
		t.Fatal("re-learn must report already known")
	}
}
