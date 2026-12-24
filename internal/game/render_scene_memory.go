package game

// sceneMemory is what the renderer holds about tiles and tokens from one frame
// to the next, for one scene: a placement of the party (MMGame.sceneCuts)
// empties it, a pause does not, and what no draw has touched for
// sceneMemoryFrames is dropped.
type sceneMemory[K comparable, V any] struct {
	held  map[K]sceneHeld[V]
	cuts  uint64
	swept int64
}

type sceneHeld[V any] struct {
	value V
	seen  int64 // frameCount of the last draw
}

// sceneMemoryFrames is how long an undrawn entry is kept.
const sceneMemoryFrames = 600

// crossUnseen: an entry idle this long missed what happened to its cross -
// it was past the last band or out of view for longer than a turn of its art
// lasts (cross_flip_seconds, at least a tick), and the camera may have
// crossed its line or come round it meanwhile.
func crossUnseen(g *MMGame, idle int64) bool {
	return idle > int64(max(1, g.framesForSeconds(g.config.Graphics.Standee.CrossFlipSeconds)))
}

func (m *sceneMemory[K, V]) scene(g *MMGame) {
	if m.held == nil || g.sceneCuts != m.cuts {
		m.held, m.cuts = map[K]sceneHeld[V]{}, g.sceneCuts
	}
}

// get returns what is held under key and idle, the world frames since it was
// last put.
func (m *sceneMemory[K, V]) get(g *MMGame, key K) (value V, idle int64, known bool) {
	m.scene(g)
	entry, known := m.held[key]
	return entry.value, g.frameCount - entry.seen, known
}

func (m *sceneMemory[K, V]) put(g *MMGame, key K, value V) {
	m.scene(g)
	frame := g.frameCount
	m.held[key] = sceneHeld[V]{value, frame}
	if frame-m.swept >= sceneMemoryFrames || frame < m.swept {
		m.swept = frame
		for k, old := range m.held {
			if frame-old.seen >= sceneMemoryFrames || old.seen > frame {
				delete(m.held, k)
			}
		}
	}
}
