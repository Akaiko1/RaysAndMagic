package game

// crossMemory is what the renderer holds about crossed tiles from one frame
// to the next, for one scene: a placement of the party (MMGame.sceneCuts)
// empties it, a pause does not, and what no draw has touched for
// crossMemoryFrames is dropped.
type crossMemory[K comparable, V any] struct {
	held  map[K]crossHeld[V]
	cuts  uint64
	swept int64
}

type crossHeld[V any] struct {
	value V
	seen  int64 // frameCount of the last draw
}

// crossMemoryFrames is how long an undrawn entry is kept.
const crossMemoryFrames = 600

// crossUnseen: an entry idle this long missed what happened to its cross -
// it was past the last band or out of view for longer than a turn of its art
// lasts (cross_flip_seconds, at least a tick), and the camera may have
// crossed its line or come round it meanwhile.
func crossUnseen(g *MMGame, idle int64) bool {
	return idle > int64(max(1, g.framesForSeconds(g.config.Graphics.Standee.CrossFlipSeconds)))
}

func (m *crossMemory[K, V]) scene(g *MMGame) {
	if m.held == nil || g.sceneCuts != m.cuts {
		m.held, m.cuts = map[K]crossHeld[V]{}, g.sceneCuts
	}
}

// get returns what is held under key and idle, the world frames since it was
// last put.
func (m *crossMemory[K, V]) get(g *MMGame, key K) (value V, idle int64, known bool) {
	m.scene(g)
	entry, known := m.held[key]
	return entry.value, g.frameCount - entry.seen, known
}

func (m *crossMemory[K, V]) put(g *MMGame, key K, value V) {
	m.scene(g)
	frame := g.frameCount
	m.held[key] = crossHeld[V]{value, frame}
	if frame-m.swept >= crossMemoryFrames || frame < m.swept {
		m.swept = frame
		for k, old := range m.held {
			if frame-old.seen >= crossMemoryFrames || old.seen > frame {
				delete(m.held, k)
			}
		}
	}
}
