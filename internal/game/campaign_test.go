package game

import (
	"encoding/json"
	"fmt"
	"image"
	"math"
	"reflect"
	"slices"
	"strings"
	"testing"

	"ugataima/internal/character"
	"ugataima/internal/config"
	damagecalc "ugataima/internal/damage"
	"ugataima/internal/monster"
	"ugataima/internal/status"
	"ugataima/internal/storage"
)

func TestCampaignDistributions(t *testing.T) {
	d := monster.MonsterDefinition{Challenge: map[string]string{"life_tap": "support", "arc": "lead", "lock_on": "fixed"}}
	for _, c := range []struct {
		level config.Difficulty
		sig   string
		want  []monster.ActionShare
	}{
		{config.Normal, "", []monster.ActionShare{{ID: "", Percent: 100}}},
		{config.Hard, "", []monster.ActionShare{{ID: "", Percent: 60}, {ID: "arc", Percent: 25}, {ID: "life_tap", Percent: 15}}},
		{config.Hard, "rupture", []monster.ActionShare{{ID: "", Percent: 45}, {ID: "arc", Percent: 25}, {ID: "life_tap", Percent: 15}, {ID: "rupture", Percent: 15}}},
		{config.Impossible, "", []monster.ActionShare{{ID: "", Percent: 40}, {ID: "arc", Percent: 35}, {ID: "life_tap", Percent: 25}}},
		{config.Impossible, "rupture", []monster.ActionShare{{ID: "", Percent: 30}, {ID: "arc", Percent: 25}, {ID: "life_tap", Percent: 20}, {ID: "rupture", Percent: 25}}},
	} {
		if got := d.ActionShares(c.level, c.sig); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s %s: %+v", c.level, c.sig, got)
		}
	}
	d.Challenge["take_aim"] = "support"
	d.Challenge["follow_through"] = "lead"
	got := d.ActionShares(config.Impossible, "")
	if len(got) != 5 || got[0].Percent != 40 || got[1].ID != "arc" || math.Abs(got[1].Percent-17.5) > 1e-8 || got[4].ID != "take_aim" || got[4].Percent != 12.5 {
		t.Fatal(got)
	}
}

func TestCampaignRegularStatsAndQuota(t *testing.T) {
	g, _ := newSpecialsTestGame(t)
	for _, c := range []struct {
		d                                   config.Difficulty
		hp, lo, hi, elites, rankHP, reserve int
		gunHP, gunLo, gunHi                 int
	}{
		{config.Normal, 720, 34, 48, 0, 0, 0, 900, 46, 68},
		{config.Hard, 864, 37, 53, 5, 900, 225, 1080, 51, 75},
		{config.Impossible, 972, 43, 60, 8, 1080, 540, 1215, 58, 85},
	} {
		g.Difficulty = c.d
		var batch []*monster.Monster3D
		for i := range 40 {
			m := monster.NewMonster3DFromConfig(float64(64*i), 64, "dire_wolf", g.config)
			m.ID = fmt.Sprint(i)
			batch = append(batch, m)
		}
		g.prepareCampaignRoster(batch)
		g.prepareCampaignRoster(batch)
		n := 0
		for _, m := range batch {
			if lo, hi := m.AttackBand(); lo != c.lo || hi != c.hi {
				t.Fatalf("%s attack %d-%d, promoted %v", c.d, lo, hi, m.Challenge.Promoted)
			}
			if m.Challenge.Promoted {
				n++
				if m.Challenge.Signature == "" || m.MaxHitPoints != c.rankHP || m.Challenge.Reserve != c.reserve {
					t.Errorf("%s bad rank %+v", c.d, m.Challenge)
				}
				continue
			}
			if m.HitPoints != c.hp || m.MaxHitPoints != c.hp {
				t.Fatalf("%s regular HP %d/%d", c.d, m.HitPoints, m.MaxHitPoints)
			}
			m.BindToParty()
			if lo, hi := m.AttackBand(); lo != 34 || hi != 48 {
				t.Fatal("difficulty increased ally damage")
			}
		}
		if n != c.elites {
			t.Fatalf("%s got %d promotions", c.d, n)
		}
		// A full quota of fixed guns takes both bonuses and no rank.
		var guns []*monster.Monster3D
		for i := range 8 {
			guns = append(guns, monster.NewMonster3DFromConfig(float64(64*i), 64, "ship_turret", g.config))
		}
		g.prepareCampaignRoster(guns)
		for _, m := range guns {
			if lo, hi := m.AttackBand(); m.HitPoints != c.gunHP || m.MaxHitPoints != c.gunHP || lo != c.gunLo || hi != c.gunHi || m.Challenge.Signature != "" {
				t.Fatalf("%s gun: HP %d/%d, attack %d-%d, rank %q", c.d, m.HitPoints, m.MaxHitPoints, lo, hi, m.Challenge.Signature)
			}
		}
	}
	g.Difficulty = config.Hard
	wolf := monster.NewMonster3DFromConfig(64, 64, "wolf", g.config)
	g.prepareCampaignRoster([]*monster.Monster3D{wolf})
	if lo, hi := wolf.AttackBand(); lo != 7 || hi != 10 || wolf.MaxHitPoints != 91 || wolf.Challenge.Promoted {
		t.Fatalf("forest wolf %d HP, %d-%d", wolf.MaxHitPoints, lo, hi)
	}
}

func TestCampaignOldRosterAndSwarm(t *testing.T) {
	g, _ := newSpecialsTestGame(t)
	g.Difficulty = config.Hard
	var pack []*monster.Monster3D
	for i := range 8 {
		m := monster.NewMonster3DFromConfig(64, 64, "dire_wolf", g.config)
		m.ID = fmt.Sprint(i)
		m.Challenge.Initialized = true
		g.restoreCampaignStats(m)
		pack = append(pack, m)
	}
	hurt := monster.NewMonster3DFromConfig(64, 64, "dire_wolf", g.config)
	hurt.Challenge.Initialized = true
	hurt.HitPoints -= 19
	g.restoreCampaignStats(hurt)
	g.prepareCampaignRoster(append(pack, hurt))
	if hurt.MaxHitPoints != 864 || hurt.HitPoints != 845 || hurt.Challenge.Promoted {
		t.Fatal("lost wounds or promoted engaged enemy")
	}
	n := 0
	for _, m := range pack {
		before := m.Challenge
		if before.Promoted {
			n++
		}
		g.restoreCampaignStats(m)
		if !reflect.DeepEqual(before, m.Challenge) {
			t.Fatal("reloaded enemy re-entered rank lottery")
		}
	}
	if n != 1 {
		t.Fatalf("old Hard saves received %d elites", n)
	}
	g.Difficulty = config.Impossible
	pack = nil
	for range 3 {
		m := monster.NewMonster3DFromConfig(64, 64, "goblin", g.config)
		m.Challenge.Initialized = true
		g.restoreCampaignStats(m)
		pack = append(pack, m)
	}
	g.prepareCampaignRoster(pack)
	g.grantSwarm(pack[:2])
	if pack[0].MaxHitPoints != 68 || pack[0].Challenge.Promoted {
		t.Fatal("weak swarm replaced regular bonus or Impossible rerolled")
	}
	g.grantSwarm(pack)
	if pack[0].MaxHitPoints != 75 {
		t.Fatal("swarm stacked instead of replacing")
	}
}

func TestCampaignBadgeRoles(t *testing.T) {
	g, gl := newSpecialsTestGame(t)
	g.Difficulty, g.gameLoop = config.Hard, gl
	m := spawnSpecialsMonster(g, "troll", 3, 2)
	g.prepareCampaignMonsters()
	g.pressure.Warning = challengeWarning{Caster: m.ID, Move: "crossfire", Field: monster.TelegraphState{Warning: g.campaignClock(1)}}
	g.party.Members[0].RareClass.Prediction.Set(m.ID, 23, 3, g.config.GetTPS())
	for _, tc := range []struct{ badge, want string }{
		{config.CastBadge("crossfire"), "77% Air"},
		{config.StackBadgePrediction, "23%"},
	} {
		h := headBadgeHover{mob: m, key: worldBadgeKey{kind: tc.badge}}
		if lines := g.headBadgeLines(h); !strings.Contains(strings.Join(lines, " "), tc.want) {
			t.Fatalf("tooltip %v want %s", lines, tc.want)
		}
	}
	bare, tag := image.Rectangle{}, headTagRect(110, 50, 10, 125, 1)
	if !headBadgeContains(110, 50, 10, bare, 110, 50, 90, 50) || headBadgeContains(110, 50, 10, bare, 121, 50, 110, 50) || !headBadgeContains(110, 50, 10, tag, 130, 60, 122, 56) {
		t.Fatal("icon, gap or numeral hit")
	}
}

func TestCampaignHardCastleAndReload(t *testing.T) {
	t.Chdir("../..")
	storage.SetDataRootForTesting(t.TempDir())
	t.Cleanup(func() { storage.SetDataRootForTesting("") })
	g, wm, _ := bootOpenWorldGame(t, false)
	g.Difficulty = config.Hard
	if err := g.transitionToMap(mapTransition{mapKey: "japanese_castle", arrival: mapArrivalEntrance}); err != nil {
		t.Fatal(err)
	}
	g.prepareCampaignMonsters()
	type snapshot struct {
		hp, max, lo, hi, reserve int
		sig                      string
	}
	read := func(m *monster.Monster3D) snapshot {
		lo, hi := m.AttackBand()
		return snapshot{m.HitPoints, m.MaxHitPoints, lo, hi, m.Challenge.Reserve, m.Challenge.Signature}
	}
	want := map[string]snapshot{}
	promoted, authored := 0, 0
	for _, m := range g.world.Monsters {
		if !m.Challenge.Initialized || m.IsBoss() {
			continue
		}
		if m.Challenge.Promoted {
			promoted++
			m.Challenge.Reserve--
		}
		if m.Key == "vengeful_ningyo" {
			authored++
			if got := read(m); got != (snapshot{888, 888, 35, 53, 0, ""}) {
				t.Fatalf("authored elite on Hard: %+v", got)
			}
		}
		m.HitPoints -= 11
		want[m.ID] = read(m)
		if m.Challenge.Promoted {
			m.Challenge.AttackPct = 0 // as saved before elites had the bonus
		}
	}
	if promoted < 2 || promoted > 3 || authored == 0 {
		t.Fatalf("%d promotions, %d authored", promoted, authored)
	}
	for range 2 {
		save := g.buildSave(wm)
		if err := g.applySave(wm, &save); err != nil {
			t.Fatal(err)
		}
		for id, prior := range want {
			if m := g.monsterByID(id); m == nil || read(m) != prior {
				t.Fatalf("changed %s on reload: want %+v", id, prior)
			}
		}
	}
}

func TestCampaignCastleAndReload(t *testing.T) {
	t.Chdir("../..")
	storage.SetDataRootForTesting(t.TempDir())
	t.Cleanup(func() { storage.SetDataRootForTesting("") })
	g, wm, _ := bootOpenWorldGame(t, false)
	g.Difficulty = config.Impossible
	if err := g.transitionToMap(mapTransition{mapKey: "japanese_castle", arrival: mapArrivalEntrance}); err != nil {
		t.Fatal(err)
	}
	g.prepareCampaignMonsters()
	var promoted *monster.Monster3D
	ordinary, n, authored := 0, 0, 0
	for _, m := range g.world.Monsters {
		if m.IsBoss() {
			if m.Challenge.Bonus != 50 || m.Challenge.Signature != "" {
				t.Fatalf("boss %s: %+v", m.Key, m.Challenge)
			}
			continue
		}
		if !m.Challenge.Initialized {
			continue
		}
		if challengeDefinition(m).Elite {
			if m.Challenge.Promoted || m.Challenge.Signature == "" {
				t.Fatalf("authored %s: %+v", m.Key, m.Challenge)
			}
			authored++
		} else {
			ordinary++
			if m.Challenge.Promoted {
				promoted = m
				n++
			}
		}
	}
	if ordinary != 23 || authored != 8 || n < 4 || n > 5 {
		t.Fatalf("castle: ordinary=%d authored=%d promotions=%d", ordinary, authored, n)
	}
	m := promoted
	m.Challenge.Reserve -= 9
	m.HitPoints -= 8
	m.Challenge.Arm("arc", 2, g.config.GetTPS())
	g.pressure.Warning = challengeWarning{Caster: m.ID, Move: "rupture", Field: monster.TelegraphState{Warning: monster.WarningClock(g.config.GetTPS()), Tiles: [][2]int{{3, 4}}, Origin: [2]int{3, 4}}}
	want := g.pressure.Warning
	raw, err := json.Marshal(g.buildSave(wm))
	if err != nil {
		t.Fatal(err)
	}
	var save GameSave
	if err = json.Unmarshal(raw, &save); err != nil {
		t.Fatal(err)
	}
	g.Difficulty = config.Normal
	if err = g.applySave(wm, &save); err != nil {
		t.Fatal(err)
	}
	g.prepareCampaignMonsters()
	restored := g.monsterByID(m.ID)
	if g.CampaignDifficulty() != config.Impossible || !reflect.DeepEqual(g.pressure.Warning, want) || restored == nil || restored.MaxHitPoints != m.MaxHitPoints || restored.HitPoints != m.HitPoints || !reflect.DeepEqual(restored.Challenge, m.Challenge) {
		t.Fatalf("lost or doubled rank, reserve, cooldown, warning or HP on reload: %v, %+v", g.Difficulty, g.pressure.Warning)
	}
}

// endCampaignPartyTurn: the party's turn runs out and the monsters' begins.
func endCampaignPartyTurn(g *MMGame) {
	g.currentTurn = 0
	g.tickCampaign(true)
	g.currentTurn = 1
}

func TestCampaignOpeningAndPressure(t *testing.T) {
	for _, turn := range []bool{false, true} {
		g, gl := newSpecialsTestGame(t)
		g.gameLoop, g.turnBasedMode, g.Difficulty = gl, turn, config.Impossible
		m := spawnSpecialsMonster(g, "vengeful_ningyo", 4, 2)
		other := spawnSpecialsMonster(g, "vengeful_ningyo", 5, 2)
		g.refreshMonsterAIState()
		g.prepareCampaignMonsters()
		m.Challenge.Signature = "rupture"
		g.currentTurn = 1
		g.campaignOpeners()
		if g.pressure.Warning.Caster != m.ID || !m.Challenge.Opener || other.Challenge.Opener || m.Challenge.Reserve == 0 {
			t.Fatalf("turn=%v opener %+v", turn, g.pressure.Warning)
		}
		if !g.combat.runChallengeCast(m, turn) || g.pressure.Warning.Caster == "" || m.Challenge.Reserve == 0 {
			t.Fatal("early release")
		}
		placePlayerAtTile(g, 2, 3, 64)
		endCampaignPartyTurn(g)
		if !g.combat.runChallengeCast(m, true) || g.pressure.Warning.Caster != "" || m.Challenge.Reserve > 0 {
			t.Fatal("miss did not consume the release")
		}
		g.campaignOpeners()
		if other.Challenge.Opener {
			t.Fatal("warning during recovery")
		}
		endCampaignPartyTurn(g)
		m.Telegraph = monster.TelegraphState{Warning: g.campaignClock(1), Tiles: [][2]int{g.campaignTile()}}
		g.campaignOpeners()
		if other.Challenge.Opener {
			t.Fatal("warning over another foe's zone under the party")
		}
		m.Telegraph.TargetID = "summon" // the same zone, aimed at a creature
		g.campaignOpeners()
		if !other.Challenge.Opener {
			t.Fatal("second warning never opened")
		}
		m.Telegraph = monster.TelegraphState{}
		other.Silence = g.campaignClock(1)
		g.currentTurn = 0
		g.watchCampaign() // the next frame, the party's turn still on
		if g.pressure.Warning.Caster != "" || !other.Challenge.Opener || other.Challenge.Reserve == 0 {
			t.Fatal("interruption lost the reserve or refunded the opener")
		}
		if !turn {
			continue
		}
		endCampaignPartyTurn(g)
		if g.canAnnounce() {
			t.Fatal("the turn after an interruption was not free")
		}
		endCampaignPartyTurn(g)
		if !g.canAnnounce() {
			t.Fatal("still resting after a whole free turn")
		}
	}
}

func TestCampaignSwarmGuardAndSummons(t *testing.T) {
	g, gl := newSpecialsTestGame(t)
	g.Difficulty = config.Hard
	pack := []*monster.Monster3D{}
	for i := range 3 {
		pack = append(pack, spawnSpecialsMonster(g, "goblin", 5+i, 5))
	}
	boss := monster.NewMonster3DFromConfig(6*64+32, 6*64+32, "orc_hero_boss", g.config)
	called := map[*monster.Monster3D][3]int{ // max HP, attack band
		g.combat.spawnBossAdd(boss, "masked_huntress", 4*64+32, 4*64+32):  {960, 48, 73},
		g.combat.spawnBossAdd(boss, "deathbound_mummy", 2*64+32, 5*64+32): {2484, 53, 73},
	}
	guard := spawnSpecialsMonster(g, "elf_swordsman", 3, 2)
	ally := spawnSpecialsMonster(g, "elf_archer", 4, 2)
	g.prepareCampaignMonsters()
	g.refreshMonsterAIState()
	gl.game.grantSwarm(pack)
	if pack[0].MaxHitPoints != 63 {
		t.Fatal("swarm eligibility")
	}
	for m, want := range called {
		if lo, hi := m.AttackBand(); m.HitPoints != want[0] || m.MaxHitPoints != want[0] || lo != want[1] || hi != want[2] || challengeEngaged(m) {
			t.Fatalf("%s called by a boss: HP %d/%d, attack %d-%d, %+v", m.Key, m.HitPoints, m.MaxHitPoints, lo, hi, m.Challenge)
		}
	}
	pack[0].HitPoints = 37
	g.grantSwarm(pack)
	if pack[0].HitPoints != 37 {
		t.Fatal("healed on rejoin")
	}
	g.campaignOpeners()
	if g.directRecipient(ally, nil, nil) != guard || g.directRecipient(ally, nil, nil) != ally {
		t.Fatal("guard did not intercept exactly once")
	}
	g.tickCampaign(true)
	g.campaignOpeners()
	if g.directRecipient(ally, nil, nil) != ally {
		t.Fatal("relinked guard")
	}
	guard.HitPoints = 0
	ally.Challenge.Guard = guard.ID
	ally.Challenge.Arm("cover", 2, g.config.GetTPS())
	if g.directRecipient(ally, nil, nil) != ally {
		t.Fatal("a fallen guard intercepted another hit before removal")
	}
	// Last: the ally lands on a random tile and draws the enemies near it.
	own := g.combat.spawnPartyAlly("masked_huntress", spellSummonOwnerPrefix+"test")
	g.prepareCampaignMonsters()
	if lo, hi := own.AttackBand(); own.MaxHitPoints != 800 || lo != 44 || hi != 66 {
		t.Fatalf("the party's own summon changed: %d HP, %d-%d", own.MaxHitPoints, lo, hi)
	}
	elite := pack[0]
	own.X, own.Y = elite.X, elite.Y-64
	elite.Challenge.Reserve, elite.AIFoe = 9, own
	if !g.combat.commitMonsterAttack(elite, monsterAttackDestination{foe: own}, monsterAttackTurn) || elite.Challenge.Reserve != 0 {
		t.Fatalf("a blow on a creature left the opening shield at %d", elite.Challenge.Reserve)
	}
}

// The first open attack pays for a whole cast, even on a two-hit enemy.
// The following pass and a switch to real time cannot reopen that decision.
func TestCampaignOneDecision(t *testing.T) {
	for _, level := range []config.Difficulty{config.Normal, config.Hard, config.Impossible} {
		g, gl := newSpecialsTestGame(t)
		g.gameLoop, g.Difficulty, g.turnBasedMode = gl, level, true
		m := spawnSpecialsMonster(g, "treant", 3, 2)
		g.prepareCampaignMonsters()
		g.refreshMonsterAIState()
		if level == config.Impossible {
			m.Challenge.Signature = ""
		}
		draws := 0
		g.combat.challengeRoll = func() float64 { draws++; return .625 }
		m.State = monster.StateAttacking
		if !g.combat.commitMonsterAttack(m, monsterAttackDestination{}, monsterAttackTurn) {
			t.Fatalf("%s attack not committed", level)
		}
		if level == config.Normal {
			if draws != 0 || g.pressure.Starts != 0 {
				t.Fatal("Normal consumed a difficulty draw")
			}
			continue
		}
		if draws != 1 || g.pressure.Starts != 1 || g.pressure.Warning.Move != "crushing_blow" {
			t.Fatalf("%s attack rolled %d: %+v", level, draws, g.pressure)
		}
		if !g.combat.runChallengeCast(m, true) {
			t.Fatal("cast allowed another swing")
		}
		g.turnBasedMode = false
		g.tickCampaign(false)
		if !g.combat.runChallengeCast(m, false) || !g.pressure.Warning.Field.Warning.Active() {
			t.Fatal("a mode change released early")
		}
		g.tickCampaign(true)
		g.turnBasedMode = true
		if !g.combat.runChallengeCast(m, true) || g.pressure.Warning.Move != "" || draws != 1 {
			t.Fatal("release should have no new draws")
		}
	}
}

func TestCampaignRootKeepsTheNativeAttack(t *testing.T) {
	for _, cadence := range []monsterAttackCadence{monsterAttackRealtime, monsterAttackTurn} {
		for _, root := range []bool{false, true} {
			g, gl := newSpecialsTestGame(t)
			g.gameLoop, g.Difficulty, g.turnBasedMode = gl, config.Hard, cadence == monsterAttackTurn
			m := spawnSpecialsMonster(g, "bronze_gatekeeper", 3, 2)
			m.Abilities.RootParty.Chance = 0
			if root {
				m.Abilities.RootParty.Chance = 1
			}
			g.prepareCampaignMonsters()
			g.refreshMonsterAIState()
			m.State, m.StateTimer = monster.StateAttacking, 1
			draws := 0
			g.combat.challengeRoll = func() float64 { draws++; return .9 }
			if !g.combat.commitMonsterAttack(m, monsterAttackDestination{}, cadence) {
				t.Fatalf("cadence %v: gatekeeper did not attack", cadence)
			}
			if g.partyRooted() != root || g.pressure.Starts != 1 || m.Challenge.Active("shield_breaker") == root || draws > 1 || (draws == 0) != root {
				t.Fatalf("cadence %v root %v: rooted %v, starts %d, draws %d, cooldowns %v", cadence, root, g.partyRooted(), g.pressure.Starts, draws, m.Challenge.Cooldowns)
			}
		}
	}
}

func TestCampaignBossHP(t *testing.T) {
	g, _ := newSpecialsTestGame(t)
	n := 0
	for key, d := range monster.MonsterConfig.Monsters {
		if !d.Boss {
			continue
		}
		n++
		for i, level := range config.Difficulties {
			g.Difficulty = level
			m := monster.NewMonster3DFromConfig(96, 96, key, g.config)
			g.prepareCampaignRoster([]*monster.Monster3D{m})
			g.prepareCampaignRoster([]*monster.Monster3D{m})
			want := (d.MaxHitPoints*(4+i) + 2) / 4
			if m.MaxHitPoints != want || m.HitPoints != want || m.Challenge.Signature != "" || m.Challenge.Reserve != 0 || m.DamageMax != d.DamageMax {
				t.Fatalf("%s boss %s max HP %d, want %d, damage %d", level, key, m.MaxHitPoints, want, m.DamageMax)
			}
		}
	}
	if n == 0 {
		t.Fatal("no bosses loaded")
	}
}

func TestCampaignBudgetAndBlockedChoices(t *testing.T) {
	g, gl := newSpecialsTestGame(t)
	g.Difficulty, g.gameLoop, g.turnBasedMode = config.Hard, gl, true
	m := spawnSpecialsMonster(g, "treant", 3, 2)
	a := spawnSpecialsMonster(g, "treant", 4, 2)
	g.prepareCampaignMonsters()
	g.refreshMonsterAIState()
	g.tickCampaign(true)
	draws := 0
	g.combat.challengeRoll = func() float64 { draws++; return .625 }
	// A locked move leaves the native basic action intact. Neither the
	// remaining entangle share nor a second attack gets another roll.
	m.Challenge.Arm("crushing_blow", 2, g.config.GetTPS())
	for range 2 {
		if !g.combat.commitMonsterAttack(m, monsterAttackDestination{}, monsterAttackTurn) {
			t.Fatal("missed basic")
		}
	}
	if draws != 1 || g.pressure.Starts != 0 {
		t.Fatalf("draws=%d, starts=%d", draws, g.pressure.Starts)
	}
	g.bookChallenge(m, "rend")
	if g.challengeBudget("rend", false) || !g.challengeBudget("arc", false) {
		t.Fatal("same move limit")
	}
	g.countNative(a)
	if g.challengeBudget("arc", false) {
		t.Fatal("native did not count against the party-wide limit")
	}
	g.tickCampaign(true)
	if !g.challengeBudget("rend", false) || !m.Challenge.Active("rend") {
		t.Fatal("individual cooldown and party limit confused")
	}
}

func TestCampaignBossCast(t *testing.T) {
	for _, level := range []config.Difficulty{config.Hard, config.Impossible} {
		for _, key := range []string{"old_samurai", "sakura_jorogumo", "orc_hero_boss"} {
			g, gl := newSpecialsTestGame(t)
			g.gameLoop, g.turnBasedMode, g.Difficulty = gl, true, level
			m := spawnSpecialsMonster(g, key, 4, 2)
			m.BossDormant, m.BossWarded = false, false
			aggro(m)
			m.JoinPlayerFight()
			g.prepareCampaignMonsters()
			g.refreshMonsterAIState()
			g.campaignOpeners()
			if m.Challenge.Opener {
				t.Fatal("opened before mandatory summons")
			}
			m.SummonFirstDone = true
			g.currentTurn = 1
			g.campaignOpeners()
			if g.pressure.Warning.Move != "ground_break" {
				t.Fatalf("%s %s: no opener (behavior %v, targeting %v, shield %v)", level, key, m.CurrentAIBehavior(), m.TargetsParty(), m.IsDamageInvulnerable())
			}
			endCampaignPartyTurn(g)
			if !g.combat.runChallengeCast(m, true) || g.pressure.Warning.Move != "" {
				t.Fatal("failed to release")
			}
			for range config.Balance().Campaign.BreakRounds {
				endCampaignPartyTurn(g)
			}
			if got := g.combat.runChallengeCast(m, true); got != (level == config.Impossible) {
				t.Fatalf("repeat %s %s = %v", level, key, got)
			}
		}
	}
}

func TestCampaignTrackingAndBlackout(t *testing.T) {
	g, gl := newSpecialsTestGame(t)
	g.gameLoop, g.turnBasedMode, g.Difficulty = gl, true, config.Impossible
	m := spawnSpecialsMonster(g, "masked_huntress", 5, 2)
	g.prepareCampaignMonsters()
	g.refreshMonsterAIState()
	g.tickCampaign(true)
	shot := func() int { return g.combat.campaignBasic(m, 100, true) }
	first := shot()
	m.Challenge.Used = 0 // the second belongs to a later round, the aim still being set
	if first != 100 || shot() != 100 {
		t.Fatal("unearned lock on")
	}
	g.tickCampaign(true)
	if shot() != 160 || shot() != 100 {
		t.Fatal("not exactly one lock on")
	}
	placePlayerAtTile(g, 2, 3, 64)
	g.watchCampaign() // a frame later the party is back, in the same turn
	placePlayerAtTile(g, 2, 2, 64)
	g.tickCampaign(true)
	if m.Challenge.Tracking || shot() != 100 {
		t.Fatal("track survived movement")
	}
	h := g.party.Members[0]
	h.HitPoints, h.MaxHitPoints = 10, 100
	g.pressure.Blackout = map[uint64]status.DualClock{relicActorID(h): g.campaignClock(2)}
	g.combat.healMember(0, 15)
	g.settleVampiricHit(h, 10, 100)
	if h.HitPoints != 23 {
		t.Fatalf("expected half healing with half-up rounding, got %d", h.HitPoints)
	}
	for _, ally := range g.party.Members {
		ally.HitPoints, ally.MaxHitPoints = 50, 100
	}
	g.combat.sharePartyLife(40)
	if h.HitPoints != 55 || g.party.Members[1].HitPoints != 60 {
		t.Fatalf("Shared Life left %d HP under a blackout and %d beside it, want 55 and 60", h.HitPoints, g.party.Members[1].HitPoints)
	}
	for _, ally := range g.party.Members {
		ally.HitPoints = 96
	}
	g.combat.sharePartyLife(120)
	if h.HitPoints != 100 {
		t.Fatalf("Shared Life with HP to spare left %d under a blackout, want 100", h.HitPoints)
	}
	h.HitPoints = 55
	g.tickCampaign(true)
	g.tickCampaign(true)
	g.combat.healMember(0, 15)
	if h.HitPoints != 70 {
		t.Fatal("blackout did not expire")
	}
}

func TestCampaignOldSaveStartsNormal(t *testing.T) {
	t.Chdir("../..")
	storage.SetDataRootForTesting(t.TempDir())
	t.Cleanup(func() { storage.SetDataRootForTesting("") })
	g, wm, _ := bootOpenWorldGame(t, true)
	save := g.buildSave(wm)
	save.Difficulty = ""
	g.Difficulty = config.Impossible
	g.pressure.Starts = 2
	g.prepareCampaignMonsters()
	if err := g.applySave(wm, &save); err != nil {
		t.Fatal(err)
	}
	if g.CampaignDifficulty() != config.Normal || g.pressure.Starts != 0 {
		t.Fatal("previous difficulty leaked into a legacy save")
	}
	for _, m := range g.world.Monsters {
		if m.Challenge.Initialized {
			t.Fatalf("legacy %s gained a challenge", m.Key)
		}
	}
}

// On Hard and Impossible HP runs below zero, and past -120 the hero is dead: 0
// HP, no other status and nothing left running. On Normal the fall ends it.
func TestCampaignFallenHeroCanDie(t *testing.T) {
	unconscious, dead := character.ConditionUnconscious, character.ConditionDead
	for _, tc := range []struct {
		name          string
		difficulty    config.Difficulty
		hp, blow, end int // blow 0: a turn of poison, a point a second
		state         character.Condition
	}{
		{"blow", config.Hard, 50, 171, 0, dead},
		{"last point", config.Hard, 50, 170, -120, unconscious},
		{"poison", config.Hard, -118, 0, 0, dead},
		{"normal", config.Normal, 50, 500, 0, unconscious},
	} {
		t.Run(tc.name, func(t *testing.T) {
			g, gl := newSpecialsTestGame(t)
			g.gameLoop, g.turnBasedMode, g.Difficulty = gl, true, tc.difficulty
			h := g.party.Members[0]
			isolateTrueDamageMember(h, 0)
			h.HitPoints, h.MaxHitPoints = tc.hp, 100
			if tc.hp <= 0 {
				h.AddCondition(unconscious)
			}
			h.ApplyPoison(config.CombatRoundSeconds * config.GetTargetTPS())
			if tc.blow > 0 {
				g.combat.monsterHitCharacter(nil, h, "Troll", monsterCharacterHit{
					Parts: damagecalc.Parts{Normal: tc.blow}, DamageType: "physical", IgnoresArmor: true,
				})
			} else {
				g.startPartyTurn()
			}
			for _, hero := range []*character.MMCharacter{h, restoreCharacterSave(buildCharacterSave(h))} {
				if hero.HitPoints != tc.end || !hero.HasCondition(tc.state) {
					t.Fatalf("%d HP, %v; want %d, %v", hero.HitPoints, hero.Conditions, tc.end, tc.state)
				}
				if tc.state == dead && (len(hero.Conditions) != 1 || hero.PoisonFramesRemaining != 0) {
					t.Fatalf("the dead keep %v and %d frames of poison", hero.Conditions, hero.PoisonFramesRemaining)
				}
			}
			if tc.difficulty == config.Normal {
				if g.startPartyTurn(); h.HitPoints != 0 || h.IsGone() {
					t.Fatalf("poison goes on after the fall on Normal: %d HP, %v", h.HitPoints, h.Conditions)
				}
			}
		})
	}
}

// campaignScene is a fight on Impossible against foes whose attack takes
// exactly 100 HP and heroes of 1000 HP who neither dodge nor resist. The party
// stands in the middle of tile 2,2.
type campaignScene struct {
	t  *testing.T
	g  *MMGame
	gl *GameLoop
	ms []*monster.Monster3D
}

func newCampaignScene(t *testing.T, key string, tiles ...[2]int) *campaignScene {
	t.Helper()
	g, gl := newSpecialsTestGame(t)
	s := &campaignScene{t: t, g: g, gl: gl}
	g.gameLoop, g.Difficulty = gl, config.Impossible
	placePlayerAtTile(g, 2, 2, g.config.GetTileSize())
	for _, h := range g.party.Members {
		isolateTrueDamageMember(h, 0)
	}
	s.heal(1000)
	for _, at := range tiles {
		s.ms = append(s.ms, spawnSpecialsMonster(g, key, at[0], at[1]))
	}
	g.refreshMonsterAIState()
	g.prepareCampaignMonsters()
	for _, m := range s.ms {
		m.DamageMin, m.DamageMax, m.TrueDamage = 80, 80, 0 // 100 with the bonus of Impossible
		m.Challenge.Signature = ""
	}
	return s
}

func (s *campaignScene) heal(hp int) {
	for _, h := range s.g.party.Members {
		h.HitPoints, h.MaxHitPoints = hp, 1000
	}
}

// lost lists what the heroes hurt since heal(hp) lost, the largest loss first.
func (s *campaignScene) lost(hp int) []int {
	out := []int{}
	for _, h := range s.g.party.Members {
		if n := hp - h.HitPoints; n != 0 {
			out = append(out, n)
		}
	}
	slices.SortFunc(out, func(a, b int) int { return b - a })
	return out
}

// roll makes m's next decision come out as move, "" being an ordinary attack.
func (s *campaignScene) roll(m *monster.Monster3D, move string) {
	s.g.combat.challengeRoll = func() float64 {
		at := 0.
		for _, share := range challengeDefinition(m).ActionShares(s.g.Difficulty, "") {
			if share.ID == move {
				return (at + share.Percent/2) / 100
			}
			at += share.Percent
		}
		s.t.Fatalf("%s never rolls %q", m.Key, move)
		return 0
	}
}

// strike is one real-time attack of m on healed heroes, its shots landed: the
// HP the party lost.
func (s *campaignScene) strike(m *monster.Monster3D) int {
	s.t.Helper()
	s.heal(1000)
	s.attack(m)
	flyShots(s.t, s.g, s.gl)
	return s.taken()
}

// taken is what the party has lost since heal(1000).
func (s *campaignScene) taken() int { return 1000*len(s.g.party.Members) - partyHPSum(s.g) }

func (s *campaignScene) attack(m *monster.Monster3D) {
	s.t.Helper()
	m.State, m.StateTimer, m.AttackCDFrames = monster.StateAttacking, 1, 0
	if !s.g.combat.commitMonsterAttack(m, monsterAttackDestination{}, monsterAttackRealtime) {
		s.t.Fatalf("%s did not attack", m.Name)
	}
}

// Every move an ordinary foe gets on Hard and Impossible, through its own
// attack or approach: whom it hurts, for how much, and the mark it leaves.
func TestCampaignMoves(t *testing.T) {
	alone, contact := [][2]int{{4, 2}}, [][2]int{{3, 2}}
	for _, tc := range []struct {
		move, key       string
		tiles           [][2]int
		approach, flies bool
		hp              int
		lost            []int
	}{
		{"volley", "goblin", [][2]int{{4, 2}, {4, 3}}, true, true, 1000, []int{140}},
		{"pounce", "wolf", alone, true, false, 1000, []int{125}},
		{"entangle", "kappa", alone, true, false, 1000, []int{70}},
		{"hunting_cry", "wolf", [][2]int{{4, 2}, {3, 2}}, true, false, 1000, []int{}},
		{"shockwave", "troll", contact, false, false, 1000, []int{50, 50, 50, 50}},
		{"rend", "giant_spider", contact, false, false, 1000, []int{150}},
		{"rend", "giant_spider", contact, false, false, 400, []int{190}},
		{"shield_breaker", "skeleton", contact, false, false, 1000, []int{135}},
		{"follow_through", "kasa_obake", contact, false, false, 1000, []int{150}},
		{"split_shot", "bandit", alone, false, true, 1000, []int{85, 85}},
		{"arc", "isis", alone, false, true, 1000, []int{125, 55}},
		{"life_tap", "lich", alone, false, true, 1000, []int{140}},
	} {
		t.Run(fmt.Sprintf("%s at %d HP", tc.move, tc.hp), func(t *testing.T) {
			s := newCampaignScene(t, tc.key, tc.tiles...)
			g, m := s.g, s.ms[0]
			for _, m := range s.ms {
				m.Abilities = monster.MonsterDefinition{}.Abilities // their own riders and specials stay out
			}
			m.MaxHitPoints, m.HitPoints = 1000, 200
			s.heal(tc.hp)
			s.roll(m, tc.move)
			if !tc.approach {
				s.attack(m)
			} else {
				m.State, m.Silence = monster.StatePursuing, g.campaignClock(1)
				if g.combat.challengeApproach(m, false) {
					t.Fatal("a silenced one used its move")
				}
				m.Silence, m.Challenge.Used = status.DualClock{}, 0
				if !g.combat.challengeApproach(m, false) {
					t.Fatal("nothing done on the approach")
				}
			}
			if tc.flies {
				if g.projectileCount() != 1 || len(s.lost(tc.hp)) != 0 {
					t.Fatalf("%d shots in flight, heroes lost %v before one arrived", g.projectileCount(), s.lost(tc.hp))
				}
				if tc.move == "volley" && g.arrows[0].BowKey != config.Balance().Campaign.VolleyWeapon {
					t.Errorf("threw %q", g.arrows[0].BowKey)
				}
				flyShots(t, g, s.gl)
			}
			if got := s.lost(tc.hp); !slices.Equal(got, tc.lost) {
				t.Fatalf("heroes lost %v, want %v", got, tc.lost)
			}
			mended := 0
			if tc.move == "life_tap" {
				mended = 91 // 65% of 140
			}
			if m.HitPoints != 200+mended {
				t.Errorf("it stands at %d HP, want %d", m.HitPoints, 200+mended)
			}
			switch tc.move {
			case "pounce":
				if !g.combat.monsterMeleeAdjacentToParty(m) {
					t.Error("leapt, but not to the party")
				}
			case "entangle":
				placePlayerAtTile(g, 2, 3, g.config.GetTileSize())
				g.breakTether()
				if got := s.lost(tc.hp); !slices.Equal(got, []int{180}) { // 70 caught, 110 for the step
					t.Errorf("after a step the heroes lost %v", got)
				}
			case "hunting_cry":
				s.roll(s.ms[1], "")
				for _, want := range []int{150, 150, 100} {
					if got := s.strike(s.ms[1]); got != want {
						t.Errorf("the pack's hit took %d, want %d", got, want)
					}
				}
			case "shield_breaker":
				i := slices.IndexFunc(g.party.Members, func(h *character.MMCharacter) bool { return h.HitPoints < tc.hp })
				if b := g.pressure.Breach[g.party.Members[i].ActorID]; b.Charges != 1 || b.Percent != 50 {
					t.Errorf("armor open for %d hits at %d%%", b.Charges, b.Percent)
				}
			}
		})
	}
}

// Every skill the difficulty always adds, through the monster's own action:
// first is the action it raises, then the next one, which it must leave alone.
func TestCampaignTraits(t *testing.T) {
	poisoned := func(s *campaignScene) (n int) {
		for _, h := range s.g.party.Members {
			if h.HasCondition(character.ConditionPoisoned) {
				n++
			}
			h.RemoveCondition(character.ConditionPoisoned)
		}
		return n
	}
	// A chance raised from nothing: counts the rounds whose first attack did it
	// and the rounds whose second one did.
	overRounds := func(s *campaignScene, rounds int, did func() bool) (first, second int) {
		for range rounds {
			s.g.tickCampaign(true)
			for _, n := range []*int{&first, &second} {
				s.heal(1000)
				s.attack(s.ms[0])
				if did() {
					*n = 1
				}
				s.g.clearProjectiles()
			}
		}
		return first, second
	}
	groupShot := func(targets int) func(s *campaignScene) (int, int) {
		return func(s *campaignScene) (int, int) {
			a := slices.Clone(s.ms[0].Abilities.PartyAttacks)
			a[0].Chance = 0
			s.ms[0].Abilities.PartyAttacks = a
			return overRounds(s, 300, func() bool { return len(s.lost(1000)) == targets })
		}
	}
	twice := func(s *campaignScene) (int, int) {
		m := s.ms[len(s.ms)-1]
		s.roll(m, "")
		return s.strike(m), s.strike(m)
	}
	telegraph := func(s *campaignScene) {
		a := *s.ms[0].Abilities.Telegraph
		a.DamagePercent = 100
		s.ms[0].Abilities.Telegraph = &a
		if !s.g.combat.beginTelegraph(s.ms[0], &a) {
			s.t.Fatal("no warning")
		}
		for s.ms[0].Telegraph.Warning.Active() {
			s.g.tickMonsterTelegraphs(false)
		}
	}
	for _, tc := range []struct {
		trait, key    string
		tiles         [][2]int
		run           func(s *campaignScene) (first, second int)
		first, second int
	}{
		{"avenge", "goblin", [][2]int{{3, 3}, {3, 2}}, func(s *campaignScene) (int, int) {
			s.ms[0].Challenge.Contact = true
			s.ms[0].HitPoints = 0
			s.g.combat.finishMonsterKill(s.ms[0])
			return twice(s)
		}, 170, 100},
		{"ambush", "puma", [][2]int{{5, 2}}, func(s *campaignScene) (int, int) {
			runTBMonsterTurns(s.g, s.gl, 1)
			s.g.turnBasedMode = false
			leap := s.taken()
			s.roll(s.ms[0], "")
			return leap, s.strike(s.ms[0])
		}, 140, 100},
		{"first strike", "grandfather_clock", [][2]int{{3, 2}}, twice, 160, 100},
		{"deep toll bolt", "bell_wraith", [][2]int{{4, 2}}, func(s *campaignScene) (int, int) {
			s.ms[0].Abilities.BellActions.TelegraphPercent = 0
			return twice(s)
		}, 120, 120},
		{"deep toll drain", "bell_wraith", [][2]int{{4, 2}}, func(s *campaignScene) (int, int) {
			b := &s.ms[0].Abilities.BellActions
			b.TelegraphPercent, b.DrainPercent, b.Drain.DamagePercent = 0, 100, 100
			return twice(s) // the second is the bolt: the drain rests
		}, 150, 120},
		{"mending", "kitsune_onmyoji", [][2]int{{5, 2}, {5, 3}}, func(s *campaignScene) (int, int) {
			healer, ally := s.ms[0], s.ms[1]
			healer.Abilities.AllyHeal.Chance, healer.Abilities.AllyHeal.Amount = 1, 100
			mend := func() int {
				ally.HitPoints = 100
				s.attack(healer)
				return ally.HitPoints - 100
			}
			return mend(), mend()
		}, 150, 100},
		{"reinforce", "solstice_flow_automaton", [][2]int{{3, 2}, {4, 2}}, func(s *campaignScene) (int, int) {
			telegraph(s)
			return s.ms[1].SoakDamage, s.ms[0].SoakDamage
		}, 60, 0}, // a quarter of 80+80 is 40, half as much again on Impossible
		{"channel", "solstice_sunscarab", [][2]int{{3, 2}}, func(s *campaignScene) (int, int) {
			telegraph(s)
			hurt := s.lost(1000)
			return slices.Max(append(hurt, 0)), len(hurt)
		}, 120, 4},
		{"venom", "thief_bug", [][2]int{{3, 2}}, func(s *campaignScene) (int, int) {
			s.ms[0].Abilities.Poison.Chance = 0
			return overRounds(s, 200, func() bool { return poisoned(s) > 0 })
		}, 1, 0},
		{"surge", "pixie", [][2]int{{4, 2}}, groupShot(4), 1, 0},
		{"sharpshooter", "ashigaru_firelock", [][2]int{{4, 2}}, groupShot(2), 1, 0},
	} {
		t.Run(tc.trait, func(t *testing.T) {
			s := newCampaignScene(t, tc.key, tc.tiles...)
			if first, second := tc.run(s); first != tc.first || second != tc.second {
				t.Fatalf("first %d, then %d; want %d, then %d", first, second, tc.first, tc.second)
			}
		})
	}
}

// Each cast lands on the heroes it named, for its own share of a 100-point
// attack, and leaves its own mark.
func TestCampaignSignatureRelease(t *testing.T) {
	for _, tc := range []struct {
		move         string
		heroes, lost int
	}{
		{"rupture", 4, 105}, {"crossfire", 4, 90}, {"blackout", 4, 65},
		{"sunder", 1, 180}, {"blood_tithe", 1, 170}, {"soul_chain", 2, 135},
		{"reprisal", 1, 145}, {"war_cry", 0, 0},
		{"take_aim", 1, 240}, {"crushing_blow", 1, 260},
	} {
		t.Run(tc.move, func(t *testing.T) {
			key, at := "vengeful_ningyo", [2]int{4, 2}
			switch tc.move { // an archer's cast and one struck at arm's length
			case "take_aim":
				key = "elf_archer"
			case "crushing_blow":
				at[0] = 3
			}
			s := newCampaignScene(t, key, at)
			g, m := s.g, s.ms[0]
			g.turnBasedMode, g.currentTurn = true, 1
			m.HitPoints = 200
			m.Challenge.Signature = tc.move
			g.campaignOpeners()
			if w := g.pressure.Warning; w.Caster != m.ID || w.Move != tc.move || !m.Challenge.Active(tc.move) || challengeEffect(tc.move, g.Difficulty.Tier()) == "" {
				t.Fatalf("missing cast, cost or description: %+v", w)
			}
			if tc.move == "reprisal" {
				claim := &noteClaim{}
				for range 3 {
					g.directRecipient(m, claim, nil)
				}
				if g.pressure.Warning.Strikes != 1 {
					t.Fatal("counted a volley more than once")
				}
			}
			endCampaignPartyTurn(g)
			if !g.combat.runChallengeCast(m, true) || g.pressure.Warning.Caster != "" || m.Challenge.Reserve != 0 || !g.pressure.Recovery.Active() {
				t.Fatal("release failed to spend the action or clear the warning")
			}
			hurt := 0
			for _, h := range g.party.Members {
				lost := 1000 - h.HitPoints
				if lost == 0 {
					continue
				}
				hurt++
				breach := g.pressure.Breach[h.ActorID]
				if lost != tc.lost || g.pressure.Blackout[h.ActorID].Active() != (tc.move == "blackout") || (breach.Charges == 2 && breach.Percent == 50) != (tc.move == "sunder") {
					t.Errorf("%s lost %d, want %d, breach %+v", h.Name, lost, tc.lost, breach)
				}
			}
			mended := 0
			if tc.move == "blood_tithe" {
				mended = tc.lost
			}
			if hurt != tc.heroes || m.HitPoints != 200+mended || m.Challenge.Active("empowered") != (tc.move == "war_cry") {
				t.Fatalf("hurt %d heroes, want %d, caster at %d, empowered %v", hurt, tc.heroes, m.HitPoints, m.Challenge.Active("empowered"))
			}
		})
	}
}

// In real time too whoever has announced a move stands until it lands, a second
// and a quarter later however fresh its last attack, then walks on. A tether has
// bitten already, and its caster comes closer with it.
func TestCampaignCasterStands(t *testing.T) {
	for _, tc := range []struct {
		move   string
		stands bool
	}{
		{"rupture", true},
		{"entangle", false},
	} {
		t.Run(tc.move, func(t *testing.T) {
			s := newCampaignScene(t, "goblin", [2]int{6, 2})
			g, m := s.g, s.ms[0]
			m.IsEngagingPlayer, m.WasAttacked, m.Challenge.Opener = true, true, true
			if !g.combat.announceChallenge(m, tc.move) {
				t.Fatal("not announced")
			}
			walked := func(frames int, on func() bool) bool {
				x, y := m.X, m.Y
				for range frames {
					if !on() {
						break
					}
					g.frameCount++
					monsterFrame(t, g, s.gl)
					g.tickPartyRoot(false)
				}
				return m.X != x || m.Y != y
			}
			second := g.config.GetTPS()
			up := func() bool { return g.pressure.Warning.Caster == m.ID }
			wait := 10 * second
			if tc.stands {
				m.AttackCDFrames = 2 * second
				if moved := walked(second+second/4-1, up); moved || !up() || s.taken() != 0 {
					t.Fatalf("before its time: moved %v, still up %v, the party lost %d HP", moved, up(), s.taken())
				}
				wait = 2
			}
			if moved := walked(wait, up); moved == tc.stands || up() {
				t.Fatalf("moved %v with the warning up, still up %v", moved, up())
			}
			if tc.stands && (s.taken() == 0 || !walked(second, func() bool { return true })) {
				t.Fatalf("the party lost %d HP to the strike, and its caster never walked on", s.taken())
			}
		})
	}
}

// A move through whole enemy turns of both turn styles: one blow of the same
// strength. In Classic it follows its own swing, lands before the party's turn,
// and dies with the one who swung.
func TestCampaignTurnStyles(t *testing.T) {
	const fast, classic, killed = "Fast", "Classic", "Classic, killed in the swing"
	for _, tc := range []struct {
		move, key string
		turns     int // the enemy turn that strikes
		lost      []int
	}{
		{"rupture", "vengeful_ningyo", 2, []int{105, 105, 105, 105}},
		{"rupture", "solstice_ember_elemental", 2, []int{105, 105, 105, 105}}, // with a marked strike of its own ready
		{"volley", "goblin", 1, []int{100}},
		{"pounce", "wolf", 1, []int{125}},
	} {
		for _, style := range []string{fast, classic, killed} {
			t.Run(tc.key+" "+tc.move+" in "+style, func(t *testing.T) {
				s := newCampaignScene(t, tc.key, [2]int{4, 2})
				g, m := s.g, s.ms[0]
				strike := m.Abilities.Telegraph
				m.Abilities = monster.MonsterDefinition{}.Abilities // its own riders and specials stay out
				m.Abilities.Telegraph = strike
				g.turnBasedMode, g.combatPreferences.ClassicTurnBased = true, style != fast
				flyShotsFrame(t, g, s.gl)
				if tc.turns > 1 {
					m.Challenge.Signature = tc.move
				} else {
					s.roll(m, tc.move)
				}
				enemyTurn := func() {
					g.forfeitPartyTurn()
					s.gl.updateMonstersTurnBased()
				}
				stood := [2]float64{m.X, m.Y}
				for range tc.turns - 1 {
					enemyTurn()
					classicUntil(t, s.gl, func() bool { return g.currentTurn == 0 })
				}
				marked := g.pressure.Warning.Caster
				if s.taken() != 0 || (marked == m.ID) != (tc.turns > 1) {
					t.Fatalf("before the blow the party lost %d HP, marked by %q", s.taken(), marked)
				}
				m.AttackAnimFrames = 0
				enemyTurn()
				if style != fast {
					classicUntil(t, s.gl, func() bool { return m.AttackAnimFrames > 0 })
					if s.taken() != 0 || g.projectileCount() != 0 || g.currentTurn != 1 || g.pressure.Warning.Caster != marked {
						t.Fatalf("no swing of its own: %d HP lost, %d shots, turn %d, warning %+v", s.taken(), g.projectileCount(), g.currentTurn, g.pressure.Warning)
					}
				}
				want := tc.lost
				if style == killed {
					m.HitPoints, want = 0, []int{}
				}
				classicUntil(t, s.gl, func() bool { return g.currentTurn == 0 })
				if style == fast {
					flyShots(t, g, s.gl)
				}
				if tc.turns > 1 && stood != [2]float64{m.X, m.Y} {
					t.Fatal("the caster walked instead of waiting for its strike")
				}
				if got := s.lost(1000); !slices.Equal(got, want) || g.projectileCount() != 0 || g.classicBusy() || g.pressure.Warning.Caster != "" {
					t.Fatalf("heroes lost %v, want %v; %d shots, busy %v, warning %+v", got, want, g.projectileCount(), g.classicBusy(), g.pressure.Warning)
				}
				if strike == nil || style == killed {
					return
				}
				enemyTurn()
				classicUntil(t, s.gl, func() bool { return g.currentTurn == 0 })
				if !m.Telegraph.Warning.Active() {
					t.Fatal("its own marked strike did not follow the cast")
				}
			})
		}
	}
}
