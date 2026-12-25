package game

import (
	"ugataima/internal/world"
)

// refreshScheduledMerchantStocks refills merchants whose configured cadence
// divides the current calendar week. It runs only when a week boundary occurs.
func (g *MMGame) refreshScheduledMerchantStocks() {
	if g.calendarWeek <= 1 || world.GlobalWorldManager == nil {
		return
	}
	world.GlobalWorldManager.EachWorld(func(_ string, w *world.World3D) {
		for _, npc := range w.NPCs {
			if npc == nil {
				continue
			}
			if weeks := npc.RestockWeeks(); weeks > 0 && nextMerchantRestockWeek(g.calendarWeek-1, weeks) == g.calendarWeek {
				npc.Restock()
			}
		}
	})
}

// Restocks happen at the first week after each complete authored cadence.
// The ledger and the dawn scheduler use this same calendar boundary.
func nextMerchantRestockWeek(week, cadence int) int {
	if cadence <= 0 {
		return 0
	}
	return ((max(1, week)-1)/cadence+1)*cadence + 1
}
