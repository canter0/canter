package controlplane

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"time"
)

// Only the account-to-workspace binding from signup establishes personal scope.
// An organization can also be named "Personal" or have just one member.
func ownsPersonalWorkspace(ctx context.Context, q artifactQueryer, workspace, account string) (bool, error) {
	var ok bool
	err := q.QueryRow(ctx, `SELECT EXISTS (
		SELECT 1 FROM account_personal_workspaces p JOIN memberships m USING(account_id,workspace_id)
		WHERE p.workspace_id=$1 AND p.account_id=$2 AND m.role='owner')`, workspace, account).Scan(&ok)
	return ok, err
}

// Implicit activation and account identity are for the owner's own human
// turn in an ordinary private conversation, never a bot wake or a shared chat.
func (s *Store) privateOperatorRequest(ctx context.Context, r OperatorRun, c Conversation) (bool, error) {
	var private bool
	err := s.pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM operator_conversations c
 JOIN operator_runs r ON r.conversation_id=c.id
 WHERE c.id=$1 AND c.workspace_id=$2 AND c.account_id=$3 AND r.id=$4
 AND r.origin_kind='human' AND r.speaker->>'id' IS NULL
 AND COALESCE(r.requester_account_id,c.account_id)=c.account_id
 AND NOT EXISTS (SELECT 1 FROM conversation_shares WHERE conversation_id=c.id)
 AND NOT EXISTS (SELECT 1 FROM wren_rooms WHERE conversation_id=c.id)
 AND NOT EXISTS (SELECT 1 FROM wren_shared_chats WHERE conversation_id=c.id)
 AND NOT EXISTS (SELECT 1 FROM wrens WHERE conversation_id=c.id)
 AND NOT EXISTS (SELECT 1 FROM wren_jobs WHERE child_conversation_id=c.id))`, c.ID, c.WorkspaceID, c.AccountID, r.ID).Scan(&private)
	return private, err
}

type sandboxOffer struct {
	Available   bool             `json:"available"`
	Usage       sandboxFreeUsage `json:"freeUsage"`
	IdleSeconds int              `json:"idleSeconds"`
	Existing    *personalSandbox `json:"existing,omitempty"`
}

type personalSandbox struct {
	ID    string `json:"id"`
	Phase string `json:"phase"`
}

// This is a read, even for a workspace that has never enabled the product.
// The create transaction enforces the actual limits again.
func (h *HTTPServer) personalSandboxOffer(ctx context.Context, workspace, account string) (sandboxOffer, error) {
	var offer sandboxOffer
	cfg, store := h.config.Sandboxes, h.service.Store
	if _, ok := h.service.Engine.(VPSEngine); !ok || !cfg.Enabled || h.config.Secrets == nil || account == "" {
		return offer, nil
	}
	personal, err := ownsPersonalWorkspace(ctx, store.pool, workspace, account)
	if err != nil || !personal {
		return offer, err
	}
	// Suggest a single unambiguous target. Checking for saved work must never
	// wake a computer, refresh its idle timer or expose its snapshot metadata.
	var count int
	var box personalSandbox
	err = store.pool.QueryRow(ctx, `SELECT count(*), COALESCE(max(id), ''),
		COALESCE(max(phase) FILTER (WHERE NOT delete_requested AND NOT sleep_requested
			AND (phase='ready' OR (phase='asleep' AND current_snapshot_id IS NOT NULL))), '')
		FROM sandboxes WHERE workspace_id=$1 AND tier='free' AND phase<>'deleted'`,
		workspace).Scan(&count, &box.ID, &box.Phase)
	if err != nil {
		return offer, err
	}
	if count != 0 {
		if count == 1 && box.Phase != "" {
			offer.Existing = &box
		}
		return offer, nil
	}
	offer.Usage, err = cfg.freeUsage(ctx, store.pool, workspace, store.now())
	offer.Available = err == nil && !offer.Usage.exhausted()
	offer.IdleSeconds = int(cfg.idleSleep() / time.Second)
	return offer, err
}

// A submitted starter draft is an ordinary, authorized tool call. Viewing the
// suggestion, editing it, or merely asking about pricing must not start compute.
const freeSandboxPrompt = "Start a free Linux sandbox in my personal workspace."

func (o *OperatorRuntime) startPersonalSandbox(ctx context.Context, run OperatorRun, c Conversation, p Principal) error {
	s := o.Server.service.Store
	personal, err := ownsPersonalWorkspace(ctx, s.pool, c.WorkspaceID, c.AccountID)
	if err != nil {
		return err
	}
	if !personal {
		return s.finishOperator(ctx, run, "completed", "Switch to your personal workspace to start this free sandbox. Nothing was created here.")
	}
	// Two tabs showing the same offer should converge on a single allocation.
	// A later visit after deletion must be able to start a fresh one.
	var deleted int
	var existing string
	if err = s.pool.QueryRow(ctx, `SELECT count(*) FILTER (WHERE phase='deleted'),
		COALESCE(max(id) FILTER (WHERE phase<>'deleted'),'') FROM sandboxes
		WHERE workspace_id=$1 AND tier='free'`, c.WorkspaceID).Scan(&deleted, &existing); err != nil {
		return err
	}
	if existing != "" {
		if err = o.surface(ctx, run, OperatorSurface{Kind: "sandbox", ID: existing}); err != nil {
			return err
		}
		return s.finishOperator(ctx, run, "completed", "You already have a free sandbox. You can check its status here or ask me to run a command.")
	}
	call := modelToolCall{ID: "free_sandbox", Type: "function"}
	call.Function.Name = "canter_sandbox_create"
	call.Function.Arguments = fmt.Sprintf(`{"name":"my-sandbox","size":"free-1x1","idempotencyKey":"personal-free-starter-%d"}`, deleted)
	result, err := o.executeTool(ctx, run, c, p, call)
	if err != nil {
		return err
	}
	var out struct {
		ID    string `json:"id"`
		Phase string `json:"phase"`
		Error string `json:"error"`
	}
	if err = json.Unmarshal(result, &out); err != nil {
		return err
	}
	if out.Error != "" {
		return s.finishOperator(ctx, run, "completed", "I couldn't confirm a free sandbox start. "+out.Error)
	}
	if !validSandboxSurfaceID(out.ID) {
		return fmt.Errorf("missing sandbox receipt")
	}
	response := "Your free Linux sandbox is starting. Send a command now and I’ll run it when the sandbox is ready."
	if out.Phase == "ready" {
		response = "Your free Linux sandbox is ready. Send a command here to run it."
	}
	return s.finishOperator(ctx, run, "completed", response)
}

var freeComputeRequest = regexp.MustCompile(`(?i)\b(free|no[ -]cost|zero[ -]cost|without paying)\b|\$0(?:\.00)?(?:\s|$)`)

var freeComputeAction = regexp.MustCompile(`(?i)\b(start|launch|create|spin up|provision|set up|make|give|activate|enable|get me|run|deploy|build|try|use)\b`)
var freeComputeQuestion = regexp.MustCompile(`(?i)^\s*(how|why|what|when|where|which|does|is|are|can i|could i|do (you|i)|tell me|explain|show me|don't|don’t|do not|no)\b|\b(don't|don’t|do not|never|without)\s+(start|create|enable|launch|provision|run)\b`)

// Keep the user's explicit budget binding even when the model chooses a paid
// tool. Inspect only the current human message, never tool output or history.
func (s *Store) guardFreeCompute(ctx context.Context, r OperatorRun, tool string, args map[string]any) error {
	enabling := tool == "canter_enable_product" && args["product"] == "sandboxes"
	if !enabling && tool != "canter_prepare_vps" && tool != "canter_sandbox_create" {
		return nil
	}
	var message string
	err := s.pool.QueryRow(ctx, `SELECT COALESCE((SELECT content FROM operator_messages WHERE run_id=$1 AND role='user'),'')`, r.ID).Scan(&message)
	if err != nil {
		return err
	}
	if !freeComputeRequest.MatchString(message) {
		return nil
	}
	if !enabling && (tool == "canter_prepare_vps" || args["size"] != "free-1x1") {
		return fmt.Errorf("this request mentions free compute. Do not propose a paid machine. Offer a free Linux sandbox instead and wait for a start request")
	}
	if !freeComputeAction.MatchString(message) || freeComputeQuestion.MatchString(message) {
		return fmt.Errorf("explain the free sandbox and ask whether to start it first")
	}
	return nil
}
