package controlplane

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/canter0/canter/internal/wrencomputer"
	"github.com/canter0/canter/sdk"
	"github.com/jackc/pgx/v5"
)

// Hosted chat waits at its resumable tool checkpoint. Direct HTTP and MCP
// callers get an async receipt instead. Never persist plaintext command input,
// bearer credentials or resolved secrets in this queue.
type queuedSandboxCommand struct {
	id, workspace, sandbox string
	generation             int
	actor                  sdk.ActorRef
	apiKey                 string
	workflow               bool
	key                    string
	cliGrant               string
	sealed                 []byte
	expired                bool
}

func (q queuedSandboxCommand) binding() []byte {
	binding := fmt.Sprintf("sandbox-queue:%s:%d:%s:%s:%s:%s:%t", q.sandbox, q.generation, q.actor.Kind, q.actor.ID, q.actor.SessionID, q.apiKey, q.workflow)
	if q.cliGrant != "" {
		binding += "\x00cli:" + q.cliGrant
	}
	return secretBinding(q.workspace, q.id, binding)
}

func validSandboxJobKey(key string) bool {
	if len(key) < 8 || len(key) > 128 {
		return false
	}
	for _, c := range key {
		if c < 0x21 || c > 0x7e {
			return false
		}
	}
	return true
}

func (h *HTTPServer) submitSandboxCommand(ctx context.Context, v Sandbox, input SandboxExecInput, p Principal, workflow bool) (map[string]any, error) {
	return h.submitSandboxCommandKeyed(ctx, v, input, p, workflow, "")
}

func (h *HTTPServer) submitSandboxCommandKeyed(ctx context.Context, v Sandbox, input SandboxExecInput, p Principal, workflow bool, key string) (map[string]any, error) {
	if p.CLI != nil && (key == "" || !workflow || p.CLI.sandboxGrantID == "" || len(input.Env) > 0) {
		return nil, ErrForbidden
	}
	if key == "" && !sandboxStarting(v) {
		if !workflow {
			return h.sandboxExec(ctx, v, input, p.Actor)
		}
		job, err := h.sandboxJobStart(ctx, v, input, p.Actor)
		if err != nil {
			return nil, err
		}
		view := workflowJobView(job)
		if input.preferInitialOutput {
			if pair := sandboxInitialOutput(job); pair != nil {
				view["initialOutput"] = pair
			}
		}
		return view, nil
	}
	if key != "" {
		if !validSandboxJobKey(key) {
			return nil, fmt.Errorf("%w: idempotencyKey must be 8-128 visible ASCII characters", ErrConflict)
		}
		if len(input.SecretRefs) > 0 || (input.SecretRefs == nil && v.Environment != nil && len(v.Environment.SecretRefs) > 0) {
			return nil, fmt.Errorf("%w: keyed sandbox jobs cannot use secret references", ErrConflict)
		}
	}
	if _, _, err := validateSandboxCommand(input, 600); err != nil {
		return nil, err
	}
	q := queuedSandboxCommand{workspace: v.WorkspaceID, sandbox: v.ID, generation: v.Generation, workflow: workflow, actor: p.Actor}
	if p.APIKey != nil {
		q.apiKey = p.APIKey.ID
	}
	if p.CLI != nil {
		q.cliGrant = p.CLI.sandboxGrantID
	}
	if !q.validAuthority() {
		return nil, ErrForbidden
	}
	var err error
	if q.id, err = newID("job_"); err != nil {
		return nil, err
	}
	var keyHash, requestHash [32]byte
	if key != "" {
		keyHash = sha256.Sum256([]byte(key))
		payload, err := json.Marshal([]any{key, q.actor.Kind, q.actor.ID, q.cliGrant, q.workflow, q.generation, input})
		if err != nil {
			return nil, err
		}
		requestHash = sha256.Sum256(payload)
		clear(payload)
		// Hash the original request before pinning an empty secret set. A
		// delayed keyed command may never inherit a later secret grant.
		input.SecretRefs = map[string]string{}
	}
	s := h.service.Store
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	live, err := s.sandboxForUpdate(ctx, tx, q.workspace, q.sandbox)
	if err != nil {
		return nil, err
	}
	if q.cliGrant != "" {
		if _, err := s.cliSandboxGrant(ctx, tx, q.actor.ID, "", q.workspace, q.sandbox, q.cliGrant); err != nil {
			return nil, err
		}
	}
	if key != "" {
		var priorHash []byte
		var priorJob string
		var priorGeneration int
		err = tx.QueryRow(ctx, `SELECT request_hash,job_id,generation FROM sandbox_job_requests WHERE sandbox_id=$1 AND key_hash=$2`, q.sandbox, keyHash[:]).Scan(&priorHash, &priorJob, &priorGeneration)
		switch {
		case err == nil:
			if !bytes.Equal(priorHash, requestHash[:]) || priorGeneration != live.Generation {
				return nil, fmt.Errorf("%w: idempotency key was already used with a different job", ErrConflict)
			}
			out := sandboxJobView(wrencomputer.Job{ID: priorJob, Status: "queued"})
			out["replayed"] = true
			return out, nil
		case !errors.Is(err, pgx.ErrNoRows):
			return nil, err
		}
	}
	if live.Generation != q.generation || (!sandboxStarting(live) && sandboxMutationAllowed(live) != nil) || live.Setup.Status == "failed" || live.DeleteRequested || live.SleepRequested {
		return nil, fmt.Errorf("%w: sandbox changed before the command could queue", ErrConflict)
	}
	var full bool
	if err = tx.QueryRow(ctx, `SELECT count(*)>=32 FROM sandbox_command_queue WHERE sandbox_id=$1 AND state IN ('queued','dispatching')`, q.sandbox).Scan(&full); err != nil {
		return nil, err
	}
	if full {
		return nil, fmt.Errorf("%w: the sandbox command queue is full", ErrCapacity)
	}
	plain, err := json.Marshal(input)
	if err != nil {
		return nil, err
	}
	defer clear(plain)
	q.key, q.sealed, err = h.config.Secrets.seal(plain, q.binding())
	if err != nil {
		return nil, err
	}
	if key != "" {
		if _, err = tx.Exec(ctx, `INSERT INTO sandbox_job_requests(sandbox_id,key_hash,request_hash,generation,job_id,cli_grant_id) VALUES($1,$2,$3,$4,$5,$6)`, q.sandbox, keyHash[:], requestHash[:], q.generation, q.id, q.cliGrant); err != nil {
			return nil, err
		}
	}
	if _, err = tx.Exec(ctx, `INSERT INTO sandbox_command_queue (job_id,sandbox_id,generation,actor_kind,actor_id,session_id,api_key_id,workflow,key_id,payload,cli_grant_id)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11)`, q.id, q.sandbox, q.generation, q.actor.Kind, q.actor.ID, q.actor.SessionID, q.apiKey, workflow, q.key, q.sealed, q.cliGrant); err != nil {
		return nil, err
	}
	if err = tx.Commit(ctx); err != nil {
		return nil, err
	}
	signalSandboxWorker(h.sandboxCommandsWake)
	_ = s.Audit(ctx, v.WorkspaceID, p.Actor, "sandbox.command_queued", v.ID, map[string]any{"jobId": q.id})
	return sandboxJobView(wrencomputer.Job{ID: q.id, Status: "queued"}), nil
}

func (s *Store) queuedSandboxJob(ctx context.Context, v Sandbox, id string) (wrencomputer.Job, bool, error) {
	job := wrencomputer.Job{ID: id}
	err := s.pool.QueryRow(ctx, `SELECT state,failure FROM sandbox_command_queue WHERE sandbox_id=$1 AND job_id=$2`, v.ID, id).Scan(&job.Status, &job.Error)
	if errors.Is(err, pgx.ErrNoRows) {
		return job, false, nil
	}
	if job.Status == "dispatching" {
		job.Status = "starting"
	}
	return job, true, err
}

func (s *Store) stopQueuedSandboxJob(ctx context.Context, v Sandbox, id string, actor sdk.ActorRef) (wrencomputer.Job, bool, error) {
	tag, err := s.pool.Exec(ctx, `UPDATE sandbox_command_queue SET state='cancelled',payload=NULL,updated_at=now() WHERE sandbox_id=$1 AND job_id=$2 AND state='queued'`, v.ID, id)
	if err != nil {
		return wrencomputer.Job{}, true, err
	}
	if tag.RowsAffected() == 1 {
		_ = s.Audit(ctx, v.WorkspaceID, actor, "sandbox.job_stopped", v.ID, map[string]any{"jobId": id})
		return wrencomputer.Job{ID: id, Status: "cancelled"}, true, nil
	}
	job, found, err := s.queuedSandboxJob(ctx, v, id)
	if found && job.Status == "starting" {
		return job, true, fmt.Errorf("%w: the command is being dispatched. Check its status and retry stop", ErrConflict)
	}
	return job, found, err
}

func (q queuedSandboxCommand) validAuthority() bool {
	if q.actor.ID == "" {
		return false
	}
	if q.cliGrant != "" {
		return q.workflow && q.actor.Kind == "human" && q.actor.SessionID == "" && q.apiKey == ""
	}
	return (q.actor.SessionID != "") != (q.apiKey != "")
}

func (s *Store) authorizeQueuedSandboxCommand(ctx context.Context, q queuedSandboxCommand) error {
	if !q.validAuthority() {
		return ErrForbidden
	}
	if q.cliGrant != "" {
		_, err := s.cliSandboxGrant(ctx, s.pool, q.actor.ID, "", q.workspace, q.sandbox, q.cliGrant)
		return err
	}
	var allowed bool
	var err error
	switch q.actor.Kind {
	case "human":
		err = s.pool.QueryRow(ctx, `SELECT EXISTS(
			SELECT 1 FROM accounts a JOIN memberships m ON m.account_id=a.id
			WHERE a.id=$1 AND m.workspace_id=$2 AND m.role IN ('owner','operator')
			AND a.disabled_at IS NULL AND a.email_verified_at IS NOT NULL AND (
				($3<>'' AND EXISTS (SELECT 1 FROM human_sessions hs WHERE hs.id=$3 AND hs.account_id=a.id AND hs.revoked_at IS NULL
					AND hs.expires_at>now() AND hs.auth_version=a.auth_version AND (hs.mfa_verified_at IS NOT NULL
					OR NOT EXISTS (SELECT 1 FROM account_totp t WHERE t.account_id=a.id AND t.enabled_at IS NOT NULL))))
				OR ($4<>'' AND EXISTS (SELECT 1 FROM personal_api_keys k WHERE k.id=$4 AND k.account_id=a.id AND k.revoked_at IS NULL
					AND k.expires_at>now() AND k.auth_version=a.auth_version))))`, q.actor.ID, q.workspace, q.actor.SessionID, q.apiKey).Scan(&allowed)
	case "agent":
		err = s.pool.QueryRow(ctx, `SELECT EXISTS (
			SELECT 1 FROM agent_sessions s JOIN agent_installations i ON i.id=s.installation_id
			WHERE i.id=$1 AND i.workspace_id=$2 AND s.id=$3 AND s.ended_at IS NULL AND s.expires_at>now()
			AND i.revoked_at IS NULL AND (i.expires_at IS NULL OR i.expires_at>now()) AND i.inspect_allowed AND i.draft_allowed
			AND (s.parent_session_id IS NULL OR (s.worker_draft AND EXISTS (SELECT 1 FROM agent_sessions parent
				WHERE parent.id=s.parent_session_id AND parent.ended_at IS NULL AND parent.expires_at>now()))))`, q.actor.ID, q.workspace, q.actor.SessionID).Scan(&allowed)
	}
	if err != nil {
		return err
	}
	if !allowed {
		return ErrForbidden
	}
	return nil
}

// Claim just the oldest item on a given machine. A claim is irreversible:
// losing a worker after a guest RPC must never replay a shell command.
func (s *Store) claimSandboxCommand(ctx context.Context) (queuedSandboxCommand, bool, error) {
	var q queuedSandboxCommand
	err := s.pool.QueryRow(ctx, `WITH head AS (
		SELECT q.job_id,b.workspace_id,q.payload FROM sandbox_command_queue q JOIN sandboxes b ON b.id=q.sandbox_id
		WHERE q.state='queued' AND (q.created_at <= now()-interval '15 minutes' OR b.generation<>q.generation OR b.delete_requested OR b.sleep_requested OR
			(b.phase NOT IN ('queued','provisioning','waking') AND NOT (b.phase='ready' AND COALESCE(b.setup->>'status','') IN ('pending','running'))))
		AND NOT EXISTS (SELECT 1 FROM sandbox_command_queue older WHERE older.sandbox_id=q.sandbox_id AND older.state IN ('queued','dispatching')
			AND (older.created_at,older.job_id)<(q.created_at,q.job_id))
		ORDER BY q.created_at,q.job_id LIMIT 1 FOR UPDATE OF q SKIP LOCKED
	) UPDATE sandbox_command_queue q SET state='dispatching',updated_at=now(),payload=NULL FROM head WHERE head.job_id=q.job_id
	RETURNING q.job_id,head.workspace_id,q.sandbox_id,q.generation,q.actor_kind,q.actor_id,q.session_id,q.api_key_id,q.workflow,q.key_id,q.cli_grant_id,head.payload,
	q.created_at <= now()-interval '15 minutes'`).Scan(&q.id, &q.workspace, &q.sandbox, &q.generation, &q.actor.Kind, &q.actor.ID, &q.actor.SessionID, &q.apiKey, &q.workflow, &q.key, &q.cliGrant, &q.sealed, &q.expired)
	if errors.Is(err, pgx.ErrNoRows) {
		return q, false, nil
	}
	if err != nil {
		return q, false, err
	}
	return q, true, nil
}

func (h *HTTPServer) runClaimedSandboxCommand(ctx context.Context, q queuedSandboxCommand) error {
	s := h.service.Store
	var err error
	state, reason := h.launchQueuedSandboxCommand(ctx, q)
	cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
	defer cancel()
	if state == "" {
		_, err = s.pool.Exec(cleanup, `DELETE FROM sandbox_command_queue WHERE job_id=$1 AND state='dispatching'`, q.id)
	} else {
		_, err = s.pool.Exec(cleanup, `UPDATE sandbox_command_queue SET state=$2,failure=$3,updated_at=now() WHERE job_id=$1 AND state='dispatching'`, q.id, state, reason)
	}
	return err
}

func (h *HTTPServer) launchQueuedSandboxCommand(ctx context.Context, q queuedSandboxCommand) (string, string) {
	s := h.service.Store
	if q.expired {
		return "failed", "Timed out waiting for startup."
	}
	if !h.config.Sandboxes.Enabled {
		return "cancelled", "Sandboxes are unavailable."
	}
	v, err := s.Sandbox(ctx, q.workspace, q.sandbox)
	if err != nil || v.Generation != q.generation || v.SleepRequested || v.DeleteRequested {
		return "cancelled", "The sandbox was stopped or replaced."
	}
	if v.Phase != "ready" || v.Setup.Status == "failed" || sandboxSetupPending(v.Setup) {
		return "failed", "The sandbox did not finish starting."
	}
	if q.cliGrant != "" && !h.config.CLIAuthEnabled {
		return "cancelled", "Command access is no longer available."
	}
	if err = s.authorizeQueuedSandboxCommand(ctx, q); err != nil {
		return "cancelled", "Command access is no longer available."
	}
	plain, err := h.config.Secrets.open(q.key, q.sealed, q.binding())
	if err != nil {
		return "failed", "The queued command could not be opened."
	}
	defer clear(plain)
	var input SandboxExecInput
	if json.Unmarshal(plain, &input) != nil {
		return "failed", "The queued command was invalid."
	}
	timeout := 600
	if q.workflow {
		timeout = 3600
	}
	job, err := h.launchSandboxJob(ctx, v, input, q.actor, timeout, q.workflow, &q)
	if err != nil {
		if errors.Is(err, ErrForbidden) {
			return "cancelled", "Command access is no longer available."
		}
		if job.ID == q.id && job.Status == "unknown" {
			return "", ""
		} // recorded, inspect the existing guest job
		return "failed", "Could not start the queued command. Check sandbox access and setup."
	}
	return "", ""
}

func (d *SandboxDispatcher) runQueuedSandboxCommands(ctx context.Context) {
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	var nextCleanup time.Time
	// Claim only when there is a free slot. The SQL head check serializes each
	// sandbox across replicas, without holding a connection during guest I/O.
	const parallelism = 4
	done := make(chan struct{}, parallelism)
	active := 0
	defer func() {
		for active > 0 {
			<-done
			active--
		}
	}()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		case <-d.Server.sandboxCommandsWake:
		case <-done:
			active--
		}
		if time.Now().After(nextCleanup) {
			s := d.Server.service.Store
			// A worker can exit after recording the guest job but before
			// retiring its queue row. Let the durable job answer in that case.
			_, err := s.pool.Exec(ctx, `WITH interrupted AS (
				UPDATE sandbox_command_queue SET state='unknown',failure='Dispatch interrupted. Check job history before retrying.',updated_at=now()
				WHERE state='dispatching' AND updated_at<now()-interval '2 minutes'
				AND NOT EXISTS (SELECT 1 FROM sandbox_jobs j WHERE j.job_id=sandbox_command_queue.job_id AND j.sandbox_id=sandbox_command_queue.sandbox_id)
			) DELETE FROM sandbox_command_queue q USING sandbox_jobs j WHERE q.job_id=j.job_id AND q.sandbox_id=j.sandbox_id
				AND q.state='dispatching' AND q.updated_at<now()-interval '2 minutes'`)
			if err == nil {
				_, err = s.pool.Exec(ctx, `DELETE FROM sandbox_command_queue WHERE state NOT IN ('queued','dispatching') AND updated_at<now()-interval '24 hours'`)
			}
			if err != nil && ctx.Err() == nil {
				slog.Warn("sandbox command cleanup", "error", err)
			}
			nextCleanup = time.Now().Add(time.Minute)
		}
		for active < parallelism && ctx.Err() == nil {
			op, cancel := context.WithTimeout(ctx, 30*time.Second)
			q, found, err := d.Server.service.Store.claimSandboxCommand(op)
			if err != nil || !found {
				cancel()
				if err != nil && ctx.Err() == nil {
					slog.Warn("sandbox command claim", "error", err)
				}
				break
			}
			active++
			go func() {
				defer func() { cancel(); done <- struct{}{} }()
				if err := d.Server.runClaimedSandboxCommand(op, q); err != nil && ctx.Err() == nil {
					slog.Warn("sandbox command dispatch", "error", err)
				}
			}()
		}
	}
}
