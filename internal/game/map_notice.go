package game

import (
	"fmt"
	"slices"

	"github.com/hajimehoshi/ebiten/v2"
	uitext "ugataima/assets/text"
	"ugataima/internal/character"
	"ugataima/internal/config"
	"ugataima/internal/graphics"
	"ugataima/internal/world"
)

// Map and ID are stable across world projection, content edits and visit resets.
// Keep pending notices in the save too: travel autosaves before the first Draw.
type mapNoticeRef struct {
	Map string `json:"map"`
	ID  string `json:"id"`
}

func (s *AdventureState) noticeTriggered(ref mapNoticeRef) bool {
	return slices.Contains(s.ShownNotices, ref) || slices.Contains(s.PendingNotices, ref)
}

func (s *AdventureState) queueNotice(key string, a *config.AdventureConfig, index int, relevant func(string, *config.MapNotice) bool) bool {
	if index < 0 || index >= len(a.Notices) {
		return false
	}
	n := &a.Notices[index]
	ref := mapNoticeRef{Map: key, ID: n.ID}
	if s.noticeTriggered(ref) || (relevant != nil && !relevant(key, n)) {
		return false
	}
	s.PendingNotices = append(s.PendingNotices, ref)
	return true
}

// The object is addressed by its source placement, even when the party has
// left the region before a pending notice gets the screen.
func (g *MMGame) noticeRelevant(key string, n *config.MapNotice) bool {
	if n.WhileUnused == nil {
		return true
	}
	wm := world.GlobalWorldManager
	w := wm.WorldByKey(key)
	if w == nil {
		return false
	}
	x, y := wm.ProjectTile(key, n.WhileUnused[0], n.WhileUnused[1])
	ts := g.config.GetTileSize()
	for _, npc := range w.NPCs {
		if npc != nil && npc.QuestPropOwner == "" && npc.HarvestOwner == "" && character.IsWalkUpPropType(npc.Type) &&
			TileIndex(npc.X, ts) == x && TileIndex(npc.Y, ts) == y {
			return !g.npcPropSpent(npc)
		}
	}
	return false
}

const mapNoticeSaveVersion = 1

// Saves made before notices have no record of individual approaches. Retire
// only entry notices for maps with evidence of a visit. In particular an
// arrival autosave with an undelivered notice must still show it.
func (g *MMGame) restoreLegacyEntryNotices(wm *world.WorldManager, save *GameSave) {
	if save.MapNoticeVersion >= mapNoticeSaveVersion {
		return
	}
	// A portal departure may leave no return pose. Merely having NPCs in
	// the save proves nothing: the snapshot includes every loaded map.
	interacted := make(map[string]bool)
	for _, npc := range save.NPCStates {
		if npc.Visited || npc.DoorAttempts > 0 || npc.DoorLockBroken || npc.DoorOpenedBy != "" {
			interacted[npc.MapKey] = true
		}
	}
	for _, key := range sortedMapKeys(wm.MapConfigs) {
		_, returned := save.MapReturnPoses[key]
		if key != save.MapKey && !returned && !interacted[key] && save.Adventure.Visits[key] == nil && !g.visitedTavernMaps[key] {
			continue
		}
		m := wm.MapConfigs[key]
		if m == nil || m.Adventure == nil {
			continue
		}
		a := m.Adventure
		if i := a.EntryNoticeIndex(); i >= 0 {
			ref := mapNoticeRef{Map: key, ID: a.Notices[i].ID}
			if !g.adventure.noticeTriggered(ref) {
				g.adventure.ShownNotices = append(g.adventure.ShownNotices, ref)
			}
		}
	}
}

func (g *MMGame) queueEntryNotice(key string) {
	if a := g.adventureConfig(key); a != nil {
		g.adventure.queueNotice(key, a, a.EntryNoticeIndex(), g.noticeRelevant)
	}
}

func (g *MMGame) onRegionEntered(key string) {
	g.fireStoryTrigger(storyOnRegionEntered, key, false)
	g.queueEntryNotice(key)
}

func (g *MMGame) queueTileNotice() {
	if g.world == nil {
		return
	}
	x, y := g.GetPlayerTilePosition()
	key := g.regionKeyAtWorldTile(g.world, x, y)
	if a := g.adventureConfig(key); a != nil {
		g.adventure.queueNotice(key, a, a.NoticeIndexAt([2]int{x, y}), g.noticeRelevant)
	}
}

func (g *MMGame) tickMapNotices() {
	s := &g.adventure
	if len(s.PendingNotices) == 0 || !g.viewUncovered() {
		return
	}
	for len(s.PendingNotices) > 0 {
		ref := s.PendingNotices[0]
		s.PendingNotices = s.PendingNotices[1:]
		n := g.adventureConfig(ref.Map).Notice(ref.ID)
		if n == nil || slices.Contains(s.ShownNotices, ref) || !g.noticeRelevant(ref.Map, n) {
			continue
		}
		g.activeNotice = n
		s.ShownNotices = append(s.ShownNotices, ref)
		return
	}
}

func (g *MMGame) dismissNotice(bool) { g.activeNotice = nil }

func noticeChoice(n *config.MapNotice) illustratedChoice {
	return illustratedChoice{title: n.Title, illustration: n.Illustration, quote: n.Quote, body: n.Body, yes: uitext.Text("ui.menu_continue")}
}

func ValidateNoticePresentation(n *config.MapNotice, fonts []config.UIFont, hasSprite func(string) bool) error {
	return noticeChoice(n).validatePresentation(fmt.Sprintf("notice %q", n.ID), fonts, hasSprite)
}

func NoticePreview(sprites *graphics.SpriteManager, n *config.MapNotice) func(*ebiten.Image) {
	return noticeChoice(n).preview(sprites)
}
