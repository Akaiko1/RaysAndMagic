package main

import (
	"fmt"
	"reflect"
	"slices"
	"strings"

	"ugataima/internal/character"
	"ugataima/internal/config"
	"ugataima/internal/game"
	"ugataima/internal/quests"
)

// An authored dialogue or encounter already owns the interaction. A new
// object's starter text may be replaced when the designer chooses a site.
func canEditSite(n *character.NPCData) bool {
	return n.Site != nil || n.Type == character.NPCTypeEncounter && n.Encounter == nil &&
		len(n.Summons) == 0 && n.QuestPanel == "" && (n.Dialogue == nil || reflect.DeepEqual(n.Dialogue, overlayStarterDialogue()))
}

// Object fields operate on the inspector's private definition. Its normal
// commit, undo and shared-placement checks apply to the whole site.
func (v *viewer) questSiteFields(d *overlayDocument, n *character.NPCData) []overlayField {
	s := n.Site
	kind := "none"
	if s != nil {
		kind = s.Kind
	}
	choose := overlayString("Site behaviour", &kind, "Changing behaviour replaces the site settings. Place the matching model, sprite and monsters on the map.",
		"none", character.SitePond, character.SiteVine, character.SiteDisguise, character.SitePerch, character.SiteWeb, character.SiteDrape)
	choose.apply = func(value string) error {
		if value != kind {
			n.Site = nil
			if value != "none" {
				n.Dialogue = nil
				// A site is always there and answers for itself.
				n.NightOnly, n.HideWhenVisited, n.RejectsLich = false, false, false
				n.AppearsAfter, n.TalkTag, n.MinPartyLevel = "", "", 0
				n.Site = &character.QuestSite{Kind: value, GroupSize: character.SiteCapacity(value)}
				if s != nil {
					n.Site.Quest = s.Quest
				}
			}
		}
		return nil
	}
	out := []overlayField{overlayHeading("Quest site"), choose}
	if s == nil {
		return out
	}
	add := func(fields ...overlayField) { out = append(out, fields...) }
	defs := v.overlayQuestDefs()
	var hunts []string
	for _, id := range v.overlayQuestIDs() {
		if q := defs[id]; q != nil && q.TargetMap == d.key && q.Type == quests.QuestTypeKill && q.Repeatable == "" {
			hunts = append(hunts, id)
		}
	}
	add(overlayString("Site quest", &s.Quest, "One-off hunt on this map. Its target supplies the original map monsters.", hunts...))
	if seats := character.SiteCapacity(kind); seats > 0 {
		add(overlayInt("Group size", &s.GroupSize, fmt.Sprintf("From 1 to %d. Each placement takes up to this many of the hunt's nearest monsters, fewer when the map runs out. The rest roam the map. Day and night packs stay independent.", seats)))
	}
	if kind != character.SiteDrape {
		help := "Calendar days until a beaten group returns, once the hunt is done."
		switch kind {
		case character.SiteVine:
			help = "Calendar days until the plant regrows."
		case character.SiteWeb:
			help = "Calendar days until the beaten guardians return, once the hunt is done. The hunt's target never does."
		}
		add(overlayInt("Respawn days", &s.RespawnDays, help))
	}
	switch kind {
	case character.SitePond, character.SiteVine:
		add(overlayString("Harvest item", &s.Item, "Each plant gives one. Match the item on the bargain and its plants.", v.overlayCatalog("grants")...))
		if kind == character.SiteVine {
			add(overlayBool("Dew", &s.Dew, "Draw animated droplets on the rotating crossed sprite."))
		} else {
			add(overlayInt("Price per group", &s.Price, "Place enough plants to cover all groups. Use {price} in the message, button and shortage reply."),
				overlayFloat("Approach range", &s.Reach, "Distance in tiles for the greeting. After the hunt the party speaks first."))
		}
	case character.SiteDisguise:
		add(overlayNote("Strike the model to wake nearby disguises within the occupant's aggro radius."))
	case character.SitePerch:
		add(overlayString("Perched sprite", &s.Perched, "Separate seated figure over the permanent rock.", v.overlaySprites()...))
	case character.SiteWeb:
		add(overlayString("Quest tool", &s.Item, "Issued on acceptance and consumed when all barriers and drapes for this quest clear. An item with barrier_tool.", v.overlayCatalog("barrier_tools")...),
			overlayString("Guardian monster", &s.Guard, "Protect the fixed spawns of this kind and the hunt target until the barrier is removed.", v.overlayEncounterMonsters()...),
			overlayFloat("Burn duration", &s.BurnSeconds, "Seconds for the flame to run through all linked silk. The path opens as soon as the tool is used."),
			overlayString("Particle effect", &s.Effect, "Show this ward on the guardians and target.", config.WardEffects...),
			overlayField{kind: "ward-preview", help: "Live game shader on the target and guardian."},
			overlaySequence("Alternate sprites", &s.Variants, "The first passage on the map takes the primary sprite, the next one the first of these, and so on. Webs side by side share one picture.", v.overlaySprites()))
	case character.SiteDrape:
		add(overlayFloat("Hanging height", &s.Height, "Height in tiles above the ground. Place on open ground next to a tree with "+strings.Join(config.TreeEdges, ", ")+" at its foot."))
	}
	preview := func(site *character.QuestSite) {
		if v.gameSprites == nil {
			d.err = "Illustrations are unavailable."
			return
		}
		draw, err := game.QuestSitePreview(v.gameSprites, n.Name, site, v.cfg.Display.Fonts)
		if err != nil {
			d.err = err.Error()
			return
		}
		d.err = ""
		v.overlay.modal = &overlayModal{preview: draw}
	}
	if kind == character.SitePond || kind == character.SitePerch {
		var art []string
		if v.gameSprites != nil {
			art = v.gameSprites.SpriteNamesWithPrefix("quest_")
		}
		if s.Illustration != "" && !slices.Contains(art, s.Illustration) {
			art = append(art, s.Illustration)
		}
		field := overlayString("Illustration", &s.Illustration, "Quest illustration for the decision.", art...)
		add(illustratedFields(&n.Name, field, &s.Quote, &s.Request, &s.Accept, func() { preview(s) }, "Request")...)
	}
	hides := character.SiteCapacity(kind) > 0 || kind == character.SiteWeb // the hunt's monsters
	if hides {
		add(overlayString("Before quest", &s.Refusal, "Reply before the party takes the hunt."))
	}
	if kind == character.SitePond || kind == character.SiteWeb {
		add(overlayString("Missing item", &s.Missing, "Reply if the party lacks the required item."))
	}
	if hides {
		add(overlayString("On release", &s.Response, "Message when the fight begins or the ward breaks."))
	}
	if kind == character.SitePond || kind == character.SitePerch {
		add(overlayAction("Preview after the hunt", "The same window with the words below.", func() { preview(s.AfterHunt()) }),
			overlayString("After the hunt: opening quote", &s.AfterQuote, "Quote once the hunt is done. Empty: as above."),
			overlayString("After the hunt: request", &s.AfterRequest, "Request once the hunt is done. Empty: as above."))
	}
	if character.SiteCapacity(kind) > 0 {
		add(overlayString("After the hunt: on release", &s.AfterResponse, "Message when the fight begins, once the hunt is done. Empty: as above."),
			overlayString("No landing space", &s.Blocked, "Reply if the group has no safe place to land."))
	}
	return out
}
