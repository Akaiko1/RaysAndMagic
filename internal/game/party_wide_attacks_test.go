package game

import (
	"maps"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"testing"

	"ugataima/internal/character"
	"ugataima/internal/config"
	damagecalc "ugataima/internal/damage"
	"ugataima/internal/monster"
	"ugataima/internal/spells"

	"gopkg.in/yaml.v3"
)

func forceSpellAbsorption(t *testing.T) {
	t.Helper()
	// Load a temporary catalog for deterministic absorption, leaving the
	// original read-only values intact. A novice never absorbs.
	skills := *config.Skills()
	skills.SpellAbsorption.ChancePct = config.Tiers{0, 100, 100, 100}
	data, err := yaml.Marshal(skills)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "skills.yaml")
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	if err := config.LoadSkills(path); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := config.LoadSkills(testRepoPath(config.SkillsPath)); err != nil {
			t.Error(err)
		}
	})
}

// A hostile stun wave is one spell for the ward and one hit per hero for
// absorption, dodge and diminishing returns, whichever caster delivered it.
func TestPartyStunWaveDefenses(t *testing.T) {
	fresh := newTestCombatFactory(t)
	forceSpellAbsorption(t)

	for _, id := range []spells.SpellID{"stun", "darkness"} {
		def, err := spells.GetSpellDefinitionByID(id)
		if err != nil || def.StunDurationSeconds <= 0 {
			t.Fatalf("stun wave %s: %v", id, err)
		}
		for _, route := range []string{"champion", "book"} {
			t.Run(route+"/"+string(id), func(t *testing.T) {
				cs := fresh(t)
				g := cs.game
				fillTestParty(t, g)
				noPartyDodge(t, cs)
				party := g.party.Members
				party[0].Luck = 100 * LuckToDodgeDivisor
				party[1].Skills[character.SkillSpellAbsorption] = &character.Skill{Mastery: character.MasteryGrandMaster}
				party[2].StunDRStacks = len(config.Status("stun").RepeatPercents) - 1
				m := mkTestMonster("Caster", 1000)
				m.X, m.Y = g.camera.X+def.StunRadiusTiles*float64(g.config.GetTileSize()), g.camera.Y
				m.TrueDamage, m.Abilities.Poison.Chance, m.Abilities.Poison.DurationSeconds = 100, 1, 6
				caster := character.CreateCharacter("Caster", character.ClassDruid, g.config)
				cast := func() {
					t.Helper()
					if route == "champion" {
						cs.championCastSpell(m, caster, id, monsterAttackDestination{})
					} else if !cs.castBookSpell(m, monster.BookSpell{Spell: string(id)}) {
						t.Fatal("book did not cast")
					}
				}
				g.combatBuffs = []TimedCombatBuff{{ID: "protection_from_magic", Clock: framesClock(1000), Charges: 1}}
				if route == "champion" {
					m.X++ // just beyond the wave's radius
					cast()
					m.X--
					m.Bound = true
					cast()
					m.Bound = false
					if b := g.advancedBuff(config.MechanicProtectionFromMagic); b == nil || b.Charges != 1 {
						t.Fatal("an out-of-range or allied wave spent the party's ward")
					}
				}
				cast()
				if g.advancedBuff(config.MechanicProtectionFromMagic) != nil {
					t.Fatal("wave did not spend the ward")
				}
				for i, c := range party {
					if c.IsStunned() || c.StunDRMemory.Active() {
						t.Fatalf("ward did not protect hero %d", i)
					}
				}
				g.turnBasedMode = true
				cast()
				if countCombatLog(g, "Perfect Dodge!") != 1 || countCombatLog(g, " absorbs ") != 1 {
					t.Errorf("expected one dodge and one absorption: %v", texts(g.combatLogHistory))
				}
				for i, c := range party {
					if c.HitPoints != c.MaxHitPoints || c.HasCondition(character.ConditionPoisoned) {
						t.Errorf("hero %d inherited the caster's damage or poison", i)
					}
					if c.IsStunned() != (i == 3) || c.StunDRMemory.Active() != (i >= 2) {
						t.Errorf("hero %d: stun %+v DR %+v; want dodge, absorption, immunity, hit in order", i, c.Stun, c.StunDRMemory)
					}
				}
				if got := party[3].Stun; got.Frames != def.StunDurationSeconds*g.config.GetTPS() || got.Turns != def.StunDurationSeconds/config.CombatRoundSeconds || party[3].StunDRStacks != 1 {
					t.Errorf("expected one full %ds stun, got %+v, stacks %d", def.StunDurationSeconds, got, party[3].StunDRStacks)
				}
				if route == "champion" && countCombatLog(g, "stuns 1 hero") != 1 {
					t.Errorf("wrong shockwave summary: %v", texts(g.combatLogHistory))
				}
			})
		}
	}
}

// Every attack on several members is one hit per member: each member rolls
// its own dodge. The attacker's riders land only on the members it struck,
// and only from an ability that authors riders: true (the shipped novas say
// false). The party attacks come from the
// catalog, so a new entry in monsters.yaml joins the table by itself.
func TestWholePartyAttacksRollEachMember(t *testing.T) {
	type row struct {
		name   string
		riders bool
		fire   func(cs *CombatSystem, m *monster.Monster3D)
	}
	rows := []row{
		{"telegraph", true, func(cs *CombatSystem, m *monster.Monster3D) {
			cs.game.strikeTelegraphParty(m, "Heat", damagecalc.Fire.String(), damagecalc.Parts{Normal: 100}, true)
		}},
		{"brood trap", true, func(cs *CombatSystem, m *monster.Monster3D) {
			armTestTrapVolley(m, 100)
			cs.game.detonateBossFireTrap(m)
		}},
	}
	for _, a := range catalogPartyAttacks(t) {
		rows = append(rows, row{a.Key, a.Riders.Carried(), func(cs *CombatSystem, m *monster.Monster3D) { castTestPartyAttack(cs, m, a, 100) }})
	}
	for _, r := range rows {
		t.Run(r.name, func(t *testing.T) {
			cs := newTestCombatSystemWithConfig(t)
			g := cs.game
			for i, c := range g.party.Members {
				isolateTrueDamageMember(c, 0)
				c.HitPoints, c.MaxHitPoints = 10000, 10000
				if i == 0 {
					c.Luck = 100 * LuckToDodgeDivisor // always dodges
				}
			}
			m := mkTestMonster("Scorcher", 1000)
			m.Abilities.Ignite.Chance, m.Abilities.Ignite.DurationSeconds = 1, 3
			r.fire(cs, m)
			struckAny := false
			for i, c := range g.party.Members {
				struck := c.HitPoints < c.MaxHitPoints
				burning := c.HasCondition(character.ConditionBurning)
				struckAny = struckAny || struck
				if burning != (struck && r.riders) || (i == 0 && struck) {
					t.Errorf("member %d: struck=%v burning=%v; the dodger is never struck and riders (%v) follow the hit", i, struck, burning, r.riders)
				}
			}
			if !struckAny {
				t.Error("the attack struck nobody")
			}
		})
	}
}

// Every ability authored as a share of the attack - a party attack, a
// telegraph's strike and field, the trap volley - takes it from the current
// attack, an enrage included; the calm monster is the positive control.
func TestAreaDamageFollowsTheEnragedAttack(t *testing.T) {
	for _, enraged := range []bool{false, true} {
		m := mkTestMonster("Brute", 1000)
		m.DamageMin, m.DamageMax = 100, 100
		m.Abilities.Enrage = monster.EnrageAbility{AtHP: 500, DamageMult: 1.5}
		m.HitPoints = 1000
		if enraged {
			m.HitPoints = 400
		}
		want := 100
		if enraged {
			want = 150
		}
		a := &monster.PartyAttack{DamagePercent: 100}
		for name, got := range map[string]int{"party attack": partyAttackDamage(m, a), "telegraph or volley share": attackShare(m, 100)} {
			if got != want {
				t.Errorf("enraged=%v %s: %d, want %d", enraged, name, got, want)
			}
		}
	}
}

// shippedPartyAttacks is one entry of each party attack key in the shipped
// catalog, in key order. It reads the file once and leaves the global
// catalog alone.
var shippedPartyAttacks = sync.OnceValue(func() []monster.PartyAttack {
	data, err := os.ReadFile("../../assets/monsters.yaml")
	if err != nil {
		panic(err)
	}
	var catalog monster.MonsterYAMLConfig
	if err := yaml.Unmarshal(data, &catalog); err != nil {
		panic(err)
	}
	byKey := map[string]monster.PartyAttack{}
	for _, name := range slices.Sorted(maps.Keys(catalog.Monsters)) {
		for _, a := range catalog.Monsters[name].Abilities.PartyAttacks {
			if _, seen := byKey[a.Key]; !seen {
				byKey[a.Key] = a
			}
		}
	}
	var out []monster.PartyAttack
	for _, key := range slices.Sorted(maps.Keys(byKey)) {
		out = append(out, byKey[key])
	}
	return out
})

// catalogPartyAttacks is every shipped party attack kind; a new entry in
// monsters.yaml joins each table built on it.
func catalogPartyAttacks(t *testing.T) []monster.PartyAttack {
	t.Helper()
	if len(shippedPartyAttacks()) == 0 {
		t.Fatal("the catalog authors no party attacks")
	}
	return shippedPartyAttacks()
}

// catalogPartyAttack is the shipped entry of key.
func catalogPartyAttack(key string) monster.PartyAttack {
	for _, a := range shippedPartyAttacks() {
		if a.Key == key {
			return a
		}
	}
	panic("the catalog authors no party attack " + key)
}

// castTestPartyAttack makes m cast a as its only party attack, its damage
// fixed at damage.
func castTestPartyAttack(cs *CombatSystem, m *monster.Monster3D, a monster.PartyAttack, damage int) bool {
	return cs.castMonsterPartyAttack(m, armTestPartyAttack(m, a, damage))
}

// armTestPartyAttack gives m a as its only party attack, sure to roll, its
// damage fixed at damage (the full attack, pinned to damage).
func armTestPartyAttack(m *monster.Monster3D, a monster.PartyAttack, damage int) *monster.PartyAttack {
	a.Chance, a.DamagePercent = 1, 100
	if a.Trigger == monster.PartyAttackJudgment {
		a.Targets.All = true // the judged hero takes it through the same landing
	}
	m.DamageMin, m.DamageMax = damage, damage
	m.Abilities.PartyAttacks = []monster.PartyAttack{a}
	return &m.Abilities.PartyAttacks[0]
}

// armTestTrapVolley fixes m's brood-fire trap hit at damage (the full
// attack, pinned to damage).
func armTestTrapVolley(m *monster.Monster3D, damage int) {
	m.Abilities.TrapVolley.DamagePercent, m.Abilities.TrapVolley.Riders = 100, monster.CarryRiders(true)
	m.DamageMin, m.DamageMax = damage, damage
}

// setPartyAttackChance pins the roll of m's party attacks of key.
func setPartyAttackChance(m *monster.Monster3D, key string, chance float64) {
	for i := range m.Abilities.PartyAttacks {
		if m.Abilities.PartyAttacks[i].Key == key {
			m.Abilities.PartyAttacks[i].Chance = chance
		}
	}
}

// monsterPartyAttack is m's party attack of key, or nil.
func monsterPartyAttack(m *monster.Monster3D, key string) *monster.PartyAttack {
	for i := range m.Abilities.PartyAttacks {
		if m.Abilities.PartyAttacks[i].Key == key {
			return &m.Abilities.PartyAttacks[i]
		}
	}
	return nil
}
