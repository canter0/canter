package controlplane

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/canter0/canter/internal/wrencomputer"
	"github.com/canter0/canter/sdk"
	"github.com/jackc/pgx/v5"
)

// Standby agents are pre-installed agent CLIs (starting with Claude Code) that
// live inside a free-1x1 sandbox. A human signs in once through a live
// terminal, Canter verifies the sign-in, checkpoints the VM, and freezes it to
// $0 idle cost. Operator tools wake it on demand. The setup code and setup
// token are single-purpose one-way secrets: only hashes ever reach the
// database, and neither is ever returned by status reads.
type StandbyAgent struct {
	ID             string     `json:"id"`
	WorkspaceID    string     `json:"workspaceId"`
	OwnerAccountID string     `json:"ownerAccountId"`
	Provider       string     `json:"provider"`
	Name           string     `json:"name"`
	SandboxID      string     `json:"sandboxId,omitempty"`
	Status         string     `json:"status"`
	StatusDetail   string     `json:"statusDetail,omitempty"`
	VerifiedAt     *time.Time `json:"verifiedAt,omitempty"`
	LastUsedAt     *time.Time `json:"lastUsedAt,omitempty"`
	CreatedAt      time.Time  `json:"createdAt"`
	UpdatedAt      time.Time  `json:"updatedAt"`
}

const (
	standbySetupCodeLifetime  = 10 * time.Minute
	standbySetupTokenLifetime = 30 * time.Minute
)

const standbyAgentColumns = `id,workspace_id,owner_account_id,provider,name,COALESCE(sandbox_id,''),status,status_detail,verified_at,last_used_at,created_at,updated_at`

func scanStandbyAgent(row pgx.Row) (StandbyAgent, error) {
	var out StandbyAgent
	err := row.Scan(&out.ID, &out.WorkspaceID, &out.OwnerAccountID, &out.Provider, &out.Name, &out.SandboxID, &out.Status, &out.StatusDetail, &out.VerifiedAt, &out.LastUsedAt, &out.CreatedAt, &out.UpdatedAt)
	return out, err
}

// CreateStandbyAgent records a pending CLI setup with a ten-minute one-time
// human code. The plaintext code is returned once and only its hash persists.
func (s *Store) CreateStandbyAgent(ctx context.Context, workspaceID, ownerAccountID, provider, name string) (StandbyAgent, string, time.Time, error) {
	id, err := newID("sba_")
	if err != nil {
		return StandbyAgent{}, "", time.Time{}, err
	}
	code, err := newUserCode()
	if err != nil {
		return StandbyAgent{}, "", time.Time{}, err
	}
	now := s.now()
	expires := now.Add(standbySetupCodeLifetime)
	_, err = s.pool.Exec(ctx, `INSERT INTO standby_agents(id,workspace_id,owner_account_id,provider,name,status,status_detail,setup_code_hash,setup_code_expires_at,created_at,updated_at) VALUES($1,$2,$3,$4,$5,'pending_cli','',$6,$7,$8,$8)`, id, workspaceID, ownerAccountID, provider, name, secretHash(strings.ToUpper(code)), expires, now)
	if err != nil {
		return StandbyAgent{}, "", time.Time{}, err
	}
	return StandbyAgent{ID: id, WorkspaceID: workspaceID, OwnerAccountID: ownerAccountID, Provider: provider, Name: name, Status: "pending_cli", CreatedAt: now, UpdatedAt: now}, code, expires, nil
}

func (s *Store) StandbyAgents(ctx context.Context, workspaceID, ownerAccountID string) ([]StandbyAgent, error) {
	rows, err := s.pool.Query(ctx, `SELECT `+standbyAgentColumns+` FROM standby_agents WHERE workspace_id=$1 AND owner_account_id=$2 ORDER BY created_at DESC, id`, workspaceID, ownerAccountID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []StandbyAgent{}
	for rows.Next() {
		agent, err := scanStandbyAgent(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, agent)
	}
	return out, rows.Err()
}

// StandbyAgent reads one row; owner is part of the predicate so a second
// member of the workspace sees not-found, never a peer's setup state.
func (s *Store) StandbyAgent(ctx context.Context, workspaceID, ownerAccountID, id string) (StandbyAgent, error) {
	agent, err := scanStandbyAgent(s.pool.QueryRow(ctx, `SELECT `+standbyAgentColumns+` FROM standby_agents WHERE id=$1 AND workspace_id=$2 AND owner_account_id=$3`, id, workspaceID, ownerAccountID))
	if errors.Is(err, pgx.ErrNoRows) {
		return StandbyAgent{}, ErrNotFound
	}
	return agent, err
}

func (s *Store) standbyAgentBySetupCode(ctx context.Context, code string) (StandbyAgent, error) {
	agent, err := scanStandbyAgent(s.pool.QueryRow(ctx, `SELECT `+standbyAgentColumns+` FROM standby_agents WHERE setup_code_hash=$1 AND setup_code_expires_at>$2`, secretHash(strings.ToUpper(strings.TrimSpace(code))), s.now()))
	if errors.Is(err, pgx.ErrNoRows) {
		return StandbyAgent{}, ErrNotFound
	}
	return agent, err
}

func (s *Store) standbyAgentBySetupToken(ctx context.Context, token string) (StandbyAgent, error) {
	agent, err := scanStandbyAgent(s.pool.QueryRow(ctx, `SELECT `+standbyAgentColumns+` FROM standby_agents WHERE setup_token_hash=$1 AND setup_token_expires_at>$2`, secretHash(strings.TrimSpace(token)), s.now()))
	if errors.Is(err, pgx.ErrNoRows) {
		return StandbyAgent{}, ErrNotFound
	}
	return agent, err
}

// standbySetupTokenValid re-checks the token hash inside a terminal lease so a
// discarded or expired setup cannot keep a live session.
func (s *Store) standbySetupTokenValid(ctx context.Context, id, token string) bool {
	var found bool
	err := s.pool.QueryRow(ctx, `SELECT true FROM standby_agents WHERE id=$1 AND setup_token_hash=$2 AND setup_token_expires_at>$3`, id, secretHash(token), s.now()).Scan(&found)
	return err == nil && found
}

// exchangeStandbySetup atomically burns the one-time code and issues the
// 30-minute bearer setup token. A replayed or expired code changes nothing.
func (s *Store) exchangeStandbySetup(ctx context.Context, id, expectedCode string) (string, time.Time, error) {
	token, err := newSecret("cst_", 24)
	if err != nil {
		return "", time.Time{}, err
	}
	expires := s.now().Add(standbySetupTokenLifetime)
	result, err := s.pool.Exec(ctx, `UPDATE standby_agents SET setup_code_hash=NULL,setup_code_expires_at=NULL,setup_token_hash=$2,setup_token_expires_at=$3,updated_at=$4 WHERE id=$1 AND setup_code_hash=$5 AND setup_code_expires_at>$4`, id, secretHash(token), expires, s.now(), secretHash(strings.ToUpper(strings.TrimSpace(expectedCode))))
	if err != nil {
		return "", time.Time{}, err
	}
	if result.RowsAffected() == 0 {
		return "", time.Time{}, ErrConflict
	}
	return token, expires, nil
}

func (s *Store) updateStandbyAgentStatus(ctx context.Context, id, status, detail string) error {
	_, err := s.pool.Exec(ctx, `UPDATE standby_agents SET status=$2,status_detail=$3,updated_at=$4 WHERE id=$1`, id, status, detail, s.now())
	return err
}

// transitionStandbyAgent performs a compare-and-set status move so concurrent
// polls cannot launch the install twice.
func (s *Store) transitionStandbyAgent(ctx context.Context, id, from, to, detail string) (bool, error) {
	result, err := s.pool.Exec(ctx, `UPDATE standby_agents SET status=$3,status_detail=$4,updated_at=$5 WHERE id=$1 AND status=$2`, id, from, to, detail, s.now())
	return result.RowsAffected() == 1, err
}

func (s *Store) bindStandbySandbox(ctx context.Context, id, sandboxID, status, detail string) error {
	_, err := s.pool.Exec(ctx, `UPDATE standby_agents SET sandbox_id=$2,status=$3,status_detail=$4,updated_at=$5 WHERE id=$1`, id, sandboxID, status, detail, s.now())
	return err
}

func (s *Store) markStandbyVerified(ctx context.Context, id, status, detail string) error {
	_, err := s.pool.Exec(ctx, `UPDATE standby_agents SET status=$2,status_detail=$3,verified_at=$4,updated_at=$4 WHERE id=$1`, id, status, detail, s.now())
	return err
}

func (s *Store) touchStandbyAgentUsed(ctx context.Context, id string) {
	_, _ = s.pool.Exec(ctx, `UPDATE standby_agents SET last_used_at=$2,updated_at=$2 WHERE id=$1`, id, s.now())
}

// DeleteStandbyAgent removes the row and returns the last bound sandbox ID so
// the caller can request teardown of the guest.
func (s *Store) DeleteStandbyAgent(ctx context.Context, workspaceID, ownerAccountID, id string) (string, error) {
	var sandboxID string
	err := s.pool.QueryRow(ctx, `DELETE FROM standby_agents WHERE id=$1 AND workspace_id=$2 AND owner_account_id=$3 RETURNING COALESCE(sandbox_id,'')`, id, workspaceID, ownerAccountID).Scan(&sandboxID)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", ErrNotFound
	}
	return sandboxID, err
}

// reconcileStandbyStatus folds the live sandbox phase into the persisted
// standby status so frozen/waking states stay truthful after restarts.
func (h *HTTPServer) reconcileStandbyStatus(ctx context.Context, agent StandbyAgent) (StandbyAgent, Sandbox) {
	if agent.SandboxID == "" {
		return agent, Sandbox{}
	}
	v, err := h.service.Store.Sandbox(ctx, agent.WorkspaceID, agent.SandboxID)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			agent.Status, agent.StatusDetail = "failed", "Sandbox was deleted."
			_ = h.service.Store.updateStandbyAgentStatus(ctx, agent.ID, agent.Status, agent.StatusDetail)
		}
		return agent, Sandbox{}
	}
	var status, detail string
	switch v.Phase {
	case "asleep":
		if agent.VerifiedAt != nil {
			status = "frozen"
		}
	case "sleeping":
		status = "freezing"
	case "waking":
		status = "waking"
	case "failed", "save_failed", "deleted", "deleting":
		status = "failed"
		detail = v.Failure
		if detail == "" {
			detail = "Sandbox is " + v.Phase + "."
		}
	}
	if status != "" && status != agent.Status {
		agent.Status, agent.StatusDetail = status, detail
		_ = h.service.Store.updateStandbyAgentStatus(ctx, agent.ID, status, detail)
	}
	return agent, v
}

// workspaceStandbyAgents handles /v1/workspaces/{ws}/standby-agents[/{id}].
// Rows are strictly owner-scoped: another workspace member sees 404, never a
// peer's standby setup.
func (h *HTTPServer) workspaceStandbyAgents(w http.ResponseWriter, r *http.Request, p Principal, workspaceID string, parts []string) {
	if p.Account == nil {
		writeStoreError(w, ErrUnauthorized)
		return
	}
	owner := p.Account.ID
	if len(parts) == 0 {
		switch r.Method {
		case http.MethodGet:
			agents, err := h.service.Store.StandbyAgents(r.Context(), workspaceID, owner)
			if err != nil {
				writeStoreError(w, err)
				return
			}
			for i := range agents {
				agents[i], _ = h.reconcileStandbyStatus(r.Context(), agents[i])
			}
			writeJSON(w, http.StatusOK, map[string]any{"standbyAgents": agents})
		case http.MethodPost:
			if err := h.allowWorkspace(r, p, workspaceID, true); err != nil {
				writeStoreError(w, err)
				return
			}
			var input struct {
				Provider string `json:"provider"`
				Name     string `json:"name"`
			}
			if !decodeLimit(w, r, &input, 4<<10) {
				return
			}
			input.Provider = strings.ToLower(strings.TrimSpace(input.Provider))
			if input.Provider == "" {
				input.Provider = "claude"
			}
			if input.Provider != "claude" {
				writeStoreError(w, fmt.Errorf("%w: only the claude standby provider is available", ErrConflict))
				return
			}
			name := strings.TrimSpace(input.Name)
			if name == "" {
				name = "Claude Code"
			}
			if len(name) > 80 || strings.ContainsAny(name, "\x00\r\n") {
				writeStoreError(w, fmt.Errorf("%w: standby agent name must be 1-80 characters", ErrConflict))
				return
			}
			agent, code, expires, err := h.service.Store.CreateStandbyAgent(r.Context(), workspaceID, owner, input.Provider, name)
			if err != nil {
				writeStoreError(w, err)
				return
			}
			_ = h.service.Store.Audit(r.Context(), workspaceID, p.Actor, "standby_agent.created", agent.ID, map[string]any{"provider": agent.Provider})
			writeJSON(w, http.StatusCreated, map[string]any{"agent": agent, "setupCode": code, "expiresAt": expires})
		default:
			methodNotAllowed(w)
		}
		return
	}
	if len(parts) != 1 {
		writeStoreError(w, ErrNotFound)
		return
	}
	agent, err := h.service.Store.StandbyAgent(r.Context(), workspaceID, owner, parts[0])
	if err != nil {
		writeStoreError(w, err)
		return
	}
	switch r.Method {
	case http.MethodGet:
		agent, _ = h.reconcileStandbyStatus(r.Context(), agent)
		writeJSON(w, http.StatusOK, map[string]any{"agent": agent})
	case http.MethodDelete:
		sandboxID, err := h.service.Store.DeleteStandbyAgent(r.Context(), workspaceID, owner, agent.ID)
		if err != nil {
			writeStoreError(w, err)
			return
		}
		if sandboxID != "" {
			if err := h.RequestSandboxDelete(r.Context(), workspaceID, sandboxID, sdk.ActorRef{Kind: "human", ID: owner}); err != nil && !errors.Is(err, ErrNotFound) && !errors.Is(err, ErrConflict) {
				writeStoreError(w, err)
				return
			}
		}
		_ = h.service.Store.Audit(r.Context(), workspaceID, p.Actor, "standby_agent.deleted", agent.ID, nil)
		writeJSON(w, http.StatusOK, map[string]any{"deleted": true})
	default:
		methodNotAllowed(w)
	}
}

// standbySetups handles the unauthenticated-by-cookie CLI setup protocol under
// /v1/standby-setups. The one-time code exchanges into a bearer setup token;
// every later call authenticates with Authorization: Bearer cst_...
func (h *HTTPServer) standbySetups(w http.ResponseWriter, r *http.Request, parts []string) {
	if len(parts) == 1 && parts[0] == "exchange" && r.Method == http.MethodPost {
		h.standbySetupExchange(w, r)
		return
	}
	if len(parts) == 0 {
		writeStoreError(w, ErrNotFound)
		return
	}
	token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !ok || !strings.HasPrefix(token, "cst_") {
		writeStoreError(w, ErrUnauthorized)
		return
	}
	agent, err := h.service.Store.standbyAgentBySetupToken(r.Context(), token)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	if agent.ID != parts[0] {
		writeStoreError(w, ErrForbidden)
		return
	}
	rest := parts[1:]
	if len(rest) == 0 {
		if r.Method == http.MethodGet {
			h.standbySetupStatus(w, r, agent)
			return
		}
		if r.Method == http.MethodDelete {
			h.standbySetupDiscard(w, r, agent)
			return
		}
		writeStoreError(w, ErrNotFound)
		return
	}
	switch rest[0] {
	case "terminal":
		h.standbySetupTerminal(w, r, agent, token, rest[1:])
	case "finish":
		if len(rest) != 1 || r.Method != http.MethodPost {
			writeStoreError(w, ErrNotFound)
			return
		}
		h.standbySetupFinish(w, r, agent)
	default:
		writeStoreError(w, ErrNotFound)
	}
}

// standbySetupExchange burns the one-time code, enables Sandboxes for the
// workspace through the owner's authority, and queues the free-1x1 guest.
func (h *HTTPServer) standbySetupExchange(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Code string `json:"code"`
	}
	if !decodeLimit(w, r, &input, 4<<10) {
		return
	}
	code := strings.ToUpper(strings.TrimSpace(input.Code))
	if code == "" {
		writeStoreError(w, fmt.Errorf("%w: a setup code is required", ErrConflict))
		return
	}
	agent, err := h.service.Store.standbyAgentBySetupCode(r.Context(), code)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	token, _, err := h.service.Store.exchangeStandbySetup(r.Context(), agent.ID, code)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	fail := func(err error) {
		_ = h.service.Store.updateStandbyAgentStatus(r.Context(), agent.ID, "failed", err.Error())
		writeStoreError(w, err)
	}
	// The owner who created the setup is the membership authority; a revoked
	// membership stops allocation here rather than billing a stranger.
	if err := h.service.Store.RequireWorkspaceWriter(r.Context(), agent.WorkspaceID, agent.OwnerAccountID); err != nil {
		fail(err)
		return
	}
	actor := sdk.ActorRef{Kind: "human", ID: agent.OwnerAccountID}
	if err := h.service.Store.EnableWorkspaceProduct(r.Context(), agent.WorkspaceID, "sandboxes", actor); err != nil {
		fail(err)
		return
	}
	sandbox, err := h.CreateSandbox(r.Context(), agent.WorkspaceID, agent.OwnerAccountID, actor, SandboxCreateInput{
		Name:           "standby-" + agent.Provider + "-" + agent.ID[len(agent.ID)-6:],
		Size:           "free-1x1",
		Labels:         map[string]string{"canter.standby-agent": agent.Provider, "canter.standby-id": agent.ID},
		IdempotencyKey: "standby-" + agent.ID,
	})
	if err != nil {
		fail(err)
		return
	}
	if err := h.service.Store.bindStandbySandbox(r.Context(), agent.ID, sandbox.ID, "provisioning", "Booting 1 GiB sandbox…"); err != nil {
		fail(err)
		return
	}
	agent.SandboxID, agent.Status, agent.StatusDetail = sandbox.ID, "provisioning", "Booting 1 GiB sandbox…"
	writeJSON(w, http.StatusOK, map[string]any{"setupToken": token, "agent": agent})
}

// standbySetupStatus reports sandbox progress and starts the one-time CLI
// install as soon as the guest first reports ready.
func (h *HTTPServer) standbySetupStatus(w http.ResponseWriter, r *http.Request, agent StandbyAgent) {
	agent, v := h.reconcileStandbyStatus(r.Context(), agent)
	if agent.Status == "provisioning" && v.Phase == "ready" {
		moved, err := h.service.Store.transitionStandbyAgent(r.Context(), agent.ID, "provisioning", "installing", "Pre-installing Claude Code…")
		if err == nil && moved {
			agent.Status, agent.StatusDetail = "installing", "Pre-installing Claude Code…"
			go h.installStandbyAgent(agent.ID, agent.WorkspaceID, agent.SandboxID)
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"agent": agent, "sandboxPhase": v.Phase})
}

// installStandbyAgent runs once per standby agent inside a bounded background
// context: install the official Claude Code CLI if absent, drop the login
// helper, then park the agent at awaiting_login for the human's terminal.
func (h *HTTPServer) installStandbyAgent(agentID, workspaceID, sandboxID string) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	fail := func(detail string) {
		if len(detail) > 400 {
			detail = detail[len(detail)-400:]
		}
		_ = h.service.Store.updateStandbyAgentStatus(context.Background(), agentID, "failed", detail)
	}
	v, err := h.service.Store.Sandbox(ctx, workspaceID, sandboxID)
	if err != nil {
		fail(err.Error())
		return
	}
	client, err := h.sandboxClient(ctx, v)
	if err != nil {
		fail(err.Error())
		return
	}
	defer client.Close()
	finish, err := h.runStandbyJob(ctx, client, `set -eu
mkdir -p "$HOME/.local/bin"
export PATH="$HOME/.local/bin:$PATH"
if ! command -v claude >/dev/null 2>&1; then
  curl -fsSL https://claude.ai/install.sh | bash
  export PATH="$HOME/.local/bin:$PATH"
fi
claude --version`, "/home/wren", 280)
	if err != nil || finish.ExitCode == nil || *finish.ExitCode != 0 {
		detail := strings.TrimSpace(finish.Output)
		if err != nil {
			detail = err.Error()
		}
		fail("Claude Code install failed: " + detail)
		return
	}
	login := `#!/bin/bash
export PATH="$HOME/.local/bin:$PATH"
clear
printf '\n  Canter Standby — Claude Code\n  Sign in below. When done, type /exit or press Ctrl-D to freeze your agent.\n\n'
exec claude
`
	if _, err := client.WriteFile(ctx, "/home/wren/.local/bin/canter-claude-login", []byte(login)); err != nil {
		fail("could not write login helper: " + err.Error())
		return
	}
	finish, err = h.runStandbyJob(ctx, client, `chmod 755 "$HOME/.local/bin/canter-claude-login"`, "/home/wren", 30)
	if err != nil || finish.ExitCode == nil || *finish.ExitCode != 0 {
		fail("could not prepare login helper: " + strings.TrimSpace(finish.Output))
		return
	}
	_ = h.service.Store.updateStandbyAgentStatus(context.Background(), agentID, "awaiting_login", "Ready for sign-in")
}

// runStandbyJob starts a guest job and polls it to a terminal state.
func (h *HTTPServer) runStandbyJob(ctx context.Context, client sandboxAgentClient, command, directory string, timeoutSeconds int) (wrencomputer.Job, error) {
	jobID, err := newID("job_")
	if err != nil {
		return wrencomputer.Job{}, err
	}
	job, err := client.StartJob(ctx, wrencomputer.JobRequest{ID: jobID, Command: command, Directory: directory, TimeoutSeconds: timeoutSeconds, Sandbox: true})
	if err != nil {
		return wrencomputer.Job{}, err
	}
	for job.Status == "starting" || job.Status == "running" {
		select {
		case <-ctx.Done():
			return job, ctx.Err()
		case <-time.After(500 * time.Millisecond):
		}
		job, err = client.Job(ctx, jobID)
		if err != nil {
			return job, err
		}
	}
	return job, nil
}

// standbySetupTerminal handles the setup-token-scoped PTY routes so the human
// signs into the CLI inside the real guest, not a simulated one.
func (h *HTTPServer) standbySetupTerminal(w http.ResponseWriter, r *http.Request, agent StandbyAgent, token string, parts []string) {
	agent, v := h.reconcileStandbyStatus(r.Context(), agent)
	h.terminalsOnce.Do(func() {
		h.terminals = newTerminalManager(h.service.Store, h.openSandboxTerminal)
	})
	if len(parts) == 0 && r.Method == http.MethodPost {
		if agent.Status != "awaiting_login" || v.Phase != "ready" {
			writeStoreError(w, ErrConflict)
			return
		}
		validate := func(ctx context.Context) error {
			if !h.service.Store.standbySetupTokenValid(ctx, agent.ID, token) {
				return ErrUnauthorized
			}
			return nil
		}
		session, err := h.terminals.open(r.Context(), v, agent.OwnerAccountID, validate)
		if err != nil {
			writeStoreError(w, err)
			return
		}
		writeJSON(w, http.StatusCreated, map[string]any{"id": session.id})
		return
	}
	if len(parts) < 1 {
		writeStoreError(w, ErrNotFound)
		return
	}
	session := h.terminals.get(agent.SandboxID, agent.OwnerAccountID, parts[0])
	if session == nil {
		writeStoreError(w, ErrNotFound)
		return
	}
	action := ""
	if len(parts) == 2 {
		action = parts[1]
	}
	h.serveTerminalSession(w, r, session, v, action)
}

// standbySetupFinish verifies the CLI sign-in inside the guest, then asks the
// dispatcher to checkpoint and stop the VM so idle cost returns to zero.
func (h *HTTPServer) standbySetupFinish(w http.ResponseWriter, r *http.Request, agent StandbyAgent) {
	agent, v := h.reconcileStandbyStatus(r.Context(), agent)
	if v.Phase != "ready" || agent.SandboxID == "" {
		writeStoreError(w, ErrConflict)
		return
	}
	_ = h.service.Store.updateStandbyAgentStatus(r.Context(), agent.ID, "verifying", "Verifying Claude Code sign-in…")
	ctx, cancel := context.WithTimeout(r.Context(), 60*time.Second)
	defer cancel()
	client, err := h.sandboxClient(ctx, v)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	defer client.Close()
	job, err := h.runStandbyJob(ctx, client, `export PATH="$HOME/.local/bin:$PATH"
if claude auth status >/dev/null 2>&1; then
  echo "AUTH_OK"
  exit 0
fi
if [ -s "$HOME/.claude/.credentials.json" ] || grep -q '"oauthAccount"' "$HOME/.claude.json" 2>/dev/null; then
  echo "AUTH_OK"
  exit 0
fi
echo "AUTH_MISSING"
exit 1`, "/home/wren", 30)
	if err != nil {
		_ = h.service.Store.updateStandbyAgentStatus(r.Context(), agent.ID, "awaiting_login", "Verification could not reach the sandbox. Try finishing again.")
		writeStoreError(w, err)
		return
	}
	if job.ExitCode != nil && *job.ExitCode == 0 && strings.Contains(job.Output, "AUTH_OK") {
		_ = h.service.Store.markStandbyVerified(r.Context(), agent.ID, "freezing", "Saving encrypted snapshot & shutting down VM…")
		if err := h.RequestSandboxSleep(r.Context(), agent.WorkspaceID, agent.SandboxID, sdk.ActorRef{Kind: "human", ID: agent.OwnerAccountID}); err != nil && !errors.Is(err, ErrNotFound) && !errors.Is(err, ErrConflict) {
			writeStoreError(w, err)
			return
		}
		agent.Status, agent.StatusDetail = "freezing", "Saving encrypted snapshot & shutting down VM…"
		now := h.service.Store.now()
		agent.VerifiedAt = &now
		writeJSON(w, http.StatusOK, map[string]any{"verified": true, "agent": agent})
		return
	}
	_ = h.service.Store.updateStandbyAgentStatus(r.Context(), agent.ID, "awaiting_login", "Claude Code sign-in was not completed. Reconnect to try again or discard this sandbox.")
	agent.Status, agent.StatusDetail = "awaiting_login", "Claude Code sign-in was not completed. Reconnect to try again or discard this sandbox."
	writeJSON(w, http.StatusOK, map[string]any{"verified": false, "agent": agent})
}

// standbySetupDiscard burns the setup token, removes the row, and asks for the
// guest to be deleted so nothing keeps billing after an abandoned setup.
func (h *HTTPServer) standbySetupDiscard(w http.ResponseWriter, r *http.Request, agent StandbyAgent) {
	sandboxID, err := h.service.Store.DeleteStandbyAgent(r.Context(), agent.WorkspaceID, agent.OwnerAccountID, agent.ID)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	if sandboxID != "" {
		if err := h.RequestSandboxDelete(r.Context(), agent.WorkspaceID, sandboxID, sdk.ActorRef{Kind: "human", ID: agent.OwnerAccountID}); err != nil && !errors.Is(err, ErrNotFound) && !errors.Is(err, ErrConflict) {
			writeStoreError(w, err)
			return
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"deleted": true})
}

// standbyAgentsToolList backs canter_standby_agents_list: the caller's own
// standby CLIs in this workspace, never another member's.
func (h *HTTPServer) standbyAgentsToolList(ctx context.Context, workspace, account string) (any, error) {
	if account == "" {
		return nil, ErrForbidden
	}
	agents, err := h.service.Store.StandbyAgents(ctx, workspace, account)
	if err != nil {
		return nil, err
	}
	items := make([]map[string]any, 0, len(agents))
	for _, agent := range agents {
		agent, _ = h.reconcileStandbyStatus(ctx, agent)
		items = append(items, map[string]any{"id": agent.ID, "name": agent.Name, "provider": agent.Provider, "status": agent.Status, "sandboxId": agent.SandboxID})
	}
	return map[string]any{"standbyAgents": items}, nil
}

type standbyRunInput struct {
	ID             string `json:"id"`
	Prompt         string `json:"prompt"`
	Directory      string `json:"directory"`
	TimeoutSeconds int    `json:"timeoutSeconds"`
	SleepAfter     *bool  `json:"sleepAfter"`
}

// standbyAgentToolRun backs canter_standby_agent_run: wake the frozen guest,
// run the CLI headlessly with the prompt delivered by file (never interpolated
// into shell), then re-freeze so idle cost returns to zero.
func (h *HTTPServer) standbyAgentToolRun(ctx context.Context, workspace, account string, actor sdk.ActorRef, raw json.RawMessage) (any, error) {
	if account == "" {
		return nil, ErrForbidden
	}
	var args standbyRunInput
	if err := json.Unmarshal(raw, &args); err != nil {
		return nil, fmt.Errorf("invalid tool arguments: %w", err)
	}
	prompt := strings.TrimSpace(args.Prompt)
	if prompt == "" || len(prompt) > 32768 {
		return nil, fmt.Errorf("%w: prompt is required (up to 32 KiB)", ErrConflict)
	}
	sleepAfter := args.SleepAfter == nil || *args.SleepAfter
	timeout := args.TimeoutSeconds
	if timeout == 0 {
		timeout = 300
	}
	if timeout < 10 || timeout > 1800 {
		return nil, fmt.Errorf("%w: timeoutSeconds must be 10-1800", ErrConflict)
	}
	directory, err := sandboxFilePath(args.Directory)
	if err != nil {
		return nil, err
	}
	agent, err := h.service.Store.StandbyAgent(ctx, workspace, account, args.ID)
	if err != nil {
		return nil, err
	}
	if agent.VerifiedAt == nil {
		return nil, fmt.Errorf("%w: standby agent has not finished sign-in verification", ErrConflict)
	}
	if agent.SandboxID == "" {
		return nil, fmt.Errorf("%w: standby agent has no sandbox", ErrConflict)
	}
	v, err := h.service.Store.Sandbox(ctx, workspace, agent.SandboxID)
	if err != nil {
		return nil, err
	}
	if v.Phase == "asleep" {
		if err := h.RequestSandboxWake(ctx, workspace, v.ID, account, actor); err != nil && !errors.Is(err, ErrConflict) {
			return nil, err
		}
	}
	deadline := time.Now().Add(120 * time.Second)
	for v.Phase != "ready" {
		if v.Phase == "deleted" || v.Phase == "failed" || v.Phase == "save_failed" {
			return nil, fmt.Errorf("%w: standby sandbox is %s", ErrConflict, v.Phase)
		}
		if time.Now().After(deadline) {
			return nil, fmt.Errorf("%w: standby sandbox did not wake in time (still %s)", ErrConflict, v.Phase)
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(2 * time.Second):
		}
		v, err = h.service.Store.Sandbox(ctx, workspace, agent.SandboxID)
		if err != nil {
			return nil, err
		}
	}
	if err := sandboxMutationAllowed(v); err != nil {
		return nil, err
	}
	client, err := h.sandboxClient(ctx, v)
	if err != nil {
		return nil, err
	}
	defer client.Close()
	defer h.sandboxActivity(ctx, v.ID)()
	jobID, err := newID("job_")
	if err != nil {
		return nil, err
	}
	promptPath := "/tmp/canter-standby-prompt-" + jobID + ".txt"
	if _, err := client.WriteFile(ctx, promptPath, []byte(prompt)); err != nil {
		return nil, err
	}
	quotedPath := "'" + strings.ReplaceAll(promptPath, "'", `'"'"'`) + "'"
	job, err := client.StartJob(ctx, wrencomputer.JobRequest{
		ID:             jobID,
		Command:        `export PATH="$HOME/.local/bin:$PATH"; claude -p "$(cat ` + quotedPath + `)" --output-format text; rc=$?; rm -f ` + quotedPath + `; exit $rc`,
		Directory:      directory,
		TimeoutSeconds: timeout,
		Sandbox:        true,
	})
	if err != nil {
		return nil, err
	}
	for job.Status == "starting" || job.Status == "running" {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(2 * time.Second):
		}
		job, err = client.Job(ctx, jobID)
		if err != nil {
			return nil, err
		}
	}
	h.service.Store.touchStandbyAgentUsed(ctx, agent.ID)
	freezing := false
	if sleepAfter {
		if err := h.RequestSandboxSleep(ctx, workspace, v.ID, actor); err == nil || errors.Is(err, ErrConflict) {
			freezing = true
		}
	}
	var exitCode any
	if job.ExitCode != nil {
		exitCode = *job.ExitCode
	}
	return map[string]any{
		"standbyAgentId": agent.ID,
		"sandboxId":      v.ID,
		"jobId":          job.ID,
		"status":         job.Status,
		"exitCode":       exitCode,
		"output":         job.Output,
		"freezing":       freezing,
	}, nil
}
