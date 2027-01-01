package game

import (
	"cmp"
	"hash/fnv"
	"math"
	"math/rand"
	"slices"

	"ugataima/internal/character"
	"ugataima/internal/config"
	"ugataima/internal/monster"
)

func (g *MMGame) CampaignDifficulty() config.Difficulty { return g.Difficulty.Normalized() }

// canBeHit: blows, fields and hazards still reach this hero: one who stands,
// and on the difficulties with death one lying unconscious.
func (g *MMGame) canBeHit(h *character.MMCharacter) bool {
	return h.CanAct() || h != nil && !h.IsGone() && g.Difficulty.HeroHPFloor() < 0
}

func challengeScale(value, pct int) int { return (value*pct + 50) / 100 }

func challengeDefinition(m *monster.Monster3D) monster.MonsterDefinition {
	if m == nil || monster.MonsterConfig == nil {
		return monster.MonsterDefinition{}
	}
	return monster.MonsterConfig.Monsters[m.Key]
}

// A fallen actor can still have a target until the current pass removes it.
func challengeEngaged(m *monster.Monster3D) bool {
	return m != nil && m.Challenge.Initialized && m.IsAlive() && m.TargetsParty()
}

func hasMove(m *monster.Monster3D, id string) bool {
	return m != nil && m.Challenge.Initialized && m.SummonedBy == "" && !m.IsPartyControlled() && monster.MonsterConfig != nil && monster.MonsterConfig.Monsters[m.Key].Challenge[id] != ""
}

// Both the cast and its description use the same tier-adjusted powers.
// Only the extra damage of War Cry changes, not its allies' base attacks.
func signaturePower(t *config.ChallengeTier) config.EliteBalance {
	e := config.Balance().Campaign.Elite
	scale := func(n int) int { return challengeScale(n, t.Rank.PowerPct) }
	e.Rupture, e.BloodTithe, e.Crossfire = scale(e.Rupture), scale(e.BloodTithe), scale(e.Crossfire)
	e.Sunder, e.Blackout, e.SoulChain = scale(e.Sunder), scale(e.Blackout), scale(e.SoulChain)
	e.Reprisal, e.ReprisalBonus = scale(e.Reprisal), scale(e.ReprisalBonus)
	e.WarCry = 100 + scale(e.WarCry-100)
	return e
}

// Scale from the live visit, before restoring saved red HP. A respawn or a
// new adventure visit supplies a fresh base, never a previously boosted one.
func applyChallengeHP(m *monster.Monster3D, pct int) {
	if pct == 0 {
		return
	}
	before := m.MaxHitPoints
	m.MaxHitPoints = challengeScale(before, 100+pct)
	if m.HitPoints > 0 {
		m.HitPoints += m.MaxHitPoints - before
	}
	m.Challenge.Bonus = pct
	if m.IsBoss() {
		d := challengeDefinition(m)
		if d.MaxHitPoints > 0 {
			scale := func(hp int) int { return (hp*m.MaxHitPoints + d.MaxHitPoints/2) / d.MaxHitPoints }
			m.Abilities.Enrage.AtHP = scale(d.Abilities.Enrage.AtHP)
			m.Abilities.Teleport.AtHP = scale(d.Abilities.Teleport.AtHP)
		}
	}
}

// Replace a smaller bonus without stacking it or restoring lost HP. The
// rounded inverse is exact because every step from one base HP to the next
// adds at least one boosted HP.
func raiseChallengeHP(m *monster.Monster3D, pct int) {
	if pct <= m.Challenge.Bonus {
		return
	}
	scale := 100 + m.Challenge.Bonus
	base := (m.MaxHitPoints*100 + scale/2) / scale
	missing := m.MaxHitPoints - m.HitPoints
	m.MaxHitPoints, m.HitPoints = base, base
	applyChallengeHP(m, pct)
	m.HitPoints -= missing
}

// scaleCampaignMonster gives the tier's attack and HP. An elite's own larger
// HP bonus then replaces the HP, never the attack.
func scaleCampaignMonster(m *monster.Monster3D, tier *config.ChallengeTier) {
	m.Challenge.AttackPct = tier.AttackPct
	raiseChallengeHP(m, tier.RegularHPPct)
}

// Old Hard saves had no promotion roll. Only untouched spawns join that
// roll. Impossible and already rolled Hard spawns retain their ranks.
// Elites and a boss's adds saved without the bonuses receive them.
func (g *MMGame) restoreCampaignStats(m *monster.Monster3D) {
	t := g.Difficulty.Tier()
	c := &m.Challenge
	if t == nil || c.Excluded || !m.IsAlive() || isPurePartySummon(m) {
		return
	}
	if m.SummonedBy == "" {
		if !c.Initialized || !challengeDefinition(m).CampaignScaled() {
			return
		}
		if g.Difficulty == config.Hard && c.AttackPct == 0 && c.Signature == "" && !c.Contact && !m.IsPartyControlled() && !m.WasAttacked && m.HitPoints == m.MaxHitPoints {
			c.Initialized = false
			return
		}
	}
	scaleCampaignMonster(m, t)
}

func (g *MMGame) prepareCampaignMonsters() {
	if g.world == nil || g.Difficulty.Tier() == nil {
		return
	}
	g.prepareCampaignRoster(g.world.Monsters)
}

func (g *MMGame) prepareCampaignRoster(roster []*monster.Monster3D) {
	tier := g.Difficulty.Tier()
	if tier == nil {
		return
	}
	var batches map[string][]*monster.Monster3D
	for _, m := range roster {
		if m == nil || m.Challenge.Initialized || !m.IsAlive() || m.SummonedBy != "" || m.NoKillRewards || m.IsAmbient() || m.IsChampion() || m.Challenge.Excluded {
			continue
		}
		if m.IsBoss() {
			m.Challenge.Initialized = true
			applyChallengeHP(m, tier.BossPct)
			continue
		}
		d := challengeDefinition(m)
		if len(d.Challenge) == 0 {
			continue
		}
		m.Challenge.Initialized = true
		if d.CampaignScaled() {
			scaleCampaignMonster(m, tier)
		}
		if d.CampaignRank(tier, m.Level) {
			if batches == nil {
				batches = make(map[string][]*monster.Monster3D)
			}
			batches[m.HomeMap] = append(batches[m.HomeMap], m)
		}
	}
	for home, batch := range batches {
		g.rankCampaignBatch(home, batch, roster)
	}
}

// The playthrough and spawn IDs seed a local stream. No combat RNG is
// consumed by reading a save, drawing the UI or walking into an old region.
func (g *MMGame) rankCampaignBatch(home string, batch, roster []*monster.Monster3D) {
	tier := g.Difficulty.Tier()
	b := tier.Rank
	slices.SortFunc(batch, func(a, c *monster.Monster3D) int { return cmp.Compare(a.ID, c.ID) })
	h := fnv.New64a()
	h.Write([]byte(g.playthroughID + "\x00" + home))
	for _, m := range batch {
		h.Write([]byte("\x00" + m.ID))
	}
	rng := rand.New(rand.NewSource(int64(h.Sum64())))
	var anchors, pool []*monster.Monster3D
	for _, m := range roster {
		if m != nil && m.HomeMap == home && m.IsAlive() && m.Challenge.Signature != "" {
			anchors = append(anchors, m)
		}
	}
	promote := func(m *monster.Monster3D, random bool) {
		m.Challenge.Promoted = random
		m.Challenge.Signature = monster.Signatures[rng.Intn(len(monster.Signatures))]
		raiseChallengeHP(m, b.HPPct)
		m.Challenge.Reserve = challengeScale(m.MaxHitPoints, b.ReservePct)
		anchors = append(anchors, m)
	}
	for _, m := range batch {
		if challengeDefinition(m).Elite {
			promote(m, false)
		} else {
			pool = append(pool, m)
		}
	}
	n := (len(pool) + rng.Intn(b.Every)) / b.Every
	rng.Shuffle(len(pool), func(i, j int) { pool[i], pool[j] = pool[j], pool[i] })
	for range n {
		best, score := 0, -1.
		for i, m := range pool {
			near := math.Inf(1)
			for _, other := range anchors {
				near = min(near, Distance(m.X, m.Y, other.X, other.Y))
			}
			if near > score {
				best, score = i, near
			}
		}
		promote(pool[best], true)
		pool = slices.Delete(pool, best, best+1)
	}
}

func (g *MMGame) grantSwarm(band []*monster.Monster3D) {
	t := g.Difficulty.Tier()
	if t == nil {
		return
	}
	partners := 0
	for _, m := range band {
		if hasMove(m, "swarm") && !m.Challenge.Contact {
			partners++
		}
	}
	pct := min(t.SwarmCap, (partners-1)*config.Balance().Campaign.SwarmPct)
	for _, m := range band {
		if !hasMove(m, "swarm") || m.Challenge.Contact || m.Challenge.Bonus >= pct || m.HitPoints != m.MaxHitPoints {
			continue
		}
		raiseChallengeHP(m, pct)
	}
}
