//go:build integration

package worker

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"taskforge/internal/queue"
	"taskforge/internal/retry"
	"taskforge/internal/storage/postgres"
	"taskforge/internal/testpostgres"
)

const (
	crashDatabaseEnv = "TASKFORGE_CRASH_TEST_DATABASE"
	crashingWorkerID = "8e8203ef-01eb-46d5-b980-023a331e2178"
)

func TestRecoverAfterWorkerProcessKill(t *testing.T) {
	if database := os.Getenv(crashDatabaseEnv); database != "" {
		runCrashingWorker(t, database)
		return
	}
	pool := testpostgres.New(t)
	store := postgres.New(pool, time.Second)
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()

	job, _, err := store.Enqueue(ctx, queue.Submission{Type: "noop", Payload: []byte(`{}`)})
	if err != nil {
		t.Fatal(err)
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	child := exec.CommandContext(ctx, exe, "-test.run=^TestRecoverAfterWorkerProcessKill$")
	child.Env = append(os.Environ(), crashDatabaseEnv+"="+pool.Config().ConnConfig.Database)
	child.Stderr = os.Stderr
	stdout, err := child.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := child.Start(); err != nil {
		t.Fatal(err)
	}
	reaped := false
	defer func() {
		if !reaped {
			_ = child.Process.Kill()
			_ = child.Wait()
		}
	}()
	signal := make(chan string, 1)
	go func() {
		scanner := bufio.NewScanner(stdout)
		scanner.Scan()
		signal <- scanner.Text()
	}()
	if got := receive(t, signal); got != "handler-started" {
		t.Fatalf("child did not start its handler: %q", got)
	}
	running, err := store.Get(ctx, job.ID)
	if err != nil || running.Status != queue.Running || running.Lease == nil || running.Lease.WorkerID != crashingWorkerID {
		t.Fatalf("child did not own job: %+v, error=%v", running, err)
	}
	if err := child.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	err = child.Wait()
	reaped = true
	if err == nil {
		t.Fatal("killed worker exited normally")
	}

	options := crashTestOptions()
	options.ID = "17d788bc-cf6f-420e-b726-07dcfd66b344"
	replacement := makeWorker(t, options, store, func(context.Context, queue.Job) (json.RawMessage, error) {
		return []byte(`{"recovered":true}`), nil
	})
	workerCtx, stop := context.WithCancel(ctx)
	defer stop()
	done := startWorker(workerCtx, replacement)
	ticker := time.NewTicker(30 * time.Millisecond)
	defer ticker.Stop()
	for {
		job, err = store.Get(ctx, job.ID)
		if err != nil {
			t.Fatal(err)
		}
		if job.Status == queue.Succeeded {
			break
		}
		select {
		case <-ticker.C:
		case <-ctx.Done():
			t.Fatalf("job did not finish after worker was killed, status=%s", job.Status)
		}
	}
	stop()
	if err := receive(t, done); err != nil {
		t.Fatal(err)
	}
	var first, second queue.AttemptOutcome
	err = pool.QueryRow(ctx, `SELECT
		(SELECT outcome FROM taskforge.job_attempts WHERE job_id = $1::text::uuid AND attempt_number = 1),
		(SELECT outcome FROM taskforge.job_attempts WHERE job_id = $1::text::uuid AND attempt_number = 2)`,
		job.ID).Scan(&first, &second)
	if err != nil || job.Attempts != 2 || first != queue.AttemptLeaseExpired || second != queue.AttemptSucceeded {
		t.Fatalf("after crash: attempts=%d, outcomes=%s/%s, error=%v", job.Attempts, first, second, err)
	}
}

func crashTestOptions() Options {
	options := defaultTestOptions()
	options.ID = crashingWorkerID
	options.LeaseTTL = 2 * time.Second
	options.RenewInterval = 500 * time.Millisecond
	options.QueryTimeout = 300 * time.Millisecond
	options.RecoveryInterval = 30 * time.Millisecond
	options.RetryPolicy = retry.Policy{Base: 10 * time.Millisecond, Cap: 10 * time.Millisecond}
	return options
}

func runCrashingWorker(t *testing.T, database string) {
	t.Helper()
	if !strings.HasPrefix(database, "taskforge_test_") {
		t.Fatal("crash test requires an isolated fixture database")
	}
	cfg, err := pgxpool.ParseConfig(os.Getenv("TASKFORGE_TEST_DATABASE_URL"))
	if err != nil {
		t.Fatal("invalid crash-test database configuration")
	}
	cfg.ConnConfig.Database = database
	pool, err := pgxpool.NewWithConfig(t.Context(), cfg)
	if err != nil {
		t.Fatal("initialize crash-test pool")
	}
	defer pool.Close()
	w := makeWorker(t, crashTestOptions(), postgres.New(pool, 300*time.Millisecond),
		func(ctx context.Context, _ queue.Job) (json.RawMessage, error) {
			if _, err := fmt.Fprintln(os.Stdout, "handler-started"); err != nil {
				return nil, err
			}
			<-ctx.Done()
			return nil, ctx.Err()
		})
	if err := w.Run(t.Context()); err != nil {
		t.Fatal(err)
	}
}
