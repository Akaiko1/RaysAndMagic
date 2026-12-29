package game

import (
	"fmt"
	"maps"
	"math"
	"math/rand"
	"reflect"
	"slices"
	"strings"

	"ugataima/internal/character"
	"ugataima/internal/config"
	"ugataima/internal/items"
	monsterPkg "ugataima/internal/monster"
	"ugataima/internal/stash"
	"ugataima/internal/status"
)

// splitPhysToFire divides physical damage into a remaining-physical part and a
// fire part, diverting pct% to fire (Archmage Card). pct clamps to 0..100.
func splitPhysToFire(damage, pct int) (phys, fire int) {
	if pct <= 0 || damage <= 0 {
		return damage, 0
	}
	if pct > 100 {
		pct = 100
	}
	fire = damage * pct / 100
	return damage - fire, fire
}

// physConvShare is one elemental share carved out of physical damage by a
// conversion card (Archmage=fire, Hexer=dark, Isis=light).
type physConvShare struct {
	element string
	amount  int
}

// splitPhysConversions carves every conversion card's share out of a physical
// damage total, in fixed fire->dark->light order (each card converts a share of
// what the previous ones left). One rule for ALL party-dealt physical damage -
// melee, ranged and traps; each share is then mitigated as its own element.
func (g *MMGame) splitPhysConversions(damage int) (int, []physConvShare) {
	var shares []physConvShare
	for _, c := range [...]struct {
		element string
		pct     int
	}{
		{monsterPkg.DamageFire.String(), g.cardPhysToFirePct()},
		{monsterPkg.DamageDark.String(), g.cardPhysToDarkPct()},
		{monsterPkg.DamageLight.String(), g.cardPhysToLightPct()},
	} {
		var amt int
		damage, amt = splitPhysToFire(damage, c.pct)
		if amt > 0 {
			shares = append(shares, physConvShare{c.element, amt})
		}
	}
	return damage, shares
}

// MaxCardSlots is the size of the party-wide monster-card collection. Cards held
// here grant passive party-wide effects; only the desert card collector can
// place or remove them (see drawCardCollectorDialog).
const MaxCardSlots = 8

// cardDef returns the item definition for a card key (nil if missing).
func cardDef(key string) *config.ItemDefinitionConfig {
	if key == "" {
		return nil
	}
	if def, ok := config.GetItemDefinition(key); ok && def.Type == "card" {
		return def
	}
	return nil
}

// itemCardKey returns the card key for an inventory item, or "" if it isn't a
// collectible card. Cards are gated by Type (items.ItemCard), not by name.
func itemCardKey(it items.Item) string {
	if it.Type != items.ItemCard {
		return ""
	}
	if _, key, ok := config.ItemDefOf(it); ok && cardDef(key) != nil {
		return key
	}
	return ""
}

// cardSlot is one collection slot: the resolved card key (gameplay truth,
// read on hot combat/frame paths) plus the physical card item whose
// InstanceID survives into saves for stash reconciliation. The key is
// resolved ONCE when placing or restoring a slot - never re-derived at read
// time on those hot paths.
type cardSlot struct {
	key  string
	item items.Item
}

func (g *MMGame) cardCollectionKey(slot int) string {
	if slot < 0 || slot >= MaxCardSlots {
		return ""
	}
	return g.cardSlots[slot].key
}

func (g *MMGame) setCardCollectionSlot(slot int, it items.Item) bool {
	if slot < 0 || slot >= MaxCardSlots {
		return false
	}
	resolved, _ := resolveCardSlot(it)
	if resolved.key == "" {
		return false
	}
	g.cardSlots[slot] = resolved
	g.normalizeReactiveCards()
	return true
}

// Placement and save restoration share validation, normalization and identity.
func resolveCardSlot(it items.Item) (cardSlot, bool) {
	normalizeItemFromConfig(&it)
	key := itemCardKey(it)
	if key == "" {
		return cardSlot{}, false
	}
	stamped := items.EnsureInstanceID(&it)
	return cardSlot{key: key, item: it}, stamped
}

func (g *MMGame) clearCardCollectionSlot(slot int) {
	if slot < 0 || slot >= MaxCardSlots {
		return
	}
	g.cardSlots[slot] = cardSlot{}
	g.normalizeReactiveCards()
}

func (g *MMGame) cardCollectionItem(slot int) items.Item {
	if slot < 0 || slot >= MaxCardSlots {
		return items.Item{}
	}
	s := g.cardSlots[slot]
	if s.item.Name != "" {
		return s.item
	}
	// Key without a physical item (legacy save migrated, or a test seeding the
	// key directly): rebuild the card fresh from its definition.
	if cardDef(s.key) == nil {
		return items.Item{}
	}
	it := items.CreateItemFromYAML(s.key)
	items.EnsureInstanceID(&it)
	return it
}

func stashOwnsCardKey(shared *stash.Stash, key string) bool {
	if shared == nil || key == "" {
		return false
	}
	owns := false
	shared.Each(func(it *items.Item) {
		card := *it
		normalizeItemFromConfig(&card)
		owns = owns || itemCardKey(card) == key
	})
	return owns
}

// resolveSavedCardSlots is the load contract for both gameplay and browsing.
// Physical cards take precedence; legacy keys cannot prove ownership over stash.
func resolveSavedCardSlots(save PartySave, shared *stash.Stash) (slots [MaxCardSlots]cardSlot, migrated bool) {
	for i := range slots {
		if i < len(save.CardCollectionItems) {
			var stamped bool
			slots[i], stamped = resolveCardSlot(save.CardCollectionItems[i])
			migrated = migrated || stamped
		}
		if slots[i].key != "" || i >= len(save.CardCollection) {
			continue
		}
		key := config.CanonicalItemKey(save.CardCollection[i])
		if cardDef(key) == nil {
			continue
		}
		if stashOwnsCardKey(shared, key) {
			migrated = true
			continue
		}
		slots[i], _ = resolveCardSlot(items.CreateItemFromYAML(key))
		migrated = migrated || slots[i].key != ""
	}

	return slots, migrated
}

// PreviewSavedCardCollection applies the actual load and stash reconciliation
// rules to copies. It performs no writes or save migrations on disk.
func PreviewSavedCardCollection(save PartySave, shared *stash.Stash) [MaxCardSlots]items.Item {
	slots, _ := resolveSavedCardSlots(save, shared)
	party := &character.Party{Inventory: append([]items.Item(nil), save.Inventory...)}
	for i := range party.Inventory {
		normalizeItemFromConfig(&party.Inventory[i])
	}
	for _, roster := range [][]CharacterSave{save.Members, save.Reserve, save.Captive} {
		for _, member := range roster {
			party.Members = append(party.Members, restoreCharacterSave(member))
		}
	}
	reconcilePartyItemsAgainstStash(party, &slots, shared)
	var result [MaxCardSlots]items.Item
	for i := range slots {
		result[i] = slots[i].item
	}
	return result
}

// cardFullArtSprite returns a card's full-art sprite name ("full_art_<key>"
// by convention) and whether that art exists - cards without one simply have
// no SHIFT view.
func (g *MMGame) cardFullArtSprite(key string) (string, bool) {
	if key == "" || g.sprites == nil {
		return "", false
	}
	name := "full_art_" + key
	return name, g.sprites.HasSprite(name)
}

// cardCollectionBonus sums one per-card integer effect across the active
// collection (the single source for both the mechanic and the effect text).
func (g *MMGame) cardCollectionBonus(get func(*config.ItemDefinitionConfig) int) int {
	total := 0
	for slot := 0; slot < MaxCardSlots; slot++ {
		if def := cardDef(g.cardCollectionKey(slot)); def != nil {
			total += get(def)
		}
	}
	return total
}

// cardCollectionAggregate folds active cards into one synthetic definition.
// Additive combine rules match their mechanics; summon fields are deliberately
// removed and listed per source by cardCollectionEffectLines.
func (g *MMGame) cardCollectionAggregate() *config.ItemDefinitionConfig {
	defs := g.cardCollectionDefinitions()
	return foldCardDefs(defs[:])
}

// cardCollectionEffectLines keeps ordinary additive effects summarized while
// listing summon cards independently. Combining their chance/limit into one
// line would falsely imply one shared roll and one shared creature pool.
func (g *MMGame) cardCollectionEffectLines() []string {
	agg := g.cardCollectionAggregate()
	agg.CardSummonChance = 0
	agg.CardSummonLimit = 0
	agg.CardSummonMonster = ""
	agg.CardSummonCDSeconds = 0
	agg.CardBreathPct, agg.CardBreathSchool = 0, "" // each school rolls on its own
	// Copies multiply (1.25 twice is 1.5625): the sum of the collection reads in whole percents.
	agg.CardBonusVsStunned = wholePercent(agg.CardBonusVsStunned)
	for target, mult := range agg.CardBonusVs {
		agg.CardBonusVs[target] = wholePercent(mult)
	}
	lines := agg.CardEffectLines()
	var breaths []string
	for i, pct := range g.cardBreathChances() {
		if pct > 0 {
			breath := &config.ItemDefinitionConfig{CardBreathPct: pct, CardBreathSchool: config.CardBreathSchools[i]}
			breaths = breath.CardEffectLines()
			lines = append(lines, breaths[0])
		}
	}
	if len(breaths) > 1 {
		lines = append(lines, breaths[1:]...) // the shared recharge, once
	}
	for _, source := range g.cardSummonSources() {
		summonOnly := &config.ItemDefinitionConfig{
			CardSummonChance:    source.Chance,
			CardSummonLimit:     source.Limit,
			CardSummonMonster:   source.MonsterKey,
			CardSummonCDSeconds: source.CooldownSeconds,
		}
		for _, line := range summonOnly.CardEffectLines() {
			lines = append(lines, fmt.Sprintf("%s: %s", source.CardName, line))
		}
	}
	return lines
}

func wholePercent(mult float64) float64 { return math.Round(mult*100) / 100 }

// validateCardDrops checks loots.yaml card_drop_chance against the monster
// catalog: a card is its own monster's drop (never boss_loot or a first_of
// rung), an override names a boss, and every monster that drops a card has a
// rate. It also checks that every random-card item has cards to draw.
func validateCardDrops() error {
	loots := config.GlobalLoots
	rule := loots.CardDropChance
	// A card is one monster's drop at its own rate: the table every boss
	// shares holds none, so cardPools reads the boss cards off the bosses.
	for _, e := range loots.BossLoot {
		for _, child := range append([]config.LootEntry{e}, e.Of...) {
			if child.IsCard() {
				return fmt.Errorf("boss_loot: card %q; a card drops from its own monster's table", child.Key)
			}
		}
	}
	for key := range rule.BossOverrides {
		if !monsterKeyIsBoss(key) {
			return fmt.Errorf("card_drop_chance.boss_overrides %q must name a boss", key)
		}
	}
	for key, entries := range loots.Loots {
		boss := monsterKeyIsBoss(key)
		for _, e := range entries {
			// A card is its own roll at the card rate, never a first_of rung.
			for _, child := range e.Of {
				if child.IsCard() {
					return fmt.Errorf("loots %q: card %q sits in first_of group %q; cards roll on their own", key, child.Key, e.Key)
				}
			}
			if e.IsCard() && rule.For(key, boss) <= 0 {
				return fmt.Errorf("loots %q: card %q has no card_drop_chance rate", key, e.Key)
			}
			if err := validateBreathCardDrop(key, e); err != nil {
				return err
			}
		}
	}
	return validateRandomCardGrants()
}

// validateBreathCardDrop: a dragon card breathes the school of its own
// dragon's dragon_breath.
func validateBreathCardDrop(monsterKey string, e config.LootEntry) error {
	if !e.IsCard() || monsterPkg.MonsterConfig == nil {
		return nil
	}
	card := cardDef(e.Key)
	def, ok := monsterPkg.MonsterConfig.Monsters[monsterKey]
	if card == nil || card.CardBreathSchool == "" || !ok {
		return nil
	}
	if a := def.Abilities.PartyAttackByKey("dragon_breath"); a == nil || a.School.String() != card.CardBreathSchool {
		return fmt.Errorf("loots %q: card %q breathes %s, but the monster has no dragon_breath of that school", monsterKey, e.Key, card.CardBreathSchool)
	}
	return nil
}

func monsterKeyIsBoss(key string) bool {
	if monsterPkg.MonsterConfig == nil {
		return false
	}
	def, ok := monsterPkg.MonsterConfig.Monsters[key]
	return ok && def.Boss
}

// cardPools splits every monster card by the card_drop_chance rule: a card a
// boss: true monster drops is a boss card, every other card is ordinary.
// Sorted by key so a draw depends only on the roll.
func cardPools() (ordinary, boss []string) {
	if config.GlobalItems == nil {
		return nil, nil
	}
	bossCard := map[string]bool{}
	if config.GlobalLoots != nil {
		for key, entries := range config.GlobalLoots.Loots {
			if !monsterKeyIsBoss(key) {
				continue
			}
			for _, e := range entries {
				if e.IsCard() {
					bossCard[e.Key] = true
				}
			}
		}
	}
	for key, def := range config.GlobalItems.Items {
		if def == nil || def.Type != "card" {
			continue
		}
		if bossCard[key] {
			boss = append(boss, key)
		} else {
			ordinary = append(ordinary, key)
		}
	}
	slices.Sort(ordinary)
	slices.Sort(boss)
	return ordinary, boss
}

// drawRandomCard rolls the class first (a boss card at bossPct percent), then
// one card of that class; false when the class is empty.
func drawRandomCard(bossPct int) (items.Item, bool) {
	ordinary, boss := cardPools()
	pool := ordinary
	if rand.Intn(100) < bossPct {
		pool = boss
	}
	if len(pool) == 0 {
		return items.Item{}, false
	}
	it, err := items.TryCreateItemFromYAML(pool[rand.Intn(len(pool))])
	return it, err == nil
}

// validateRandomCardGrants fails the boot when a grant_random_card item could
// roll an empty class: a boss share needs a boss card, the rest an ordinary one.
func validateRandomCardGrants() error {
	if config.GlobalItems == nil {
		return nil
	}
	ordinary, boss := cardPools()
	for key, def := range config.GlobalItems.Items {
		if def == nil || !def.GrantRandomCard {
			continue
		}
		if def.RandomCardBossPct > 0 && len(boss) == 0 || def.RandomCardBossPct < 100 && len(ordinary) == 0 {
			return fmt.Errorf("items %q: grant_random_card has no card to draw (ordinary %d, boss %d)", key, len(ordinary), len(boss))
		}
	}
	return nil
}

// foldCardDefs is the pure fold behind cardCollectionAggregate (see its doc).
func foldCardDefs(defs []*config.ItemDefinitionConfig) *config.ItemDefinitionConfig {
	agg := &config.ItemDefinitionConfig{}
	av := reflect.ValueOf(agg).Elem()
	for _, def := range defs {
		if def == nil {
			continue
		}
		// Shared with equipment (Amber Talisman), so it carries no Card prefix.
		agg.WeaponBaseDamageBonus += def.WeaponBaseDamageBonus
		dv := reflect.ValueOf(def).Elem()
		dt := dv.Type()
		for i := 0; i < dv.NumField(); i++ {
			if !strings.HasPrefix(dt.Field(i).Name, "Card") {
				continue
			}
			af, df := av.Field(i), dv.Field(i)
			switch df.Kind() {
			case reflect.Int:
				af.SetInt(af.Int() + df.Int())
			case reflect.Bool:
				if df.Bool() {
					af.SetBool(true)
				}
			case reflect.String:
				if af.String() == "" && df.String() != "" {
					af.Set(df)
				}
			case reflect.Float64:
				// A multiplier (bonus vs stunned): copies multiply, like
				// bonus_vs. The float radii are set below by their own rules.
				if df.Float() != 0 {
					if af.Float() == 0 {
						af.Set(df)
					} else {
						af.SetFloat(af.Float() * df.Float())
					}
				}
			case reflect.Map:
				if df.Len() == 0 {
					continue
				}
				if af.IsNil() {
					af.Set(reflect.MakeMap(df.Type()))
				}
				multiply := df.Type().Elem().Kind() == reflect.Float64 // bonus_vs multiplies
				for _, k := range df.MapKeys() {
					cur := af.MapIndex(k)
					if multiply {
						base := 1.0
						if cur.IsValid() {
							base = cur.Float()
						}
						af.SetMapIndex(k, reflect.ValueOf(base*df.MapIndex(k).Float()))
					} else {
						base := int64(0)
						if cur.IsValid() {
							base = cur.Int()
						}
						af.SetMapIndex(k, reflect.ValueOf(int(base+df.MapIndex(k).Int())))
					}
				}
			}
		}
	}
	// Not sums: movement reach and a proc's own number (poison and stun
	// length, the lethal save's restored share; cardProcRule, as combat reads
	// them); the bolt is the one bonusBoltCard fires; poison resist caps at
	// 100% (the combat roll is rand(100) < pct).
	agg.CardBonusBoltAccuracyDivisor, agg.CardBonusBoltLabel = 0, ""
	if bolt := bonusBoltCard(defs); bolt != nil {
		agg.CardBonusBoltAccuracyDivisor, agg.CardBonusBoltLabel = bolt.CardBonusBoltAccuracyDivisor, bolt.CardBonusBoltLabel
	}
	agg.CardMoveAoeRadiusTiles = cardMoveRadius(defs)
	_, agg.CardPoisonDurationSec = cardPoisonRule.over(defs)
	_, agg.CardStunOnHitSeconds = cardStunRule.over(defs)
	_, agg.CardLethalSaveRestorePct = cardLethalSaveRule.over(defs)
	if agg.CardPoisonResistPct > 100 {
		agg.CardPoisonResistPct = 100
	}
	agg.CardDodgeChargePct, agg.CardDodgeChargeLimit, agg.CardRepeatedHitReductionPct, agg.CardRepeatedHitReductionCap = reactiveCardRules(defs)
	// Non-stacking rules: the strongest copy's whole rule, never a sum.
	for _, rule := range config.CardRules {
		rule.Copy(agg, &config.ItemDefinitionConfig{})
		if best := strongestCard(defs, rule); best != nil {
			rule.Copy(agg, best)
		}
	}
	return agg
}

func (g *MMGame) cardMoveSpeedPct() int {
	return g.cardCollectionBonus(func(d *config.ItemDefinitionConfig) int { return d.CardMoveSpeedPct })
}

func (g *MMGame) cardBonusActions() int {
	return g.cardCollectionBonus(func(d *config.ItemDefinitionConfig) int { return d.CardBonusActions })
}

// cardStatBonuses sums the flat party-wide stat bonuses across the collection,
// reusing StatBonusesFromMap (the same converter spells use for stat_bonuses).
func (g *MMGame) cardStatBonuses() character.StatBonuses {
	var sum character.StatBonuses
	for slot := 0; slot < MaxCardSlots; slot++ {
		if def := cardDef(g.cardCollectionKey(slot)); def != nil && len(def.CardStatBonuses) > 0 {
			sum = sum.Add(character.StatBonusesFromMap(def.CardStatBonuses))
		}
	}
	return sum
}

func (g *MMGame) cardRangedDmgPct() int {
	return g.cardCollectionBonus(func(d *config.ItemDefinitionConfig) int { return d.CardRangedDmgPct })
}

func (g *MMGame) cardMeleeTrueDmg() int {
	return g.cardCollectionBonus(func(d *config.ItemDefinitionConfig) int { return d.CardMeleeTrueDmg })
}

func (g *MMGame) cardPhysToFirePct() int {
	return g.cardCollectionBonus(func(d *config.ItemDefinitionConfig) int { return d.CardPhysToFirePct })
}

func (g *MMGame) cardHealOnAttackPct() int {
	return g.cardCollectionBonus(func(d *config.ItemDefinitionConfig) int { return d.CardHealOnAtkPct })
}

func (g *MMGame) cardHealAmount() int {
	return g.cardCollectionBonus(func(d *config.ItemDefinitionConfig) int { return d.CardHealAmount })
}

// cardSummonOwner is the legacy shared owner written by saves before summon
// cards became independent. New allies use cardSummonOwnerPrefix + the physical
// card's stable InstanceID, so each card owns its own limit and cooldown even
// when two copies of the same card are active.
const (
	cardSummonOwner       = "card_collection"
	cardSummonOwnerPrefix = cardSummonOwner + ":"
)

type cardSummonSource struct {
	Slot            int
	CardKey         string
	CardName        string
	MonsterKey      string
	Owner           string
	Chance          int
	Limit           int
	CooldownSeconds int
}

// cardSummonSources is the single source of truth for active summon cards.
// Collection order controls roll order only; it never merges their mechanics.
func (g *MMGame) cardSummonSources() []cardSummonSource {
	sources := make([]cardSummonSource, 0, MaxCardSlots)
	for slot := 0; slot < MaxCardSlots; slot++ {
		key := g.cardCollectionKey(slot)
		def := cardDef(key)
		if def == nil || def.CardSummonChance <= 0 || def.CardSummonLimit <= 0 || def.CardSummonMonster == "" {
			continue
		}
		owner := ""
		if id := g.cardSlots[slot].item.InstanceID; id != 0 {
			owner = fmt.Sprintf("%s%d", cardSummonOwnerPrefix, id)
		} else {
			// Direct key-only test fixtures predate physical collection items. Keep
			// them independent and deterministic without minting runtime IDs here.
			owner = fmt.Sprintf("%sslot:%d:%s", cardSummonOwnerPrefix, slot, key)
		}
		sources = append(sources, cardSummonSource{
			Slot:            slot,
			CardKey:         key,
			CardName:        def.Name,
			MonsterKey:      def.CardSummonMonster,
			Owner:           owner,
			Chance:          def.CardSummonChance,
			Limit:           def.CardSummonLimit,
			CooldownSeconds: def.CardSummonCDSeconds,
		})
	}
	return sources
}

// cardSummonOwnedSources returns every physical summon card currently owned by
// this playthrough, whether active, carried in the bag, or parked in the shared
// stash. Legacy saves used one shared summon owner, so load migration must see
// inactive cards too or removing a card would erase its live-cap ownership.
func (g *MMGame) cardSummonOwnedSources() []cardSummonSource {
	sources := g.cardSummonSources()
	seen := make(map[string]bool, len(sources))
	for _, source := range sources {
		seen[source.Owner] = true
	}
	appendItem := func(it items.Item) {
		key := itemCardKey(it)
		def := cardDef(key)
		if def == nil || it.InstanceID == 0 || def.CardSummonChance <= 0 || def.CardSummonLimit <= 0 || def.CardSummonMonster == "" {
			return
		}
		owner := fmt.Sprintf("%s%d", cardSummonOwnerPrefix, it.InstanceID)
		if seen[owner] {
			return
		}
		seen[owner] = true
		sources = append(sources, cardSummonSource{
			Slot:            -1,
			CardKey:         key,
			CardName:        def.Name,
			MonsterKey:      def.CardSummonMonster,
			Owner:           owner,
			Chance:          def.CardSummonChance,
			Limit:           def.CardSummonLimit,
			CooldownSeconds: def.CardSummonCDSeconds,
		})
	}
	if g.party != nil {
		for _, it := range g.party.CarriedItems() {
			appendItem(it)
		}
	}
	if g.stash != nil {
		g.stash.Each(func(it *items.Item) { appendItem(*it) })
	}
	return sources
}

// cardSummonCooldown is the clock silencing owner's card: its own, or a
// longer migrated shared one.
func (g *MMGame) cardSummonCooldown(owner string) status.DualClock {
	if owner == "" {
		return status.DualClock{}
	}
	clock := g.cardSummonCooldowns[owner]
	// A migrated shared cooldown must keep blocking cards that were inactive at
	// load time. It expires normally and never appears in newly-created state.
	if legacy := g.cardSummonCooldowns[cardSummonOwner]; legacy.Frames > clock.Frames {
		clock = legacy
	}
	return clock
}

func (g *MMGame) armCardSummonCooldown(owner string, seconds int) {
	if owner == "" || seconds <= 0 {
		return
	}
	var clock status.DualClock
	clock.Arm(seconds, g.config.GetTPS())
	g.setCardSummonCooldown(owner, clock)
}

func (g *MMGame) setCardSummonCooldown(owner string, clock status.DualClock) {
	if !clock.Active() {
		delete(g.cardSummonCooldowns, owner)
		return
	}
	if g.cardSummonCooldowns == nil {
		g.cardSummonCooldowns = make(map[string]status.DualClock)
	}
	g.cardSummonCooldowns[owner] = clock
}

func (g *MMGame) tickCardSummonCooldowns(turn bool) {
	status.TickMap(g.cardSummonCooldowns, turn, status.Self)
}

func (g *MMGame) snapshotCardSummonCooldowns() map[string]status.DualClock {
	if len(g.cardSummonCooldowns) == 0 {
		return nil
	}
	return maps.Clone(g.cardSummonCooldowns)
}

// restoreCardSummonState restores per-card cooldowns and migrates the old
// shared owner/cooldown conservatively. A legacy ally is assigned to an owned
// physical card that summons its monster type, including inactive bag/stash
// cards. The legacy shared cooldown remains shared until it expires, so cards
// removed during loading cannot receive a free immediate proc when re-slotted.
func (g *MMGame) restoreCardSummonState(saved map[string]status.DualClock, legacyFrames map[string]int, legacyCooldown int) {
	g.cardSummonCooldowns = nil
	sources := g.cardSummonOwnedSources()
	tps := g.config.GetTPS()
	saved = maps.Clone(saved)
	for owner, frames := range legacyFrames {
		if saved == nil {
			saved = make(map[string]status.DualClock)
		}
		saved[owner] = status.FromFrames(frames, tps)
	}
	for owner, clock := range saved {
		// Cooldowns follow the physical card through inventory/removal, so keep
		// valid inactive-card entries too. A migrated shared entry is also valid
		// until it expires, even if no summon card was active during the load.
		if owner == cardSummonOwner || strings.HasPrefix(owner, cardSummonOwnerPrefix) {
			g.setCardSummonCooldown(owner, clock)
		}
	}
	if len(saved) == 0 && legacyCooldown > 0 {
		g.setCardSummonCooldown(cardSummonOwner, status.FromFrames(legacyCooldown, tps))
		g.loadNeedsResave = true
	}

	w := g.GetCurrentWorld()
	if w == nil {
		return
	}
	counts := make(map[string]int, len(sources))
	for _, m := range w.Monsters {
		if m != nil && m.IsAlive() && strings.HasPrefix(m.SummonedBy, cardSummonOwnerPrefix) {
			counts[m.SummonedBy]++
		}
	}
	for _, m := range w.Monsters {
		if m == nil || !m.IsAlive() || m.SummonedBy != cardSummonOwner {
			continue
		}
		chosen := -1
		for i := range sources {
			if sources[i].MonsterKey != m.Key {
				continue
			}
			if chosen < 0 {
				chosen = i
			}
			if counts[sources[i].Owner] < sources[i].Limit {
				chosen = i
				break
			}
		}
		if chosen >= 0 {
			owner := sources[chosen].Owner
			m.SummonedBy = owner
			counts[owner]++
			g.loadNeedsResave = true
		}
	}
}

// cardProcRule is a card proc: its chance and its other number (a duration,
// a restored share). The loader keeps the two together on every card.
type cardProcRule struct {
	chance, with func(*config.ItemDefinitionConfig) int
}

var (
	cardPoisonRule = cardProcRule{
		func(d *config.ItemDefinitionConfig) int { return d.CardPoisonProcPct },
		func(d *config.ItemDefinitionConfig) int { return d.CardPoisonDurationSec }}
	cardStunRule = cardProcRule{
		func(d *config.ItemDefinitionConfig) int { return d.CardStunOnHitPct },
		func(d *config.ItemDefinitionConfig) int { return d.CardStunOnHitSeconds }}
	cardLethalSaveRule = cardProcRule{
		func(d *config.ItemDefinitionConfig) int { return d.CardLethalSavePct },
		func(d *config.ItemDefinitionConfig) int { return d.CardLethalSaveRestorePct }}
)

// over sums the proc's chance over the cards that carry it and keeps the
// largest of its other number: copies stack the chance, never the effect.
// Combat and the Cards tab both read it.
func (r cardProcRule) over(defs []*config.ItemDefinitionConfig) (chancePct, best int) {
	for _, def := range defs {
		if def != nil && r.chance(def) > 0 {
			chancePct += r.chance(def)
			best = max(best, r.with(def))
		}
	}
	return chancePct, best
}

// cardLethalSave is the cards' chance to cheat death and the share of max HP
// and SP that save restores.
func (g *MMGame) cardLethalSave() (chancePct, restorePct int) {
	defs := g.cardCollectionDefinitions()
	return cardLethalSaveRule.over(defs[:])
}

func (g *MMGame) cardMoveAoePct() int {
	return g.cardCollectionBonus(func(d *config.ItemDefinitionConfig) int { return d.CardMoveAoePct })
}

func (g *MMGame) cardMoveAoeDmg() int {
	return g.cardCollectionBonus(func(d *config.ItemDefinitionConfig) int { return d.CardMoveAoeDmg })
}

func (g *MMGame) cardCollectionDefinitions() [MaxCardSlots]*config.ItemDefinitionConfig {
	var defs [MaxCardSlots]*config.ItemDefinitionConfig
	for slot := range defs {
		defs[slot] = cardDef(g.cardCollectionKey(slot))
	}
	return defs
}

// Radius describes one footprint, never the sum of overlapping copies.
func cardMoveRadius(defs []*config.ItemDefinitionConfig) float64 {
	var radius float64
	for _, def := range defs {
		if def != nil {
			radius = max(radius, def.CardMoveAoeRadiusTiles)
		}
	}
	return radius
}

func (g *MMGame) cardMoveAoeRadiusTiles() float64 {
	defs := g.cardCollectionDefinitions()
	return cardMoveRadius(defs[:])
}

func (g *MMGame) cardDisintegratePct() int {
	return g.cardCollectionBonus(func(d *config.ItemDefinitionConfig) int { return d.CardDisintegratePct })
}

func (g *MMGame) cardRegenPct() int {
	return g.cardCollectionBonus(func(d *config.ItemDefinitionConfig) int { return d.CardRegenPct })
}

func (g *MMGame) cardDoubleAttackPct() int {
	return g.cardCollectionBonus(func(d *config.ItemDefinitionConfig) int { return d.CardDoubleAttackPct })
}

func (g *MMGame) cardSpellProcPct() int {
	return g.cardCollectionBonus(func(d *config.ItemDefinitionConfig) int { return d.CardSpellProcPct })
}

func (g *MMGame) cardDodgeBonusPct() int {
	return g.cardCollectionBonus(func(d *config.ItemDefinitionConfig) int { return d.CardDodgeBonusPct })
}

func (g *MMGame) cardArmorBonus() int {
	return g.cardCollectionBonus(func(d *config.ItemDefinitionConfig) int { return d.CardArmorBonus })
}

func (g *MMGame) cardThornsPct() int {
	return g.cardCollectionBonus(func(d *config.ItemDefinitionConfig) int { return d.CardThornsPct })
}

func (g *MMGame) cardPhysToDarkPct() int {
	return g.cardCollectionBonus(func(d *config.ItemDefinitionConfig) int { return d.CardPhysToDarkPct })
}

func (g *MMGame) cardPhysToLightPct() int {
	return g.cardCollectionBonus(func(d *config.ItemDefinitionConfig) int { return d.CardPhysToLightPct })
}

// cardPoisonProc returns the summed on-hit poison chance and the longest
// duration from poison-proc cards. Chance stacks like the other card proc
// percentages; duration is not additive, so multiple copies keep the best
// duration instead of stretching poison indefinitely.
func (g *MMGame) cardPoisonProc() (chancePct int, durationSec int) {
	defs := g.cardCollectionDefinitions()
	return cardPoisonRule.over(defs[:])
}

func (g *MMGame) cardMeleeDmgPct() int {
	return g.cardCollectionBonus(func(d *config.ItemDefinitionConfig) int { return d.CardMeleeDmgPct })
}

func (g *MMGame) cardWeaponBaseDamageBonus() int {
	return g.cardCollectionBonus(func(d *config.ItemDefinitionConfig) int { return d.WeaponBaseDamageBonus })
}

func (g *MMGame) cardMaxHPBonus() int {
	return g.cardCollectionBonus(func(d *config.ItemDefinitionConfig) int { return d.CardMaxHPBonus })
}

// cardResistBonusFor returns the party's card-granted resist bonus for a single
// damage school (the hot path used by combat, avoiding a map alloc per hit).
func (g *MMGame) cardResistBonusFor(school string) int {
	school = normalizeDamageTypeStr(school)
	total := 0
	for slot := 0; slot < MaxCardSlots; slot++ {
		if def := cardDef(g.cardCollectionKey(slot)); def != nil {
			total += def.CardResistBonus[school]
		}
	}
	return total
}

func (g *MMGame) cardGoldFindPct() int {
	return g.cardCollectionBonus(func(d *config.ItemDefinitionConfig) int { return d.CardGoldFindPct })
}

func (g *MMGame) cardBonusBoltPct() int {
	return g.cardCollectionBonus(func(d *config.ItemDefinitionConfig) int { return d.CardBonusBoltPct })
}

// bonusBoltCard is the card whose bolt flies: the first collected card that
// grants one. Copies stack the chance (cardBonusBoltPct), not the bolt.
func bonusBoltCard(defs []*config.ItemDefinitionConfig) *config.ItemDefinitionConfig {
	for _, def := range defs {
		if def != nil && def.CardBonusBoltPct > 0 {
			return def
		}
	}
	return nil
}

// cardBonusBolt is that card's bolt: its chat name (the credit follows the
// card) and its damage, the attacker's Accuracy over the card's divisor.
func (g *MMGame) cardBonusBolt(attacker *character.MMCharacter) (label string, damage int) {
	defs := g.cardCollectionDefinitions()
	bolt := bonusBoltCard(defs[:])
	if bolt == nil {
		return "", 0
	}
	return bolt.CardBonusBoltLabel, attacker.GetEffectiveAccuracy() / bolt.CardBonusBoltAccuracyDivisor
}

func (g *MMGame) cardVolleyBonusPct() int {
	return g.cardCollectionBonus(func(d *config.ItemDefinitionConfig) int { return d.CardVolleyBonusPct })
}

// cardStunOnHit is the cards' chance to stun on a hit and that stun's length
// in seconds.
func (g *MMGame) cardStunOnHit() (chancePct, seconds int) {
	defs := g.cardCollectionDefinitions()
	return cardStunRule.over(defs[:])
}

func (g *MMGame) cardPoisonResistPct() int {
	total := g.cardCollectionBonus(func(d *config.ItemDefinitionConfig) int { return d.CardPoisonResistPct })
	if total > 100 {
		return 100
	}
	return total
}

func (g *MMGame) cardCritBonusPct() int {
	return g.cardCollectionBonus(func(d *config.ItemDefinitionConfig) int { return d.CardCritBonusPct })
}

func (g *MMGame) cardArmorPiercePct() int {
	return g.cardCollectionBonus(func(d *config.ItemDefinitionConfig) int { return d.CardArmorPiercePct })
}

// cardVictimMultiplier is the collection's damage multiplier against
// monster, the cards' side of a weapon's: card_bonus_vs with the weapons'
// name/key/type selectors, once per selector within each card, and
// card_bonus_vs_stunned. Every match multiplies, across cards too.
func (g *MMGame) cardVictimMultiplier(monster *monsterPkg.Monster3D) float64 {
	if monster == nil {
		return 1.0
	}
	mult := 1.0
	for slot := 0; slot < MaxCardSlots; slot++ {
		def := cardDef(g.cardCollectionKey(slot))
		if def == nil {
			continue
		}
		mult *= slayerMultiplier(def.CardBonusVs, monster) * g.stunnedBonusMultiplier(def.CardBonusVsStunned, monster)
	}
	return mult
}

// resetCardCollection empties the collection and recomputes party stats. Called
// when a new game starts so a fresh party never inherits the old run's card
// effects (move speed, actions, stat bonuses, walk-on-water, summons...).
func (g *MMGame) resetCardCollection() {
	g.cardSlots = [MaxCardSlots]cardSlot{}
	g.normalizeReactiveCards()
	g.cardSummonCooldowns = nil // survives map switches/loads, so a NEW game must clear it here
	g.breathRecharge = status.DualClock{}
	g.recomputeStatBonuses()
}

// walkOnWaterEffective is the party's ACTUAL walk-on-water state: the timed
// chant, a collected card or an equipped relic. Movement and world sync agree
// on it; the paid chant is still sold beside a relic, which charges HP.
func (g *MMGame) walkOnWaterEffective() bool {
	return g.freeWaterWalk() || g.equippedPassage().water != nil
}

// hasCardWalkOnWater reports whether any collected card grants walk-on-water.
func (g *MMGame) hasCardWalkOnWater() bool {
	for slot := 0; slot < MaxCardSlots; slot++ {
		if def := cardDef(g.cardCollectionKey(slot)); def != nil && def.CardWalkOnWater {
			return true
		}
	}
	return false
}

// cardItemTooltipRows serves collection views. Their local action replaces
// inventory instructions; a slotted card needs no activation tutorial.
func cardItemTooltipRows(key string, usage ...string) character.CardRows {
	it, err := items.TryCreateItemFromYAML(key)
	if err != nil {
		return nil
	}
	return itemTooltipWithUsageRows(it, nil, nil, false, itemUsage{ReplaceDefaultHints: true, Hints: usage})
}

// firstFreeCardSlot returns the first empty collection slot, or -1 if full.
func (g *MMGame) firstFreeCardSlot() int {
	for i := 0; i < MaxCardSlots; i++ {
		if g.cardCollectionKey(i) == "" {
			return i
		}
	}
	return -1
}

// placeCardFromInventory moves the card at inventory index inv into the first
// free collection slot. Collector-only. Returns false if it isn't a card, the
// index is bad, or the collection is full.
func (g *MMGame) placeCardFromInventory(inv int) bool {
	carried := g.party.CarriedItems()
	if inv < 0 || inv >= len(carried) {
		return false
	}
	key := itemCardKey(carried[inv])
	if key == "" {
		return false
	}
	slot := g.firstFreeCardSlot()
	if slot < 0 {
		return false
	}
	if !g.setCardCollectionSlot(slot, carried[inv]) {
		return false
	}
	g.party.ConsumeCarriedUnitsAt(inv, 1)
	g.recomputeStatBonuses() // fold the card's Speed bonus into the party stats
	return true
}

// removeCardToInventory returns the physical card in slot back to the party
// inventory, preserving its InstanceID for cross-save stash reconciliation.
func (g *MMGame) removeCardToInventory(slot int) bool {
	if slot < 0 || slot >= MaxCardSlots || g.cardCollectionKey(slot) == "" {
		return false
	}
	it := g.cardCollectionItem(slot)
	g.clearCardCollectionSlot(slot)
	if itemCardKey(it) != "" {
		g.party.AddItem(it)
	}
	g.recomputeStatBonuses()
	return true
}

// inventoryCardIndices lists the inventory slots holding collectible cards, in
// order - the left panel of the collector dialog and its click mapping.
func (g *MMGame) inventoryCardIndices() []int {
	var out []int
	carried := g.party.CarriedItems()
	for i := range carried {
		if itemCardKey(carried[i]) != "" {
			out = append(out, i)
		}
	}
	return out
}
