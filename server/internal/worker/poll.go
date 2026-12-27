package worker

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/rivertype"

	"github.com/eliottraguin/area/server/internal/engine"
	"github.com/eliottraguin/area/server/internal/hooks"
)

type scanArgs struct{}

func (scanArgs) Kind() string { return "scan_triggers" }

type pollArgs struct {
	WorkflowID string `json:"workflow_id"`
}

func (pollArgs) Kind() string { return "poll_trigger" }

type polling struct {
	events  *hooks.Service
	pollers hooks.Pollers
}

type scanWorker struct {
	river.WorkerDefaults[scanArgs]
	polling
}
type pollWorker struct {
	river.WorkerDefaults[pollArgs]
	polling
}

func registerPolling(config *river.Config, events *hooks.Service, pollers hooks.Pollers) {
	p := polling{events, pollers}
	river.AddWorker(config.Workers, &scanWorker{polling: p})
	river.AddWorker(config.Workers, &pollWorker{polling: p})
	for source := range pollers {
		config.Queues[source.Queue()] = river.QueueConfig{MaxWorkers: 3}
	}
	// Drain polling jobs created by the previous release. Future scans enqueue
	// into capability-specific queues.
	if len(pollers) != 0 {
		config.Queues["polling"] = river.QueueConfig{MaxWorkers: 3}
	}
	config.PeriodicJobs = append(config.PeriodicJobs, river.NewPeriodicJob(river.PeriodicInterval(time.Minute),
		func() (river.JobArgs, *river.InsertOpts) {
			return scanArgs{}, &river.InsertOpts{MaxAttempts: 1}
		}, &river.PeriodicJobOpts{RunOnStart: true}))
}

func (w *scanWorker) Work(ctx context.Context, _ *river.Job[scanArgs]) error {
	targets, err := w.events.PollTargets(ctx)
	if err != nil {
		return errors.New("list active polling triggers")
	}
	if len(targets) == 0 {
		return nil
	}
	// A page retry or a slow provider must not start another poll for the same workflow.
	opts := river.InsertOpts{MaxAttempts: 3, UniqueOpts: river.UniqueOpts{
		ByArgs: true, ByState: []rivertype.JobState{rivertype.JobStateAvailable, rivertype.JobStatePending,
			rivertype.JobStateRunning, rivertype.JobStateRetryable, rivertype.JobStateScheduled},
	}}
	jobs := make([]river.InsertManyParams, 0, len(targets))
	for _, target := range targets {
		options := opts
		options.Queue = target.Source.Queue()
		jobs = append(jobs, river.InsertManyParams{Args: pollArgs{target.WorkflowID}, InsertOpts: &options})
	}
	_, err = river.ClientFromContext[pgx.Tx](ctx).InsertMany(ctx, jobs)
	if err != nil {
		return errors.New("enqueue trigger polls")
	}
	return nil
}

func (w *pollWorker) Work(ctx context.Context, job *river.Job[pollArgs]) error {
	more, err := w.events.Poll(ctx, job.Args.WorkflowID, w.pollers)
	if err != nil {
		var deferred *hooks.PollDeferred
		if errors.As(err, &deferred) {
			return river.JobSnooze(deferred.Delay)
		}
		var failure *engine.NodeError
		if errors.As(err, &failure) {
			if failure.RetryAfter > 0 {
				return river.JobSnooze(failure.RetryAfter)
			}
			if failure.Permanent {
				return nil
			}
		}
		// River persists errors. Do not copy provider payloads or database details.
		var safe interface{ SafePollError() string }
		if errors.As(err, &safe) {
			return errors.New(safe.SafePollError())
		}
		return errors.New("trigger poll failed")
	}
	if more {
		return river.JobSnooze(time.Second)
	}
	return nil
}
