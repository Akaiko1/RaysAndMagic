package game

import (
	"cmp"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"ugataima/internal/character"
	"ugataima/internal/config"
	"ugataima/internal/items"
	"ugataima/internal/monster"
	"ugataima/internal/playerprofile"
	"ugataima/internal/quests"
	"ugataima/internal/storage"
	"ugataima/internal/world"
)

// LoadPlayerProfile opens the application profile after content boot.
// Simulation fixtures intentionally omit this external persistence boundary.
func (g *MMGame) LoadPlayerProfile() {
	if g.playerProfile != nil {
		return
	}
	g.openPlayerProfile(storage.AppSavePath("player_profile.json"))
}

func (g *MMGame) openPlayerProfile(path string) {
	g.playerProfileError = ""
	p, err := playerprofile.Open(path)
	g.playerProfile = p
	if err != nil {
		g.playerProfileError = err.Error()
		fmt.Printf("Warning: player statistics unavailable: %v\n", err)
		return
	}
	g.reconcileProfileLootGroups()
}

// profileLootGroup is the collecting statistic an item unit counts toward:
// cards, legendary loot, or neither. Legendary loot is a legendary find of
// the current catalog - what the Legendary Showcase collects: no quest items
// (the dragon statuettes), no class starting kit.
func profileLootGroup(it items.Item) string {
	for _, group := range profileLootGroups {
		if group.holds(it) {
			return group.name
		}
	}
	return ""
}

func profileItemKey(it items.Item) string { return fmt.Sprintf("%d:%s", it.Type, it.Name) }

// profileLootGroups are the collecting statistics, first match wins: the
// recording path and the rebuild on profile open both read this one list.
var profileLootGroups = []struct {
	name  string
	holds func(items.Item) bool
}{
	{"cards_found", func(it items.Item) bool { return it.Type == items.ItemCard }},
	{"legendary_loot", func(it items.Item) bool { return legendaryStampKey(it) != "" }},
}

// reconcileProfileLootGroups rebuilds the collecting statistics from the
// complete loot ranking (one entry per item, recorded with them since the
// start) by the current catalog. A rarity change, a quest item an older rule
// counted, a new legendary or a removed legendary moves its units out of or
// into a group; cards count by type, so a removed card stays found. The total
// loot is untouched.
func (g *MMGame) reconcileProfileLootGroups() {
	d := &g.playerProfile.Data
	rebuilt := map[string]map[string]playerprofile.Entry{}
	totals := map[string]int64{}
	for key, e := range d.Rankings["loot"] {
		typ, name, _ := strings.Cut(key, ":")
		n, err := strconv.Atoi(typ)
		if err != nil {
			continue
		}
		it := items.Item{Type: items.ItemType(n), Name: name}
		normalizeItemFromConfig(&it)
		group := profileLootGroup(it)
		if group == "" {
			continue
		}
		if rebuilt[group] == nil {
			rebuilt[group] = map[string]playerprofile.Entry{}
		}
		rebuilt[group][key] = playerprofile.Entry{Name: e.Name, Icon: e.Icon, Count: e.Count}
		totals[group] += e.Count
	}
	changed := false
	for _, group := range profileLootGroups {
		name := group.name
		if maps.Equal(d.Rankings[name], rebuilt[name]) && d.Counters[name] == totals[name] {
			continue
		}
		d.Rankings[name], d.Counters[name] = rebuilt[name], totals[name]
		changed = true
	}
	if changed {
		g.playerProfile.Checkpoint()
	}
}

func (g *MMGame) profileAdd(metric string, amount int64) {
	if g.playerProfile == nil {
		return
	}
	g.profileTally(metric, amount)
	g.evaluateAchievements()
}

// profileTally adds to a lifetime counter and to the same counter of this
// campaign's difficulty and of every easier one. The profile must be open.
func (g *MMGame) profileTally(metric string, amount int64) {
	d := &g.playerProfile.Data
	d.Add(metric, amount)
	for _, tiered := range g.CampaignDifficulty().Metrics(metric) {
		d.Add(tiered, amount)
	}
}

func (g *MMGame) evaluateAchievements() {
	if g.playerProfile == nil {
		return
	}
	changed := false
	for _, def := range config.GetAchievements() {
		if g.playerProfile.Data.Unlock(def.Key, def.AnyOf, def.Target, time.Now()) {
			g.pendingAchievements = append(g.pendingAchievements, def)
			changed = true
		}
	}
	if changed {
		g.playerProfile.Checkpoint()
	}
}

// updatePlayerProfile observes durable state but never treats restoration as a
// new kill, spell, loot roll or movement. Old saves can prove roster/promotions.
func (g *MMGame) updatePlayerProfile(now time.Time) {
	elapsed := now.Sub(g.profileLastTick)
	g.profileLastTick = now
	if g.playerProfile == nil {
		return
	}
	if g.appScreen == AppScreenInGame && g.party != nil {
		d := &g.playerProfile.Data
		won := g.gameVictory || g.victoryAcknowledged
		if g.questManager != nil {
			won = won || g.questManager.VictoryCompleted()
		}
		d.ObserveRun(g.playthroughID, won, g.gameOver)
		d.RankVictory(g.playthroughID, g.CampaignDifficulty().Metrics)
		active, captives, reserve := character.StartingRoster(g.config)
		rosterSize := len(active) + len(captives) + len(reserve)
		if rosterSize > 0 && len(g.party.Captive) == 0 && len(g.party.Members)+len(g.party.Reserve) >= rosterSize {
			if len(captives) > 0 {
				d.ObserveHistorical("captives_freed", int64(len(captives)))
			}
		}
		g.recordProfileActiveHeroes()
		for _, group := range [][]*character.MMCharacter{g.party.Members, g.party.Reserve} {
			for _, c := range group {
				if c == nil {
					continue
				}
				d.Observe("highest_level", int64(c.Level))
				switch c.Promotion {
				case character.PromotionArchmage:
					d.ObserveHistorical("promotion:archmage", 1)
				case character.PromotionLich:
					d.ObserveHistorical("promotion:lich", 1)
				}
			}
		}
		g.evaluateAchievements()
		loading := g.loadingStall()
		if !loading {
			g.recordProfileExploration(g.camera.X, g.camera.Y)
		}
		if !g.gameOver && !g.sceneCoveredByOverlay() && !loading && elapsed > 0 && elapsed < 250*time.Millisecond {
			activeNS := elapsed.Nanoseconds()
			d.Add("play_ns", activeNS)
			mode := "rt_ns"
			if g.turnBasedMode {
				mode = "tb_ns"
			}
			d.Add(mode, activeNS)
			for _, c := range g.party.Members {
				if c != nil {
					d.Rank("classes", c.GetClassKey(), c.Class.String(), g.portraitSpriteName(c), activeNS)
				}
			}
			if wm := world.GlobalWorldManager; wm != nil {
				key := wm.CurrentMapKey
				name, icon := profileRegionPresentation(key)
				d.Rank("regions", key, name, icon, activeNS)
			}
		}
	}
	if now.Sub(g.profileLastCheckpoint) >= 5*time.Second {
		g.playerProfile.Checkpoint()
		g.profileLastCheckpoint = now
	}
	// Achievement news waits its turn instead of displacing quest news. Once
	// queued, it is protected from overflow; loading uses the same top channel.
	if g.appScreen == AppScreenInGame && len(g.pendingAchievements) > 0 {
		def := g.pendingAchievements[0]
		g.pendingAchievements = g.pendingAchievements[1:]
		g.queueBanner(bannerAchievement, "Achievement unlocked - "+def.Name)
		g.screenBannerQueue[len(g.screenBannerQueue)-1].icon = def.Icon
	}
	if g.sceneCoveredByOverlay() && len(g.screenBannerQueue) > 0 && g.screenBannerQueue[0].kind != bannerAchievement {
		for i, b := range g.screenBannerQueue {
			if b.kind == bannerAchievement {
				copy(g.screenBannerQueue[1:i+1], g.screenBannerQueue[:i])
				g.screenBannerQueue[0] = b
				break
			}
		}
	}

}

// Authored hero names (character.SameHeroName) identify roster members
// (classes are not unique).
// Benched and captive heroes are deliberately absent from this observation.
func (g *MMGame) recordProfileActiveHeroes() {
	d := &g.playerProfile.Data
	if d.AchievementHeroes == nil {
		d.AchievementHeroes = map[string]bool{}
	}
	active, captives, recruits := character.StartingRoster(g.config)
	complete, total := true, 0
	for _, group := range [][]config.RosterEntry{active, captives, recruits} {
		for _, hero := range group {
			total++
			for _, member := range g.party.Members {
				if member != nil && character.SameHeroName(member.Name, hero.Name) {
					d.AchievementHeroes[hero.Name] = true
					break
				}
			}
			complete = complete && d.AchievementHeroes[hero.Name]
		}
	}
	if total > 0 && complete {
		d.Observe("all_heroes_played", 1)
	}
}

// validateAchievementTargets: an achievement for the death of one enemy names an
// enemy there is.
func validateAchievementTargets() error {
	for _, def := range config.GetAchievements() {
		for _, metric := range def.AnyOf {
			name, _, _ := config.SplitMetric(metric)
			key, ok := strings.CutPrefix(name, killsOf)
			if _, known := monster.MonsterConfig.Monsters[key]; ok && !known {
				return fmt.Errorf("assets/achievements.yaml %q: any_of %q: no monster %q", def.Key, metric, key)
			}
		}
	}
	return nil
}

// killsOf and elitesOf name the counter of one monster's deaths and of the elites
// with one signature, its key following.
const (
	killsOf  = "kills:"
	elitesOf = "elites:"
)

// recordProfileKill counts a credited death. An enemy under the party's charm or
// bind is not one. One that broke free is.
func (g *MMGame) recordProfileKill(m *monster.Monster3D) {
	if g.playerProfile == nil || m == nil || onPartySide(m) {
		return
	}
	// This transient guard belongs to the loaded world: a kill replayed after
	// loading is real lifetime activity, but repeated cleanup of one corpse is not.
	if g.profileKilled == nil {
		g.profileKilled = map[string]bool{}
	}
	id := m.ID
	if id == "" {
		id = fmt.Sprintf("%p", m)
	}
	if g.profileKilled[id] {
		return
	}
	g.profileKilled[id] = true
	d := &g.playerProfile.Data
	// What was called in counts for the lifetime record, never for the
	// difficulty's own: a call can be repeated for ever.
	tally := func(metric string) { d.Add(metric, 1) }
	if killOfCampaign(m) {
		tally = func(metric string) { g.profileTally(metric, 1) }
	}
	tally("kills")
	tally(killsOf + m.Key)
	if g.dayNightIsNight {
		tally("night_kills")
	}
	if m.IsBoss() {
		tally("bosses")
		d.Rank("bosses", m.Key, m.Name, "monster:"+m.GetSpriteType(), 1)
		if !slices.ContainsFunc(g.party.Members, func(c *character.MMCharacter) bool { return !c.CanAct() }) {
			tally("flawless_bosses")
		}
	}
	if m.IsChampion() {
		tally("champions")
	}
	if m.Challenge.Signature != "" {
		g.recordProfileElite(m.Challenge.Signature)
	}
	d.Rank("kills", m.Key, m.Name, "monster:"+m.GetSpriteType(), 1)
	g.evaluateAchievements()
}

// recordProfileElite counts an elite by its signature move, and how many
// different signatures have fallen on this difficulty and on each easier one.
func (g *MMGame) recordProfileElite(signature string) {
	g.profileTally("elites", 1)
	g.profileTally(elitesOf+signature, 1)
	d := &g.playerProfile.Data
	for _, from := range g.CampaignDifficulty().AndEasier() {
		seen := int64(0)
		for _, s := range monster.Signatures {
			if d.Counters[from.Metric(elitesOf+s)] > 0 {
				seen++
			}
		}
		d.Observe(from.Metric("elite_signatures"), seen)
	}
}

func (g *MMGame) recordProfileLoot(loot []items.Item) {
	g.recordProfileLootSource(loot, false)
}

// Both placed chests and encounter chests use the same item-unit accounting.
func (g *MMGame) recordProfileLootSource(loot []items.Item, chest bool) {
	if g.playerProfile == nil {
		return
	}
	for _, it := range loot {
		n := int64(it.Count())
		key, icon := profileItemKey(it), itemTooltipIconName(it)
		g.playerProfile.Data.Add("loot", n)
		g.playerProfile.Data.RankValued("loot", key, it.Name, icon, n, int64(it.Attributes["value"]))
		if chest {
			g.playerProfile.Data.Add("chest_loot", n)
			g.playerProfile.Data.Rank("chest_loot", key, it.Name, icon, n)
		}
		if group := profileLootGroup(it); group != "" {
			g.profileTally(group, n)
			g.playerProfile.Data.Rank(group, key, it.Name, icon, n)
		}
		if def, _, ok := config.ItemDefOf(it); ok && def.DifficultyRelic() {
			g.profileTally("relics", n)
		}
	}
}

// Count committed quest resolutions: claims, promotions and automatic rewards.
// Callers own the one-shot transition; restoring resolved quests never calls this.
// Keep the historical total even when older records lack per-quest details.
func (g *MMGame) recordProfileQuestResolution(quest *quests.Quest) {
	if g.playerProfile == nil || quest == nil || quest.Definition == nil || !quest.Completed {
		return
	}
	rewards := quest.Definition.Rewards
	d := &g.playerProfile.Data
	g.profileTally("quest_rewards", 1)
	d.Rank("quest_rewards", quest.ID, quest.Definition.Name, "icon_achievement_archmage", 1)
	d.Add("quest_gold", int64(rewards.Gold))
	d.Add("quest_xp", int64(rewards.Experience))
	d.Add("quest_arena_points", int64(rewards.ArenaPoints))
	g.evaluateAchievements()
}

// Record the committed payment, not the number of goods received. Shop-wide
// currencies and per-entry overrides both pass the resolved currency here.
func (g *MMGame) recordProfileItemTrade(key, name string, units int) {
	if g.playerProfile == nil || key == "" || units <= 0 {
		return
	}
	g.playerProfile.Data.Add("items_traded", int64(units))
	g.playerProfile.Data.Rank("items_traded", key, name, config.ItemIconPrefix+key, int64(units))
}

func (g *MMGame) recordProfileTravel(origin, destination string) {
	if origin != "" && origin != destination {
		g.profileAdd("departures:"+origin, 1)
	}
}

// Called once per tile entered by RT/TB walking, before any arrival teleporter.
func (g *MMGame) recordProfileStep() {
	if g.playerProfile == nil {
		return
	}
	g.profileAdd("steps", 1)
	g.recordProfileExploration(g.camera.X, g.camera.Y)
}

// Damage rankings measure net HP lost to direct attacks (including sacrifice,
// AoE and eradication), after mitigation and survival effects; a share put
// off as a debt counts when it lands. DoTs/environment have no persistent
// attacker identity and are deliberately not attributed.
func (g *MMGame) beginProfileMonsterHit(m *monster.Monster3D, name string) func() {
	if g.playerProfile == nil || g.party == nil {
		return func() {}
	}
	return g.beginProfileAttack(profileAttacker(m, name))
}

// profileAttacker is a hit's attacker as the damage rankings name it: the
// monster by key, else the named source.
func profileAttacker(m *monster.Monster3D, name string) character.Attacker {
	if m != nil {
		return character.Attacker{Key: m.Key, Name: m.Name, Icon: "monster:" + m.GetSpriteType()}
	}
	return character.Attacker{Key: "source:" + strings.ToLower(name), Name: name, Icon: "icon_achievement_first_blood"}
}

// creditProfileShares credits one landing of put-off shares: its HP loss split
// between the shares' attackers by amount, each point the rounding leaves to
// a different attacker, the largest fraction first (the first booked on a
// tie), so nobody is credited past their share; the knockout to the largest
// share (the first booked on a tie).
func (g *MMGame) creditProfileShares(shares []character.HeroDebt, loss, ko int) {
	if g.playerProfile == nil || loss <= 0 {
		return
	}
	var by []character.HeroDebt // one entry per attacker, in booking order
	total := 0
	for _, s := range shares {
		total += s.Amount
		i := slices.IndexFunc(by, func(o character.HeroDebt) bool { return o.Attacker == s.Attacker })
		if i < 0 {
			by = append(by, character.HeroDebt{Attacker: s.Attacker})
			i = len(by) - 1
		}
		by[i].Amount += s.Amount
	}
	if total <= 0 {
		return
	}
	loss = min(loss, total) // the shares are all there is to credit
	top := 0
	for i, s := range by {
		if s.Amount > by[top].Amount {
			top = i
		}
	}
	left := loss
	fraction := make([]int, len(by))
	for i, s := range by {
		by[i].Amount, fraction[i] = loss*s.Amount/total, loss*s.Amount%total
		left -= by[i].Amount
	}
	order := make([]int, len(by))
	for i := range order {
		order[i] = i
	}
	slices.SortStableFunc(order, func(a, b int) int { return cmp.Compare(fraction[b], fraction[a]) })
	for _, i := range order[:left] { // each fraction is under a point: left < len(by)
		by[i].Amount++
	}
	for i, s := range by {
		k := 0
		if i == top {
			k = ko
		}
		g.creditProfileAttack(s.Attacker, s.Amount, k)
	}
}

// beginProfileAttack credits to a the party's HP loss and knockouts between
// this call and the call of the func it returns.
func (g *MMGame) beginProfileAttack(a character.Attacker) func() {
	if g.playerProfile == nil || g.party == nil {
		return func() {}
	}
	before := make([]int, len(g.party.Members))
	for i, c := range g.party.Members {
		if c != nil {
			before[i] = c.HitPoints
		}
	}
	return func() {
		loss, ko := 0, 0
		for i, c := range g.party.Members {
			if c == nil || i >= len(before) {
				continue
			}
			loss += hpLost(before[i], c.HitPoints)
			if before[i] > 0 && c.HitPoints <= 0 {
				ko++
			}
		}
		if loss > 0 {
			g.creditProfileAttack(a, loss, ko)
		}
	}
}

// creditProfileAttack adds loss HP and ko knockouts to the totals and to a's
// danger and knockout ranks.
func (g *MMGame) creditProfileAttack(a character.Attacker, loss, ko int) {
	name := a.Name
	if name == "" {
		name = "Unknown monster"
	}
	d := &g.playerProfile.Data
	d.Add("monster_damage", int64(loss))
	d.Add("knockouts", int64(ko))
	d.Rank("danger", a.Key, name, a.Icon, int64(loss))
	d.Rank("knockouts", a.Key, name, a.Icon, int64(ko))
}

// Paused achievements use the interface clock; the world clock owns all other
// news. Loading freezes this channel while its own indicator is visible.
func (g *MMGame) tickPausedAchievementBanner() {
	if g.loadingStall() {
		return
	}
	if b := g.visibleScreenBanner(); b != nil && b.kind == bannerAchievement {
		b.frame++
		if b.frame >= g.bannerLifetime(b.kind) {
			g.screenBannerQueue = g.screenBannerQueue[1:]
		}
	}
}
