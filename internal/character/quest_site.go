package character

import (
	"cmp"
	"slices"
)

// QuestSite is a place where the party can disturb an authored group, or
// find the means to do so. Phase packs and summons have no site.
type QuestSite struct {
	BurnSeconds  float64  `yaml:"burn_seconds,omitempty"`
	Kind         string   `yaml:"kind"`
	Quest        string   `yaml:"quest"`
	GroupSize    int      `yaml:"group_size,omitempty"`
	Item         string   `yaml:"item,omitempty"`
	Price        int      `yaml:"price,omitempty"`
	RespawnDays  int      `yaml:"respawn_days,omitempty"`
	Reach        float64  `yaml:"reach_tiles,omitempty"`
	Perched      string   `yaml:"perched,omitempty"`
	Effect       string   `yaml:"effect,omitempty"`
	Height       float64  `yaml:"height_tiles,omitempty"`
	Variants     []string `yaml:"variants,omitempty"`
	Dew          bool     `yaml:"dew,omitempty"`
	Guard        string   `yaml:"guard,omitempty"`
	Illustration string   `yaml:"illustration,omitempty"`
	Quote        string   `yaml:"quote,omitempty"`
	Request      string   `yaml:"request,omitempty"`
	Accept       string   `yaml:"accept,omitempty"`
	Refusal      string   `yaml:"refusal,omitempty"`
	Missing      string   `yaml:"missing,omitempty"`
	Response     string   `yaml:"response,omitempty"`
	// The words once the hunt is done; an empty one keeps the words above.
	AfterQuote    string `yaml:"after_quote,omitempty"`
	AfterRequest  string `yaml:"after_request,omitempty"`
	AfterResponse string `yaml:"after_response,omitempty"`
	Blocked       string `yaml:"blocked,omitempty"`
}

const (
	SitePond     = "bargain"
	SiteVine     = "gather"
	SiteDisguise = "disguise"
	SitePerch    = "challenge"
	SiteWeb      = "barrier"
	SiteDrape    = "drape"
)

// Picture is a site's own sprite or one of its alternates, by PictureIndex.
func (s *QuestSite) Picture(primary string, index int) string {
	if s != nil && len(s.Variants) != 0 {
		if i := index % (1 + len(s.Variants)); i > 0 {
			return s.Variants[i-1]
		}
	}
	return primary
}

// PictureIndex numbers the picture of a barrier's web at (x, y): it changes from
// passage to passage, in map order, since webs side by side join only in one
// picture. cells are all placements of the object, in the map's own tiles, so
// that stitching or turning a region cannot change the art.
func (s *QuestSite) PictureIndex(cells [][2]int, x, y int) int {
	if s == nil || len(s.Variants) == 0 {
		return 0
	}
	left := slices.SortedFunc(slices.Values(cells), func(a, b [2]int) int { return cmp.Or(cmp.Compare(a[1], b[1]), cmp.Compare(a[0], b[0])) })
	for passage := 0; len(left) > 0; passage++ {
		for reach := [][2]int{left[0]}; len(reach) > 0; reach = reach[1:] {
			c := reach[0]
			if c == [2]int{x, y} {
				return passage
			}
			for _, next := range [][2]int{c, {c[0] + 1, c[1]}, {c[0] - 1, c[1]}, {c[0], c[1] + 1}, {c[0], c[1] - 1}} {
				if i := slices.Index(left, next); i >= 0 {
					left = slices.Delete(left, i, i+1)
					if next != c {
						reach = append(reach, next)
					}
				}
			}
		}
	}
	return 0
}

// SiteCapacity counts the separate positions on the model or rock.
func SiteCapacity(kind string) int {
	switch kind {
	case SitePond:
		return 3
	case SitePerch:
		return 2
	case SiteDisguise:
		return 1
	}
	return 0
}

func (n *NPCData) siteSeats() int {
	if n.Site == nil {
		return 0
	}
	return n.Site.GroupSize
}

// AfterHunt is the site as it speaks once its hunt is done.
func (s QuestSite) AfterHunt() *QuestSite {
	s.Quote, s.Request, s.Response = cmp.Or(s.AfterQuote, s.Quote), cmp.Or(s.AfterRequest, s.Request), cmp.Or(s.AfterResponse, s.Response)
	return &s
}

// SeatSite shows how many of the group are on the site: fewer than its size
// when an old save had already lost some.
func (npc *NPC) SeatSite(count int) {
	npc.SiteSeats = count
	if npc.Site.Kind == SitePond && npc.PropModel != nil {
		npc.PropModel.Dishes = count // this placement's own copy, see SitePropModel
	}
}

// SitePropModel gives the editor and game the same geometry without
// changing the definition shared by every placement.
func (n *NPCData) SitePropModel() *NPCPropModel {
	if n.PropModel == nil || n.Site == nil || n.Site.Kind != SitePond {
		return n.PropModel
	}
	model := *n.PropModel
	model.Dishes = n.Site.GroupSize
	return &model
}
