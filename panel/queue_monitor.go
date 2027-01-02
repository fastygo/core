package panel

import (
	"strings"
	"time"
)

// QueueJob represents a running or delayed job visible in the queue monitor.
type QueueJob struct {
	ID        string    `json:"id"`
	Dataset   string    `json:"dataset"`
	Kind      string    `json:"kind"`
	State     string    `json:"state"` // "running" or "delayed"
	StartedAt time.Time `json:"startedAt,omitempty"`
	RunAt     time.Time `json:"runAt,omitempty"`
}

// ScheduledRun records one execution of a scheduled task for the queue monitor and health checks.
type ScheduledRun struct {
	Name       string    `json:"name"`
	Status     string    `json:"status"` // "ok" or "fail"
	Detail     string    `json:"detail,omitempty"`
	RanAt      time.Time `json:"ranAt"`
	DurationMs int64     `json:"durationMs"`
}

// TrackRunningJob marks a job as running in the queue monitor and returns a done callback.
func (p *Panel) TrackRunningJob(id, dataset, kind string) func() {
	p.mu.Lock()
	if p.runningJobs == nil {
		p.runningJobs = map[string]QueueJob{}
	}
	p.runningJobs[id] = QueueJob{ID: id, Dataset: dataset, Kind: kind, State: "running", StartedAt: time.Now().UTC()}
	p.mu.Unlock()
	return func() {
		p.mu.Lock()
		delete(p.runningJobs, id)
		p.mu.Unlock()
	}
}

// ScheduleDelayedJob registers a delayed job for visibility in the queue monitor.
func (p *Panel) ScheduleDelayedJob(id, dataset, kind string, runAt time.Time) {
	p.mu.Lock()
	if p.delayedJobs == nil {
		p.delayedJobs = map[string]QueueJob{}
	}
	p.delayedJobs[id] = QueueJob{ID: id, Dataset: dataset, Kind: kind, State: "delayed", RunAt: runAt.UTC()}
	p.mu.Unlock()
}

// RemoveDelayedJob removes a delayed job from the queue monitor.
func (p *Panel) RemoveDelayedJob(id string) {
	p.mu.Lock()
	delete(p.delayedJobs, id)
	p.mu.Unlock()
}

// RecordScheduledRun appends an entry to the scheduler history (capped at 100 entries).
func (p *Panel) RecordScheduledRun(name, status, detail string, dur time.Duration) {
	p.mu.Lock()
	p.schedulerRuns = append(p.schedulerRuns, ScheduledRun{
		Name:       name,
		Status:     status,
		Detail:     detail,
		RanAt:      time.Now().UTC(),
		DurationMs: dur.Milliseconds(),
	})
	if len(p.schedulerRuns) > 100 {
		p.schedulerRuns = p.schedulerRuns[len(p.schedulerRuns)-100:]
	}
	p.mu.Unlock()
}

func (p *Panel) queueSnapshot() (running, delayed []QueueJob, runs []ScheduledRun, dismissed map[string]bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	running = make([]QueueJob, 0, len(p.runningJobs))
	for _, j := range p.runningJobs {
		running = append(running, j)
	}
	delayed = make([]QueueJob, 0, len(p.delayedJobs))
	for _, j := range p.delayedJobs {
		delayed = append(delayed, j)
	}
	runs = append([]ScheduledRun(nil), p.schedulerRuns...)
	dismissed = make(map[string]bool, len(p.dismissedDead))
	for k, v := range p.dismissedDead {
		dismissed[k] = v
	}
	return running, delayed, runs, dismissed
}

// pruneDismissedDead drops dismissals for jobs that are no longer dead, so the
// in-memory set cannot grow without bound.
func (p *Panel) pruneDismissedDead(live, checked map[string]bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	for key := range p.dismissedDead {
		ds, _, _ := strings.Cut(key, "/")
		if checked[ds] && !live[key] {
			delete(p.dismissedDead, key)
		}
	}
}
