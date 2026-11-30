package main

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/riverdriver/riverpgxv5"
)

// Queue is the boundary between the request that triggers a run and the code that executes it.
type Queue interface {
	// Accept records a new run and schedules it. It returns once the run is durably accepted
	// (or merely in memory, for the in-process queue).
	Accept(ctx context.Context) (int64, error)
	// Work executes runs with `concurrency` parallel slots until ctx is cancelled.
	Work(ctx context.Context, concurrency int) error
	Close()
}

func newQueue(ctx context.Context, kind string, pool *pgxpool.Pool, eng *Engine) (Queue, error) {
	switch kind {
	case "inproc":
		return &inprocQueue{pool: pool, eng: eng, ch: make(chan int64, 1<<16)}, nil
	case "river":
		return newRiverQueue(pool, eng)
	case "nats":
		return newNatsQueue(ctx, pool, eng)
	}
	return nil, fmt.Errorf("unknown queue %q", kind)
}

// ---- In-process: a Go channel inside the monolith. No extra component, nothing survives a crash.

type inprocQueue struct {
	pool *pgxpool.Pool
	eng  *Engine
	ch   chan int64
}

func (q *inprocQueue) Accept(ctx context.Context) (int64, error) {
	var id int64
	if err := q.pool.QueryRow(ctx, `INSERT INTO runs DEFAULT VALUES RETURNING id`).Scan(&id); err != nil {
		return 0, err
	}
	q.ch <- id
	return id, nil
}

func (q *inprocQueue) Work(ctx context.Context, concurrency int) error {
	var wg sync.WaitGroup
	for range concurrency {
		wg.Go(func() {
			for {
				select {
				case id := <-q.ch:
					_ = q.eng.Execute(ctx, id)
				case <-ctx.Done():
					return
				}
			}
		})
	}
	wg.Wait()
	return nil
}

func (q *inprocQueue) Close() {}

// ---- River: a job queue stored in PostgreSQL. The job is inserted in the same transaction as the
// run, so a run is never accepted without its job (no dual write).

type runArgs struct {
	RunID int64 `json:"run_id"`
}

func (runArgs) Kind() string { return "workflow_run" }

type runWorker struct {
	river.WorkerDefaults[runArgs]
	eng *Engine
}

func (w *runWorker) Work(ctx context.Context, job *river.Job[runArgs]) error {
	return w.eng.Execute(ctx, job.Args.RunID)
}

// Recovery settings of the POC. JobTimeout bounds one run; a job still `running` after
// RescueStuckJobsAfter (its worker died) is retried by the leader's rescuer.
const (
	riverJobTimeout   = 3 * time.Second
	riverRescueAfter  = 5 * time.Second
	natsAckWait       = 5 * time.Second
	natsStream        = "RUNS"
	natsSubject       = "runs.new"
	natsConsumerName  = "workers"
	natsPublishTimout = 2 * time.Second
)

type riverQueue struct {
	pool *pgxpool.Pool
	eng  *Engine
	ins  *river.Client[pgx.Tx]
}

func newRiverQueue(pool *pgxpool.Pool, eng *Engine) (*riverQueue, error) {
	// Insert-only client: no queues, no workers. The API process uses it.
	ins, err := river.NewClient(riverpgxv5.New(pool), &river.Config{})
	if err != nil {
		return nil, err
	}
	return &riverQueue{pool: pool, eng: eng, ins: ins}, nil
}

func (q *riverQueue) Accept(ctx context.Context) (int64, error) {
	tx, err := q.pool.Begin(ctx)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback(ctx)
	var id int64
	if err := tx.QueryRow(ctx, `INSERT INTO runs DEFAULT VALUES RETURNING id`).Scan(&id); err != nil {
		return 0, err
	}
	if _, err := q.ins.InsertTx(ctx, tx, runArgs{RunID: id}, nil); err != nil {
		return 0, err
	}
	return id, tx.Commit(ctx)
}

func (q *riverQueue) Work(ctx context.Context, concurrency int) error {
	workers := river.NewWorkers()
	river.AddWorker(workers, &runWorker{eng: q.eng})
	client, err := river.NewClient(riverpgxv5.New(q.pool), &river.Config{
		Queues:               map[string]river.QueueConfig{river.QueueDefault: {MaxWorkers: concurrency}},
		Workers:              workers,
		JobTimeout:           riverJobTimeout,
		RescueStuckJobsAfter: riverRescueAfter,
		FetchPollInterval:    100 * time.Millisecond,
	})
	if err != nil {
		return err
	}
	if err := client.Start(ctx); err != nil {
		return err
	}
	<-ctx.Done()
	stopCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return client.Stop(stopCtx)
}

func (q *riverQueue) Close() {}

// ---- NATS JetStream: an external broker. The run row (PostgreSQL) and the message (NATS) are two
// separate writes: a crash between them leaves a run without a message (dual write).

type natsQueue struct {
	pool *pgxpool.Pool
	eng  *Engine
	nc   *nats.Conn
	js   jetstream.JetStream
}

func newNatsQueue(ctx context.Context, pool *pgxpool.Pool, eng *Engine) (*natsQueue, error) {
	nc, err := nats.Connect(natsURL, nats.Timeout(2*time.Second))
	if err != nil {
		return nil, err
	}
	js, err := jetstream.New(nc)
	if err != nil {
		nc.Close()
		return nil, err
	}
	return &natsQueue{pool: pool, eng: eng, nc: nc, js: js}, nil
}

func (q *natsQueue) Accept(ctx context.Context) (int64, error) {
	var id int64
	if err := q.pool.QueryRow(ctx, `INSERT INTO runs DEFAULT VALUES RETURNING id`).Scan(&id); err != nil {
		return 0, err
	}
	pctx, cancel := context.WithTimeout(ctx, natsPublishTimout)
	defer cancel()
	// Publish waits for the JetStream acknowledgement: the message is stored on the server's disk.
	if _, err := q.js.Publish(pctx, natsSubject, []byte(strconv.FormatInt(id, 10))); err != nil {
		return 0, err
	}
	return id, nil
}

func (q *natsQueue) Work(ctx context.Context, concurrency int) error {
	cons, err := q.js.CreateOrUpdateConsumer(ctx, natsStream, jetstream.ConsumerConfig{
		Durable:       natsConsumerName,
		AckPolicy:     jetstream.AckExplicitPolicy,
		AckWait:       natsAckWait,
		MaxAckPending: concurrency,
	})
	if err != nil {
		return err
	}
	it, err := cons.Messages(jetstream.PullMaxMessages(concurrency))
	if err != nil {
		return err
	}
	msgs := make(chan jetstream.Msg)
	var wg sync.WaitGroup
	for range concurrency {
		wg.Go(func() {
			for m := range msgs {
				id, err := strconv.ParseInt(string(m.Data()), 10, 64)
				if err != nil {
					_ = m.Term()
					continue
				}
				if err := q.eng.Execute(ctx, id); err != nil {
					_ = m.Nak()
					continue
				}
				_ = m.Ack()
			}
		})
	}
	go func() { <-ctx.Done(); it.Stop() }()
	for {
		m, err := it.Next()
		if err != nil {
			if errors.Is(err, jetstream.ErrMsgIteratorClosed) {
				break
			}
			continue
		}
		msgs <- m
	}
	close(msgs)
	wg.Wait()
	return nil
}

func (q *natsQueue) Close() { q.nc.Close() }

// resetStream (re)creates an empty stream; used by the orchestrator between runs.
func resetStream(ctx context.Context) error {
	nc, err := nats.Connect(natsURL, nats.Timeout(2*time.Second))
	if err != nil {
		return err
	}
	defer nc.Close()
	js, err := jetstream.New(nc)
	if err != nil {
		return err
	}
	_ = js.DeleteStream(ctx, natsStream)
	_, err = js.CreateStream(ctx, jetstream.StreamConfig{
		Name:     natsStream,
		Subjects: []string{"runs.>"},
		Storage:  jetstream.FileStorage,
	})
	return err
}
