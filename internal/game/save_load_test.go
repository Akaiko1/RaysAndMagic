package game

import (
	"encoding/json"
	"fmt"
	"maps"
	"reflect"
	"regexp"
	"strings"
	"testing"
	"time"

	"ugataima/internal/character"
	"ugataima/internal/config"
	damagecalc "ugataima/internal/damage"
	"ugataima/internal/items"
	"ugataima/internal/monster"
	"ugataima/internal/quests"
	"ugataima/internal/spells"
	"ugataima/internal/stash"
	"ugataima/internal/status"
	"ugataima/internal/storage"
	"ugataima/internal/world"
)

// A saved weapon adopts its current weapons.yaml definition wholesale and
// keeps only its instance id.
func TestNormalizeWeaponFromConfigRefreshesSavedRarity(t *testing.T) {
	loadTestConfig(t)
	if len(config.GlobalWeapons.Weapons) == 0 {
		t.Fatal("no weapons loaded")
	}
	for key := range config.GlobalWeapons.Weapons {
		want, err := items.TryCreateWeaponFromYAML(key)
		if err != nil {
			t.Fatalf("%s: %v", key, err)
		}
		item := items.Item{
			Name:        want.Name,
			Type:        items.ItemWeapon,
			Description: "old saved description",
			Rarity:      "stale_rarity",
			Attributes:  map[string]int{"stale_attribute": 999},
			InstanceID:  42,
		}

		normalizeItemFromConfig(&item)

		if item.Rarity != want.Rarity {
			t.Errorf("%s: saved rarity = %q, want YAML %q", key, item.Rarity, want.Rarity)
		}
		if item.InstanceID != 42 {
			t.Errorf("%s: normalizing a weapon must preserve instance id, got %d", key, item.InstanceID)
		}
		if item.Description != want.Description {
			t.Errorf("%s: description = %q, want YAML %q", key, item.Description, want.Description)
		}
		if !reflect.DeepEqual(item.Attributes, want.Attributes) {
			t.Errorf("%s: attributes = %+v, want YAML %+v", key, item.Attributes, want.Attributes)
		}
	}
}

func TestNormalizeItemFromConfigMigratesDragonHoardSetMembership(t *testing.T) {
	loadTestConfig(t)

	for _, saved := range []*items.Item{
		{Name: "Gold Sword", Type: items.ItemWeapon, Set: ""},
		{Name: "Golden Armor", Type: items.ItemArmor, Set: ""},
	} {
		normalizeItemFromConfig(saved)
		if saved.Set != "dragon_hoard" {
			t.Errorf("%s set after config migration = %q, want dragon_hoard", saved.Name, saved.Set)
		}
	}
}

func TestSaveLoad_PersistsTurnBasedAndBuffs(t *testing.T) {
	cfg := loadTestConfig(t)

	wmSave := world.NewWorldManager(cfg)
	worldSave := newTestWorld(cfg)
	wmSave.LoadedMaps = map[string]*world.World3D{
		"forest": worldSave,
		"desert": newTestWorld(cfg),
	}
	wmSave.CurrentMapKey = "forest"

	game := newTestGame(cfg, worldSave)
	game.turnBasedMode = true
	game.currentTurn = 1
	game.partyActionsUsed = 2
	game.turnBasedMoveCooldown = 7
	game.turnBasedRotCooldown = 9
	game.monsterTurnResolved = true
	game.turnBasedExtraMonsterAction = true
	schedulerMob := monster.NewMonster3DFromConfig(96, 96, "goblin", cfg)
	schedulerMob.ID = "saved_scheduler_mob"
	worldSave.Monsters = []*monster.Monster3D{schedulerMob}
	game.turnBasedMonsterPassesLeft = 1
	game.turnBasedMonsterPassDelay = 3
	game.turnBasedMonsterStatusTick = true
	game.turnBasedMonsterLost = map[*monster.Monster3D]lostTurn{schedulerMob: turnLostToStun}

	game.torchLightActive = true
	game.torchLightClock = framesClock(120)
	game.torchLightRadius = 4.0
	game.wizardEyeActive = true
	game.wizardEyeClock = framesClock(45)
	game.walkOnWaterActive = true
	game.walkOnWaterClock = framesClock(33)
	game.addStatBuff(TimedStatBuff{
		SpellID: "bless", Clock: framesClock(60),
		Bonuses: character.UniformStatBonuses(2),
	})
	// Providence originally granted Bless, then the player recast it. The marker
	// stays until the phase boundary, while ownership is now ordinary.
	game.celestialBuffSpellID = "bless"
	game.persistentDamageZones = []PersistentDamageZone{{
		SpellID: "hot_steam", FieldID: 77, MapKey: "forest", FramesLeft: 42,
		IntervalFrames: 360, TickDamage: 3,
	}}
	game.waterBreathingActive = true
	game.waterBreathingClock = framesClock(25)
	game.underwaterReturnX = 96
	game.underwaterReturnY = 128
	game.underwaterReturnMap = "forest"
	save := game.buildSave(wmSave)

	wmLoad := world.NewWorldManager(cfg)
	worldLoad := newTestWorld(cfg)
	wmLoad.LoadedMaps = map[string]*world.World3D{
		"forest": worldLoad,
		"desert": newTestWorld(cfg),
	}
	wmLoad.CurrentMapKey = "forest"

	oldWorldManager := world.GlobalWorldManager
	world.GlobalWorldManager = wmLoad
	defer func() { world.GlobalWorldManager = oldWorldManager }()

	loaded := newTestGame(cfg, worldLoad)
	if err := loaded.applySave(wmLoad, &save); err != nil {
		t.Fatalf("apply save: %v", err)
	}

	if loaded.currentTurn != game.currentTurn {
		t.Fatalf("currentTurn: got %d want %d", loaded.currentTurn, game.currentTurn)
	}
	if loaded.partyActionsUsed != game.partyActionsUsed {
		t.Fatalf("partyActionsUsed: got %d want %d", loaded.partyActionsUsed, game.partyActionsUsed)
	}
	if loaded.turnBasedMoveCooldown != game.turnBasedMoveCooldown {
		t.Fatalf("turnBasedMoveCooldown: got %d want %d", loaded.turnBasedMoveCooldown, game.turnBasedMoveCooldown)
	}
	if loaded.turnBasedRotCooldown != game.turnBasedRotCooldown {
		t.Fatalf("turnBasedRotCooldown: got %d want %d", loaded.turnBasedRotCooldown, game.turnBasedRotCooldown)
	}
	if loaded.monsterTurnResolved != game.monsterTurnResolved {
		t.Fatalf("monsterTurnResolved: got %v want %v", loaded.monsterTurnResolved, game.monsterTurnResolved)
	}
	if loaded.turnBasedExtraMonsterAction != game.turnBasedExtraMonsterAction {
		t.Fatalf("turnBasedExtraMonsterAction: got %v want %v", loaded.turnBasedExtraMonsterAction, game.turnBasedExtraMonsterAction)
	}
	if loaded.turnBasedMonsterPassesLeft != game.turnBasedMonsterPassesLeft ||
		loaded.turnBasedMonsterPassDelay != game.turnBasedMonsterPassDelay ||
		loaded.turnBasedMonsterStatusTick != game.turnBasedMonsterStatusTick {
		t.Fatalf("mid-pass scheduler: got passes=%d delay=%d tick=%v, want %d/%d/%v",
			loaded.turnBasedMonsterPassesLeft, loaded.turnBasedMonsterPassDelay, loaded.turnBasedMonsterStatusTick,
			game.turnBasedMonsterPassesLeft, game.turnBasedMonsterPassDelay, game.turnBasedMonsterStatusTick)
	}
	if len(worldLoad.Monsters) != 1 || loaded.turnBasedMonsterLost[worldLoad.Monsters[0]] != turnLostToStun {
		t.Fatalf("stunned monster was not restored into the mid-pass scheduler: monsters=%d stunned=%v", len(worldLoad.Monsters), loaded.turnBasedMonsterLost)
	}

	if loaded.torchLightActive != game.torchLightActive || loaded.torchLightClock.Frames != game.torchLightClock.Frames {
		t.Fatalf("torchLight: got %v/%d want %v/%d", loaded.torchLightActive, loaded.torchLightClock.Frames, game.torchLightActive, game.torchLightClock.Frames)
	}
	// The radius deliberately does NOT round-trip: on load an active torch
	// adopts the CURRENT spells.yaml light_radius_tiles, so old saves pick
	// up retunes.
	torchDef, err := spells.GetSpellDefinitionByID("torch_light")
	if err != nil {
		t.Fatalf("torch_light def: %v", err)
	}
	if loaded.torchLightRadius != torchDef.LightRadiusTiles {
		t.Fatalf("torchLightRadius: got %v want spells.yaml value %v", loaded.torchLightRadius, torchDef.LightRadiusTiles)
	}
	if loaded.wizardEyeActive != game.wizardEyeActive || loaded.wizardEyeClock.Frames != game.wizardEyeClock.Frames {
		t.Fatalf("wizardEye: got %v/%d want %v/%d", loaded.wizardEyeActive, loaded.wizardEyeClock.Frames, game.wizardEyeActive, game.wizardEyeClock.Frames)
	}
	if loaded.walkOnWaterActive != game.walkOnWaterActive || loaded.walkOnWaterClock.Frames != game.walkOnWaterClock.Frames {
		t.Fatalf("walkOnWater: got %v/%d want %v/%d", loaded.walkOnWaterActive, loaded.walkOnWaterClock.Frames, game.walkOnWaterActive, game.walkOnWaterClock.Frames)
	}
	loadedBless, ok := loaded.statBuffByID("bless")
	wantBless, _ := game.statBuffByID("bless")
	if !ok || loadedBless != wantBless {
		t.Fatalf("bless buff: got %+v (ok=%v) want %+v", loadedBless, ok, wantBless)
	}
	if loadedBless.SourceID != "" || loaded.celestialBuffSpellID != "bless" {
		t.Fatalf("player recast ownership changed on load: buff=%+v marker=%q", loadedBless, loaded.celestialBuffSpellID)
	}
	if loaded.waterBreathingActive != game.waterBreathingActive || loaded.waterBreathingClock.Frames != game.waterBreathingClock.Frames {
		t.Fatalf("waterBreathing: got %v/%d want %v/%d", loaded.waterBreathingActive, loaded.waterBreathingClock.Frames, game.waterBreathingActive, game.waterBreathingClock.Frames)
	}
	if loaded.underwaterReturnX != game.underwaterReturnX || loaded.underwaterReturnY != game.underwaterReturnY || loaded.underwaterReturnMap != game.underwaterReturnMap {
		t.Fatalf("underwaterReturn: got %.0f/%.0f/%s want %.0f/%.0f/%s", loaded.underwaterReturnX, loaded.underwaterReturnY, loaded.underwaterReturnMap, game.underwaterReturnX, game.underwaterReturnY, game.underwaterReturnMap)
	}
	if loaded.statBonuses != game.statBonuses {
		t.Fatalf("statBonuses: got %+v want %+v", loaded.statBonuses, game.statBonuses)
	}

	if loaded.buffStatuses == nil {
		t.Fatalf("buffStatuses not initialized")
	}
	if status, ok := loaded.buffStatuses["torch_light"]; !ok || status.Duration != loaded.torchLightClock.Frames {
		t.Fatalf("utility torch_light missing or duration mismatch")
	}
	if status, ok := loaded.buffStatuses["bless"]; !ok || status.Duration != wantBless.Clock.Frames {
		t.Fatalf("utility bless icon missing right after load (ok=%v)", ok)
	}
	if status, ok := loaded.buffStatuses["hot_steam"]; !ok || status.Duration != 42 {
		t.Fatalf("utility hot_steam icon missing right after TB load (ok=%v)", ok)
	}
	if len(loaded.persistentDamageZones) != 1 || loaded.persistentDamageZones[0].FieldID != 77 || loaded.nextPersistentDamageZoneFieldID != 77 {
		t.Fatalf("steam-zone field identity was not restored: zones=%+v next=%d", loaded.persistentDamageZones, loaded.nextPersistentDamageZoneFieldID)
	}

}

// A save read at another tick rate keeps every timer's seconds: decoding
// rescales its clocks (plain, pointer, in maps, on items) and tagged frame
// counts, and keeps turns. A save without a recorded rate was written at the
// shipped one.
func TestSaveLoad_TickRateChangeKeepsSeconds(t *testing.T) {
	cfg := loadTestConfig(t) // also the loaded config: decoding reads its rate
	wm := world.NewWorldManager(cfg)
	w := newTestWorld(cfg)
	wm.LoadedMaps = map[string]*world.World3D{"forest": w}
	wm.CurrentMapKey = "forest"
	game := newTestGame(cfg, w)
	member := game.party.Members[0]
	member.RTCooldown = 120
	device := items.CreateItemFromYAML("translocator")
	device.DeviceCooldown = items.RoundClock{Frames: 400, Turns: 2, Rate: 360}
	member.Inventory = []items.Item{device}
	mob := monster.NewMonster3DFromConfig(64, 64, "bandit", cfg)
	mob.ID = "rate-mob"
	mob.AttackCDFrames = 240
	mob.PounceCD = status.DualClock{Frames: 361, Turns: 2, Rate: 240}
	w.Monsters = []*monster.Monster3D{mob}
	built := game.buildSave(wm)
	built.CardSummonClocks = map[string]status.DualClock{"wolf": {Frames: 120, Turns: 1, Rate: 360}}
	built.CardSummonCooldowns = map[string]int{"wolf": 120} // a legacy field, read after the rescale
	raw, err := json.Marshal(built)
	if err != nil {
		t.Fatalf("marshal save: %v", err)
	}
	stamp := fmt.Sprintf(`"tick_rate":%d`, cfg.GetTPS())
	if !strings.Contains(string(raw), stamp) {
		t.Fatalf("the save does not record its rate %s", stamp)
	}
	for _, tc := range []struct {
		name, stamp                   string
		recovery, attack, card, legal int
		device                        items.RoundClock
		pounce                        status.DualClock
	}{
		{"written at twice the rate", fmt.Sprintf(`"tick_rate":%d`, 2*cfg.GetTPS()), 60, 120, 60, 60,
			items.RoundClock{Frames: 200, Turns: 2, Rate: 180}, status.DualClock{Frames: 181, Turns: 2, Rate: 120}},
		{"no recorded rate", `"tick_rate":0`, 120, 240, 120, 120,
			items.RoundClock{Frames: 400, Turns: 2, Rate: 360}, status.DualClock{Frames: 361, Turns: 2, Rate: 240}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var save GameSave
			if err := json.Unmarshal([]byte(strings.Replace(string(raw), stamp, tc.stamp, 1)), &save); err != nil {
				t.Fatalf("unmarshal save: %v", err)
			}
			ch, ms := save.Party.Members[0], save.Monsters[0]
			if ch.RTCooldown != tc.recovery || ch.Inventory[0].DeviceCooldown != tc.device {
				t.Errorf("hero recovery %d, device %+v; want %d, %+v", ch.RTCooldown, ch.Inventory[0].DeviceCooldown, tc.recovery, tc.device)
			}
			if ms.AttackCDFrames != tc.attack || ms.PounceCD == nil || *ms.PounceCD != tc.pounce {
				t.Errorf("monster attack %d, pounce %+v; want %d, %+v", ms.AttackCDFrames, ms.PounceCD, tc.attack, tc.pounce)
			}
			if save.CardSummonClocks["wolf"].Frames != tc.card || save.CardSummonCooldowns["wolf"] != tc.legal {
				t.Errorf("card clock %+v, legacy %d; want %d frames each", save.CardSummonClocks["wolf"], save.CardSummonCooldowns["wolf"], tc.card)
			}
			if save.TickRate != cfg.GetTPS() {
				t.Errorf("the decoded save records rate %d, want the live %d", save.TickRate, cfg.GetTPS())
			}
		})
	}
}

// Every frame count a save or the stash file keeps rescales with the tick
// rate: an integer field named like one carries `ticks:"frames"`, unless it is
// listed here as not frames. A clock rescales by its own type
// (status.ScalesItself); a struct embedding one still has its fields checked.
func TestSavedFrameCountsAreTagged(t *testing.T) {
	notFrames := map[string]string{
		"GameSave.TickRate":                    "the rate stamp itself",
		"MonsterLegacyClocks.TrapVolleyTurnCD": "turns",
		"PartyHinderState.LegacyWindow":        "rounds",
	}
	frameName := regexp.MustCompile(`Frames|(Timer|Cooldowns?|CD|Duration|Rate|Delay|Counter|Window)$`)
	seen := map[reflect.Type]bool{}
	var walk func(reflect.Type)
	walk = func(tp reflect.Type) {
		for tp.Kind() == reflect.Pointer || tp.Kind() == reflect.Slice || tp.Kind() == reflect.Array || tp.Kind() == reflect.Map {
			tp = tp.Elem()
		}
		if tp.Kind() != reflect.Struct || seen[tp] || status.ScalesItself(tp) {
			return
		}
		seen[tp] = true
		for i := 0; i < tp.NumField(); i++ {
			field := tp.Field(i)
			if !field.IsExported() {
				continue
			}
			base := field.Type
			for base.Kind() == reflect.Pointer || base.Kind() == reflect.Slice || base.Kind() == reflect.Map || base.Kind() == reflect.Array {
				base = base.Elem()
			}
			name := tp.Name() + "." + field.Name
			if base.Kind() >= reflect.Int && base.Kind() <= reflect.Int64 && frameName.MatchString(field.Name) &&
				field.Tag.Get("ticks") != "frames" && notFrames[name] == "" {
				t.Errorf("%s looks like a frame count but has no ticks:\"frames\" tag: a tick-rate change would not rescale it", name)
			}
			walk(field.Type)
		}
	}
	walk(reflect.TypeOf(GameSave{}))
	walk(reflect.TypeOf(stash.Stash{}))
}

func TestSaveLoad_ChampionStoneSkin(t *testing.T) {
	g, _, tile := tbBehaviorGame(t, 8, 8)
	primeTestChampions(t, g)
	wm := world.NewWorldManager(g.config)
	wm.LoadedMaps = map[string]*world.World3D{"forest": g.world}
	wm.CurrentMapKey = "forest"
	m := monster.NewMonster3DFromConfig(2*tile, 2*tile, "wild_druid", g.config)
	m.ChampionTier, m.OpeningSpellDone = "normal", true
	g.world.Monsters = []*monster.Monster3D{m}
	g.combat.championCastSpell(m, g.championTemplate(m.ChampionKey, m.ChampionTier), "stone_skin", monsterAttackDestination{})
	if m.SoakDamage <= 0 || m.SoakSpell != "stone_skin" {
		t.Fatalf("champion cast gave %d soak from %q", m.SoakDamage, m.SoakSpell)
	}
	saved := auditSaveJSON(t, g.buildSave(wm))
	if spell := saved.MapMonsters["forest"][0].SoakSpell; spell == nil || *spell != m.SoakSpell {
		t.Fatal("save lost the spell that granted soak")
	}
	for _, legacy := range []bool{false, true} {
		if legacy {
			saved.MapMonsters["forest"][0].SoakSpell = nil
		}
		g.restoreSavedMonsters(wm, &saved)
		loaded := g.world.Monsters[0]
		loaded.Resistances = nil
		loaded.HitPoints = 1000
		fire := monster.DamageComponent{Parts: damagecalc.Parts{Normal: 20}, DamageType: damagecalc.Fire}
		body := monster.DamageComponent{Parts: damagecalc.Parts{Normal: 1, True: 3}, DamageType: damagecalc.Body}
		physical := monster.DamageComponent{Parts: damagecalc.Parts{Normal: 20}, DamageType: damagecalc.Physical}
		got := loaded.TakeDamagePacket([]monster.DamageComponent{fire, body, physical})
		if got.Total() != 44-m.SoakDamage || got.Shares[0].Parts.Total() != 20 || got.Shares[1].Parts.Total() != 3 {
			t.Fatalf("legacy=%v, mixed damage through %d soak = %+v", legacy, m.SoakDamage, got)
		}
		loaded.ApplySoak(5, 120, 2)
		if got := loaded.TakeDamagePacket([]monster.DamageComponent{fire}).Total(); got != 15 {
			t.Fatalf("replacement ally shield let through %d fire, want 15", got)
		}
	}
}

func TestSaveLoad_PersistsDualClockExchangeRates(t *testing.T) {
	cfg := loadTestConfig(t)

	wmSave := world.NewWorldManager(cfg)
	worldSave := newTestWorld(cfg)
	wmSave.LoadedMaps = map[string]*world.World3D{"forest": worldSave}
	wmSave.CurrentMapKey = "forest"
	game := newTestGame(cfg, worldSave)
	if len(game.party.Members) == 0 {
		t.Fatal("test party has no members")
	}
	member := game.party.Members[0]
	member.Stun.Frames = 361
	member.Stun.Turns = 4
	member.Stun.Rate = 120
	member.ArmorMelt = status.DualClock{Frames: 361, Turns: 4, Rate: 120}

	mob := monster.NewMonster3DFromConfig(64, 64, "bandit", cfg)
	mob.ID = "rated-clock-mob"
	mob.Stun.Frames = 361
	mob.Stun.Turns = 4
	mob.Stun.Rate = 120
	mob.Root.Frames = 181
	mob.Root.Turns = 2
	mob.Root.Rate = 120
	mob.ArmorShredPct = 20
	mob.ArmorShred.Frames = 361
	mob.ArmorShred.Turns = 4
	mob.ArmorShred.Rate = 120
	mob.ArmorMelt = status.DualClock{Frames: 361, Turns: 4, Rate: 120}
	mob.PounceCD.Frames = 361
	mob.PounceCD.Turns = 2
	mob.PounceCD.Rate = 240
	mob.PhaseShiftCD.Frames, mob.PhaseShiftCD.Turns, mob.PhaseShiftCD.Rate = 361, 2, 240
	mob.SoakDamage = 5
	mob.Soak.Frames = 361
	mob.Soak.Turns = 4
	mob.Soak.Rate = 120
	mob.NovaRollCD = framesClock(240)                                      // ranged-nova cooldown: a reload must not refresh it
	mob.TurnBasedSwingCarry = 0.25                                         // banked TB swing fraction: save/load per turn must not reset it
	mob.TurnBasedStepCarry = -0.25                                         // banked TB step fraction, same contract
	mob.Jammed = true                                                      // a jam has landed: a reload must not allow another before the delayed attack
	mob.AttackCDFrames, mob.OffHandCDFrames = 97, 33                       // the real-time attack clocks, a jam's delay included
	mob.HourMarks = 11                                                     // Minute Hand hits toward the hour: a reload must not reset them
	mob.AttackCount = 12                                                   // its one roll to flee is spent: a reload must not offer it again
	game.openerCooldown = status.DualClock{Frames: 7, Turns: 1, Rate: 360} // a fight just ended: no opener on reload
	game.partyMoveClock = status.DualClock{Frames: 9, Turns: 1, Rate: 360} // the party just moved: no held ground on reload
	worldSave.Monsters = []*monster.Monster3D{mob}

	raw, err := json.Marshal(game.buildSave(wmSave))
	if err != nil {
		t.Fatalf("marshal save: %v", err)
	}
	var save GameSave
	if err := json.Unmarshal(raw, &save); err != nil {
		t.Fatalf("unmarshal save: %v", err)
	}

	wmLoad := world.NewWorldManager(cfg)
	worldLoad := newTestWorld(cfg)
	wmLoad.LoadedMaps = map[string]*world.World3D{"forest": worldLoad}
	wmLoad.CurrentMapKey = "forest"
	oldWorldManager := world.GlobalWorldManager
	world.GlobalWorldManager = wmLoad
	t.Cleanup(func() { world.GlobalWorldManager = oldWorldManager })

	loaded := newTestGame(cfg, worldLoad)
	if err := loaded.applySave(wmLoad, &save); err != nil {
		t.Fatalf("apply save: %v", err)
	}
	if len(loaded.party.Members) == 0 || len(worldLoad.Monsters) != 1 {
		t.Fatalf("loaded party/monster counts = %d/%d, want nonzero/1",
			len(loaded.party.Members), len(worldLoad.Monsters))
	}

	loadedMember := loaded.party.Members[0]
	if loadedMember.Stun.Rate != 120 {
		t.Fatalf("character stun rate = %d, want 120", loadedMember.Stun.Rate)
	}
	if want := (status.DualClock{Frames: 361, Turns: 4, Rate: 120}); loadedMember.ArmorMelt != want || loaded.party.Members[1].ArmorMelted() {
		t.Fatalf("character melt after load = %+v (unmelted member melted: %v), want %+v", loadedMember.ArmorMelt, loaded.party.Members[1].ArmorMelted(), want)
	}
	loadedMember.HoldStunTurn()
	loadedMember.SpendStunTurn()
	if loadedMember.Stun.Frames != 241 || loadedMember.Stun.Turns != 3 {
		t.Fatalf("character clock after load/tick = %d frames/%d turns, want 241/3",
			loadedMember.Stun.Frames, loadedMember.Stun.Turns)
	}

	loadedMob := worldLoad.Monsters[0]
	if loadedMob.TurnBasedSwingCarry != 0.25 || loadedMob.TurnBasedStepCarry != -0.25 || !loadedMob.Jammed || loadedMob.HourMarks != 11 || loadedMob.AttackCount != 12 {
		t.Errorf("TB carries = swing %v / step %v, jammed %v, hour marks %d, attacks %d after reload, want 0.25 / -0.25, true, 11, 12", loadedMob.TurnBasedSwingCarry, loadedMob.TurnBasedStepCarry, loadedMob.Jammed, loadedMob.HourMarks, loadedMob.AttackCount)
	}
	if loadedMob.AttackCDFrames != 97 || loadedMob.OffHandCDFrames != 33 {
		t.Errorf("attack clocks after reload = %d / %d, want 97 / 33 (a reload must not reset a delayed attack)", loadedMob.AttackCDFrames, loadedMob.OffHandCDFrames)
	}
	if loaded.openerCooldown != game.openerCooldown || loaded.partyMoveClock != game.partyMoveClock {
		t.Errorf("clocks after reload: opener %+v, move %+v; want %+v, %+v", loaded.openerCooldown, loaded.partyMoveClock, game.openerCooldown, game.partyMoveClock)
	}
	if loadedMob.NovaRollCD != framesClock(240) {
		t.Errorf("inferno cadence = %+v after reload, want 240 frames (a reload must not hand the boss a fresh nova roll)",
			loadedMob.NovaRollCD)
	}
	if loadedMob.Stun.Rate != 120 || loadedMob.Root.Rate != 120 ||
		loadedMob.ArmorShred.Rate != 120 || loadedMob.PounceCD.Rate != 240 || loadedMob.Soak.Rate != 120 {
		t.Fatalf("monster rates after load = stun:%d root:%d shred:%d pounce:%d soak:%d",
			loadedMob.Stun.Rate, loadedMob.Root.Rate, loadedMob.ArmorShred.Rate,
			loadedMob.PounceCD.Rate, loadedMob.Soak.Rate)
	}
	if want := (status.DualClock{Frames: 361, Turns: 4, Rate: 120}); loadedMob.ArmorMelt != want {
		t.Fatalf("monster melt after load = %+v, want %+v", loadedMob.ArmorMelt, want)
	}
	loadedMob.TickRootTurn()
	if loadedMob.Root.Frames != 61 || loadedMob.Root.Turns != 1 {
		t.Fatalf("root after load/tick = %d frames/%d turns, want 61/1",
			loadedMob.Root.Frames, loadedMob.Root.Turns)
	}
	loadedMob.TickAbilityClocks(true)
	if loadedMob.PounceCD.Frames != 121 || loadedMob.PounceCD.Turns != 1 {
		t.Fatalf("pounce after load/tick = %d frames/%d turns, want 121/1",
			loadedMob.PounceCD.Frames, loadedMob.PounceCD.Turns)
	}
	if loadedMob.PhaseShiftCD.Frames != 121 || loadedMob.PhaseShiftCD.Turns != 1 || loadedMob.PhaseShiftCD.Rate != 240 {
		t.Fatalf("phase shift after load/tick = %d frames/%d turns/rate %d, want 121/1/240",
			loadedMob.PhaseShiftCD.Frames, loadedMob.PhaseShiftCD.Turns, loadedMob.PhaseShiftCD.Rate)
	}
	loadedMob.TickDebuffs(true)
	if loadedMob.ArmorShred.Frames != 241 || loadedMob.ArmorShred.Turns != 3 {
		t.Fatalf("shred after load/tick = %d frames/%d turns, want 241/3",
			loadedMob.ArmorShred.Frames, loadedMob.ArmorShred.Turns)
	}
	if loadedMob.Soak.Frames != 241 || loadedMob.Soak.Turns != 3 {
		t.Fatalf("soak after load/tick = %d frames/%d turns, want 241/3",
			loadedMob.Soak.Frames, loadedMob.Soak.Turns)
	}
}

func TestApplySaveMigratesSkillLevelToMastery(t *testing.T) {
	cfg := loadTestConfig(t)
	wm := world.NewWorldManager(cfg)
	worldTest := newTestWorld(cfg)
	wm.LoadedMaps = map[string]*world.World3D{"forest": worldTest}
	wm.CurrentMapKey = "forest"

	game := newTestGame(cfg, worldTest)
	save := &GameSave{
		MapKey: "forest",
		Party: PartySave{
			Members: []CharacterSave{
				{
					Name:           "Migrated",
					Class:          int(character.ClassSorcerer),
					Level:          1,
					HitPoints:      10,
					MaxHitPoints:   10,
					SpellPoints:    10,
					MaxSpellPoints: 10,
					Skills: []SkillEntry{
						{Type: int(character.SkillSword), Level: 3, Mastery: int(character.MasteryNovice)},
					},
					MagicSchools: []MagicSchoolEntry{
						{School: string(character.MagicSchoolWater), Level: 3, Mastery: int(character.MasteryNovice)},
					},
				},
			},
		},
	}

	if err := game.applySave(wm, save); err != nil {
		t.Fatalf("apply save: %v", err)
	}

	member := game.party.Members[0]
	if got := member.Skills[character.SkillSword].Mastery; got != character.MasteryMaster {
		t.Fatalf("expected skill mastery migrated to master, got %s", got)
	}
	if got := member.MagicSchools[character.MagicSchoolWater].Mastery; got != character.MasteryMaster {
		t.Fatalf("expected magic mastery migrated to master, got %s", got)
	}
}

func TestSaveLoad_PreservesEncounterRewards(t *testing.T) {
	cfg := loadTestConfig(t)

	wmSave := world.NewWorldManager(cfg)
	worldSave := newTestWorld(cfg)
	wmSave.LoadedMaps = map[string]*world.World3D{
		"forest": worldSave,
	}
	wmSave.CurrentMapKey = "forest"

	rewardsA := &monster.EncounterRewards{
		Gold:              10,
		Experience:        5,
		CompletionMessage: "Encounter A",
		QuestID:           "encounter_a",
	}
	rewardsB := &monster.EncounterRewards{
		Gold:              7,
		Experience:        3,
		CompletionMessage: "Encounter B",
		QuestID:           "encounter_b",
	}

	monA := monster.NewMonster3DFromConfig(64, 64, "bandit", cfg)
	monA.IsEncounterMonster = true
	monA.EncounterRewards = rewardsA

	monB := monster.NewMonster3DFromConfig(128, 64, "bandit", cfg)
	monB.IsEncounterMonster = true
	monB.EncounterRewards = rewardsA

	monC := monster.NewMonster3DFromConfig(64, 128, "bandit", cfg)
	monC.IsEncounterMonster = true
	monC.EncounterRewards = rewardsB

	monD := monster.NewMonster3DFromConfig(128, 128, "bandit", cfg)

	worldSave.Monsters = []*monster.Monster3D{monA, monB, monC, monD}

	game := newTestGame(cfg, worldSave)
	save := game.buildSave(wmSave)

	wmLoad := world.NewWorldManager(cfg)
	worldLoad := newTestWorld(cfg)
	wmLoad.LoadedMaps = map[string]*world.World3D{
		"forest": worldLoad,
	}
	wmLoad.CurrentMapKey = "forest"

	oldWorldManager := world.GlobalWorldManager
	world.GlobalWorldManager = wmLoad
	defer func() { world.GlobalWorldManager = oldWorldManager }()

	loaded := newTestGame(cfg, worldLoad)
	if err := loaded.applySave(wmLoad, &save); err != nil {
		t.Fatalf("apply save: %v", err)
	}

	loadedMonsters := wmLoad.LoadedMaps["forest"].Monsters
	if len(loadedMonsters) != 4 {
		t.Fatalf("loaded monsters: got %d want 4", len(loadedMonsters))
	}

	var encA []*monster.Monster3D
	var encB *monster.Monster3D
	for _, m := range loadedMonsters {
		if !m.IsEncounterMonster || m.EncounterRewards == nil {
			continue
		}
		switch m.EncounterRewards.QuestID {
		case "encounter_a":
			encA = append(encA, m)
		case "encounter_b":
			encB = m
		}
	}

	if len(encA) != 2 {
		t.Fatalf("encounter_a monsters: got %d want 2", len(encA))
	}
	if encB == nil {
		t.Fatalf("encounter_b monster missing")
	}
	if encA[0].EncounterRewards != encA[1].EncounterRewards {
		t.Fatalf("encounter_a rewards not shared")
	}
	if encA[0].EncounterRewards == encB.EncounterRewards {
		t.Fatalf("encounter rewards should be distinct between encounters")
	}
	if encA[0].EncounterRewards.Gold != rewardsA.Gold || encA[0].EncounterRewards.Experience != rewardsA.Experience {
		t.Fatalf("encounter_a rewards mismatch")
	}
	if encB.EncounterRewards.Gold != rewardsB.Gold || encB.EncounterRewards.Experience != rewardsB.Experience {
		t.Fatalf("encounter_b rewards mismatch")
	}
}

func TestSaveLoad_PersistsLootBags(t *testing.T) {
	cfg := loadTestConfig(t)
	wm := world.NewWorldManager(cfg)
	worldTest := newTestWorld(cfg)
	wm.LoadedMaps = map[string]*world.World3D{"forest": worldTest}
	wm.CurrentMapKey = "forest"

	game := newTestGame(cfg, worldTest)
	game.groundContainers = []GroundContainer{
		{Kind: ContainerKindLootBag, X: 100, Y: 200, Gold: 42, SizeTiles: 0.5, Items: []items.Item{{Name: "Iron Sword", Type: items.ItemWeapon}}},
		{Kind: ContainerKindLootBag, X: 320, Y: 256, Gold: 0, SizeTiles: 0.33, Items: []items.Item{{Name: "Leather Armor", Type: items.ItemArmor}}},
	}

	save := game.buildSave(wm)

	loaded := newTestGame(cfg, worldTest)
	loaded.groundContainers = []GroundContainer{{Kind: ContainerKindLootBag, X: 999, Y: 999, Gold: 1}} // should be wiped
	if err := loaded.applySave(wm, &save); err != nil {
		t.Fatalf("apply save: %v", err)
	}

	if len(loaded.groundContainers) != 2 {
		t.Fatalf("expected 2 ground containers after load, got %d", len(loaded.groundContainers))
	}
	if loaded.groundContainers[0].Gold != 42 || loaded.groundContainers[0].X != 100 || loaded.groundContainers[0].Y != 200 {
		t.Fatalf("first container mismatch: %+v", loaded.groundContainers[0])
	}
	if loaded.groundContainers[0].SizeTiles != 0.5 {
		t.Fatalf("size multiplier not preserved: %v", loaded.groundContainers[0].SizeTiles)
	}
	if len(loaded.groundContainers[0].Items) != 1 || loaded.groundContainers[0].Items[0].Name != "Iron Sword" {
		t.Fatalf("first container items mismatch: %+v", loaded.groundContainers[0].Items)
	}
	if loaded.groundContainers[1].Items[0].Name != "Leather Armor" {
		t.Fatalf("second container items mismatch: %+v", loaded.groundContainers[1].Items)
	}
}

func TestSaveLoad_PersistsPoisonTimer(t *testing.T) {
	cfg := loadTestConfig(t)
	wm := world.NewWorldManager(cfg)
	worldTest := newTestWorld(cfg)
	wm.LoadedMaps = map[string]*world.World3D{"forest": worldTest}
	wm.CurrentMapKey = "forest"

	game := newTestGame(cfg, worldTest)
	if len(game.party.Members) == 0 {
		t.Fatalf("party expected to have members")
	}
	game.party.Members[0].PoisonFramesRemaining = 1500

	save := game.buildSave(wm)

	loaded := newTestGame(cfg, worldTest)
	if err := loaded.applySave(wm, &save); err != nil {
		t.Fatalf("apply save: %v", err)
	}

	if got := loaded.party.Members[0].PoisonFramesRemaining; got != 1500 {
		t.Fatalf("expected poison timer 1500 after load, got %d", got)
	}
}

// Old saves (written before charm / day-of-the-gods / hour-of-power / map-return
// fields existed) must still decode cleanly, with the new state defaulting to
// "off". Guards backward compatibility of the additive save-format changes.
func TestSaveLoad_OldSaveDecodesWithDefaults(t *testing.T) {
	// A minimal pre-change save: only fields that existed before this session.
	oldJSON := `{
		"map_key":"forest","player_x":100,"player_y":200,"turn_based":true,
		"bless_active":true,"bless_duration":300,"bless_stat_bonus":10,
		"monsters":[{"key":"skeleton","name":"Skeleton","x":64,"y":64,"hit_points":30}]
	}`
	var s GameSave
	if err := json.Unmarshal([]byte(oldJSON), &s); err != nil {
		t.Fatalf("old-format save failed to decode: %v", err)
	}
	// Pre-existing fields survive.
	if s.MapKey != "forest" || !s.TurnBased || !s.BlessActive || s.BlessStatBonus != 10 {
		t.Errorf("pre-existing fields not decoded: %+v", s)
	}
	// New fields default to off / empty (no crash, no spurious buffs).
	if len(s.CombatBuffs) != 0 {
		t.Errorf("new combat-buff list should default empty, got %+v", s.CombatBuffs)
	}
	if s.MapReturnPoses != nil {
		t.Errorf("absent map_return_poses should decode to nil (load makes it empty)")
	}
	if len(s.Monsters) != 1 || s.Monsters[0].Bound || s.Monsters[0].BoundFramesRemaining != 0 {
		t.Errorf("old monster should decode unbound, got %+v", s.Monsters)
	}
}

// A spent hide_when_visited statue vanishes from interaction but stays in the
// world, so its Visited flag reaches the save (NPC states persist only NPCs
// still present) and the statue is still spent after a reload.
func TestSpentStatueHiddenButKeptInWorld(t *testing.T) {
	g, qm := bootQuestGiverTest(t)
	statueKey := ""
	for _, key := range sortedMapKeys(character.NPCConfigInstance.NPCs) {
		if d := character.NPCConfigInstance.NPCs[key]; d != nil && d.HideWhenVisited && len(d.Summons) > 0 {
			statueKey = key
			break
		}
	}
	if statueKey == "" {
		t.Fatal("no shipped hide_when_visited statue summons a monster")
	}
	ts := float64(g.config.GetTileSize())
	// The statue stands one tile east of a party facing east.
	newWorld := func(game *MMGame) (*world.WorldManager, *world.World3D, *character.NPC) {
		w := newTestWorldSized(game.config, 12, 12)
		statue, err := character.CreateNPCFromConfig(statueKey, 6.5*ts, 5.5*ts)
		if err != nil {
			t.Fatal(err)
		}
		w.NPCs = append(w.NPCs, statue)
		wm := world.NewWorldManager(game.config)
		wm.LoadedMaps = map[string]*world.World3D{"forest": w}
		wm.CurrentMapKey = "forest"
		setTestWorldManager(t, wm)
		game.world = w
		game.collisionSystem.UpdateTileChecker(w)
		game.camera.X, game.camera.Y, game.camera.Angle = 5.5*ts, 5.5*ts, 0
		game.camera.FOV = squareProjectionFOV(game.config.GetScreenWidth(), game.config.GetScreenHeight())
		game.renderHelper = NewRenderingHelper(game)
		return wm, w, statue
	}
	wm, w, statue := newWorld(g)

	summon := statue.Summons[0]
	if err := qm.ActivateQuest(summon.QuestID); err != nil {
		t.Fatal(err)
	}
	if _, ok := config.GetItemDefinition(summon.Statuette); !ok {
		t.Fatalf("statuette %q is not an item", summon.Statuette)
	}
	g.party.AddItem(items.CreateItemFromYAML(summon.Statuette))

	g.updateFocusedNPC()
	if g.focusedNPC != statue {
		t.Fatal("unspent statue should take interact focus")
	}
	monsters := len(w.Monsters)
	NewInputHandler(g).summonDragonFromStatue(statue, 0)
	if !statue.Visited || len(w.Monsters) != monsters+1 {
		t.Fatalf("rite did not spend the statue: visited=%v monsters %d -> %d", statue.Visited, monsters, len(w.Monsters))
	}
	g.updateFocusedNPC()
	if g.focusedNPC != nil {
		t.Error("spent hide_when_visited statue must not take interact focus")
	}
	kept := false
	for _, n := range w.NPCs {
		kept = kept || n == statue
	}
	if !kept {
		t.Fatal("spent statue must stay in the world so its Visited state reaches the save")
	}

	save := g.buildSave(wm)
	loaded := newTestGame(g.config, nil)
	loaded.questManager = loadTestQuestManager(t)
	wmLoad, _, reloaded := newWorld(loaded)
	if err := loaded.applySave(wmLoad, &save); err != nil {
		t.Fatalf("apply save: %v", err)
	}
	if !reloaded.Visited {
		t.Fatal("statue was restored unspent after reload")
	}
	loaded.updateFocusedNPC()
	if loaded.focusedNPC != nil {
		t.Error("reloaded spent statue took interact focus")
	}
}

// creditClearedKillQuests completes a region kill quest when its target_map is
// clear, even if the same monster type still lives on another map - so culling
// the cliff trolls turns the quest in despite trolls roaming the highlands, and
// a target slain before the quest was taken can still be credited.
func TestCreditClearedKillQuests_RegionScoped(t *testing.T) {
	cfg := loadTestConfig(t)
	qcfg, err := quests.LoadQuestConfig("../../assets/quests.yaml")
	if err != nil {
		t.Fatalf("load quests: %v", err)
	}

	// NPC linked to the cliff troll cull (target_map: dragon_cliffs), with the
	// turn-in as a top-level choice or nested under another one.
	turnIn := []*character.NPCDialogueChoice{{Action: "turn_in_quest", QuestID: "dragon_cliffs_troll_cull"}}
	npcs := map[string]*character.NPC{
		"direct": {RenderCategory: "npc", DialogueData: &character.NPCDialogue{Choices: turnIn}},
		"nested": {RenderCategory: "npc", DialogueData: &character.NPCDialogue{Choices: []*character.NPCDialogueChoice{{Action: "info", Choices: turnIn}}}},
	}

	setup := func(trollMap string) *MMGame {
		cliffs := newTestWorld(cfg)
		highlands := newTestWorld(cfg)
		troll := monster.NewMonster3DFromConfig(64, 64, "mountain_troll", cfg)
		switch trollMap {
		case "dragon_cliffs":
			cliffs.Monsters = append(cliffs.Monsters, troll)
		case "highlands":
			highlands.Monsters = append(highlands.Monsters, troll)
		}
		wm := world.NewWorldManager(cfg)
		wm.LoadedMaps = map[string]*world.World3D{"dragon_cliffs": cliffs, "highlands": highlands}
		wm.CurrentMapKey = "dragon_cliffs"
		world.GlobalWorldManager = wm

		g := newTestGame(cfg, cliffs)
		g.questManager = quests.NewQuestManager(qcfg)
		if err := g.questManager.ActivateQuest("dragon_cliffs_troll_cull"); err != nil {
			t.Fatalf("activate: %v", err)
		}
		return g
	}

	old := world.GlobalWorldManager
	defer func() { world.GlobalWorldManager = old }()

	for route, npc := range npcs {
		// Trolls only in the highlands: the cliff region is clear -> quest completes.
		g := setup("highlands")
		g.creditClearedKillQuests(npc)
		if q := g.questManager.GetQuest("dragon_cliffs_troll_cull"); q == nil || !q.Completed {
			t.Errorf("%s: quest should complete when its target_map is clear despite trolls elsewhere; got %+v", route, q)
		}

		// A living troll in the cliffs themselves must still block completion.
		g = setup("dragon_cliffs")
		g.creditClearedKillQuests(npc)
		if q := g.questManager.GetQuest("dragon_cliffs_troll_cull"); q == nil || q.Completed {
			t.Errorf("%s: quest must NOT complete while a troll lives in its target_map; got %+v", route, q)
		}
	}
}

// Hostility must survive save/load: a provoked monster (WasAttacked) stays
// provoked, and an old save's quest-bearing encounter monster (no was_attacked
// field - e.g. a lair dragon) is migrated to hostile. A chest-bound encounter
// mob without a QuestID keeps normal aggro.
func TestSaveLoad_RestoresMonsterHostility(t *testing.T) {
	cfg := loadTestConfig(t)

	wmSave := world.NewWorldManager(cfg)
	worldSave := newTestWorld(cfg)
	wmSave.LoadedMaps = map[string]*world.World3D{"forest": worldSave}
	wmSave.CurrentMapKey = "forest"
	game := newTestGame(cfg, worldSave)

	provoked := monster.NewMonster3DFromConfig(64, 64, "bandit", cfg)
	provoked.WasAttacked = true
	provoked.BeginPlayerEngagement()
	calm := monster.NewMonster3DFromConfig(128, 64, "bandit", cfg)
	chestBound := monster.NewMonster3DFromConfig(64, 128, "bandit", cfg)
	chestBound.IsEncounterMonster = true
	chestBound.EncounterRewards = &monster.EncounterRewards{Gold: 10} // clear-encounter style: no QuestID
	worldSave.Monsters = []*monster.Monster3D{provoked, calm, chestBound}

	save := game.buildSave(wmSave)

	// Old-save migration case: a lair dragon saved before was_attacked existed.
	save.MapMonsters["forest"] = append(save.MapMonsters["forest"], MonsterSave{
		Key: "dragon_green", Name: "Dragon", X: 192, Y: 192, HitPoints: 1100,
		IsEncounterMonster: true,
		EncounterRewards:   &EncounterRewardSave{QuestID: "dragon_cliffs_bone_lair"},
	})

	wmLoad := world.NewWorldManager(cfg)
	worldLoad := newTestWorld(cfg)
	wmLoad.LoadedMaps = map[string]*world.World3D{"forest": worldLoad}
	wmLoad.CurrentMapKey = "forest"
	oldWM := world.GlobalWorldManager
	world.GlobalWorldManager = wmLoad
	defer func() { world.GlobalWorldManager = oldWM }()

	loaded := newTestGame(cfg, worldLoad)
	if err := loaded.applySave(wmLoad, &save); err != nil {
		t.Fatalf("apply save: %v", err)
	}

	byPos := map[[2]int]*monster.Monster3D{}
	for _, m := range worldLoad.Monsters {
		byPos[[2]int{int(m.X), int(m.Y)}] = m
	}
	if m := byPos[[2]int{64, 64}]; m == nil || !m.WasAttacked || !m.IsEngagingPlayer {
		t.Errorf("provoked monster must stay hostile after load")
	}
	if m := byPos[[2]int{128, 64}]; m == nil || m.WasAttacked || m.IsEngagingPlayer {
		t.Errorf("calm monster must stay calm after load")
	}
	if m := byPos[[2]int{64, 128}]; m == nil || m.WasAttacked || m.IsEngagingPlayer {
		t.Errorf("chest-bound encounter mob (no QuestID) must keep normal aggro")
	}
	if m := byPos[[2]int{192, 192}]; m == nil || !m.WasAttacked || !m.IsEngagingPlayer {
		t.Errorf("old-save lair dragon (QuestID, no was_attacked) must migrate to hostile")
	}
}

func TestSaveLoad_PreservesActiveSightEngagement(t *testing.T) {
	for _, turnBased := range []bool{false, true} {
		mode := "RT"
		if turnBased {
			mode = "TB"
		}
		t.Run(mode, func(t *testing.T) {
			cfg := loadTestConfig(t)
			wmSave := world.NewWorldManager(cfg)
			worldSave := newTestWorld(cfg)
			wmSave.LoadedMaps = map[string]*world.World3D{"forest": worldSave}
			wmSave.CurrentMapKey = "forest"
			game := newTestGame(cfg, worldSave)
			game.turnBasedMode = turnBased
			sighted := monster.NewMonster3DFromConfig(64, 64, "bandit", cfg)
			sighted.IsEngagingPlayer = true
			worldSave.Monsters = []*monster.Monster3D{sighted}
			save := game.buildSave(wmSave)
			if got := save.MapMonsters["forest"][0].Aggro; got == nil || !got.Engaged {
				t.Fatalf("serialized active sight engagement = %+v", got)
			}

			wmLoad := world.NewWorldManager(cfg)
			worldLoad := newTestWorld(cfg)
			wmLoad.LoadedMaps = map[string]*world.World3D{"forest": worldLoad}
			wmLoad.CurrentMapKey = "forest"
			oldWorldManager := world.GlobalWorldManager
			world.GlobalWorldManager = wmLoad
			t.Cleanup(func() { world.GlobalWorldManager = oldWorldManager })
			loaded := newTestGame(cfg, worldLoad)
			if err := loaded.applySave(wmLoad, &save); err != nil {
				t.Fatalf("apply save: %v", err)
			}
			if len(worldLoad.Monsters) != 1 || !worldLoad.Monsters[0].IsEngagingPlayer {
				t.Fatalf("restored sight engagement = monsters:%d engaging:%v, want %v", len(worldLoad.Monsters), len(worldLoad.Monsters) == 1 && worldLoad.Monsters[0].IsEngagingPlayer, true)
			}
		})
	}
}

func TestSaveLoad_ResumesMidMonsterPassWithoutRestartingIt(t *testing.T) {
	cfg := loadTestConfig(t)
	wmSave := world.NewWorldManager(cfg)
	worldSave := newTestWorld(cfg)
	wmSave.LoadedMaps = map[string]*world.World3D{"forest": worldSave}
	wmSave.CurrentMapKey = "forest"
	game := newTestGame(cfg, worldSave)
	game.turnBasedMode = true
	game.currentTurn = 1
	game.monsterTurnResolved = false
	mob := monster.NewMonster3DFromConfig(96, 96, "goblin", cfg)
	mob.ID = "mid-pass-mob"
	worldSave.Monsters = []*monster.Monster3D{mob}
	game.turnBasedMonsterPassesLeft = 1
	game.turnBasedMonsterPassDelay = 2
	game.turnBasedMonsterStatusTick = true
	game.turnBasedMonsterLost = map[*monster.Monster3D]lostTurn{mob: turnLostToStun}
	save := game.buildSave(wmSave)

	wmLoad := world.NewWorldManager(cfg)
	worldLoad := newTestWorld(cfg)
	wmLoad.LoadedMaps = map[string]*world.World3D{"forest": worldLoad}
	wmLoad.CurrentMapKey = "forest"
	oldWorldManager := world.GlobalWorldManager
	world.GlobalWorldManager = wmLoad
	t.Cleanup(func() { world.GlobalWorldManager = oldWorldManager })
	loaded := newTestGame(cfg, worldLoad)
	loaded.combat = NewCombatSystem(loaded)
	if err := loaded.applySave(wmLoad, &save); err != nil {
		t.Fatalf("apply save: %v", err)
	}

	(&GameLoop{game: loaded}).updateMonstersTurnBased()
	if loaded.turnBasedMonsterPassesLeft != 1 || loaded.turnBasedMonsterPassDelay != 1 {
		t.Fatalf("resumed scheduler restarted instead of consuming delay: passes=%d delay=%d", loaded.turnBasedMonsterPassesLeft, loaded.turnBasedMonsterPassDelay)
	}
	if !loaded.turnBasedMonsterStatusTick || loaded.turnBasedMonsterLost[worldLoad.Monsters[0]] != turnLostToStun {
		t.Fatal("resumed scheduler lost its already-ticked/stunned pass state")
	}
}

// A sealed boss (passive-until-quest, no evade radius) that wandered off its
// throne in a pre-fix save must snap back to its MAP spawn on load while its
// quest is unfinished - the saved (wandered) position is discarded. Once the
// quest completes the boss has gone aggressive and may have legitimately moved,
// so it keeps its saved position. Regression for save 1, where the Samurai
// Warlord was baked in mid-castle far from his throne.
func TestSaveLoad_SealedBossSnapsToSpawn(t *testing.T) {
	cfg := loadTestConfig(t)
	const throneX, throneY = 100.0, 100.0   // fresh map spawn (the throne)
	const wanderX, wanderY = 1500.0, 1500.0 // where the buggy save captured him

	restoreBoss := func(status quests.QuestStatus) *monster.Monster3D {
		// Save side: a valid party serialized via buildSave; boss overridden below.
		wmSave := world.NewWorldManager(cfg)
		gSave := newTestGame(cfg, newTestWorld(cfg))
		wmSave.LoadedMaps = map[string]*world.World3D{"japanese_castle": gSave.world}
		wmSave.CurrentMapKey = "japanese_castle"
		save := gSave.buildSave(wmSave)
		save.MapKey = "japanese_castle"
		save.Monsters = nil
		save.MapMonsters = map[string][]MonsterSave{
			"japanese_castle": {{Key: "old_samurai", X: wanderX, Y: wanderY, HitPoints: 1600}},
		}
		save.Quests = []QuestSave{{ID: "castle_armory", Status: string(status)}}

		// Load side: SwitchToMap is skipped (same key), so this freshly-spawned
		// boss on the throne is the spawn the migration captures.
		wmLoad := world.NewWorldManager(cfg)
		worldLoad := newTestWorld(cfg)
		worldLoad.Monsters = []*monster.Monster3D{
			monster.NewMonster3DFromConfig(throneX, throneY, "old_samurai", cfg),
		}
		wmLoad.LoadedMaps = map[string]*world.World3D{"japanese_castle": worldLoad}
		wmLoad.CurrentMapKey = "japanese_castle"
		oldWM := world.GlobalWorldManager
		world.GlobalWorldManager = wmLoad
		defer func() { world.GlobalWorldManager = oldWM }()

		loaded := newTestGame(cfg, worldLoad)
		if err := loaded.applySave(wmLoad, &save); err != nil {
			t.Fatalf("apply save: %v", err)
		}
		for _, m := range worldLoad.Monsters {
			if m.Key == "old_samurai" {
				return m
			}
		}
		t.Fatal("samurai missing after restore")
		return nil
	}

	if b := restoreBoss(quests.QuestStatusActive); b.X != throneX || b.Y != throneY {
		t.Errorf("sealed boss must snap to throne (%.0f,%.0f), got (%.0f,%.0f)", throneX, throneY, b.X, b.Y)
	} else if !b.BossDormant {
		// Set at restore time, not waiting for refreshMonsterAIState (which runs
		// after input) - else a first-frame player action could damage the sealed boss.
		t.Error("sealed boss must be flagged BossDormant immediately on load")
	}
	if b := restoreBoss(quests.QuestStatusCompleted); b.X != wanderX || b.Y != wanderY {
		t.Errorf("unsealed boss must keep its saved position (%.0f,%.0f), got (%.0f,%.0f)", wanderX, wanderY, b.X, b.Y)
	} else if b.BossDormant {
		t.Error("a boss whose quest is complete must not be flagged dormant on load")
	}

	// The throne is the map's, not where the boss of the run being left stands.
	t.Chdir("../..")
	g, wm, _ := bootOpenWorldGame(t, true)
	boss := func() *monster.Monster3D {
		for _, m := range wm.WorldByKey("japanese_castle").Monsters {
			if m.Key == "old_samurai" {
				return m
			}
		}
		t.Fatal("samurai missing in the castle")
		return nil
	}
	throne := [2]float64{boss().X, boss().Y}
	boss().X += 3 * cfg.GetTileSize()
	save := g.buildSave(wm)
	if err := g.applySave(wm, &save); err != nil {
		t.Fatal(err)
	}
	if at := [2]float64{boss().X, boss().Y}; at != throne {
		t.Errorf("a boss who left the throne in the live world sits at %v after a load, want %v", at, throne)
	}
}

// TestSaveLoad_IdolWardSetOnRestore guards the idol-ward immediate-init: a warded
// boss must be flagged BossWarded the instant a save loads (refreshMonsterAIState
// runs AFTER input, so without the restore-time pass a first-frame player action
// could damage a still-warded warlord). And with no live idol it must NOT be warded.
func TestSaveLoad_IdolWardSetOnRestore(t *testing.T) {
	cfg := loadTestConfig(t)

	restore := func(idolAlive bool) *monster.Monster3D {
		wSave := newTestWorld(cfg)
		boss := monster.NewMonster3DFromConfig(64, 64, "orc_hero_boss", cfg)
		idol := monster.NewMonster3DFromConfig(128, 64, "jungle_idol", cfg)
		if boss == nil || idol == nil {
			t.Fatal("deep_jungle boss/idol configs must load")
		}
		if !idolAlive {
			idol.HitPoints = 0
		}
		wSave.Monsters = []*monster.Monster3D{boss, idol}
		wmSave := world.NewWorldManager(cfg)
		wmSave.LoadedMaps = map[string]*world.World3D{"deep_jungle": wSave}
		wmSave.CurrentMapKey = "deep_jungle"
		save := newTestGame(cfg, wSave).buildSave(wmSave)
		save.MapKey = "deep_jungle"

		wLoad := newTestWorld(cfg)
		wmLoad := world.NewWorldManager(cfg)
		wmLoad.LoadedMaps = map[string]*world.World3D{"deep_jungle": wLoad}
		wmLoad.CurrentMapKey = "deep_jungle"
		oldWM := world.GlobalWorldManager
		world.GlobalWorldManager = wmLoad
		defer func() { world.GlobalWorldManager = oldWM }()
		if err := newTestGame(cfg, wLoad).applySave(wmLoad, &save); err != nil {
			t.Fatalf("apply save: %v", err)
		}
		for _, m := range wLoad.Monsters {
			if m.Key == "orc_hero_boss" {
				return m
			}
		}
		t.Fatal("warlord missing after restore")
		return nil
	}

	if b := restore(true); !b.BossWarded {
		t.Error("warlord must be flagged BossWarded immediately on load while an idol lives")
	}
	if b := restore(false); b.BossWarded {
		t.Error("warlord must NOT be warded on load when no idol lives")
	}
}

func TestSaveLoad_PersistsSummonedByForBossAdds(t *testing.T) {
	cfg := loadTestConfig(t)
	wSave := newTestWorld(cfg)
	boss := monster.NewMonster3DFromConfig(64, 64, "old_samurai", cfg)
	add := monster.NewMonster3DFromConfig(128, 64, "ashigaru_firelock", cfg)
	if boss == nil || add == nil {
		t.Fatal("japanese castle boss/add configs must load")
	}
	boss.SummonFirstDone = true
	// The boss ability cooldowns run on, mid-span (an odd frame remainder).
	clocks := [3]status.DualClock{{Frames: 361, Turns: 3, Rate: 120}, {Frames: 179, Turns: 2, Rate: 90}, {Frames: 59, Turns: 1, Rate: 60}}
	boss.SummonCD, boss.PushCD, boss.LaneCD = clocks[0], clocks[1], clocks[2]
	add.SummonedBy = boss.ID
	add.CharmedByParty = true
	add.IsEngagingPlayer = true
	add.WasAttacked = true
	wSave.Monsters = []*monster.Monster3D{boss, add}

	wmSave := world.NewWorldManager(cfg)
	wmSave.LoadedMaps = map[string]*world.World3D{"japanese_castle": wSave}
	wmSave.CurrentMapKey = "japanese_castle"
	gSave := newTestGame(cfg, wSave)
	save := gSave.buildSave(wmSave)
	save.MapKey = "japanese_castle"

	wLoad := newTestWorld(cfg)
	wmLoad := world.NewWorldManager(cfg)
	wmLoad.LoadedMaps = map[string]*world.World3D{"japanese_castle": wLoad}
	wmLoad.CurrentMapKey = "japanese_castle"
	gLoad := newTestGame(cfg, wLoad)
	if err := gLoad.applySave(wmLoad, &save); err != nil {
		t.Fatalf("apply save: %v", err)
	}

	foundBoss := false
	foundAdd := false
	for _, m := range wLoad.Monsters {
		if m.Key == "old_samurai" {
			foundBoss = true
			if !m.SummonFirstDone {
				t.Fatal("boss SummonFirstDone must survive save/load")
			}
			if got := [3]status.DualClock{m.SummonCD, m.PushCD, m.LaneCD}; got != clocks {
				t.Fatalf("boss summon/push/lane cooldowns %+v after load, want %+v", got, clocks)
			}
		}
		if m.Key == "ashigaru_firelock" {
			foundAdd = true
			if m.SummonedBy != boss.ID {
				t.Fatalf("summoned add SummonedBy = %q, want %q", m.SummonedBy, boss.ID)
			}
			if !m.CharmedByParty {
				t.Fatal("charmed provenance must survive save/load")
			}
		}
	}
	if !foundBoss {
		t.Fatal("boss missing after load")
	}
	if !foundAdd {
		t.Fatal("summoned add missing after load")
	}
}

func TestSaveLoad_PersistsMasteryScaledSummonStats(t *testing.T) {
	gSave, _ := summonTileWorld(t)
	cfg := gSave.config
	wSave := gSave.world
	wmSave := world.NewWorldManager(cfg)
	wmSave.LoadedMaps = map[string]*world.World3D{"forest": wSave}
	wmSave.CurrentMapKey = "forest"

	oldWM := world.GlobalWorldManager
	world.GlobalWorldManager = wmSave
	t.Cleanup(func() { world.GlobalWorldManager = oldWM })

	caster := character.CreateCharacter("Druid", character.ClassDruid, cfg)
	caster.MaxHitPoints, caster.HitPoints = 250, 250
	caster.Equipment[items.SlotArmor] = items.CreateItemFromYAML("leather_armor")
	caster.Skills[character.SkillAnimalBonding].Mastery = character.MasteryGrandMaster
	caster.MagicSchools[character.MagicSchoolWater] = &character.MagicSkill{Mastery: character.MasteryGrandMaster}
	gSave.party.Members = []*character.MMCharacter{caster}

	if !gSave.combat.summonAnimalBondingBear(caster) {
		t.Fatal("Animal Bonding could not place a bear")
	}
	bear := wSave.Monsters[len(wSave.Monsters)-1]
	bear.HitPoints = bear.MaxHitPoints - 1
	wantBear := MonsterRuntimeStatsSave{
		MaxHitPoints: bear.MaxHitPoints,
		ArmorClass:   bear.ArmorClass,
		DamageMin:    bear.DamageMin,
		DamageMax:    bear.DamageMax,
	}

	def, err := spells.GetSpellDefinitionByID(spells.SpellID("summon_ice_elemental"))
	if err != nil {
		t.Fatalf("summon spell definition: %v", err)
	}
	if !gSave.combat.tryCastSummon(def, caster).handled() {
		t.Fatal("summon spell was not handled")
	}
	add := wSave.Monsters[len(wSave.Monsters)-1]
	gm := int(character.MasteryGrandMaster)
	if len(def.SummonHPByMastery) <= gm || len(def.SummonDamageByMastery) <= gm {
		t.Fatalf("%s authors no Grandmaster summon ladder", def.ID)
	}
	if hp, dmg := def.SummonHPByMastery[gm], def.SummonDamageByMastery[gm]; add.MaxHitPoints != hp || add.DamageMin != dmg || add.DamageMax != dmg {
		t.Fatalf("GM summon stats before save = %d HP, %d-%d damage, want the ladder's %d HP, %d damage",
			add.MaxHitPoints, add.DamageMin, add.DamageMax, hp, dmg)
	}
	add.HitPoints = 777
	wantElemental := MonsterRuntimeStatsSave{
		MaxHitPoints: add.MaxHitPoints,
		ArmorClass:   add.ArmorClass,
		DamageMin:    add.DamageMin,
		DamageMax:    add.DamageMax,
	}
	save := gSave.buildSave(wmSave)

	wLoad := newTestWorld(cfg)
	wmLoad := world.NewWorldManager(cfg)
	wmLoad.LoadedMaps = map[string]*world.World3D{"forest": wLoad}
	wmLoad.CurrentMapKey = "forest"
	world.GlobalWorldManager = wmLoad
	gLoad := newTestGame(cfg, wLoad)
	if err := gLoad.applySave(wmLoad, &save); err != nil {
		t.Fatalf("apply save: %v", err)
	}

	wantByKey := map[string]struct {
		hitPoints int
		stats     MonsterRuntimeStatsSave
	}{
		bear.Key: {hitPoints: bear.HitPoints, stats: wantBear},
		add.Key:  {hitPoints: add.HitPoints, stats: wantElemental},
	}
	for _, m := range wLoad.Monsters {
		want, ok := wantByKey[m.Key]
		if !ok {
			continue
		}
		got := MonsterRuntimeStatsSave{
			MaxHitPoints: m.MaxHitPoints,
			ArmorClass:   m.ArmorClass,
			DamageMin:    m.DamageMin,
			DamageMax:    m.DamageMax,
		}
		if m.HitPoints != want.hitPoints || got != want.stats {
			t.Errorf("%s stats after load = HP %d, %+v; want HP %d, %+v",
				m.Key, m.HitPoints, got, want.hitPoints, want.stats)
		}
		delete(wantByKey, m.Key)
	}
	for key := range wantByKey {
		t.Errorf("%s missing after load", key)
	}
}

// Monster specials are not saved: a load rebuilds them from the CURRENT
// monster definition, so a stale live value never survives the round trip.
func TestSaveLoad_RestoresCurrentMonsterSpecialsFromYAML(t *testing.T) {
	cfg := loadTestConfig(t)
	type specials struct {
		partyAttacks []monster.PartyAttack
		healChance   float64
		healAmount   int
		healRadius   float64
	}
	read := func(m *monster.Monster3D) specials {
		return specials{m.Abilities.PartyAttacks, m.Abilities.AllyHeal.Chance, m.Abilities.AllyHeal.Amount, m.AllyHealRadiusPixels()}
	}
	wSave := newTestWorld(cfg)
	want := map[string]specials{}
	pierce, heal := 0, 0
	for _, key := range sortedMapKeys(monster.MonsterConfig.Monsters) {
		def := monster.MonsterConfig.Monsters[key]
		if len(def.Abilities.PartyAttacks) == 0 && def.Abilities.AllyHeal.Chance <= 0 {
			continue
		}
		m := monster.NewMonster3DFromConfig(64+float64(len(want))*32, 64, key, cfg)
		want[key] = read(m)
		if len(def.Abilities.PartyAttacks) > 0 {
			pierce++
		}
		if def.Abilities.AllyHeal.Chance > 0 {
			heal++
		}
		m.Abilities.PartyAttacks = nil
		m.Abilities.AllyHeal = monster.AllyHealAbility{}
		wSave.Monsters = append(wSave.Monsters, m)
	}
	if pierce == 0 || heal == 0 {
		t.Fatalf("shipped monsters carry %d party-attack and %d ally-heal specials, want both kinds", pierce, heal)
	}

	wmSave := world.NewWorldManager(cfg)
	wmSave.LoadedMaps = map[string]*world.World3D{"forest": wSave}
	wmSave.CurrentMapKey = "forest"
	gSave := newTestGame(cfg, wSave)
	save := gSave.buildSave(wmSave)

	wLoad := newTestWorld(cfg)
	wmLoad := world.NewWorldManager(cfg)
	wmLoad.LoadedMaps = map[string]*world.World3D{"forest": wLoad}
	wmLoad.CurrentMapKey = "forest"
	gLoad := newTestGame(cfg, wLoad)
	if err := gLoad.applySave(wmLoad, &save); err != nil {
		t.Fatalf("apply save: %v", err)
	}

	for _, m := range wLoad.Monsters {
		w, ok := want[m.Key]
		if !ok {
			continue
		}
		if got := read(m); !reflect.DeepEqual(got, w) {
			t.Errorf("%s specials after load = %+v, want the YAML %+v", m.Key, got, w)
		}
		delete(want, m.Key)
	}
	for key := range want {
		t.Errorf("%s missing after load", key)
	}
}

// The entry menu loads saves from the DRAW pass, where the camera angle is
// swapped to the eased display angle for rendering. The end-of-draw restore
// must not clobber the facing a mid-draw load just applied, and the load must
// snap the rendered view too (no easing from the pre-load heading).
func TestSaveLoad_FacingSurvivesDrawTimeLoad(t *testing.T) {
	cfg := loadTestConfig(t)

	wm := world.NewWorldManager(cfg)
	w := newTestWorld(cfg)
	wm.LoadedMaps = map[string]*world.World3D{"forest": w}
	wm.CurrentMapKey = "forest"

	oldWorldManager := world.GlobalWorldManager
	world.GlobalWorldManager = wm
	defer func() { world.GlobalWorldManager = oldWorldManager }()

	saved := newTestGame(cfg, w)
	saved.camera.Angle = 2.5
	save := saved.buildSave(wm)

	// Cold boot: the fresh game faces the default heading with a stale glide.
	g := newTestGame(cfg, w)
	g.camera.Angle = 0
	g.viewAngleRender = 0
	g.viewTurnFramesLeft = 3
	g.turnBasedMode = true

	restore := g.beginRenderCameraSwap(time.Now())
	if err := g.applySave(wm, &save); err != nil {
		t.Fatalf("apply save: %v", err)
	}
	restore()

	if g.camera.Angle != 2.5 {
		t.Fatalf("camera.Angle after draw-time load = %v, want the saved 2.5", g.camera.Angle)
	}
	if g.viewAngleRender != 2.5 || g.viewTurnFramesLeft != 0 {
		t.Fatalf("load must snap the rendered view: render=%v framesLeft=%d, want 2.5/0", g.viewAngleRender, g.viewTurnFramesLeft)
	}
}

// Without a mid-draw camera write the swap still restores the logical angle.
func TestBeginRenderCameraSwap_RestoresLogicalTurnAngle(t *testing.T) {
	cfg := loadTestConfig(t)
	g := newTestGame(cfg, newTestWorld(cfg))
	g.camera.Angle = 1.0
	g.viewAngleRender = 0.5 // mid-glide display angle
	g.turnBasedMode = true

	restore := g.beginRenderCameraSwap(time.Now())
	if g.camera.Angle != 0.5 {
		t.Fatalf("draw must render at the display angle, got %v", g.camera.Angle)
	}
	restore()
	if g.camera.Angle != 1.0 {
		t.Fatalf("restore must return the logical angle, got %v", g.camera.Angle)
	}
}

// The monster-ID uniqueness invariant: an ID enters the world either fresh
// from the random generator or adopted from a save; after applySave every
// monster on every loaded map carries a world-unique, non-empty ID. Duplicate
// saved IDs exist in the wild (fossils of the old per-process counter, which
// let a fresh session re-issue restored IDs and made the dead-ID sweep delete
// ID-twins - the vanished-warlord bug), so the loader must self-heal them.
func TestApplySaveEnforcesMonsterIDUniqueness(t *testing.T) {
	cfg := loadTestConfig(t)
	// This test isolates monster-ID migrations from new content recruitment.
	cfg.Characters.TavernRecruits = nil
	type savedMob struct {
		mapKey string
		id     string
	}
	tests := []struct {
		name        string
		mobs        []savedMob
		wantAdopted []string
		wantResave  bool
	}{
		{
			name:        "unique saved ids are adopted verbatim",
			mobs:        []savedMob{{"japanese_castle", "monster_710"}, {"japanese_castle", "monster_717"}},
			wantAdopted: []string{"monster_710", "monster_717"},
		},
		{
			// Legacy id-less saves mint fresh IDs every load by design: nothing
			// can reference an empty ID, so there is no owner to stabilize and
			// no migration write to force.
			name: "empty saved ids keep fresh distinct ids",
			mobs: []savedMob{{"japanese_castle", ""}, {"japanese_castle", ""}},
		},
		{
			name:        "duplicate saved ids on one map collapse to one adoption",
			mobs:        []savedMob{{"japanese_castle", "monster_717"}, {"japanese_castle", "monster_717"}},
			wantAdopted: []string{"monster_717"},
			wantResave:  true,
		},
		{
			name:        "duplicate saved ids across maps stay unique world-wide",
			mobs:        []savedMob{{"japanese_castle", "monster_717"}, {"forest", "monster_717"}, {"forest", "monster_717"}},
			wantAdopted: []string{"monster_717"},
			wantResave:  true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			gSave := newTestGame(cfg, newTestWorld(cfg))
			wmSave := world.NewWorldManager(cfg)
			wmSave.LoadedMaps = map[string]*world.World3D{
				"japanese_castle": gSave.world,
				"forest":          newTestWorld(cfg),
			}
			wmSave.CurrentMapKey = "japanese_castle"
			save := gSave.buildSave(wmSave)
			save.MapKey = "japanese_castle"
			// loadNeedsResave is a shared latch over every load-time migration;
			// an empty roster keeps the party migrations (class kits, racial
			// traits, item instance ids) out of the picture so the clean rows
			// prove the duplicate-ID heal ALONE never requests the write.
			save.Party.Members = nil
			save.Party.Reserve = nil
			save.Party.Captive = nil
			save.Party.Inventory = nil
			save.MapMonsters = map[string][]MonsterSave{}
			for _, mob := range tt.mobs {
				save.MapMonsters[mob.mapKey] = append(save.MapMonsters[mob.mapKey], MonsterSave{
					Key: "wolf", ID: mob.id, X: 96, Y: 96, HitPoints: 10,
				})
			}

			wLoad := newTestWorld(cfg)
			wmLoad := world.NewWorldManager(cfg)
			wmLoad.LoadedMaps = map[string]*world.World3D{
				"japanese_castle": wLoad,
				"forest":          newTestWorld(cfg),
			}
			wmLoad.CurrentMapKey = "japanese_castle"
			gLoad := newTestGame(cfg, wLoad)
			if err := gLoad.applySave(wmLoad, &save); err != nil {
				t.Fatalf("apply save: %v", err)
			}

			seen := map[string]string{}
			total := 0
			for mapKey, w := range wmLoad.LoadedMaps {
				for _, m := range w.Monsters {
					total++
					if m.ID == "" {
						t.Fatalf("restored monster on %s has an empty ID", mapKey)
					}
					if prev, dup := seen[m.ID]; dup {
						t.Fatalf("duplicate monster ID %q on %s and %s", m.ID, prev, mapKey)
					}
					seen[m.ID] = mapKey
				}
			}
			if total != len(tt.mobs) {
				t.Fatalf("restored %d monsters, want %d", total, len(tt.mobs))
			}
			for _, id := range tt.wantAdopted {
				if _, ok := seen[id]; !ok {
					t.Fatalf("saved ID %q was not adopted (SummonedBy links would break)", id)
				}
			}
			// A healed duplicate must trigger the one-time migration resave:
			// LoadedMaps iterates in random map order, so an unpersisted heal
			// could crown a different duplicate-ID owner on every load.
			if gLoad.loadNeedsResave != tt.wantResave {
				t.Fatalf("loadNeedsResave = %v, want %v", gLoad.loadNeedsResave, tt.wantResave)
			}
		})
	}
}

// Renames, classification and prices must reach every physical ownership path
// without changing counts, identity, equipped slots or purchased stock.
func TestSaveLoadItemCatalogRevisions(t *testing.T) {
	g, _ := summonTileWorld(t)
	cfg := g.config
	storage.SetDataRootForTesting(t.TempDir())
	t.Cleanup(func() { storage.SetDataRootForTesting("") })
	w := g.world
	wm := world.NewWorldManager(cfg)
	wm.CurrentMapKey = "forest"
	wm.LoadedMaps = map[string]*world.World3D{"forest": w}
	setTestWorldManager(t, wm)
	active := character.CreateCharacter("Active", character.ClassCleric, cfg)
	reserve := character.CreateCharacter("Reserve", character.ClassCleric, cfg)
	captive := character.CreateCharacter("Captive", character.ClassCleric, cfg)
	for _, member := range []*character.MMCharacter{active, reserve, captive} {
		member.Skills[character.SkillLeather] = &character.Skill{Mastery: character.SkillMastery(1)}
	}
	g.party = &character.Party{Members: []*character.MMCharacter{active}, Reserve: []*character.MMCharacter{reserve}, Captive: []*character.MMCharacter{captive}}
	cases := []struct {
		key, oldName        string
		oldType             items.ItemType
		oldCategory         string
		oldValue, wantValue int
		slot                items.EquipSlot
	}{
		{"padded_greaves", "Padded Greaves", items.ItemArmor, "leather", 240, 240, items.SlotOffHand},
		{"solstice_heatshield_mantle", "Heatshield Mantle", items.ItemArmor, "cloth", 2200, 2200, items.SlotCloak},
		{"wolf_pelt", "Wolf Pelt", items.ItemTrinket, "", 12, 35, items.SlotMainHand},
	}
	chest := &stash.Stash{}
	bag := GroundContainer{Kind: ContainerKindLootBag, ID: "catalog-revision", MapKey: "forest", X: 96, Y: 96}
	expected := map[uint64]items.Item{}
	for i, tc := range cases {
		fresh := items.CreateItemFromYAML(tc.key)
		legacy := func() items.Item {
			it := items.CreateItemFromYAML(tc.key)
			it.Name, it.Type, it.ArmorCategory = tc.oldName, tc.oldType, tc.oldCategory
			it.Attributes["value"] = tc.oldValue
			it.Attributes["resist_fire"] = 77 // since taken off the item
			if it.Stackable() {
				it.Quantity = 4
			}
			items.EnsureInstanceID(&it)
			want := fresh
			want.InstanceID = it.InstanceID
			want.Quantity = it.Quantity
			expected[it.InstanceID] = want
			return it
		}
		g.party.Inventory = append(g.party.Inventory, legacy())
		for _, member := range []*character.MMCharacter{active, reserve, captive} {
			member.Inventory = append(member.Inventory, legacy())
			if fresh.Type != items.ItemTrinket {
				member.Equipment[tc.slot] = legacy()
			}
		}
		bag.Items = append(bag.Items, legacy())
		chest.Slots[i] = legacy()
	}
	g.groundContainers = []GroundContainer{bag}
	if err := stash.Save(chest); err != nil {
		t.Fatal(err)
	}
	arm := items.CreateItemFromYAML("padded_greaves")
	w.NPCs = []*character.NPC{{Name: "Merchant", X: 96, Y: 96, RenderCategory: "npc", MerchantStock: []*character.MerchantStockItem{
		{Item: arm, Quantity: 3}, {Item: arm, Quantity: 3},
	}}}
	save := g.buildSave(wm)
	save.NPCStates[0].Stock = []NPCStockSave{{Name: "Padded Greaves", Quantity: 0}, {Name: "Padded Armguard", Quantity: 1}}
	data, err := json.Marshal(save)
	if err != nil {
		t.Fatal(err)
	}
	var decoded GameSave
	if err := json.Unmarshal(data, &decoded); err != nil {
		t.Fatal(err)
	}
	g.stash = nil
	if err := g.applySave(wm, &decoded); err != nil {
		t.Fatal(err)
	}
	check := func(where string, it items.Item) {
		t.Helper()
		want, ok := expected[it.InstanceID]
		if !ok {
			t.Fatalf("%s: lost instance identity %d", where, it.InstanceID)
		}
		if it.Name != want.Name || it.Type != want.Type || it.ArmorCategory != want.ArmorCategory || it.Count() != want.Count() || !maps.Equal(it.Attributes, want.Attributes) {
			t.Fatalf("%s: restored %+v, want %+v", where, it, want)
		}
	}
	for i, tc := range cases {
		if g.party.Inventory[i].Attributes["value"] != tc.wantValue {
			t.Fatalf("%s: authored resale mismatch", tc.key)
		}
		check("shared", g.party.Inventory[i])
		check("ground", g.groundContainers[0].Items[i])
		check("stash", g.stash.Slots[i])
		for _, member := range []*character.MMCharacter{g.party.Members[0], g.party.Reserve[0], g.party.Captive[0]} {
			check(member.Name+" inventory", member.Inventory[i])
			if tc.oldType == items.ItemArmor {
				it := member.Equipment[tc.slot]
				check(member.Name+" equipment", it)
				if !member.ItemFitsSlot(it, tc.slot) {
					t.Fatalf("%s no longer fits its slot", tc.key)
				}
			}
		}
	}
	if arm.Name != "Padded Armguard" || w.NPCs[0].MerchantStock[0].Quantity != 0 || w.NPCs[0].MerchantStock[1].Quantity != 1 {
		t.Fatal("rename lost sold-out or duplicate-name merchant stock")
	}
}

// A renamed monster or card still loads from a save written under its former
// key: the Medusa became the Jellyfish (legacy_keys on both definitions).
func TestSaveLoad_RenamedKeysMigrate(t *testing.T) {
	cfg := loadTestConfig(t)
	wSave := newTestWorld(cfg)
	wSave.Monsters = append(wSave.Monsters, monster.NewMonster3DFromConfig(64, 64, "jellyfish", cfg), monster.NewMonster3DFromConfig(128, 64, "jellyfish", cfg))
	wmSave := world.NewWorldManager(cfg)
	wmSave.LoadedMaps = map[string]*world.World3D{"forest": wSave}
	wmSave.CurrentMapKey = "forest"
	save := newTestGame(cfg, wSave).buildSave(wmSave)
	// One keyed save under the old key, one name-only legacy save.
	rename := func(list []MonsterSave) {
		for i := range list {
			if list[i].Key == "jellyfish" {
				list[i].Key, list[i].Name = "medusa", "Medusa"
				if list[i].X > 100 {
					list[i].Key = ""
				}
			}
		}
	}
	rename(save.Monsters)
	for _, list := range save.MapMonsters {
		rename(list)
	}
	save.Party.CardCollection = []string{"medusa_card"}
	save.Party.CardCollectionItems = nil

	wLoad := newTestWorld(cfg)
	wmLoad := world.NewWorldManager(cfg)
	wmLoad.LoadedMaps = map[string]*world.World3D{"forest": wLoad}
	wmLoad.CurrentMapKey = "forest"
	gLoad := newTestGame(cfg, wLoad)
	if err := gLoad.applySave(wmLoad, &save); err != nil {
		t.Fatalf("apply save: %v", err)
	}
	restored := 0
	for _, m := range wLoad.Monsters {
		if m.Key == "jellyfish" {
			restored++
		}
	}
	if restored != 2 {
		t.Fatalf("old-key and old-name monsters restored %d times, want both as jellyfish", restored)
	}
	if gLoad.cardSlots[0].key != "jellyfish_card" {
		t.Fatalf("old-key card slot = %q, want jellyfish_card", gLoad.cardSlots[0].key)
	}
}

// A saved NPC is found again by its npcs.yaml key and spot, so renaming it in
// content keeps its state; a save from before keys were saved still matches
// by name; another NPC on the same spot is not taken for it.
func TestNPCStateFollowsKeyAcrossARename(t *testing.T) {
	for _, tc := range []struct {
		name      string
		save      NPCSave
		renamed   bool
		wantState bool
	}{
		{"keyed save, renamed in content", NPCSave{Key: "old_well", Name: "Old Well"}, true, true},
		{"keyed save, another key on the spot", NPCSave{Key: "other_npc", Name: "Old Well"}, false, false},
		{"legacy save by name", NPCSave{Name: "Old Well"}, false, true},
		{"legacy save, renamed in content", NPCSave{Name: "Old Well"}, true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := loadTestConfig(t)
			w := newTestWorld(cfg)
			npc := &character.NPC{Key: "old_well", Name: "Old Well", X: 96, Y: 160}
			if tc.renamed {
				npc.Name = "Mossy Well"
			}
			w.NPCs = []*character.NPC{npc}
			g := newTestGame(cfg, w)
			wm := &world.WorldManager{LoadedMaps: map[string]*world.World3D{"forest": w}}
			ns := tc.save
			ns.MapKey, ns.X, ns.Y, ns.Visited = "forest", npc.X, npc.Y, true
			g.restoreSavedNPCs(wm, &GameSave{NPCStates: []NPCSave{ns}})
			if npc.Visited != tc.wantState {
				t.Fatalf("visited=%v, want %v", npc.Visited, tc.wantState)
			}
		})
	}
}
