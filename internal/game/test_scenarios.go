package game

import (
	"cmp"
	"fmt"
	"math"
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"strings"

	uitext "ugataima/assets/text"
	"ugataima/internal/character"
	"ugataima/internal/config"
	"ugataima/internal/items"
	"ugataima/internal/monster"
	"ugataima/internal/strictyaml"
	"ugataima/internal/world"
)

// TestScenario is a declarative fresh-game fixture. Nothing dispatches on its
// name: new scenarios need only a catalog entry and an optional shell shortcut.
type TestScenario struct {
	Level      int              `yaml:"level"`
	Party      []ScenarioMember `yaml:"party"`
	BenchParty string           `yaml:"bench_party"`
	Map        string           `yaml:"map"`
	X          int              `yaml:"x"`
	Y          int              `yaml:"y"`
	SafeRadius float64          `yaml:"safe_radius"`
	BossOnly   bool             `yaml:"boss_only"`
	Angle      float64          `yaml:"angle"`
	Gold       int              `yaml:"gold"`
	Items      []string         `yaml:"items"`
	// Supplies is how many of each item the party has at least, counting what
	// its build already carries.
	Supplies map[string]int `yaml:"supplies"`
	Weapons  []string       `yaml:"weapons"`
	Quests   []string       `yaml:"quests"`
	// AllEquipment replaces the party kits and supplies with one of each
	// player weapon and wearable in the shared bag.
	AllEquipment bool `yaml:"all_equipment"`
	// CompletedQuests are done before the start: their map changes stand, and no
	// quest calls what a completed hunt was for.
	CompletedQuests []string `yaml:"completed_quests"`
	// Switches are the start map's adventure.controls thrown before the start.
	Switches []string `yaml:"switches"`
	// Cards sit in the party's collection, one a slot.
	Cards                 []string `yaml:"cards"`
	ClearMaps             []string `yaml:"clear_maps"`
	CompleteNPCEncounters []string `yaml:"complete_npc_encounters"`
	RewardMapEncounters   []string `yaml:"reward_map_encounters"`
	SpeedTarget           int      `yaml:"speed_target"`
	EnduranceTarget       int      `yaml:"endurance_target"`
	LearnSchoolSpells     bool     `yaml:"learn_school_spells"`
	SkillMastery          string   `yaml:"skill_mastery"`
	// AutoStats builds Party as bench parties are built: levels and the class's
	// auto stats first, then skills, every spell of the open schools and the
	// gear. It replaces the speed/endurance targets.
	AutoStats bool `yaml:"auto_stats"`
	// RandomParty draws this many heroes at random from the roster, each built
	// at Level in the bench build of its class (BenchCatalog.buildFor) at the
	// highest bench level not above Level.
	RandomParty int `yaml:"random_party"`
	// SchoolMastery raises every open magic school to this tier.
	SchoolMastery string `yaml:"school_mastery"`
	// StorySeen marks story events as already shown, without their plates.
	StorySeen []string `yaml:"story_seen"`
	// Food replaces the party's food.
	Food int `yaml:"food"`
	// Watcher and CampTalk replace config.yaml's sections for the run.
	Watcher  *config.WatcherConfig  `yaml:"watcher"`
	CampTalk *config.CampTalkConfig `yaml:"camp_talk"`
}
type ScenarioMember struct {
	Name      string            `yaml:"name"`
	Class     string            `yaml:"class"`
	Race      string            `yaml:"race"`
	Skills    map[string]string `yaml:"skills"`
	Schools   map[string]string `yaml:"schools"`
	Equipment []string          `yaml:"equipment"`
	Action    string            `yaml:"action"` // readied action: a spell, flask, trap or technique
	Quick     []string          `yaml:"quick"`
}

func LoadTestScenarios(path string) (map[string]TestScenario, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var data struct {
		Scenarios map[string]TestScenario `yaml:"scenarios"`
	}
	if err := strictyaml.Decode(raw, &data); err != nil {
		return nil, err
	}
	if len(data.Scenarios) == 0 {
		return nil, fmt.Errorf("empty scenario catalog")
	}
	partySize := len(partyCreateState{}.slots)
	for key, s := range data.Scenarios {
		if key == "" || strings.ContainsAny(key, "/\\.") || s.Level < 0 || s.Level > 100 || len(s.Party) > partySize || s.Gold < 0 || s.SpeedTarget < 0 || s.EnduranceTarget < 0 || s.SafeRadius < 0 || ((s.SafeRadius > 0 || len(s.Switches) > 0) && s.Map == "") {
			return nil, fmt.Errorf("invalid scenario %q", key)
		}
		if s.BossOnly && (s.Map == "" || s.SafeRadius > 0 || slices.Contains(s.ClearMaps, s.Map)) {
			return nil, fmt.Errorf("scenario %q: boss_only requires a start map without safe_radius or clearing that map", key)
		}
		// A bench party is a complete build: it owns the roster, stats and spells.
		if s.BenchParty != "" && (len(s.Party) > 0 || s.Level == 0 || s.SpeedTarget > 0 || s.EnduranceTarget > 0 || s.LearnSchoolSpells || s.SkillMastery != "") {
			return nil, fmt.Errorf("scenario %q: bench_party takes only a level and placement fields", key)
		}
		if s.AutoStats && (s.SpeedTarget > 0 || s.EnduranceTarget > 0) {
			return nil, fmt.Errorf("scenario %q: auto_stats replaces speed_target and endurance_target", key)
		}
		if s.AllEquipment && (len(s.Party) == 0 || !s.AutoStats || len(s.Items)+len(s.Supplies)+len(s.Weapons)+len(s.Cards) > 0) {
			return nil, fmt.Errorf("scenario %q: all_equipment requires an auto_stats party and replaces items, supplies, weapons and cards", key)
		}
		for item, n := range s.Supplies {
			if n < 1 {
				return nil, fmt.Errorf("scenario %q: supplies need at least one %s", key, item)
			}
		}
		// A random party is built from bench builds: they own the roster and stats.
		if s.RandomParty < 0 || s.RandomParty > partySize || s.RandomParty > 0 && (len(s.Party) > 0 || s.BenchParty != "" || s.Level == 0 || s.SpeedTarget > 0 || s.EnduranceTarget > 0 || s.AutoStats) {
			return nil, fmt.Errorf("scenario %q: random_party is 1-%d heroes at a level, without party, bench_party or stat targets", key, partySize)
		}
		for field, tier := range map[string]string{"skill_mastery": s.SkillMastery, "school_mastery": s.SchoolMastery} {
			if _, ok := character.MasteryFromKey(tier); tier != "" && !ok {
				return nil, fmt.Errorf("scenario %q: unknown %s %q", key, field, tier)
			}
		}
		if s.Food < 0 {
			return nil, fmt.Errorf("scenario %q: food must not be negative", key)
		}
		if s.Watcher != nil {
			if err := s.Watcher.Validate(); err != nil {
				return nil, fmt.Errorf("scenario %q: %w", key, err)
			}
		}
		if s.CampTalk != nil {
			if err := s.CampTalk.Validate(); err != nil {
				return nil, fmt.Errorf("scenario %q: %w", key, err)
			}
		}
		if err := uniqueMemberNames(len(s.Party), func(i int) string { return s.Party[i].Name }); err != nil {
			return nil, fmt.Errorf("scenario %q: %w", key, err)
		}
		for _, m := range s.Party {
			if _, ok := character.ClassFromKey(m.Class); !ok || m.Name == "" {
				return nil, fmt.Errorf("scenario %q: invalid member %q", key, m.Class)
			}
			if s.AllEquipment && (len(m.Equipment) > 0 || m.Action != "" || len(m.Quick) > 0) {
				return nil, fmt.Errorf("scenario %q: all_equipment starts %s with empty slots", key, m.Name)
			}
			for school, tier := range m.Schools {
				if _, ok := character.MasteryFromKey(tier); !ok || !slices.Contains(character.AllMagicSchools, character.MagicSchoolID(school)) {
					return nil, fmt.Errorf("scenario %q: invalid school %q mastery %q", key, school, tier)
				}
			}
			for skill, tier := range m.Skills {
				if _, ok := character.SkillTypeFromKey(skill); !ok {
					return nil, fmt.Errorf("scenario %q: unknown skill %q", key, skill)
				}
				if _, ok := character.MasteryFromKey(tier); !ok {
					return nil, fmt.Errorf("scenario %q: unknown mastery %q", key, tier)
				}
			}
		}
	}
	return data.Scenarios, nil
}

func (g *MMGame) ApplyTestScenario(path, key string) error {
	catalog, err := LoadTestScenarios(path)
	if err != nil {
		return err
	}
	s, ok := catalog[key]
	if !ok {
		return fmt.Errorf("unknown test scenario %q", key)
	}
	var bench *BenchCatalog
	if s.BenchParty != "" || s.RandomParty > 0 {
		if bench, err = LoadBenchCatalog(filepath.Join(filepath.Dir(path), "bench_parties.yaml")); err != nil {
			return err
		}
	}
	return g.applyTestScenario(s, bench)
}

// stockEquipment uses the loaded catalogs, including unique and specialist
// gear. Keep related weapons and wearables adjacent in the shared bag.
func (s *TestScenario) stockEquipment() error {
	if config.GlobalWeapons == nil || config.GlobalItems == nil {
		return fmt.Errorf("scenario: all_equipment needs both equipment catalogs")
	}
	weapons, goods := config.GlobalWeapons.Weapons, config.GlobalItems.Items
	for key := range weapons {
		if config.ValidateOrdinaryItemGrant(key) == nil {
			s.Weapons = append(s.Weapons, key)
		}
	}
	for key, def := range goods {
		if def.Wearable() {
			s.Items = append(s.Items, key)
		}
	}
	slices.SortFunc(s.Weapons, func(a, b string) int {
		return cmp.Or(
			cmp.Compare(weapons[a].Category, weapons[b].Category),
			cmp.Compare(weapons[a].Name, weapons[b].Name), cmp.Compare(a, b),
		)
	})
	slices.SortFunc(s.Items, func(a, b string) int {
		return cmp.Or(
			cmp.Compare(goods[a].EquipSlot, goods[b].EquipSlot),
			cmp.Compare(goods[a].Name, goods[b].Name), cmp.Compare(a, b),
		)
	})
	return nil
}

func (g *MMGame) applyTestScenario(s TestScenario, bench *BenchCatalog) error {
	// Resolve references before changing the live party or world.
	wm := world.GlobalWorldManager
	maps := append(append([]string(nil), s.ClearMaps...), s.RewardMapEncounters...)
	if s.Map != "" {
		maps = append(maps, s.Map)
	}
	for _, key := range maps {
		if wm == nil || wm.WorldByKey(key) == nil {
			return fmt.Errorf("scenario: unloaded map %q", key)
		}
	}
	if s.BossOnly {
		w := wm.WorldByKey(s.Map)
		if !slices.ContainsFunc(w.Monsters, func(m *monster.Monster3D) bool {
			return m.IsBoss() && m.IsAlive() && g.monsterIsFrom(w, m, s.Map)
		}) {
			return fmt.Errorf("scenario: no live boss on %q", s.Map)
		}
	}
	for _, key := range s.CompleteNPCEncounters {
		d, ok := character.NPCConfigInstance.GetNPCData(key)
		if !ok || d.Encounter == nil {
			return fmt.Errorf("scenario: unknown NPC encounter %q", key)
		}
	}
	for _, key := range s.RewardMapEncounters {
		if wm.MapConfigs[key] == nil || wm.MapConfigs[key].ClearEncounter == nil {
			return fmt.Errorf("scenario: no map encounter in %q", key)
		}
	}
	for _, id := range slices.Concat(s.Quests, s.CompletedQuests) {
		if g.questManager == nil || g.questManager.Definitions()[id] == nil {
			return fmt.Errorf("scenario: unknown quest %q", id)
		}
	}
	for _, id := range s.StorySeen {
		if storyEvent(id) == nil {
			return fmt.Errorf("scenario: unknown story event %q", id)
		}
	}
	if s.AllEquipment {
		if err := s.stockEquipment(); err != nil {
			return err
		}
	}
	var loot []items.Item
	for _, key := range s.Weapons {
		if err := config.ValidateOrdinaryItemGrant(key); err != nil {
			return fmt.Errorf("scenario: %w", err)
		}
		it, err := items.TryCreateWeaponFromYAML(key)
		if err != nil {
			return err
		}
		loot = append(loot, it)
	}
	for _, key := range s.Items {
		it, err := items.TryCreateItemFromYAML(key)
		if err != nil {
			return err
		}
		loot = append(loot, it)
	}
	for key := range s.Supplies {
		if _, err := items.TryCreateItemFromYAML(key); err != nil {
			return err
		}
	}
	var members []*character.MMCharacter
	var benchParty BenchParty
	if s.BenchParty != "" {
		var ok bool
		if benchParty, ok = bench.Parties[s.BenchParty]; !ok || !slices.Contains(bench.Levels, s.Level) {
			return fmt.Errorf("scenario: no bench party %q at level %d", s.BenchParty, s.Level)
		}
		built, err := g.buildBenchMembers(benchParty, s.Level)
		if err != nil {
			return err
		}
		members = built
	}
	if s.RandomParty > 0 {
		built, err := g.randomBenchMembers(bench, s.RandomParty, s.Level)
		if err != nil {
			return err
		}
		members = built
	}
	for _, data := range s.Party {
		if s.AutoStats {
			m, err := g.buildBenchMember(BenchMember{Name: data.Name, Class: data.Class, Race: data.Race}, BenchBuild{Skills: data.Skills, Schools: data.Schools, Equipment: data.Equipment, Spell: data.Action, Quick: data.Quick}, s.Level, nil, nil)
			if err != nil {
				return fmt.Errorf("scenario: %w", err)
			}
			members = append(members, m)
			continue
		}
		class, ok := character.ClassFromKey(data.Class)
		if !ok {
			return fmt.Errorf("scenario: unknown class %q", data.Class)
		}
		m := character.CreateCharacter(data.Name, class, g.config)
		if data.Race != "" {
			if _, ok := g.config.Characters.Races[data.Race]; !ok {
				return fmt.Errorf("scenario: %s has unknown race %q", data.Name, data.Race)
			}
			m.ApplyRace(data.Race, g.config)
		}
		for key, tier := range data.Schools {
			mastery, _ := character.MasteryFromKey(tier)
			unlockSchool(m, character.MagicSchoolID(key))
			m.MagicSchools[character.MagicSchoolID(key)].Mastery = mastery
		}
		for key, tier := range data.Skills {
			skill, _ := character.SkillTypeFromKey(key)
			mastery, _ := character.MasteryFromKey(tier)
			if m.Skills[skill] == nil {
				return fmt.Errorf("scenario: %s does not start with %s", data.Name, key)
			}
			m.Skills[skill].Mastery = mastery
		}
		for _, key := range data.Equipment {
			it, err := items.FromKey(key)
			if err != nil {
				return err
			}
			if _, _, ok := m.EquipItem(it); !ok {
				return fmt.Errorf("scenario: %s cannot equip %s", data.Name, key)
			}
		}
		members = append(members, m)
	}
	if s.Map != "" {
		w := wm.WorldByKey(s.Map)
		x, y := projectTileToCurrentWorld(s.Map, s.X, s.Y)
		if x < 0 || y < 0 || x >= w.Width || y >= w.Height || w.IsTileBlockingTerrainAt(x, y) {
			return fmt.Errorf("scenario: blocked start %s (%d,%d)", s.Map, s.X, s.Y)
		}
	}
	if len(members) > 0 {
		g.party = character.NewPartyFromGroups(g.config, members, nil, nil)
	}
	if s.BenchParty != "" {
		if err := g.applyBenchPartyState(benchParty, s.Level); err != nil {
			return err
		}
	}
	if s.AllEquipment {
		// Remove starting supplies and class kits before granting the catalog.
		for _, bag := range g.party.CarriedBags() {
			for i := len(bag.Items()) - 1; i >= 0; i-- {
				bag.Remove(i)
			}
		}
		for _, m := range g.party.Members {
			clear(m.Equipment)
			clear(m.QuickSlots[:])
		}
		g.resetCardCollection()
	}
	if err := g.slotCards(s.Cards); err != nil {
		return fmt.Errorf("scenario: %w", err)
	}
	g.appScreen = AppScreenInGame
	for _, key := range s.ClearMaps {
		xp, gold := g.clearMapAndTally(key)
		g.awardGold(gold)
		g.grantSharedXP(xp)
	}
	for _, key := range s.CompleteNPCEncounters {
		g.completeTestNPCEncounter(key)
	}
	for _, key := range s.RewardMapEncounters {
		g.completeTestMapEncounter(key)
	}
	for _, m := range g.party.Members {
		if m == nil {
			continue
		}
		for m.Level < s.Level {
			m.Experience += xpStepCost(m.Level)
			g.combat.checkLevelUp(m, false)
		}
		if s.AutoStats {
			autoDistributeStatPoints(m, autoClassStats(m.Class, g.config), g.config)
		} else {
			pts := m.FreeStatPoints
			pts -= raiseStat(&m.Speed, s.SpeedTarget, pts)
			pts -= raiseStat(&m.Endurance, s.EnduranceTarget, pts)
			addMainDamageStat(m, pts)
		}
		m.FreeStatPoints = 0
		if s.SchoolMastery != "" {
			mastery, _ := character.MasteryFromKey(s.SchoolMastery)
			for _, school := range m.MagicSchools {
				if school != nil {
					school.Mastery = mastery
				}
			}
		}
		if s.LearnSchoolSpells {
			learnAllSchoolSpells(m)
		}
		if s.SkillMastery != "" {
			mastery, _ := character.MasteryFromKey(s.SkillMastery)
			for _, skill := range m.Skills {
				if skill != nil {
					skill.Mastery = mastery
				}
			}
		}
		m.CalculateDerivedStats(g.config)
		m.HitPoints = m.MaxHitPoints
		m.SpellPoints = m.MaxSpellPoints
	}
	for i, data := range s.Party {
		if s.AutoStats {
			break // the bench builder readied them
		}
		if err := readyBuildActions(g.party.Members[i], data.Action, data.Quick); err != nil {
			return fmt.Errorf("scenario: %w", err)
		}
	}
	if s.SkillMastery != "" || s.AutoStats {
		g.levelUpChoiceQueue = nil
		g.closeLevelUpChoice()
	}
	g.awardGold(s.Gold)
	for _, it := range loot {
		g.party.AddItem(it)
	}
	for _, key := range sortedMapKeys(s.Supplies) {
		if err := g.addItemUnits(key, s.Supplies[key]-g.party.CountItemsByName(config.ItemName(key))); err != nil {
			return err
		}
	}
	if s.Food > 0 {
		g.party.Food = s.Food
	}
	if s.Watcher != nil {
		g.config.Watcher = *s.Watcher
	}
	if s.CampTalk != nil {
		g.config.CampTalk = *s.CampTalk
	}
	for _, id := range s.StorySeen {
		g.markStorySeen(storyEvent(id), g.currentCalendarDay())
	}
	for _, id := range s.CompletedQuests {
		g.eachUnfiredQuarry(g.questManager.Definitions()[id], g.markQuestSpawnFired)
	}
	for _, id := range s.CompletedQuests {
		if g.questManager.GetQuest(id) == nil {
			if err := g.activateQuest(id); err != nil {
				return err
			}
		}
		g.questManager.MarkCompleted(id)
	}
	if len(s.CompletedQuests) > 0 {
		g.applyCompletedQuestTiles()
	}
	if s.Map != "" {
		if err := g.switchToMap(s.Map); err != nil {
			return err
		}
		x, y := projectTileToCurrentWorld(s.Map, s.X, s.Y)
		px, py := TileCenterFromTile(x, y, float64(g.config.GetTileSize()))
		g.setPartyPosition(px, py)
		angle := s.Angle
		if wm.IsOpenWorldRegion(s.Map) {
			angle = wm.ProjectAngle(s.Map, angle)
		}
		g.snapFacing(angle)
		for _, id := range s.Switches {
			if a := g.adventureConfig(s.Map); a == nil || a.Control(id) == nil {
				return fmt.Errorf("scenario: no switch %q on %s", id, s.Map)
			}
			g.useAdventureControl(id)
		}
		if s.BossOnly || s.SafeRadius > 0 {
			radius := s.SafeRadius * float64(g.config.GetTileSize())
			g.world.Monsters = slices.DeleteFunc(g.world.Monsters, func(m *monster.Monster3D) bool {
				if s.BossOnly {
					if m.IsBoss() || !g.monsterIsFrom(g.world, m, s.Map) {
						return false
					}
				} else if math.Hypot(m.X-px, m.Y-py) > radius {
					return false
				}
				g.collisionSystem.UnregisterEntity(m.ID)
				return true
			})
		}
	}
	for _, id := range s.Quests {
		if err := g.activateQuest(id); err != nil {
			return err
		}
	}
	g.AddCombatMessage(uitext.Text("scenario.ready"))
	return nil
}

// levelAtOrBelow is the highest bench level not above level, 0 for none.
func (c *BenchCatalog) levelAtOrBelow(level int) int {
	best := 0
	for _, l := range c.Levels {
		if l <= level {
			best = max(best, l)
		}
	}
	return best
}

// randomBenchMembers draws n roster heroes at random, each built at level in
// the bench build of its class at the highest bench level not above it.
func (g *MMGame) randomBenchMembers(bench *BenchCatalog, n, level int) ([]*character.MMCharacter, error) {
	benchLevel := bench.levelAtOrBelow(level)
	if benchLevel == 0 {
		return nil, fmt.Errorf("scenario: no bench level at or below %d", level)
	}
	active, captives, recruits := character.StartingRoster(g.config)
	roster := slices.Concat(active, captives, recruits)
	if n > len(roster) {
		return nil, fmt.Errorf("scenario: random_party %d exceeds the roster of %d", n, len(roster))
	}
	var members []*character.MMCharacter
	for _, i := range rand.Perm(len(roster))[:n] {
		e := roster[i]
		build, ok := bench.buildFor(e, benchLevel)
		if !ok {
			return nil, fmt.Errorf("scenario: no bench build for %s, a %s", e.Name, e.Class)
		}
		m, err := g.buildBenchMember(BenchMember{Name: e.Name, Class: e.Class, Race: e.Race}, build, level, nil, nil)
		if err != nil {
			return nil, fmt.Errorf("scenario: %s: %w", e.Name, err)
		}
		members = append(members, m)
	}
	g.levelUpChoiceQueue = g.levelUpChoiceQueue[:0]
	g.closeLevelUpChoice()
	return members, nil
}

// TestScenarioArg also retains the old arena shortcut. Ambiguous/missing
// arguments are errors instead of quietly opening an ordinary new game.
func TestScenarioArg(args []string) (string, error) {
	result := ""
	for i := 0; i < len(args); i++ {
		value := ""
		switch {
		case args[i] == "--test-arena":
			value = "arena"
		case args[i] == "--test-scenario":
			i++
			if i >= len(args) {
				return "", fmt.Errorf("--test-scenario requires a catalog key")
			}
			value = args[i]
		case strings.HasPrefix(args[i], "--test-scenario="):
			value = strings.TrimPrefix(args[i], "--test-scenario=")
		default:
			continue
		}
		if result != "" || value == "" || strings.ContainsAny(value, "/\\.") || strings.HasPrefix(value, "-") {
			return "", fmt.Errorf("invalid or repeated test scenario argument")
		}
		result = value
	}
	return result, nil
}
