package game

// crossMemory is what the renderer holds about crossed tiles from one frame
// to the next, for one scene: a load or a teleport (cameraPresentation.epoch)
// empties it, and what no draw has touched for crossMemoryFrames is dropped.
type crossMemory[K comparable, V any] struct {
	held  map[K]crossHeld[V]
	epoch uint64
	swept int64
}

type crossHeld[V any] struct {
	value V
	seen  int64 // frameCount of the last draw
}

// crossMemoryFrames is how long an undrawn entry is kept.
const crossMemoryFrames = 600

func (m *crossMemory[K, V]) scene(g *MMGame) {
	if epoch := g.cameraPresentation.epoch; m.held == nil || epoch != m.epoch {
		// A load or a teleport is a new scene: nothing carries over.
		m.held, m.epoch = map[K]crossHeld[V]{}, epoch
	}
}

func (m *crossMemory[K, V]) get(g *MMGame, key K) (V, bool) {
	m.scene(g)
	entry, known := m.held[key]
	return entry.value, known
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
