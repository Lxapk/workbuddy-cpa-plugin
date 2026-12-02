package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

// usageStore persists the call counters and the daily/hourly trends.
//
// # Why this exists
//
// The counters used to live in memory only. Every plugin restart reset them, so
// the 3-day and 7-day windows the panel offers could never show more than "since
// the last restart" — on a deployment that restarts when CPA is updated, that is
// usually a few minutes, which reads as "the trend does not work".
//
// Design notes
//
//   - One small JSON file. This is a counters snapshot, not a log: the ring of
//     individual call records is deliberately NOT persisted (it would grow without
//     bound and it is only ever read as "the newest N").
//   - Writes are debounced. A busy provider answers many calls a second; rewriting
//     the file per call would be pointless IO. The in-memory figures stay exact;
//     the file catches up shortly after.
//   - Retention is enforced on both write and load, so a file written by an older
//     build (with a longer window) is trimmed rather than trusted.
//   - Clearing deletes the file instead of writing an empty one. An empty file and
//     a missing file mean the same thing, and leaving zeroed files around only
//     invites the question "why is there still a file after I cleared it".
type usageStore struct {
	path string

	mu      sync.Mutex
	pending bool
	stop    chan struct{}
	stopped bool
	// generation invalidates an already-queued save. Clearing bumps it, so a
	// debounce timer that fires just after a clear does not write the (now
	// zeroed) counters back to disk — that would resurrect exactly the file the
	// clear was meant to delete, and the operator would see it come back.
	generation uint64
}

// persistedUsage is the on-disk shape. Versioned so a future change can migrate
// rather than guess.
type persistedUsage struct {
	Version     int           `json:"version"`
	SavedAt     time.Time     `json:"saved_at"`
	TotalCalls  int64         `json:"total_calls"`
	TotalFailed int64         `json:"total_failed"`
	TotalPrompt int64         `json:"total_prompt_tokens"`
	TotalCompl  int64         `json:"total_completion_tokens"`
	TodayCalls  int64         `json:"today_calls"`
	TodayDate   string        `json:"today_date"`
	Daily       []usageBucket `json:"daily,omitempty"`
	Hourly      []usageBucket `json:"hourly,omitempty"`
}

const (
	usageFileName    = "usage.json"
	usageFileVersion = 1
	// usageSaveDelay batches writes; the in-memory figures are always current.
	usageSaveDelay = 3 * time.Second
)

// newUsageStore returns a store rooted at the plugin state directory.
func newUsageStore() *usageStore {
	return &usageStore{
		path: filepath.Join(pluginStateDir(), usageFileName),
		stop: make(chan struct{}),
	}
}

// scheduleSave marks the snapshot dirty and starts the debounce timer if needed.
func (u *usageStore) scheduleSave(snapshot func() persistedUsage) {
	if u == nil {
		return
	}
	u.mu.Lock()
	if u.stopped {
		u.mu.Unlock()
		return
	}
	if u.pending {
		// A save is already queued and will pick up the newest figures.
		u.mu.Unlock()
		return
	}
	u.pending = true
	// Capture the generation that queued this save. Anything that invalidates the
	// pending snapshot (a clear) bumps it.
	queued := u.generation
	u.mu.Unlock()

	go func() {
		select {
		case <-time.After(usageSaveDelay):
		case <-u.stop:
			return
		}
		u.mu.Lock()
		u.pending = false
		stopped := u.stopped
		// A clear landed while this timer was waiting: writing now would put the
		// zeroed counters back on disk immediately after the operator asked for
		// them to be deleted.
		stale := u.generation != queued
		u.mu.Unlock()
		if stopped || stale {
			return
		}
		_ = u.write(snapshot())
	}()
}

// write persists one snapshot atomically. Failures are swallowed on purpose: a
// counters file that cannot be written must not break request handling, and the
// next save will try again.
func (u *usageStore) write(doc persistedUsage) error {
	doc.Version = usageFileVersion
	doc.SavedAt = time.Now().UTC()
	doc.Daily = trimBuckets(doc.Daily, dailyUsageKept)
	doc.Hourly = trimBuckets(doc.Hourly, hourlyUsageKept)

	raw, errMarshal := json.Marshal(doc)
	if errMarshal != nil {
		return errMarshal
	}
	dir := filepath.Dir(u.path)
	if errMkdir := os.MkdirAll(dir, 0o755); errMkdir != nil {
		return errMkdir
	}
	// Write-then-rename: a crash mid-write leaves the previous file intact rather
	// than a truncated one that fails to parse on the next boot.
	tmp := u.path + ".tmp"
	if errWrite := os.WriteFile(tmp, raw, 0o644); errWrite != nil {
		return errWrite
	}
	return os.Rename(tmp, u.path)
}

// saveNow flushes immediately. Used at shutdown, where the debounce timer would
// otherwise never fire.
func (u *usageStore) saveNow(snapshot func() persistedUsage) {
	if u == nil {
		return
	}
	u.mu.Lock()
	u.stopped = true
	u.pending = false
	u.mu.Unlock()
	close(u.stop)
	_ = u.write(snapshot())
}

// load reads the persisted counters. A missing or unreadable file is not an
// error: it just means "no history yet".
func (u *usageStore) load() (persistedUsage, bool) {
	if u == nil {
		return persistedUsage{}, false
	}
	raw, errRead := os.ReadFile(u.path)
	if errRead != nil {
		return persistedUsage{}, false
	}
	var doc persistedUsage
	if errUnmarshal := json.Unmarshal(raw, &doc); errUnmarshal != nil {
		// A corrupt file is discarded rather than half-honoured: partially applied
		// counters would be worse than starting clean.
		return persistedUsage{}, false
	}
	if doc.Version != usageFileVersion {
		return persistedUsage{}, false
	}
	doc.Daily = trimBuckets(doc.Daily, dailyUsageKept)
	doc.Hourly = trimBuckets(doc.Hourly, hourlyUsageKept)
	return doc, true
}

// delete removes the persisted file. Called by the panel's "clear" actions so a
// clear really clears — an in-memory reset alone would be undone by the next
// restart, and leftover files would accumulate in the state directory.
func (u *usageStore) delete() {
	if u == nil {
		return
	}
	u.mu.Lock()
	// Invalidate any save that is already queued. Without this, a debounce timer
	// that fires just after the clear would write the freshly zeroed counters
	// straight back to disk — the file the operator just deleted would reappear.
	u.generation++
	u.pending = false
	u.mu.Unlock()

	_ = os.Remove(u.path)
	// A stale temp file from an interrupted write is also ours to clean up.
	_ = os.Remove(u.path + ".tmp")
}

// trimBuckets keeps the newest n buckets by their date key.
//
// Applied on both write and load: retention is a property of the current build,
// so a file written when the window was longer must be trimmed rather than
// trusted to match today's setting.
func trimBuckets(buckets []usageBucket, keep int) []usageBucket {
	if keep <= 0 || len(buckets) <= keep {
		return buckets
	}
	sorted := make([]usageBucket, len(buckets))
	copy(sorted, buckets)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].Date < sorted[j].Date })
	return append([]usageBucket(nil), sorted[len(sorted)-keep:]...)
}

// pruneBucketsByAge drops buckets whose date key is older than the retention
// window, expressed in days. This is what makes log_retention_days real: the
// setting used to be read nowhere, so the trend length was fixed at compile time.
func pruneBucketsByAge(buckets []usageBucket, days int, now time.Time) []usageBucket {
	if days <= 0 || len(buckets) == 0 {
		return buckets
	}
	cutoff := now.AddDate(0, 0, -days).Format("2006-01-02")
	out := buckets[:0]
	for _, bucket := range buckets {
		// The key is either "2006-01-02" or "2006-01-02 15"; the date part decides.
		day := bucket.Date
		if idx := strings.IndexByte(day, ' '); idx > 0 {
			day = day[:idx]
		}
		if day >= cutoff {
			out = append(out, bucket)
		}
	}
	return out
}
