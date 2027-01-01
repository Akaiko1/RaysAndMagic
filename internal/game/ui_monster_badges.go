package game

import (
	"image"
	"math"
	"strconv"

	uitext "ugataima/assets/text"
	"ugataima/internal/config"
	"ugataima/internal/mathutil"
	"ugataima/internal/monster"
	"ugataima/internal/status"
)

// Only the last painted badge under the pointer may offer a tooltip. The
// world picker never receives a new target, button or input barrier.
type headBadgeHover struct {
	mob   *monster.Monster3D
	key   worldBadgeKey
	count int
	depth float64 // of the monster it hangs over
	x, y  int
}

// headBadgeContains: a point of the shown 3D view on a badge's count, which
// stands upright, or on its disc, which the view bends: src is that point in
// the columns the disc is laid in.
func headBadgeContains(x, y, radius float64, tag image.Rectangle, srcX, srcY, atX, atY float64) bool {
	return math.Hypot(srcX-x, srcY-y) <= radius || image.Pt(int(atX), int(atY)).In(tag)
}

func (ui *UISystem) offerHeadBadgeTooltip() {
	g := ui.game
	if g.gameLoop == nil || g.gameLoop.renderer == nil {
		return
	}
	h := g.gameLoop.renderer.headHover
	if h.mob == nil || !h.mob.IsAlive() || !g.worldClickAllowed() || !g.monsterPointerFrameAllowed(h.x, h.y) {
		return
	}
	// A nearer body covers the row as it covers the monster under it.
	if hit, depth := g.pickMonsterAtScreen(h.x, h.y); hit != nil && hit.monster != h.mob && depth < h.depth {
		return
	}
	if x, y := pointerPosition(); x == h.x && y == h.y {
		ui.queueTooltip(g.headBadgeLines(h), x+12, y+8)
	}
}

func (g *MMGame) badgeDuration(c status.DualClock) string { return clockText(c, g.config.GetTPS()) }

// clockText is what a running clock has left, in seconds and turns.
func clockText(c status.DualClock, tps int) string {
	return config.DurationTextOf(strconv.Itoa(mathutil.CeilDiv(c.Frames, tps)), strconv.Itoa(c.Turns), c.Turns == 1)
}

// Read the same live mark, actor or pending attack as the painted cell.
func (g *MMGame) headBadgeLines(h headBadgeHover) []string {
	m, key := h.mob, h.key.kind
	var lines []string
	name := humanizeKey(key)
	add := func(text string) {
		if text != "" {
			lines = append(lines, text)
		}
	}
	clock := func(c status.DualClock) {
		if c.Active() {
			add(uitext.Text("buff.remaining", g.badgeDuration(c)))
		}
	}
	hero := func(id uint64) string {
		if c := g.party.SavedHero(id, ""); c != nil {
			return c.Name
		}
		return m.Name
	}
	c := &m.Challenge
	switch key {
	case config.StackBadgeReserve:
		name = uitext.Text("challenge.elite", humanizeKey(c.Signature))
		add(uitext.Text("challenge.reserve", c.Reserve))
	case config.StackBadgeBodyguard:
		name = humanizeKey("sacrifice")
		if guard := g.guardOf(m); guard != nil {
			add(uitext.Text("challenge.protection", guard.Name))
		}
		add(uitext.Text("head.guard"))
		clock(c.Cooldowns["cover"])
	case config.StackBadgeEmpowered:
		add(uitext.Text("challenge.empowered", c.Buff))
		clock(c.Cooldowns["empowered"])
	case config.StackBadgeLockOn:
		if t := g.Difficulty.Tier(); t != nil {
			add(uitext.Text("challenge.locked_on", t.LockOn))
		}
		clock(c.Cooldowns["tracking"])
	case config.CastBadge(g.pressure.Warning.Move):
		w := g.pressure.Warning
		name = humanizeKey(w.Move)
		if caster := g.monsterByID(w.Caster); caster != nil && caster != m {
			add(uitext.Text("head.cast", caster.Name, name))
		}
		if w.Move == "ground_break" {
			add(uitext.Text("head.break", config.Balance().Campaign.BreakPct))
		} else if t := g.Difficulty.Tier(); t != nil {
			add(challengeEffect(w.Move, t))
		}
		clock(w.Field.Warning)
	case config.StackBadgeStorm:
		mark := g.relicGear.Storm
		name = mark.Name
		add(uitext.Text("head.storm", mark.Damage, uitext.Capitalize(mark.School)))
		clock(mark.Delay)
	case config.StackBadgeSilence:
		add(uitext.Text("head.silence"))
		clock(m.Silence)
	case config.StackBadgeOverwatch:
		name = humanizeKey("designate_target")
		add(uitext.Text("head.overwatch", g.designationBonus(m)))
	case "summoner":
		if c := g.summonerOf(m); c != nil {
			add(uitext.Text("head.summon", c.Name))
		}
	case config.StackBadgeBind:
		add(uitext.Text("head.bind"))
		clock(m.BoundClock)
	case "catalysis":
		for _, c := range g.party.Members {
			if c == nil {
				continue
			}
			mark := m.Relics.Catalysis[c.ActorID]
			if mark.Clock.Active() {
				add(uitext.Text("head.catalysis", c.Name, mark.Percent))
				clock(mark.Clock)
			}
		}
	case config.StackBadgeTinder:
		add(uitext.Text("head.tinder", h.count, m.Relics.TinderPct()))
	case config.StackBadgeBellStun:
		name = humanizeKey("third_bell")
		add(uitext.Text("head.bell", h.count))
	case config.StackBadgeHourStrike:
		name = humanizeKey("strikes_the_hour")
		add(uitext.Text("head.hour", h.count))
	case config.StackBadgeTollEcho:
		add(uitext.Text("head.echo", h.count))
		for _, t := range g.pendingTolls {
			if t.Target == m {
				clock(t.Clock)
				break
			}
		}
	case config.StackBadgeOpening:
		add(uitext.Text("head.opening"))
	case config.StackBadgeExposeGuard:
		u := g.encounterGear.Foes[m.ID]
		add(uitext.Text("head.watcher", hero(u.GuardBy), uitext.Text("weapon.expose_guard", u.Guard.BonusPct, u.Guard.Limit)))
	case config.StackBadgeJam:
		add(uitext.Text("head.jam"))
	case config.StackBadgeStudy:
		name = humanizeKey("field_study")
		for _, c := range g.party.Members {
			if c != nil {
				if mark, ok := c.RareClass.Studies.Of(m.ID); ok {
					add(uitext.Text("head.study", c.Name, mark.Value))
					clock(mark.Clock)
				}
			}
		}
	case config.StackBadgePrediction:
		add(uitext.Text("head.predict", g.predictionOn(m)))
		for _, c := range g.party.Members {
			if c != nil {
				p := c.RareClass.Prediction
				if p.On(m.ID) {
					add(uitext.Text("head.watcher", c.Name, g.badgeDuration(p.Clock)))
				}
			}
		}
	case config.StackBadgeSecondToll, config.StackBadgeSecondTollCharged:
		mark := g.wraithGear.Toll
		amount := mark.Rule.Damage
		if mark.charged() {
			amount = mark.Rule.ChargedDamage
		}
		add(uitext.Text("head.watcher", hero(mark.Caster), uitext.Text("head.toll", amount, mark.Rule.School)))
		if mark.Charge.Active() {
			add(uitext.Text("head.charge", mark.Rule.ChargedDamage, g.badgeDuration(mark.Charge)))
		}
		clock(mark.Life)
	case "mark":
		name = humanizeKey(string(h.key.mark))
		add(uitext.Text("head.stack", h.count))
		if effect := g.badgeWeaponRule(h); effect != "" {
			add(effect)
		} else {
			switch h.key.mark {
			case config.AbilityPressure:
				add(uitext.Text("head.mark_pressure"))
			case config.AbilityAnchor:
				add(uitext.Text("head.mark_anchor"))
			case config.AbilityCrosswind:
				add(uitext.Text("head.mark_crosswind"))
			}
		}
		clock(m.ElementalMarks[string(h.key.mark)].DualClock)
	}
	if key == config.StackBadgeBellStun || key == config.StackBadgeHourStrike {
		add(g.badgeWeaponRule(h))
	}
	if len(lines) == 0 {
		return nil
	}
	return append([]string{uitext.Text("head.target", name, m.Name)}, lines...)
}

// A mark can outlive its weapon. Include exact trigger values only for a
// weapon the party can currently use to continue building it.
func (g *MMGame) badgeWeaponRule(h headBadgeHover) string {
	for _, c := range g.party.Members {
		for _, w := range equippedWeaponDefinitions(c) {
			if w == nil {
				continue
			}
			switch h.key.kind {
			case config.StackBadgeBellStun:
				if b := w.BellStun; b != nil {
					return uitext.Text("weapon.bell_stun", b.Hits, config.DurationText(b.Seconds))
				}
			case config.StackBadgeHourStrike:
				if w.HourStrikeMarks > 0 {
					return uitext.Text("weapon.hour_strike", w.HourStrikeMarks, config.NumberText(w.HourStrikeMultiplier))
				}
			case "mark":
				if a := w.ElementalAbility; a != nil && a.Kind == h.key.mark {
					return a.Lines()[0]
				}
			}
		}
	}
	return ""
}
