package game

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"ugataima/internal/character"
	"ugataima/internal/config"
	"ugataima/internal/monster"
	"ugataima/internal/spells"
	"ugataima/internal/world"
)

// CalculateSpellDamage returns a catalog spell's base (with mastery), stat
// bonus and total for a caster: the formula spellHitParts feeds the cast.
func (cs *CombatSystem) CalculateSpellDamage(spellID spells.SpellID, char *character.MMCharacter) (int, int, int) {
	if cs == nil || cs.game == nil || char == nil {
		return 0, 0, 0
	}
	def, err := spells.GetSpellDefinitionByID(spellID)
	if err != nil {
		return 0, 0, 0
	}
	result := character.SpellDamageBreakdown(def, char)
	return result.Base + result.Mastery, result.StatBonus, result.Total
}

// spellDef is the shipped definition of spell id.
func spellDef(t *testing.T, id spells.SpellID) spells.SpellDefinition {
	t.Helper()
	def, err := spells.GetSpellDefinitionByID(id)
	if err != nil {
		t.Fatalf("%s definition: %v", id, err)
	}
	return def
}

// spellDamageClassCases are one spell per damage class and delivery: the
// regular ones crit, novas, zone ticks and special kinds never do.
var spellDamageClassCases = []struct {
	id    spells.SpellID
	crits bool
	hits  int // hits castClassHits sees: one bolt, splash, beam, drain or bloom per target, one per fragment, one tick packet
}{
	{"ray_of_light", true, 1},    // regular: a bolt
	{"fireball", true, 2},        // regular: one roll per bolt, shared by its splash
	{"stone_blossom", true, 2},   // regular: one roll per shell, shared by its bloom
	{"shrapmetal", true, 7},      // regular: one roll per fragment; physical damage from a Dark spell
	{"prismatic_light", true, 2}, // regular: one roll per beam
	{"souldrinker", true, 2},     // regular: one roll per drain target
	{"destroy_undead", false, 1}, // special: its own execution rules
	{"inferno", false, 2},        // nova
	{"firewall", false, 1},       // special: zone ticks
}

// Every cast hit takes its damage from spellHit and its damage class is the
// one crit rule: with a guaranteed crit a regular hit lands
// crit_damage_multiplier times its crit-free damage, while a nova, a zone tick
// and Destroy Undead land exactly what they land without luck.
func TestSpellDamageClassDecidesTheCrit(t *testing.T) {
	mult := config.Balance().Combat.CritDamageMultiplier
	for _, tc := range spellDamageClassCases {
		t.Run(string(tc.id), func(t *testing.T) {
			plain, lucky := castClassHits(t, tc.id, 0), castClassHits(t, tc.id, 10000)
			if len(plain) != tc.hits || len(lucky) != tc.hits {
				t.Fatalf("hits without luck %v, with a sure crit %v; want %d each", plain, lucky, tc.hits)
			}
			for i := range plain {
				want := plain[i].damage
				if tc.crits {
					want *= mult
				}
				if lucky[i].damage != want {
					t.Fatalf("hit %d: %d without luck, %d with a sure crit; want %d", i, plain[i].damage, lucky[i].damage, want)
				}
				if plain[i].loggedCrit || lucky[i].logged && lucky[i].loggedCrit != tc.crits {
					t.Fatalf("hit %d: the log marks it critical %v without luck, %v with a sure crit; want false, %v", i, plain[i].loggedCrit, lucky[i].loggedCrit, tc.crits)
				}
			}
		})
	}
}

// castClassOutcomes casts id the given number of times at even crit odds and
// returns, per cast, which hits crit: each hit lands its crit-free damage or
// crit_damage_multiplier times it, and nothing else.
func castClassOutcomes(t *testing.T, id spells.SpellID, casts int) [][]bool {
	t.Helper()
	mult := config.Balance().Combat.CritDamageMultiplier
	luck := evenCritLuck(t)
	plain := castClassHits(t, id, 0)
	var out [][]bool
	for range casts {
		hits := castClassHits(t, id, luck)
		if len(hits) != len(plain) {
			t.Fatalf("%d hits, want %d", len(hits), len(plain))
		}
		crits := make([]bool, len(hits))
		for i, hit := range hits {
			switch hit.damage {
			case plain[i].damage:
			case plain[i].damage * mult:
				crits[i] = true
			default:
				t.Fatalf("hit %d landed %d: neither plain %d nor crit %d", i, hit.damage, plain[i].damage, plain[i].damage*mult)
			}
			if hit.logged && hit.loggedCrit != crits[i] {
				t.Fatalf("hit %d: the log marks it critical %v, its damage says %v", i, hit.loggedCrit, crits[i])
			}
		}
		out = append(out, crits)
	}
	return out
}

// A regular cast rolls each beam, drain target and fragment on its own: at
// even crit odds every hit lands both outcomes over 30 casts, and any two
// hits of a cast disagree in some cast. Two hits sharing one roll never
// would; the chance that independent ones agree 30 times is under 2^-28.
func TestRegularSpellRollsEachHit(t *testing.T) {
	const casts = 30
	for _, id := range []spells.SpellID{"prismatic_light", "souldrinker", "shrapmetal"} {
		t.Run(string(id), func(t *testing.T) {
			outcomes := castClassOutcomes(t, id, casts)
			n := len(outcomes[0])
			for i := range n {
				plain, crit := false, false
				for _, cast := range outcomes {
					plain, crit = plain || !cast[i], crit || cast[i]
				}
				if !plain || !crit {
					t.Fatalf("hit %d over %d casts: plain %v, crit %v; want both", i, casts, plain, crit)
				}
				for j := i + 1; j < n; j++ {
					if !slices.ContainsFunc(outcomes, func(cast []bool) bool { return cast[i] != cast[j] }) {
						t.Fatalf("hits %d and %d agreed in all %d casts: one roll for both", i, j, casts)
					}
				}
			}
		})
	}
}

// A bolt's splash and a shell's bloom share the shot's one roll: at even
// odds both targets of a cast crit or neither, and the casts land both.
func TestSplashSharesItsRoll(t *testing.T) {
	const casts = 30
	for _, id := range []spells.SpellID{"fireball", "stone_blossom"} {
		t.Run(string(id), func(t *testing.T) {
			crits := 0
			for _, cast := range castClassOutcomes(t, id, casts) {
				if slices.Contains(cast, !cast[0]) {
					t.Fatalf("one shot's targets rolled apart: %v", cast)
				}
				if cast[0] {
					crits++
				}
			}
			if crits == 0 || crits == casts {
				t.Fatalf("%d of %d shots crit at even odds; want some of each", crits, casts)
			}
		})
	}
}

// evenCritLuck is the lowest Luck that gives a bare hero at least a 50% crit
// chance; the test needs the chance between 40% and 60%.
func evenCritLuck(t *testing.T) int {
	t.Helper()
	g := advancedSupportGame(t, false)
	c := g.party.Members[0]
	for c.Luck = 0; c.Luck < 10000; c.Luck++ {
		if chance := g.combat.totalCriticalChance(0, c); chance >= 50 {
			if chance > 60 {
				t.Fatalf("Luck %d jumps the crit chance to %d%%", c.Luck, chance)
			}
			return c.Luck
		}
	}
	t.Fatal("no Luck reaches a 50% crit chance")
	return 0
}

// classHit is one hit of a class cast: its damage and, for a hit that landed
// on a target, whether the combat log marked it critical.
type classHit struct {
	damage             int
	logged, loggedCrit bool
}

// castClassHits casts id at Grandmaster with the given Luck and party buffs
// through the real cast path and returns each hit: the HP each target lost
// and its log line, the packet each fragment of a volley lands, or the tick
// packet of a zone.
func castClassHits(t *testing.T, id spells.SpellID, luck int, buffs ...TimedCombatBuff) []classHit {
	t.Helper()
	g, targets := castClassSpell(t, id, luck, buffs...)
	d, _ := spells.GetSpellDefinitionByID(id)
	if d.ZoneRadiusTiles > 0 {
		if len(g.persistentDamageZones) == 0 {
			t.Fatal("no zone laid")
		}
		z := g.persistentDamageZones[0]
		return []classHit{{damage: z.TickDamage + z.TrueTickDamage}}
	}
	switch {
	case d.MortarRangeTiles > 0:
		if len(g.pendingMortars) != 1 {
			t.Fatalf("got %d shells, want 1", len(g.pendingMortars))
		}
		shot := g.pendingMortars[0]
		for i, m := range targets {
			m.X, m.Y = shot.X, shot.Y+float64(i)*g.config.GetTileSize()
			g.collisionSystem.UpdateEntity(m.ID, m.X, m.Y)
		}
		g.combat.detonateMortar(shot)
	case len(g.magicProjectiles) > 0 && g.magicProjectiles[0].HitBudget != nil:
		// A volley's fragments share one hit budget; beam and drain flights
		// are only pictures of hits already landed.
		var hits []classHit
		for i := range g.magicProjectiles {
			hits = append(hits, classHit{damage: g.combat.spellProjectileAttack(&g.magicProjectiles[i]).Packet.total()})
		}
		return hits
	case d.IsProjectile():
		if len(g.magicProjectiles) != 1 {
			t.Fatalf("got %d bolts, want 1", len(g.magicProjectiles))
		}
		p := &g.magicProjectiles[0]
		p.X, p.Y = targets[0].X, targets[0].Y
		g.collisionSystem.UpdateEntity(p.ID, p.X, p.Y)
		g.combat.CheckProjectileMonsterCollisions()
	}
	var hits []classHit
	for _, m := range targets {
		lost := m.MaxHitPoints - m.HitPoints
		if lost <= 0 {
			continue
		}
		hit := classHit{damage: lost}
		for _, e := range g.combatLogHistory {
			if strings.Contains(e.Text, m.Name) {
				hit.logged = true
				hit.loggedCrit = hit.loggedCrit || strings.HasPrefix(e.Text, critPrefix(true))
			}
		}
		if !hit.logged {
			t.Fatalf("%s lost %d HP and the log names it nowhere", m.Name, lost)
		}
		hits = append(hits, hit)
	}
	return hits
}

// castClassSpell casts id at Grandmaster with the given Luck and party buffs
// through castResolvedSpell, the party at (5.5, 5.5) facing two undead at
// (6.5, 5.5) and (6.5, 6.5) tiles, and returns the game and the targets.
func castClassSpell(t *testing.T, id spells.SpellID, luck int, buffs ...TimedCombatBuff) (*MMGame, []*monster.Monster3D) {
	t.Helper()
	g := advancedSupportGame(t, false)
	for _, b := range buffs {
		g.addCombatBuff(b)
	}
	tile := float64(g.config.GetTileSize())
	g.world = newTestWorldSized(g.config, 20, 20)
	g.camera.X, g.camera.Y, g.camera.Angle = 5.5*tile, 5.5*tile, 0
	c, d := classCaster(t, g, id, luck)
	if d.Mechanic != nil && d.Mechanic.InstantKillChance > 0 {
		mechanic := *d.Mechanic // measure Destroy Undead's damage, not its execution roll
		mechanic.InstantKillChance = 0
		d.Mechanic = &mechanic
	}
	var targets []*monster.Monster3D
	for i, row := range []float64{5.5, 6.5} {
		m := mkTestMonster(fmt.Sprintf("class target %d", i), 10000)
		m.ID, m.X, m.Y, m.MonsterType = m.Name, 6.5*tile, row*tile, monster.TypeUndead
		targets = append(targets, m)
	}
	g.world.Monsters = targets
	g.world.RegisterMonstersWithCollisionSystem(g.collisionSystem)
	g.persistentDamageZones = g.persistentDamageZones[:0]
	if !g.combat.castResolvedSpell(id, d, c, 0, false, false) {
		t.Fatal("cast rejected")
	}
	return g, targets
}

// classCaster readies the first hero to cast id at Grandmaster with
// Intellect and Personality 40 and the given Luck.
func classCaster(t *testing.T, g *MMGame, id spells.SpellID, luck int) (*character.MMCharacter, spells.SpellDefinition) {
	t.Helper()
	c := g.party.Members[0]
	c.Intellect, c.Personality, c.Luck = 40, 40, luck
	d, err := spells.GetSpellDefinitionByID(id)
	if err != nil {
		t.Fatal(err)
	}
	c.LearnSpell(id)
	c.MagicSchools[c.SpellSchoolFor(d)].Mastery = character.MasteryGrandMaster
	return c, d
}

// The spell card reads the same class: a regular spell shows the damage one
// of its hits lands on a sure crit, with party buffs; every other class says
// it cannot crit and shows no crit damage. A flat buff of the hit's damage
// type adds after the multiplier; a percent buff of the spell's school adds
// only when the school is the damage type (never to physical Shrapmetal).
func TestSpellCardCritFollowsDamageClass(t *testing.T) {
	const flat, percent = 7, 30
	critRow := regexp.MustCompile(`Critical Damage: (\d+)`)
	for _, tc := range spellDamageClassCases {
		t.Run(string(tc.id), func(t *testing.T) {
			// The catalog loads with the game: look the spell up after it.
			card := func(buffs []TimedCombatBuff) (string, int) {
				g := advancedSupportGame(t, false)
				for _, b := range buffs {
					g.addCombatBuff(b)
				}
				c, _ := classCaster(t, g, tc.id, 100)
				if g.combat.totalCriticalChance(0, c) <= 0 {
					t.Fatal("fixture: the hero needs a crit chance for the card to show one")
				}
				text := GetSpellTooltipRows(tc.id, c, g.combat, true).String()
				rows := critRow.FindAllStringSubmatch(text, -1)
				if !tc.crits {
					if len(rows) > 0 || !strings.Contains(text, "Cannot critically hit") {
						t.Fatalf("%s cannot crit, yet shows crit damage or no \"Cannot critically hit\":\n%s", tc.id, text)
					}
					return text, 0
				}
				shown, err := strconv.Atoi(rows[0][1])
				if len(rows) != 1 || err != nil || strings.Contains(text, "Cannot critically hit") {
					t.Fatalf("want one crit row and no \"Cannot critically hit\":\n%s", text)
				}
				if want := castClassHits(t, tc.id, 10000, buffs...)[0].damage; shown != want {
					t.Fatalf("the card shows crit damage %d, a sure crit lands %d:\n%s", shown, want, text)
				}
				return text, shown
			}
			_, none := card(nil)
			d, err := spells.GetSpellDefinitionByID(tc.id)
			if err != nil {
				t.Fatal(err)
			}
			text, flatCrit := card([]TimedCombatBuff{{ID: "test flat", Clock: framesClock(600), OutBonus: flat, OutDamageType: d.DamageType()}})
			if tc.crits && flatCrit != none+flat {
				t.Fatalf("a flat %d of the hit's type moves crit damage %d to %d; want it added after the multiplier:\n%s", flat, none, flatCrit, text)
			}
			text, percentCrit := card([]TimedCombatBuff{{ID: "test percent", Clock: framesClock(600), OutPercent: percent, OutDamageType: d.School}})
			if grows := d.DamageType() == d.School; tc.crits && (percentCrit > none) != grows {
				t.Fatalf("a %d%% %s buff moves crit damage %d to %d; want it to grow %v (damage type %s):\n%s", percent, d.School, none, percentCrit, grows, d.DamageType(), text)
			}
		})
	}
}

// A boss champion's authored critical_chance replaces the caster's own for
// its spells: 0 keeps a sure-crit caster plain and 100 makes a crit-less one
// crit; with no rule the caster's own chance decides. A crit bolt carries
// crit_damage_multiplier times the plain bolt's normal and true damage.
func TestChampionSpellCritFollowsTheBossRule(t *testing.T) {
	const casts, home = 20, "boss rule test"
	mult := config.Balance().Combat.CritDamageMultiplier
	for _, tc := range []struct {
		name  string
		rule  int // the boss's critical_chance, -1 for none
		luck  int
		crits bool
	}{
		{"no rule, sure caster", -1, 10000, true},
		{"no rule, crit-less caster", -1, 0, false},
		{"rule 0, sure caster", 0, 10000, false},
		{"rule 100, crit-less caster", 100, 0, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cs := newTestCombatSystemWithConfig(t)
			primeTestChampions(t, cs.game)
			champion := monster.NewMonster3DFromConfig(64, 64, "dark_elf_sorceress", cs.game.config)
			champion.ChampionTier, champion.HomeMap = "impossible", home
			template := cs.game.championTemplateFor(champion)
			if template == nil {
				t.Fatal("champion template missing")
			}
			caster := *template // an own copy: the template is shared
			caster.Luck, caster.Equipment = tc.luck, nil
			if chance, sure := cs.totalCriticalChance(0, &caster), tc.luck > 0; chance != map[bool]int{false: 0, true: 100}[sure] {
				t.Fatalf("fixture: the caster's own crit chance is %d%%", chance)
			}
			setTestWorldManager(t, &world.WorldManager{MapConfigs: map[string]*config.MapConfig{
				home: {Adventure: &config.AdventureConfig{Boss: &config.AdventureBoss{Monster: champion.Key}}},
			}})
			previous := config.GlobalBossMechanics
			t.Cleanup(func() { config.GlobalBossMechanics = previous })
			rule := func(chance int) {
				config.GlobalBossMechanics = &config.BossMechanicsConfig{Maps: map[string][]config.BossMechanic{}}
				if chance >= 0 {
					config.GlobalBossMechanics.Maps[home] = []config.BossMechanic{{ID: "crit", Stat: "critical_chance", Base: chance}}
				}
			}
			cast := func() MagicProjectile {
				before := len(cs.game.magicProjectiles)
				cs.championCastSpell(champion, &caster, "fireball", monsterAttackDestination{})
				if len(cs.game.magicProjectiles) != before+1 {
					t.Fatal("the champion's spell spawned no bolt")
				}
				return cs.game.magicProjectiles[before]
			}
			rule(0)
			plain := cast()
			if plain.Crit || plain.Damage <= 0 || plain.TrueDamage <= 0 {
				t.Fatalf("fixture: a plain bolt with crit %v, %d normal and %d true damage; want both parts", plain.Crit, plain.Damage, plain.TrueDamage)
			}
			rule(tc.rule)
			for range casts {
				bolt := cast()
				want := 1
				if tc.crits {
					want = mult
				}
				if bolt.Crit != tc.crits || bolt.Damage != plain.Damage*want || bolt.TrueDamage != plain.TrueDamage*want {
					t.Fatalf("a bolt with crit %v, %d normal and %d true; want crit %v, %d and %d", bolt.Crit, bolt.Damage, bolt.TrueDamage, tc.crits, plain.Damage*want, plain.TrueDamage*want)
				}
			}
		})
	}
}
