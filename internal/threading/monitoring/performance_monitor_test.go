package monitoring

import (
	"runtime"
	"sync"
	"sync/atomic"
	"testing"
	"time"
	"ugataima/internal/threading/core"
	"ugataima/internal/threading/entities"
	"ugataima/internal/threading/rendering"
)

// =============================================================================
// PERFORMANCE MONITOR TESTS (Consolidated)
// =============================================================================

// Percentiles come from the presented-frame interval ring: known intervals in,
// exact order statistics out; empty and reset states report not-ok.
func TestFrameTimePercentiles(t *testing.T) {
	pm := NewPerformanceMonitor()

	if _, _, _, ok := pm.FrameTimePercentilesMs(); ok {
		t.Error("expected ok=false before any presented frame")
	}
	pm.RecordPresentedFrame()
	if _, _, _, ok := pm.FrameTimePercentilesMs(); ok {
		t.Error("expected ok=false after a single draw (no interval yet)")
	}

	// Inject 100 known intervals (1..100 ms) directly into the ring.
	pm.mutex.Lock()
	for i := 0; i < 100; i++ {
		pm.frameTimes[i] = uint64(i+1) * 1e6
	}
	pm.frameTimesLen = 100
	pm.frameTimesIdx = 100 % frameTimeWindow
	pm.mutex.Unlock()

	p50, p95, p99, ok := pm.FrameTimePercentilesMs()
	if !ok {
		t.Fatal("expected ok=true with a filled window")
	}
	if p50 != 50 || p95 != 95 || p99 != 99 {
		t.Errorf("percentiles = %.1f/%.1f/%.1f, want 50/95/99", p50, p95, p99)
	}

	pm.Reset()
	if _, _, _, ok := pm.FrameTimePercentilesMs(); ok {
		t.Error("expected ok=false after Reset")
	}
}

func TestPerformanceMonitorOverlayTimes(t *testing.T) {
	pm := NewPerformanceMonitor()
	pm.raycastTime.Store(125000)
	pm.spriteRenderTime.Store(4500000)
	for i := range frameTimeWindow {
		pm.frameTimes[i] = uint64(frameTimeWindow-i) * 1e6
	}
	pm.frameTimesLen = frameTimeWindow
	stats := pm.GetDetailedStats()
	ray, sprites := pm.RenderTimesMs()
	if ray != 0.125 || sprites != 4.5 || stats["last_raycast_time_ms"] != ray || stats["last_sprite_render_time_ms"] != sprites {
		t.Fatalf("overlay and diagnostics disagree: %v %v, %v", ray, sprites, stats)
	}
	if n := testing.AllocsPerRun(10, func() {
		pm.RenderTimesMs()
		pm.FrameTimePercentilesMs()
	}); n != 0 {
		t.Fatalf("overlay metrics allocated %v objects per frame", n)
	}
	if pm.frameTimes[0] != frameTimeWindow*1e6 {
		t.Error("sorting the snapshot altered the ring")
	}
}

func TestPerformanceMonitorFrameTiming(t *testing.T) {
	pm := NewPerformanceMonitor()

	// Test frame timing
	frameTimer := pm.StartFrame()
	time.Sleep(10 * time.Millisecond) // Simulate some work
	frameTimer.EndFrame()

	// Check that frame count was incremented
	if pm.frameCount.Load() != 1 {
		t.Errorf("Expected frame count to be 1, got %d", pm.frameCount.Load())
	}

	// Check that frame time was recorded
	frameTime := pm.frameTime.Load()
	if frameTime == 0 {
		t.Error("Expected frame time to be recorded")
	}

	// Frame time should be at least 10ms (in nanoseconds)
	minExpectedTime := uint64(10 * time.Millisecond)
	if frameTime < minExpectedTime {
		t.Errorf("Expected frame time to be at least %d ns, got %d ns", minExpectedTime, frameTime)
	}
}

func TestPerformanceMonitorMetrics(t *testing.T) {
	pm := NewPerformanceMonitor()

	// Test game metrics
	pm.UpdateGameMetrics(25, 5, 10)
	if pm.monstersUpdated.Load() != 25 {
		t.Errorf("Expected monsters updated to be 25, got %d", pm.monstersUpdated.Load())
	}

}

func TestPerformanceMonitorConcurrency(t *testing.T) {
	pm := NewPerformanceMonitor()
	done := make(chan bool, 10)

	// Multiple goroutines doing concurrent operations
	for i := 0; i < 5; i++ {
		go func() {
			for j := 0; j < 20; j++ {
				frameTimer := pm.StartFrame()
				time.Sleep(time.Microsecond * 100)
				frameTimer.EndFrame()
				pm.UpdateGameMetrics(uint64(j), 1, 1)
			}
			done <- true
		}()
	}

	// Wait for all goroutines
	for i := 0; i < 5; i++ {
		<-done
	}

	// Verify some work was done
	if pm.frameCount.Load() == 0 {
		t.Error("Expected some frames to be recorded")
	}
	if pm.monstersUpdated.Load() == 0 {
		t.Error("Expected the game metrics to be recorded")
	}
}

// =============================================================================
// WORKER POOL TESTS
// =============================================================================

func TestWorkerPoolCreation(t *testing.T) {
	// Test default creation
	wp := core.NewWorkerPool(0)
	if wp.GetNumWorkers() != runtime.NumCPU() {
		t.Errorf("Expected %d workers (CPU count), got %d", runtime.NumCPU(), wp.GetNumWorkers())
	}

	// Test specific worker count
	wp2 := core.NewWorkerPool(4)
	if wp2.GetNumWorkers() != 4 {
		t.Errorf("Expected 4 workers, got %d", wp2.GetNumWorkers())
	}
}

func TestWorkerPoolConcurrentAccess(t *testing.T) {
	wp := core.NewWorkerPool(4)
	wp.Start()
	defer wp.Stop()

	var counter int64
	numGoroutines := 10
	jobsPerGoroutine := 50

	var wg sync.WaitGroup

	// Multiple goroutines submitting jobs concurrently
	for i := 0; i < numGoroutines; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < jobsPerGoroutine; j++ {
				wp.Submit(func() {
					atomic.AddInt64(&counter, 1)
				})
			}
		}()
	}

	wg.Wait()
	wp.Wait() // Wait for all jobs to complete

	expected := int64(numGoroutines * jobsPerGoroutine)
	if atomic.LoadInt64(&counter) != expected {
		t.Errorf("Expected counter to be %d, got %d", expected, counter)
	}
}

// =============================================================================
// PARALLEL RENDERER TESTS
// =============================================================================

// Mock raycast function for testing
func mockRaycastFunc(rayIndex int) (float64, interface{}) {
	distance := float64(rayIndex) * 1.5
	tileType := "wall"
	return distance, tileType
}

func TestParallelRendererInto(t *testing.T) {
	renderer := rendering.NewParallelRenderer()
	defer renderer.Stop()
	const numRays = 100
	payloads := make([]int, numRays)

	results := renderer.RenderRaycastInto(numRays, func(rayIndex int, result *rendering.RaycastResult) {
		payloads[rayIndex] = rayIndex * 2
		result.Distance = float64(rayIndex) * 1.5
		result.TileType = &payloads[rayIndex]
	})

	if len(results) != numRays {
		t.Fatalf("got %d results, want %d", len(results), numRays)
	}
	for i := range results {
		if results[i].Distance != float64(i)*1.5 {
			t.Fatalf("ray %d distance = %.2f", i, results[i].Distance)
		}
		got, ok := results[i].TileType.(*int)
		if !ok || got != &payloads[i] || *got != i*2 {
			t.Fatalf("ray %d payload = %#v", i, results[i].TileType)
		}
	}
}

func TestParallelRendererReusesJobsAcrossFrames(t *testing.T) {
	renderer := rendering.NewParallelRenderer()
	defer renderer.Stop()
	for frame, n := range []int{1921, 1921, 7, 0, 55, 1921} {
		hits := make([]atomic.Int32, n)
		results := renderer.RenderRaycastInto(n, func(i int, r *rendering.RaycastResult) {
			hits[i].Add(1)
			r.Distance = float64(frame*2000 + i)
		})
		if len(results) != n {
			t.Fatalf("frame %d got %d rays, want %d", frame, len(results), n)
		}
		for i, r := range results {
			if hits[i].Load() != 1 || r.Distance != float64(frame*2000+i) {
				t.Fatalf("frame %d ray %d got %d calls and distance %g", frame, i, hits[i].Load(), r.Distance)
			}
		}
	}
	cast := func(i int, r *rendering.RaycastResult) { r.Distance = float64(-1 - i) }
	if allocs := testing.AllocsPerRun(10, func() { renderer.RenderRaycastInto(1921, cast) }); allocs != 0 {
		t.Fatalf("steady-state ray jobs allocated %g times per frame", allocs)
	}
	renderer.Stop()
	for i, r := range renderer.RenderRaycastInto(1921, func(i int, r *rendering.RaycastResult) {
		r.Distance = float64(i)
	}) {
		if r.Distance != float64(i) {
			t.Fatalf("ray %d did not run inline after shutdown", i)
		}
	}
}

type laneFunc func(int)

func (f laneFunc) RunLane(lane int) { f(lane) }

// Started lanes run beside the caller and JoinLanes waits for all of them. A
// lane's panic reaches the caller there and leaves the renderer usable; a
// second start before the join is refused.
func TestParallelRendererLanesRunBesideTheCaller(t *testing.T) {
	renderer := rendering.NewParallelRenderer()
	defer renderer.Stop()
	fails := func(f func()) (failed bool) {
		defer func() { failed = recover() != nil }()
		f()
		return
	}
	for _, broken := range []bool{true, false} {
		release := make(chan struct{})
		var ran atomic.Int32
		renderer.StartLanes(2, laneFunc(func(lane int) {
			<-release
			if broken && lane == 0 {
				panic("lane")
			}
			ran.Add(1 << lane)
		}))
		// Release the lanes before any verdict: Stop waits for them.
		refused := fails(func() { renderer.StartLanes(1, laneFunc(func(int) {})) })
		close(release)
		joinFailed := fails(renderer.JoinLanes)
		if !refused {
			t.Fatal("lanes started twice")
		}
		if joinFailed != broken {
			t.Fatalf("broken %v: the join did not carry the lane's outcome", broken)
		}
		if want := map[bool]int32{true: 2, false: 3}[broken]; ran.Load() != want {
			t.Fatalf("broken %v: lanes %b done at the join, want %b", broken, ran.Load(), want)
		}
	}
}

func TestParallelRendererConcurrency(t *testing.T) {
	renderer := rendering.NewParallelRenderer()
	defer renderer.Stop()

	var wg sync.WaitGroup
	numConcurrentRenders := 5

	// Multiple concurrent render operations
	for i := 0; i < numConcurrentRenders; i++ {
		wg.Add(1)
		go func(renderID int) {
			defer wg.Done()
			numRays := 50 + renderID*10 // Different ray counts
			results := renderer.RenderRaycastInto(numRays, func(rayIndex int, result *rendering.RaycastResult) {
				result.Distance, result.TileType = mockRaycastFunc(rayIndex)
			})

			if len(results) != numRays {
				t.Errorf("Render %d: expected %d results, got %d", renderID, numRays, len(results))
			}
		}(i)
	}

	wg.Wait()
}

// =============================================================================
// ENTITY UPDATER TESTS
// =============================================================================

// Mock entities for testing
type MockMonster struct {
	id      int
	x, y    float64
	alive   bool
	updated bool
	mu      sync.Mutex
}

func (m *MockMonster) Update() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.updated = true
	time.Sleep(time.Microsecond * 100) // Simulate work
}

func (m *MockMonster) IsAlive() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.alive
}

func (m *MockMonster) GetPosition() (float64, float64) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.x, m.y
}

func (m *MockMonster) SetPosition(x, y float64) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.x, m.y = x, y
}

func (m *MockMonster) IsUpdated() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.updated
}

// ApplyCollisionUpdate is a no-op here - this mock only exercises that
// Update() runs on every monster, not the two-phase collision apply.
func (m *MockMonster) ApplyCollisionUpdate() {}

// A batch updates exactly its living monsters on either side of the pool
// threshold: on the workers (minimum 0) and in the caller's loop (minimum
// above the batch).
func TestEntityUpdaterWithDeadMonsters(t *testing.T) {
	for _, minParallel := range []int{0, 100} {
		updater := entities.NewEntityUpdater(minParallel)
		monsters := make([]entities.MonsterUpdateInterface, 6)
		for i := range monsters {
			monsters[i] = &MockMonster{
				id:    i,
				x:     float64(i),
				y:     float64(i * 2),
				alive: i%2 == 0, // Every other monster is alive
			}
		}

		updater.UpdateMonstersParallel(monsters)

		for i, monster := range monsters {
			mockMonster := monster.(*MockMonster)
			if mockMonster.IsAlive() != mockMonster.IsUpdated() {
				t.Errorf("minimum %d, monster %d: alive=%v updated=%v", minParallel, i, mockMonster.IsAlive(), mockMonster.IsUpdated())
			}
		}
		updater.Stop()
	}
}

// =============================================================================
// BENCHMARK TESTS (Consolidated)
// =============================================================================

func BenchmarkWorkerPoolSubmit(b *testing.B) {
	wp := core.NewWorkerPool(4)
	wp.Start()
	defer wp.Stop()

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		wp.Submit(func() {
			// Minimal work
		})
	}
	wp.Wait()
}

func BenchmarkPerformanceMonitorFrameTiming(b *testing.B) {
	pm := NewPerformanceMonitor()

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		frameTimer := pm.StartFrame()
		frameTimer.EndFrame()
	}
}

func BenchmarkParallelRenderer(b *testing.B) {
	renderer := rendering.NewParallelRenderer()

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		renderer.RenderRaycastInto(100, func(rayIndex int, result *rendering.RaycastResult) {
			result.Distance, result.TileType = mockRaycastFunc(rayIndex)
		})
	}
}
