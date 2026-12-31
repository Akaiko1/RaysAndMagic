package game

import (
	"math"
	uitext "ugataima/assets/text"

	"ugataima/internal/character"
	"ugataima/internal/config"
	"ugataima/internal/monster"
	"ugataima/internal/status"
)

// restParty cures afflictions, fully restores every living member's HP/SP and wakes the
// unconscious. The dead and eradicated stay down - revival is a separate rite.
func (g *MMGame) restParty() {
	g.pressure = campaignPressure{}
	g.partyRoot = status.DualClock{}
	g.partyHinder = PartyHinderState{}
	for i, m := range g.party.Members {
		if m == nil || m.IsGone() {
			continue
		}
		healed := m.HitPoints < m.MaxHitPoints
		m.HitPoints = m.MaxHitPoints
		m.SpellPoints = m.MaxSpellPoints
		m.CureRestConditions()
		m.RareClass.Anchor = character.SpatialAnchor{}
		if healed {
			g.TriggerPartyHeal(i) // same rising green "+" the heal spells show
		}
	}
}

// TryCamp spends the camp's food (balance.yaml camp) to rest in the field
// (full HP/SP), refused by safeToPrepare (a monster pressing the party, or a
// hostile body within the camp radius) or when the larder is short. Returns
// the message to show and whether it worked.
func (g *MMGame) TryCamp() (string, bool) {
	if reason := g.campBlocked(); reason != "" {
		return reason, false
	}
	g.party.Food -= config.Balance().Camp.FoodCost
	g.restParty()
	return uitext.Text("ui.camp_rested"), true
}

// campBlocked is TryCamp's refusal without spending anything; "" means the
// party can camp now.
func (g *MMGame) campBlocked() string {
	if g.party.Food < config.Balance().Camp.FoodCost {
		return uitext.Text("ui.camp_no_food")
	}
	if reason, safe := g.safeToPrepare(campActivity()); !safe {
		return reason
	}
	return ""
}

// applyPartyStatBonuses pushes the aggregate buff bonuses (g.statBonuses) onto
// every active member and re-derives MaxHP/MaxSP preserving current values.
// MUST be called after every change to g.statBonuses - it is what makes buffs
// behave like real stats everywhere (combat formulas AND HP/SP maxima).
func (g *MMGame) applyPartyStatBonuses() {
	g.applyPartyRegenBuffs()
	for _, m := range g.party.Members {
		if m == nil {
			continue
		}
		m.BuffBonuses = g.statBonuses
		m.BonusWeaponBaseDamage = g.cardWeaponBaseDamageBonus()
		m.BonusMaxHP = g.cardMaxHPBonus()  // Jungle Idol Card: flat party max HP
		m.BonusRegenPct = g.cardRegenPct() // Troll Card(s): % max HP regen per tick
		m.RecalculateMaxStatsKeepingCurrent(g.config)
	}
}

// fieldActivity holds one field action's refusal texts; the threat rule is
// shared, the wording belongs to the action.
type fieldActivity struct{ inCombat, enemiesNear string }

func campActivity() fieldActivity {
	return fieldActivity{uitext.Text("ui.camp_in_combat"), uitext.Text("ui.camp_enemies_near")}
}

func brewActivity() fieldActivity {
	return fieldActivity{uitext.Text("ui.brew_in_combat"), uitext.Text("ui.brew_enemies_near")}
}

// safeToPrepare is the one safe-field rule for camping and brewing, without
// spending food or restoring resources. Inventory pause never makes an unsafe
// field suitable for either.
func (g *MMGame) safeToPrepare(activity fieldActivity) (string, bool) {
	if g.world == nil || g.camera == nil || g.config == nil {
		return uitext.Text("ui.field_not_ready"), false
	}
	// No resting mid-combat: a combatant pressing the party itself - a pursuer
	// kited beyond the radius or a ranged monster shooting from outside it -
	// blocks the camp. An ally's distant fight alone does not.
	if g.partyUnderAttack() {
		return activity.inCombat, false
	}
	radius := float64(config.Balance().Camp.EnemyRadiusTiles) * g.config.GetTileSize()
	for _, m := range g.world.Monsters {
		if m == nil || !m.IsAlive() {
			continue
		}
		// Bound covers every summon plus Bind Undead - real allies. NOT
		// IsPartyControlled: that adds Charm, a countdown that breaks on any hit,
		// so resting through it banks a full heal before the monster turns.
		if m.Bound || m.IsAmbient() {
			continue
		}
		// Measure to the monster's box EDGE, not its center - a large monster
		// whose body pokes into the radius counts as near.
		mw, mh := m.GetSize()
		if math.Hypot(m.X-g.camera.X, m.Y-g.camera.Y) <= radius+math.Max(mw, mh)/2 {
			return activity.enemiesNear, false
		}
	}
	return "", true
}

// monsterPressesParty: the monster pursues the party itself within its scope -
// the rule partyUnderAttack and partyEngaged add to the fight. Allies never
// press.
func (g *MMGame) monsterPressesParty(m *monster.Monster3D) bool {
	if m == nil || !m.IsAlive() || m.Bound || g.camera == nil {
		return false
	}
	px, py := g.partyPos()
	return m.PressesParty(px, py)
}
