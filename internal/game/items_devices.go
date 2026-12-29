package game

import (
	uitext "ugataima/assets/text"
	"ugataima/internal/character"
	"ugataima/internal/config"
	"ugataima/internal/items"
	"ugataima/internal/spells"
	"ugataima/internal/status"
)

func (g *MMGame) useDeviceFromInventory(index, charIndex int, owner ...*character.MMCharacter) bool {
	if g.party == nil {
		return false
	}
	bag := g.party.Bag(owner...).Items()
	if index < 0 || index >= len(bag) {
		return false
	}
	return g.useDevice(&bag[index], charIndex)
}

func deviceJump(it items.Item) (spells.SpellDefinition, bool) {
	if it.Type != items.ItemDevice || it.UseAction != "jump" || it.Attributes["use_cooldown_seconds"] <= 0 {
		return spells.SpellDefinition{}, false
	}
	def, err := spells.GetSpellDefinitionByID(spells.SpellID(it.SpellEffect))
	return def, err == nil && def.JumpTiles > 0
}

// Preparation ignores short recovery, as the spell gate does. Any capable
// active hero can use an active party bag, even when its owner cannot act.
func (g *MMGame) canPrepareJumpDevice(spellID string) bool {
	required, err := spells.GetSpellDefinitionByID(spells.SpellID(spellID))
	if err != nil || required.JumpTiles <= 0 || g.party == nil || g.partyRooted() {
		return false
	}
	ready := false
	for _, hero := range g.party.Members {
		if hero != nil && hero.CanUseCombatAction() {
			ready = true
			break
		}
	}
	if !ready {
		return false
	}
	for _, it := range g.party.CarriedItems() {
		if def, ok := deviceJump(it); ok && def.JumpTiles+float64(it.Attributes["use_jump_extra_tiles"]) >= required.JumpTiles {
			return true
		}
	}
	return false
}

func (g *MMGame) useDevice(item *items.Item, charIndex int) bool {
	if item == nil || item.Type != items.ItemDevice || g.party == nil || g.combat == nil {
		return false
	}
	if item.UseAction == "throw_flask" {
		if key, d := flaskDefinition(*item); d != nil {
			return g.equipFlask(charIndex, key)
		}
		return false
	}
	if !g.canSpendCombatAction(charIndex) {
		g.AddCombatMessage(uitext.Text("item.device_cannot_act"))
		return false
	}
	if deviceClock(item).Active() {
		g.AddCombatMessage(uitext.Text("item.device_recharging", item.Name))
		return false
	}
	if item.UseAction == "summon" && item.Attributes["summon_distance_tiles"] > 0 && item.Attributes["use_cooldown_seconds"] > 0 {
		// The study that rides her action sees the field before the summon.
		summon := g.prepareRandomSummon(float64(item.Attributes["summon_distance_tiles"]))
		if summon == nil {
			g.AddCombatMessage(uitext.Text("item.device_summon_failed"))
			return false
		}
		g.beforeHeroAction(charIndex, 0)
		g.placeSummon(summon)
		g.armDeviceRecharge(item)
		g.AddCombatMessage(uitext.Text("item.device_summon_success"))
		g.commitHeroAction(charIndex, g.combat.CalculateActionCooldownFrames(g.party.Members[charIndex]))
		return true
	}
	jump, ok := deviceJump(*item)
	if !ok {
		g.AddCombatMessage(uitext.Text("item.device_unavailable", item.Name))
		return false
	}
	hero := g.party.Members[charIndex]
	cooldown := g.combat.SpellCooldownFrames(hero, jump.ID)
	return g.combat.tryPartyJump(item.Name, jump.JumpTiles+float64(item.Attributes["use_jump_extra_tiles"]), func() {
		g.beforeHeroAction(charIndex, 0)
		g.armDeviceRecharge(item)
		// Jump itself ends the entire TB movement turn. Do not spend a preliminary
		// attack slot: that would incorrectly grant the monsters an extra action.
		hero.ArmRecovery(cooldown)
		g.rollGhostForm(hero)
		g.combat.playSpellBuffFx(jump.ID)
	}) == castCommitted
}

// deviceClock is a device's recharge on the one RT/TB clock.
func deviceClock(item *items.Item) *status.DualClock {
	return (*status.DualClock)(&item.DeviceCooldown)
}

// armDeviceRecharge starts a used device's recharge (use_cooldown_seconds,
// never Speed-scaled).
func (g *MMGame) armDeviceRecharge(item *items.Item) {
	recharge := deviceClock(item)
	*recharge = status.DualClock{}
	recharge.Arm(item.Attributes["use_cooldown_seconds"], g.config.GetTPS())
	g.combat.deviceClock.remaining = max(g.combat.deviceClock.remaining, recharge.Frames)
}

// An idle world needs no inventory walk. A use arms the bounded sweep; carried
// inventory changes, timeline replacement or newly restored containers wake it.
// References to slice elements are never cached across inventory transfers.
type deviceCooldownSweep struct {
	party      *character.Party
	revision   uint64
	rosters    [3]int
	containers int
	remaining  int
}

// tickDeviceCooldowns spends one tick of every carried device's recharge: a
// frame in real time, a turn at a turn-based party turn.
func (g *MMGame) tickDeviceCooldowns(turn bool) {
	if g.party == nil || g.combat == nil {
		return
	}
	clock := &g.combat.deviceClock
	rosters := [3]int{len(g.party.Members), len(g.party.Reserve), len(g.party.Captive)}
	if clock.remaining == 0 && clock.party == g.party && clock.revision == g.party.ContentRevision() && clock.rosters == rosters && clock.containers == len(g.groundContainers) {
		return
	}
	clock.party, clock.revision, clock.rosters, clock.containers = g.party, g.party.ContentRevision(), rosters, len(g.groundContainers)
	clock.remaining = 0
	g.eachLiveItem(func(it *items.Item) bool {
		if recharge := deviceClock(it); recharge.Active() {
			recharge.Tick(turn)
			clock.remaining = max(clock.remaining, recharge.Frames)
		}
		return false
	})
}

// eachLiveItem visits every item the live game holds outside the stash - the
// party's own, worn and carried (party.OwnedItems), then ground containers -
// until visit reports true. Changes through the pointer stick.
func (g *MMGame) eachLiveItem(visit func(*items.Item) bool) bool {
	if g.party == nil {
		return false
	}
	for it := range g.party.OwnedItems() {
		if visit(it) {
			return true
		}
	}
	for i := range g.groundContainers {
		for j := range g.groundContainers[i].Items {
			if visit(&g.groundContainers[i].Items[j]) {
				return true
			}
		}
	}
	return false
}

func deviceCooldownProgress(item items.Item) float64 {
	total := item.Attributes["use_cooldown_seconds"] * config.GetTargetTPS()
	if item.Type != items.ItemDevice || total <= 0 || item.DeviceCooldown.Frames <= 0 {
		return 1
	}
	return max(0, min(1, 1-float64(item.DeviceCooldown.Frames)/float64(total)))
}

func deviceCooldownTurns(item items.Item) int { return item.DeviceCooldown.Turns }
