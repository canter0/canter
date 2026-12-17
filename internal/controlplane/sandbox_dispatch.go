package controlplane

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/canter0/canter/sdk"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Bounds per dispatcher, independent of workspace quotas. Long boots must
// leave room for both verified deletion and checkpoint/idle maintenance.
const (
	sandboxStart = iota
	sandboxRemove
	sandboxMaintain
	sandboxKinds
)
const sandboxKindSQL = `CASE WHEN delete_requested OR phase='deleting' THEN 1
 WHEN phase IN ('queued','provisioning','waking') AND NOT sleep_requested THEN 0 ELSE 2 END`
const sandboxDueSQL = `phase<>'deleted' AND (delete_requested OR phase NOT IN ('failed','asleep','save_failed'))
 AND (next_attempt_at IS NULL OR next_attempt_at<=now())`

type sandboxWork struct {
	workspace, id string
	kind          int
}

// Exclude local claims before ranking. Give each workspace a turn before
// taking its next candidate, and apply limits independently to each kind.
func (d *SandboxDispatcher) candidates(ctx context.Context, skip []string, free [sandboxKinds]int) ([]sandboxWork, error) {
	rows, err := d.Server.service.Store.pool.Query(ctx, `
 WITH due AS (
 SELECT workspace_id,id,next_attempt_at,`+sandboxKindSQL+` AS kind
 FROM sandboxes WHERE `+sandboxDueSQL+` AND NOT (id=ANY($1::text[]))
 ), ordered AS (
 SELECT *, row_number() OVER (PARTITION BY kind,workspace_id ORDER BY next_attempt_at NULLS FIRST,id) AS turn
 FROM due
 ), ranked AS (
 SELECT *, row_number() OVER (PARTITION BY kind ORDER BY turn,next_attempt_at NULLS FIRST,id) AS n
 FROM ordered
 )
 SELECT workspace_id,id,kind FROM ranked
 WHERE n <= CASE kind WHEN 0 THEN $2::int WHEN 1 THEN $3::int ELSE $4::int END
 ORDER BY n,kind`, skip, free[0], free[1], free[2])
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (sandboxWork, error) {
		var w sandboxWork
		err := row.Scan(&w.workspace, &w.id, &w.kind)
		return w, err
	})
}

func (d *SandboxDispatcher) runSandboxWork(parent context.Context) error {
	ctx, cancel := context.WithCancel(parent)
	free := [sandboxKinds]int{5, 2, 2}
	total := free[0] + free[1] + free[2]
	// Session locks outlive provider calls. Never let them occupy the
	// application connections needed to persist state or serve API requests.
	cfg := d.Server.service.Store.pool.Config()
	cfg.MinConns = 0
	cfg.MinIdleConns = 0
	cfg.MaxConns = int32(total)
	locks, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		cancel()
		return err
	}
	defer locks.Close()
	defer cancel()
	type completion struct {
		work sandboxWork
		err  error
	}
	done := make(chan completion, total)
	active := make(map[string]context.CancelFunc)
	// A different replica may hold the advisory lock. Don't hot-loop on
	// contention or a failing row when refilling a newly vacant slot.
	retry := make(map[string]bool)
	tick := time.NewTicker(2 * time.Second)
	defer tick.Stop()
	for {
		skip := make([]string, 0, len(active)+len(retry))
		var starts []string
		for id, stopWait := range active {
			skip = append(skip, id)
			if stopWait != nil {
				starts = append(starts, id)
			}
		}
		for id := range retry {
			skip = append(skip, id)
		}
		if len(starts) > 0 {
			rows, err := d.Server.service.Store.pool.Query(ctx, `SELECT id FROM sandboxes WHERE id=ANY($1::text[]) AND delete_requested`, starts)
			if err != nil {
				return err
			}
			ids, err := pgx.CollectRows(rows, pgx.RowTo[string])
			if err != nil {
				return err
			}
			for _, id := range ids {
				active[id]()
				active[id] = nil
			}
		}
		if len(active) < total {
			jobs, err := d.candidates(ctx, skip, free)
			if err != nil {
				return err
			}
			for _, job := range jobs {
				free[job.kind]--
				workCtx := ctx
				var stopWait context.CancelFunc
				if job.kind == sandboxStart {
					workCtx, stopWait = sdk.WithVPSWaitCancel(ctx)
				}
				active[job.id] = stopWait
				go func() {
					err := d.reconcileSandbox(workCtx, job.workspace, job.id, locks, job.kind)
					done <- completion{job, err}
				}()
			}
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-tick.C:
			clear(retry)
		case <-d.Server.sandboxWake:
		case result := <-done:
			id := result.work.id
			stopWait := active[id]
			if stopWait != nil {
				stopWait()
			}
			delete(active, id)
			free[result.work.kind]++
			if result.err != nil && !(result.work.kind == sandboxStart && stopWait == nil) {
				retry[id] = true
				if !errors.Is(result.err, ErrConflict) && ctx.Err() == nil {
					slog.Debug("sandbox reconciliation deferred", "sandbox", id, "kind", result.work.kind)
				}
			}
		}
	}
}

// A direct reconciliation uses a one-shot session. The long-running
// dispatcher reuses a bounded set of sessions across scans.
func (d *SandboxDispatcher) sandboxLockSession(ctx context.Context, locks *pgxpool.Pool) (*pgx.Conn, func(), error) {
	if locks == nil {
		c, err := pgx.ConnectConfig(ctx, d.Server.service.Store.pool.Config().ConnConfig)
		if err != nil {
			return nil, nil, err
		}
		return c, func() {
			closeCtx, stop := context.WithTimeout(context.Background(), 5*time.Second)
			defer stop()
			_ = c.Close(closeCtx)
		}, nil
	}
	c, err := locks.Acquire(ctx)
	if err != nil {
		return nil, nil, err
	}
	return c.Conn(), c.Release, nil
}
