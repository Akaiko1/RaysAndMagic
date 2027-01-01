package game

import (
	"cmp"
	"math/rand"
	"slices"

	uitext "ugataima/assets/text"
	"ugataima/internal/character"
	"ugataima/internal/config"
	"ugataima/internal/monster"
	"ugataima/internal/spells"
	"ugataima/internal/status"
)

const (
	usedDecision uint16 = 1 << iota
	usedShot
	usedPoison
	usedHeal
	usedFirstStrike
	usedLock
)

func campaignFirst(m *monster.Monster3D, bit uint16) bool {
	if !m.Challenge.Initialized || m.Challenge.Used&bit != 0 {
		return false
	}
	m.Challenge.Used |= bit
	return true
}

func (g *MMGame) challengeAllies(m *monster.Monster3D, radius int, required string) []*monster.Monster3D {
	var allies []*monster.Monster3D
	distance := func(a *monster.Monster3D) float64 { return Distance(m.X, m.Y, a.X, a.Y) }
	for _, a := range g.world.Monsters {
		if a == m || !challengeEngaged(a) || a.IsBoss() || a.SummonedBy != "" || g.monsterActionHeld(a, g.turnBasedMode) || required != "" && !hasMove(a, required) {
			continue
		}
		if distance(a) <= float64(radius)*g.config.GetTileSize() && g.telegraphLOS(m, a.X, a.Y) {
			allies = append(allies, a)
		}
	}
	slices.SortFunc(allies, func(a, b *monster.Monster3D) int {
		if diff := cmp.Compare(distance(a), distance(b)); diff != 0 {
			return diff
		}
		return cmp.Compare(a.ID, b.ID)
	})
	return allies
}

// Both decisions use a single interval. A blocked interval resolves to the
// unmodified movement or strike, even if another move could have worked. An
// approach has looked for the party before it decides.
func (cs *CombatSystem) rollChallenge(m *monster.Monster3D, approach bool) bool {
	g := cs.game
	if !challengeEngaged(m) || m.IsBoss() || m.AIFoe != nil || !approach && !g.telegraphLOS(m, g.camera.X, g.camera.Y) {
		return false
	}
	sig := ""
	if !approach && m.Challenge.Opener && !m.Challenge.Active(m.Challenge.Signature) {
		sig = m.Challenge.Signature
	}
	shares := challengeDefinition(m).ActionShares(g.Difficulty, sig)
	if len(shares) == 1 {
		return false
	}
	draw := cs.challengeRoll
	if draw == nil {
		draw = rand.Float64
	}
	roll := draw() * 100
	for _, share := range shares {
		roll -= share.Percent
		if roll < 0 {
			return cs.tryChallengeMove(m, share.ID, approach)
		}
	}
	return false
}

func (cs *CombatSystem) challengeApproach(m *monster.Monster3D, turn bool) bool {
	if !challengeEngaged(m) || m.Challenge.Used&usedDecision != 0 || m.IsBoss() || !turn && (m.AttackCDFrames > 0 || m.State != monster.StatePursuing) || cs.partyInStrikeReach(m, turn) || cs.game.monsterMovementHeld(m) {
		return false
	}
	b := &config.Balance().Campaign
	reach := 0
	for _, id := range []string{"pounce", "volley", "entangle", "hunting_cry"} {
		if hasMove(m, id) {
			reach = b.PackRadius
			break
		}
	}
	if hasMove(m, "shockwave") {
		reach = max(reach, cs.game.Difficulty.Tier().WaveRange)
	}
	if reach == 0 || !cs.partyWithinTiles(m, float64(reach)) || !cs.game.telegraphLOS(m, cs.game.camera.X, cs.game.camera.Y) {
		return false
	}
	m.Challenge.Used |= usedDecision
	return cs.monsterActionScope(m, nil, func() bool {
		if !cs.rollChallenge(m, true) {
			return false
		}
		cs.armMonsterRTAttackCooldowns(m)
		cs.game.armMonsterAttackAnimation(m)
		return true
	})
}

func (cs *CombatSystem) tryChallengeMove(m *monster.Monster3D, id string, approach bool) bool {
	g := cs.game
	if id == "" || m.Challenge.Active(id) || !g.challengeBudget(id, id == m.Challenge.Signature) {
		return false
	}
	t, b := g.Difficulty.Tier(), &config.Balance().Campaign
	melee := !approach && cs.monsterUsesMeleeAgainstParty(m)
	ranged := !approach && !melee && m.HasRangedAttack()
	close := cs.partyWithinTiles(m, float64(b.PackRadius))
	if id == m.Challenge.Signature || id == "take_aim" || id == "crushing_blow" {
		if approach || id == "take_aim" && !ranged || id == "crushing_blow" && !melee || !cs.announceChallenge(m, id) {
			return false
		}
		if a := cs.monsterAction; a != nil {
			a.wholeCast = true
		}
		cs.armMonsterRTAttacks(m, m.TurnBasedAttackRate())
		return true
	}
	var primary *character.MMCharacter
	pct, extra := 0, 0
	school, rider := "physical", ""
	spell, contact := false, false
	switch id {
	case "pounce":
		if !approach || !close || m.Challenge.Pounced || !cs.executePounce(m, g.camera.X, g.camera.Y) {
			return false
		}
		m.Challenge.Pounced = true
		pct, contact = t.Pounce, true
	case "volley":
		if !close {
			return false
		}
		pct = 100 + min(b.VolleyPartners, len(g.challengeAllies(m, b.VolleyRadius, id)))*t.Volley
	case "hunting_cry":
		if !close || g.pressure.Hunt.Clock.Active() {
			return false
		}
		pack := g.challengeAllies(m, b.PackRadius, id)
		if !slices.ContainsFunc(pack, func(a *monster.Monster3D) bool {
			return cs.monsterMeleeAdjacentToParty(a) && !monsterInAttackTransit(a)
		}) {
			return false
		}
		h := cs.randomLivingMember()
		if h == nil {
			return false
		}
		g.pressure.Hunt = campaignMark{Clock: g.campaignClock(b.MarkRounds), Target: relicActorID(h), Charges: t.HuntHits, Percent: t.HuntPct}
		g.castBlow(m, huntCurtain).pack = pack
		g.startCrossing(huntCrossing, h, h, huntInk)
		g.AddCombatMessage(uitext.Text("combat.telegraph.prepare_on", m.Name, humanizeKey(id), h.Name))
	case "shield_breaker", "rend":
		if !melee {
			return false
		}
		primary = cs.randomLivingMember()
		if primary == nil {
			return false
		}
		contact = true
		if id == "shield_breaker" {
			pct, rider = t.Breaker, "poison"
		} else if rendWounded(primary) {
			pct = t.Wounded
		} else {
			pct = t.Rend
		}
	case "shockwave":
		if !cs.partyWithinTiles(m, float64(t.WaveRange)) {
			return false
		}
		pct = t.Wave
		if melee {
			rider = "poison"
		}
	case "entangle":
		if !close || !cs.announceChallenge(m, id) {
			return false
		}
		primary = g.campaignHero(g.pressure.Warning.Heroes[0])
		pct, spell = b.TetherPct, true
	case "split_shot", "arc":
		if !ranged || (id == "arc" && m.IsSilenced()) || len(g.alivePartyIndices()) < 2 {
			return false
		}
		school = challengeSchool(m)
		if id == "arc" {
			pct, extra, spell, rider = t.Arc, t.Bounce, true, "dispel"
		} else {
			pct, extra = t.Split, t.Split
		}
	case "life_tap":
		if !ranged || m.IsSilenced() || m.HitPoints >= m.MaxHitPoints {
			return false
		}
		pct, school, spell = t.Tap, "dark", true
	case "follow_through":
		if approach || (ranged && m.ProjectileSpell != "" && m.IsSilenced()) {
			return false
		}
		pct, contact = t.Follow, melee
		if ranged {
			school, spell = challengeSchool(m), m.ProjectileSpell != ""
		}
	default:
		return false
	}
	if id != "entangle" {
		g.bookChallenge(m, id)
	}
	if id != "hunting_cry" && id != "entangle" {
		g.AddCombatMessage(uitext.Text("combat.party_attack.cast", m.Name, humanizeKey(id)))
	}
	m.Challenge.Reserve = 0
	if pct == 0 {
		return true
	}
	if challengeFlies(id, contact) {
		shot := &challengeShot{move: id, blows: []monsterCharacterHit{challengeBlow(m, id, pct, school, false, spell, rider)}}
		if extra > 0 {
			shot.blows = append(shot.blows, challengeBlow(m, id, extra, school, false, spell, ""))
		}
		cs.looseChallenge(m, shot)
		return true
	}
	if primary == nil {
		primary = cs.randomLivingMember()
	}
	if primary == nil {
		return true
	}
	if id == "shockwave" {
		// One front for the whole action, even if every hero dodges.
		g.castBlow(m, waveCurtain).power = float64(t.WaveRange)
		defer cs.partyDamageEvent()()
	}
	cs.challengeHit(m, primary, id, pct, school, contact, spell, rider)
	if id == "shockwave" {
		for _, h := range cs.livingPartyMembers() {
			if h != primary {
				cs.challengeHit(m, h, id, pct, school, false, false, "")
			}
		}
	}
	return true
}

func challengeSchool(m *monster.Monster3D) string {
	return shotSchool(m.ProjectileSpell, m.ProjectileWeapon)
}

func shotSchool(spell, weapon string) string {
	if spell != "" {
		return spellDamageTypeStr(spell)
	}
	if w, ok := config.GetWeaponDefinition(weapon); ok && w != nil && w.DamageType != "" {
		return normalizeDamageTypeStr(w.DamageType)
	}
	return "physical"
}

// challengeShot is a move in flight: the blows it left with, each for another
// hero.
type challengeShot struct {
	move  string
	blows []monsterCharacterHit
}

// school is that of the first blow, or own for an ordinary shot.
func (s *challengeShot) school(own string) string {
	if s == nil {
		return own
	}
	return s.blows[0].DamageType
}

// challengeFlies: the move is thrown or shot, and strikes where that arrives.
func challengeFlies(id string, contact bool) bool {
	switch id {
	case "volley", "split_shot", "arc", "life_tap":
		return true
	}
	return id == "follow_through" && !contact
}

// looseChallenge sends a move at the party as the monster's own shot. A Volley
// throws campaign.volley_weapon, whoever throws it.
func (cs *CombatSystem) looseChallenge(m *monster.Monster3D, shot *challengeShot) {
	party, damage, weapon := monsterAttackDestination{}, shot.blows[0].Parts.Normal, m.ProjectileWeapon
	switch {
	case shot.move == "volley":
		weapon = config.Balance().Campaign.VolleyWeapon
	case m.ProjectileSpell != "":
		cs.launchMonsterSpell(m, spells.SpellID(m.ProjectileSpell), party, ProjectileOwnerMonster, func(mp *MagicProjectile) {
			mp.Damage, mp.AoeTiles, mp.Challenge = damage, 0, shot
		})
		return
	}
	cs.launchMonsterWeapon(m, weapon, party, ProjectileOwnerMonster, 1, func(_ int, arrow *Arrow) {
		arrow.Damage, arrow.Challenge = damage, shot
	})
}

// landChallengeShot picks the heroes a move strikes as its shot reaches them.
func (cs *CombatSystem) landChallengeShot(m *monster.Monster3D, shot *challengeShot, loosed int) {
	if len(shot.blows) > 1 {
		defer cs.partyDamageEvent()()
	}
	heroes := cs.randomLivingMembers(len(shot.blows))
	leap := shot.move == "arc" && len(heroes) > 1 && cs.game.crossingPairStanding()
	for i, h := range heroes {
		hit := shot.blows[i]
		hit.Loosed = loosed
		// A block or dodge still meets the arc. A hero killed by sharing
		// the first blow is already out of reach when the second arrives.
		if leap && i == 1 && cs.game.canBeHit(h) {
			cs.game.startCrossing(arcCrossing, heroes[0], h, schoolRGB(hit.DamageType))
		}
		cs.landChallenge(m, h, shot.move, hit)
	}
}

// challengeBlow is one hit of a move at pct of the monster's attack, with no
// rider but its own.
func challengeBlow(m *monster.Monster3D, id string, pct int, school string, contact, spell bool, rider string) monsterCharacterHit {
	hit := hitFromMonster(m, challengeScale(m.GetAttackDamage(), pct), school, false, 0, contact, spell)
	hit.Parts.True = 0
	hit.GrazesDodge = false
	hit.Aimed = !contact
	hit.Projectile = id == "take_aim" || challengeFlies(id, contact)
	hit.NoRiders = true
	hit.ChallengeRider = rider
	return hit
}

func (cs *CombatSystem) challengeHit(m *monster.Monster3D, h *character.MMCharacter, id string, pct int, school string, contact, spell bool, rider string) {
	if id == "follow_through" && contact {
		cs.game.castBlow(m, swingCurtain)
	}
	if id == "entangle" {
		// The tether strikes when it catches and again if broken, never on timeout.
		cs.game.castAtParty(m, id, false, 0)
	}
	cs.landChallenge(m, h, id, challengeBlow(m, id, pct, school, contact, spell, rider))
}

func rendWounded(h *character.MMCharacter) bool { return h.HitPoints*2 < h.MaxHitPoints }

// landChallenge lands one blow of a move and what follows from a wound.
func (cs *CombatSystem) landChallenge(m *monster.Monster3D, h *character.MMCharacter, id string, hit monsterCharacterHit) {
	g := cs.game
	b := &config.Balance().Campaign
	t := g.Difficulty.Tier()
	before := h.HitPoints
	deep := id == "rend" && rendWounded(h)
	struck := cs.monsterHitCharacter(m, h, uitext.Text("combat.party_attack.source", m.Name, humanizeKey(id)), hit)
	lost := hpLost(before, h.HitPoints)
	if struck {
		switch id {
		case "rend":
			if h.HitPoints < before || h.IsGone() {
				g.startCrossing(rendCrossing, h, h, [3]int{207, 12, 32}).strong = deep
			}
		case "shield_breaker":
			g.startCrossing(breakerCrossing, h, h, [3]int{143, 206, 255}).strong = lost > 0
		}
	}
	if lost <= 0 {
		return
	}
	switch id {
	case "life_tap", "blood_tithe":
		if id == "life_tap" {
			lost = challengeScale(lost, t.Leech)
		}
		if m.IsAlive() && cs.mendMonster(m, m, lost) && id == "life_tap" {
			g.returnLife(m)
		}
	case "shield_breaker":
		g.breachArmor(h, 1, t.Pierce)
	case "sunder":
		g.breachArmor(h, b.Elite.SunderHits, b.Elite.SunderArmor)
	case "blackout":
		if g.pressure.Blackout == nil {
			g.pressure.Blackout = make(map[uint64]status.DualClock)
		}
		g.pressure.Blackout[relicActorID(h)] = g.campaignClock(b.MarkRounds)
	}
}

func (cs *CombatSystem) releaseChallenge(m *monster.Monster3D, w challengeWarning) {
	g := cs.game
	b := &config.Balance().Campaign
	t := g.Difficulty.Tier()
	e := signaturePower(t)
	if len(w.Field.Tiles) > 0 {
		paint := campaignInk(w.Move)
		for i, cell := range w.Field.Tiles {
			x, y := TileCenterFromTile(cell[0], cell[1], g.config.GetTileSize())
			v := g.castOnSpot(paint, x, y)
			if config.AimedMaterial(paint.material) {
				// The field origin is the mark. Keep the muzzle at release,
				// even if the archer steps away during the flash.
				shot := cs.actorLaunch(m, nil, m.X, m.Y, x, y)
				v.shot = &shot
			}
			if i == 0 {
				// closeChallenge drops the field. Its cells stay fixed through release.
				v.field = &monster.TelegraphState{Origin: w.Field.Origin, Tiles: w.Field.Tiles}
			}
			if len(w.Field.Tiles) > 1 {
				v.inward = [2]int{w.Field.Origin[0] - cell[0], w.Field.Origin[1] - cell[1]}
			}
		}
		if !slices.Contains(w.Field.Tiles, g.campaignTile()) {
			return
		}
	}
	id := w.Move
	g.AddCombatMessage(uitext.Text("combat.telegraph.release", m.Name, humanizeKey(id)))
	pct, school, spell := 0, "physical", true
	switch id {
	case "war_cry":
		for _, key := range w.Allies {
			if a := g.monsterByID(key); challengeEngaged(a) && !g.monsterActionHeld(a, g.turnBasedMode) {
				g.buffBasic(a, e.WarCry)
				x, y := cs.monsterVisualPos(a)
				g.castOnSpot(campaignInk(id), x, y).sign = true
			}
		}
		return
	case "ground_break":
		pct, spell = b.BreakPct, false
	case "crushing_blow":
		pct, spell = t.Crush, false
	case "take_aim":
		pct, school, spell = t.Aim, challengeSchool(m), m.ProjectileSpell != ""
	case "crossfire":
		pct, school = e.Crossfire, "air"
	case "rupture":
		pct, school = e.Rupture, "earth"
	case "sunder":
		pct, spell = e.Sunder, false
	case "soul_chain":
		pct, school = e.SoulChain, "spirit"
	case "blackout":
		pct, school = e.Blackout, "mind"
	case "blood_tithe":
		pct, school = e.BloodTithe, "dark"
	case "reprisal":
		pct, school = e.Reprisal+e.ReprisalBonus*min(e.ReprisalLimit, w.Strikes), "fire"
	default:
		return
	}
	var targets []*character.MMCharacter
	if len(w.Heroes) == 0 {
		targets = cs.livingPartyMembers()
	} else {
		for _, key := range w.Heroes {
			if h := g.campaignHero(key); h != nil {
				targets = append(targets, h)
			}
		}
	}
	if len(targets) > 0 && len(w.Field.Tiles) == 0 {
		g.castAtParty(m, id, id == "blood_tithe", w.storedBlows())
	}
	if len(targets) > 1 || len(w.Heroes) == 0 {
		defer cs.partyDamageEvent()()
	}
	for _, h := range targets {
		cs.challengeHit(m, h, id, pct, school, id == "crushing_blow", spell, "")
	}
}
