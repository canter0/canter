package controlplane

import "context"

func (s *Store) operatorHasFollowup(ctx context.Context, run OperatorRun) (bool, error) {
	var pending bool
	// A new room message is not necessarily a correction. Only a later human
	// request from the same person to the same Wren can supersede this work.
	// Another member, another Wren, or an automated wake keeps its own turn.
	// Preserve a burst of separate command messages even before the model
	// has reached its first tool call, and while the inbox drains after boot.
	err := s.pool.QueryRow(ctx, `SELECT EXISTS(
        SELECT 1 FROM operator_runs next JOIN operator_runs current ON current.id=$2
        WHERE next.conversation_id=$1 AND next.status='queued'
        AND (next.created_at,next.id)>(current.created_at,current.id)
        AND (next.turn_id='' OR next.turn_id<>current.turn_id)
        AND next.origin_kind='human' AND current.origin_kind='human'
        AND next.requester_account_id IS NOT DISTINCT FROM current.requester_account_id
        AND (next.speaker->>'id') IS NOT DISTINCT FROM (current.speaker->>'id')
        AND (`+sandboxInterrupt+` OR (current.sandbox_wait_id IS NULL AND NOT EXISTS (
            SELECT 1 FROM operator_runs waiting
            WHERE waiting.conversation_id=current.conversation_id AND waiting.sandbox_wait_id IS NOT NULL
              AND waiting.requester_account_id IS NOT DISTINCT FROM current.requester_account_id
              AND waiting.speaker->>'id' IS NOT DISTINCT FROM current.speaker->>'id'
              AND waiting.created_at<=current.created_at AND COALESCE(waiting.completed_at,now())>=current.created_at
        ) AND NOT EXISTS (
            SELECT 1 FROM operator_events e
            JOIN operator_runs r ON r.id=e.run_id
            JOIN sandboxes b ON b.id=e.data->>'id'
            WHERE e.conversation_id=current.conversation_id AND e.kind='surface' AND e.data->>'kind'='sandbox'
              AND `+operatorEvidenceScope+` AND NOT b.delete_requested AND NOT b.sleep_requested
              AND (b.phase IN ('queued','provisioning','waking') OR (b.phase='ready' AND b.setup->>'status' IN ('pending','running')))
        )))
    )`, run.ConversationID, run.ID).Scan(&pending)
	return pending, err
}

func (s *Store) yieldOperator(ctx context.Context, run OperatorRun) error {
	if run.wait.ID != "" {
		var pending bool
		if err := s.pool.QueryRow(ctx, `SELECT NOT EXISTS(SELECT 1 FROM operator_tool_calls WHERE run_id=$1 AND call_id=$2)`, run.ID, run.wait.Call).Scan(&pending); err != nil {
			return err
		}
		if pending {
			return s.finishOperator(ctx, run, "completed", "I cancelled the waiting command to handle your new message. It didn’t run.")
		}
	}
	return s.finishOperator(ctx, run, "completed", "I’ll continue with your latest message. Any operation already submitted keeps its own status.")
}
