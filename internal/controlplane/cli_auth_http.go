package controlplane

import (
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
)

var cliVPSID = regexp.MustCompile(`^vps_[A-Za-z0-9_-]{16}$`)

// cliAuth serves the browser-confirmed CLI sign-in exchange. The whole
// surface is absent unless CANTER_CLI_AUTH_ENABLED configured it.
func (h *HTTPServer) cliAuth(w http.ResponseWriter, r *http.Request, parts []string) {
	// Remote logout works even while the device-auth surface is rolled back:
	// an issued credential must always be revocable by its holder.
	if len(parts) == 1 && parts[0] == "session" && r.Method == http.MethodDelete {
		h.cliSessionRevoke(w, r)
		return
	}
	if !h.config.CLIAuthEnabled {
		writeError(w, http.StatusNotFound, ErrNotFound)
		return
	}
	if len(parts) == 2 && parts[0] == "vps" && cliVPSID.MatchString(parts[1]) && r.Method == http.MethodGet {
		h.cliVPSConnection(w, r, parts[1])
		return
	}
	if len(parts) == 2 && parts[0] == "device" && parts[1] == "start" {
		if r.Method != http.MethodPost {
			methodNotAllowed(w)
			return
		}
		h.cliDeviceStart(w, r)
		return
	}
	if len(parts) == 2 && parts[0] == "device" && parts[1] == "token" {
		if r.Method != http.MethodPost {
			methodNotAllowed(w)
			return
		}
		h.cliDeviceToken(w, r)
		return
	}
	if len(parts) == 1 && parts[0] == "activation" {
		if r.Method != http.MethodGet {
			methodNotAllowed(w)
			return
		}
		h.cliActivation(w, r)
		return
	}
	if len(parts) == 2 && parts[0] == "activation" {
		if r.Method != http.MethodPost {
			methodNotAllowed(w)
			return
		}
		switch parts[1] {
		case "approve":
			h.cliApprove(w, r)
		case "status":
			h.cliActivationStatus(w, r)
		case "cancel":
			h.cliActivationCancel(w, r)
		default:
			writeError(w, http.StatusNotFound, ErrNotFound)
		}
		return
	}
	if len(parts) == 1 && parts[0] == "devices" {
		if r.Method != http.MethodGet {
			methodNotAllowed(w)
			return
		}
		h.cliDevices(w, r)
		return
	}
	if len(parts) == 3 && parts[0] == "devices" && parts[2] == "sandbox-access" {
		h.cliSandboxAccess(w, r, parts[1])
		return
	}
	if len(parts) == 2 && parts[0] == "devices" {
		if r.Method != http.MethodDelete {
			methodNotAllowed(w)
			return
		}
		h.cliDeviceRevoke(w, r, parts[1])
		return
	}
	if len(parts) == 1 && parts[0] == "session" {
		methodNotAllowed(w)
		return
	}
	writeError(w, http.StatusNotFound, ErrNotFound)
}

// cliDeviceStart opens an unbound device request for an anonymous CLI. With a
// loopback callbackPort/state it registers the automatic same-machine handoff
// instead of the manual typed-code flow.
func (h *HTTPServer) cliDeviceStart(w http.ResponseWriter, r *http.Request) {
	var in struct {
		CallbackPort  int    `json:"callbackPort"`
		CallbackState string `json:"callbackState"`
	}
	if !decodeLimit(w, r, &in, 4096) {
		return
	}
	if in.CallbackPort != 0 && (in.CallbackPort < 1024 || in.CallbackPort > 65535) {
		writeError(w, http.StatusBadRequest, fmt.Errorf("callbackPort must be between 1024 and 65535"))
		return
	}
	if in.CallbackPort == 0 && in.CallbackState != "" {
		writeError(w, http.StatusBadRequest, fmt.Errorf("callbackState requires callbackPort"))
		return
	}
	if in.CallbackPort != 0 && !validCLISecretBody(in.CallbackState) {
		writeError(w, http.StatusBadRequest, fmt.Errorf("callbackState is malformed"))
		return
	}
	if !h.allowAuthBudget(w, r, "cli-device-start", requestIP(r), 10, 15*time.Minute) {
		return
	}
	secret, d, err := h.service.Store.StartCLIDevice(r.Context(), in.CallbackPort, in.CallbackState)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	verification := strings.TrimRight(h.config.PublicURL, "/") + "/cli/activate"
	out := map[string]any{
		"deviceCode":      secret,
		"expiresAt":       d.ExpiresAt,
		"intervalSeconds": cliDevicePollSeconds,
	}
	if d.CallbackPort > 0 {
		// Automatic requests are selected by their public request reference;
		// no typed code is ever shown.
		out["verificationUri"] = verification + "?request=" + url.QueryEscape(d.ID)
	} else {
		out["verificationUri"] = verification
		out["userCode"] = formatCLIUserCode(d.UserCode)
	}
	writeJSON(w, http.StatusCreated, out)
}

// cliDeviceToken is the CLI's poll endpoint. The device secret is the only
// credential it accepts; only the "ready" status carries a token, exactly once.
func (h *HTTPServer) cliDeviceToken(w http.ResponseWriter, r *http.Request) {
	var in struct {
		DeviceCode  string `json:"deviceCode"`
		BrowserCode string `json:"browserCode"`
	}
	if !decodeLimit(w, r, &in, 4096) {
		return
	}
	in.DeviceCode = strings.TrimSpace(in.DeviceCode)
	in.BrowserCode = strings.TrimSpace(in.BrowserCode)
	if len(in.DeviceCode) != 43 || (in.BrowserCode != "" && !validCLISecretBody(in.BrowserCode)) {
		writeError(w, http.StatusBadRequest, fmt.Errorf("invalid device code"))
		return
	}
	if !h.allowAuthBudget(w, r, "cli-device-poll", in.DeviceCode, 30, time.Minute) ||
		!h.allowAuthBudget(w, r, "cli-device-poll-ip", requestIP(r), 120, time.Minute) {
		return
	}
	poll, err := h.service.Store.PollCLIDevice(r.Context(), in.DeviceCode, in.BrowserCode)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	out := map[string]any{"status": poll.Status}
	if poll.Token != "" {
		out["token"] = poll.Token
		out["email"] = poll.Email
		out["expiresAt"] = poll.ExpiresAt
	}
	writeJSON(w, http.StatusOK, out)
}

// cliActivation reports who the browser is signed in as and whether that
// session is recent enough to approve a device. No Stripe side effects.
func (h *HTTPServer) cliActivation(w http.ResponseWriter, r *http.Request) {
	p, err := h.human(r)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	var needsPersonalWorkspace bool
	err = h.service.Store.pool.QueryRow(r.Context(),
		`SELECT NOT EXISTS(SELECT 1 FROM account_personal_workspaces WHERE account_id=$1)`, p.Account.ID).Scan(&needsPersonalWorkspace)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"email":                  p.Account.Email,
		"recentAuth":             h.recentAuth(r.Context(), p),
		"needsPersonalWorkspace": needsPersonalWorkspace,
	})
}

// cliApprove binds a pending device request to the signed-in account, session
// and personal workspace, then evaluates the card step. Recency and session
// validity are rechecked inside the transaction, so a cookie that lapsed
// between page load and approval cannot bind a request.
func (h *HTTPServer) cliApprove(w http.ResponseWriter, r *http.Request) {
	p, err := h.human(r)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	if !h.trustedHumanOrigin(r) {
		writeStoreError(w, ErrForbidden)
		return
	}
	var in struct {
		UserCode                string `json:"userCode"`
		RequestID               string `json:"requestId"`
		CreatePersonalWorkspace bool   `json:"createPersonalWorkspace"`
	}
	if !decodeLimit(w, r, &in, 8192) {
		return
	}
	in.UserCode = strings.TrimSpace(in.UserCode)
	in.RequestID = strings.TrimSpace(in.RequestID)
	// Exactly one selector: a typed code approves a manual request, an opaque
	// request ID approves an automatic one; the variants never mix.
	if (in.UserCode == "") == (in.RequestID == "") {
		writeError(w, http.StatusBadRequest, fmt.Errorf("provide either userCode or requestId"))
		return
	}
	if !cliBillingReady(h.config.Billing) {
		writeError(w, http.StatusServiceUnavailable, errCLIBillingUnavailable)
		return
	}
	if !h.allowAuthBudget(w, r, "cli-code", p.Account.ID, 10, 15*time.Minute) ||
		!h.allowAuthBudget(w, r, "cli-code-ip", requestIP(r), 60, 15*time.Minute) {
		return
	}
	ctx := r.Context()
	store := h.service.Store
	tx, err := store.pool.Begin(ctx)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	defer tx.Rollback(ctx)
	a, err := authAccountTx(ctx, tx, p.Account.ID)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	var authenticatedAt time.Time
	err = tx.QueryRow(ctx, `SELECT authenticated_at FROM human_sessions WHERE id=$1 AND account_id=$2 AND revoked_at IS NULL AND expires_at>$3 AND auth_version=$4 AND (mfa_verified_at IS NOT NULL OR NOT $5) FOR UPDATE`, p.Actor.SessionID, a.ID, store.now(), a.Version, a.MFA).Scan(&authenticatedAt)
	if err != nil {
		writeStoreError(w, ErrUnauthorized)
		return
	}
	if !authenticatedAt.After(store.now().Add(-5 * time.Minute)) {
		writeError(w, http.StatusPreconditionRequired, fmt.Errorf("confirm your identity again before approving this device"))
		return
	}
	d, err := store.approveCLIDeviceTx(ctx, tx, a, p.Actor.SessionID, in.UserCode, in.RequestID, in.CreatePersonalWorkspace)
	if err != nil {
		var codeErr cliUserCodeError
		if errors.As(err, &codeErr) {
			writeError(w, http.StatusBadRequest, err)
			return
		}
		writeStoreError(w, err)
		return
	}
	if err = tx.Commit(ctx); err != nil {
		writeStoreError(w, err)
		return
	}
	result, err := h.cliCardStep(ctx, d.WorkspaceID, a.ID, d.ID, a.Email)
	if err != nil {
		if h.cliCardStepError(w, err) {
			return
		}
		// The approval is durable; a provider outage leaves a pending state the
		// browser can safely retry through the status endpoint.
		writeJSON(w, http.StatusOK, map[string]any{"requestId": d.ID, "status": "pending_card"})
		return
	}
	if result.Ready {
		status, err := store.markCLIDeviceReady(ctx, d.ID)
		if err != nil {
			writeStoreError(w, err)
			return
		}
		if status == "redeemed" {
			status = "completed"
		}
		out := map[string]any{"requestId": d.ID, "status": status}
		if status == "ready" {
			if callback := cliCallbackURL(d); callback != "" {
				out["callbackUrl"] = callback
			}
		}
		writeJSON(w, http.StatusOK, out)
		return
	}
	out := map[string]any{"requestId": d.ID, "status": "pending_card"}
	if result.CheckoutURL != "" {
		out["checkoutUrl"] = result.CheckoutURL
	}
	writeJSON(w, http.StatusOK, out)
}

// cliCallbackURL builds the literal loopback callback an automatic request
// hands to the bound browser. It is emitted only while the request is ready
// and unexpired, only to the authenticated session that approved it; the
// browser code alone is never a credential and expires with the request.
func cliCallbackURL(d cliDeviceRequest) string {
	if d.CallbackPort == 0 || d.CallbackCode == "" {
		return ""
	}
	query := url.Values{"code": []string{d.CallbackCode}, "state": []string{d.CallbackState}}
	return (&url.URL{Scheme: "http", Host: net.JoinHostPort("127.0.0.1", strconv.Itoa(d.CallbackPort)), Path: "/cli/callback", RawQuery: query.Encode()}).String()
}

// cliCardStepError reports permanent card-step failures to the browser.
// Transient provider errors return false so callers keep the durable pending
// response.
func (h *HTTPServer) cliCardStepError(w http.ResponseWriter, err error) bool {
	switch {
	case errors.Is(err, errCLIBillingUnavailable):
		writeError(w, http.StatusServiceUnavailable, err)
	case errors.Is(err, errCLISetupForeign), errors.Is(err, errCLIAssociation), errors.Is(err, errCLISetupLost), errors.Is(err, ErrConflict):
		// Conflict-marked failures are permanent for this request (foreign
		// attempt, mismatched provider state, unrecoverable setup) — they are
		// never silently retried as pending.
		writeStoreError(w, err)
	default:
		return false
	}
	return true
}

// cliActivationSessionOK enforces the binding captured at approval: the same
// account and browser session, still current. A stale or foreign session gets
// 428; the request ID alone never authorizes anything.
func (h *HTTPServer) cliActivationSessionOK(w http.ResponseWriter, r *http.Request, p Principal, d cliDeviceRequest) bool {
	if d.SessionID != p.Actor.SessionID {
		writeError(w, http.StatusPreconditionRequired, errCLIApprovalStale)
		return false
	}
	var ok bool
	err := h.service.Store.pool.QueryRow(r.Context(), `SELECT revoked_at IS NULL AND expires_at>$3 AND auth_version=$4 FROM human_sessions WHERE id=$1 AND account_id=$2`, d.SessionID, p.Account.ID, h.service.Store.now(), d.AuthVersion).Scan(&ok)
	if err != nil || !ok {
		writeError(w, http.StatusPreconditionRequired, errCLIApprovalStale)
		return false
	}
	return true
}

// cliActivationStatus reconciles the bound request against the provider and
// returns its current state. Provider outages report pending so the browser
// can retry; the durable approved request is preserved either way.
func (h *HTTPServer) cliActivationStatus(w http.ResponseWriter, r *http.Request) {
	p, err := h.human(r)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	if !h.trustedHumanOrigin(r) {
		writeStoreError(w, ErrForbidden)
		return
	}
	var in struct {
		RequestID string `json:"requestId"`
	}
	if !decodeLimit(w, r, &in, 4096) {
		return
	}
	store := h.service.Store
	d, err := store.cliDeviceForAccount(r.Context(), store.pool, strings.TrimSpace(in.RequestID), p.Account.ID)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	if !h.cliActivationSessionOK(w, r, p, d) {
		return
	}
	status := d.State
	if status == "pending_identity" || status == "pending_card" || status == "ready" {
		if !store.now().Before(d.ExpiresAt) {
			if _, err = store.pool.Exec(r.Context(), `UPDATE cli_device_requests SET state='expired',callback_code='',updated_at=$2 WHERE id=$1 AND state=$3`, d.ID, store.now(), status); err != nil {
				writeStoreError(w, err)
				return
			}
			status = "expired"
		}
	}
	if status == "pending_card" {
		result, err := h.cliCardStep(r.Context(), d.WorkspaceID, p.Account.ID, d.ID, p.Account.Email)
		if err != nil {
			if h.cliCardStepError(w, err) {
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{"requestId": d.ID, "status": "pending_card"})
			return
		}
		if result.Ready {
			status, err := store.markCLIDeviceReady(r.Context(), d.ID)
			if err != nil {
				writeStoreError(w, err)
				return
			}
			if status == "redeemed" {
				status = "completed"
			}
			out := map[string]any{"requestId": d.ID, "status": status}
			if status == "ready" {
				if callback := cliCallbackURL(d); callback != "" {
					out["callbackUrl"] = callback
				}
			}
			writeJSON(w, http.StatusOK, out)
			return
		}
		out := map[string]any{"requestId": d.ID, "status": "pending_card"}
		if result.CheckoutURL != "" {
			out["checkoutUrl"] = result.CheckoutURL
		}
		writeJSON(w, http.StatusOK, out)
		return
	}
	if status == "redeemed" {
		status = "completed"
	}
	out := map[string]any{"requestId": d.ID, "status": status}
	if status == "ready" {
		if callback := cliCallbackURL(d); callback != "" {
			out["callbackUrl"] = callback
		}
	}
	writeJSON(w, http.StatusOK, out)
}

// cliActivationCancel lets the bound browser session end the request with a
// terminal denial. Already-issued credentials are unaffected; they are
// revoked from Account security or by the CLI itself.
func (h *HTTPServer) cliActivationCancel(w http.ResponseWriter, r *http.Request) {
	p, err := h.human(r)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	if !h.trustedHumanOrigin(r) {
		writeStoreError(w, ErrForbidden)
		return
	}
	var in struct {
		RequestID string `json:"requestId"`
	}
	if !decodeLimit(w, r, &in, 4096) {
		return
	}
	store := h.service.Store
	d, err := store.cliDeviceForAccount(r.Context(), store.pool, strings.TrimSpace(in.RequestID), p.Account.ID)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	if !h.cliActivationSessionOK(w, r, p, d) {
		return
	}
	if err = store.cancelCLIDevice(r.Context(), d); err != nil {
		writeStoreError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// cliDevices lists the account's CLI credentials for Account security.
// Browser-only: a CLI credential can never list or manage devices.
func (h *HTTPServer) cliDevices(w http.ResponseWriter, r *http.Request) {
	p, err := h.human(r)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	items, err := h.service.Store.ListCLITokens(r.Context(), p.Account.ID)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"devices": items, "sandboxGrantsEnabled": h.config.Sandboxes.Enabled})
}

// cliDeviceRevoke removes one of the account's CLI credentials through the
// browser. It requires a matching Origin and a recently authenticated session.
func (h *HTTPServer) cliDeviceRevoke(w http.ResponseWriter, r *http.Request, id string) {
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
	if err = h.service.Store.RevokeCLIToken(r.Context(), p.Account.ID, id); err != nil {
		writeStoreError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// cliSessionRevoke is the CLI's own logout. It accepts only a CLI bearer — a
// browser cookie is never a substitute — and revokes by token hash,
// idempotently even when the credential was already revoked.
func (h *HTTPServer) cliSessionRevoke(w http.ResponseWriter, r *http.Request) {
	token, ok := bearerValue(r, cliTokenPrefix)
	if !ok || !validCLIToken(token) {
		writeStoreError(w, ErrUnauthorized)
		return
	}
	if err := h.service.Store.RevokeCLISession(r.Context(), token); err != nil {
		writeStoreError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
