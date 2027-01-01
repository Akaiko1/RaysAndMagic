package game

import (
	"encoding/json"
	"fmt"
	"math/rand"
	"os"
	"slices"
	"strings"
	"testing"

	"ugataima/internal/character"
	"ugataima/internal/config"
	damagecalc "ugataima/internal/damage"
	"ugataima/internal/items"
	"ugataima/internal/monster"
	"ugataima/internal/spells"
)

func relicFight(t *testing.T, tb bool, keys ...string) (*CombatSystem, *character.MMCharacter, *character.MMCharacter, *monster.Monster3D) {
	t.Helper()
	cs, h, ally, m := bellFight(t, tb)
	isolateTrueDamageMember(h, 0)
	wear(h, keys...)
	m.MaxHitPoints, m.HitPoints = 1000, 1000
	m.Resistances = nil
	m.NoKillRewards = true
	h.MaxHitPoints, h.HitPoints = 500, 500
	ally.MaxHitPoints, ally.HitPoints = 500, 500
	return cs, h, ally, m
}

// Only the dodge roll itself may advance the combat stream.
func TestMonsterDodgeClock(t *testing.T) {
	cs, h, _, m := relicFight(t, false)
	if n := strike(cs, h, m, nil); n != 30 || m.Dodge.Frames != 0 {
		t.Fatalf("ordinary hit: damage %d, dodge frames %d", n, m.Dodge.Frames)
	}
	m.PerfectDodge = 100
	t.Setenv("GODEBUG", os.Getenv("GODEBUG")+",randseednop=0")
	const seed = 429
	defer rand.Seed(rand.Int63())
	want := rand.New(rand.NewSource(seed))
	want.Intn(100)
	rand.Seed(seed)
	if !cs.monsterPerfectDodges(m, nil) || m.Dodge.Frames == 0 {
		t.Fatal("no dodge on a successful roll")
	}
	for range m.Dodge.Frames {
		cs.game.UpdateMonsterHitTintTimers()
	}
	if m.Dodge.Frames != 0 {
		t.Fatal("the sidestep did not expire on the hit clock")
	}
	if rand.Int63() != want.Int63() {
		t.Fatal("the sidestep consumed another combat roll")
	}
}

func TestRelicPowerCombat(t *testing.T) {
	for _, tb := range []bool{true, false} {
		t.Run(fmt.Sprintf("tb=%t", tb), func(t *testing.T) {
			t.Run("pack", func(t *testing.T) {
				cs, h, ally, m := relicFight(t, tb, "winterpack_mantle")
				g := cs.game
				for _, c := range g.party.Members {
					c.ActionsRemaining = 1
					c.RTCooldown = 5
				}
				ally.ActionsRemaining, ally.RTCooldown = 0, 60
				m.HitPoints = 10
				strike(cs, h, m, nil)
				if !g.relicGear.Rest[config.PackCall].Active() || tb && ally.ActionsRemaining != 1 || !tb && ally.RTCooldown != 0 || h.ActionsRemaining != 1 || h.RTCooldown != 5 {
					t.Fatalf("did not ready only the ally: %d %d %+v", ally.ActionsRemaining, ally.RTCooldown, g.relicGear)
				}
				passRounds(g, 1)
				if !g.relicGear.Rest[config.PackCall].Active() {
					t.Fatal("pack recharged too early")
				}
				passRounds(g, 1)
				if g.relicGear.Rest[config.PackCall].Active() {
					t.Fatal("pack still on cooldown")
				}
			})
			t.Run("noon", func(t *testing.T) {
				cs, h, _, m := relicFight(t, tb, "noonstill_dial")
				castBolt(t, cs, h, m)
				if m.HitPoints != 980 {
					t.Fatalf("opening bolt: %d", m.HitPoints)
				}
				castBolt(t, cs, h, m)
				if m.HitPoints != 970 {
					t.Fatal("second bolt repeated")
				}
				for range 3 {
					passRounds(cs.game, 1)
				}
				m.Telegraph.Warning.Arm(3, cs.game.config.GetTPS())
				castBolt(t, cs, h, m)
				if m.HitPoints != 950 {
					t.Fatalf("warned attack: %d", m.HitPoints)
				}
				for range 4 {
					passRounds(cs.game, 1)
				}
				m.Telegraph.Warning.Arm(9, cs.game.config.GetTPS())
				m.Silence.Arm(9, cs.game.config.GetTPS()) // its warning still stands, its attack is lost
				castBolt(t, cs, h, m)
				if m.HitPoints != 940 || cs.game.relicGear.Rest[config.HeldNoon].Active() {
					t.Fatalf("spent on a silenced foe: %d", m.HitPoints)
				}
			})
			t.Run("silence", func(t *testing.T) {
				cs, h, _, m := relicFight(t, tb, "silent_queen_cameo")
				g := cs.game
				m.Telegraph.Warning.Arm(3, g.config.GetTPS())
				m.Boss = true
				strike(cs, h, m, nil)
				if m.IsSilenced() || !m.Telegraph.Warning.Active() {
					t.Fatal("interrupted boss")
				}
				m.Boss = false
				g.pressure.Warning = challengeWarning{Caster: m.ID, Move: "lock_on"}
				hp := m.HitPoints
				m.Challenge.Initialized, m.Challenge.Reserve = true, 30 // a hit that spends an elite's guard to the last point still lands
				strike(cs, h, m, nil)
				if m.HitPoints != hp || m.Challenge.Reserve != 0 {
					t.Fatalf("guard left %d, HP %d of %d", m.Challenge.Reserve, m.HitPoints, hp)
				}
				if !slices.ContainsFunc(g.combatLogHistory, func(l combatLogEntry) bool { return strings.Contains(l.Text, "shield 0)") }) {
					t.Fatal("the log hides where the blow went")
				}
				if m.Telegraph.Warning.Active() || m.Silence.Turns != 2 || g.pressure.Warning.Caster != "" {
					t.Fatal("did not stop both kinds of warning")
				}
			})
			t.Run("debt", func(t *testing.T) {
				cs, h, _, m := relicFight(t, tb, "inertia_engine")
				g := cs.game
				g.bookHeroDebt(m, h, 25, 2)
				if n := cs.resolveIncomingDamage(m, h, 100, true, true); n != 60 {
					t.Fatalf("paid %d now", n)
				}
				if n := strike(cs, h, m, nil); n != 70 || len(h.Clockwork.Debts) != 1 || h.Clockwork.Debts[0].Amount != 25 {
					t.Fatalf("returned hit %d, debts %+v", n, h.Clockwork.Debts)
				}
				cs.resolveIncomingDamage(m, h, 50, true, true)
				if n := strike(cs, h, m, nil); n != 30 || len(h.Clockwork.Debts) != 2 {
					t.Fatalf("returned twice: %d", n)
				}
			})
			t.Run("flame", func(t *testing.T) {
				cs, h, _, m := relicFight(t, tb, "red_elder_claw")
				g := cs.game
				other := spawnFoe(t, g)
				other.X = m.X + g.config.GetTileSize()
				if n := strike(cs, h, m, nil); n != 30 || m.BurnFramesRemaining == 0 || other.BurnFramesRemaining != 0 {
					t.Fatalf("first hit %d, burn %d, spread %d", n, m.BurnFramesRemaining, other.BurnFramesRemaining)
				}
				passRounds(g, 1)
				if n := strike(cs, h, m, nil); n != 48 || other.BurnFramesRemaining == 0 {
					t.Fatalf("burning hit %d, spread %d", n, other.BurnFramesRemaining)
				}
			})
			t.Run("hoard", func(t *testing.T) {
				cs, h, _, m := relicFight(t, tb, "hoardheart_ruby")
				g := cs.game
				m.HitPoints = 1
				strike(cs, h, m, nil)
				b := g.heroStackBadges(nil, h, nil)
				if !slices.ContainsFunc(b, func(v stackBadge) bool {
					return v.kind == badgeHoard && v.value == 15 && strings.Contains(strings.Join(v.lines(g), " "), "15")
				}) {
					t.Fatalf("no hoard badge %+v", b)
				}
				other := spawnFoe(t, g)
				other.HitPoints, other.MaxHitPoints, other.PerfectDodge, other.ArmorClass = 500, 500, 0, 0
				other.Resistances = nil
				if n := strike(cs, h, other, func(a *Arrow) { a.Continuation = true }); n != 30 || g.encounterGear.Heroes[h.ActorID].Hoard != 15 {
					t.Fatalf("secondary arrow %d spent charge", n)
				}
				if n := strike(cs, h, other, func(a *Arrow) { a.SkipMonster = m }); n != 30 || g.encounterGear.Heroes[h.ActorID].Hoard != 15 {
					t.Fatalf("fork spent charge: %d", n)
				}
				if n := strike(cs, h, other, nil); n != 45 || g.encounterGear.Heroes[h.ActorID].Hoard != 0 {
					t.Fatalf("release %d", n)
				}
			})
			t.Run("eye", func(t *testing.T) {
				cs, h, ally, m := relicFight(t, tb, "unblinking_eye")
				m.PerfectDodge = 100
				if n := strike(cs, ally, m, nil); n != 30 {
					t.Fatalf("party arrow: %d", n)
				}
				if m.Dodge.Frames != 0 {
					t.Fatal("a guided arrow started a dodge")
				}
				h.Equipment = map[items.EquipSlot]items.Item{}
				wear(ally, "unblinking_eye")
				if n := strike(cs, h, m, nil); n != 0 {
					t.Fatalf("swap reset cooldown: %d", n)
				}
				if m.Dodge.Frames == 0 {
					t.Fatal("a dodged arrow left the target standing still")
				}
				passRounds(cs.game, 1)
				castBolt(t, cs, h, m)
				if m.HitPoints != 960 {
					t.Fatalf("bolt: %d", m.HitPoints)
				}
			})
			t.Run("rescue", func(t *testing.T) {
				cs, h, ally, m := relicFight(t, tb, "underhill_buckle")
				ally.HitPoints = 30
				h.HitPoints = 21
				if n := cs.resolveIncomingDamage(m, ally, 50, true, true); n != 50 {
					t.Fatal("would kill the donor")
				}
				h.HitPoints = 100
				if n := cs.resolveIncomingDamage(nil, ally, 50, true, true); n != 50 {
					t.Fatal("rescued self damage")
				}
				if n := cs.resolveIncomingDamage(m, ally, 50, true, true); n != 29 || h.HitPoints != 79 {
					t.Fatalf("paid %d, donor at %d", n, h.HitPoints)
				}
				if n := cs.resolveIncomingDamage(m, ally, 50, true, true); n != 50 {
					t.Fatal("rescued twice")
				}
				if tb { // the saving shot lands before the party's turn in Classic, in it in Fast
					g := cs.game
					g.startPartyTurn()
					before := g.relicGear.Rest[config.ShareLife].Turns
					g.endPartyTurn()
					if after := g.relicGear.Rest[config.ShareLife].Turns; before != 4 || after != 3 {
						t.Fatalf("rests %d turns as the party's turn begins and %d after it, want 4 and 3", before, after)
					}
					// A shot that outlives the party's whole turn, or two, meets the buckle
					// as the first of them found it, a blow since meets it as it is now.
					lethal := func(loosed int) (saved bool) {
						h.HitPoints, ally.HitPoints, ally.Conditions = 100, 10, nil
						cs.monsterHitCharacter(m, ally, "", monsterCharacterHit{Parts: damagecalc.Parts{True: 20}, DamageType: "physical", Loosed: loosed})
						return h.HitPoints < 100
					}
					shootOver := func(rest, turns int) (loosed int) {
						g.relicGear.Rest[config.ShareLife] = g.campaignClock(rest)
						loosed = g.releaseStamp()
						g.arrows = []Arrow{{ID: "late", Active: true, LifeTime: 60, Owner: ProjectileOwnerMonster, loosed: loosed}}
						for range turns {
							g.startPartyTurn()
							g.endPartyTurn()
						}
						return loosed
					}
					for turns := 1; turns <= 2; turns++ {
						if shot := shootOver(1, turns); lethal(shot) || !lethal(0) || lethal(shot) {
							t.Fatalf("a shot %d turns late found the buckle ready early, or a blow after it did not find it ready", turns)
						}
						shot := shootOver(0, turns)
						if !lethal(shot) || lethal(shot) || g.relicGear.Rest[config.ShareLife].Turns != 4-turns {
							t.Fatalf("a rescue %d turns late rests %d more, want %d", turns, g.relicGear.Rest[config.ShareLife].Turns, 4-turns)
						}
					}
				}
			})
			t.Run("shade", func(t *testing.T) {
				cs, h, _, m := relicFight(t, tb, "starless_scale")
				g := cs.game
				x, y := g.GetPlayerTilePosition()
				g.leaveShade(g.readyShade(), x, y)
				if n := strike(cs, h, m, nil); n != 45 || g.wraithGear.Shade.stands() || g.wraithGear.ShadeRest.Turns != 2 {
					t.Fatalf("shade hit %d, %+v", n, g.wraithGear)
				}
				if n := strike(cs, h, m, nil); n != 30 {
					t.Fatalf("echoed without a shade: %d", n)
				}
			})
			t.Run("storm", func(t *testing.T) {
				cs, h, _, m := relicFight(t, tb, "stormclock_scale")
				g := cs.game
				strike(cs, h, m, nil)
				other := spawnFoe(t, g)
				other.X, other.Y = m.X, m.Y
				other.HitPoints, other.MaxHitPoints, other.ArmorClass, other.PerfectDodge = 500, 500, 0, 0
				other.Resistances = nil
				m.X += g.config.GetTileSize()
				data, err := json.Marshal(GameSave{RelicGear: g.relicGear.mapped("here", func(_ string, x, y int) (int, int) { return x + 2, y + 1 })})
				if err != nil {
					t.Fatal(err)
				}
				var s GameSave
				if err := json.Unmarshal(data, &s); err != nil {
					t.Fatal(err)
				}
				g.relicGear = s.RelicGear.mapped("here", func(_ string, x, y int) (int, int) { return x - 2, y - 1 })
				passRounds(g, 1)
				if m.HitPoints != 970 || other.HitPoints != 478 || g.relicGear.Storm.Delay.Active() || !g.relicGear.Rest[config.StormReturn].Active() {
					t.Fatalf("first %d, second %d, %+v", m.HitPoints, other.HitPoints, g.relicGear)
				}
				passRounds(g, 1)
				if other.HitPoints != 478 || g.relicGear.Rest[config.StormReturn].Active() {
					t.Fatal("lightning repeated itself or never recharged")
				}
			})
		})
	}
}

func TestRelicPowerTuning(t *testing.T) {
	cs, h, _, m := relicFight(t, true, "noonstill_dial")
	d := h.WornPower(config.HeldNoon)
	old := *d.RelicPower
	defer func() { *d.RelicPower = old }()
	d.RelicPower.Percent, d.RelicPower.Cooldown = 70, 12
	castBolt(t, cs, h, m)
	if m.HitPoints != 983 || cs.game.relicGear.Rest[config.HeldNoon].Turns != 4 || !strings.Contains(strings.Join(d.SpecialEffectLines(), " "), "70%") {
		t.Fatalf("tuning did not reach hit or description: %d %+v", m.HitPoints, d.SpecialEffectLines())
	}
}

func TestRelicPowerLastArrow(t *testing.T) {
	cs, h, ally, m := relicFight(t, true, "winterpack_mantle")
	g := cs.game
	g.combatPreferences.ClassicTurnBased = false
	for _, c := range g.party.Members {
		c.ActionsRemaining = 0
	}
	m.HitPoints = 10
	g.arrows = []Arrow{{ID: "last", Active: true, LifeTime: 60, Owner: ProjectileOwnerPlayer, Attacker: h, HeroBlow: true, BowKey: "hunting_bow", Damage: 30, DamageType: "physical", claim: &noteClaim{paid: true}}}
	g.finishHeroAction(g.selectedChar)
	if g.currentTurn != 0 || g.skipTurnBasedPartyTurnWithoutActor() {
		t.Fatal("party turn ended before the arrow hit")
	}
	cs.applyProjectileDamage(&g.arrows[0], m, "last")
	g.arrows = nil
	if g.skipTurnBasedPartyTurnWithoutActor() || g.currentTurn != 0 || !g.canSelectChar(g.selectedChar) || g.party.Members[g.selectedChar] != ally {
		t.Fatal("last kill did not hand control to a spent ally")
	}
	ally.ActionsRemaining = 0
	if !g.skipTurnBasedPartyTurnWithoutActor() {
		t.Fatal("held the turn after the extra action")
	}
}

func TestRelicPowerMeleeAndExpiry(t *testing.T) {
	cs, h, _, m := relicFight(t, true, "hoardheart_ruby", "stormclock_scale")
	g := cs.game
	m.HitPoints = 8
	cs.ApplyDamageToMonster(m, 30, items.CreateWeaponFromYAML("embalmers_crook"), false)
	if g.encounterGear.Heroes[h.ActorID].Hoard != 15 || g.relicGear.Storm.Delay.Active() || g.relicGear.Rest[config.StormReturn].Active() {
		t.Fatalf("melee charge %+v, storm %+v", g.encounterGear.Heroes[h.ActorID], g.relicGear.Storm)
	}
	other := spawnFoe(t, g)
	other.HitPoints, other.MaxHitPoints, other.ArmorClass, other.PerfectDodge = 500, 500, 0, 0
	strike(cs, h, other, nil)
	if !g.relicGear.Storm.Delay.Active() {
		t.Fatal("storm not armed on survivor")
	}
	g.clearTransientCombatState()
	if !g.relicGear.Rest[config.StormReturn].Active() || g.relicGear.Storm.Delay.Active() {
		t.Fatal("map change carried the lightning or erased its cooldown")
	}
	g.resetTimedEffects()
	if len(g.relicGear.Rest) > 0 || g.encounterGear.Heroes[h.ActorID].Hoard > 0 {
		t.Fatal("new campaign inherited charges")
	}
}

func TestRelicPowerRealBolt(t *testing.T) {
	for _, tb := range []bool{true, false} {
		cs, h, _, m := relicFight(t, tb)
		g := cs.game
		h.Intellect, h.Luck = 15, 0
		h.LearnSpell("firebolt")
		def, err := spells.GetSpellDefinitionByID("firebolt")
		if err != nil {
			t.Fatal(err)
		}
		cast := func() int {
			h.SpellPoints, h.ActionsRemaining, h.RTCooldown = 100, 1, 0
			m.HitPoints = m.MaxHitPoints
			if cs.castSpell(spellCastRequest{ID: "firebolt", Definition: def, Caster: h, Cost: def.SpellPointsCost, PlayerInitiated: true, ActionProcs: true}) != castCommitted || len(g.magicProjectiles) == 0 {
				t.Fatal("no bolt launched")
			}
			p := &g.magicProjectiles[len(g.magicProjectiles)-1]
			cs.applyProjectileDamage(p, m, p.ID)
			return m.MaxHitPoints - m.HitPoints
		}
		base := cast()
		if _, _, ok := h.EquipItem(items.CreateItemFromYAML("noonstill_dial")); !ok {
			t.Fatal("equip")
		}
		boosted := character.SpellDamageBreakdown(def, h).Total
		if n := cast(); n != 2*boosted || boosted <= base || h.GetEffectiveIntellect() != 25 {
			t.Fatalf("tb=%t: before %d, after %d, base with dial %d, INT %d", tb, base, n, boosted, h.GetEffectiveIntellect())
		}
		if n := cast(); n != boosted {
			t.Fatalf("base on cooldown: %d", n)
		}
	}
}

func TestRelicPowerStormAmplification(t *testing.T) {
	cs, h, _, m := relicFight(t, true, "stormclock_scale", "sky_heart")
	m.Resistances = map[monster.DamageType]int{monster.DamageAir: 50}
	strike(cs, h, m, func(a *Arrow) { a.Damage = 100 })
	passRounds(cs.game, 1)
	if m.HitPoints != 863 {
		t.Fatalf("air should take resistance once and no second travel bonus, HP=%d", m.HitPoints)
	}
}

func TestRelicPowerWear(t *testing.T) {
	_, h, _, _ := relicFight(t, true)
	for key, want := range map[string]character.StatBonuses{
		"winterpack_mantle":  {Might: 10, Speed: 10},
		"noonstill_dial":     {Intellect: 10, Personality: 8},
		"silent_queen_cameo": {Accuracy: 10, Speed: 8},
		"inertia_engine":     {Endurance: 10},
		"red_elder_claw":     {Might: 12},
		"hoardheart_ruby":    {Might: 10, Luck: 10},
		"unblinking_eye":     {Accuracy: 10, Intellect: 10},
		"underhill_buckle":   {Endurance: 15},
		"starless_scale":     {Accuracy: 12, Intellect: 12},
		"stormclock_scale":   {Speed: 12, Luck: 12},
	} {
		clear(h.Equipment)
		base := h.EffectiveStatBlock()
		if _, _, ok := h.EquipItem(items.CreateItemFromYAML(key)); !ok {
			t.Fatalf("cannot wear %s", key)
		}
		if got := h.EffectiveStatBlock().Sub(base); got != want || len(h.RelicPowers()) != 1 {
			t.Errorf("%s bonuses %+v, want %+v", key, got, want)
		}
	}
}

func TestRelicPowerMixedDebtAndClocks(t *testing.T) {
	cs, h, _, m := relicFight(t, true, "inertia_engine", "starless_scale", "stormclock_scale")
	g := cs.game
	g.bookHeroDebt(m, h, 25, 2)
	cs.resolveIncomingDamage(m, h, 100, true, true)
	x, y := g.GetPlayerTilePosition()
	g.leaveShade(g.readyShade(), x, y)
	card := func(kind stackBadgeKind) string {
		var lines []string
		for _, b := range g.heroStackBadges(nil, h, nil) {
			if b.kind == kind {
				if len(lines) > 0 {
					t.Fatalf("duplicate badge %d", kind)
				}
				lines = b.lines(g)
			}
		}
		return strings.Join(lines, " ")
	}
	if debt := card(badgeDebt); !strings.Contains(debt, "65") || !strings.Contains(debt, "passes 40 of it") || !strings.Contains(card(badgeShadeEcho), "50%") {
		t.Fatalf("before: %s, %s", debt, card(badgeShadeEcho))
	}
	strike(cs, h, m, nil)
	rests := func() [3]bool {
		return [3]bool{g.relicGear.Rest[config.ReturnBlow].Active(), g.wraithGear.ShadeRest.Active(), g.relicGear.Rest[config.StormReturn].Active()}
	}
	if card(badgeShadeEcho) != "" || strings.Contains(card(badgeDebt), "return") || rests() != [3]bool{true, true, true} {
		t.Fatalf("after: %s, %v", card(badgeDebt), rests())
	}
	g.endPartyTurn()
	g.startPartyTurn()
	if rests()[0] {
		t.Fatal("engine cooldown lingered")
	}
	g.endPartyTurn()
	g.startPartyTurn()
	if rests() != [3]bool{} {
		t.Fatalf("stale cooldown %v", rests())
	}
}

func TestRelicPowerInterruptAndKill(t *testing.T) {
	cs, h, ally, m := relicFight(t, true, "silent_queen_cameo", "winterpack_mantle")
	g := cs.game
	strike(cs, h, m, nil)
	if m.IsSilenced() || g.relicGear.Rest[config.SwornSilence].Active() {
		t.Fatal("spent silence on ordinary melee")
	}
	m.ProjectileSpell = shadeExhibitBolt
	strike(cs, h, m, nil)
	if !m.IsSilenced() {
		t.Fatal("ranged enemy still firing")
	}
	ally.ActionsRemaining = 0
	strike(cs, h, m, func(a *Arrow) { a.DisintegrateChance = 1 })
	if m.IsAlive() || !g.relicGear.Rest[config.PackCall].Active() || ally.ActionsRemaining != 1 {
		t.Fatal("instakill failed to ready ally")
	}
}

func TestRelicPowerSurvivors(t *testing.T) {
	for _, key := range []string{"ningyo", "dragon_green"} {
		cs, h, _, victim := relicFight(t, true, "silent_queen_cameo", "inertia_engine", "stormclock_scale")
		g := cs.game
		victim.ProjectileSpell = shadeExhibitBolt
		victim.HitPoints = 35
		cs.resolveIncomingDamage(victim, h, 100, true, true)
		strike(cs, h, victim, nil)
		if victim.IsAlive() || g.relicGear.Rest[config.SwornSilence].Active() || g.relicGear.Rest[config.StormReturn].Active() {
			t.Fatal("returned damage wasted interrupt or mark")
		}
		m := spawnMonsterAtTile(g, key, TileIndex(victim.X, g.config.GetTileSize()), TileIndex(victim.Y, g.config.GetTileSize()), g.config.GetTileSize())
		m.PerfectDodge, m.ArmorClass = 0, 0
		strike(cs, h, m, nil)
		if !m.IsSilenced() || !g.relicGear.Storm.Delay.Active() {
			t.Fatalf("missed %s", key)
		}
	}
}

func TestRelicPowerBurnBoundary(t *testing.T) {
	for _, extra := range []float64{0, 1} {
		cs, h, _, m := relicFight(t, true, "red_elder_claw")
		g := cs.game
		other := spawnFoe(t, g)
		other.X = m.X + float64(h.WornPower(config.TearFlame).RelicPower.Radius)*g.config.GetTileSize() + extra
		m.ApplyBurn(g.combatRoundFrames(), relicActorID(h))
		strike(cs, h, m, nil)
		if (other.BurnFramesRemaining > 0) != (extra == 0) {
			t.Fatalf("distance beyond radius %v, burn %d", extra, other.BurnFramesRemaining)
		}
	}
}

func TestRelicPowerFlashGroup(t *testing.T) {
	cs, h, ally, m := relicFight(t, true, "winterpack_mantle", "hoardheart_ruby")
	g := cs.game
	ally.ActionsRemaining = 0
	idx := g.partyIndex(h)
	m.HitPoints = 1
	strike(cs, h, m, nil)
	if keys := g.relicFlashes[idx]; !slices.Contains(keys, "winterpack_mantle") || !slices.Contains(keys, "hoardheart_ruby") {
		t.Fatalf("missing simultaneous activations %v", keys)
	}
	g.updateInterfacePresentation()
	target := spawnFoe(t, g)
	target.HitPoints, target.MaxHitPoints, target.PerfectDodge, target.ArmorClass = 500, 500, 0, 0
	strike(cs, h, target, nil)
	if keys := g.relicFlashes[idx]; !slices.Equal(keys, []string{"hoardheart_ruby"}) {
		t.Fatalf("earlier hit flashed again: %v", keys)
	}
	for range g.framesForSeconds(relicFlashSeconds) {
		g.updateInterfacePresentation()
	}
	if g.cardFxActive(fxRelic, idx) > 0 {
		t.Fatal("flash did not fade")
	}
}

func TestRelicPowerImmediateVolley(t *testing.T) {
	for _, tb := range []bool{true, false} {
		for _, hp := range []int{55, 61} {
			cs, h, _, m := relicFight(t, tb, "silent_queen_cameo", "stormclock_scale")
			g := cs.game
			const bow = "nightbriar"
			def, _ := config.GetWeaponDefinition(bow)
			burst := def.HitBurst
			chance := burst.ChancePct
			m.ProjectileSpell = shadeExhibitBolt
			m.HitPoints = hp
			h.Equipment[items.SlotMainHand] = items.CreateWeaponFromYAML(bow)
			// A primary hit for 30 followed by an instant burst for 30.
			func() {
				burst.ChancePct = 100
				defer func() { burst.ChancePct = chance }()
				strike(cs, h, m, func(a *Arrow) { a.BowKey = bow })
			}()
			survives := hp > 60
			if m.HitPoints != max(0, hp-60) || m.IsSilenced() != survives || g.relicGear.Storm.Delay.Active() != survives || g.relicGear.Rest[config.StormReturn].Active() != survives || g.relicGear.Rest[config.SwornSilence].Active() != survives {
				t.Fatalf("tb=%t HP %d -> %d, silence %t, marks %+v", tb, hp, m.HitPoints, m.IsSilenced(), g.relicGear)
			}
			if survives && g.relicGear.Storm.Damage != 22 {
				t.Fatal("marked the burst instead of the primary hit")
			}
		}
	}
}
