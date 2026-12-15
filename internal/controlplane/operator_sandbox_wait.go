package controlplane

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

// Return the dispatcher slot while a guest boots. The existing checkpoint holds
// the exact pending tool call. We only enter the non-replayable tool ledger
// after reclaiming the turn and rechecking all normal authorization gates.
var errSandboxTurnParked = errors.New("sandbox command parked")

func sandboxStarting(v Sandbox) bool {
	return !v.SleepRequested && !v.DeleteRequested && (v.Phase == "queued" || v.Phase == "provisioning" || v.Phase == "waking" || (v.Phase == "ready" && sandboxSetupPending(v.Setup)))
}

type sandboxWait struct {
	ID         string
	Generation int
	Call       string
	Until      time.Time
}

func (s *Store) waitForSandbox(ctx context.Context, run OperatorRun, workspace string, call modelToolCall, args map[string]any) error {
	id, _ := args["id"].(string)
	if id == "" {
		return ErrNotFound
	}
	v, err := s.Sandbox(ctx, workspace, id)
	if err != nil {
		return err
	}
	if run.wait.Call == call.ID {
		if run.wait.ID != v.ID || run.wait.Generation != v.Generation || v.SleepRequested || v.DeleteRequested {
			return fmt.Errorf("queued command cancelled because the sandbox changed")
		}
		if !s.now().Before(run.wait.Until) {
			return fmt.Errorf("startup timed out. The queued command was not run")
		}
		if v.Phase != "ready" || v.Setup.Status == "failed" || sandboxSetupPending(v.Setup) {
			return fmt.Errorf("sandbox startup did not complete. The queued command was not run")
		}
		return nil
	}
	if !sandboxStarting(v) {
		return nil
	}
	var input SandboxExecInput
	if json.Unmarshal([]byte(call.Function.Arguments), &input) != nil {
		return ErrConflict
	}
	if _, _, err = validateSandboxCommand(input, 600); err != nil {
		return err
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	res, err := tx.Exec(ctx, `UPDATE operator_runs SET status='queued',lease_token=NULL,lease_expires_at=NULL,
		sandbox_wait_id=$3,sandbox_wait_generation=$4,sandbox_wait_call=$5,sandbox_wait_until=$6
		WHERE id=$1 AND lease_token=$2 AND status='running' AND lease_expires_at>now()`,
		run.ID, run.Lease, v.ID, v.Generation, call.ID, s.now().Add(15*time.Minute))
	if err != nil {
		return err
	}
	if res.RowsAffected() != 1 {
		return ErrConflict
	}
	event, _ := json.Marshal(map[string]any{"name": call.Function.Name, "callId": call.ID, "effect": "sandbox", "status": "running", "waitingForSandbox": true, "step": run.Steps})
	if _, err = tx.Exec(ctx, `INSERT INTO operator_events(conversation_id,run_id,kind,data) VALUES($1,$2,'tool',$3)`, run.ConversationID, run.ID, event); err != nil {
		return err
	}
	if err = tx.Commit(ctx); err != nil {
		return err
	}
	return errSandboxTurnParked
}

// Ordinary follow-up messages line up behind a submitted command. An
// explicit interruption should be handled immediately, even during startup.
// Stop in the composer independently cancels the exact observed request.
const sandboxInterrupt = `EXISTS (
 SELECT 1 FROM operator_messages m WHERE m.run_id=next.id AND m.role='user'
 AND m.content ~* '^[[:space:]]*((please|can you|could you|i want to) +)*(cancel|stop|wait|never ?mind|forget|abort|delete|remove|sleep (the|my|this)|put .* to sleep|do not|don[''’]t|instead|actually)([[:space:]!.,?]|$)'
)`

const sandboxTurnClaimable = `(r.sandbox_wait_id IS NULL OR r.sandbox_wait_until<=now() OR NOT EXISTS(
    SELECT 1 FROM sandboxes sb WHERE sb.id=r.sandbox_wait_id AND sb.generation=r.sandbox_wait_generation
    AND NOT sb.sleep_requested AND NOT sb.delete_requested AND
    (sb.phase IN ('queued','provisioning','waking') OR (sb.phase='ready' AND sb.setup->>'status' IN ('pending','running')))
) OR EXISTS (
    SELECT 1 FROM operator_runs next WHERE next.conversation_id=r.conversation_id AND next.status='queued'
    AND (next.created_at,next.id)>(r.created_at,r.id) AND next.origin_kind='human'
    AND next.requester_account_id IS NOT DISTINCT FROM r.requester_account_id
    AND next.speaker->>'id' IS NOT DISTINCT FROM r.speaker->>'id'
    AND (next.turn_id='' OR next.turn_id<>r.turn_id) AND ` + sandboxInterrupt + `
))`
