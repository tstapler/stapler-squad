package repopath

// ProbeForTest runs safeProbe, the panic-recovering probe wrapper.
func (e *WorktreeEnricher) ProbeForTest(path string) (*WorktreeInfo, error) { return e.safeProbe(path) }

// QueueProcessedForTest returns how many probe tasks the worker pool finished.
func (e *WorktreeEnricher) QueueProcessedForTest() int64 { return int64(e.queue.Stats().Processed) }

// QueuePendingForTest returns how many probe tasks are waiting.
func (e *WorktreeEnricher) QueuePendingForTest() int { return e.queue.Pending() }

// ResultCountForTest returns the number of cached results.
func (e *WorktreeEnricher) ResultCountForTest() int {
	e.mu.Lock()
	defer e.mu.Unlock()
	return len(e.results)
}
