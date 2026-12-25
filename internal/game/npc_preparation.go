package game

import (
	uitext "ugataima/assets/text"
	"ugataima/internal/spells"
)

// lessonLearners lists the party members a teacher's spell is open to; known
// reports a hero who has the school and the spell already.
func (g *MMGame) lessonLearners(spell string) (learners []int, known bool) {
	for i, hero := range g.party.Members {
		if !canCharacterLearnNPCSpell(hero, spell) {
			continue
		}
		if hero.KnowsSpell(spells.SpellID(spell)) {
			known = true
		} else {
			learners = append(learners, i)
		}
	}
	return learners, known
}

// teachLesson sells the open lesson to one hero. Teach first, charge after:
// a lesson that does not take costs nothing.
func (g *MMGame) teachLesson(idx int) {
	lesson, hero := g.pendingLesson, g.party.Members[idx]
	if !g.canAfford(lesson.Cost) || !hero.LearnSpell(spells.SpellID(lesson.Spell)) {
		return
	}
	g.spendGold(lesson.Cost)
	g.AddCombatMessage(uitext.Text("dialog.learned", hero.Name, spellName(spells.SpellID(lesson.Spell))))
	g.cancelLesson()
}

// cancelLesson returns to the conversation the hero picker was opened from.
func (g *MMGame) cancelLesson() { g.pendingLesson = nil }
