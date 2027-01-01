package game

import (
	"strings"
	uitext "ugataima/assets/text"
	"ugataima/internal/character"
	damagecalc "ugataima/internal/damage"
	"ugataima/internal/monster"
)

// damageLogTarget snapshots the target at the reporting point. Later procs,
// reflection and death cleanup must not change the HP printed for this hit.
type damageLogTarget struct {
	name      logPart
	hp, maxHP int
	guard     int  // an elite's opening guard, spent before its HP
	guarded   bool // the guard stands or took part of this hit
}

// monsterLogTarget captures a monster's name, side and HP after what it was dealt.
func monsterLogTarget(m *monster.Monster3D, dealt monster.DealtDamage) damageLogTarget {
	guard := m.Challenge.Reserve
	return damageLogTarget{logMonsterName(m), m.HitPoints, m.MaxHitPoints, guard, guard > 0 || dealt.Absorbed > 0}
}

// heroLogTarget captures a party member's name and post-hit HP: 0 after a
// killing blow, as the hero's card will show.
func (g *MMGame) heroLogTarget(c *character.MMCharacter) damageLogTarget {
	hp := c.HitPoints
	if hp <= g.Difficulty.HeroHPFloor() {
		hp = 0
	}
	return damageLogTarget{name: logHeroName(c), hp: hp, maxHP: c.MaxHitPoints}
}

type damageLogKind string

const (
	damageLogHit         damageLogKind = "hit"
	damageLogCrush       damageLogKind = "crush"
	damageLogSplash      damageLogKind = "splash"
	damageLogIndirect    damageLogKind = "indirect"
	damageLogScorch      damageLogKind = "scorch"
	damageLogDodge       damageLogKind = "dodge"
	damageLogHeroDodge   damageLogKind = "hero_dodge"
	damageLogReflection  damageLogKind = "reflection"
	damageLogSacrifice   damageLogKind = "sacrifice"
	damageLogBurnCost    damageLogKind = "burn_cost"
	damageLogStrike      damageLogKind = "strike"
	damageLogBoundStrike damageLogKind = "bound_strike"
	damageLogBolt        damageLogKind = "bolt"
	damageLogProjectile  damageLogKind = "projectile"
	damageLogBurst       damageLogKind = "burst"
)

// damageLog describes a resolved hit, not a damage request. Amount is the
// resolved packet total (including overkill), not raw damage or an HP delta.
// For sacrifice, Source names the protected hero and Target is the HP payer.
type damageLog struct {
	Source   logPart
	Target   damageLogTarget
	Amount   int
	School   string        // the number's tint and named school; "" is true damage
	Shares   []damageShare // the hit by element when known; they replace Amount/School
	Kind     damageLogKind
	Critical bool
}

// damageShare is one element's part of a logged hit; school "" is true damage,
// where a card's character.DamageShare reads "" as physical.
type damageShare struct {
	School string
	Amount int
}

// dealtShares is a packet dealt to a monster by element: each school's normal
// damage once, in packet order, as cards name them, then all its true damage
// as one share. Empty shares drop out.
func dealtShares(d monster.DealtDamage) []damageShare {
	normal := make([]character.DamageShare, 0, len(d.Shares))
	trueDamage := 0
	for _, share := range d.Shares {
		normal = append(normal, character.DamageShare{School: share.DamageType.String(), Amount: share.Parts.Normal})
		trueDamage += share.Parts.True
	}
	var out []damageShare
	for _, share := range character.MergeDamageShares(normal...) {
		out = append(out, damageShare{School: share.School, Amount: share.Amount})
	}
	if trueDamage > 0 {
		out = append(out, damageShare{Amount: trueDamage})
	}
	return out
}

// heroShares splits a hero's final HP loss between the hit's school and its
// true damage in the ratio the mitigated parts carried: later reductions
// (Celestial Armor, the reactive shell, Sacrifice) take from both alike.
func heroShares(final int, parts damagecalc.Parts, school string) []damageShare {
	if final <= 0 || parts.Total() <= 0 {
		return nil
	}
	trueShare := final * parts.True / parts.Total()
	var out []damageShare
	if final-trueShare > 0 {
		out = append(out, damageShare{School: school, Amount: final - trueShare})
	}
	if trueShare > 0 {
		out = append(out, damageShare{Amount: trueShare})
	}
	return out
}

// damagePhrase is a hit's damage as every damage line names it: each
// element's number in its tint, and the special ones - every school but
// physical, and true damage - named after it: "52", "12 light", "3 true",
// "40 + 16 fire + 3 true".
func (hit damageLog) damagePhrase() logPart {
	shares := hit.Shares
	if len(shares) == 0 {
		shares = []damageShare{{School: hit.School, Amount: hit.Amount}}
	}
	space := logColored(" ", logPlain)
	var phrase logJoined
	for i, share := range shares {
		if i > 0 {
			phrase = append(phrase, logColored(" + ", logPlain))
		}
		phrase = append(phrase, logDamage(share.Amount, share.School))
		// Not a school test: log shares also carry the "true" share, and
		// only the physical one goes unnamed.
		if share.School != monster.DamagePhysical.String() {
			phrase = append(phrase, space, logDamageSchool(share.School))
		}
	}
	return phrase
}

// logSlot marks where a catalog line takes a styled log part: render the
// line with it for each %s, then pass it through styledFormat.
const logSlot = uitext.Slot

// styledFormat turns a catalog line rendered with logSlot markers into a
// logCombat format: each marker takes one styled part, and literal percent
// signs are escaped.
func styledFormat(rendered string) string {
	return strings.ReplaceAll(strings.ReplaceAll(rendered, "%", "%%"), logSlot, "%s")
}

// reportDamage is the sole numeric damage-message formatter. Call immediately
// after applying the hit and before follow-up procs or death messages. It never
// deals damage, awards kills, or decides whether an event should be announced.
// Silent DoT ticks and execution messages deliberately do not use this path.
func (g *MMGame) reportDamage(tone logTone, hit damageLog) {
	kind := hit.Kind
	if kind == "" {
		kind = damageLogHit
	}
	phrase := hit.damagePhrase()
	args := []any{hit.Source, hit.Target.name, phrase}
	// Explicit keys let the catalog audit check every authored template and its
	// arity; styledFormat turns the logSlot markers into styled log parts.
	const slot = logSlot
	var format string
	switch kind {
	case damageLogHit:
		format = uitext.Text("combat.damage.hit", slot, slot, slot)
	case damageLogCrush:
		format = uitext.Text("combat.damage.crush", slot, slot, slot)
	case damageLogSplash:
		format = uitext.Text("combat.damage.splash", slot, slot, slot)
	case damageLogIndirect:
		format = uitext.Text("combat.damage.indirect", slot, slot, slot)
		args = []any{hit.Target.name, phrase, hit.Source}
	case damageLogScorch:
		format = uitext.Text("combat.damage.scorch", slot, slot, slot)
	case damageLogDodge:
		format = uitext.Text("combat.damage.dodge", slot, slot, slot)
		args = []any{hit.Target.name, hit.Source, phrase}
	case damageLogHeroDodge:
		format = uitext.Text("combat.damage.hero_dodge", slot, slot, slot)
		args = []any{hit.Target.name, hit.Source, phrase}
	case damageLogReflection:
		format = uitext.Text("combat.damage.reflection", slot, slot)
		args = []any{hit.Target.name, phrase}
	case damageLogSacrifice:
		format = uitext.Text("combat.damage.sacrifice", slot, slot, slot)
		args = []any{hit.Target.name, logHPPaid(hit.Amount), hit.Source}
	case damageLogBurnCost:
		format = uitext.Text("combat.damage.burn_cost", slot, slot)
		args = []any{hit.Target.name, logHPPaid(hit.Amount)}
	case damageLogStrike:
		format = uitext.Text("combat.damage.strike", slot, slot, slot)
	case damageLogBoundStrike:
		format = uitext.Text("combat.damage.bound_strike", slot, slot, slot)
	case damageLogBolt:
		format = uitext.Text("combat.damage.bolt", slot, slot, slot)
	case damageLogProjectile:
		format = uitext.Text("combat.damage.projectile", slot, slot, slot)
	case damageLogBurst:
		format = uitext.Text("combat.damage.burst", slot, slot, slot)
	default:
		panic("unknown damage log kind: " + string(kind))
	}
	format = styledFormat(format)
	args = append([]any{logCrit(hit.Critical)}, args...)
	args = append(args, logHPReadout{hit.Target.hp, hit.Target.maxHP, hit.Target.guard, hit.Target.guarded})
	g.logCombat(tone, "%s"+format+" %s", args...)
}

// reportActorDamage applies the same visibility and party-side policy as other
// actor messages, then delegates all damage wording and HP to reportDamage.
func (g *MMGame) reportActorDamage(attacker, target *monster.Monster3D, hit damageLog) {
	if quietActorCombat(attacker, target) {
		return
	}
	g.reportDamage(actorCombatTone(attacker, target), hit)
}
