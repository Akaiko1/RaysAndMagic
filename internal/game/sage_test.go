package game

import (
	"encoding/json"
	"fmt"
	"maps"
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
	"ugataima/internal/spells"
	"ugataima/internal/status"
	"ugataima/internal/world"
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
	if g.useTechnique(idx, key, techniqueByHand, true) || g.pickedTechnique() == nil || g.pickedTechnique().Key != key {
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
			if s, _ := c.RareClass.Studies.Of(m.ID); !s.On(m.ID) || s.Value != d.Power[tier] || s.Clock != clock {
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
			if countCombatLog(g, want) != 1 {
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
				if !g.identifySelecting || g.menuOpen || !c.SpellState.Reuse.Ready(id) || c.SpellPoints != sp {
					t.Fatal("choosing a target must be free, even with no AP and existing recovery")
				}
				g.confirmIdentify(m)
				clock := c.SpellState.Reuse[id]
				if g.townPortalPickerOpen || !c.RareClass.Studies.On(m.ID) || c.SpellPoints != sp-g.techniqueSPCost(c, d) ||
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

// With Field Study's AUTO on, her own action first studies the nearest foe
// in reach she does not study yet: at its SP, spending no action, and the
// action still fires. Its hidden lock (auto_cooldown_seconds; 2 TB turns)
// holds the next AUTO study back, across a save, while her manual study
// ignores it. AUTO off, a study she cannot pay, or one that would leave the
// action unpaid adds nothing.
func TestFieldStudyAutoRidesHerActions(t *testing.T) {
	d := config.Technique("field_study")
	for _, tb := range []bool{false, true} {
		t.Run(fmt.Sprintf("TB=%v", tb), func(t *testing.T) {
			g, c, near := sageFight(t, tb, 9)
			far, third := fightFoe(t, g, 11), fightFoe(t, g, 12)
			c.Equipment[items.SlotMainHand] = items.CreateWeaponFromYAML("magic_dagger")
			for _, o := range g.party.Members[1:] {
				o.ActionsRemaining, o.RTCooldown = 0, 1000 // she alone can act
			}
			ih, cost := NewInputHandler(g), g.techniqueSPCost(c, d)
			attack := func(step string, wantSpent int) {
				t.Helper()
				c.RTCooldown, c.ActionsRemaining, g.actionInputStagger = 0, 2, 0
				sp, hp := c.SpellPoints, near.HitPoints
				rareInputPress(ih, tb, ebiten.KeyR)
				if near.HitPoints >= hp {
					t.Fatalf("%s: the attack did not fire", step)
				}
				if tb && c.ActionsRemaining != 1 || !tb && c.RTCooldown != g.combat.WeaponCooldownFrames(c) {
					t.Fatalf("%s: not one weapon action (actions %d, recovery %d)", step, c.ActionsRemaining, c.RTCooldown)
				}
				if spent := sp - c.SpellPoints; spent != wantSpent {
					t.Fatalf("%s: spent %d SP, want %d", step, spent, wantSpent)
				}
			}
			// pass advances turns (TB) or the seconds of as many turns (RT).
			pass := func(turns int) {
				for range turns {
					if tb {
						g.startPartyTurn()
					} else {
						passFrames(g, g.combatRoundFrames())
					}
				}
			}
			studies := func(step string, want ...*monsterPkg.Monster3D) {
				t.Helper()
				for _, m := range []*monsterPkg.Monster3D{near, far, third} {
					if got := c.RareClass.Studies.On(m.ID); got != slices.Contains(want, m) {
						t.Fatalf("%s: %s studied = %v", step, m.ID, got)
					}
				}
			}
			attack("AUTO off", 0)
			studies("AUTO off")
			c.RareClass.Automatic = map[string]bool{d.Key: true}
			c.SpellPoints = cost - 1
			attack("unpaid", 0)
			studies("unpaid")
			c.SpellPoints = 100
			attack("AUTO on", cost)
			studies("AUTO on", near)
			pass(1) // past the study's reuse, inside the AUTO lock
			attack("inside the lock", 0)
			c = restoreCharacterSave(buildCharacterSave(c))
			g.party.Members[0] = c
			attack("after a save", 0)
			if !pickFor(t, g, 0, d.Key, techniqueTarget{foe: far}) {
				t.Fatal("the manual study was refused")
			}
			studies("manual", near, far)
			pass(1)
			attack("lock over", cost)
			studies("lock over", near, far, third)
			pass(2)
			for _, m := range []*monsterPkg.Monster3D{near, far, third} {
				c.RareClass.Studies.Set(m.ID, 10, 60, g.config.GetTPS()) // outlast the lock
			}
			attack("every foe studied", 0)
			// The study gives way to an action it would leave unpaid.
			fourth, predict := fightFoe(t, g, 13), config.Technique("prediction")
			c.SpellPoints = g.techniqueSPCost(c, predict) + cost - 1
			c.RTCooldown, c.ActionsRemaining = 0, 2
			if !pickFor(t, g, 0, predict.Key, techniqueTarget{foe: near}) || c.SpellPoints != cost-1 || c.RareClass.Studies.On(fourth.ID) {
				t.Fatalf("Prediction with the study unpaid: SP %d, fourth studied %v", c.SpellPoints, c.RareClass.Studies.On(fourth.ID))
			}
			// Paid, the study takes the nearest new foe while the picked
			// technique keeps its own target: both prices, one action, the
			// lock armed.
			for _, tc := range []struct {
				key    string
				target func(fresh *monsterPkg.Monster3D) techniqueTarget
				landed func(fresh *monsterPkg.Monster3D) bool
			}{
				{predict.Key, func(*monsterPkg.Monster3D) techniqueTarget { return techniqueTarget{foe: far} },
					func(*monsterPkg.Monster3D) bool { return c.RareClass.Prediction.Target == far.ID }},
				{"marginalia", func(*monsterPkg.Monster3D) techniqueTarget { return techniqueTarget{hero: g.party.Members[1]} },
					func(*monsterPkg.Monster3D) bool { return g.party.Members[1].RareClass.Notes.From == relicActorID(c) }},
			} {
				pass(2) // the AUTO lock runs out
				fresh := fourth
				if c.RareClass.Studies.On(fresh.ID) {
					fresh = fightFoe(t, g, 10)
				}
				used := config.Technique(tc.key)
				c.SpellPoints = g.techniqueSPCost(c, used) + cost
				c.RTCooldown, c.ActionsRemaining = 0, 2
				if !pickFor(t, g, 0, tc.key, tc.target(fresh)) {
					t.Fatalf("%s refused: %q", tc.key, lastMessage(g))
				}
				if !tc.landed(fresh) || !c.RareClass.Studies.On(fresh.ID) || c.SpellPoints != 0 || c.RareClass.AutoLocks.Ready(d.Key) {
					t.Fatalf("%s beside the study: landed %v, new foe studied %v, SP left %d, lock ready %v", tc.key, tc.landed(fresh), c.RareClass.Studies.On(fresh.ID), c.SpellPoints, c.RareClass.AutoLocks.Ready(d.Key))
				}
				// One action: the free study adds no recovery to the technique's own.
				if tb && c.ActionsRemaining != 1 || !tb && c.RTCooldown != g.techniqueCooldown(c, used) {
					t.Fatalf("%s beside the study: not one action (actions %d, recovery %d)", tc.key, c.ActionsRemaining, c.RTCooldown)
				}
			}
		})
	}
}

// Her devices are actions too: a Translocator jump or a calendar summon
// carries the AUTO study of the foe already there, never the caravan nor the
// foe the summon brings, and also when focus picked other heroes (a device
// takes no focus); a jump the wall refuses spends nothing and studies
// nothing.
func TestFieldStudyAutoRidesHerDevices(t *testing.T) {
	for _, tc := range []struct {
		name, item                            string
		wall, unfocused, caravan, empty, want bool
	}{
		{"jump", "translocator", false, false, false, false, true},
		{"jump into a wall", "translocator", true, false, false, false, false},
		{"summon", "ancient_calendar", false, false, false, false, true},
		{"summon into an empty room", "ancient_calendar", false, false, false, true, false},
		{"jump while others are focused", "translocator", false, true, false, false, true},
		{"jump beside a caravan", "translocator", false, false, true, false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			g, c, foe := sageFight(t, false, 5) // behind her: the jump lands 3 tiles ahead
			if tc.wall {
				g.world.Tiles[10][11] = world.TileWall
			}
			if tc.unfocused {
				g.focusedPartyMask = 1 << 1
			}
			if tc.caravan {
				spawnTestMonsterAt(g, 9, 10).Disposition = monsterPkg.DispositionCaravan
			}
			if tc.empty {
				foe.HitPoints = 0 // no foe left to study: only the summon appears
			}
			wm := world.NewWorldManager(g.config) // the summon spawns into the loaded map
			wm.CurrentMapKey, wm.LoadedMaps = "test", map[string]*world.World3D{"test": g.world}
			setTestWorldManager(t, wm)
			c.RareClass.Automatic = map[string]bool{"field_study": true}
			carryInQuickSlot(t, g, 0, 0, items.CreateItemFromYAML(tc.item))
			sp, cost := c.SpellPoints, g.techniqueSPCost(c, config.Technique("field_study"))
			g.useQuickSlot(0, 0)
			acted := c.RTCooldown > 0
			if studied := len(c.RareClass.Studies) > 0; acted != (tc.want || tc.empty) || studied != tc.want || c.RareClass.AutoLocks.Ready("field_study") == tc.want {
				t.Fatalf("used %v, studied %v, lock armed %v; want a study %v", acted, studied, !c.RareClass.AutoLocks.Ready("field_study"), tc.want)
			}
			if tc.want && (len(c.RareClass.Studies) != 1 || !c.RareClass.Studies.On(foe.ID)) {
				t.Fatalf("studies %+v, want only the foe that stood there %s", c.RareClass.Studies, foe.ID)
			}
			if want := map[bool]int{true: cost, false: 0}[tc.want]; sp-c.SpellPoints != want {
				t.Fatalf("spent %d SP, want %d", sp-c.SpellPoints, want)
			}
		})
	}
}

// A shot the projectile cap refuses is no action, so her AUTO study does not
// ride it; the next shot that flies does.
func TestAutoStudySkipsARefusedShot(t *testing.T) {
	g, c, m := sageFight(t, false, 9)
	c.Equipment[items.SlotMainHand] = items.CreateWeaponFromYAML("oak_staff")
	wd := lookupWeaponConfigByKey("oak_staff")
	before := wd.MaxProjectiles
	wd.MaxProjectiles = 1
	t.Cleanup(func() { wd.MaxProjectiles = before })
	if !g.combat.equipmentAttackAtAngle(g.camera.Angle, false) {
		t.Fatal("fixture: the first bolt did not fly")
	}
	c.RareClass.Automatic = map[string]bool{"field_study": true}
	c.SpellPoints = 100
	if g.combat.equipmentAttackAtAngle(g.camera.Angle, false) || c.SpellPoints != 100 || c.RareClass.Studies.On(m.ID) {
		t.Fatalf("a capped shot: studied %v, SP %d; want no study and 100 SP", c.RareClass.Studies.On(m.ID), c.SpellPoints)
	}
	g.arrows = nil
	if !g.combat.equipmentAttackAtAngle(g.camera.Angle, false) || !c.RareClass.Studies.On(m.ID) {
		t.Fatal("the shot that flew carried no study")
	}
}

// A cast its effect turns down (Haste over a running Haste, a heal on a fallen
// hero) is no action: the AUTO study does not ride it and nothing is paid.
// The same Haste when it helps carries the study.
func TestAutoStudySkipsARefusedSpell(t *testing.T) {
	study := config.Technique("field_study")
	for _, tc := range []struct {
		name    string
		spell   spells.SpellID
		setup   func(g *MMGame)
		refused bool
	}{
		{"haste over a running haste", "haste", func(g *MMGame) {
			b := TimedCombatBuff{ID: "test_tempo", CombatClock: true, ExtraActions: 1}
			b.Clock.Arm(30, g.config.GetTPS())
			g.addCombatBuff(b)
		}, true},
		{"heal on a fallen hero", "heal_other", func(g *MMGame) {
			fallen := g.party.Members[1]
			fallen.HitPoints = 0
			fallen.Conditions = append(fallen.Conditions, character.ConditionDead)
		}, true},
		{"haste that helps", "haste", func(*MMGame) {}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			g, c, m := sageFight(t, false, 9)
			d, err := spells.GetSpellDefinitionByID(tc.spell)
			if err != nil {
				t.Fatal(err)
			}
			c.LearnSpell(d.ID)
			c.RareClass.Automatic = map[string]bool{study.Key: true}
			c.SpellPoints, c.MaxSpellPoints = 100, 100
			tc.setup(g)
			var cast bool
			if d.IsHeal() {
				cast = g.combat.castKnownHealOn(d.ID, d, 1)
			} else {
				cast = g.combat.castSpell(spellCastRequest{ID: d.ID, Definition: d, Caster: c, Cost: d.SpellPointsCost, PlayerInitiated: true}) == castCommitted
			}
			want := 0
			if !tc.refused {
				want = d.SpellPointsCost + g.techniqueSPCost(c, study)
			}
			if cast == tc.refused || c.RareClass.Studies.On(m.ID) == tc.refused || 100-c.SpellPoints != want {
				t.Fatalf("cast %v, studied %v, spent %d SP; want refused=%v and %d SP", cast, c.RareClass.Studies.On(m.ID), 100-c.SpellPoints, tc.refused, want)
			}
		})
	}
}

// The AUTO study runs before her weapon attack computes its damage: a page it
// records (Bestiary Intellect, Field Ink on a staff) counts in that very shot.
func TestAutoStudyPageCountsInItsAttack(t *testing.T) {
	g, c, m := sageFight(t, false, 9)
	page := config.Technique("fireburst")
	m.Key = page.Page.Sources[0]
	c.Equipment[items.SlotMainHand] = items.CreateWeaponFromYAML("oak_staff")
	setSkill(c, character.SkillBestiary, gmTier)
	setSkill(c, character.SkillFieldInk, gmTier)
	if c.KnownPages()%2 == 0 {
		c.RecordPage(config.Technique("lightning_bolt")) // the new page completes a pair
	}
	c.RareClass.Automatic = map[string]bool{"field_study": true}
	c.SpellPoints, c.RTCooldown = 100, 0
	def := lookupWeaponConfigByKey("oak_staff")
	before := g.combat.weaponBreakdown(def, c).Total
	rareInputPress(NewInputHandler(g), false, ebiten.KeyR)
	if !c.KnowsPage(page) || !c.RareClass.Studies.On(m.ID) || len(g.arrows) == 0 {
		t.Fatalf("fixture: page known %v, studied %v, shots %d", c.KnowsPage(page), c.RareClass.Studies.On(m.ID), len(g.arrows))
	}
	after := g.combat.weaponBreakdown(def, c).Total
	if after <= before {
		t.Fatalf("fixture: the page did not raise the staff's damage (%d -> %d)", before, after)
	}
	if shot := g.arrows[len(g.arrows)-1]; shot.Damage != weaponCriticalDamage(after, shot.Crit) {
		t.Fatalf("the shot carries %d (crit %v), want the damage with the new page %d", shot.Damage, shot.Crit, after)
	}
}

// A held F repeats only what needs no target: it never opens a technique's
// or a spell's picker (it may hand F to the next hero), which a fresh F press
// does.
func TestHeldFNeverOpensAPicker(t *testing.T) {
	technique := func(key string) func(*MMGame) bool {
		return func(g *MMGame) bool {
			d := g.pickedTechnique()
			return g.townPortalPickerOpen && d != nil && d.Key == key
		}
	}
	for _, tc := range []struct {
		name   string
		slot   string // a technique key, or a spell the hero learns
		spell  bool
		picked func(*MMGame) bool
	}{
		{"field_study", "field_study", false, technique("field_study")},
		{"marginalia", "marginalia", false, technique("marginalia")},
		{"ally spell", "fate", true, func(g *MMGame) bool { return g.allySpellSelecting }},
		{"identify spell", "identify_monster", true, func(g *MMGame) bool { return g.identifySelecting }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			g, c, _ := sageFight(t, false, 10)
			it, _ := config.TechniqueItem(tc.slot)
			if tc.spell {
				c.LearnSpell(spells.SpellID(tc.slot))
				var err error
				if it, err = spells.CreateSpellItem(spells.SpellID(tc.slot)); err != nil {
					t.Fatal(err)
				}
			}
			c.Equipment[items.SlotQuickAction] = it
			ih := NewInputHandler(g)
			ih.pendingRepeat = rtActSlotted
			ih.performPendingRepeat()
			if tc.picked(g) || g.townPortalPickerOpen || g.allySpellSelecting || g.identifySelecting {
				t.Fatal("a held F opened the picker")
			}
			g.selectedChar, g.actionInputStagger = 0, 0 // the repeat may hand F on
			rareInputCast(g, ih, false)
			if !tc.picked(g) {
				t.Fatal("a fresh F did not open the picker")
			}
		})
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
			c.RareClass.Studies.Set(m.ID, 20, 15, g.config.GetTPS())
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
				if g.useTechnique(0, tc.key, techniqueByHand, true) || g.pickTechnique != "" {
					t.Fatal("the technique went on to its use or picker")
				}
			} else if pickFor(t, g, 0, tc.key, *tc.pick(g, c, m)) {
				t.Fatal("a wrong pick closed the picker")
			}
			if got := lastMessage(g); got != tc.want(m) {
				t.Fatalf("said %q, want %q", got, tc.want(m))
			}
			if c.SpellPoints != sp || c.RTCooldown != 0 || !c.SpellState.Reuse.Ready(config.TechniqueID(tc.key)) || !slices.Equal(c.RareClass.Studies, before.Studies) || c.RareClass.Ward != before.Ward {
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
	if !g.useTechnique(0, "fireburst", techniqueByHand, true) {
		t.Fatalf("Fireburst refused: %q", lastMessage(g))
	}
	base := loreHit(c, "fireburst")
	study, _ := c.RareClass.Studies.Of(m.ID)
	if got, want := hp-m.HitPoints, studied(base, study.Value); got != want {
		t.Fatalf("studied foe lost %d, want %d", got, want)
	}
	if got := otherHP - other.HitPoints; got != base {
		t.Fatalf("unstudied foe lost %d, want %d", got, base)
	}
}

// Marginalia lends the sage's studies to another hero: that hero's hits on a
// foe the sage studies gain its study, one charge per action, and every hit
// of the action that spent the last charge rides it. The notes need no study
// to be given and ride every study she holds; hits on another foe, or while
// she studies nothing, neither gain nor spend. They end with their charges or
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
	if carrier.RareClass.Notes != notes || countCombatLog(g, uitext.Text("combat.notes", c.Name, carrier.Name)) != 1 {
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
	study, _ := c.RareClass.Studies.Of(m.ID)
	boosted := studied(base, study.Value)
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

	// bench puts a new hero on the reserve and returns their index.
	bench := func() int {
		g.party.Reserve = append(g.party.Reserve, character.CreateCharacter("Bench", character.ClassKnight, g.config))
		return len(g.party.Reserve) - 1
	}
	cases := []struct {
		name      string
		change    func()
		on        []*monsterPkg.Monster3D // the foes the notes ride after the change
		wantNotes bool
	}{
		{"the study ended", func() { c.RareClass.Studies = nil }, nil, true},
		{"a second study", func() { g.studyFoe(c, config.Technique("field_study"), c.TechniqueTier(), other) }, []*monsterPkg.Monster3D{m, other}, true},
		{"the sage left and came back", func() {
			if !g.swapRosterMember(0, bench()) || !g.swapRosterMember(0, len(g.party.Reserve)-1) || g.party.Members[0] != c {
				t.Fatal("fixture: the sage did not leave and come back")
			}
		}, nil, false},
		{"the sage left the party", func() {
			if !g.swapRosterMember(0, bench()) {
				t.Fatal("fixture: the sage was not benched")
			}
		}, nil, false},
	}
	// A benched carrier holds notes too; they end with the sage's leaving.
	benched := character.CreateCharacter("Benched", character.ClassKnight, g.config)
	g.party.Reserve = append(g.party.Reserve, benched)
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if g.party.Members[0] != c {
				t.Fatal("fixture: the sage is not in the party")
			}
			for _, h := range []*character.MMCharacter{carrier, benched} {
				h.RareClass.Notes = character.LoreNotes{Key: "marginalia", From: relicActorID(c), Charges: 2}
			}
			c.RareClass.Studies.Set(m.ID, 20, 15, g.config.GetTPS())
			tc.change()
			g.tickPartyClocks(false)
			for _, h := range []*character.MMCharacter{carrier, benched} {
				if kept := h.RareClass.Notes.Charges == 2; kept != tc.wantNotes {
					t.Fatalf("%s: notes kept = %v, want %v (%+v)", h.Name, kept, tc.wantNotes, h.RareClass.Notes)
				}
			}
			for _, foe := range []*monsterPkg.Monster3D{m, other} {
				want := base
				if slices.Contains(tc.on, foe) {
					mark, _ := c.RareClass.Studies.Of(foe.ID)
					want = studied(base, mark.Value)
				}
				if got := hit(attack(), foe); got != want {
					t.Fatalf("hit on %s dealt %d, want %d", foe.ID, got, want)
				}
			}
			if len(tc.on) == 0 && tc.wantNotes && carrier.RareClass.Notes.Charges != 2 {
				t.Fatal("notes with no study to ride spent a charge")
			}
		})
	}
}

// A flask's burst is one action: its victims share one note charge, and a
// last charge carries every victim of the burst that spends it.
func TestMarginaliaOneChargePerBurst(t *testing.T) {
	const pct = 20
	burst := func(charges int) (lost [2]int, left int) {
		g, sage, m := sageFight(t, false, 11)
		other := fightFoeAt(t, g, 11, 11)
		h := g.party.Members[1]
		for _, foe := range []*monsterPkg.Monster3D{m, other} {
			sage.RareClass.Studies.Set(foe.ID, pct, 15, g.config.GetTPS())
		}
		if charges > 0 {
			grantNotes(sage, h, "marginalia", charges)
		}
		hp := [2]int{m.HitPoints, other.HitPoints}
		g.combat.detonateFlask(&FlaskProjectile{ID: "flask", Key: "fire_flask", Attacker: h, Damage: 50, Radius: 64, LifeTime: 10, Active: true}, m.X, (m.Y+other.Y)/2)
		return [2]int{hp[0] - m.HitPoints, hp[1] - other.HitPoints}, h.RareClass.Notes.Charges
	}
	base, _ := burst(0)
	if base[0] <= 0 || base[1] <= 0 {
		t.Fatalf("fixture: the burst missed a foe: %v", base)
	}
	for _, charges := range []int{1, 2} {
		lost, left := burst(charges)
		for i := range lost {
			if lost[i] != studied(base[i], pct) {
				t.Fatalf("%d charges: victim %d lost %d, want %d", charges, i, lost[i], studied(base[i], pct))
			}
		}
		if left != charges-1 {
			t.Fatalf("%d charges: %d left, want %d", charges, left, charges-1)
		}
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
			sage.RareClass.Studies.Set(m.ID, 20, 15, g.config.GetTPS())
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
	sage.RareClass.Studies.Set(m.ID, 20, 15, g.config.GetTPS())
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
	if n := countCombatLog(g, uitext.Text("combat.predict_warning", c.Name)); n != 1 {
		t.Fatalf("the warning was called %d times, want 1", n)
	}
}

// An action at a monster that catches the party (a crossfire sweep) cuts
// its hit on a hero as an attack on the party would, and spends the
// prediction.
func TestPredictionCutsACrossfireOnTheParty(t *testing.T) {
	g, c, m := sageFight(t, false, 10)
	other := fightFoeAt(t, g, 10, 12)
	h := g.party.Members[1]
	isolateTrueDamageMember(h, 0)
	noPartyDodge(t, g.combat)
	pct := config.Technique("prediction").Power[c.TechniqueTier()]
	sweep := func(normal int) int {
		h.MaxHitPoints, h.HitPoints = 5000, 5000
		g.combat.monsterActionScope(m, other, func() bool {
			g.combat.monsterHitCharacter(m, h, m.Name, monsterCharacterHit{Parts: damagecalc.Parts{Normal: normal}, DamageType: "physical"})
			return true
		})
		return 5000 - h.HitPoints
	}
	want := sweep(200 * (100 - pct) / 100) // the cut hit, before any prediction
	if !pickFor(t, g, 0, "prediction", techniqueTarget{foe: m}) {
		t.Fatalf("prediction refused: %q", lastMessage(g))
	}
	if got := sweep(200); got != want || c.RareClass.Prediction.On(m.ID) {
		t.Fatalf("crossfire took %d (want %d), prediction standing %v", got, want, c.RareClass.Prediction.On(m.ID))
	}
	if got, full := sweep(200), sweep(200); got != full || got <= want {
		t.Fatalf("a spent prediction still cut: %d, full %d", got, full)
	}
}

// A champion's AoE bolt at a monster that splashes the party lands after its
// action closed, yet is that action's attack on the party: a prediction on
// the champion cuts the splash and is spent, and the opening it closed on
// the champion reopens. A rain of stars is one action too: every star that
// finds the party is cut, and only the first is answered.
func TestChampionSplashIsItsAttackOnTheParty(t *testing.T) {
	const pct = 40
	splash := func(spell string, predict bool) (lost int, predicted, open bool) {
		cs := newTestCombatSystemWithConfig(t)
		g := cs.game
		ts := g.config.GetTileSize()
		g.world = newTestWorldSized(g.config, 20, 20)
		g.camera.X, g.camera.Y = TileCenterFromTile(8, 8, ts)
		source := &monsterPkg.Monster3D{ID: "source", Name: "Caster", ChampionKey: "test", HitPoints: 10000, DamageMin: 100, DamageMax: 100}
		target := &monsterPkg.Monster3D{ID: "target", Name: "Target", Bound: true, HitPoints: 10000, MaxHitPoints: 10000, X: g.camera.X + 64, Y: g.camera.Y}
		g.world.Monsters = []*monsterPkg.Monster3D{source, target}
		g.party.Members = g.party.Members[:1]
		c := g.party.Members[0]
		isolateTrueDamageMember(c, 0)
		c.HitPoints, c.MaxHitPoints = 10000, 10000
		c.RareClass.SpentOpenings = map[string]bool{source.ID: true}
		if predict {
			c.RareClass.Prediction = character.FoeMark{Target: source.ID, Value: pct}
			c.RareClass.Prediction.Clock.Arm(60, g.config.GetTPS())
		}
		cs.spawnMonsterSpellProjectile(source, spells.SpellID(spell), monsterAttackDestination{foe: target}, ProjectileOwnerMonsterAtActor)
		p := &g.magicProjectiles[0]
		cs.resolveMonsterProjectileVsMonster(p, target, p.ID)
		if starfallOf(spell) != nil {
			if len(g.starRains) != 1 {
				t.Fatalf("%d rains opened, want 1", len(g.starRains))
			}
			rain := g.starRains[0]
			begin, end := rain.stars[0], rain.stars[len(rain.stars)-1]
			g.camera.X, g.camera.Y = TileCenterFromTile(begin.tx, begin.ty, ts)
			for range begin.land {
				g.tickStarRains()
			}
			first := 10000 - c.HitPoints
			if !c.RareClass.OpenTo(source.ID) {
				t.Fatal("the first star did not reopen the champion")
			}
			c.RareClass.SpentOpenings = map[string]bool{source.ID: true}
			g.camera.X, g.camera.Y = TileCenterFromTile(end.tx, end.ty, ts)
			for range end.land - begin.land {
				g.tickStarRains()
			}
			if second := 10000 - c.HitPoints - first; second != first {
				t.Fatalf("the second star took %d, the first %d", second, first)
			}
			if c.RareClass.OpenTo(source.ID) {
				t.Fatal("the second star answered the same action again")
			}
			c.RareClass.SpentOpenings = nil
		}
		return 10000 - c.HitPoints, c.RareClass.Prediction.On(source.ID), c.RareClass.OpenTo(source.ID)
	}
	for _, spell := range []string{"fireball", "starburst"} {
		full, _, open := splash(spell, false)
		if full <= 0 || !open {
			t.Fatalf("%s took %d HP, reopened %v: not an attack on the party", spell, full, open)
		}
		if cut, standing, _ := splash(spell, true); standing || cut >= full {
			t.Fatalf("under a prediction %s took %d (full %d), prediction standing %v", spell, cut, full, standing)
		}
	}
}

// A champion's stun shockwave cast at a summon attacks the party too when it
// reaches it: the action spends the prediction on the champion and reopens
// the opening; one that dissipates short of the party does neither.
func TestChampionShockwaveAtASummonAttacksTheParty(t *testing.T) {
	for _, attack := range []bool{true, false} {
		t.Run(fmt.Sprintf("reaches the party=%v", attack), func(t *testing.T) {
			cs := newTestCombatSystemWithConfig(t)
			g := cs.game
			def, err := spells.GetSpellDefinitionByID("darkness")
			if err != nil || def.StunRadiusTiles <= 0 {
				t.Fatalf("fixture: darkness needs a stun radius: %v", err)
			}
			tiles := 1.0 // the champion's distance from the party
			if !attack {
				tiles = def.StunRadiusTiles + 2
			}
			ts := float64(g.config.GetTileSize())
			champ := &monsterPkg.Monster3D{ID: "champ", Name: "Caster", ChampionKey: "test", HitPoints: 10000, MaxHitPoints: 10000, X: g.camera.X + tiles*ts, Y: g.camera.Y}
			summon := &monsterPkg.Monster3D{ID: "summon", Name: "Summon", Bound: true, HitPoints: 10000, MaxHitPoints: 10000, X: champ.X + ts, Y: champ.Y}
			g.world.Monsters = []*monsterPkg.Monster3D{champ, summon}
			c := g.party.Members[0]
			c.RareClass.SpentOpenings = map[string]bool{champ.ID: true}
			c.RareClass.Prediction = character.FoeMark{Target: champ.ID, Value: 40}
			c.RareClass.Prediction.Clock.Arm(60, g.config.GetTPS())
			caster := character.CreateCharacter("Champion", character.ClassSorcerer, g.config)
			cs.monsterActionScope(champ, summon, func() bool {
				cs.championCastSpell(champ, caster, "darkness", monsterAttackDestination{foe: summon})
				return true
			})
			if summon.Stun.Frames <= 0 {
				t.Fatal("fixture: the shockwave missed the summon")
			}
			if open, spent := c.RareClass.OpenTo(champ.ID), !c.RareClass.Prediction.On(champ.ID); open != attack || spent != attack {
				t.Fatalf("reopened %v, prediction spent %v; want %v", open, spent, attack)
			}
		})
	}
}

// Study and prediction last their duration, and end with their foe; notes
// outlive both and wait for the sage's next study.
func TestSageMarksEndWithTheirFoeOrTime(t *testing.T) {
	g, c, m := sageFight(t, false, 10)
	carrier := g.party.Members[1]
	tps := g.config.GetTPS()
	mark := func() {
		c.RareClass.Studies.Set(m.ID, 20, 2, tps)
		c.RareClass.Prediction.Set(m.ID, 45, 3, tps)
		carrier.RareClass.Notes = character.LoreNotes{Key: "marginalia", From: relicActorID(c), Charges: 2}
	}
	mark()
	notes := carrier.RareClass.Notes
	for range 2*tps - 1 {
		g.tickPartyClocks(false)
	}
	if !c.RareClass.Studies.On(m.ID) {
		t.Fatal("the study ended early")
	}
	g.tickPartyClocks(false)
	if c.RareClass.Studies.On(m.ID) || !c.RareClass.Prediction.On(m.ID) {
		t.Fatal("the 2 s study did not end on time, or the 3 s prediction ended with it")
	}
	g.tickPartyClocks(false)
	if carrier.RareClass.Notes != notes {
		t.Fatal("the notes ended with the study")
	}

	mark()
	m.HitPoints = 0
	g.tickPartyClocks(false)
	if len(c.RareClass.Studies) != 0 || c.RareClass.Prediction != (character.FoeMark{}) {
		t.Fatal("marks on a dead foe stayed")
	}
	if carrier.RareClass.Notes != notes {
		t.Fatal("the notes ended with the studied foe")
	}
}

// Only blows spend the pool. Time, previews, fields and hazards leave it
// intact. A recast replaces the remaining protection.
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
	d := config.Technique("circulation_shield")
	if got, want := techniqueMagnitude(c, d, g.config.GetTPS()), uitext.Text("technique.ward_power", fmt.Sprint(pool)); got != want {
		t.Fatalf("shield description %q, want %q", got, want)
	}
	if got := g.combat.previewHeroHitDamage(m, h, pool+5, true); got != 5 || h.RareClass.Ward.Absorb != pool {
		t.Fatalf("preview: %d through, pool %d; want 5 and an untouched %d", got, h.RareClass.Ward.Absorb, pool)
	}
	if got := g.combat.resolveIncomingDamage(nil, h, 10, false, false); got != 10 || h.RareClass.Ward.Absorb != pool {
		t.Fatal("a sourceless hit drew on the ward")
	}
	if got := g.combat.resolveIncomingDamage(m, h, 10, false, false); got != 10 || h.RareClass.Ward.Absorb != pool {
		t.Fatal("a hit that is no blow drew on the ward")
	}
	// The same through the sinks: a hazard and a field's school damage pass
	// the ward, a blow draws on it.
	isolateTrueDamageMember(h, 0)
	noPartyDodge(t, g.combat)
	hp := h.HitPoints
	g.combat.monsterHitCharacter(m, h, m.Name, monsterCharacterHit{Parts: damagecalc.Parts{Normal: 4}, DamageType: "physical", Hazard: true})
	g.combat.damagePartyMemberSchools(1, h, []schoolParts{{school: "fire", parts: damagecalc.Parts{Normal: 4}}}, false, m)
	if h.RareClass.Ward.Absorb != pool || h.HitPoints >= hp {
		t.Fatalf("a hazard and a field: ward %d of %d, HP %d of %d; want the ward whole and HP lost", h.RareClass.Ward.Absorb, pool, h.HitPoints, hp)
	}
	hp = h.HitPoints
	g.combat.monsterHitCharacter(m, h, m.Name, monsterCharacterHit{Parts: damagecalc.Parts{Normal: 4}, DamageType: "physical"})
	if h.RareClass.Ward.Absorb != pool-4 || h.HitPoints != hp {
		t.Fatalf("a blow through the sink: ward %d, HP %d; want %d and %d", h.RareClass.Ward.Absorb, h.HitPoints, pool-4, hp)
	}
	cast()
	if h.RareClass.Ward.Absorb != pool {
		t.Fatalf("recast left %d, want a fresh pool of %d", h.RareClass.Ward.Absorb, pool)
	}
	if got := g.combat.resolveIncomingDamage(m, h, pool-3, true, true); got != 0 || h.RareClass.Ward.Absorb != 3 {
		t.Fatalf("first blow: %d through, %d left; want 0 and 3", got, h.RareClass.Ward.Absorb)
	}
	// Ten seconds and five party turns leave the pool as it was.
	for range 10 * g.config.GetTPS() {
		g.tickPartyClocks(false)
	}
	g.ToggleTurnBasedMode()
	for range 5 {
		g.startPartyTurn()
	}
	badges := g.heroStackBadges(nil, h, nil)
	ward := func(b stackBadge) bool { return b.kind == badgeWard }
	if i := slices.IndexFunc(badges, ward); i < 0 || badges[i].lines(g)[1] != uitext.Text("technique.ward_power", "3") {
		t.Fatalf("expected a shield badge with 3 damage left, got %+v", badges)
	}
	g.ToggleTurnBasedMode()
	if got := g.combat.resolveIncomingDamage(m, h, 3, true, true); got != 0 || h.RareClass.Ward != (character.WardPool{}) {
		t.Fatalf("exact depletion: %d through, ward %+v", got, h.RareClass.Ward)
	}
	if slices.ContainsFunc(g.heroStackBadges(nil, h, nil), ward) {
		t.Fatal("shield badge remained after depletion")
	}
	cast()
	if got := g.combat.resolveIncomingDamage(m, h, pool+7, true, true); got != 7 || h.RareClass.Ward != (character.WardPool{}) {
		t.Fatalf("a blow past the pool: %d through, ward %+v; want 7 and none", got, h.RareClass.Ward)
	}
	// A weaker recast replaces a stronger pool instead of keeping the larger.
	cast()
	c.Intellect = 0
	weak := loreHit(c, "circulation_shield")
	if weak >= pool {
		t.Fatalf("setup: a recast without Intellect gives %d, not below %d", weak, pool)
	}
	cast()
	if h.RareClass.Ward.Absorb != weak {
		t.Fatalf("weaker recast left %d, want %d", h.RareClass.Ward.Absorb, weak)
	}
}

// A hero who falls loses the shield with the reactive charges: knocked out
// by a hit or a bench debt, or eradicated. One left standing keeps the shield.
func TestCirculationShieldEndsWhenTheHeroFalls(t *testing.T) {
	shield := character.WardPool{Key: "circulation_shield", Absorb: 30}
	charges := character.ReactiveCombatState{DodgeCharges: 1, Shell: 5}
	// A hazard passes the ward, so it lands on HP.
	hazard := func(g *MMGame, m *monsterPkg.Monster3D, h *character.MMCharacter, amount int) {
		g.combat.monsterHitCharacter(m, h, m.Name, monsterCharacterHit{Parts: damagecalc.Parts{Normal: amount}, DamageType: "physical", Hazard: true})
	}
	// standing is what a hero left standing keeps of the charges: a hit
	// spends the shell.
	for _, tc := range []struct {
		name     string
		fall     func(g *MMGame, m *monsterPkg.Monster3D, h *character.MMCharacter)
		lethal   bool
		standing character.ReactiveCombatState
	}{
		{"a hit short of lethal", func(g *MMGame, m *monsterPkg.Monster3D, h *character.MMCharacter) { hazard(g, m, h, h.HitPoints-1) }, false, character.ReactiveCombatState{DodgeCharges: 1}},
		{"a lethal hit", func(g *MMGame, m *monsterPkg.Monster3D, h *character.MMCharacter) { hazard(g, m, h, 9999) }, true, character.ReactiveCombatState{}},
		{"a bench debt short of lethal", func(_ *MMGame, _ *monsterPkg.Monster3D, h *character.MMCharacter) {
			settleBenchedDebts(h, []character.HeroDebt{{Amount: h.HitPoints - 1}})
		}, false, charges},
		{"a lethal bench debt", func(_ *MMGame, _ *monsterPkg.Monster3D, h *character.MMCharacter) {
			settleBenchedDebts(h, []character.HeroDebt{{Amount: h.HitPoints}})
		}, true, character.ReactiveCombatState{}},
		{"eradication", func(_ *MMGame, _ *monsterPkg.Monster3D, h *character.MMCharacter) { h.Eradicate() }, true, character.ReactiveCombatState{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			g, _, m := sageFight(t, false, 10)
			h := g.party.Members[1]
			isolateTrueDamageMember(h, 0)
			noPartyDodge(t, g.combat)
			h.RareClass.Ward, h.ReactiveCombat = shield, charges
			tc.fall(g, m, h)
			if h.IsDown() != tc.lethal {
				t.Fatalf("setup: down %v, want %v (HP %d, %v)", h.IsDown(), tc.lethal, h.HitPoints, h.Conditions)
			}
			if !tc.lethal {
				if h.RareClass.Ward != shield || h.ReactiveCombat != tc.standing {
					t.Fatalf("a standing hero kept shield %+v, charges %+v; want %+v, %+v", h.RareClass.Ward, h.ReactiveCombat, shield, tc.standing)
				}
				return
			}
			if h.RareClass.Ward != (character.WardPool{}) || h.ReactiveCombat != (character.ReactiveCombatState{}) || slices.ContainsFunc(g.heroStackBadges(nil, h, nil), func(b stackBadge) bool { return b.kind == badgeWard }) {
				t.Fatalf("a fallen hero kept the shield %+v, charges %+v", h.RareClass.Ward, h.ReactiveCombat)
			}
		})
	}
	// The Lich card's save is a roll: lethal hits until one is saved. A saved
	// hero keeps the shield, a fallen one loses it.
	t.Run("a Lich card save", func(t *testing.T) {
		g, _, m := sageFight(t, false, 10)
		g.cardSlots = [MaxCardSlots]cardSlot{}
		g.cardSlots[0].key = "lich_card"
		h := g.party.Members[1]
		isolateTrueDamageMember(h, 0)
		noPartyDodge(t, g.combat)
		saved := false
		for i := 0; i < 400 && !saved; i++ {
			h.HitPoints, h.Conditions, h.RareClass.Ward = 1, nil, shield
			hazard(g, m, h, 9999)
			saved = h.HitPoints > 0
			want := character.WardPool{}
			if saved {
				want = shield
			}
			if h.RareClass.Ward != want {
				t.Fatalf("hit %d: HP %d, shield %+v, want %+v", i, h.HitPoints, h.RareClass.Ward, want)
			}
		}
		if !saved {
			t.Fatal("the Lich card saved none of 400 lethal hits")
		}
	})
}

// A page's damage climbs one point per whole Monster Lore divisor of
// effective Intellect, rounded down: Intellect 3d-1, 3d and 3d+1 add 2, 3
// and 3 to its power.
func TestLoreDamageRoundsIntellectDown(t *testing.T) {
	div := config.Lore().IntellectDivisor
	if div < 2 {
		t.Fatalf("fixture: divisor %d leaves no rounding to check", div)
	}
	for _, tc := range []struct{ intellect, bonus int }{{3*div - 1, 2}, {3 * div, 3}, {3*div + 1, 3}} {
		t.Run(fmt.Sprint(tc.intellect), func(t *testing.T) {
			g, c := rareClassGame(t, character.ClassSage, false)
			d := config.Technique("pounce")
			c.RecordPage(d) // Bestiary counts it before the Intellect is set
			_, intellect, _, _, _, _, _ := c.GetEffectiveStats()
			c.Intellect += tc.intellect - intellect
			if _, now, _, _, _, _, _ := c.GetEffectiveStats(); now != tc.intellect {
				t.Fatalf("fixture: effective Intellect %d, want %d", now, tc.intellect)
			}
			m := fightFoeAt(t, g, 11, 10)
			if !g.useTechnique(0, d.Key, techniqueByHand, true) {
				t.Fatalf("refused: %q", lastMessage(g))
			}
			if got, want := m.MaxHitPoints-m.HitPoints, d.Power[c.TechniqueTier()]+tc.bonus; got != want {
				t.Fatalf("Intellect %d: lost %d, want %d", tc.intellect, got, want)
			}
		})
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
			if !g.useTechnique(0, tc.key, techniqueByHand, true) {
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
			used := g.useTechnique(0, "pounce", techniqueByHand, true)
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

// The notes seal states what a hit on each studied foe gains: one bonus when
// the studies agree, their spread when they differ, a wait for none.
func TestNotesBadgeStatesEveryStudy(t *testing.T) {
	g, c := rareClassGame(t, character.ClassSage, false)
	tps := g.config.GetTPS()
	carrier := g.party.Members[1]
	carrier.RareClass.Notes = character.LoreNotes{Key: "marginalia", From: relicActorID(c), Charges: 2}
	detail := func() string {
		for _, b := range g.heroStackBadges(nil, carrier, nil) {
			if b.kind == badgeNotes {
				return b.lines(g)[1]
			}
		}
		t.Fatal("no notes seal")
		return ""
	}
	if got, want := detail(), uitext.Text("badge.notes_waiting"); got != want {
		t.Fatalf("no study: %q, want %q", got, want)
	}
	c.RareClass.Studies.Set("novice", 15, 9, tps)
	c.RareClass.Studies.Set("expert", 20, 9, tps)
	if got, want := detail(), uitext.Text("badge.notes_range", 15, 20); got != want {
		t.Fatalf("two studies: %q, want %q", got, want)
	}
	c.RareClass.Studies.Set("novice", 20, 9, tps)
	if got, want := detail(), uitext.Text("badge.notes", 20); got != want {
		t.Fatalf("equal studies: %q, want %q", got, want)
	}
}

// A save keeps the recorded pages, the study and prediction marks, the
// notes (still lending the study after the load) and the ward.
func TestSageMarksSurviveASave(t *testing.T) {
	g, c := rareClassGame(t, character.ClassSage, false)
	tps := g.config.GetTPS()
	carrier := g.party.Members[1]
	c.RecordPage(config.Technique("fireburst"))
	c.RareClass.Studies.Set("foe", 20, 15, tps)
	c.RareClass.Prediction.Set("foe", 45, 9, tps)
	c.RareClass.AutoLocks.Arm("field_study", 6, tps)
	carrier.RareClass.Notes = character.LoreNotes{Key: "marginalia", From: relicActorID(c), Charges: 3}
	carrier.RareClass.Ward = character.WardPool{Key: "circulation_shield", Absorb: 33}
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
	if !sage.KnowsPage(config.Technique("fireburst")) || sage.KnowsPage(config.Technique("lightning_bolt")) || !slices.Equal(r.Studies, c.RareClass.Studies) || r.Prediction != c.RareClass.Prediction || !maps.Equal(r.AutoLocks, c.RareClass.AutoLocks) || r.AutoLocks.Ready("field_study") {
		t.Fatalf("restored pages %v, study %+v, prediction %+v, AUTO locks %+v", r.Pages, r.Studies, r.Prediction, r.AutoLocks)
	}
	if held.RareClass.Notes != carrier.RareClass.Notes || held.RareClass.Ward != carrier.RareClass.Ward {
		t.Fatalf("restored notes %+v, ward %+v", held.RareClass.Notes, held.RareClass.Ward)
	}
	// A timed shield from an older save keeps only its unspent protection.
	t.Run("legacy ward", func(t *testing.T) {
		const raw = `{"rare_class":{"ward":{"key":"circulation_shield","absorb":7,"clock":{"frames":1,"turns":1,"rate":120}}}}`
		var saved CharacterSave
		if err := json.Unmarshal([]byte(raw), &saved); err != nil {
			t.Fatal(err)
		}
		h := restoreCharacterSave(saved)
		h.RareClass.Tick(false)
		h.RareClass.Tick(true)
		if h.RareClass.Ward.Key != "circulation_shield" || h.RareClass.Ward.Take(10) != 3 {
			t.Fatalf("old shield did not absorb its remaining 7 damage: %+v", h.RareClass.Ward)
		}
	})
	// Notes or a ward whose technique left the catalog or is of another kind
	// load as none; a valid one beside it loads whole.
	t.Run("orphan pools", func(t *testing.T) {
		notes := character.LoreNotes{Key: "marginalia", From: 1, Charges: 2}
		ward := character.WardPool{Key: "circulation_shield", Absorb: 7}
		for _, tc := range []struct {
			notesKey, wardKey   string
			keepNotes, keepWard bool
		}{
			{"retired_notes", "retired_ward", false, false},
			{"circulation_shield", "marginalia", false, false},
			{"marginalia", "retired_ward", true, false},
			{"circulation_shield", "circulation_shield", false, true},
		} {
			raw := fmt.Sprintf(`{"rare_class":{"notes":{"key":%q,"from":1,"charges":2},"ward":{"key":%q,"absorb":7}}}`, tc.notesKey, tc.wardKey)
			var saved CharacterSave
			if err := json.Unmarshal([]byte(raw), &saved); err != nil {
				t.Fatal(err)
			}
			wantNotes, wantWard := character.LoreNotes{}, character.WardPool{}
			if tc.keepNotes {
				wantNotes = notes
			}
			if tc.keepWard {
				wantWard = ward
			}
			if r := restoreCharacterSave(saved).RareClass; r.Notes != wantNotes || r.Ward != wantWard {
				t.Fatalf("notes %q, ward %q: restored notes %+v, ward %+v; want %+v, %+v", tc.notesKey, tc.wardKey, r.Notes, r.Ward, wantNotes, wantWard)
			}
		}
	})
	// An older save kept a fallen hero's HP, a shield and reactive charges, and
	// beside Eradicated a lesser fall and a burn: the hero loads at 0 HP with
	// no protection, an eradicated one with Eradicated alone and no burn,
	// beside the notes that stay.
	t.Run("fallen hero", func(t *testing.T) {
		eradicated := []character.Condition{character.ConditionEradicated}
		for _, tc := range []struct{ saved, want []character.Condition }{
			{[]character.Condition{character.ConditionUnconscious}, []character.Condition{character.ConditionUnconscious}},
			{eradicated, eradicated},
			{[]character.Condition{character.ConditionUnconscious, character.ConditionEradicated, character.ConditionBurning}, eradicated},
		} {
			saved := buildCharacterSave(carrier)
			saved.HitPoints = 5
			saved.Conditions = nil
			for _, c := range tc.saved {
				saved.Conditions = append(saved.Conditions, int(c))
			}
			if slices.Contains(tc.saved, character.ConditionBurning) {
				saved.BurnFramesRemaining = 100
			}
			saved.ReactiveCombat = character.ReactiveCombatState{DodgeCharges: 1, Shell: 5}
			r := restoreCharacterSave(saved)
			if r.HitPoints != 0 || !slices.Equal(r.Conditions, tc.want) || r.BurnFramesRemaining != 0 || r.RareClass.Ward != (character.WardPool{}) || r.ReactiveCombat != (character.ReactiveCombatState{}) || r.RareClass.Notes != carrier.RareClass.Notes {
				t.Fatalf("%v: restored HP %d, conditions %v, burn %d, ward %+v, charges %+v, notes %+v", tc.saved, r.HitPoints, r.Conditions, r.BurnFramesRemaining, r.RareClass.Ward, r.ReactiveCombat, r.RareClass.Notes)
			}
		}
	})
	// An older save kept one study under "study" and had no "studies" (its
	// rare_class frozen here as written then): a live one joins the studies
	// unless that foe is studied already, a spent one is dropped, and the old
	// field is cleared either way.
	const legacyStudy = `{"target":"old_foe","value":30,"clock":{"frames":600,"turns":4,"rate":180}}`
	live := character.FoeMark{Target: "old_foe", Value: 30, Clock: status.DualClock{Frames: 600, Turns: 4, Rate: 180}}
	for _, tc := range []struct {
		name, study string
		studies     string // "" leaves the key out, as the old saves did
		want        character.FoeMarks
	}{
		{"alone", legacyStudy, "", character.FoeMarks{live}},
		{"beside another foe's study", legacyStudy, `[{"target":"foe","value":20,"clock":{"frames":900,"turns":5,"rate":180}}]`,
			character.FoeMarks{{Target: "foe", Value: 20, Clock: status.DualClock{Frames: 900, Turns: 5, Rate: 180}}, live}},
		{"that foe already studied", legacyStudy, `[{"target":"old_foe","value":10,"clock":{"frames":300,"turns":2,"rate":180}}]`,
			character.FoeMarks{{Target: "old_foe", Value: 10, Clock: status.DualClock{Frames: 300, Turns: 2, Rate: 180}}}},
		{"spent", `{"target":"old_foe","value":30}`, "", nil},
	} {
		t.Run("legacy study "+tc.name, func(t *testing.T) {
			raw, err := json.Marshal(buildCharacterSave(c))
			if err != nil {
				t.Fatal(err)
			}
			var doc map[string]json.RawMessage
			if err := json.Unmarshal(raw, &doc); err != nil {
				t.Fatal(err)
			}
			rareClass := `{"study":` + tc.study
			if tc.studies != "" {
				rareClass += `,"studies":` + tc.studies
			}
			doc["rare_class"] = json.RawMessage(rareClass + `}`)
			if raw, err = json.Marshal(doc); err != nil {
				t.Fatal(err)
			}
			var legacy CharacterSave
			if err := json.Unmarshal(raw, &legacy); err != nil {
				t.Fatal(err)
			}
			lr := restoreCharacterSave(legacy).RareClass
			if !slices.Equal(lr.Studies, tc.want) || lr.LegacyStudy != (character.FoeMark{}) {
				t.Fatalf("restored studies %+v (left %+v), want %+v", lr.Studies, lr.LegacyStudy, tc.want)
			}
		})
	}
	g.party.Members[0], g.party.Members[1] = sage, held
	if _, most := g.notesStudies(held.RareClass.Notes.From).Range(); most != 20 {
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

// A restored lock never outlasts its length as authored now (tuned since the
// save): a longer one starts over at that length, a shorter one runs on, and
// one with no length authored ends.
func TestRestoredLocksFitTheirAuthoredLength(t *testing.T) {
	_, c := rareClassGame(t, character.ClassSage, false)
	tps := config.GetTargetTPS()
	auto, refund := config.AutoCooldownSeconds("field_study"), config.Strikes().RefundLockSeconds
	if auto < 2 || refund < 2 {
		t.Fatalf("fixture: AUTO lock %d s, refund lock %d s; want both at least 2", auto, refund)
	}
	for _, tc := range []struct {
		name                   string
		autoArmed, refundArmed int
		wantAuto, wantRefund   int // seconds left after the load
	}{
		{"longer than authored", auto * 10, refund * 10, auto, refund},
		{"shorter than authored", 1, 1, 1, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c.RareClass.AutoLocks, c.RareClass.RefundLock = nil, status.DualClock{}
			c.RareClass.AutoLocks.Arm("field_study", tc.autoArmed, tps)
			c.RareClass.AutoLocks.Arm("no_such_technique", 5, tps)
			c.RareClass.RefundLock.Arm(tc.refundArmed, tps)
			r := restoreCharacterSave(buildCharacterSave(c)).RareClass
			if got := r.AutoLocks["field_study"].Frames; got != tc.wantAuto*tps {
				t.Fatalf("AUTO lock %d frames, want %d", got, tc.wantAuto*tps)
			}
			if _, kept := r.AutoLocks["no_such_technique"]; kept {
				t.Fatal("a lock with no length authored survived the load")
			}
			if got := r.RefundLock.Frames; got != tc.wantRefund*tps {
				t.Fatalf("refund lock %d frames, want %d", got, tc.wantRefund*tps)
			}
		})
	}
}
