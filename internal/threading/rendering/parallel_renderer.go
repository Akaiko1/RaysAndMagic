package rendering

import (
	"sync"

	"ugataima/internal/mathutil"
	"ugataima/internal/threading/core"
)

// ParallelRenderer handles multi-threaded rendering operations
type ParallelRenderer struct {
	workerPool *core.WorkerPool
	// results is reused across frames (callers consume it before the next
	// RenderRaycastInto call). The jobs depend only on the ray count and
	// worker count. The callback belongs to the current frame.
	mu      sync.Mutex
	results []RaycastResult
	jobs    []func()
	cast    func(int, *RaycastResult)
	// laneJobs[i] runs lane i of the lanes started last.
	laneJobs []func()
	lanes    LaneWork
}

// LaneWork is per-frame work split into independent lanes. A pointer
// receiver passes through StartLanes without allocating.
type LaneWork interface{ RunLane(lane int) }

// RaycastResult holds the result of a raycast operation
type RaycastResult struct {
	Distance float64
	TileType interface{} // Will be world.TileType3D from game package
}

// NewParallelRenderer creates a new parallel renderer
func NewParallelRenderer() *ParallelRenderer {
	return &ParallelRenderer{
		workerPool: core.CreateDefaultWorkerPool(),
	}
}

// RenderRaycastInto runs raycastFunc in parallel and lets it fill the reused
// result slot directly. Hot renderers should prefer this form when TileType
// carries a pointer to caller-owned typed storage: it avoids boxing a value into
// an interface for every ray while keeping this package independent of the
// game's concrete hit type.
func (pr *ParallelRenderer) RenderRaycastInto(numRays int, raycastFunc func(int, *RaycastResult)) []RaycastResult {
	pr.mu.Lock()
	defer pr.mu.Unlock()

	if len(pr.results) != numRays {
		pr.resize(numRays)
	}
	if len(pr.jobs) == 0 {
		for i := range pr.results {
			raycastFunc(i, &pr.results[i])
		}
		return pr.results
	}

	// Submit publishes cast to the workers. Wait joins all jobs before the
	// callback is released, including when a worker panic is propagated.
	pr.cast = raycastFunc
	defer func() { pr.cast = nil }()
	pr.runJobs(pr.jobs)
	return pr.results
}

// runJobs runs jobs on the pool and returns when all are done. Call it with
// mu held.
func (pr *ParallelRenderer) runJobs(jobs []func()) {
	pr.submit(jobs)
	// The pool is this renderer's own and mu admits one caller: Wait covers
	// these jobs, with any lanes still running, and raises a failed job's
	// panic here.
	pr.workerPool.Wait()
}

func (pr *ParallelRenderer) submit(jobs []func()) {
	for _, job := range jobs {
		// Refused (pool stopped, post-shutdown render): run inline, so no
		// batch is ever dropped.
		if !pr.workerPool.Submit(job) {
			job()
		}
	}
}

func (pr *ParallelRenderer) resize(n int) {
	if cap(pr.results) < n {
		pr.results = make([]RaycastResult, n)
	}
	pr.results = pr.results[:n]
	pr.jobs = pr.jobs[:0]
	if n <= 8 {
		return
	}
	// Two chunks per worker let short wall rays finish ahead of long
	// sightlines without scheduling a job per 32 columns at high resolutions.
	size := max(4, mathutil.CeilDiv(n, 2*pr.workerPool.GetNumWorkers()))
	for start := 0; start < n; start += size {
		end := min(start+size, n)
		pr.jobs = append(pr.jobs, func() {
			cast := pr.cast
			for i := start; i < end; i++ {
				cast(i, &pr.results[i])
			}
		})
	}
}

// RunLanes runs work.RunLane(i) for every lane on the pool and returns when
// all are done.
func (pr *ParallelRenderer) RunLanes(lanes int, work LaneWork) {
	pr.StartLanes(lanes, work)
	pr.JoinLanes()
}

// StartLanes starts work.RunLane(i) for every lane and returns at once. The
// caller keeps what the lanes read unchanged until JoinLanes returns, and
// joins them before it starts others. Like the ray jobs, the lane jobs
// persist across frames.
func (pr *ParallelRenderer) StartLanes(lanes int, work LaneWork) {
	pr.mu.Lock()
	defer pr.mu.Unlock()
	if pr.lanes != nil {
		panic("rendering: lanes started before the last ones were joined")
	}
	for i := len(pr.laneJobs); i < lanes; i++ {
		pr.laneJobs = append(pr.laneJobs, func() { pr.lanes.RunLane(i) })
	}
	pr.lanes = work
	pr.submit(pr.laneJobs[:lanes])
}

// JoinLanes returns when the lanes started last are done, and raises the
// panic of one that failed.
func (pr *ParallelRenderer) JoinLanes() {
	pr.mu.Lock()
	defer pr.mu.Unlock()
	defer func() { pr.lanes = nil }()
	pr.workerPool.Wait()
}

// Stop shuts down the parallel renderer
func (pr *ParallelRenderer) Stop() {
	pr.workerPool.Stop()
}
