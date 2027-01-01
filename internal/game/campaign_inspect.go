package game

import (
	"maps"
	"slices"
	"strconv"

	uitext "ugataima/assets/text"
	"ugataima/internal/config"
	"ugataima/internal/monster"
)

func challengeNativeBonus(d monster.MonsterDefinition, t *config.ChallengeTier, a *monster.PartyAttack) int {
	if a.Trigger == monster.PartyAttackOnAttack && t != nil {
		if a.Spell() && d.Challenge["surge"] != "" {
			return t.Surge
		}
		if !a.Spell() && d.Challenge["sharpshooter"] != "" {
			return t.Sharpshooter
		}
	}
	return 0
}

// nativeChance is the chance of a native attack of m. The campaign's bonus goes
// to the first attack of a round that can use it.
func nativeChance(m *monster.Monster3D, d monster.MonsterDefinition, t *config.ChallengeTier, a *monster.PartyAttack) float64 {
	if bonus := challengeNativeBonus(d, t, a); bonus > 0 && campaignFirst(m, usedShot) {
		return min(1, a.Chance+float64(bonus)/100)
	}
	return a.Chance
}

// restedMonster has used nothing this round, as a description sees it.
func restedMonster() *monster.Monster3D {
	return &monster.Monster3D{Challenge: monster.ChallengeState{Initialized: true}}
}

// CampaignAbility separates the name from its effect so the bestiary need
// never infer columns or move names from the wording in Identify.
type CampaignAbility struct{ Name, Effect string }

// CampaignTraits are the abilities the difficulty always adds, worded alike
// for Identify and the editor.
func CampaignTraits(d monster.MonsterDefinition, level config.Difficulty) []CampaignAbility {
	if level.Tier() == nil {
		return nil
	}
	var out []CampaignAbility
	for _, id := range slices.Sorted(maps.Keys(d.Challenge)) {
		if d.Challenge[id] == "fixed" {
			out = append(out, CampaignAbility{humanizeKey(id), traitEffect(d, level, id)})
		}
	}
	return out
}

func traitEffect(d monster.MonsterDefinition, level config.Difficulty, id string) string {
	t := level.Tier()
	b := &config.Balance().Campaign
	round := config.RoundsText(1)
	switch id {
	case "swarm":
		if t.SwarmCap <= b.SwarmPct {
			return uitext.Text("challenge.swarm_pack", t.SwarmCap)
		}
		return uitext.Text("challenge.swarm", b.SwarmPct, t.SwarmCap)
	case "sacrifice":
		return uitext.Text("challenge.cover_detail", t.CoverRadius)
	case "deep_toll":
		return uitext.Text("challenge.toll", t.Drain, t.Whisper)
	case "venom":
		return uitext.Text("challenge.venom_detail", t.Venom, round)
	case "surge", "sharpshooter":
		for i := range d.Abilities.PartyAttacks {
			a := &d.Abilities.PartyAttacks[i]
			if a.Spell() != (id == "surge") {
				continue
			}
			if bonus := challengeNativeBonus(d, t, a); bonus > 0 {
				return uitext.Text("challenge.shot_detail", a.Name, config.NumberText(nativeChance(restedMonster(), d, t, a)*100), round, bonus)
			}
		}
	case "channel":
		return uitext.Text("challenge.channel_detail", t.Channel)
	case "ambush":
		return uitext.Text("challenge.ambush_detail", t.Ambush)
	case "first_strike":
		return uitext.Text("challenge.first_strike_detail", round, t.FirstStrike)
	case "avenge":
		return uitext.Text("challenge.avenge_detail", config.RoundsText(b.MarkRounds), t.Avenge, round)
	case "lock_on":
		return uitext.Text("challenge.lock_detail", round, t.LockOn)
	case "mending":
		return uitext.Text("challenge.mending_detail", round, t.Mending)
	case "reinforce":
		return uitext.Text("challenge.reinforce_detail", t.Reinforce)
	case "ground_break":
		effect := uitext.Text("challenge.break_detail", config.RoundsText(b.ResponseRounds), b.BreakPct)
		if level.BreakRepeats() {
			effect += " " + uitext.Text("challenge.again", config.RoundsText(challengeRest(id)))
		}
		return effect
	}
	return ""
}

func CampaignAttackPercent(weight, open float64) string {
	return strconv.FormatFloat(weight*open/100, 'f', 2, 64)
}

// FirstOpenAttackPercent is the share of a round's first attacks that no native
// action takes, in the order the fight asks them: each rolls for what the ones
// before it left, and the campaign's bonus goes to the first that can use it.
// The editor previews an unwounded monster.
func FirstOpenAttackPercent(d monster.MonsterDefinition, t *config.ChallengeTier, hp, maxHP int) float64 {
	open := 100.
	take := func(chance float64) { open *= 1 - min(1, chance) }
	take(d.Abilities.RootParty.Chance)
	take(d.Abilities.RearBlink.Chance)
	take(d.Abilities.AllyHeal.Chance)
	if a := d.Abilities.BellActions; a.Authored() {
		warning, drain := a.Weights(hp, maxHP)
		take(float64(warning+drain) / 100)
	}
	if d.NativeReserve != nil {
		reserved := 0.
		for _, choice := range d.NativeChoices() {
			reserved += choice.Chance
		}
		take(reserved)
		return open
	}
	rested := restedMonster()
	for i := range d.Abilities.PartyAttacks {
		a := &d.Abilities.PartyAttacks[i]
		if a.Trigger != monster.PartyAttackOnAttack {
			continue
		}
		take(nativeChance(rested, d, t, a))
	}
	return open
}

// CampaignMonsterLines shows the actual spawn, including only the one
// signature it received and its current recovery.
func CampaignMonsterLines(d monster.MonsterDefinition, level config.Difficulty, m *monster.Monster3D) []string {
	t := level.Tier()
	if t == nil || m == nil || !m.Challenge.Initialized {
		return nil
	}
	var out []string
	add := func(text string) { out = append(out, text) }
	if d.Boss {
		add(uitext.Text("challenge.boost", t.BossPct))
	} else if len(d.Challenge) == 0 {
		return nil
	}
	var sig string
	c := &m.Challenge
	if c.Signature != "" {
		name := humanizeKey(c.Signature)
		add(uitext.Text("challenge.elite", name))
		add(CampaignMove(c.Signature, t).Effect)
		if c.Reserve > 0 {
			add(uitext.Text("challenge.reserve", c.Reserve))
		}
		if !c.Opener {
			add(uitext.Text("challenge.opener", name))
		} else if cd := c.Cooldowns[c.Signature]; cd.Active() {
			add(uitext.Text("challenge.lock", name, clockText(cd, config.GetTargetTPS())))
		} else {
			sig = c.Signature
		}
	}
	if c.Tracking {
		add(uitext.Text("challenge.locked_on", t.LockOn))
	}
	if c.Active("empowered") {
		add(uitext.Text("challenge.empowered", c.Buff))
	}

	for i, trait := range CampaignTraits(d, level) {
		if i == 0 {
			add(uitext.Text("challenge.moves"))
		}
		add(uitext.Text("challenge.trait", trait.Name, trait.Effect))
	}
	shares := d.ActionShares(level, sig)
	if len(shares) <= 1 {
		return out
	}
	add(CampaignRollTitle())
	for _, share := range shares {
		move := CampaignMove(share.ID, t)
		name := move.Name
		if cd := m.Challenge.Cooldowns[share.ID]; cd.Active() {
			name = uitext.Text("challenge.lock", name, clockText(cd, config.GetTargetTPS()))
		}
		if share.ID == "pounce" && m.Challenge.Pounced {
			name = uitext.Text("challenge.spent", name)
		}
		add(uitext.Text("challenge.option", name, config.NumberText(share.Percent)))
		if share.ID != "" && share.ID != sig {
			add(move.Effect)
		}
	}
	open := FirstOpenAttackPercent(d, t, m.HitPoints, m.MaxHitPoints)
	if open < 100 {
		add(uitext.Text("challenge.third"))
		for _, s := range shares {
			if s.ID != "" {
				add(uitext.Text("challenge.trait", humanizeKey(s.ID), uitext.Text("challenge.weight", CampaignAttackPercent(s.Percent, open))))
			}
		}
	}
	return out
}

// CampaignRollTitle heads the shares of the one attack that may become a move.
func CampaignRollTitle() string { return uitext.Text("challenge.roll_one", config.RoundsText(1)) }

// CampaignMove describes a potential action using the same tier-adjusted
// effect as live identification and casting tooltips, with its own times.
func CampaignMove(id string, t *config.ChallengeTier) CampaignAbility {
	if id == "" {
		return CampaignAbility{Name: uitext.Text("challenge.basic")}
	}
	b := &config.Balance().Campaign
	move := CampaignSignature(id, t)
	if _, cast := b.WarningVisuals[id]; cast && id != "entangle" { // the tether bites at once
		move.Effect += " " + uitext.Text("challenge.lands", config.RoundsText(b.ResponseRounds))
	}
	if id != "pounce" { // once for good
		move.Effect += " " + uitext.Text("challenge.again", config.RoundsText(challengeRest(id)))
	}
	return move
}

// CampaignSignature is a move without its times: the pool of elite casts
// states them once for all.
func CampaignSignature(id string, t *config.ChallengeTier) CampaignAbility {
	return CampaignAbility{humanizeKey(id), challengeEffect(id, t)}
}

// The same line explains a weighted move in the editor and an elite's
// fixed signature even while it is on cooldown.
func challengeEffect(id string, t *config.ChallengeTier) string {
	b := &config.Balance().Campaign
	mark := config.RoundsText(b.MarkRounds)
	e := signaturePower(t)
	school := uitext.Capitalize(b.School(id))
	switch id {
	case "pounce":
		return uitext.Text("challenge.pounce", t.Pounce)
	case "hunting_cry":
		return uitext.Text("challenge.hunting_cry", PluralizeCount(t.HuntHits, uitext.Text("challenge.attack_one"), uitext.Text("challenge.attack_many")), t.HuntPct, mark)
	case "volley":
		thrown, _ := config.GetWeaponDefinition(b.VolleyWeapon)
		return uitext.Text("challenge.volley", thrown.Name, b.PackRadius, t.Volley, b.VolleyPartners)
	case "shield_breaker":
		return uitext.Text("challenge.shield_breaker", t.Breaker, mark, t.Pierce)
	case "rend":
		return uitext.Text("challenge.rend", t.Rend, t.Wounded)
	case "shockwave":
		return uitext.Text("challenge.shockwave", t.Wave, t.WaveRange)
	case "entangle":
		return uitext.Text("challenge.entangle", b.TetherPct, config.RoundsText(b.ResponseRounds), t.Exit)
	case "crushing_blow":
		return uitext.Text("challenge.aim", t.Crush)
	case "take_aim":
		return uitext.Text("challenge.aim", t.Aim)
	case "split_shot":
		return uitext.Text("challenge.split_shot", t.Split)
	case "arc":
		return uitext.Text("challenge.arc", t.Arc, t.Bounce)
	case "life_tap":
		return uitext.Text("challenge.life_tap", t.Tap, school, t.Leech)
	case "follow_through":
		return uitext.Text("challenge.follow_through", t.Follow)
	case "rupture":
		return uitext.Text("challenge.rupture", e.Rupture, school)
	case "blood_tithe":
		return uitext.Text("challenge.blood_tithe", e.BloodTithe, school)
	case "crossfire":
		return uitext.Text("challenge.crossfire", e.Crossfire, school)
	case "sunder":
		return uitext.Text("challenge.sunder", e.Sunder, e.SunderHits, mark, e.SunderArmor)
	case "reprisal":
		return uitext.Text("challenge.reprisal", e.Reprisal, school, e.ReprisalBonus, e.ReprisalLimit)
	case "blackout":
		return uitext.Text("challenge.blackout_cast", e.Blackout, school, e.HealingPct, mark)
	case "soul_chain":
		return uitext.Text("challenge.soul_chain", e.SoulChain, school, e.SoulChainHeroes)
	case "war_cry":
		return uitext.Text("challenge.war_cry", e.WarCryAllies, e.WarCry, mark)
	}
	return ""
}
