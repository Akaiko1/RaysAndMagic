package game

import (
	"cmp"
	"fmt"
	"math/rand"

	uitext "ugataima/assets/text"
	"ugataima/internal/character"
	"ugataima/internal/config"
	damagecalc "ugataima/internal/damage"
	monsterPkg "ugataima/internal/monster"
)

// tryBossSpellbook casts one spell of the boss's book in place of the attack it
// has committed to (abilities.spellbook), on the party in reach of that attack,
// whoever the attack was meant for. The cast spends the whole action: a turn's
// swings, or in real time the time of the shots a turn holds, so both modes
// cast the same share.
func (cs *CombatSystem) tryBossSpellbook(m *monsterPkg.Monster3D, turnBased bool) bool {
	book := m.Abilities.Spellbook
	if len(book.Spells) == 0 || !cs.bossMayAct(m) || !cs.partyInStrikeReach(m, turnBased) {
		return false
	}
	chance, attacks := book.Chance, m.TurnBasedAttackRate()
	if !turnBased {
		chance = book.SpellbookRoll(attacks)
	}
	if rand.Float64() >= chance || !cs.castBookSpell(m, book.Spells[rand.Intn(len(book.Spells))]) {
		return false
	}
	if turnBased {
		m.TakeTurnBasedSwings()
	}
	cs.armMonsterRTAttacks(m, attacks)
	return true
}

// castBookSpell lands one page of the boss's book on the whole party as one
// action and one party damage event (one ward decision). Each hit rolls its
// own dodge.
func (cs *CombatSystem) castBookSpell(m *monsterPkg.Monster3D, page monsterPkg.BookSpell) bool {
	cast, err := m.Abilities.Spellbook.Cast(page)
	targets := bookTargets(cast, cs.livingPartyMembers())
	if err != nil || len(targets) == 0 {
		return false
	}
	def := cast.Def
	announce := func() logPart {
		cs.game.playMonsterSpellSound(def, m)
		return logSchoolWord(def.DamageType(), def.Name)
	}
	cs.monsterPartyAction(m, announce, func() {
		defer cs.partyDamageEvent()()
		cs.game.playBookSpellFx(m, page)
		hit := monsterCharacterHit{
			SpellID:            string(def.ID),
			Parts:              m.OutgoingDamage(damagecalc.Parts{Normal: cast.Damage}),
			DamageType:         def.DamageType(),
			GrazesDodge:        m.GrazesDodge,
			DisintegrateChance: cast.EradicateChance,
			Spell:              true,
			Projectile:         def.IsProjectile(),
			NoRiders:           true,
			StunRounds:         config.CombatRounds(cast.StunSeconds),
		}
		source := uitext.Text("combat.party_attack.source", m.Name, def.Name)
		before := cs.monsterAction.partyHPTaken
		for _, hero := range targets {
			cs.monsterHitCharacter(m, hero, source, hit)
		}
		if taken := cs.monsterAction.partyHPTaken - before; cast.DrainPercent > 0 && taken > 0 && m.IsAlive() {
			cs.spawnPartyDrainFlight(page.Spell, m)
			cs.mendMonster(m, m, taken*cast.DrainPercent/100)
		}
	})
	return true
}

// bookTargets lists whom the hits of a cast strike, one entry a hit: every
// living hero once, or its fragments dealt round the party from a random hero,
// none past its share.
func bookTargets(cast monsterPkg.BookCast, party []*character.MMCharacter) []*character.MMCharacter {
	if cast.Fragments == 0 {
		return party
	}
	rand.Shuffle(len(party), func(i, j int) { party[i], party[j] = party[j], party[i] })
	var out []*character.MMCharacter
	for i := range min(cast.Fragments, cast.FragmentsEach*len(party)) {
		out = append(out, party[i%len(party)])
	}
	return out
}

// playBookSpellFx shows a boss's cast: the page's overlay, else the spell's
// own, its ground wave leaving the boss and reaching as far as its attack does.
func (g *MMGame) playBookSpellFx(m *monsterPkg.Monster3D, page monsterPkg.BookSpell) {
	a := bookPageOverlay(page)
	if a.overlay == "" {
		return
	}
	a.x, a.y, a.radius = m.X, m.Y, m.GetAttackRangePixels()/g.config.GetTileSize()
	g.playCastOverlay(a)
}

// bookPageOverlay is what a page of a boss's book shows, wherever it is cast.
func bookPageOverlay(page monsterPkg.BookSpell) buffFxAnim {
	a := buffFxAnim{}
	if def, ok := config.GetSpellDefinition(page.Spell); ok {
		a = spellCastOverlay(def, 0, 0)
		if def.Graphics != nil {
			a.tint = fxRGB(def.Graphics.Color)
		}
	}
	a.overlay, a.hostile = cmp.Or(page.Overlay, a.overlay), true
	return a
}

// ValidateBookOverlays checks that what each book page shows is drawn, and
// drawn for a hostile cast: not on the recipients' cards, a weapon or a beacon.
func ValidateBookOverlays(catalog *monsterPkg.MonsterYAMLConfig) error {
	for key, def := range catalog.Monsters {
		for _, page := range def.Abilities.Spellbook.Spells {
			name := bookPageOverlay(page).overlay
			style, known := castOverlayStyles[name]
			if name != "" && (!known || style.weapon || style.card != castCardNone || style.material == castStyleBeacon) {
				return fmt.Errorf("monster %q: spellbook spell %q: overlay %q is unknown or cannot show a hostile cast", key, page.Spell, name)
			}
		}
	}
	return nil
}
