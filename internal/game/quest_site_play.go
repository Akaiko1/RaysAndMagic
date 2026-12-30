package game

import (
	"math"
	"slices"

	uitext "ugataima/assets/text"
	"ugataima/internal/character"
	"ugataima/internal/collision"
	"ugataima/internal/config"
	"ugataima/internal/items"
	"ugataima/internal/monster"
	"ugataima/internal/threading/entities"
)

func siteChoice(title string, d *character.QuestSite) illustratedChoice {
	return illustratedChoice{title: title, illustration: d.Illustration, quote: d.Quote, body: siteWords(d, d.Request), yes: siteWords(d, d.Accept), no: uitext.Text("ui.leave_it")}
}

// Use the same distance before and after the illustrated decision.
func (g *MMGame) siteInReach(n *character.NPC) bool {
	reach := g.config.InteractionDistance()
	if n.Site.Kind == character.SitePond {
		reach = max(reach, n.Site.Reach*g.config.GetTileSize())
	}
	return Distance(n.X, n.Y, g.camera.X, g.camera.Y) <= reach
}

// useSite is the party's hand on a site: Space, a click, or a pond's greeting.
func (g *MMGame) useSite(n *character.NPC) {
	s := g.siteAt(n)
	if s == nil || !g.npcTakesInteraction(n) || !g.siteInReach(n) {
		return
	}
	d := n.Site
	q := g.questManager.GetQuest(d.Quest)
	switch d.Kind {
	case character.SiteVine:
		item, err := items.TryCreateItemFromYAML(d.Item)
		if err != nil {
			return
		}
		g.party.AddItem(item)
		g.AddCombatMessage(uitext.Text("combat.gathered", item.CountedName()))
		n.Visited, n.SiteReadyDay = true, g.currentCalendarDay()+d.RespawnDays
		g.focusedNPC = nil
	case character.SitePond, character.SitePerch:
		if q == nil {
			g.approached = n
			g.AddCombatMessage(d.Refusal)
			return
		}
		if g.interactionBlockedByCombat() {
			return // no bargains under attack
		}
		g.approached = n
		g.beginConversation(n)
		g.pendingQuestOffer = &questOffer{site: n, choice: siteChoice(n.Name, g.siteVoice(d))}
	case character.SiteDisguise:
		if q == nil {
			g.AddCombatMessage(d.Refusal)
			return
		}
		g.awakenDisguises(s)
	case character.SiteWeb:
		if q == nil {
			g.AddCombatMessage(d.Refusal)
			return
		}
		g.burnBarrier(s)
	}
}

// Recheck both the place and its price after the modal closes. Walking away,
// cancelling or finding the landing tiles occupied costs nothing.
func (g *MMGame) answerSite(n *character.NPC, accept bool) {
	if !g.dialogActive || n != g.dialogNPC {
		return
	}
	g.closeConversation()
	if !accept || !g.npcTakesInteraction(n) || !g.siteInReach(n) {
		return
	}
	if s := g.siteAt(n); s != nil {
		g.springSite(s)
	}
}

func (g *MMGame) approachSites() bool {
	for n, burn := range g.silkBurns {
		if burn.progress(g.frameCount) >= 1 {
			delete(g.silkBurns, n)
		}
	}
	for m := range g.siteJumps {
		if _, t := g.siteJumpAt(m); t >= 1 || !m.IsAlive() {
			delete(g.siteJumps, m)
		}
	}
	if len(g.sites[g.world]) == 0 || g.questManager == nil || g.dialogActive || g.menuOpen {
		return false
	}
	for _, s := range g.sites[g.world] {
		n := s.n
		if n.Site.Kind != character.SitePond || n.Visited || Distance(n.X, n.Y, g.camera.X, g.camera.Y) > n.Site.Reach*g.config.GetTileSize() {
			continue
		}
		if !g.combat.attackLineClear(g.camera.X, g.camera.Y, n.X, n.Y) {
			continue
		}
		// Once their hunt is over the beasts wait to be hailed.
		if g.approached != n && !g.questManager.ObjectiveMet(n.Site.Quest) {
			g.useSite(n)
		}
		return g.dialogActive
	}
	g.approached = nil
	return false
}

// siteVoice is a site with the words it has now: some change once its hunt is
// done.
func (g *MMGame) siteVoice(d *character.QuestSite) *character.QuestSite {
	if g.questManager.ObjectiveMet(d.Quest) {
		return d.AfterHunt()
	}
	return d
}

type siteLanding struct{ x, y float64 }

// siteLandingReach is how many tiles away a released beast may land.
const siteLandingReach = 3

// Choose distinct legal landing cells for the whole group before any one
// monster is registered. Pond beasts prefer the arc in front of the party.
func (g *MMGame) siteLandings(s *questSite) []siteLanding {
	ts := g.config.GetTileSize()
	pond := s.n.Site.Kind == character.SitePond
	ox, oy := s.n.X, s.n.Y
	if pond {
		ox, oy = g.camera.X, g.camera.Y
	}
	cx, cy := TileIndex(ox, ts), TileIndex(oy, ts)
	var land []siteLanding
	for _, m := range s.members {
		entity := g.world.NewMonsterCollisionEntity(m, desiredMonsterCollisionType(m))
		score := math.Inf(1)
		var target siteLanding
		for y := cy - siteLandingReach; y <= cy+siteLandingReach; y++ {
			for x := cx - siteLandingReach; x <= cx+siteLandingReach; x++ {
				wx, wy := TileCenterFromTile(x, y, ts)
				d := DistanceSquared(wx, wy, ox, oy)
				if pond {
					b := g.cameraBasis()
					ahead := (wx-ox)*b.dirX + (wy-oy)*b.dirY
					if ahead <= .1*ts {
						d += 100 * ts * ts // after every cell ahead
					} else {
						d -= ahead * ts
					}
				}
				if d >= score || slices.Contains(land, siteLanding{wx, wy}) || g.combat.summonSpawnOccupied(wx, wy) || g.telegraphCovers([2]int{x, y}) {
					continue
				}
				if !g.collisionSystem.CanPlaceEntity(entity, wx, wy, m.WalkableTileOverrides, m.Flying) || g.collisionSystem.IsMonsterAttackPostReserved(m.ID, wx, wy) {
					continue
				}
				if pond && !g.combat.attackLineClear(wx, wy, g.camera.X, g.camera.Y) {
					continue
				}
				if slices.ContainsFunc(g.persistentDamageZones, func(z PersistentDamageZone) bool { return z.coversMonster(wx, wy, ts) }) {
					continue
				}
				score, target = d, siteLanding{wx, wy}
			}
		}
		if math.IsInf(score, 1) {
			return nil
		}
		land = append(land, target)
	}
	return land
}

func (g *MMGame) springSite(s *questSite) bool {
	n := s.n
	if n.Visited || len(s.members) == 0 {
		return false
	}
	d := g.siteVoice(n.Site)
	if g.questManager.GetQuest(d.Quest) == nil {
		return false
	}
	pay := d.Kind == character.SitePond
	if pay && g.party.CountItemsByName(config.ItemName(d.Item)) < d.Price {
		g.AddCombatMessage(siteWords(d, d.Missing))
		return false
	}
	land := g.siteLandings(s)
	if len(land) == 0 {
		g.AddCombatMessage(d.Blocked)
		return false
	}
	if pay && !g.party.RemoveItemsByName(config.ItemName(d.Item), d.Price) {
		return false
	}
	n.Visited = true
	g.focusedNPC = nil
	if d.Kind == character.SitePerch || pay {
		g.AddCombatMessage(d.Response)
	}
	for i, m := range s.members {
		m.X, m.Y = land[i].x, land[i].y
		if d.Kind == character.SitePond || d.Kind == character.SitePerch {
			g.beginSiteJump(m, n, i)
		}
		m.JoinPlayerFight()
		g.registerSpawnedMonster(m)
	}
	return true
}

// syncBarriers brings the webs in line with their hunts: the tool in the
// party's hands while one is on, and the way open once it is done, burned
// through or not (an old save may have killed the quarry first). A tool that
// a benched hero took along is still the party's.
func (g *MMGame) syncBarriers() {
	for _, group := range g.sites {
		for _, s := range group {
			d := s.n.Site
			q := g.questManager.GetQuest(d.Quest)
			if d.Kind != character.SiteWeb || q == nil {
				continue
			}
			if q.Completed || s.n.Visited {
				g.clearBarrier(group, s)
				continue
			}
			held := false
			for it := range g.party.OwnedItems() {
				held = held || it.Key == d.Item
			}
			if held {
				continue
			}
			if item, err := items.TryCreateItemFromYAML(d.Item); err == nil {
				g.party.AddItem(item)
				g.AddCombatMessage(uitext.Text("combat.gathered", item.CountedName()))
			}
		}
	}
}

// useBarrierTool uses a barrier's tool on the barrier beside the party.
func (g *MMGame) useBarrierTool(item *items.Item) bool {
	for _, s := range g.sites[g.world] {
		n := s.n
		if n.Site.Kind == character.SiteWeb && !n.Visited && n.Site.Item == item.Key && g.siteInReach(n) {
			g.useSite(n)
			return true
		}
	}
	g.AddCombatMessage(uitext.Text("combat.no_use_here", item.Name))
	return false
}

func (g *MMGame) burnBarrier(s *questSite) {
	d := s.n.Site
	if g.party.CountItemsByName(config.ItemName(d.Item)) == 0 {
		g.AddCombatMessage(d.Missing)
		return
	}
	g.igniteSilk(s.n)
	g.clearBarrier(g.sites[g.world], s)
	g.AddCombatMessage(d.Response)
	g.focusedNPC = nil
	g.refreshNPCBlocks()
}

// clearBarrier takes down every web of the hunt, and with them their tool.
func (g *MMGame) clearBarrier(group []*questSite, web *questSite) {
	for _, s := range group {
		if s.n.Site.Quest == web.n.Site.Quest {
			s.n.Visited = true
		}
	}
	g.party.RetainOwnedItems(func(it *items.Item) bool { return it.Key != web.n.Site.Item })
}

// A jump changes the presentation only. The real actor has already landed
// on an open cell and uses normal combat in both modes.
type siteJump struct {
	frame       int64
	x, y, perch float64
}

func (g *MMGame) beginSiteJump(m *monster.Monster3D, n *character.NPC, i int) {
	if g.siteJumps == nil {
		g.siteJumps = make(map[*monster.Monster3D]siteJump)
	}
	side := float64(i) - .5*float64(n.SiteSeats-1)
	ts := g.config.GetTileSize()
	b := g.cameraBasis()
	j := siteJump{frame: g.frameCount, x: n.X - b.dirY*side*.31*ts, y: n.Y + b.dirX*side*.31*ts}
	if n.Site.Kind == character.SitePerch {
		h, _ := config.ResolveSizeClassTiles(g.config.Graphics.SizeClasses, n.SizeClass)
		j.perch = h * .63
	}
	g.siteJumps[m] = j
}

func (g *MMGame) siteJumpAt(m *monster.Monster3D) (siteJump, float64) {
	j, ok := g.siteJumps[m]
	if !ok {
		return siteJump{}, 1
	}
	t := float64(g.frameCount-j.frame) / (.42 * float64(g.config.GetTPS()))
	return j, min(1., max(0., t))
}

// disguiseWakes reports a disguise a blow would wake.
func (g *MMGame) disguiseWakes(s *questSite) bool {
	return s.n.Site.Kind == character.SiteDisguise && len(s.members) > 0 && g.npcTakesInteraction(s.n) && g.questManager.GetQuest(s.n.Site.Quest) != nil
}

// disguiseTargets are the disguises a swing reaches. They stand in the same
// arc as living targets, so one swing chooses one flank only, and the waking
// blow cannot wound the occupant.
func (cs *CombatSystem) disguiseTargets(weapon *config.WeaponDefinitionConfig) (cands []meleeArcCandidate) {
	g := cs.game
	for _, s := range g.sites[g.world] {
		if !g.disguiseWakes(s) {
			continue
		}
		a, ok := meleeReachAngle(g.camera.X, g.camera.Y, cs.partyAttackAngle(), meleeRangeTiles(weapon), g.config.GetTileSize(), s.n.X, s.n.Y)
		if ok && cs.attackLineClear(g.camera.X, g.camera.Y, s.n.X, s.n.Y) {
			cands = append(cands, meleeArcCandidate{ang: a, hit: func() { g.awakenDisguises(s) }})
		}
	}
	return cands
}

// strikeDisguises stops each of the party's shots that touches a disguise, as
// a wall would, and wakes it. The blast goes off first: like a blade, the
// waking shot cannot wound the occupant.
func (cs *CombatSystem) strikeDisguises(shots []entities.ProjectileUpdateInterface) {
	g := cs.game
	for _, s := range g.sites[g.world] {
		if !g.disguiseWakes(s) {
			continue
		}
		w, h := s.members[0].GetSize()
		body := &collision.Entity{BoundingBox: collision.NewBoundingBox(s.n.X, s.n.Y, w, h)}
		for _, shot := range shots {
			id, launch, ok := partyShot(shot)
			x, y := shot.GetPosition()
			if !ok || !shot.IsActive() || !cs.partyShotStrikes(id, launch, x, y, body) {
				continue
			}
			shot.OnCollision(x, y)
			shot.ApplyCollisionEffects()
			g.awakenDisguises(s)
			break
		}
	}
}

// partyShot is a shot of the party's own that strikes what it meets: no
// display bolt, and no blade on its way back to the hand.
func partyShot(shot entities.ProjectileUpdateInterface) (id string, launch projectileLaunch, ok bool) {
	switch w := shot.(type) {
	case *MagicProjectileWrapper:
		return w.projectileID, w.MagicProjectile.Launch, w.MagicProjectile.Owner == ProjectileOwnerPlayer && !w.MagicProjectile.NoCollide
	case *ArrowWrapper:
		return w.projectileID, w.Arrow.Launch, w.Arrow.Owner == ProjectileOwnerPlayer && !w.Arrow.Signature.ReturnLeg
	case *FlaskProjectileWrapper:
		return w.Flask.ID, w.Flask.Launch, true
	}
	return "", launch, false
}

func (g *MMGame) awakenDisguises(s *questSite) {
	if !g.springSite(s) {
		return
	}
	n := s.n
	g.AddCombatMessage(g.siteVoice(n.Site).Response)
	radius := s.members[0].AlertRadiusPixels()
	for _, other := range g.sites[g.world] {
		if o := other.n; o.Site.Quest == n.Site.Quest && g.disguiseWakes(other) && Distance(n.X, n.Y, o.X, o.Y) <= radius {
			g.springSite(other)
		}
	}
}
