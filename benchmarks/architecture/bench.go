package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"math"
	"math/rand/v2"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"
	"github.com/riverqueue/river/riverdriver/riverpgxv5"
	"github.com/riverqueue/river/rivermigrate"
)

const (
	apiAddr      = "127.0.0.1:18080"
	workerAddr   = "127.0.0.1:18081"
	monoAddr     = "127.0.0.1:18090"
	identityAddr = "127.0.0.1:18091"
	workflowAddr = "127.0.0.1:18092"
	historyAddr  = "127.0.0.1:18093"

	clients = 8 // concurrent HTTP clients
)

// ---------------------------------------------------------------- child processes

type proc struct {
	name, addr string
	args       []string
	cmd        *exec.Cmd
}

var (
	selfPath string
	procsMu  sync.Mutex
	procs    []*proc
)

func startProc(name, addr string, args ...string) (*proc, error) {
	logf, err := os.OpenFile(filepath.Join(os.TempDir(), "archbench-"+name+".log"),
		os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return nil, err
	}
	cmd := exec.Command(selfPath, args...)
	cmd.Stdout, cmd.Stderr = logf, logf
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	p := &proc{name: name, addr: addr, args: args, cmd: cmd}
	procsMu.Lock()
	procs = append(procs, p)
	procsMu.Unlock()
	if err := waitHealthy(addr, 15*time.Second); err != nil {
		p.kill()
		return nil, fmt.Errorf("%s: %w (see %s)", name, err, logf.Name())
	}
	return p, nil
}

// kill simulates a crash: SIGKILL, no graceful shutdown, in-memory state is lost.
func (p *proc) kill() {
	if p.cmd.ProcessState == nil {
		_ = p.cmd.Process.Signal(syscall.SIGKILL)
		_ = p.cmd.Wait()
	}
}

// stop is a graceful shutdown (SIGTERM).
func (p *proc) stop() {
	if p.cmd.ProcessState == nil {
		_ = p.cmd.Process.Signal(syscall.SIGTERM)
		done := make(chan struct{})
		go func() { _ = p.cmd.Wait(); close(done) }()
		select {
		case <-done:
		case <-time.After(10 * time.Second):
			p.kill()
		}
	}
}

func (p *proc) restart() (*proc, error) { return startProc(p.name, p.addr, p.args...) }

// rssMB reads the resident memory of the process from /proc (Linux only).
func (p *proc) rssMB() float64 {
	b, err := os.ReadFile(fmt.Sprintf("/proc/%d/status", p.cmd.Process.Pid))
	if err != nil {
		return math.NaN()
	}
	for line := range strings.SplitSeq(string(b), "\n") {
		if f := strings.Fields(line); len(f) >= 2 && f[0] == "VmRSS:" {
			kb, _ := strconv.ParseFloat(f[1], 64)
			return kb / 1024
		}
	}
	return math.NaN()
}

func killAll() {
	procsMu.Lock()
	defer procsMu.Unlock()
	for _, p := range procs {
		p.kill()
	}
	procs = nil
}

func waitHealthy(addr string, d time.Duration) error {
	c := &http.Client{Timeout: 200 * time.Millisecond}
	deadline := time.Now().Add(d)
	for time.Now().Before(deadline) {
		if resp, err := c.Get("http://" + addr + "/healthz"); err == nil {
			resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				return nil
			}
		}
		time.Sleep(50 * time.Millisecond)
	}
	return errors.New("not healthy")
}

// ---------------------------------------------------------------- HTTP load

type loadResult struct {
	lat    []time.Duration // latencies of successful requests
	ok     int
	failed int
	body   [][]byte
}

// load sends n requests built by mk from `clients` goroutines. onDone runs after each response.
func load(n int, mk func(i int) *http.Request, okStatus func(int) bool, onDone func(done int)) loadResult {
	c := &http.Client{Timeout: 3 * time.Second}
	jobs := make(chan int)
	var mu sync.Mutex
	var res loadResult
	var count atomic.Int64
	var wg sync.WaitGroup
	for range clients {
		wg.Go(func() {
			for i := range jobs {
				t0 := time.Now()
				resp, err := c.Do(mk(i))
				d := time.Since(t0)
				var body []byte
				good := false
				if err == nil {
					body, _ = readAll(resp)
					good = okStatus(resp.StatusCode)
				}
				mu.Lock()
				if good {
					res.ok++
					res.lat = append(res.lat, d)
					res.body = append(res.body, body)
				} else {
					res.failed++
				}
				mu.Unlock()
				if onDone != nil {
					onDone(int(count.Add(1)))
				}
			}
		})
	}
	for i := range n {
		jobs <- i
	}
	close(jobs)
	wg.Wait()
	return res
}

func readAll(resp *http.Response) ([]byte, error) {
	defer resp.Body.Close()
	var b bytes.Buffer
	_, err := b.ReadFrom(resp.Body)
	return b.Bytes(), err
}

func pct(lat []time.Duration, p float64) float64 {
	if len(lat) == 0 {
		return math.NaN()
	}
	s := slices.Clone(lat)
	slices.Sort(s)
	i := int(math.Ceil(p/100*float64(len(s)))) - 1
	return float64(s[max(i, 0)].Microseconds()) / 1000
}

// ---------------------------------------------------------------- results

type metric struct {
	name  string
	value float64
}

// table prints one row per run and, when there are several runs, their average.
type table struct {
	title string
	rows  map[string][][]metric // variant -> runs
	order []string
}

func newTable(title string) *table { return &table{title: title, rows: map[string][][]metric{}} }

func (t *table) add(variant string, m []metric) {
	if _, ok := t.rows[variant]; !ok {
		t.order = append(t.order, variant)
	}
	t.rows[variant] = append(t.rows[variant], m)
}

func fmtVal(v float64) string {
	switch {
	case math.IsNaN(v):
		return "n/a"
	case v == math.Trunc(v) && math.Abs(v) < 1e9:
		return strconv.FormatFloat(v, 'f', 0, 64)
	}
	return strconv.FormatFloat(v, 'f', 2, 64)
}

func (t *table) print() {
	if len(t.order) == 0 {
		return
	}
	fmt.Printf("\n### %s\n\n", t.title)
	// Transposed: metrics as rows, variants as columns (easier to read with many metrics).
	head := "| Metric |"
	sep := "| --- |"
	for _, v := range t.order {
		head += " " + v + " |"
		sep += " --- |"
	}
	fmt.Println(head)
	fmt.Println(sep)
	first := t.rows[t.order[0]][0]
	for mi := range first {
		line := "| " + first[mi].name + " |"
		for _, v := range t.order {
			runs := t.rows[v]
			vals := make([]float64, 0, len(runs))
			for _, r := range runs {
				vals = append(vals, r[mi].value)
			}
			line += " " + summarize(vals) + " |"
		}
		fmt.Println(line)
	}
}

// summarize prints the value, or "avg (min to max)" over several runs.
func summarize(v []float64) string {
	v = slices.DeleteFunc(slices.Clone(v), math.IsNaN)
	if len(v) == 0 {
		return "n/a"
	}
	if len(v) == 1 {
		return fmtVal(v[0])
	}
	sum, lo, hi := 0.0, math.Inf(1), math.Inf(-1)
	for _, x := range v {
		sum += x
		lo, hi = math.Min(lo, x), math.Max(hi, x)
	}
	avg := sum / float64(len(v))
	if lo == hi {
		return fmtVal(avg)
	}
	return fmt.Sprintf("%s (%s to %s)", fmtVal(math.Round(avg*100)/100), fmtVal(lo), fmtVal(hi))
}

// ---------------------------------------------------------------- setup

func benchCmd(args []string) error {
	fs := flag.NewFlagSet("bench", flag.ExitOnError)
	repeat := fs.Int("repeat", 1, "runs per variant")
	only := fs.String("only", "", "comma-separated variants to run (e.g. river,nats,micro-outbox)")
	_ = fs.Parse(args)
	keep := func(v string) bool { return *only == "" || slices.Contains(strings.Split(*only, ","), v) }
	scenarios := fs.Args()
	if len(scenarios) == 0 {
		scenarios = []string{"async", "gdpr", "coupling"}
	}

	var err error
	if selfPath, err = os.Executable(); err != nil {
		return err
	}
	defer killAll()
	ctx := context.Background()

	pools := map[string]*pgxpool.Pool{}
	for db, schema := range map[string]string{
		"area": asyncSchema, "area_mono": monoSchema, "area_identity": identitySchema,
		"area_workflow": workflowSchema, "area_history": historySchema,
	} {
		p, err := pgxpool.New(ctx, dsn(db))
		if err != nil {
			return err
		}
		defer p.Close()
		if _, err := p.Exec(ctx, schema); err != nil {
			return fmt.Errorf("%s schema: %w (is `docker compose up -d --wait` running?)", db, err)
		}
		pools[db] = p
	}
	mig, err := rivermigrate.New(riverpgxv5.New(pools["area"]), nil)
	if err != nil {
		return err
	}
	if _, err := mig.Migrate(ctx, rivermigrate.DirectionUp, nil); err != nil {
		return fmt.Errorf("river migrations: %w", err)
	}

	st, _ := os.Stat(selfPath)
	fmt.Printf("# Architecture POC — %s, binary %.1f MB, %d run(s) per variant\n",
		time.Now().Format("2006-01-02 15:04"), float64(st.Size())/1e6, *repeat)

	for _, s := range scenarios {
		switch s {
		case "async":
			t := newTable("Scenario A — async execution, worker killed (ENG-ASYNC)")
			for _, q := range []string{"inproc", "river", "nats"} {
				if !keep(q) {
					continue
				}
				for range *repeat {
					m, err := asyncRun(ctx, pools["area"], q)
					if err != nil {
						return fmt.Errorf("async %s: %w", q, err)
					}
					t.add(map[string]string{"inproc": "Monolith, in-process queue",
						"river": "API + worker, River (PostgreSQL)", "nats": "API + worker, NATS JetStream"}[q], m)
					killAll()
				}
			}
			t.print()
		case "gdpr":
			t := newTable("Scenario B — account deletion while a component is down (SEC-GDPR)")
			for _, v := range []string{"mono", "micro-naive", "micro-outbox"} {
				if !keep(v) {
					continue
				}
				for range *repeat {
					m, err := gdprRun(ctx, pools, v)
					if err != nil {
						return fmt.Errorf("gdpr %s: %w", v, err)
					}
					t.add(map[string]string{"mono": "Modular monolith (1 DB)",
						"micro-naive": "Microservices, direct calls", "micro-outbox": "Microservices + outbox"}[v], m)
					killAll()
				}
			}
			t.print()
		case "coupling":
			t := newTable("Scenario C — saving a workflow that depends on another module")
			for _, v := range []string{"mono", "micro"} {
				if !keep(v) {
					continue
				}
				for range *repeat {
					m, err := couplingRun(ctx, pools, v)
					if err != nil {
						return fmt.Errorf("coupling %s: %w", v, err)
					}
					t.add(map[string]string{"mono": "Modular monolith (in-process port)",
						"micro": "Microservices (HTTP port)"}[v], m)
					killAll()
				}
			}
			t.print()
		default:
			return fmt.Errorf("unknown scenario %q", s)
		}
	}
	return nil
}

func count(ctx context.Context, p *pgxpool.Pool, q string, args ...any) int {
	var n int
	if err := p.QueryRow(ctx, q, args...).Scan(&n); err != nil {
		return -1
	}
	return n
}

// waitFor polls cond every 20 ms until it holds or the timeout expires; returns the time spent.
func waitFor(timeout time.Duration, cond func() bool) (time.Duration, bool) {
	t0 := time.Now()
	for time.Since(t0) < timeout {
		if cond() {
			return time.Since(t0), true
		}
		time.Sleep(20 * time.Millisecond)
	}
	return time.Since(t0), false
}

// ---------------------------------------------------------------- scenario A: async execution

// asyncRun: accept 300 runs, kill the executor once 100 are done, submit 200 more during the
// outage, restart the executor, then wait for the backlog to drain.
func asyncRun(ctx context.Context, db *pgxpool.Pool, queue string) ([]metric, error) {
	const phase1, phase2, killAt = 300, 200, 100
	if _, err := db.Exec(ctx, `TRUNCATE runs, executions, effects, river_job RESTART IDENTITY`); err != nil {
		return nil, err
	}
	if queue == "nats" {
		if err := resetStream(ctx); err != nil {
			return nil, fmt.Errorf("nats: %w", err)
		}
	}

	var api, worker *proc
	var err error
	if queue == "inproc" {
		api, err = startProc("monolith", apiAddr, "serve", "-role", "all", "-queue", queue, "-addr", apiAddr)
		worker = api
	} else {
		if api, err = startProc("api", apiAddr, "serve", "-role", "api", "-queue", queue, "-addr", apiAddr); err == nil {
			worker, err = startProc("worker", workerAddr, "serve", "-role", "worker", "-queue", queue, "-addr", workerAddr)
		}
	}
	if err != nil {
		return nil, err
	}

	post := func(int) *http.Request {
		r, _ := http.NewRequest(http.MethodPost, "http://"+apiAddr+"/runs", nil)
		return r
	}
	accepted := func(s int) bool { return s == http.StatusAccepted }
	done := func() int { return count(ctx, db, `SELECT count(*) FROM runs WHERE status = 'done'`) }

	// Phase 1: normal load.
	p1 := load(phase1, post, accepted, nil)
	rss := api.rssMB()
	nproc := 1.0
	if worker != api {
		rss += worker.rssMB()
		nproc = 2
	}
	if _, ok := waitFor(30*time.Second, func() bool { return done() >= killAt }); !ok {
		return nil, errors.New("phase 1 too slow")
	}

	// Crash of the executor (the whole process for the monolith), at a random point inside a run so
	// that the kill does not always land right after a batch of runs finished together.
	time.Sleep(time.Duration(rand.IntN(100)) * time.Millisecond)
	worker.kill()

	// Phase 2: users keep triggering runs during the outage.
	p2 := load(phase2, post, accepted, nil)
	var outageIDs []int64
	for _, b := range p2.body {
		var r struct {
			RunID int64 `json:"run_id"`
		}
		if json.Unmarshal(b, &r) == nil {
			outageIDs = append(outageIDs, r.RunID)
		}
	}

	// Restart.
	if worker, err = worker.restart(); err != nil {
		return nil, err
	}
	restartedAt := time.Now()
	total := p1.ok + p2.ok
	// Nothing can bring lost in-memory work back, so the monolith gets a short timeout; the queues
	// get enough time for River's rescuer (RescueStuckJobsAfter + its 30 s interval + leader election).
	timeout := 90 * time.Second
	if queue == "inproc" {
		timeout = 5 * time.Second
	}
	doneAtRestart := done()
	resume := math.NaN()
	if _, ok := waitFor(timeout, func() bool { return done() > doneAtRestart }); ok {
		resume = time.Since(restartedAt).Seconds()
	}
	outageDrain := math.NaN()
	if len(outageIDs) > 0 {
		if _, ok := waitFor(timeout, func() bool {
			return count(ctx, db, `SELECT count(*) FROM runs WHERE status = 'done' AND id = ANY($1)`, outageIDs) == len(outageIDs)
		}); ok {
			outageDrain = time.Since(restartedAt).Seconds()
		}
	}
	allDrain := math.NaN()
	if _, ok := waitFor(timeout, func() bool { return done() >= total }); ok {
		allDrain = time.Since(restartedAt).Seconds()
	}
	// The run may be done while the queue still holds its job (completion not acknowledged before
	// the crash). That job will be executed again: wait for the queue itself to be empty.
	settle := math.NaN() // in-process: the queue died with the process, there is nothing to settle
	if queue != "inproc" {
		if _, ok := waitFor(timeout, func() bool { return queueEmpty(ctx, db, queue) }); ok {
			settle = time.Since(restartedAt).Seconds()
		}
	}
	time.Sleep(300 * time.Millisecond)

	// (run, node) pairs whose side effect was performed more than once: what a third party would see
	// twice without an idempotency key.
	replayed := count(ctx, db, `SELECT count(*) FROM (
		SELECT 1 FROM executions GROUP BY run_id, node HAVING count(*) > 1) d`)
	// Finished runs whose idempotent effects are not exactly one per node.
	badEffects := count(ctx, db, `SELECT count(*) FROM runs r WHERE r.status = 'done'
		AND (SELECT count(*) FROM effects e WHERE e.run_id = r.id) <> $1`, 4)
	finished := done()
	return []metric{
		{"Processes", nproc},
		{"Runs accepted before the crash", float64(p1.ok)},
		{"Accept latency p50 (ms)", pct(p1.lat, 50)},
		{"Accept latency p99 (ms)", pct(p1.lat, 99)},
		{"Requests refused during the outage (of 200)", float64(p2.failed)},
		{"Runs accepted during the outage", float64(p2.ok)},
		{"Accepted runs never executed (lost)", float64(total - finished)},
		{"Node side effects performed twice (no idempotency key)", float64(replayed)},
		{"Finished runs with a missing or duplicate effect (idempotency key)", float64(badEffects)},
		{"Runs still pending when the executor restarted", float64(total - doneAtRestart)},
		{"Restart to first completed run (s)", resume},
		{"Restart to outage backlog done (s)", outageDrain},
		{"Restart to every accepted run done (s)", allDrain},
		{"Restart to queue empty, re-deliveries included (s)", settle},
		{"Resident memory, all processes (MB)", math.Round(rss*10) / 10},
	}, nil
}

// queueEmpty reports whether the queue holds no job that is pending or unacknowledged.
func queueEmpty(ctx context.Context, db *pgxpool.Pool, queue string) bool {
	switch queue {
	case "river":
		return count(ctx, db, `SELECT count(*) FROM river_job
			WHERE state NOT IN ('completed', 'discarded', 'cancelled')`) == 0
	case "nats":
		nc, err := nats.Connect(natsURL)
		if err != nil {
			return false
		}
		defer nc.Close()
		js, _ := jetstream.New(nc)
		c, err := js.Consumer(ctx, natsStream, natsConsumerName)
		if err != nil {
			return false
		}
		info, err := c.Info(ctx)
		return err == nil && info.NumPending == 0 && info.NumAckPending == 0
	}
	return true // in-process: the queue died with the process
}

// ---------------------------------------------------------------- scenario B: GDPR deletion

const (
	seedUsers    = 200
	deletedUsers = 100 // users 1..100 ask for deletion
	subsPerUser  = 2
	wfPerUser    = 3
	runsPerUser  = 10
)

func seed(ctx context.Context, pools map[string]*pgxpool.Pool, micro bool) error {
	idb, wdb, hdb := pools["area_mono"], pools["area_mono"], pools["area_mono"]
	if micro {
		idb, wdb, hdb = pools["area_identity"], pools["area_workflow"], pools["area_history"]
		for db, q := range map[string]string{
			"area_identity": `TRUNCATE users, subscriptions, outbox RESTART IDENTITY CASCADE`,
			"area_workflow": `TRUNCATE workflows RESTART IDENTITY`,
			"area_history":  `TRUNCATE runs RESTART IDENTITY`,
		} {
			if _, err := pools[db].Exec(ctx, q); err != nil {
				return err
			}
		}
	} else if _, err := idb.Exec(ctx, `TRUNCATE users, subscriptions, workflows, runs RESTART IDENTITY CASCADE`); err != nil {
		return err
	}
	stmts := []struct {
		p *pgxpool.Pool
		q string
	}{
		{idb, `INSERT INTO users SELECT g, 'user' || g || '@example.test' FROM generate_series(1, $1) g`},
		{idb, `INSERT INTO subscriptions SELECT u, s, 'token-' || u || '-' || s
		       FROM generate_series(1, $1) u, unnest(ARRAY['github','gmail']) s`},
		{wdb, `INSERT INTO workflows (user_id, service, name)
		       SELECT u, 'github', 'wf' || w FROM generate_series(1, $1) u, generate_series(1, 3) w`},
		{hdb, `INSERT INTO runs (user_id, payload)
		       SELECT u, 'subject of mail ' || r FROM generate_series(1, $1) u, generate_series(1, 10) r`},
	}
	for _, s := range stmts {
		if _, err := s.p.Exec(ctx, s.q, seedUsers); err != nil {
			return err
		}
	}
	return nil
}

// personalData returns, for the users who asked for deletion, the rows left in every store and the
// number of users deleted in some stores but not in others.
func personalData(ctx context.Context, pools map[string]*pgxpool.Pool, micro bool) (residual, partial int) {
	idb, wdb, hdb := pools["area_mono"], pools["area_mono"], pools["area_mono"]
	if micro {
		idb, wdb, hdb = pools["area_identity"], pools["area_workflow"], pools["area_history"]
	}
	for u := 1; u <= deletedUsers; u++ {
		n := []int{
			count(ctx, idb, `SELECT count(*) FROM users WHERE id = $1`, u),
			count(ctx, idb, `SELECT count(*) FROM subscriptions WHERE user_id = $1`, u),
			count(ctx, wdb, `SELECT count(*) FROM workflows WHERE user_id = $1`, u),
			count(ctx, hdb, `SELECT count(*) FROM runs WHERE user_id = $1`, u),
		}
		full := []int{1, subsPerUser, wfPerUser, runsPerUser}
		gone, kept := 0, 0
		for i := range n {
			residual += n[i]
			if n[i] == 0 {
				gone++
			} else if n[i] == full[i] {
				kept++
			}
		}
		if gone != len(n) && kept != len(n) {
			partial++
		}
	}
	return residual, partial
}

// gdprRun deletes 100 accounts while one component is unavailable, then recovers it.
//
//	mono:         the single process is killed halfway through the batch, restarted, and the
//	              client retries the requests that failed.
//	micro-*:      the history service is down during the whole batch, then restarted; the client
//	              retries failed requests (they get 404: the account no longer exists for identity).
func gdprRun(ctx context.Context, pools map[string]*pgxpool.Pool, variant string) ([]metric, error) {
	micro := variant != "mono"
	if err := seed(ctx, pools, micro); err != nil {
		return nil, err
	}
	target := monoAddr
	var victim *proc
	var procsUp []*proc
	if micro {
		outbox := strconv.FormatBool(variant == "micro-outbox")
		for _, s := range []struct{ kind, addr string }{
			{"identity", identityAddr}, {"workflow", workflowAddr}, {"history", historyAddr},
		} {
			p, err := startProc(s.kind, s.addr, "svc", "-kind", s.kind, "-addr", s.addr, "-outbox="+outbox)
			if err != nil {
				return nil, err
			}
			procsUp = append(procsUp, p)
		}
		target, victim = identityAddr, procsUp[2]
		victim.kill() // history is down before the batch starts
	} else {
		p, err := startProc("mono", monoAddr, "svc", "-kind", "mono", "-addr", monoAddr)
		if err != nil {
			return nil, err
		}
		victim = p
	}

	del := func(i int) *http.Request {
		r, _ := http.NewRequest(http.MethodDelete, fmt.Sprintf("http://%s/users/%d", target, i+1), nil)
		return r
	}
	var failedIDs []int
	var fmu sync.Mutex
	c := &http.Client{Timeout: 3 * time.Second}
	var finished atomic.Int64
	var killOnce sync.Once
	// First pass, recording which requests failed so the client can retry them.
	var wg sync.WaitGroup
	jobs := make(chan int)
	for range clients {
		wg.Go(func() {
			for i := range jobs {
				resp, err := c.Do(del(i))
				ok := err == nil && resp.StatusCode < 300
				if err == nil {
					resp.Body.Close()
				}
				if !ok {
					fmu.Lock()
					failedIDs = append(failedIDs, i)
					fmu.Unlock()
				}
				if !micro && finished.Add(1) == deletedUsers/2 {
					killOnce.Do(victim.kill) // crash of the monolith halfway through
				}
			}
		})
	}
	for i := range deletedUsers {
		jobs <- i
	}
	close(jobs)
	wg.Wait()
	_, partialNow := personalData(ctx, pools, micro)

	// Recovery: restart the component, then retry what failed.
	var err error
	if victim, err = victim.restart(); err != nil {
		return nil, err
	}
	t0 := time.Now()
	retryFailed := 0
	for _, i := range failedIDs {
		resp, err := c.Do(del(i))
		if err == nil {
			resp.Body.Close()
			if resp.StatusCode >= 300 {
				retryFailed++
			}
		} else {
			retryFailed++
		}
	}
	converge := math.NaN()
	if _, ok := waitFor(10*time.Second, func() bool {
		r, _ := personalData(ctx, pools, micro)
		return r == 0
	}); ok {
		converge = time.Since(t0).Seconds()
	}
	residual, partial := personalData(ctx, pools, micro)
	return []metric{
		{"Deletion requests failed on first pass (of 100)", float64(len(failedIDs))},
		{"Users partially deleted right after the batch", float64(partialNow)},
		{"Retries answered 404 (account already gone)", float64(retryFailed)},
		{"Users partially deleted after recovery", float64(partial)},
		{"Personal-data rows left after recovery", float64(residual)},
		{"Time from restart to zero personal data (s)", converge},
	}, nil
}

// ---------------------------------------------------------------- scenario C: coupling

// couplingRun saves workflows whose validation needs the user's subscriptions (another module),
// then makes the subscription owner unavailable.
func couplingRun(ctx context.Context, pools map[string]*pgxpool.Pool, variant string) ([]metric, error) {
	const saves, savesDuringOutage = 2000, 200
	micro := variant == "micro"
	if err := seed(ctx, pools, micro); err != nil {
		return nil, err
	}
	var all []*proc
	target := monoAddr
	if micro {
		for _, s := range []struct{ kind, addr string }{
			{"identity", identityAddr}, {"workflow", workflowAddr}, {"history", historyAddr},
		} {
			p, err := startProc(s.kind, s.addr, "svc", "-kind", s.kind, "-addr", s.addr)
			if err != nil {
				return nil, err
			}
			all = append(all, p)
		}
		target = workflowAddr
	} else {
		p, err := startProc("mono", monoAddr, "svc", "-kind", "mono", "-addr", monoAddr)
		if err != nil {
			return nil, err
		}
		all = append(all, p)
	}
	save := func(i int) *http.Request {
		body := fmt.Sprintf(`{"user_id":%d,"service":"github"}`, 101+i%100)
		r, _ := http.NewRequest(http.MethodPost, "http://"+target+"/workflows", strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		return r
	}
	created := func(s int) bool { return s == http.StatusCreated }
	load(200, save, created, nil) // warm-up
	t0 := time.Now()
	res := load(saves, save, created, nil)
	elapsed := time.Since(t0)
	rss := 0.0
	for _, p := range all {
		rss += p.rssMB()
	}
	// Outage of the module that owns subscriptions. In the monolith it is not a separate process, so
	// the equivalent failure takes the whole API down: both are measured.
	all[0].kill()
	out := load(savesDuringOutage, save, created, nil)
	return []metric{
		{"Processes / databases", float64(len(all))},
		{"Saves succeeded (of 2000)", float64(res.ok)},
		{"Save latency p50 (ms)", pct(res.lat, 50)},
		{"Save latency p95 (ms)", pct(res.lat, 95)},
		{"Save latency p99 (ms)", pct(res.lat, 99)},
		{"Throughput (saves/s, 8 clients)", math.Round(float64(res.ok) / elapsed.Seconds())},
		{"Saves failing when the subscription owner is down (of 200)", float64(savesDuringOutage - out.ok)},
		{"Resident memory, all processes (MB)", math.Round(rss*10) / 10},
	}, nil
}
