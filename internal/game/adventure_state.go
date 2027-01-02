package game

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"slices"

	uitext "ugataima/assets/text"
	"ugataima/internal/character"
	"ugataima/internal/config"
	"ugataima/internal/monster"
	"ugataima/internal/spells"
	"ugataima/internal/status"
	"ugataima/internal/world"
)

// AdventureState owns opening-specific controls, cadence and grants. The normal
// world snapshot owns monsters, NPC stock, containers and return poses.
type AdventureState struct {
	Score          *campaignScore             `json:"campaign_score,omitempty"`
	ShownNotices   []mapNoticeRef             `json:"shown_notices,omitempty"`
	PendingNotices []mapNoticeRef             `json:"pending_notices,omitempty"`
	Visits         map[string]*AdventureVisit `json:"visits,omitempty"`
	Records        map[string]bool            `json:"records,omitempty"`
	Occupied       string                     `json:"occupied,omitempty"`
}
type AdventureVisit struct {
	VictoryAt    float64                      `json:"victory_at,omitempty"`
	ArenaLocked  bool                         `json:"arena_locked,omitempty"`
	Loot         map[string]AdventureLoot     `json:"loot,omitempty"`
	Opening      string                       `json:"opening"`
	Element      string                       `json:"element"`
	Level        int                          `json:"level"`
	Generation   int                          `json:"generation"`
	Controls     map[string]bool              `json:"controls,omitempty"`
	Effects      map[string]*EnvironmentState `json:"effects,omitempty"`
	BossGranted  bool                         `json:"boss_granted,omitempty"`
	LanePatterns int                          `json:"lane_patterns,omitempty"` // patterns the boss has had its turn at, for the rotation
	HealClock    status.DualClock             `json:"heal_clock,omitzero"`     // the round between boss heals
	// LegacyHealCarry is an old save's seconds toward the next heal.
	LegacyHealCarry float64 `json:"heal_carry,omitempty"`
}

// Old saves stored a deadline using the original policy. Convert it once at
// the serialization boundary; new saves store only the victory timestamp.
func (v *AdventureVisit) UnmarshalJSON(data []byte) error {
	type visit AdventureVisit
	var saved struct {
		visit
		ResetAt float64 `json:"reset_at"`
	}
	if err := json.Unmarshal(data, &saved); err != nil {
		return err
	}
	*v = AdventureVisit(saved.visit)
	if v.BossGranted && v.VictoryAt == 0 {
		const legacyChamberResetDays = 14
		if saved.ResetAt > 0 {
			v.VictoryAt = saved.ResetAt - legacyChamberResetDays
		} else {
			// No victory date was recorded. Conservatively use the end of
			// the visit's opening day, retaining the original migration policy.
			day := 1
			_, _ = fmt.Sscanf(v.Opening, "%d:", &day)
			v.VictoryAt = float64(day + 1)
		}
	}
	return nil
}

type EnvironmentState struct {
	SourceDamageCarry map[string]float64 `json:"source_damage_carry,omitempty"`
	DamageCarry       float64            `json:"damage_carry,omitempty"`
	Activated         bool               `json:"activated,omitempty"`
	Disarmed          bool               `json:"disarmed,omitempty"`
	Carry             float64            `json:"carry,omitempty"` // seconds toward the next field pulse
	Warning           status.DualClock   `json:"warning_clock,omitzero"`
	Remaining         status.DualClock   `json:"remaining_clock,omitzero"` // a fired lane's field
	Rearm             status.DualClock   `json:"rearm_clock,omitzero"`
	WasInside         bool               `json:"was_inside,omitempty"`
	Triggered         bool               `json:"triggered,omitempty"`
	Suppressed        bool               `json:"suppressed,omitempty"`
	// Legacy saves: the part of each span left.
	LegacyWarning   float64 `json:"warning,omitempty"`
	LegacyRemaining float64 `json:"remaining,omitempty"`
	LegacyRearm     float64 `json:"rearm,omitempty"`
}

// migrateLegacy reads an old save's spans left into the clocks.
func (v *AdventureVisit) migrateLegacy(a *config.AdventureConfig, tps int) {
	if v.LegacyHealCarry > 0 {
		left := max(0, float64(config.CombatRoundSeconds)-v.LegacyHealCarry)
		v.HealClock = status.FromSeconds(left, tps)
		v.LegacyHealCarry = 0
	}
	if a == nil {
		return
	}
	for _, e := range a.Effects {
		s := v.Effects[e.ID]
		if s == nil {
			continue
		}
		if s.LegacyWarning > 0 {
			s.Warning = status.FromSeconds(s.LegacyWarning*e.WarningSeconds, tps)
		}
		if s.LegacyRemaining > 0 {
			s.Remaining = status.FromSeconds(s.LegacyRemaining*float64(e.DurationSeconds), tps)
		}
		if s.LegacyRearm > 0 {
			s.Rearm = status.FromSeconds(s.LegacyRearm*e.RearmSeconds, tps)
		}
		s.LegacyWarning, s.LegacyRemaining, s.LegacyRearm = 0, 0, 0
	}
}

func cloneAdventureState(s AdventureState) AdventureState {
	b, _ := json.Marshal(s)
	var out AdventureState
	_ = json.Unmarshal(b, &out)
	return out
}
func (g *MMGame) adventureConfig(key string) *config.AdventureConfig {
	if wm := world.GlobalWorldManager; wm != nil {
		if m := wm.MapConfigs[key]; m != nil {
			return g.projectAdventureConfig(key, m.Adventure)
		}
	}
	return nil
}
func (g *MMGame) adventureVisit(key string) *AdventureVisit {
	if g.adventure.Visits == nil {
		g.adventure.Visits = map[string]*AdventureVisit{}
	}
	v := g.adventure.Visits[key]
	if v == nil {
		v = &AdventureVisit{}
		g.adventure.Visits[key] = v
	}
	if v.Controls == nil {
		v.Controls = map[string]bool{}
	}
	if v.Effects == nil {
		v.Effects = map[string]*EnvironmentState{}
	}
	return v
}
func (g *MMGame) openingID() string {
	phase := "day"
	if g.dayNightIsNight {
		phase = "night"
	}
	return fmt.Sprintf("%d:%s", g.currentCalendarDay(), phase)
}
func (g *MMGame) canPrepareSpell(id string) bool {
	def, err := spells.GetSpellDefinitionByID(spells.SpellID(id))
	if err != nil || g.party == nil || g.partyRooted() {
		return false
	}
	for _, c := range g.party.Members {
		if c == nil || !c.CanUseCombatAction() || !c.KnowsSpell(def.ID) {
			continue
		}
		cost := c.MeditatedSPCost(def.SpellPointsCost)
		if c.SpellPoints >= cost {
			return true
		}
	}
	return false
}
func (g *MMGame) canPrepareAdventureTechnique(key string) bool {
	d := config.TechniqueAs(key, config.TechniqueFoldStep)
	if d == nil || g.party == nil || g.partyRooted() {
		return false
	}
	for _, c := range g.party.Members {
		if c.OwnsTechnique(d) && c.CanUseCombatAction() && c.SpellPoints >= g.techniqueSPCost(c, d) {
			return true
		}
	}
	return false
}

func (g *MMGame) enterAdventureSchedule(source string) error {
	a := g.adventureConfig(source)
	if a == nil || a.Schedule == nil {
		return errors.New(uitext.Text("adventure.no_schedule"))
	}
	if currentMapKey() != source {
		return errors.New(uitext.Text("adventure.enter_at_threshold"))
	}
	s := a.Schedule
	if !g.questManager.Concluded(s.RequiresQuest) {
		return errors.New(uitext.Text("adventure.anchor_first"))
	}
	if !g.canPrepareSpell(s.RequiresSpell) && !g.canPrepareAdventureTechnique(s.AlternativeTechnique) && !g.canPrepareJumpDevice(s.RequiresSpell) {
		return errors.New(uitext.Text("item.traversal_required"))
	}
	dest := s.Destination(g.currentCalendarDay(), g.dayNightIsNight)
	if g.worldByKey(dest) == nil {
		return errors.New(uitext.Text("adventure.chamber_unavailable"))
	}
	opening := g.openingID()
	v := g.adventure.Visits[dest]
	request := mapTransition{mapKey: dest, arrival: mapArrivalEntrance}
	if !g.adventureAvailable(dest, g.currentQuestDay()) {
		return errors.New(uitext.Text("adventure.chamber_cleared", g.adventureScheduleText(source)))
	}
	fresh := v == nil || v.Opening != opening
	if policy := g.adventureConfig(dest); policy != nil && policy.ResetDays > 0 {
		fresh = v == nil || v.Opening == "" || (v.BossGranted && g.adventureAvailable(dest, g.currentQuestDay()))
	}
	if fresh {
		w, err := world.GlobalWorldManager.FreshAdventureMap(dest)
		if err != nil {
			return err
		}
		generation := 1
		if v != nil {
			generation = v.Generation + 1
		}
		next := &AdventureVisit{Opening: opening, Element: g.adventureConfig(dest).Element, Level: g.party.AverageLevel() + g.config.AdventureScaling.VisitLevelBonus, Generation: generation}
		for _, m := range w.Monsters {
			scaleAdventureMonster(g.config.AdventureScaling, m, next.Level)
		}
		request.adventureWorld = w
		request.adventureVisit = next
	}
	return g.transitionToMap(request)
}
func (g *MMGame) adventureScheduleText(source string) string {
	o := g.adventureNextOpening(source)
	if o.current == "" {
		return ""
	}
	name := func(key string) string {
		if m := world.GlobalWorldManager.MapConfigs[key]; m != nil {
			return m.Name
		}
		return key
	}
	now := g.currentQuestDay()
	status := "available"
	if !o.open {
		status = "cleared"
	}
	if o.next != "" {
		seconds := int(math.Ceil((o.nextAt - now) * float64(g.dayNightCycleFrames()) / float64(g.config.GetTPS())))
		hours := math.Ceil((o.nextAt-now)*24*10) / 10
		return fmt.Sprintf("Now: %s (%s). Next available: %s in %d:%02d (%.1f game hours). Each chamber resets %d game days after victory.", name(o.current), status, name(o.next), seconds/60, seconds%60, hours, g.adventureConfig(o.next).ResetDays)
	}
	return fmt.Sprintf("Now: %s (%s).", name(o.current), status)
}

// adventureOpening is a schedule snapshot: the chamber of the current window,
// whether it can be entered now, and the next usable window after it.
type adventureOpening struct {
	current, next string
	open          bool
	nextAt        float64
}

// adventureNextOpening is the shared schedule query for entrance dialogue and
// guild reports. It includes cooldown expiry inside a scheduled window.
func (g *MMGame) adventureNextOpening(source string) adventureOpening {
	a := g.adventureConfig(source)
	if a == nil || a.Schedule == nil {
		return adventureOpening{}
	}
	s := a.Schedule
	day, night := g.currentCalendarDay(), g.dayNightIsNight
	now := g.currentQuestDay()
	o := adventureOpening{current: s.Destination(day, night)}
	o.open = g.adventureAvailable(o.current, now)
	// Search schedule windows, including a cooldown that ends inside a window.
	// Each destination repeats within one week after its cooldown expires.
	horizon := now + 8
	for _, pair := range s.Days {
		for _, key := range pair {
			if v := g.adventure.Visits[key]; v != nil && v.BossGranted {
				horizon = max(horizon, g.adventureResetAt(key, v)+8)
			}
		}
	}
	// Anchor windows to exact calendar half-days. Recombining the fractional
	// clock with time to the next phase can round past a reset at the boundary,
	// briefly selecting the chamber from the window that has already ended.
	boundary := float64(day) + .5
	if night {
		boundary = float64(day) + 1
	}
	start := now
	for start <= horizon {
		key := s.Destination(day, night)
		at := start
		if v := g.adventure.Visits[key]; v != nil && v.BossGranted {
			at = max(at, g.adventureResetAt(key, v))
		}
		// When the current chamber is available, report the next usable window.
		if (start > now || !o.open) && at < boundary && g.adventureAvailable(key, at) {
			o.next, o.nextAt = key, at
			return o
		}
		start = boundary
		boundary += .5
		if night {
			day++
		}
		night = !night
	}
	return o
}
func (g *MMGame) commitAdventureVisit(key string, v *AdventureVisit) {
	if g.adventure.Visits == nil {
		g.adventure.Visits = map[string]*AdventureVisit{}
	}
	g.adventure.Visits[key] = v
	g.adventureVisit(key)
	g.prepareAdventureLoot(key, v)
	g.groundContainers = slices.DeleteFunc(g.groundContainers, func(c GroundContainer) bool { return c.MapKey == key })
	delete(g.mapReturnPoses, key)
	for id, pop := range g.alchemy.Populations {
		if len(pop.Nodes) > 0 && pop.Nodes[0].Region == key {
			delete(g.alchemy.Populations, id)
		}
	}
	if config.GlobalAlchemySpawns != nil {
		for _, p := range config.GlobalAlchemySpawns.Populations {
			if p.Map == key {
				delete(g.alchemy.Populations, p.Map+":"+p.Key)
			}
		}
	}
	g.harvestRuntime = harvestRuntime{}
}

// AdventureMonsterStats is a monster's combat numbers at an adventure level.
type AdventureMonsterStats struct {
	HP, DamageMin, DamageMax, ArmorClass, Experience int
}

// AdventureCurve is what a monster authored on its side's curve has at level:
// HP, average hit and experience.
func AdventureCurve(s config.AdventureScalingConfig, boss bool, level int) (hp, hit, xp int) {
	c := s.Side(boss)
	return int(math.Round(c.HP.At(level))), int(math.Round(c.Hit.At(level))), adventureExperience(s, boss, level)
}

// adventureExperience is a percent of the next level's cost for a hero of the
// party's level, the visit level less its bonus.
func adventureExperience(s config.AdventureScalingConfig, boss bool, level int) int {
	return character.XPStepCost(max(1, level-s.VisitLevelBonus)) * s.Side(boss).ExperienceLevelPercent / 100
}

// AdventureScaledStats is an authored monster moved to an adventure level by
// its side's curve ratio; the chambers and the editor preview share it.
func AdventureScaledStats(s config.AdventureScalingConfig, d monster.MonsterDefinition, boss bool, level int) AdventureMonsterStats {
	if d.Level < 1 || level < 1 { // no level to scale from: the game leaves it as authored
		return AdventureMonsterStats{HP: d.MaxHitPoints, DamageMin: d.DamageMin, DamageMax: d.DamageMax, ArmorClass: d.ArmorClass, Experience: d.Experience}
	}
	hp := s.Side(boss).HP
	lo, hi := adventureDamageRange(s, d, boss, level)
	return AdventureMonsterStats{
		HP:         max(1, int(math.Round(float64(d.MaxHitPoints)*hp.At(level)/hp.At(d.Level)))),
		DamageMin:  lo,
		DamageMax:  hi,
		ArmorClass: adventureArmorClass(s, d, level),
		Experience: adventureExperience(s, boss, level),
	}
}

// adventureDamageRange is the authored attack moved to an adventure level by
// its side's hit curve; abilities authored as a percent of the attack follow.
func adventureDamageRange(s config.AdventureScalingConfig, d monster.MonsterDefinition, boss bool, level int) (int, int) {
	hit := s.Side(boss).Hit
	return monster.ScaleDamageBand(d.DamageMin, d.DamageMax, hit.At(level)/hit.At(d.Level))
}

// adventureArmorClass is the authored armor scaled to an adventure level.
func adventureArmorClass(s config.AdventureScalingConfig, d monster.MonsterDefinition, level int) int {
	return max(0, int(math.Round(float64(d.ArmorClass)*math.Pow(float64(level)/float64(d.Level), s.ArmorExponent))))
}

// Scale from the authored archetype, never from already-scaled runtime values.
func scaleAdventureMonster(s config.AdventureScalingConfig, m *monster.Monster3D, level int) {
	if m == nil || level < 1 || monster.MonsterConfig == nil {
		return
	}
	d, ok := monster.MonsterConfig.Monsters[m.Key]
	if !ok || d.Level < 1 {
		return
	}
	stats := AdventureScaledStats(s, d, m.IsBoss(), level)
	m.AdventureScaleLevel = level
	m.Level = level
	m.MaxHitPoints = stats.HP
	m.HitPoints = m.MaxHitPoints
	m.DamageMin, m.DamageMax = stats.DamageMin, stats.DamageMax
	m.ArmorClass = stats.ArmorClass
	m.Experience = stats.Experience
	if d.Abilities.Enrage.AtHP > 0 {
		m.Abilities.Enrage.AtHP = max(1, int(math.Round(float64(m.MaxHitPoints)*float64(d.Abilities.Enrage.AtHP)/float64(d.MaxHitPoints))))
	}
}
func (g *MMGame) restoreAdventureMonster(m *monster.Monster3D, level int) {
	scaleAdventureMonster(g.config.AdventureScaling, m, level)
	if m != nil && level > 0 && m.Challenge.Initialized {
		applyChallengeHP(m, m.Challenge.Bonus)
	}
	if m != nil {
		if v := g.adventure.Visits[m.HomeMap]; v != nil {
			g.applyAdventureBossArmor(m, g.adventureConfig(m.HomeMap), v)
		}
	}
}

func (g *MMGame) respawnAuthoredMonsters(w *world.World3D) {
	previous := w.Monsters
	w.RespawnAuthoredMonsters()
	for _, m := range w.Monsters {
		// Controls survive ordinary respawns. Retained allies already have live
		// stats; restoring them would heal or weaken them a second time.
		if !slices.Contains(previous, m) {
			level := 0
			if v := g.adventure.Visits[m.HomeMap]; v != nil {
				level = v.Level
			}
			g.restoreAdventureMonster(m, level)
		}
	}
}
