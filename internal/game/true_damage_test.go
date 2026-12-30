package game

import (
	"testing"

	"ugataima/internal/character"
	"ugataima/internal/config"
	damagecalc "ugataima/internal/damage"
	"ugataima/internal/items"
	monsterPkg "ugataima/internal/monster"
	"ugataima/internal/spells"
)

// cardItemDef is an authored card's definition; a missing card fails the test.
func cardItemDef(t *testing.T, key string) *config.ItemDefinitionConfig {
	t.Helper()
	def, ok := config.GetItemDefinition(key)
	if !ok || def == nil {
		t.Fatalf("card %s missing from items.yaml", key)
	}
	return def
}

func isolateTrueDamageMember(member *character.MMCharacter, resist int) {
	member.Equipment = map[items.EquipSlot]items.Item{}
	member.Skills = map[character.SkillType]*character.Skill{}
	member.Luck = 0
	if resist != 0 {
		member.Equipment[items.SlotRing1] = items.Item{
			Attributes: map[string]int{"resist_physical": resist},
		}
	}
}

// noPartyDodge zeroes the party's Perfect Dodge (luck is its only source on a
// fresh test party), so a test's monster hits land with their riders.
func noPartyDodge(t *testing.T, cs *CombatSystem) {
	t.Helper()
	for _, m := range cs.game.party.Members {
		m.Luck = 0
		if chance := cs.PerfectDodgeChance(m); chance != 0 {
			t.Fatalf("fixture: %s keeps %d%% perfect dodge", m.Name, chance)
		}
	}
}

func TestPartyMitigation_ResistanceAppliesToBothFlatOnlyToNormal(t *testing.T) {
	cs := newTestCombatSystemWithConfig(t)
	member := cs.game.party.Members[0]
	isolateTrueDamageMember(member, 50)
	cs.game.combatBuffs = []TimedCombatBuff{{InReduce: 10}}

	got := cs.mitigateCharacterDamageParts(
		damagecalc.Parts{Normal: 100, True: 40},
		monsterPkg.DamagePhysical.String(),
		member,
		false,
	)
	want := damagecalc.Parts{Normal: 40, True: 20}
	if got != want {
		t.Fatalf("mitigated parts = %+v, want %+v", got, want)
	}

	isolateTrueDamageMember(member, 100)
	got = cs.mitigateCharacterDamageParts(
		damagecalc.Parts{True: 40},
		monsterPkg.DamagePhysical.String(),
		member,
		false,
	)
	if got.Total() != 0 {
		t.Fatalf("100%% resistance left true damage %+v, want zero", got)
	}
}

// A hazard of two schools is one hit: each share meets its own resistance,
// and the flat defenses answer the whole hit once.
func TestPartyMitigation_TwoSchoolHitTakesFlatOnce(t *testing.T) {
	for _, tc := range []struct {
		name, second string
		flat, want   int
	}{
		{"one school", "", 10, 90},
		{"two schools", "air", 10, 90},
		{"flat beyond one share", "air", 60, 40},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cs := newTestCombatSystemWithConfig(t)
			g := cs.game
			ch := g.party.Members[0]
			isolateTrueDamageMember(ch, 0)
			ch.HitPoints, ch.MaxHitPoints = 1000, 1000
			g.party.Members = []*character.MMCharacter{ch}
			g.cardSlots = [MaxCardSlots]cardSlot{}
			g.combatBuffs = []TimedCombatBuff{{InReduce: tc.flat}}
			if ac := cs.CalculateTotalArmorClass(ch); ac != 0 {
				t.Fatalf("fixture: hero keeps %d AC", ac)
			}
			for _, school := range []string{"fire", "air"} {
				if r := g.schoolResistPct(ch, school); r != 0 {
					t.Fatalf("fixture: hero resists %s by %d%%", school, r)
				}
			}
			g.damageEnvironment(config.EnvironmentEffect{Name: "Plate row", Damage: 100, School: "fire", SecondarySchool: tc.second}, 1)
			if lost := 1000 - ch.HitPoints; lost != tc.want {
				t.Fatalf("hero lost %d HP, want %d", lost, tc.want)
			}
		})
	}
}

func TestPartyMitigation_StoneSkinSchools(t *testing.T) {
	g := advancedSupportGame(t, false)
	ch := g.party.Members[0]
	g.party.Members = g.party.Members[:1]
	for _, id := range []string{"shield", "day_of_the_gods", "stone_skin"} {
		castAdvancedSupport(t, g, id, int(character.MasteryGrandMaster), nil)
	}
	m := mkTestMonster("Archer", 1000)
	for _, restored := range []bool{false, true} {
		if restored {
			g.combatBuffs = restoreCombatBuffs(buildCombatBuffSaves(g.combatBuffs))
		}
		for _, school := range damagecalc.Types() {
			hit := hitFromMonster(m, 100, school.String(), false, 0, false, false)
			hit.Projectile = true
			ch.HitPoints = ch.MaxHitPoints
			g.combat.monsterHitCharacter(m, ch, m.Name, hit)
			want := 49 // 100 through GM Shield, then GM Day of the Gods
			if school == damagecalc.Physical || school == damagecalc.Body {
				want -= 10
			}
			if got := ch.MaxHitPoints - ch.HitPoints; got != want {
				t.Errorf("restored=%v, %s shot dealt %d, want %d", restored, school, got, want)
			}
		}
	}
}

func TestPartyMitigation_StoneSkinMixedHit(t *testing.T) {
	g := advancedSupportGame(t, false)
	ch := g.party.Members[0]
	g.party.Members = g.party.Members[:1]
	castAdvancedSupport(t, g, "stone_skin", 0, nil)
	castAdvancedSupport(t, g, "hour_of_power", 0, nil)
	physical := schoolParts{"physical", damagecalc.Parts{Normal: 2, True: 5}}
	fire := schoolParts{"fire", damagecalc.Parts{Normal: 20}}
	body := schoolParts{"body", damagecalc.Parts{Normal: 20}}
	for _, tc := range []struct {
		name          string
		first, second schoolParts
		want          int
	}{
		{"restricted first", physical, fire, 24}, // 2 absorbed, fire loses 1, true passes
		{"restricted last", fire, physical, 24},
		{"both eligible", physical, body, 22}, // 27 - 4 once - 1 once
		{"body", body, fire, 35},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ch.HitPoints = ch.MaxHitPoints
			got, _ := g.combat.damagePartyMemberSchools(0, ch, []schoolParts{tc.first, tc.second}, false, nil)
			if got != tc.want || ch.MaxHitPoints-ch.HitPoints != tc.want {
				t.Fatalf("resolved %d, lost %d HP, want %d", got, ch.MaxHitPoints-ch.HitPoints, tc.want)
			}
		})
	}
}

// An area event strikes each hero once: a protector that a Sacrifice share
// felled earlier in the same event is not struck again at its turn.
func TestAreaHitSkipsHeroFelledEarlierInIt(t *testing.T) {
	cs := newTestCombatSystemWithConfig(t)
	g := cs.game
	victim := g.party.Members[0]
	isolateTrueDamageMember(victim, 0)
	victim.HitPoints, victim.MaxHitPoints = 1000, 1000
	protector := character.CreateCharacter("Protector", character.ClassPaladin, g.config)
	protector.Skills[character.SkillSacrifice].Mastery = character.MasteryGrandMaster
	protector.HitPoints, protector.MaxHitPoints = 1, 1000
	g.party.Members = []*character.MMCharacter{victim, protector}
	g.cardSlots = [MaxCardSlots]cardSlot{}
	g.damageEnvironment(config.EnvironmentEffect{Name: "Hot ground", Damage: 100, School: "fire"}, 1)
	if victim.HitPoints == 1000 {
		t.Fatal("fixture: the hazard missed the first hero")
	}
	if n := countCombatLog(g, "Protector falls unconscious"); n != 1 || protector.HitPoints != 0 {
		t.Fatalf("protector fell %d times (HP %d), want once", n, protector.HitPoints)
	}
}

func TestMonsterResistancePierce(t *testing.T) {
	factory := newTestCombatFactory(t)
	previous := monsterPkg.MonsterConfig
	t.Cleanup(func() { monsterPkg.MonsterConfig = previous })
	loadTestMonsters(t, config.GlobalConfig)

	// Hit a capped hero with each shipped boss and each dragon's own breath.
	// Ordinary dragons remain a control even though they share the ability.
	for _, key := range catalogMonsterKeys() {
		def := monsterPkg.MonsterConfig.Monsters[key]
		elder := false
		switch key {
		case "elder_dragon", "elder_dragon_red", "elder_dragon_green", "elder_dragon_gold":
			elder = true
		}
		if !def.Boss && !elder && def.Abilities.PartyAttackByKey("dragon_breath") == nil {
			continue
		}
		t.Run(key, func(t *testing.T) {
			cs := factory(t)
			g := cs.game
			g.party.Members = g.party.Members[:1]
			hero := g.party.Members[0]
			isolateTrueDamageMember(hero, 170)
			hero.HitPoints, hero.MaxHitPoints = 500, 500
			m := monsterPkg.NewMonster3DFromConfig(64, 64, key, g.config)
			want := 0
			if def.Boss || elder {
				want = 33
			}
			if breath := m.Abilities.PartyAttackByKey("dragon_breath"); breath != nil {
				m.DamageMin, m.DamageMax, m.TrueDamage = 100, 100, 0
				hero.Equipment[items.SlotRing1] = items.Item{Attributes: map[string]int{"resist_" + breath.School.String(): 135}}
				cs.landPartyAttack(m, breath, g.party.Members)
			} else {
				cs.monsterHitCharacter(m, hero, m.Name, monsterCharacterHit{
					Parts: damagecalc.Parts{Normal: 100}, DamageType: "physical", Melee: true, NoRiders: true,
				})
			}
			if got := 500 - hero.HitPoints; got != want {
				t.Fatalf("100 damage against capped resistance dealt %d, want %d", got, want)
			}
		})
	}

	for _, tc := range []struct {
		name         string
		resist, want int
	}{
		{"projectile", 50, 67}, // floor(50 * 0.67) = 33 resistance
		{"vulnerability", -20, 120},
		{"no resistance", 0, 100},
		{"true through dodge", 100, 33},
		{"monster field", 135, 33},
		{"terrain", 135, 0},
		{"summon", 100, 33},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cs := factory(t)
			g := cs.game
			g.party.Members = g.party.Members[:1]
			h := g.party.Members[0]
			isolateTrueDamageMember(h, tc.resist)
			h.HitPoints, h.MaxHitPoints = 500, 500
			m := monsterPkg.NewMonster3DFromConfig(64, 64, "old_tally", g.config)
			hit := monsterCharacterHit{Parts: damagecalc.Parts{Normal: 100}, DamageType: "physical", NoRiders: true}
			hp := &h.HitPoints
			switch tc.name {
			case "monster field":
				g.burnTelegraphFieldParty(m, m.Name, hit.DamageType, hit.Parts)
			case "terrain":
				g.damageEnvironment(config.EnvironmentEffect{School: hit.DamageType, Damage: hit.Parts.Normal}, 1)
			case "summon":
				foe := mkTestMonster("Summon", 500)
				foe.Bound = true
				foe.Resistances[monsterPkg.DamagePhysical] = tc.resist
				cs.strikeMonsterFor(m, foe, hit, nil, false)
				hp = &foe.HitPoints
			default:
				if tc.name == "true through dodge" {
					h.Luck = 100 * LuckToDodgeDivisor
					hit.Parts.True = 100
				}
				hit.Projectile = true
				cs.applyMonsterProjectileDamage(m, m.Name, hit)
			}
			if got := 500 - *hp; got != tc.want {
				t.Fatalf("damage at %d%% resistance = %d, want %d", tc.resist, got, tc.want)
			}
		})
	}
}

func TestMonsterResistancePierceAfterLoad(t *testing.T) {
	previous := monsterPkg.MonsterConfig
	t.Cleanup(func() { monsterPkg.MonsterConfig = previous })
	cfg := loadTestConfig(t)
	g := newTestGame(cfg, newTestWorld(cfg))
	g.world.Monsters = []*monsterPkg.Monster3D{monsterPkg.NewMonster3DFromConfig(32, 32, "elder_dragon", cfg)}
	// The current catalog, not a saved pierce value, governs both modes.
	dragon := monsterPkg.MonsterConfig.Monsters["elder_dragon"]
	dragon.Abilities.ResistPierce.Percent = 50
	monsterPkg.MonsterConfig.Monsters["elder_dragon"] = dragon
	g = reloadIntoFreshGame(t, g, "forest", newTestWorld(cfg), nil)
	if len(g.world.Monsters) != 1 || g.world.Monsters[0].Key != "elder_dragon" {
		t.Fatal("lost the Elder Dragon on load")
	}
	g.combat = NewCombatSystem(g)
	m := g.world.Monsters[0]
	h := g.party.Members[0]
	isolateTrueDamageMember(h, 135)
	h.HitPoints, h.MaxHitPoints = 500, 500
	for _, tb := range []bool{false, true, false} {
		if g.turnBasedMode != tb {
			g.ToggleTurnBasedMode()
		}
		before := h.HitPoints
		g.combat.monsterHitCharacter(m, h, m.Name, monsterCharacterHit{
			Parts: damagecalc.Parts{Normal: 100}, DamageType: "physical", Melee: true, NoRiders: true,
		})
		if got := before - h.HitPoints; got != 50 || g.turnBasedMode != tb {
			t.Fatalf("after load: TB=%t, damage=%d, want TB=%t, damage=50", g.turnBasedMode, got, tb)
		}
	}
}

func TestMonsterTrueDamage_LandsThroughPartyDodgeButUsesResistance(t *testing.T) {
	cs := newTestCombatSystemWithConfig(t)
	member := cs.game.party.Members[0]
	isolateTrueDamageMember(member, 50)
	member.Luck = 100 * LuckToDodgeDivisor
	member.HitPoints, member.MaxHitPoints = 200, 200
	attacker := mkTestMonster("True Striker", 500)
	cs.game.cardSlots = [MaxCardSlots]cardSlot{}
	cs.game.cardSlots[0].key = "vengeful_ningyo_card"
	thornsPct := cardItemDef(t, "vengeful_ningyo_card").CardThornsPct

	cs.monsterHitCharacter(attacker, member, attacker.Name, monsterCharacterHit{
		Parts:      damagecalc.Parts{Normal: 100, True: 20},
		DamageType: monsterPkg.DamagePhysical.String(),
	})

	received := 20 * (100 - 50) / 100
	if got := 200 - member.HitPoints; got != received {
		t.Fatalf("damage through 100%% dodge = %d, want %d resistance-reduced true damage", got, received)
	}
	reflected := received * thornsPct / 100
	if reflected <= 0 {
		t.Fatalf("fixture reflects nothing at %d%% thorns", thornsPct)
	}
	if got := 500 - attacker.HitPoints; got != reflected {
		t.Fatalf("thorns reflected %d from true damage through dodge, want %d", got, reflected)
	}
}

func TestPartyCardTrueDamage_DodgeResistanceAndMeleeMultiplier(t *testing.T) {
	cs := newTestCombatSystemWithConfig(t)
	g := cs.game
	attacker := g.party.Members[g.selectedChar]
	isolateTrueDamageMember(attacker, 0)
	g.cardSlots = [MaxCardSlots]cardSlot{}
	g.cardSlots[0].key = "samurai_card"               // flat melee true
	g.cardSlots[1].key = "masked_serpent_dancer_card" // +% normal melee
	trueDmg := cardItemDef(t, "samurai_card").CardMeleeTrueDmg
	meleePct := cardItemDef(t, "masked_serpent_dancer_card").CardMeleeDmgPct
	maul := lookupWeaponConfig(testWeapon("Idol-Breaker, the Warlord's Maul"))
	if maul == nil || maul.TrueDamagePct != 0 {
		t.Fatal("fixture weapon missing or carries its own true damage")
	}

	target := mkTestMonster("Target", 1000)
	cs.ApplyDamageToMonster(target, 100, testWeapon(maul.Name), false)
	if got, want := 1000-target.HitPoints, 100*(100+meleePct)/100+trueDmg; got != want {
		t.Fatalf("100 normal with +%d%% normal and +%d true dealt %d, want %d", meleePct, trueDmg, got, want)
	}

	g.cardSlots[1] = cardSlot{}
	dodger := mkTestMonster("Dodger", 100)
	dodger.PerfectDodge = 100
	dodger.Resistances[monsterPkg.DamagePhysical] = 50
	cs.ApplyDamageToMonster(dodger, 100, testWeapon(maul.Name), false)
	if got, want := 100-dodger.HitPoints, trueDmg*(100-50)/100; got != want {
		t.Fatalf("card true through dodge dealt %d, want %d after physical resistance", got, want)
	}
}

// Broodspike turns a third of each hit into true damage: the cut moves damage
// without adding any, it is taken after flat damage buffs, and the share
// ignores armor and a Perfect Dodge but still meets resistance. A plain spear dealing the
// remaining normal part is the control that measures armor and resistance; a
// champion wielding Broodspike makes the same cut.
func TestBroodspikeTurnsAShareOfEachHitIntoTrueDamage(t *testing.T) {
	cs := newTestCombatSystemWithConfig(t)
	attacker := cs.game.party.Members[cs.game.selectedChar]
	isolateTrueDamageMember(attacker, 0)
	cs.game.cardSlots = [MaxCardSlots]cardSlot{}
	brood, plain := lookupWeaponConfig(testWeapon("Broodspike")), lookupWeaponConfig(testWeapon("Tarn Trident"))
	if brood == nil || plain == nil || brood.TrueDamagePct != 33 || plain.TrueDamagePct != 0 {
		t.Fatal("fixture: Broodspike must cut 33% and the control spear nothing")
	}
	hit := func(weapon string, normal int, setup func(*monsterPkg.Monster3D)) int {
		m := mkTestMonster("Target", 10000)
		setup(m)
		cs.ApplyDamageToMonster(m, normal, testWeapon(weapon), false)
		return 10000 - m.HitPoints
	}
	// A flat +60 outgoing buff joins the hit before the cut: a third of 360.
	buffed := func() int {
		cs.game.combatBuffs = []TimedCombatBuff{{OutBonus: 60}}
		defer func() { cs.game.combatBuffs = nil }()
		m := mkTestMonster("Target", 10000)
		m.PerfectDodge = 100
		cs.ApplyDamageToMonster(m, 300, testWeapon(brood.Name), false)
		return 10000 - m.HitPoints
	}
	bare := func(*monsterPkg.Monster3D) {}
	armored := func(m *monsterPkg.Monster3D) { m.ArmorClass = 60 }
	dodger := func(m *monsterPkg.Monster3D) { m.PerfectDodge = 100 }
	resists := func(m *monsterPkg.Monster3D) { m.Resistances[monsterPkg.DamagePhysical] = 50 }

	for _, tc := range []struct {
		name string
		got  int
		want int
	}{
		{"bare target", hit(brood.Name, 300, bare), 300},
		{"armor spares the share", hit(brood.Name, 300, armored), hit(plain.Name, 201, armored) + 99},
		{"the share lands through a dodge", hit(brood.Name, 300, dodger), 99},
		{"the share is cut after flat buffs", buffed(), 360 * 33 / 100},
		{"resistance meets the share", hit(brood.Name, 300, resists), hit(plain.Name, 201, resists) + 99*(100-50)/100},
	} {
		if tc.got != tc.want {
			t.Errorf("%s: dealt %d, want %d", tc.name, tc.got, tc.want)
		}
	}

	champion := mkTestMonster("Champion", 1000)
	champion.TrueDamage = 4
	parts := championMeleeHit(champion, brood, 300).Parts
	if parts.Normal != 201 || parts.True != 4+99 {
		t.Fatalf("champion Broodspike hit = %d normal + %d true, want 201 + %d", parts.Normal, parts.True, 4+99)
	}
}

func TestPartyWeaponMasteryTrueDamage_InheritsWeaponElement(t *testing.T) {
	cs := newTestCombatSystemWithConfig(t)
	monsterPkg.MustLoadMonsterConfig("../../assets/monsters.yaml")
	attacker := cs.game.party.Members[cs.game.selectedChar]
	isolateTrueDamageMember(attacker, 0)
	attacker.Skills[character.SkillMace] = &character.Skill{Mastery: character.MasteryGrandMaster}
	cs.game.cardSlots = [MaxCardSlots]cardSlot{}
	weapon := lookupWeaponConfig(testWeapon("Holy Mace"))
	if weapon == nil {
		t.Fatal("Holy Mace definition missing")
	}
	wantTrue := int(character.MasteryGrandMaster) * int(config.Skills().WeaponMastery.TrueDamagePerTier)
	if trueDamage, _ := cs.weaponMasteryStrike(attacker, weapon); trueDamage != wantTrue {
		t.Fatalf("GM mace mastery true damage = %d, want %d", trueDamage, wantTrue)
	}

	target := mkTestMonster("Element Ward", 100)
	target.Resistances[monsterPkg.DamagePhysical] = 100
	target.Resistances[monsterPkg.DamageLight] = 50

	cs.ApplyDamageToMonster(target, 0, testWeapon("Holy Mace"), false)

	// Holy Mace makes the mastery true damage Light: physical immunity is
	// irrelevant and 50% Light resistance halves it (rounded down).
	if got, want := 100-target.HitPoints, wantTrue*(100-50)/100; got != want {
		t.Fatalf("elemental weapon true damage = %d, want %d Light damage", got, want)
	}
}

func TestPartyTrueDamage_ReachesWeaponAoeVictims(t *testing.T) {
	cs := newTestCombatSystemWithConfig(t)
	g := cs.game
	attacker := g.party.Members[g.selectedChar]
	isolateTrueDamageMember(attacker, 0)
	g.cardSlots = [MaxCardSlots]cardSlot{}
	g.cardSlots[0].key = "samurai_card"
	trueDmg := cardItemDef(t, "samurai_card").CardMeleeTrueDmg

	tile := float64(g.config.GetTileSize())
	center := mkTestMonster("Center", 1000)
	center.X, center.Y = 10*tile, 10*tile
	near := mkTestMonster("Near", 1000)
	near.X, near.Y = center.X+tile, center.Y
	near.Resistances[monsterPkg.DamagePhysical] = 50
	near.SoakDamage, near.Soak.Frames = 999, 1
	g.world.Monsters = []*monsterPkg.Monster3D{center, near}

	cs.ApplyDamageToMonster(center, 0, testWeapon("Idol-Breaker, the Warlord's Maul"), false)
	if got, want := 1000-near.HitPoints, trueDmg*(100-50)/100; got != want {
		t.Fatalf("AoE victim took %d, want %d resistance-reduced true damage through soak", got, want)
	}
}

func TestMonsterCrossfireProjectile_CarriesTrueDamage(t *testing.T) {
	cs := newTestCombatSystemWithConfig(t)
	source := mkTestMonster("Bound Archer", 100)
	source.Bound = true
	target := mkTestMonster("Target", 100)
	target.Resistances[monsterPkg.DamagePhysical] = 50
	target.SoakDamage, target.Soak.Frames = 999, 1

	bolt := &Arrow{
		ID:            "true_crossfire",
		Active:        true,
		LifeTime:      1,
		DamageType:    monsterPkg.DamagePhysical.String(),
		TrueDamage:    20,
		Owner:         ProjectileOwnerPartyAlly,
		SourceName:    source.Name,
		SourceMonster: source,
	}
	cs.resolveMonsterProjectileVsMonster(bolt, target, bolt.ID)

	if got := 100 - target.HitPoints; got != 10 {
		t.Fatalf("crossfire projectile dealt %d, want 10 resistance-reduced true damage through soak", got)
	}
}

func TestMonsterSpecialAoe_CarriesAuthoredTrueDamage(t *testing.T) {
	cs := newTestCombatSystemWithConfig(t)
	member := cs.game.party.Members[0]
	isolateTrueDamageMember(member, 0)
	member.Equipment[items.SlotRing1] = items.Item{
		Attributes: map[string]int{"resist_fire": 50},
	}
	member.HitPoints, member.MaxHitPoints = 200, 200
	cs.game.combatBuffs = []TimedCombatBuff{{InReduce: 999}}
	attacker := &monsterPkg.Monster3D{
		Name:       "Burst Caster",
		TrueDamage: 20,
	}

	castTestPartyAttack(cs, attacker, catalogPartyAttack("fireburst"), 10)
	if got := 200 - member.HitPoints; got != 10 {
		t.Fatalf("Fireburst dealt %d, want only 10 resistance-reduced true through flat ward", got)
	}
}

func TestChampionSpellUsesOnlySpellMasteryTrueDamage(t *testing.T) {
	cs := newTestCombatSystemWithConfig(t)
	primeTestChampions(t, cs.game)
	champion := monsterPkg.NewMonster3DFromConfig(64, 64, "dark_elf_sorceress", cs.game.config)
	champion.ChampionTier = "impossible"
	template := cs.game.championTemplateFor(champion)
	if template == nil {
		t.Fatal("champion template missing")
	}

	champion.TrueDamage = 99
	champion.GrazesDodge = true
	// A crit doubles BOTH damage parts (spellHitAt), so a random crit
	// turns the expected true rider into 2x and flakes this assertion. The test
	// is about WHICH riders apply, so take the roll out. Cast with an OWN COPY of
	// the template: championTemplateFor hands back the shared champion template,
	// and zeroing crit on it would leak into whatever test runs next.
	caster := *template
	caster.Luck = 0
	caster.Equipment = nil // gear luck (Sonar Pendant +5) is the last crit source
	if total := cs.totalCriticalChance(0, &caster); total != 0 {
		t.Fatalf("champion crit chance = %d%%, want 0 so the rider assertion is deterministic", total)
	}
	before := len(cs.game.magicProjectiles)
	cs.championCastSpell(champion, &caster, spells.SpellID("fireball"), monsterAttackDestination{})
	if len(cs.game.magicProjectiles) != before+1 {
		t.Fatal("champion spell did not spawn a projectile")
	}
	projectile := cs.game.magicProjectiles[len(cs.game.magicProjectiles)-1]
	tier := config.GetChampionTier("impossible")
	if tier == nil {
		t.Fatal("impossible champion tier missing")
	}
	mastery, ok := character.MasteryFromKey(tier.Mastery)
	if !ok {
		t.Fatalf("impossible tier: bad mastery %q", tier.Mastery)
	}
	wantTrue := int(mastery) * int(config.Skills().MagicMastery.EffectPerTier)
	if projectile.TrueDamage != wantTrue || projectile.GrazesDodge {
		t.Fatalf("champion spell riders: true=%d grazesDodge=%v, want spell true=%d and no dodge ignore",
			projectile.TrueDamage, projectile.GrazesDodge, wantTrue)
	}
}

// A Perfect Dodge takes the normal hit; true damage still lands, and a
// Grandmaster's hit grazes through for
// weapon_mastery.grandmaster_dodge_graze_pct of its normal damage, which
// meets the usual defenses. Riders never ride a dodged hit.
// Both directions: a GM hero against a dodging monster, and a champion's GM hit
// against a dodging hero.
func TestGrandmasterHitGrazesThroughPerfectDodge(t *testing.T) {
	const normal, trueDmg = 100, 20
	graze := normal * config.Skills().WeaponMastery.GrandmasterDodgeGrazePct / 100
	t.Run("hero hits a dodging monster", func(t *testing.T) {
		for _, tc := range []struct {
			name   string
			skill  *character.Skill
			tiers  int
			grazes bool
		}{
			{"Expert lands only true damage", expertSkill(), 1, false},
			{"Grandmaster grazes through", gmSkill(), 3, true},
		} {
			t.Run(tc.name, func(t *testing.T) {
				cs := newTestCombatSystemWithConfig(t)
				sword := lookupWeaponConfig(items.CreateWeaponFromYAML("iron_sword"))
				if sword == nil {
					t.Fatal("iron_sword config missing")
				}
				attacker := cs.game.party.Members[cs.game.selectedChar]
				isolateTrueDamageMember(attacker, 0)
				attacker.Skills[character.SkillSword] = tc.skill
				cs.game.cardSlots = [MaxCardSlots]cardSlot{}
				target := mkTestMonster("Dodger", 1000)
				target.PerfectDodge = 100
				cs.ApplyDamageToMonster(target, normal, testWeapon(sword.Name), false)
				want := tc.tiers * int(config.Skills().WeaponMastery.TrueDamagePerTier)
				if tc.grazes {
					want += graze
				}
				if got := 1000 - target.HitPoints; got != want {
					t.Fatalf("damage through the dodge = %d, want %d", got, want)
				}
			})
		}
	})
	t.Run("champion hits a dodging hero", func(t *testing.T) {
		for _, tc := range []struct {
			name         string
			grazes       bool
			armored      bool
			disintegrate float64
			want         int // -1: graze reduced by armor, true damage whole
		}{
			{"a plain hit lands only true damage", false, false, 0, trueDmg},
			{"a Grandmaster hit grazes through", true, false, 0, graze + trueDmg},
			{"armor meets the graze", true, true, 0, -1},
			{"no rider rides the graze", true, false, 1, graze + trueDmg},
		} {
			t.Run(tc.name, func(t *testing.T) {
				cs := newTestCombatSystemWithConfig(t)
				member := cs.game.party.Members[0]
				isolateTrueDamageMember(member, 0)
				if tc.armored {
					member.Skills[character.SkillLeather] = &character.Skill{Mastery: character.MasteryNovice}
					equipArmorPieces(t, member, "leather_armor")
				}
				member.Luck = 100 * LuckToDodgeDivisor
				member.HitPoints, member.MaxHitPoints = 200, 200
				cs.monsterHitCharacter(mkTestMonster("Champion", 500), member, "Champion", monsterCharacterHit{
					Parts:              damagecalc.Parts{Normal: normal, True: trueDmg},
					DamageType:         monsterPkg.DamagePhysical.String(),
					GrazesDodge:        tc.grazes,
					DisintegrateChance: tc.disintegrate,
					Melee:              true,
				})
				got := 200 - member.HitPoints
				if tc.want < 0 {
					if got <= trueDmg || got >= graze+trueDmg {
						t.Fatalf("armoured graze dealt %d, want armour to cut the %d graze but not the %d true", got, graze, trueDmg)
					}
				} else if got != tc.want {
					t.Fatalf("damage through the dodge = %d, want %d", got, tc.want)
				}
				if member.HasCondition(character.ConditionEradicated) {
					t.Fatal("a rider rode a dodged hit")
				}
			})
		}
	})
}
