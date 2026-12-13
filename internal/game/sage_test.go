package game

import (
	"encoding/json"
	"fmt"
	"math"
	"slices"
	"testing"

	"github.com/hajimehoshi/ebiten/v2"
	uitext "ugataima/assets/text"
	"ugataima/internal/character"
	"ugataima/internal/config"
	damagecalc "ugataima/internal/damage"
	"ugataima/internal/game/keytracker"
	"ugataima/internal/items"
	monsterPkg "ugataima/internal/monster"
	"ugataima/internal/status"
)

// sageFight is a Sage (level 10: Prediction and Marginalia owned) at tile
// (8,10) facing +X, and a foe in the party's fight at tile (tx,10).
func sageFight(t *testing.T, tb bool, tx int) (*MMGame, *character.MMCharacter, *monsterPkg.Monster3D) {
	t.Helper()
	g, c := rareClassGame(t, character.ClassSage, tb)
	g.maxMessages = 50
	return g, c, fightFoe(t, g, tx)
}

// pickFor uses technique key of hero idx on target through its picker, as a
// click on the foe or on a hero's card does; true when the use closed it.
func pickFor(t *testing.T, g *MMGame, idx int, key string, target techniqueTarget) bool {
	t.Helper()
	if g.useTechnique(idx, key, false, true) || g.pickedTechnique() == nil || g.pickedTechnique().Key != key {
		t.Fatalf("%s did not wait for its target: %q", key, lastMessage(g))
	}
	g.confirmTechniquePick(target)
	return !g.townPortalPickerOpen
}

// loreHit is page key's damage or absorb for c from the content: its power
// at c's tier plus effective Intellect / the lore's divisor.
func loreHit(c *character.MMCharacter, key string) int {
	_, intellect, _, _, _, _, _ := c.GetEffectiveStats()
	return config.Technique(key).Power[c.TechniqueTier()] + intellect/config.Lore().IntellectDivisor
}

// studied is base damage raised by a study of pct percent, rounded.
func studied(base, pct int) int { return int(math.Round(float64(base) * (1 + float64(pct)/100))) }

// Field Study marks the foe for its duration, records the page its monster
// teaches (once), and spends SP without touching the hero's action budget.
func TestFieldStudyMarksTheFoeAndRecordsItsPage(t *testing.T) {
	cases := []struct {
		name, foe, page string // page: the page this foe teaches, "" for none
		tb, recorded    bool   // recorded: the page is known before the study
	}{
		{"source of an unrecorded page", "pixie", "fireburst", false, false},
		{"source of a starter page", "puma", "pounce", true, true},
		{"source of a recorded page", "jellyfish", "lightning_bolt", false, true},
		{"a foe with no page", "goblin", "", true, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			g, c, m := sageFight(t, tc.tb, 10)
			m.Key = tc.foe
			d := config.Technique("field_study")
			tier := c.TechniqueTier()
			if tc.page == "lightning_bolt" {
				c.RecordPage(config.Technique(tc.page))
			}
			// A recorded page recomputes max SP (Bestiary): start from the
			// real maximum, not the fixture's.
			c.RecalculateMaxStatsKeepingCurrent(nil)
			sp, actions := c.SpellPoints, c.ActionsRemaining
			if !pickFor(t, g, 0, "field_study", techniqueTarget{foe: m}) {
				t.Fatalf("the study was refused: %q", lastMessage(g))
			}
			var clock status.DualClock
			clock.Arm(d.Duration[tier], g.config.GetTPS())
			if s := c.RareClass.Study; !s.On(m.ID) || s.Value != d.Power[tier] || s.Clock != clock {
				t.Fatalf("study %+v, want %d%% on %s for %ds", s, d.Power[tier], m.ID, d.Duration[tier])
			}
			if spent := sp - c.SpellPoints; spent != g.techniqueSPCost(c, d) {
				t.Fatalf("paid %d SP, want %d", spent, g.techniqueSPCost(c, d))
			}
			if c.ActionsRemaining != actions || c.RTCooldown != 0 || g.partyActionsUsed != 0 || g.partyPenaltyFreeActionsUsed != 0 {
				t.Fatalf("study spent an action: actions %d -> %d, recovery %d", actions, c.ActionsRemaining, c.RTCooldown)
			}
			want := uitext.Text("combat.study", c.Name, m.Name)
			if tc.page != "" {
				page := config.Technique(tc.page)
				if !c.KnowsPage(page) {
					t.Fatalf("%s is not known after the study", tc.page)
				}
				want = uitext.Text("combat.study_new_page", c.Name, m.Name, page.Name)
				if tc.recorded {
					want = uitext.Text("combat.study_known_page", c.Name, m.Name, page.Name)
				}
			}
			if countMessages(g, want) != 1 {
				t.Fatalf("missing %q in %q", want, g.GetCombatMessages())
			}
		})
	}
}

func TestFieldStudyPersonalReuse(t *testing.T) {
	for _, tb := range []bool{false, true} {
		for _, route := range []string{"book", "quick", "F"} {
			t.Run(fmt.Sprintf("TB=%v/%s", tb, route), func(t *testing.T) {
				g, c, m := sageFight(t, tb, 10)
				d := config.Technique("field_study")
				id := config.TechniqueID(d.Key)
				it, _ := config.TechniqueItem(d.Key)
				c.Equipment[items.SlotQuickAction], c.QuickSlots[0] = it, &it
				c.ActionsRemaining, c.RTCooldown = 0, 17
				sp := c.SpellPoints
				switch route {
				case "book":
					g.menuOpen, g.currentTab = true, TabSpellbook
					g.useTechniqueFromBook(d.Key)
				case "quick":
					g.useQuickSlot(0, 0)
				case "F":
					rareInputCast(g, NewInputHandler(g), tb)
				}
				if !g.identifySelecting || g.menuOpen || !c.SpellState.Reusable(id) || c.SpellPoints != sp {
					t.Fatal("choosing a target must be free, even with no AP and existing recovery")
				}
				g.confirmIdentify(m)
				clock := c.SpellState.Reuse[id]
				if g.townPortalPickerOpen || !c.RareClass.Study.On(m.ID) || c.SpellPoints != sp-g.techniqueSPCost(c, d) ||
					c.RTCooldown != 17 || c.ActionsRemaining != 0 || g.selectedChar != 0 || g.currentTurn != 0 ||
					clock.Frames != g.combatRoundFrames() || clock.Turns != 1 || g.spatialReuse.Active() {
					t.Fatalf("study: clock=%+v AP=%d recovery=%d SP=%d", clock, c.ActionsRemaining, c.RTCooldown, c.SpellPoints)
				}
				sp = c.SpellPoints
				g.actionInputStagger = 0
				rareInputCast(g, NewInputHandler(g), tb)
				if g.selectedChar != 0 || g.townPortalPickerOpen || c.SpellPoints != sp || lastMessage(g) != uitext.Text("spell.reuse_not_ready", d.Name) {
					t.Fatal("a repeat escaped the lock or handed the command to another hero")
				}
				other := character.CreateCharacter("Other", character.ClassSage, g.config)
				g.party.Members[1] = other
				if reason := g.techniqueRefusal(1, d.Key); reason != "" {
					t.Fatalf("other Sage was locked: %s", reason)
				}
				if tb {
					g.ToggleTurnBasedMode()
				}
				passFrames(g, 1)
				c = restoreCharacterSave(buildCharacterSave(c))
				g.party.Members[0] = c
				g.ToggleTurnBasedMode()
				if got := c.SpellState.Reuse[id]; got.Frames != clock.Frames-1 || got.Turns != 1 || g.techniqueRefusal(0, d.Key) == "" {
					t.Fatalf("load or mode switch changed the lock: %+v", got)
				}
				if tb {
					g.startPartyTurn()
				} else {
					g.ToggleTurnBasedMode()
					passFrames(g, clock.Frames-2)
					if g.techniqueRefusal(0, d.Key) == "" {
						t.Fatal("study ready a frame early")
					}
					passFrames(g, 1)
				}
				if !pickFor(t, g, 0, d.Key, techniqueTarget{foe: m}) {
					t.Fatal("study unavailable after expiry")
				}
			})
		}
	}
}

// A refused technique spends nothing and says why: before its picker (an
// unrecorded page, no foe in a page's reach) or on a wrong pick, which keeps
// the picker open.
func TestSageRefusalsSpendNothing(t *testing.T) {
	cases := []struct {
		name, key string
		setup     func(g *MMGame, c *character.MMCharacter, m *monsterPkg.Monster3D)
		pick      func(g *MMGame, c *character.MMCharacter, m *monsterPkg.Monster3D) *techniqueTarget // nil: refused before the picker
		want      func(m *monsterPkg.Monster3D) string
	}{
		{"an unrecorded page", "fireburst", nil, nil,
			func(*monsterPkg.Monster3D) string { return loreStudyText(config.Technique("fireburst")) }},
		{"study during enemy turn", "field_study", func(g *MMGame, _ *character.MMCharacter, _ *monsterPkg.Monster3D) {
			g.turnBasedMode, g.currentTurn = true, 1
		}, nil, func(*monsterPkg.Monster3D) string { return uitext.Text("technique.refusal_party_phase") }},
		{"study without SP", "field_study", func(_ *MMGame, c *character.MMCharacter, _ *monsterPkg.Monster3D) {
			c.SpellPoints = 0
		}, nil, func(*monsterPkg.Monster3D) string { return uitext.Text("technique.refusal_sp") }},
		{"no foe in the page's reach", "pounce", func(g *MMGame, c *character.MMCharacter, m *monsterPkg.Monster3D) {
			m.X, m.Y = TileCenterFromTile(14, 10, float64(g.config.GetTileSize()))
		}, nil, func(*monsterPkg.Monster3D) string { return uitext.Text("technique.refusal_no_foe") }},
		{"a foe beyond reach", "field_study", func(g *MMGame, c *character.MMCharacter, m *monsterPkg.Monster3D) {
			m.X, m.Y = TileCenterFromTile(16, 10, float64(g.config.GetTileSize()))
		}, func(g *MMGame, c *character.MMCharacter, m *monsterPkg.Monster3D) *techniqueTarget {
			return &techniqueTarget{foe: m}
		}, func(*monsterPkg.Monster3D) string { return uitext.Text("technique.invalid_foe", "7") }},
		{"notes for herself", "marginalia", func(g *MMGame, c *character.MMCharacter, m *monsterPkg.Monster3D) {
			c.RareClass.Study.Set(m.ID, 20, 15, g.config.GetTPS())
		}, func(g *MMGame, c *character.MMCharacter, m *monsterPkg.Monster3D) *techniqueTarget {
			return &techniqueTarget{hero: c}
		}, func(*monsterPkg.Monster3D) string { return uitext.Text("technique.notes_self") }},
		{"a dead hero", "circulation_shield", func(g *MMGame, c *character.MMCharacter, m *monsterPkg.Monster3D) {
			c.RecordPage(config.Technique("circulation_shield"))
			g.party.Members[1].Conditions = append(g.party.Members[1].Conditions, character.ConditionDead)
		}, func(g *MMGame, c *character.MMCharacter, m *monsterPkg.Monster3D) *techniqueTarget {
			return &techniqueTarget{hero: g.party.Members[1]}
		}, func(*monsterPkg.Monster3D) string { return uitext.Text("technique.invalid_hero") }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			g, c, m := sageFight(t, false, 10)
			if tc.setup != nil {
				tc.setup(g, c, m)
			}
			before := c.RareClass.Clone()
			sp := c.SpellPoints
			if tc.pick == nil {
				if g.useTechnique(0, tc.key, false, true) || g.pickTechnique != "" {
					t.Fatal("the technique went on to its use or picker")
				}
			} else if pickFor(t, g, 0, tc.key, *tc.pick(g, c, m)) {
				t.Fatal("a wrong pick closed the picker")
			}
			if got := lastMessage(g); got != tc.want(m) {
				t.Fatalf("said %q, want %q", got, tc.want(m))
			}
			if c.SpellPoints != sp || c.RTCooldown != 0 || !c.SpellState.Reusable(config.TechniqueID(tc.key)) || c.RareClass.Study != before.Study || c.RareClass.Ward != before.Ward {
				t.Fatal("a refusal spent SP, recovery or a mark")
			}
			for _, h := range g.party.Members {
				if h.RareClass.Notes != (character.LoreNotes{}) || h.RareClass.Ward != (character.WardPool{}) {
					t.Fatalf("%s got notes or a ward from a refusal", h.Name)
				}
			}
		})
	}
}

// A study raises the sage's damage on its foe only: one Fireburst on a
// studied and an unstudied foe.
func TestStudyRaisesTheSagesDamageOnItsFoe(t *testing.T) {
	g, c, m := sageFight(t, false, 10)
	other := fightFoeAt(t, g, 9, 11)
	c.RecordPage(config.Technique("fireburst"))
	if !pickFor(t, g, 0, "field_study", techniqueTarget{foe: m}) {
		t.Fatalf("study refused: %q", lastMessage(g))
	}
	c.RTCooldown = 0
	hp, otherHP := m.HitPoints, other.HitPoints
	if !g.useTechnique(0, "fireburst", false, true) {
		t.Fatalf("Fireburst refused: %q", lastMessage(g))
	}
	base := loreHit(c, "fireburst")
	if got, want := hp-m.HitPoints, studied(base, c.RareClass.Study.Value); got != want {
		t.Fatalf("studied foe lost %d, want %d", got, want)
	}
	if got := otherHP - other.HitPoints; got != base {
		t.Fatalf("unstudied foe lost %d, want %d", got, base)
	}
}

// Marginalia lends the sage's study to another hero: that hero's hits on the
// foe the sage studies gain it, one charge per action, and every hit of the
// action that spent the last charge rides it. The notes need no study to be
// given and follow the sage's next study; hits on another foe, or while she
// studies nothing, neither gain nor spend. They end with their charges or
// when the sage leaves the party.
func TestMarginaliaLendsTheStudy(t *testing.T) {
	g, c, m := sageFight(t, false, 10)
	other := fightFoeAt(t, g, 10, 12)
	carrier := g.party.Members[1]
	charges := config.Technique("marginalia").Power[c.TechniqueTier()]
	if !pickFor(t, g, 0, "marginalia", techniqueTarget{hero: carrier}) {
		t.Fatalf("notes without a study refused: %q", lastMessage(g))
	}
	notes := character.LoreNotes{Key: "marginalia", From: relicActorID(c), Charges: charges}
	if carrier.RareClass.Notes != notes || countMessages(g, uitext.Text("combat.notes", c.Name, carrier.Name)) != 1 {
		t.Fatalf("notes %+v, want %+v and one line", carrier.RareClass.Notes, notes)
	}
	attack := func() partyMonsterAttack {
		a := g.combat.newPartyMonsterAttack(40, 0, "physical", 0, nil, "Test blow", false, false, false)
		a.byHero(carrier)
		return a
	}
	hit := func(a partyMonsterAttack, target *monsterPkg.Monster3D) int {
		hp := target.HitPoints
		g.combat.landPartyHit(target, partyBlow{attack: a, name: "Test blow", school: "physical", kind: damageLogHit})
		return hp - target.HitPoints
	}
	base := hit(attack(), m)
	g.tickPartyClocks(false)
	if carrier.RareClass.Notes != notes {
		t.Fatalf("notes with no study to ride: %+v, want %+v kept whole", carrier.RareClass.Notes, notes)
	}
	c.RTCooldown = 0
	if !pickFor(t, g, 0, "field_study", techniqueTarget{foe: m}) {
		t.Fatalf("study refused: %q", lastMessage(g))
	}
	boosted := studied(base, c.RareClass.Study.Value)
	if got := hit(attack(), other); got != base || carrier.RareClass.Notes.Charges != charges {
		t.Fatalf("a hit on another foe dealt %d (want %d) and left %d charges", got, base, carrier.RareClass.Notes.Charges)
	}
	for action := 1; action <= charges; action++ {
		if got := hit(attack(), m); got != boosted {
			t.Fatalf("action %d dealt %d, want %d", action, got, boosted)
		}
		g.tickPartyClocks(false)
		if left := carrier.RareClass.Notes.Charges; left != charges-action {
			t.Fatalf("after action %d: %d charges, want %d", action, left, charges-action)
		}
	}
	if got := hit(attack(), m); got != base {
		t.Fatalf("spent notes still added damage: %d, want %d", got, base)
	}
	g.tickPartyClocks(false)
	if carrier.RareClass.Notes != (character.LoreNotes{}) {
		t.Fatal("spent notes stayed on the card")
	}

	cases := []struct {
		name      string
		change    func()
		on        *monsterPkg.Monster3D // the foe the notes ride after the change; nil for none
		wantNotes bool
	}{
		{"the study ended", func() { c.RareClass.Study = character.FoeMark{} }, nil, true},
		{"a new study", func() { g.studyFoe(c, config.Technique("field_study"), c.TechniqueTier(), other) }, other, true},
		{"the sage left the party", func() {
			g.party.Reserve = append(g.party.Reserve, character.CreateCharacter("Bench", character.ClassKnight, g.config))
			if !g.party.SwapActiveReserve(0, len(g.party.Reserve)-1) {
				t.Fatal("fixture: the sage was not benched")
			}
		}, nil, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if g.party.Members[0] != c {
				t.Fatal("fixture: the sage is not in the party")
			}
			carrier.RareClass.Notes = character.LoreNotes{Key: "marginalia", From: relicActorID(c), Charges: 2}
			c.RareClass.Study.Set(m.ID, 20, 15, g.config.GetTPS())
			tc.change()
			g.tickPartyClocks(false)
			if kept := carrier.RareClass.Notes.Charges == 2; kept != tc.wantNotes {
				t.Fatalf("notes kept = %v, want %v (%+v)", kept, tc.wantNotes, carrier.RareClass.Notes)
			}
			for _, foe := range []*monsterPkg.Monster3D{m, other} {
				want := base
				if foe == tc.on {
					want = studied(base, g.notesStudy(carrier.RareClass.Notes.From).Value)
				}
				if got := hit(attack(), foe); got != want {
					t.Fatalf("hit on %s dealt %d, want %d", foe.ID, got, want)
				}
			}
			if tc.on == nil && tc.wantNotes && carrier.RareClass.Notes.Charges != 2 {
				t.Fatal("notes with no study to ride spent a charge")
			}
		})
	}
}

// Two committed actions land under the same recovery counter. Neither a
// mode change nor the order in which their projectiles land merges them.
func TestMarginaliaInFlight(t *testing.T) {
	for _, tc := range []struct {
		name                     string
		switchMode, immune, soak bool
		wantSpent                int
	}{
		{"two throws", false, false, false, 2},
		{"switch before impact", true, false, false, 2},
		{"immune", false, true, false, 0},
		{"fully absorbed", false, false, true, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			g, sage, m := sageFight(t, true, 11)
			h := g.party.Members[1]
			isolateTrueDamageMember(h, 0)
			h.Equipment[items.SlotMainHand] = items.CreateWeaponFromYAML("throwing_knife")
			g.selectedChar = 1
			sage.RareClass.Study.Set(m.ID, 20, 15, g.config.GetTPS())
			grantNotes(sage, h, "marginalia", 3)
			if tc.immune {
				m.Resistances = map[monsterPkg.DamageType]int{monsterPkg.DamagePhysical: 100}
			}
			if tc.soak {
				m.SoakDamage = m.MaxHitPoints
				m.Soak.Arm(15, g.config.GetTPS())
			}
			for range 2 {
				if !g.combat.EquipmentMeleeAttack() {
					t.Fatal("throw refused")
				}
				g.commitWeaponAction()
			}
			if h.ActionsRemaining != 0 || h.RareClass.Notes.Charges != 3 || len(g.arrows) != 2 {
				t.Fatal("two actions must leave both shots in flight with no charge spent yet")
			}
			if tc.switchMode {
				g.ToggleTurnBasedMode()
			}
			flyShots(t, g, &GameLoop{game: g})
			if !m.WasAttacked || (m.HitPoints < m.MaxHitPoints) != (tc.wantSpent > 0) || h.RareClass.Notes.Charges != 3-tc.wantSpent {
				t.Fatalf("attacked=%v HP=%d notes=%d, want %d spent", m.WasAttacked, m.HitPoints, h.RareClass.Notes.Charges, tc.wantSpent)
			}
		})
	}
}

// The blade retains its paid note even after the last charge has left the
// card, the combat clock changes and the projectile turns around.
func TestMarginaliaReturningBlade(t *testing.T) {
	g, sage, m := sageFight(t, true, 11)
	h := g.party.Members[1]
	isolateTrueDamageMember(h, 0)
	h.Equipment[items.SlotMainHand] = items.CreateWeaponFromYAML("solstice_returning_gale")
	g.selectedChar = 1
	sage.RareClass.Study.Set(m.ID, 20, 15, g.config.GetTPS())
	grantNotes(sage, h, "marginalia", 1)
	if !g.combat.EquipmentMeleeAttack() || len(g.arrows) != 1 {
		t.Fatal("returning blade did not launch")
	}
	g.commitWeaponAction()
	out := g.arrows[0].Damage
	back := out * g.arrows[0].Signature.Rule.ReturnDamagePercent / 100
	gl := &GameLoop{game: g}
	for frame := 0; frame < g.config.GetTPS() && m.HitPoints == m.MaxHitPoints; frame++ {
		flyShotsFrame(t, g, gl)
	}
	if m.MaxHitPoints-m.HitPoints != studied(out, 20) || h.RareClass.Notes.Charges != 0 {
		t.Fatalf("outward damage %d, notes %+v", m.MaxHitPoints-m.HitPoints, h.RareClass.Notes)
	}
	g.tickPartyClocks(false)
	g.ToggleTurnBasedMode()
	flyShots(t, g, gl)
	if got, want := m.MaxHitPoints-m.HitPoints, studied(out, 20)+studied(back, 20); got != want {
		t.Fatalf("blade dealt %d, want %d across both legs", got, want)
	}
}

// A prediction cuts the normal damage of its foe's next action against the
// party, then is spent; another foe's attack, an attack on a monster and an
// action that attacks no one leave it standing.
func TestPredictionCutsTheNextAttackOnTheParty(t *testing.T) {
	g, c, m := sageFight(t, false, 10)
	other := fightFoeAt(t, g, 10, 12)
	if !pickFor(t, g, 0, "prediction", techniqueTarget{foe: m}) {
		t.Fatalf("prediction refused: %q", lastMessage(g))
	}
	pct := config.Technique("prediction").Power[c.TechniqueTier()]
	full := damagecalc.Parts{Normal: 200, True: 10}
	cut := damagecalc.Parts{Normal: 200 * (100 - pct) / 100, True: 10}
	steps := []struct {
		name       string
		actor, foe *monsterPkg.Monster3D
		attacks    bool // the action attacks the party
		want       damagecalc.Parts
		standing   bool
	}{
		{"another foe's attack", other, nil, true, full, true},
		{"an attack on a monster", m, other, false, full, true},
		{"an action that attacks no one", m, nil, false, cut, true},
		{"its attack on the party", m, nil, true, cut, false},
		{"its next attack", m, nil, true, full, false},
	}
	for _, s := range steps {
		var got damagecalc.Parts
		g.combat.monsterActionScope(s.actor, s.foe, func() bool {
			got = s.actor.OutgoingDamage(full)
			if s.attacks {
				g.combat.recordMonsterPartyAttack(s.actor)
			}
			return true
		})
		if got != s.want {
			t.Fatalf("%s: damage %+v, want %+v", s.name, got, s.want)
		}
		if c.RareClass.Prediction.On(m.ID) != s.standing {
			t.Fatalf("%s: prediction standing = %v, want %v", s.name, !s.standing, s.standing)
		}
	}
	if n := countMessages(g, uitext.Text("combat.predict_warning", c.Name)); n != 1 {
		t.Fatalf("the warning was called %d times, want 1", n)
	}
}

// Study and prediction last their duration, and end with their foe; notes
// outlive both and wait for the sage's next study.
func TestSageMarksEndWithTheirFoeOrTime(t *testing.T) {
	g, c, m := sageFight(t, false, 10)
	carrier := g.party.Members[1]
	tps := g.config.GetTPS()
	mark := func() {
		c.RareClass.Study.Set(m.ID, 20, 2, tps)
		c.RareClass.Prediction.Set(m.ID, 45, 3, tps)
		carrier.RareClass.Notes = character.LoreNotes{Key: "marginalia", From: relicActorID(c), Charges: 2}
	}
	mark()
	notes := carrier.RareClass.Notes
	for range 2*tps - 1 {
		g.tickPartyClocks(false)
	}
	if !c.RareClass.Study.On(m.ID) {
		t.Fatal("the study ended early")
	}
	g.tickPartyClocks(false)
	if c.RareClass.Study.On(m.ID) || !c.RareClass.Prediction.On(m.ID) {
		t.Fatal("the 2 s study did not end on time, or the 3 s prediction ended with it")
	}
	g.tickPartyClocks(false)
	if carrier.RareClass.Notes != notes {
		t.Fatal("the notes ended with the study")
	}

	mark()
	m.HitPoints = 0
	g.tickPartyClocks(false)
	if c.RareClass.Study != (character.FoeMark{}) || c.RareClass.Prediction != (character.FoeMark{}) {
		t.Fatal("marks on a dead foe stayed")
	}
	if carrier.RareClass.Notes != notes {
		t.Fatal("the notes ended with the studied foe")
	}
}

// Circulation Shield gives a hero a pool that absorbs the damage of blows
// until it runs dry or out of time; a preview and a sourceless hit leave it
// whole, and a second cast replaces it.
func TestCirculationShieldAbsorbsBlows(t *testing.T) {
	g, c, m := sageFight(t, false, 10)
	c.RecordPage(config.Technique("circulation_shield"))
	h := g.party.Members[1]
	cast := func() {
		t.Helper()
		c.RTCooldown = 0
		if !pickFor(t, g, 0, "circulation_shield", techniqueTarget{hero: h}) {
			t.Fatalf("shield refused: %q", lastMessage(g))
		}
	}
	cast()
	pool := loreHit(c, "circulation_shield")
	if h.RareClass.Ward.Absorb != pool {
		t.Fatalf("pool %d, want %d", h.RareClass.Ward.Absorb, pool)
	}
	if got := g.combat.previewHeroHitDamage(m, h, pool+5); got != 5 || h.RareClass.Ward.Absorb != pool {
		t.Fatalf("preview: %d through, pool %d; want 5 and an untouched %d", got, h.RareClass.Ward.Absorb, pool)
	}
	if got := g.combat.resolveHeroHitDamage(nil, h, 10); got != 10 || h.RareClass.Ward.Absorb != pool {
		t.Fatal("a sourceless hit drew on the ward")
	}
	cast()
	if h.RareClass.Ward.Absorb != pool {
		t.Fatalf("a second cast left %d, want the pool %d replaced", h.RareClass.Ward.Absorb, pool)
	}
	if got := g.combat.resolveHeroHitDamage(m, h, pool-3); got != 0 || h.RareClass.Ward.Absorb != 3 {
		t.Fatalf("first blow: %d through, %d left; want 0 and 3", got, h.RareClass.Ward.Absorb)
	}
	if got := g.combat.resolveHeroHitDamage(m, h, 10); got != 7 || h.RareClass.Ward != (character.WardPool{}) {
		t.Fatalf("second blow: %d through, ward %+v; want 7 and none", got, h.RareClass.Ward)
	}
	cast()
	for range config.Technique("circulation_shield").Duration[c.TechniqueTier()] * g.config.GetTPS() {
		g.tickPartyClocks(false)
	}
	if h.RareClass.Ward != (character.WardPool{}) {
		t.Fatal("the ward outlived its time")
	}
}

// Each damaging page reaches its own area and lays its rider on every foe
// it hurt: the party at (8,10) faces +X.
func TestLorePagesReachTheirArea(t *testing.T) {
	cases := []struct {
		key        string
		hit, miss  [][2]int
		burn, slow bool
	}{
		{key: "pounce", hit: [][2]int{{11, 10}}, miss: [][2]int{{12, 10}, {8, 12}}},
		{key: "lightning_bolt", hit: [][2]int{{14, 10}}, miss: [][2]int{{9, 13}}},
		{key: "fireburst", hit: [][2]int{{10, 10}, {6, 10}, {8, 12}}, miss: [][2]int{{12, 10}}},
		{key: "burning_strip", hit: [][2]int{{10, 10}, {12, 10}}, miss: [][2]int{{15, 10}, {10, 12}}, burn: true},
		{key: "slowing_wave", hit: [][2]int{{11, 10}, {11, 11}}, miss: [][2]int{{9, 12}, {15, 10}}, slow: true},
	}
	for _, tc := range cases {
		t.Run(tc.key, func(t *testing.T) {
			g, c := rareClassGame(t, character.ClassSage, false)
			c.RecordPage(config.Technique(tc.key))
			var hit, miss []*monsterPkg.Monster3D
			for _, p := range tc.hit {
				hit = append(hit, fightFoeAt(t, g, p[0], p[1]))
			}
			for _, p := range tc.miss {
				miss = append(miss, fightFoeAt(t, g, p[0], p[1]))
			}
			if !g.useTechnique(0, tc.key, false, true) {
				t.Fatalf("refused: %q", lastMessage(g))
			}
			want := loreHit(c, tc.key)
			for _, m := range hit {
				if got := m.MaxHitPoints - m.HitPoints; got != want {
					t.Fatalf("foe at %.0f,%.0f lost %d, want %d", m.X, m.Y, got, want)
				}
				if tc.burn != (m.BurnFramesRemaining > 0) || tc.slow != (m.ActiveSlowPct() > 0) {
					t.Fatalf("foe at %.0f,%.0f: burning %v slowed %v", m.X, m.Y, m.BurnFramesRemaining > 0, m.ActiveSlowPct() > 0)
				}
			}
			for _, m := range miss {
				if m.HitPoints != m.MaxHitPoints || m.BurnFramesRemaining > 0 || m.ActiveSlowPct() > 0 {
					t.Fatalf("foe at %.0f,%.0f outside the area was hit", m.X, m.Y)
				}
			}
		})
	}
}

func TestSlottedPageSmartInput(t *testing.T) {
	for _, tb := range []bool{false, true} {
		for _, input := range []string{"space", "mouse"} {
			t.Run(fmt.Sprintf("TB=%v/%s", tb, input), func(t *testing.T) {
				g, ih, fp, m, tick := mouseCombatHarness(t, tb)
				h := character.CreateCharacter("Sage", character.ClassSage, g.config)
				h.SpellPoints, h.ActionsRemaining = 100, 2
				delete(h.Equipment, items.SlotMainHand)
				h.Equipment[items.SlotQuickAction], _ = config.TechniqueItem("pounce")
				g.party.Members[0], g.selectedChar = h, 0
				if input == "mouse" {
					g.camera.Angle = math.Pi / 2 // Only explicit aim reaches this target.
					fp.press()
				} else {
					g.camera.Angle = 0
					fp.moveTo(5, 5)
					ih.keys = keysPressed(ebiten.KeySpace)
					ih.heldKeys = heldOnly(ebiten.KeySpace)
				}
				tick()
				if h.SpellPoints == 100 || m.HitPoints == m.MaxHitPoints {
					t.Fatalf("unarmed Sage skipped: SP=%d, target HP=%d", h.SpellPoints, m.HitPoints)
				}
			})
		}
	}
}

func TestLorePageFiltersBeforeAiming(t *testing.T) {
	for _, tc := range []struct {
		name                string
		bound, aimed, other bool
	}{
		{"bound ally in front", true, false, true},
		{"warded boss in front", false, false, true},
		{"warded boss alone", false, false, false},
		{"explicit aim cannot redirect", true, true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			g, c, near := sageFight(t, false, 10)
			near.Bound, near.BossWarded = tc.bound, !tc.bound
			var far *monsterPkg.Monster3D
			if tc.other {
				far = fightFoeAt(t, g, 11, 11)
			}
			if tc.aimed {
				defer g.combat.beginPartyTargetAim(near)()
			}
			sp := c.SpellPoints
			want := tc.other && !tc.aimed
			used := g.useTechnique(0, "pounce", false, true)
			if used != want || (c.SpellPoints < sp) != want || near.HitPoints != near.MaxHitPoints ||
				(far != nil && far.HitPoints < far.MaxHitPoints) != want {
				t.Fatalf("Pounce used=%v SP=%d, want hit=%v", used, c.SpellPoints, want)
			}
		})
	}
}

// Space uses a slotted damaging page when it reaches a foe and otherwise
// leaves the press to the ordinary attack, silently; a page that needs a
// picked target never rides Space.
func TestSlottedPageOnSpace(t *testing.T) {
	g, c, m := sageFight(t, false, 10)
	slot := func(key string) {
		it, _ := config.TechniqueItem(key)
		c.Equipment[items.SlotQuickAction] = it
		c.RTCooldown = 0
	}
	slot("pounce")
	if handled, used := g.useSlottedRareAction(0, rtActSmart, false); !handled || !used || m.HitPoints == m.MaxHitPoints {
		t.Fatal("Space did not use the page")
	}
	c.RTCooldown = 0
	m.X, m.Y = TileCenterFromTile(16, 10, float64(g.config.GetTileSize()))
	sp, msgs := c.SpellPoints, len(g.GetCombatMessages())
	if handled, used := g.useSlottedRareAction(0, rtActSmart, false); handled || used || c.SpellPoints != sp || len(g.GetCombatMessages()) != msgs {
		t.Fatal("Space did not fall back silently with no foe in reach")
	}
	slot("field_study")
	if handled, _ := g.useSlottedRareAction(0, rtActSmart, false); handled || g.pickTechnique != "" {
		t.Fatal("Space took a picker technique")
	}
}

// A plain right-click on a monster opens its report for free while a Sage
// who can act has it within her Field Guide's reach.
func TestFieldGuideOpensTheReport(t *testing.T) {
	cases := []struct {
		name  string
		setup func(g *MMGame, sage *character.MMCharacter, m *monsterPkg.Monster3D)
		open  bool
	}{
		{"a sage in reach", nil, true},
		{"beyond reach", func(g *MMGame, sage *character.MMCharacter, m *monsterPkg.Monster3D) {
			ts := float64(g.config.GetTileSize())
			reach := g.config.Characters.Classes[character.ClassSage.Key()].InspectRangeTiles
			m.X = g.camera.X + (reach+1)*ts
		}, false},
		{"no sage", func(g *MMGame, sage *character.MMCharacter, m *monsterPkg.Monster3D) {
			g.party.Members[1] = character.CreateCharacter("Knight", character.ClassKnight, g.config)
		}, false},
		{"the sage cannot act", func(g *MMGame, sage *character.MMCharacter, m *monsterPkg.Monster3D) {
			sage.Conditions = append(sage.Conditions, character.ConditionUnconscious)
		}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			g, _, _, m, tick := mouseCombatHarness(t, false)
			sage := character.CreateCharacter("Yael", character.ClassSage, g.config)
			g.party.Members[1] = sage
			if tc.setup != nil {
				tc.setup(g, sage, m)
			}
			sp := sage.SpellPoints
			g.mouseRightClicks = []queuedClick{{x: 320, y: 220}}
			tick()
			if opened := g.identifiedMonster == m && g.townPortalPickerOpen; opened != tc.open {
				t.Fatalf("report open = %v, want %v", opened, tc.open)
			}
			for _, h := range g.party.Members {
				if h.RTCooldown != 0 {
					t.Fatalf("%s spent an action on the report", h.Name)
				}
			}
			if sage.SpellPoints != sp {
				t.Fatal("the report cost SP")
			}
		})
	}
}

// A save keeps the recorded pages, the study and prediction marks, the
// notes (still lending the study after the load) and the ward.
func TestSageMarksSurviveASave(t *testing.T) {
	g, c := rareClassGame(t, character.ClassSage, false)
	tps := g.config.GetTPS()
	carrier := g.party.Members[1]
	c.RecordPage(config.Technique("fireburst"))
	c.RareClass.Study.Set("foe", 20, 15, tps)
	c.RareClass.Prediction.Set("foe", 45, 9, tps)
	carrier.RareClass.Notes = character.LoreNotes{Key: "marginalia", From: relicActorID(c), Charges: 3}
	carrier.RareClass.Ward = character.WardPool{Key: "circulation_shield", Absorb: 33}
	carrier.RareClass.Ward.Clock.Arm(6, tps)
	roundTrip := func(h *character.MMCharacter) *character.MMCharacter {
		raw, err := json.Marshal(buildCharacterSave(h))
		if err != nil {
			t.Fatal(err)
		}
		var saved CharacterSave
		if err := json.Unmarshal(raw, &saved); err != nil {
			t.Fatal(err)
		}
		return restoreCharacterSave(saved)
	}
	sage, held := roundTrip(c), roundTrip(carrier)
	r := sage.RareClass
	if !sage.KnowsPage(config.Technique("fireburst")) || sage.KnowsPage(config.Technique("lightning_bolt")) || r.Study != c.RareClass.Study || r.Prediction != c.RareClass.Prediction {
		t.Fatalf("restored pages %v, study %+v, prediction %+v", r.Pages, r.Study, r.Prediction)
	}
	if held.RareClass.Notes != carrier.RareClass.Notes || held.RareClass.Ward != carrier.RareClass.Ward {
		t.Fatalf("restored notes %+v, ward %+v", held.RareClass.Notes, held.RareClass.Ward)
	}
	g.party.Members[0], g.party.Members[1] = sage, held
	if g.notesStudy(held.RareClass.Notes.From).Value != 20 {
		t.Fatal("the restored notes lost their sage")
	}
	badges := g.heroStackBadges(nil, held, nil)
	for _, key := range []string{held.RareClass.Notes.Key, held.RareClass.Ward.Key} {
		d := config.Technique(key)
		if !slices.ContainsFunc(badges, func(b stackBadge) bool {
			return b.technique == d && b.key == d.Kind && b.name == d.Name
		}) {
			t.Fatalf("restored badge does not use the source technique %q", key)
		}
	}
}

// The book folds every page into one Monster Lore row where its first page
// stands; Left and Right turn the pages only on that row, and Enter on a
// blank page refuses with whom to study.
func TestGrimoireRowsAndKeys(t *testing.T) {
	old := config.GlobalTechniques
	t.Cleanup(func() { config.GlobalTechniques = old })
	page := &config.LorePage{Sources: []string{"pixie"}}
	config.GlobalTechniques = &config.TechniqueConfig{Techniques: []config.TechniqueDefinition{
		{Key: "a", Book: "test"}, {Key: "p1", Book: "test", Page: page}, {Key: "b", Book: "test"},
		{Key: "p2", Book: "test", Page: page}, {Key: "other", Book: "elsewhere"},
	}}
	v := newTechniqueBookView("test")
	var rows, pages []string
	for _, d := range v.rows {
		if d == nil {
			rows = append(rows, "lore")
			continue
		}
		rows = append(rows, d.Key)
	}
	for _, d := range v.pages {
		pages = append(pages, d.Key)
	}
	if !slices.Equal(rows, []string{"a", "lore", "b"}) || !slices.Equal(pages, []string{"p1", "p2"}) || v.lore != 1 {
		t.Fatalf("rows %v pages %v lore %d", rows, pages, v.lore)
	}
	config.GlobalTechniques = old

	g, c := rareClassGame(t, character.ClassSage, false)
	press := func(k ebiten.Key) {
		ih := NewInputHandler(g)
		ih.keys = keytracker.NewWithSource(func(x ebiten.Key) bool { return x == k })
		ih.keys.BeginFrame()
		ih.handleRareBookInput()
	}
	book := newTechniqueBookView(c.Class.Key())
	g.selectedRare, g.selectedLorePage = book.lore+1, 0
	press(ebiten.KeyRight)
	if g.selectedLorePage != 0 {
		t.Fatal("Right turned a page off the Monster Lore row")
	}
	press(ebiten.KeyUp)
	if g.selectedRare != book.lore {
		t.Fatalf("Up selected row %d, want the lore row %d", g.selectedRare, book.lore)
	}
	press(ebiten.KeyLeft)
	if g.selectedLorePage != len(book.pages)-1 {
		t.Fatalf("Left from the first page went to %d, want the last", g.selectedLorePage)
	}
	press(ebiten.KeyRight)
	if g.selectedLorePage != 0 {
		t.Fatal("Right from the last page did not wrap to the first")
	}
	blank := slices.IndexFunc(book.pages, func(d *config.TechniqueDefinition) bool { return !c.KnowsPage(d) })
	g.selectedLorePage = blank
	sp := c.SpellPoints
	press(ebiten.KeyEnter)
	if c.SpellPoints != sp || lastMessage(g) != loreStudyText(book.pages[blank]) {
		t.Fatalf("Enter on a blank page: %q", lastMessage(g))
	}
}
