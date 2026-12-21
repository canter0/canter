package controlplane

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"regexp"

	"github.com/jackc/pgx/v5"
)

// cliSandboxJobAllowed fences every CLI job-id operation to a keyed request
// created by the same grant on the machine's current generation.
func (s *Store) cliSandboxJobAllowed(ctx context.Context, sandboxID, jobID, grant string) error {
	var allowed bool
	err := s.pool.QueryRow(ctx, `SELECT EXISTS(
		SELECT 1 FROM sandbox_job_requests r
		JOIN sandboxes b ON b.id=r.sandbox_id AND b.generation=r.generation
		WHERE r.sandbox_id=$1 AND r.job_id=$2 AND r.cli_grant_id=$3)`, sandboxID, jobID, grant).Scan(&allowed)
	if err != nil {
		return err
	}
	if !allowed {
		return ErrForbidden
	}
	return nil
}

var cliSandboxPath = regexp.MustCompile(`^/v1/workspaces/([A-Za-z0-9_-]{1,128})/sandboxes(?:/(sbx_[A-Za-z0-9_-]{1,128})(?:/(sleep|wake|jobs)(?:/(job_[A-Za-z0-9_-]{1,128})(?:/(logs|events|stop))?)?)?)?$`)

func cliSandboxRoute(r *http.Request) (workspace, id string, ok bool) {
	if r.URL.EscapedPath() != r.URL.Path || r.URL.RawPath != "" {
		return "", "", false
	}
	m := cliSandboxPath.FindStringSubmatch(r.URL.Path)
	if m == nil {
		return "", "", false
	}
	switch r.Method {
	case http.MethodGet:
		ok = m[2] != "" && (m[3] == "" || (m[3] == "jobs" && m[4] != "")) && m[5] != "stop"
	case http.MethodDelete:
		ok = m[2] != "" && m[3] == ""
	case http.MethodPost:
		ok = m[2] == "" || (m[3] != "" && m[4] == "") || (m[3] == "jobs" && m[4] != "" && m[5] == "stop")
	}
	return m[1], m[2], ok
}

// cliSandboxAccess is the explicit owner re-approval that turns one already
// redeemed CLI device into a narrow free-sandbox credential. The response
// intentionally exposes only the boolean; the grant identifier is server-side
// authority and is never serialized.
func (h *HTTPServer) cliSandboxAccess(w http.ResponseWriter, r *http.Request, id string) {
	if r.Method != http.MethodPatch {
		methodNotAllowed(w)
		return
	}
	p, err := h.human(r)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	if !h.trustedHumanOrigin(r) {
		writeStoreError(w, ErrForbidden)
		return
	}
	if !h.requireRecent(w, r, p) {
		return
	}
	var input struct {
		Enabled *bool `json:"enabled"`
	}
	if !decodeLimit(w, r, &input, 1024) {
		return
	}
	if input.Enabled == nil {
		writeError(w, http.StatusBadRequest, fmt.Errorf("enabled is required"))
		return
	}
	enabled := *input.Enabled
	if enabled && !h.config.Sandboxes.Enabled {
		writeStoreError(w, ErrForbidden)
		return
	}
	grant := ""
	if enabled {
		if grant, err = newID("csg_"); err != nil {
			writeStoreError(w, err)
			return
		}
	}
	var workspace string
	err = h.service.Store.pool.QueryRow(r.Context(), `UPDATE cli_tokens k
SET sandbox_grant_id=CASE WHEN $4 THEN COALESCE(k.sandbox_grant_id,$5) ELSE NULL END
FROM cli_device_requests d, accounts a
WHERE k.id=$1 AND k.account_id=$2 AND k.revoked_at IS NULL AND k.expires_at>$3
  AND k.request_id=d.id AND d.account_id=k.account_id AND d.state='redeemed'
  AND a.id=k.account_id AND a.disabled_at IS NULL AND a.email_verified_at IS NOT NULL AND a.auth_version=k.auth_version
  AND (NOT $4 OR EXISTS (
    SELECT 1 FROM account_personal_workspaces apw JOIN memberships m USING(workspace_id,account_id)
    WHERE apw.account_id=k.account_id AND apw.workspace_id=d.workspace_id AND m.role='owner'))
RETURNING d.workspace_id`, id, p.Account.ID, h.service.Store.now(), enabled, grant).Scan(&workspace)
	if errors.Is(err, pgx.ErrNoRows) {
		writeStoreError(w, ErrForbidden)
		return
	}
	if err != nil {
		writeStoreError(w, err)
		return
	}
	_ = h.service.Store.Audit(r.Context(), workspace, p.Actor, "cli.sandbox_access", id, map[string]any{"enabled": enabled})
	writeJSON(w, http.StatusOK, map[string]any{"sandboxAccess": enabled})
}

// cliSandboxGrant validates the narrow device grant. tokenID identifies a
// credential at request time; grant pins the original approval at dispatch.
func (s *Store) cliSandboxGrant(ctx context.Context, q artifactQueryer, account, tokenID, workspace, sandbox, grant string) (string, error) {
	if tokenID == "" && grant == "" {
		return "", ErrForbidden
	}
	var out string
	err := q.QueryRow(ctx, `SELECT k.sandbox_grant_id FROM cli_tokens k
JOIN accounts a ON a.id=k.account_id
JOIN cli_device_requests d ON d.id=k.request_id AND d.account_id=k.account_id
JOIN account_personal_workspaces apw ON apw.account_id=k.account_id AND apw.workspace_id=d.workspace_id
JOIN memberships m ON m.workspace_id=apw.workspace_id AND m.account_id=k.account_id
WHERE k.account_id=$1 AND ($2='' OR k.id=$2) AND apw.workspace_id=$3 AND m.role='owner'
AND d.state='redeemed' AND k.revoked_at IS NULL AND k.expires_at>$6
AND a.disabled_at IS NULL AND a.email_verified_at IS NOT NULL AND a.auth_version=k.auth_version
AND k.sandbox_grant_id IS NOT NULL AND ($5='' OR k.sandbox_grant_id=$5)
AND ($4='' OR EXISTS (SELECT 1 FROM sandboxes b WHERE b.workspace_id=$3 AND b.id=$4
    AND b.tier='free' AND b.size='free-1x1' AND b.cli_grant_id=k.sandbox_grant_id
    AND COALESCE(b.environment::text,'{}')='{}'))`, account, tokenID, workspace, sandbox, grant, s.now()).Scan(&out)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", ErrForbidden
	}
	if err != nil {
		return "", err
	}
	if out == "" {
		return "", ErrForbidden
	}
	return out, nil
}
