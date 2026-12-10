package character

import (
	"strings"
	"testing"
	"ugataima/internal/config"
	"ugataima/internal/stats"
)

// SameHeroName is HeroNameKey equality, case aside, for any pair.
func TestSameHeroName(t *testing.T) {
	for _, pair := range [][2]string{
		{"Elara", "elara"}, {"Elara", "ELARA"}, {"Elara", "Elar"}, {"Elara", "Elarb"}, {"", ""}, {"", "Elara"},
		{"\u00c6rwyn", "\u00e6rwyn"}, {"\u03a3", "\u03c3"}, {"\u03c2", "\u03c3"}, {"\xff", "\xfe"},
	} {
		want := HeroNameKey(pair[0]) == HeroNameKey(pair[1])
		if got := SameHeroName(pair[0], pair[1]); got != want {
			t.Errorf("SameHeroName(%q, %q) = %v, want %v", pair[0], pair[1], got, want)
		}
	}
}

// A save finds its hero by ActorID among every hero, captives too, and an ID
// no hero has finds nobody even where the name fits. A save from before the
// ID names the hero, and the trap goes where the build that wrote it put it:
// the last of the name in the party and the reserve, a captive only failing
// those.
func TestSavedHero(t *testing.T) {
	hero := func(name string, id uint64) *MMCharacter { return &MMCharacter{Name: name, ActorID: id} }
	active, reserve, captive := hero("Nyra", 1), hero("Nyra", 2), hero("Nyra", 3)
	loner := hero("Sora", 4)
	for _, tc := range []struct {
		name  string
		party Party
		id    uint64
		want  *MMCharacter
	}{
		{"an ID finds a captive", Party{Members: []*MMCharacter{active}, Captive: []*MMCharacter{captive}}, 3, captive},
		{"an unknown ID finds nobody", Party{Members: []*MMCharacter{active}}, 9, nil},
		{"by name: the reserve's namesake comes last", Party{Members: []*MMCharacter{active}, Reserve: []*MMCharacter{reserve}}, 0, reserve},
		{"by name: a captive namesake comes after the party", Party{Members: []*MMCharacter{loner, active}, Captive: []*MMCharacter{captive}}, 0, active},
		{"by name: a captive when no one else has it", Party{Members: []*MMCharacter{loner}, Captive: []*MMCharacter{captive}}, 0, captive},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.party.SavedHero(tc.id, "Nyra"); got != tc.want {
				t.Fatalf("got %+v, want %+v", got, tc.want)
			}
		})
	}
}

// The shipped roster passes the boot check; a hero sharing a name with
// another anywhere in the pool (case aside), or with a fallback hero when
// config.yaml omits a list, or a hero with no name, stops it.
func TestValidateRoster(t *testing.T) {
	shipped := pitchTestConfig(t)
	if err := ValidateRoster(shipped); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name string
		edit func(c *config.CharacterConfig)
		want string
	}{
		{"a recruit named like a starting hero, another case", func(c *config.CharacterConfig) {
			c.TavernRecruits = append(c.TavernRecruits, config.RosterEntry{Name: strings.ToUpper(c.StartingParty[0].Name), Class: "druid"})
		}, "is already characters.starting_party[0]'s"},
		{"a captive named like the fallback party", func(c *config.CharacterConfig) {
			c.StartingParty = nil
			c.Captives = []config.RosterEntry{{Name: defaultStartingParty[1].Name, Class: "druid"}}
		}, "is already characters.starting_party[1]'s"},
		{"a hero with no name", func(c *config.CharacterConfig) {
			c.Captives = append(c.Captives, config.RosterEntry{Class: "druid"})
		}, "a roster hero needs a name"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := *shipped
			c.Characters.StartingParty = append([]config.RosterEntry(nil), shipped.Characters.StartingParty...)
			c.Characters.Captives = append([]config.RosterEntry(nil), shipped.Characters.Captives...)
			c.Characters.TavernRecruits = append([]config.RosterEntry(nil), shipped.Characters.TavernRecruits...)
			tc.edit(&c.Characters)
			if err := ValidateRoster(&c); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("error %v, want %q", err, tc.want)
			}
		})
	}
}

func TestPartyCreation(t *testing.T) {
	cfg := &config.Config{
		Characters: config.CharacterConfig{
			StartingGold: 1000,
			StartingFood: 50,
			Classes: map[string]config.ClassStats{
				"knight":   {Base: stats.StatBonuses{Might: 18, Intellect: 10, Personality: 12, Endurance: 16, Accuracy: 14, Speed: 13, Luck: 11}},
				"sorcerer": {Base: stats.StatBonuses{Might: 8, Intellect: 18, Personality: 16, Endurance: 10, Accuracy: 12, Speed: 14, Luck: 13}},
				"cleric":   {Base: stats.StatBonuses{Might: 12, Intellect: 14, Personality: 18, Endurance: 14, Accuracy: 13, Speed: 12, Luck: 15}},
				"archer":   {Base: stats.StatBonuses{Might: 14, Intellect: 12, Personality: 13, Endurance: 12, Accuracy: 18, Speed: 16, Luck: 14}},
				"paladin":  {Base: stats.StatBonuses{Might: 13, Intellect: 10, Personality: 13, Endurance: 13, Accuracy: 10, Speed: 10, Luck: 11}},
				"druid":    {Base: stats.StatBonuses{Might: 10, Intellect: 13, Personality: 13, Endurance: 10, Accuracy: 10, Speed: 11, Luck: 11}},
			},
			HitPoints:   config.HitPointsConfig{EnduranceMultiplier: 3, LevelMultiplier: 2},
			SpellPoints: config.SpellPointsConfig{LevelMultiplier: 2},
		},
	}

	t.Run("Default Party Creation", func(t *testing.T) {
		party := NewParty(cfg)

		// Test party initialization
		if party.Gold != cfg.Characters.StartingGold {
			t.Errorf("Expected starting gold %d, got %d", cfg.Characters.StartingGold, party.Gold)
		}

		if party.Food != cfg.Characters.StartingFood {
			t.Errorf("Expected starting food %d, got %d", cfg.Characters.StartingFood, party.Food)
		}

		// Test party members
		expectedMembers := 4
		if len(party.Members) != expectedMembers {
			t.Errorf("Expected %d party members, got %d", expectedMembers, len(party.Members))
		}

		// Test default party composition
		expectedNames := []string{"Gareth", "Lysander", "Celestine", "Silvelyn"}
		expectedClasses := []CharacterClass{ClassKnight, ClassSorcerer, ClassCleric, ClassArcher}

		for i, member := range party.Members {
			if member.Name != expectedNames[i] {
				t.Errorf("Expected member %d to be named %s, got %s", i, expectedNames[i], member.Name)
			}
			if member.Class != expectedClasses[i] {
				t.Errorf("Expected member %d to be class %d, got %d", i, expectedClasses[i], member.Class)
			}
		}
	})

	t.Run("Party Member Addition", func(t *testing.T) {
		party := &Party{
			Members: make([]*MMCharacter, 0, 4),
			Gold:    100,
			Food:    10,
		}

		// Add members one by one
		knight := CreateCharacter("TestKnight", ClassKnight, cfg)
		sorcerer := CreateCharacter("TestSorcerer", ClassSorcerer, cfg)
		cleric := CreateCharacter("TestCleric", ClassCleric, cfg)
		archer := CreateCharacter("TestArcher", ClassArcher, cfg)
		druid := CreateCharacter("TestDruid", ClassDruid, cfg)

		party.AddMember(knight)
		party.AddMember(sorcerer)
		party.AddMember(cleric)
		party.AddMember(archer)

		if len(party.Members) != 4 {
			t.Errorf("Expected 4 members after adding 4, got %d", len(party.Members))
		}

		// Try to add a 5th member (should be rejected)
		party.AddMember(druid)
		if len(party.Members) != 4 {
			t.Errorf("Party should still have 4 members after trying to add 5th, got %d", len(party.Members))
		}
	})
}

// Party.UpdateWithMode is the game's per-frame party clock: RT frames pay each
// member's regen cadence and report it; TB frames never do (TB regen is paid
// per round by the game); an empty party is a no-op.
func TestPartyUpdateWithMode(t *testing.T) {
	cfg := &config.Config{
		Characters: config.CharacterConfig{
			StartingGold: 1000,
			StartingFood: 50,
			Classes: map[string]config.ClassStats{
				"knight":   {Base: stats.StatBonuses{Might: 18, Intellect: 10, Personality: 12, Endurance: 16, Accuracy: 14, Speed: 13, Luck: 11}},
				"sorcerer": {Base: stats.StatBonuses{Might: 8, Intellect: 18, Personality: 16, Endurance: 10, Accuracy: 12, Speed: 14, Luck: 13}},
				"cleric":   {Base: stats.StatBonuses{Might: 12, Intellect: 14, Personality: 18, Endurance: 14, Accuracy: 13, Speed: 12, Luck: 15}},
				"archer":   {Base: stats.StatBonuses{Might: 14, Intellect: 12, Personality: 13, Endurance: 12, Accuracy: 18, Speed: 16, Luck: 14}},
				"paladin":  {Base: stats.StatBonuses{Might: 13, Intellect: 10, Personality: 13, Endurance: 13, Accuracy: 10, Speed: 10, Luck: 11}},
				"druid":    {Base: stats.StatBonuses{Might: 10, Intellect: 13, Personality: 13, Endurance: 10, Accuracy: 10, Speed: 11, Luck: 11}},
			},
			HitPoints:   config.HitPointsConfig{EnduranceMultiplier: 3, LevelMultiplier: 2},
			SpellPoints: config.SpellPointsConfig{LevelMultiplier: 2},
		},
	}

	for _, tt := range []struct {
		name      string
		turnBased bool
		wantRegen int // SP gained per member over two intervals
	}{
		{"real-time frames pay the period", false, 4}, // Personality >= 10 => 2 SP per payout
		{"turn-based frames pay nothing", true, 0},
	} {
		t.Run(tt.name, func(t *testing.T) {
			party := NewParty(cfg)
			start := make([]int, len(party.Members))
			for i, member := range party.Members {
				member.SpellPoints -= 5
				start[i] = member.SpellPoints
			}
			for i := 0; i < 2*(config.Balance().Tempo.Regeneration.Seconds*config.GetTargetTPS()); i++ {
				party.UpdateWithMode(PartyClock{TurnBased: tt.turnBased})
			}
			for i, member := range party.Members {
				if want := start[i] + tt.wantRegen; member.SpellPoints != want {
					t.Errorf("member %d: SP %d, want %d", i, member.SpellPoints, want)
				}
			}
		})
	}

	t.Run("empty party", func(t *testing.T) {
		party := &Party{Members: make([]*MMCharacter, 0, 4)}
		party.UpdateWithMode(PartyClock{})
	})
}
