package game

import (
	"cmp"
	"math/rand"
	"slices"

	"ugataima/internal/config"
	monsterPkg "ugataima/internal/monster"
)

// starRain is what the bolt of a starfall spell opens instead of a blast: one
// star for every tile of the area, each striking whoever stands on its tile
// the moment it lands. Leaving a tile in time escapes its star, stepping under
// another one is another hit. The payload is fixed at the burst. Transient
// (not saved), like other shots in flight.
type starRain struct {
	age    int // frames since the burst
	stars  []fallingStar
	next   int             // the first star still in the air
	strike func(areaReach) // hits the tiles whose stars have just landed
}

type fallingStar struct {
	tx, ty int
	land   int     // the frame it lands on, never the first: it shows before
	seed   float64 // [0, 1): its place in the rain and its look
}

// starSpread is the share of the landing window a star's own chance decides;
// its distance from the burst decides the rest, so the rain spreads outward.
const starSpread = .8

// starAftermathSeconds is how long a landed star still glows on its tile.
const starAftermathSeconds = .83

// starfallOf is the rain a spell's bolt opens instead of striking, nil for
// every other spell.
func starfallOf(spellID string) *config.StarfallConfig {
	if def, ok := config.GetSpellDefinition(spellID); ok {
		return def.Starfall
	}
	return nil
}

// openStarRain starts the rain around (x, y) on every tile the burst reaches:
// water and pits too, nothing behind a wall.
func (cs *CombatSystem) openStarRain(spellID string, x, y, radiusTiles float64, strike func(areaReach)) {
	g, window := cs.game, starfallOf(spellID)
	if window == nil || g.world == nil {
		return
	}
	rain := &starRain{strike: strike}
	ts := g.config.GetTileSize()
	for _, t := range g.tilesWithin(x, y, radiusTiles, func(wx, wy float64) bool { return cs.attackLineClear(x, y, wx, wy) }) {
		tx, ty := TileIndex(t.wx, ts), TileIndex(t.wy, ts)
		if tx < 0 || ty < 0 || tx >= g.world.Width || ty >= g.world.Height {
			continue
		}
		seed := rand.Float64()
		turn := starSpread*seed + (1-starSpread)*t.distTiles/radiusTiles
		rain.stars = append(rain.stars, fallingStar{tx: tx, ty: ty, seed: seed, land: max(2, g.framesForSeconds(window.FirstLandSeconds+(window.LastLandSeconds-window.FirstLandSeconds)*turn))})
	}
	slices.SortFunc(rain.stars, func(a, b fallingStar) int {
		return cmp.Or(cmp.Compare(a.land, b.land), cmp.Compare(a.ty, b.ty), cmp.Compare(a.tx, b.tx))
	})
	if len(rain.stars) > 0 {
		g.starRains = append(g.starRains, rain)
	}
}

// tickStarRains lands the stars due this frame. Runs once per frame in both
// modes, like the mortars.
func (g *MMGame) tickStarRains() {
	for _, rain := range g.starRains {
		rain.age++
		var landed areaReach
		for rain.next < len(rain.stars) && rain.stars[rain.next].land <= rain.age {
			s := rain.stars[rain.next]
			landed.tiles = append(landed.tiles, [2]int{s.tx, s.ty})
			rain.next++
		}
		if len(landed.tiles) > 0 {
			rain.strike(landed)
		}
	}
	aftermath := g.framesForSeconds(starAftermathSeconds)
	g.starRains = slices.DeleteFunc(g.starRains, func(r *starRain) bool {
		return r.age >= r.stars[len(r.stars)-1].land+aftermath
	})
}

// openPartyStarRain opens the rain of a party shot.
func (cs *CombatSystem) openPartyStarRain(mp *MagicProjectile, x, y float64) {
	attack := cs.spellProjectileAttack(mp)
	blow := partyBlow{attack: attack, name: attack.WeaponName, school: attack.Packet.primarySchool()}
	cs.openStarRain(mp.SpellType, x, y, mp.AoeTiles, func(landed areaReach) {
		cs.forEachAreaVictim(landed, partyAreaHurts, func(m *monsterPkg.Monster3D) { cs.landPartyHit(m, blow) })
	})
}

// openHostileStarRain opens the rain of a monster's shot around (x, y). Its
// stars hurt the shot's crossfireFoes, and the party unless the shooter fights
// for it. foe is the monster the bolt struck, nil for the party: an action on a
// foe is cut and answered where it reaches the party, once for the whole rain
// (runMonsterAction).
func (cs *CombatSystem) openHostileStarRain(mp *MagicProjectile, x, y float64, foe *monsterPkg.Monster3D) {
	src, name, hit := mp.SourceMonster, mp.SourceName, spellBoltHit(mp)
	ally := mp.Owner == ProjectileOwnerPartyAlly
	hurts := cs.crossfireFoes(mp)
	action := &monsterActionObservation{actor: src, foe: foe}
	packet := singleMonsterDamagePacket(hit.Parts, hit.DamageType, 0)
	cs.openStarRain(mp.SpellType, x, y, mp.AoeTiles, func(landed areaReach) {
		if src != nil {
			cs.forEachAreaVictim(landed, hurts, func(m *monsterPkg.Monster3D) {
				cs.blastMonster(src, m, packet, nil, hit.SpellID, hit.Critical)
			}, src)
		}
		if ally || !cs.reachesParty(landed) {
			return
		}
		deliver := func() bool {
			cs.applyMonsterProjectileDamageAoE(src, name, hit)
			return true
		}
		if foe == nil || src == nil {
			deliver()
			return
		}
		cs.runMonsterAction(action, deliver)
	})
}
