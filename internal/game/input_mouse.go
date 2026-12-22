package game

type queuedClick struct {
	x, y  int
	at    int64
	shift bool // Captured at press, not when a deferred click is dispatched.
}

// leftClickPosition returns the oldest queued left-click position.
// It returns ok=false if there is no click queued.
func (g *MMGame) leftClickPosition() (x, y int, ok bool) {
	if len(g.mouseLeftClicks) == 0 {
		return 0, 0, false
	}
	click := g.mouseLeftClicks[0]
	return click.x, click.y, true
}

// consumeLeftClick consumes the oldest queued left-click (no bounds check).
func (g *MMGame) consumeLeftClick() bool {
	if len(g.mouseLeftClicks) == 0 {
		return false
	}
	click := g.mouseLeftClicks[0]
	g.mouseLeftClicks = g.mouseLeftClicks[1:]
	g.mouseLeftClickX, g.mouseLeftClickY = click.x, click.y
	g.mouseLeftClickAt = click.at
	return true
}

// consumeClickMatching consumes the oldest click accepted by match and records
// its position and timestamp in the destination fields.
func consumeClickMatching(queue *[]queuedClick, dstX, dstY *int, dstAt *int64, match func(queuedClick) bool) (queuedClick, bool) {
	clicks := *queue
	for i, click := range clicks {
		if match(click) {
			*queue = append(clicks[:i], clicks[i+1:]...)
			*dstX, *dstY = click.x, click.y
			*dstAt = click.at
			return click, true
		}
	}
	return queuedClick{}, false
}

// consumeClickIn consumes the oldest click inside the inclusive-exclusive
// bounds [x1,x2) and [y1,y2).
func consumeClickIn(queue *[]queuedClick, dstX, dstY *int, dstAt *int64, x1, y1, x2, y2 int) (queuedClick, bool) {
	return consumeClickMatching(queue, dstX, dstY, dstAt, func(click queuedClick) bool {
		return click.x >= x1 && click.x < x2 && click.y >= y1 && click.y < y2
	})
}

// consumeLeftClickIn consumes the oldest queued left-click inside the bounds.
func (g *MMGame) consumeLeftClickIn(x1, y1, x2, y2 int) bool {
	_, ok := g.takeLeftClickIn(x1, y1, x2, y2)
	return ok
}

func (g *MMGame) takeLeftClickIn(x1, y1, x2, y2 int) (queuedClick, bool) {
	return consumeClickIn(&g.mouseLeftClicks, &g.mouseLeftClickX, &g.mouseLeftClickY, &g.mouseLeftClickAt, x1, y1, x2, y2)
}

// consumeRightClickIn consumes the oldest queued right-click inside the bounds.
func (g *MMGame) consumeRightClickIn(x1, y1, x2, y2 int) bool {
	_, ok := consumeClickIn(&g.mouseRightClicks, &g.mouseRightClickX, &g.mouseRightClickY, &g.mouseRightClickAt, x1, y1, x2, y2)
	return ok
}

// consumeRightClickMatching consumes the oldest queued right-click accepted by
// match while preserving unrelated right-clicks for their context handlers.
func (g *MMGame) consumeRightClickMatching(match func(queuedClick) bool) bool {
	_, ok := consumeClickMatching(&g.mouseRightClicks, &g.mouseRightClickX, &g.mouseRightClickY, &g.mouseRightClickAt, match)
	return ok
}
