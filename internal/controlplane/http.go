package controlplane

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/canter0/canter/internal/computeclass"
	"github.com/canter0/canter/internal/wrencomputer"
	"github.com/canter0/canter/sdk"
	"github.com/go-webauthn/webauthn/webauthn"
)

type HTTPConfig struct {
	Messaging     WrenMessagingConfig
	AIUsage       WrenAIUsageConfig
	Media         WrenMediaConfig
	Audio         WrenAudioConfig
	Extensions    WrenExtensionConfig
	Harnesses     WrenHarnessConfig
	Computers     WrenComputerConfig
	Sandboxes     SandboxConfig
	Auth          AuthConfig
	Secrets       *SecretVault
	PublicURL     string
	CookieSecure  bool
	RequireInvite bool
	GoogleOAuth   OAuthCredentials
	GitHubOAuth   OAuthCredentials
	GitHubApp     OAuthCredentials
	GitHubAppSlug string
	CI            CIConfig
	Billing       *BillingGateway
	Operator      OperatorConfig
	FAQModel      string
	// CLIAuthEnabled opens the /v1/cli device-auth surface. Off by default;
	// existing cookie, personal-key, agent and SSH authentication never
	// depend on it.
	CLIAuthEnabled bool
}

type CIConfig struct {
	AppID         int64
	AppSlug       string
	PrivateKeyPEM []byte
	WebhookSecret []byte
	APIBaseURL    string
	HTTPClient    *http.Client
	// Admission is the optional guest runner-admission endpoint configuration.
	// Nil or invalid leaves POST /v1/ci/runner-admissions absent (404); it is
	// populated only by an explicitly configured managed runtime, never by
	// environment or public routes directly.
	Admission *CIAdmissionConfig
	// Bootstrap is the optional runner-bootstrap endpoint configuration. It
	// reuses the admission signing key and enforcer client; nil or an invalid
	// profile digest leaves POST /v1/ci/runner-bootstrap absent (404).
	Bootstrap *CIBootstrapConfig
	// Cache is the optional authenticated CI cache server. Nil leaves every
	// /v1/ci/cache route absent (404); it is populated only by explicit
	// CANTER_CI_CACHE_ROOT startup configuration.
	Cache *CICacheServer
	// Managed is the optional managed CI runtime. Nil leaves the runner pool
	// offline; a configured runtime reports live pool readiness and owns the
	// admission/bootstrap endpoints through CIConfig.
	Managed *CIManagedRuntime
	// ManagedService owns production managed execution. When supplied, it is
	// authoritative and direct Managed/Admission/Bootstrap fields cannot bypass it.
	ManagedService *CIManagedService
}

// CIBootstrapConfig carries the provisioning profile digest that scopes the
// optional bootstrap endpoint. Signing and enforcer access come from
// CI.Admission; there is no separate issuer.
type CIBootstrapConfig struct {
	ProfileDigest string
}

// CIAdmissionConfig carries the dedicated guest capability signing key and
// the independent enforcer endpoint used to prove and approve each admission.
type CIAdmissionConfig struct {
	SigningKey        []byte
	EnforcerURL       string
	EnforcerToken     []byte
	HTTPClient        *http.Client
	AllowLoopbackHTTP bool
}

type HTTPServer struct {
	computerClients     wrencomputer.ClientPool
	sandboxDial         func(wrencomputer.Config) (sandboxAgentClient, error)
	sandboxTerminalOpen func(context.Context, Sandbox, int, int) (terminalIO, error)
	terminals           *terminalManager
	terminalsOnce       sync.Once
	passkeys            *webauthn.WebAuthn
	service             *Service
	config              HTTPConfig
	limits              *requestLimiter
	oauth               map[string]*oauthProvider
	// artifactUploads bounds request bodies retained while validating and staging.
	// At two slots, retained compressed request data is capped at 128 MiB; gzip
	// validation streams the separately bounded expanded data. Other routes do
	// not acquire these slots.
	audioUploads    chan struct{}
	artifactUploads chan struct{}
	// MCP has a small parsing budget for discovery calls and a single slot for
	// requests that may carry an artifact encoded as base64.
	mcpRequests    chan struct{}
	mcpLargeBodies chan struct{}
	// ciEvidenceSlots bounds concurrent runner-evidence uploads globally.
	ciEvidenceSlots chan struct{}
	metricsOnce     sync.Once
	metrics         *httpMetrics
}

func NewHTTPServer(service *Service, config HTTPConfig) http.Handler {
	passkeys, _ := newPasskeys(config.PublicURL)
	return &HTTPServer{passkeys: passkeys, service: service, config: config, limits: newRequestLimiter(), oauth: newOAuthProviders(config), artifactUploads: make(chan struct{}, 2), audioUploads: make(chan struct{}, 2), mcpRequests: make(chan struct{}, 8), mcpLargeBodies: make(chan struct{}, 1), ciEvidenceSlots: make(chan struct{}, ciEvidenceHTTPConcurrency), metrics: newHTTPMetrics()}
}

func (h *HTTPServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	metrics := h.httpMetrics()
	if r.URL.Path == "/metrics" {
		metrics.serve(w, r)
		return
	}
	metrics.observe(w, r, metricsRoute(h, r), http.HandlerFunc(h.serveHTTP))
}

func (h *HTTPServer) httpMetrics() *httpMetrics {
	h.metricsOnce.Do(func() {
		if h.metrics == nil {
			h.metrics = newHTTPMetrics()
		}
	})
	return h.metrics
}

func (h *HTTPServer) serveHTTP(w http.ResponseWriter, r *http.Request) {
	// Preview hosts are dispatched before any Canter auth/cookie handling.
	if h.isPreviewHost(r) {
		h.servePreview(w, r)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if !h.allowRequest(w, r) {
		return
	}
	// A dedicated CLI credential is rejected at the edge unless the request
	// targets its read allowlist or its own revocation. Handlers that never
	// consult the principal get the same denial.
	if token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer "); ok {
		if strings.HasPrefix(strings.TrimSpace(token), cliTokenPrefix) && !cliReadRoute(r) && !cliSessionRoute(r) {
			writeStoreError(w, ErrForbidden)
			return
		}
	}
	if isUnsafeMethod(r.Method) && !strings.HasPrefix(r.Header.Get("Authorization"), "Bearer ") {
		if _, err := h.humanCookie(r); err == nil && !h.trustedHumanOrigin(r) {
			writeStoreError(w, ErrForbidden)
			return
		}
	}
	if r.URL.Path == "/v1/wren-model/chat/completions" {
		h.wrenModelBroker(w, r)
		return
	}
	if strings.HasPrefix(r.URL.Path, "/v1/wren-message-webhooks/") {
		h.wrenMessageWebhook(w, r, strings.TrimPrefix(r.URL.Path, "/v1/wren-message-webhooks/"))
		return
	}
	if r.URL.Path == "/mcp" {
		h.mcp(w, r)
		return
	}
	if r.URL.Path == "/internal/preview-ask" && r.Method == http.MethodGet {
		h.servePreviewAsk(w, r)
		return
	}
	if r.URL.Path == "/healthz" && r.Method == http.MethodGet {
		writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
		return
	}
	if r.URL.Path == "/readyz" && r.Method == http.MethodGet {
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()
		if err := h.service.Store.Ready(ctx); err != nil {
			writeError(w, http.StatusServiceUnavailable, fmt.Errorf("not ready"))
			return
		}
		writeJSON(w, http.StatusOK, map[string]string{"status": "ready"})
		return
	}
	if !strings.HasPrefix(r.URL.Path, "/v1/") {
		writeError(w, http.StatusNotFound, ErrNotFound)
		return
	}
	parts := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
	if len(parts) < 2 || parts[0] != "v1" {
		writeError(w, http.StatusNotFound, ErrNotFound)
		return
	}
	switch parts[1] {
	case "faq":
		if len(parts) != 2 || r.Method != http.MethodPost {
			writeError(w, http.StatusNotFound, ErrNotFound)
			return
		}
		h.answerFAQ(w, r)
	case "ci":
		h.ciGitHubPublic(w, r, parts[2:])
	case "wren-extension-events":
		if len(parts) != 3 {
			http.NotFound(w, r)
			return
		}
		h.wrenExtensionEvent(w, r, parts[2])
		return
	case "workspace-invites":
		p, err := h.principal(r)
		if err != nil {
			writeStoreError(w, err)
			return
		}
		if len(parts) != 2 {
			http.NotFound(w, r)
			return
		}
		h.workspaceInviteAccept(w, r, p)
		return
	case "acquisition":
		h.acquisition(w, r)
		return
	case "billing":
		h.billingPublic(w, r, parts[2:])
		return
	case "auth":
		h.auth(w, r, parts[2:])
		return
	case "me":
		if len(parts) == 2 {
			h.me(w, r)
		} else if len(parts) == 3 && parts[2] == "onboarding" {
			h.completeOnboarding(w, r)
		} else if len(parts) >= 3 && parts[2] == "invites" {
			h.meInvites(w, r, parts[3:])
		} else if len(parts) >= 3 && parts[2] == "api-keys" {
			h.personalAPIKeys(w, r, parts[3:])
		} else if len(parts) >= 3 && parts[2] == "profile" {
			h.meProfile(w, r, parts[3:])
		} else {
			writeError(w, http.StatusNotFound, ErrNotFound)
		}
		return
	case "agent-pairings":
		h.agentPairings(w, r, parts[2:])
		return
	case "cli":
		h.cliAuth(w, r, parts[2:])
		return
	case "device":
		h.device(w, r, parts[2:])
		return
	case "agent":
		h.agent(w, r, parts[2:])
		return
	case "change-approvals":
		h.changeApprovals(w, r, parts[2:])
		return
	case "node":
		h.nodeGateway(w, r, parts[2:])
		return
	case "installations":
		h.installations(w, r, parts[2:])
		return
	case "workspaces":
		h.workspaces(w, r, parts[2:])
		return
	case "executions":
		h.executions(w, r, parts[2:])
		return
	case "initial-deployment-executions":
		h.initialDeploymentExecutions(w, r, parts[2:])
		return
	default:
		writeError(w, http.StatusNotFound, ErrNotFound)
	}
}

var nodeWatchTimeout = 15 * time.Second

func (h *HTTPServer) nodeGateway(w http.ResponseWriter, r *http.Request, parts []string) {
	if !nodeRequestIsHTTPS(r) {
		writeError(w, http.StatusUpgradeRequired, fmt.Errorf("node gateway requires HTTPS"))
		return
	}
	if len(parts) == 3 && parts[0] == "enrollments" && parts[2] == "exchange" {
		if r.Method != http.MethodPost {
			methodNotAllowed(w)
			return
		}
		token, ok := bearerValue(r, "ce_")
		if !ok {
			writeStoreError(w, ErrUnauthorized)
			return
		}
		credential, err := h.service.Store.ExchangeNodeEnrollment(r.Context(), parts[1], token)
		if err != nil {
			writeStoreError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, credential)
		return
	}
	token, ok := bearerValue(r, "cn_")
	if !ok {
		writeStoreError(w, ErrUnauthorized)
		return
	}
	node, err := h.service.Store.ResolveNode(r.Context(), token)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	if len(parts) == 1 && parts[0] == "watch" && r.Method == http.MethodGet {
		since := strings.Trim(r.URL.Query().Get("since"), `"`)
		timeout := time.NewTimer(nodeWatchTimeout)
		defer timeout.Stop()
		for {
			changed := h.service.subscribeNodeWatch(node.WorkspaceID, node.System)
			snapshot, err := h.service.NodeSnapshot(r.Context(), node)
			if err != nil {
				h.service.unsubscribeNodeWatch(node.WorkspaceID, node.System, changed)
				writeStoreError(w, err)
				return
			}
			etag := nodeSnapshotETag(snapshot)
			if since == "" || etag != since {
				h.service.unsubscribeNodeWatch(node.WorkspaceID, node.System, changed)
				w.Header().Set("ETag", `"`+etag+`"`)
				writeJSON(w, http.StatusOK, snapshot)
				return
			}
			select {
			case <-r.Context().Done():
				h.service.unsubscribeNodeWatch(node.WorkspaceID, node.System, changed)
				return
			case <-timeout.C:
				h.service.unsubscribeNodeWatch(node.WorkspaceID, node.System, changed)
				w.Header().Set("ETag", `"`+etag+`"`)
				w.WriteHeader(http.StatusNotModified)
				return
			case <-changed:
				h.service.unsubscribeNodeWatch(node.WorkspaceID, node.System, changed)
			}
		}
	}
	if len(parts) == 1 && parts[0] == "snapshot" && r.Method == http.MethodGet {
		snapshot, err := h.service.NodeSnapshot(r.Context(), node)
		if err != nil {
			writeStoreError(w, err)
			return
		}
		w.Header().Set("ETag", `"`+snapshot.Generation+`"`)
		writeJSON(w, http.StatusOK, snapshot)
		return
	}
	if len(parts) == 2 && parts[0] == "manifests" && r.Method == http.MethodGet {
		manifest, err := h.service.NodeManifest(r.Context(), node, parts[1])
		if err != nil {
			writeStoreError(w, err)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Content-Length", fmt.Sprintf("%d", len(manifest)))
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(manifest)
		return
	}
	if len(parts) == 2 && parts[0] == "blobs" && r.Method == http.MethodGet {
		blob, err := h.service.NodeBlob(r.Context(), node, parts[1])
		if err != nil {
			writeStoreError(w, err)
			return
		}
		w.Header().Set("Content-Type", "application/octet-stream")
		w.Header().Set("Content-Length", fmt.Sprintf("%d", len(blob)))
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(blob)
		return
	}
	if len(parts) == 2 && parts[0] == "artifacts" && r.Method == http.MethodGet {
		artifact, err := h.service.NodeArtifact(r.Context(), node, parts[1])
		if err != nil {
			writeStoreError(w, err)
			return
		}
		w.Header().Set("Content-Type", "application/octet-stream")
		w.Header().Set("Content-Length", fmt.Sprintf("%d", len(artifact)))
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(artifact)
		return
	}
	if len(parts) == 1 && parts[0] == "observed" && r.Method == http.MethodPut {
		var observed sdk.ObservedRelease
		if !decodeLimit(w, r, &observed, 256<<10) {
			return
		}
		if err := h.service.PutNodeObserved(r.Context(), node, observed); err != nil {
			writeStoreError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]bool{"accepted": true})
		return
	}
	if len(parts) == 2 && parts[0] == "control-acks" && r.Method == http.MethodPut {
		if err := h.service.AckNodeControl(r.Context(), node, parts[1]); err != nil {
			writeStoreError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]bool{"accepted": true})
		return
	}
	if len(parts) == 3 && parts[0] == "runtime-actions" && parts[2] == "result" && r.Method == http.MethodPut {
		var result sdk.RuntimeActionResult
		if !decodeLimit(w, r, &result, 256<<10) {
			return
		}
		if err := h.service.PutNodeRuntimeResult(r.Context(), node, parts[1], result); err != nil {
			writeStoreError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]bool{"accepted": true})
		return
	}
	writeError(w, http.StatusNotFound, ErrNotFound)
}

func bearerValue(r *http.Request, prefix string) (string, bool) {
	value := r.Header.Get("Authorization")
	if !strings.HasPrefix(value, "Bearer ") {
		return "", false
	}
	token := strings.TrimSpace(strings.TrimPrefix(value, "Bearer "))
	return token, strings.HasPrefix(token, prefix)
}

// Forwarded scheme is trusted only from a loopback reverse proxy. A public
// peer cannot turn plain HTTP into an authenticated node channel with a header.
func nodeRequestIsHTTPS(r *http.Request) bool {
	if r.TLS != nil {
		return true
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return false
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback() && strings.EqualFold(strings.TrimSpace(r.Header.Get("X-Forwarded-Proto")), "https")
}

func (h *HTTPServer) auth(w http.ResponseWriter, r *http.Request, parts []string) {
	if len(parts) == 2 && parts[0] == "plugin-oauth" && parts[1] == "callback" {
		h.pluginOAuthCallback(w, r)
		return
	}
	if len(parts) == 2 && parts[0] == "app-oauth" && parts[1] == "callback" {
		h.appOAuthCallback(w, r)
		return
	}
	if h.securityAuth(w, r, parts) {
		return
	}
	if len(parts) > 0 && parts[0] == "oauth" {
		h.oauthAuth(w, r, parts[1:])
		return
	}
	if len(parts) != 1 {
		writeError(w, http.StatusNotFound, ErrNotFound)
		return
	}
	switch parts[0] {
	case "providers":
		h.oauthProviders(w, r)
	case "signout":
		if r.Method != http.MethodPost {
			methodNotAllowed(w)
			return
		}
		if cookie, err := h.humanCookie(r); err == nil && cookie.Value != "" {
			if revokeErr := h.service.Store.RevokeHumanSession(r.Context(), cookie.Value); revokeErr != nil {
				writeStoreError(w, revokeErr)
				return
			}
			h.setHumanCookie(w, "", -time.Hour)
			writeJSON(w, http.StatusOK, map[string]bool{"signedOut": true, "revocationConfirmed": true})
			return
		}
		h.setHumanCookie(w, "", -time.Hour)
		writeJSON(w, http.StatusOK, map[string]bool{"signedOut": true, "revocationConfirmed": false})
	default:
		writeError(w, http.StatusNotFound, ErrNotFound)
	}
}

func (h *HTTPServer) me(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		methodNotAllowed(w)
		return
	}
	p, err := h.principal(r)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	if p.Account == nil {
		writeStoreError(w, ErrUnauthorized)
		return
	}
	workspaces, err := h.service.Store.WorkspacesForAccount(r.Context(), p.Account.ID)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	complete, err := h.service.Store.onboardingComplete(r.Context(), p.Account.ID)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	if r.Header.Get("Authorization") == "" {
		profile, err := h.service.Store.accountProfile(r.Context(), p.Account.ID)
		if err != nil {
			writeStoreError(w, err)
			return
		}
		p.Account.Profile = &profile
	}
	writeJSON(w, http.StatusOK, map[string]any{"account": p.Account, "workspaces": workspaces, "onboardingComplete": complete})
}

func (h *HTTPServer) device(w http.ResponseWriter, r *http.Request, parts []string) {
	if len(parts) == 1 && parts[0] == "authorizations" && r.Method == http.MethodPost {
		var in struct {
			Name      string    `json:"name"`
			Harness   string    `json:"harness"`
			Authority Authority `json:"authority"`
		}
		if !decode(w, r, &in) {
			return
		}
		out, err := h.service.Store.BeginDeviceAuthorization(r.Context(), in.Name, in.Harness, in.Authority, h.config.PublicURL)
		if err != nil {
			writeStoreError(w, err)
			return
		}
		writeJSON(w, http.StatusCreated, out)
		return
	}
	if len(parts) == 1 && parts[0] == "token" && r.Method == http.MethodPost {
		var in struct {
			DeviceCode     string `json:"deviceCode"`
			ClientInstance string `json:"clientInstance"`
		}
		if !decode(w, r, &in) {
			return
		}
		pair, err := h.service.Store.ExchangeDevice(r.Context(), in.DeviceCode, in.ClientInstance)
		if err != nil {
			writeStoreError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, pair)
		return
	}
	if len(parts) >= 2 && parts[0] == "authorizations" {
		p, err := h.human(r)
		if err != nil {
			writeStoreError(w, err)
			return
		}
		code := parts[1]
		if len(parts) == 2 && r.Method == http.MethodGet {
			d, err := h.service.Store.DeviceByUserCode(r.Context(), code)
			if err != nil {
				writeStoreError(w, err)
				return
			}
			status := "pending"
			if d.AuthorizedAt != nil {
				status = "authorized"
			}
			if d.DeniedAt != nil {
				status = "denied"
			}
			if time.Now().After(d.ExpiresAt) {
				status = "expired"
			}
			writeJSON(w, http.StatusOK, map[string]any{"userCode": code, "name": d.Name, "harness": d.Harness, "authority": d.Authority, "status": status, "expiresAt": d.ExpiresAt})
			return
		}
		if len(parts) == 3 && parts[2] == "approve" && r.Method == http.MethodPost {
			if !h.requireRecent(w, r, p) {
				return
			}
			var in struct {
				WorkspaceID string `json:"workspaceId"`
			}
			if !decode(w, r, &in) {
				return
			}
			installation, err := h.service.Store.ApproveDevice(r.Context(), code, p.Account.ID, in.WorkspaceID)
			if err != nil {
				writeStoreError(w, err)
				return
			}
			_ = h.service.Store.Audit(r.Context(), in.WorkspaceID, p.Actor, "agent.authorized", installation.ID, map[string]any{"harness": installation.Harness})
			h.notifyWorkspaceOwners(r.Context(), in.WorkspaceID, p.Actor, "New agent connected to Canter", installation.Name+" ("+installation.Harness+") was connected to your organization by "+p.Actor.DisplayName+".\n\nManage agent access: "+strings.TrimRight(h.config.PublicURL, "/")+"/app/settings/agent\n")
			writeJSON(w, http.StatusOK, map[string]any{"installation": installation})
			return
		}
		if len(parts) == 3 && parts[2] == "deny" && r.Method == http.MethodPost {
			if err := h.service.Store.DenyDevice(r.Context(), code, p.Account.ID); err != nil {
				writeStoreError(w, err)
				return
			}
			writeJSON(w, http.StatusOK, map[string]bool{"denied": true})
			return
		}
	}
	writeError(w, http.StatusNotFound, ErrNotFound)
}

func (h *HTTPServer) agent(w http.ResponseWriter, r *http.Request, parts []string) {
	if len(parts) == 2 && parts[0] == "token" && parts[1] == "refresh" && r.Method == http.MethodPost {
		var in struct {
			RefreshToken   string `json:"refreshToken"`
			ClientInstance string `json:"clientInstance"`
		}
		if !decode(w, r, &in) {
			return
		}
		pair, err := h.service.Store.RefreshAgent(r.Context(), in.RefreshToken, in.ClientInstance)
		if err != nil {
			writeStoreError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, pair)
		return
	}
	p, err := h.agentPrincipal(r)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	if len(parts) == 1 && parts[0] == "workers" && r.Method == http.MethodPost {
		h.workerRequest(w, r, p)
		return
	}
	if len(parts) == 1 && parts[0] == "disconnect" && r.Method == http.MethodPost {
		if err := h.service.Store.DisconnectAgent(r.Context(), p); err != nil {
			writeStoreError(w, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if len(parts) == 1 && parts[0] == "whoami" && r.Method == http.MethodGet {
		writeJSON(w, http.StatusOK, map[string]any{"installation": p.Installation, "session": p.Session})
		return
	}
	if len(parts) == 1 && parts[0] == "bootstrap" && r.Method == http.MethodGet {
		out, err := h.service.Bootstrap(r.Context(), p)
		if err != nil {
			writeStoreError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, out)
		return
	}
	if len(parts) == 1 && parts[0] == "heartbeat" && r.Method == http.MethodPost {
		writeJSON(w, http.StatusOK, map[string]any{"session": p.Session, "authorized": true})
		return
	}
	writeError(w, http.StatusNotFound, ErrNotFound)
}

func (h *HTTPServer) installations(w http.ResponseWriter, r *http.Request, parts []string) {
	p, err := h.human(r)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	workspaceID := r.URL.Query().Get("workspaceId")
	if workspaceID == "" {
		writeError(w, http.StatusBadRequest, fmt.Errorf("workspaceId is required"))
		return
	}
	if _, err = h.service.Store.Membership(r.Context(), p.Account.ID, workspaceID); err != nil {
		writeStoreError(w, err)
		return
	}
	if len(parts) == 0 && r.Method == http.MethodGet {
		items, err := h.service.Store.ListInstallations(r.Context(), workspaceID)
		if err != nil {
			writeStoreError(w, err)
			return
		}
		for index := range items {
			if items[index].RevokedAt == nil && (items[index].ExpiresAt == nil || items[index].ExpiresAt.After(h.service.Store.now())) {
				workers, err := h.service.Store.AgentWorkers(r.Context(), items[index].ID)
				if err != nil {
					writeStoreError(w, err)
					return
				}
				items[index].Workers = workers
			}
		}
		writeJSON(w, http.StatusOK, map[string]any{"installations": items})
		return
	}
	if len(parts) == 1 && r.Method == http.MethodPatch {
		var in struct {
			Authority             Authority `json:"authority"`
			UseWorkspaceAuthority bool      `json:"useWorkspaceAuthority"`
		}
		if !decode(w, r, &in) {
			return
		}
		if err := validateAgentAuthority(in.Authority); !in.UseWorkspaceAuthority && err != nil {
			writeError(w, http.StatusBadRequest, err)
			return
		}
		if !h.requireRecent(w, r, p) {
			return
		}
		previous, err := installationByID(r.Context(), h.service.Store.pool, parts[0])
		if err != nil {
			writeStoreError(w, err)
			return
		}
		installation, err := h.service.Store.UpdateAgentAuthority(r.Context(), p.Account.ID, workspaceID, parts[0], in.Authority, in.UseWorkspaceAuthority)
		if err != nil {
			writeStoreError(w, err)
			return
		}
		_ = h.service.Store.Audit(r.Context(), workspaceID, p.Actor, "agent.permissions.updated", parts[0], map[string]any{"authority": installation.Authority, "useWorkspaceAuthority": installation.UseWorkspaceAuthority, "previousAuthority": previous.Authority, "previousUseWorkspaceAuthority": previous.UseWorkspaceAuthority})
		if authorityRaised(previous.Authority, installation.Authority, previous.UseWorkspaceAuthority, installation.UseWorkspaceAuthority) {
			actor := p.Actor
			h.notifyWorkspaceOwners(r.Context(), workspaceID, actor, "Agent permissions raised in Canter", installation.Name+" ("+installation.Harness+") received broader permissions in your organization. Changed by "+actor.DisplayName+".\n\nReview this agent: "+strings.TrimRight(h.config.PublicURL, "/")+"/app/settings/agent\n")
		}
		writeJSON(w, http.StatusOK, installation)
		return
	}

	if len(parts) == 1 && r.Method == http.MethodDelete {
		role, err := h.service.Store.Membership(r.Context(), p.Account.ID, workspaceID)
		if err != nil || role != "owner" {
			writeStoreError(w, ErrForbidden)
			return
		}
		if err := h.service.Store.RevokeInstallation(r.Context(), workspaceID, parts[0]); err != nil {
			writeStoreError(w, err)
			return
		}
		_ = h.service.Store.Audit(r.Context(), workspaceID, p.Actor, "agent.revoked", parts[0], map[string]any{})
		w.WriteHeader(http.StatusNoContent)
		return
	}
	writeError(w, http.StatusNotFound, ErrNotFound)
}

func (h *HTTPServer) changeApprovals(w http.ResponseWriter, r *http.Request, parts []string) {
	if len(parts) < 1 || len(parts) > 2 || strings.TrimSpace(parts[0]) == "" {
		writeError(w, http.StatusNotFound, ErrNotFound)
		return
	}
	p, err := h.human(r)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	token := parts[0]
	if len(parts) == 1 && r.Method == http.MethodGet {
		review, err := h.service.Store.ReviewChangeApprovalCapability(r.Context(), token, p.Account.ID)
		if err != nil {
			writeStoreError(w, err)
			return
		}
		review.Change = publicChange(review.Change)
		writeJSON(w, http.StatusOK, review)
		return
	}
	if len(parts) == 2 && parts[1] == "approve" && r.Method == http.MethodPost {
		var input struct{}
		if !decode(w, r, &input) {
			return
		}
		review, err := h.service.Store.ConsumeChangeApprovalCapability(r.Context(), token, p.Account.ID)
		if err != nil {
			writeStoreError(w, err)
			return
		}
		change, err := h.service.AuthorizeChange(r.Context(), review.Capability.WorkspaceID, review.Capability.System, review.Capability.ChangeID, review.Capability.Digest, p.Actor)
		if err != nil {
			_ = h.service.Store.Audit(r.Context(), review.Capability.WorkspaceID, p.Actor, "change.approval-capability.failed", review.Capability.ID, map[string]any{"changeId": review.Capability.ChangeID})
			writeStoreError(w, err)
			return
		}
		execution, err := h.service.Store.EnqueueExecution(r.Context(), review.Capability.WorkspaceID, review.Capability.System, review.Capability.ChangeID, p.Actor)
		if err != nil {
			writeStoreError(w, err)
			return
		}
		if err = h.service.Store.RecordChangeApprovalExecution(r.Context(), review.Capability.ID, execution.ID); err != nil {
			writeStoreError(w, err)
			return
		}
		review.Capability.ExecutionID = execution.ID
		_ = h.service.Store.Audit(r.Context(), review.Capability.WorkspaceID, p.Actor, "change.approval-capability.consumed", review.Capability.ID, map[string]any{"changeId": review.Capability.ChangeID, "digest": review.Capability.Digest, "executionId": execution.ID, "requestedBy": review.Capability.RequestedBy.ID})
		_ = h.service.Store.Audit(r.Context(), review.Capability.WorkspaceID, p.Actor, "execution.queued", execution.ID, map[string]any{"changeId": review.Capability.ChangeID, "approvalCapabilityId": review.Capability.ID})
		writeJSON(w, http.StatusAccepted, ChangeApprovalResult{Capability: review.Capability, Change: publicChange(change), Execution: publicExecution(execution)})
		return
	}
	writeError(w, http.StatusNotFound, ErrNotFound)
}

// Workspace subtrees share the membership and feature gates in workspaces.
var workspaceSubtrees = map[string]func(*HTTPServer, http.ResponseWriter, *http.Request, Principal, string, []string){
	"customizations":        (*HTTPServer).workspaceCustomizations,
	"plugins":               (*HTTPServer).workspacePlugins,
	"secrets":               (*HTTPServer).workspaceSecrets,
	"billing":               (*HTTPServer).workspaceBilling,
	"wren-members":          (*HTTPServer).workspaceWrenMembers,
	"memory":                (*HTTPServer).workspaceMemory,
	"products":              (*HTTPServer).workspaceProducts,
	"sandboxes":             (*HTTPServer).workspaceSandboxes,
	"super-sandboxes":       (*HTTPServer).workspaceSuperSandboxes,
	"sandbox-snapshots":     (*HTTPServer).workspaceSandboxSnapshots,
	"sandbox-templates":     (*HTTPServer).workspaceSandboxTemplates,
	"ci":                    (*HTTPServer).workspaceCI,
	"wren-read":             (*HTTPServer).workspaceWrenRead,
	"wren-projects":         (*HTTPServer).workspaceWrenProjects,
	"app-accounts":          (*HTTPServer).workspaceAppAccounts,
	"wren-extensions":       (*HTTPServer).workspaceWrenExtensions,
	"wren-messaging":        (*HTTPServer).workspaceWrenMessaging,
	"wren-sharing":          (*HTTPServer).workspaceWrenSharing,
	"wren-templates":        (*HTTPServer).workspaceWrenTemplates,
	"wren-lifecycle":        (*HTTPServer).workspaceWrenLifecycle,
	"wren-media":            (*HTTPServer).workspaceWrenMedia,
	"wren-library":          (*HTTPServer).workspaceWrenArtifactLibrary,
	"wren-memory":           (*HTTPServer).workspaceWrenMemory,
	"wren-skills":           (*HTTPServer).workspaceWrenSkills,
	"wren-responsibilities": (*HTTPServer).workspaceWrenResponsibilities,
	"wren-artifacts":        (*HTTPServer).workspaceWrenArtifacts,
	"computers":             (*HTTPServer).workspaceComputers,
	"wren-jobs":             (*HTTPServer).workspaceWrenJobs,
	"rooms":                 (*HTTPServer).workspaceRooms,
	"wrens":                 (*HTTPServer).workspaceWrens,
	"conversations":         (*HTTPServer).conversations,
	"github":                (*HTTPServer).workspaceGitHub,
	"tasks":                 (*HTTPServer).workspaceTasks,
	"vps":                   (*HTTPServer).workspaceVPS,
	"initial-deployments":   (*HTTPServer).initialDeployments,
}

func (h *HTTPServer) workspaces(w http.ResponseWriter, r *http.Request, parts []string) {
	if len(parts) == 0 && r.Method == http.MethodPost {
		h.createWorkspace(w, r)
		return
	}
	if len(parts) == 1 && r.Method == http.MethodPatch {
		h.renameWorkspace(w, r, parts[0])
		return
	}
	if len(parts) < 2 {
		writeError(w, http.StatusNotFound, ErrNotFound)
		return
	}
	workspaceID := parts[0]
	p, err := h.principal(r)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	if err = h.allowWorkspace(r, p, workspaceID, false); err != nil {
		writeStoreError(w, err)
		return
	}
	if !h.service.Store.wrensAvailable() && (parts[1] == "wrens" || parts[1] == "rooms" || parts[1] == "computers" || (strings.HasPrefix(parts[1], "wren-") && parts[1] != "wren-members" && parts[1] != "wren-extensions")) {
		writeError(w, http.StatusNotFound, ErrNotFound)
		return
	}
	if subtree := workspaceSubtrees[parts[1]]; subtree != nil {
		subtree(h, w, r, p, workspaceID, parts[2:])
		return
	}
	if parts[1] == "ai-usage" && len(parts) == 2 {
		h.workspaceWrenAIUsage(w, r, p, workspaceID)
		return
	}
	if parts[1] == "dictation" && len(parts) == 2 {
		h.wrenDictation(w, r, p, Conversation{WorkspaceID: workspaceID})
		return
	}
	if parts[1] == "plugin-marketplace" && len(parts) == 2 && r.Method == http.MethodGet {
		catalog, err := currentPluginMarketplace(r.Context())
		if err != nil {
			writeStoreError(w, err)
			return
		}
		writeJSON(w, 200, catalog)
		return
	}
	if parts[1] == "agent-settings" && len(parts) == 2 {
		h.workspaceAgentSettings(w, r, p, workspaceID)
		return
	}

	if parts[1] == "bootstrap" && len(parts) == 2 && r.Method == http.MethodGet {
		data, err := h.service.Store.workspaceBootstrap(r.Context(), workspaceID)
		if err != nil {
			writeStoreError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"protocolVersion": "v1", "workspace": data.Workspace, "systems": data.Systems, "changes": data.Changes, "initialDeployments": data.Deployments, "capabilities": initialDeploymentCapabilities(workspaceID), "incidents": []any{}})
		return
	}
	if parts[1] == "welcome" && len(parts) == 2 {
		h.operatorWelcome(w, r, p, workspaceID)
		return
	}
	if parts[1] == "members" && (len(parts) == 2 || parts[2] != "rooms") {
		h.workspaceWrenMembers(w, r, p, workspaceID, parts[2:])
		return
	}
	if parts[1] == "audit" && len(parts) == 2 {
		h.workspaceAudit(w, r, p, workspaceID)
		return
	}
	if parts[1] == "wren-search" {
		h.workspaceWrenSearch(w, r, p, workspaceID)
		return
	}
	if parts[1] == "wren-replies" {
		h.workspaceWrenReplies(w, r, p, workspaceID)
		return
	}
	if parts[1] == "activity" && len(parts) == 2 && r.Method == http.MethodGet {
		actions, err := h.service.Store.ListWorkspaceActions(r.Context(), workspaceID)
		if err != nil {
			writeStoreError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"actions": actions})
		return
	}
	if parts[1] == "changes" && len(parts) == 2 && r.Method == http.MethodGet {
		changes, err := h.service.Store.ListChanges(r.Context(), workspaceID)
		if err != nil {
			writeStoreError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"changes": changes})
		return
	}
	if parts[1] == "artifacts" && len(parts) == 2 && r.Method == http.MethodPost {
		if err = h.allowWorkspace(r, p, workspaceID, true); err != nil {
			writeStoreError(w, err)
			return
		}
		if p.Installation != nil && !p.Installation.Authority.Draft {
			writeStoreError(w, ErrForbidden)
			return
		}
		// Reject excess uploads before reading or retaining their bodies. A
		// nonblocking gate avoids tying up handlers waiting for memory capacity.
		select {
		case h.artifactUploads <- struct{}{}:
			defer func() { <-h.artifactUploads }()
		default:
			writeError(w, http.StatusServiceUnavailable, fmt.Errorf("artifact upload capacity is full; retry shortly"))
			return
		}
		const maxArtifact = 64 << 20
		r.Body = http.MaxBytesReader(w, r.Body, maxArtifact)
		defer r.Body.Close()
		data, readErr := io.ReadAll(r.Body)
		if readErr != nil {
			writeError(w, http.StatusRequestEntityTooLarge, fmt.Errorf("artifact exceeds 64 MiB or could not be read: %w", readErr))
			return
		}
		artifact, uploadErr := h.service.UploadDeploymentArtifact(r.Context(), workspaceID, data, r.Header.Get("X-Canter-Filename"), r.Header.Get("Content-Type"), p.Actor)
		if uploadErr != nil {
			writeStoreError(w, uploadErr)
			return
		}
		writeJSON(w, http.StatusCreated, artifact)
		return
	}
	if parts[1] != "systems" {
		writeError(w, http.StatusNotFound, ErrNotFound)
		return
	}
	if len(parts) == 2 {
		if r.Method == http.MethodGet {
			systems, err := h.service.Store.ListSystems(r.Context(), workspaceID)
			if err != nil {
				writeStoreError(w, err)
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{"systems": systems})
			return
		}
		if r.Method == http.MethodPost {
			if err = h.allowWorkspace(r, p, workspaceID, true); err != nil {
				writeStoreError(w, err)
				return
			}
			var system sdk.System
			if !decode(w, r, &system) {
				return
			}
			record, err := h.service.PutSystem(r.Context(), workspaceID, system)
			if err != nil {
				writeStoreError(w, err)
				return
			}
			_ = h.service.Store.Audit(r.Context(), workspaceID, p.Actor, "system.registered", system.Metadata.Name, map[string]any{"revision": record.Revision})
			writeJSON(w, http.StatusCreated, record)
			return
		}
	}
	if len(parts) >= 3 {
		systemName := parts[2]
		if len(parts) == 3 && r.Method == http.MethodGet {
			view, err := h.service.InspectSystem(r.Context(), workspaceID, systemName)
			if err != nil {
				writeStoreError(w, err)
				return
			}
			writeJSON(w, http.StatusOK, view)
			return
		}
		if len(parts) == 4 && parts[3] == "policies" && r.Method == http.MethodGet {
			policies, err := h.service.Store.ListStandingPolicies(r.Context(), workspaceID, systemName)
			if err != nil {
				writeStoreError(w, err)
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{"policies": policies})
			return
		}
		if len(parts) == 4 && parts[3] == "policies" && r.Method == http.MethodPost {
			if p.Account == nil {
				writeStoreError(w, ErrForbidden)
				return
			}
			if err = h.allowWorkspace(r, p, workspaceID, true); err != nil {
				writeStoreError(w, err)
				return
			}
			var input CreateStandingPolicyInput
			if !decode(w, r, &input) {
				return
			}
			policy, err := h.service.Store.CreateStandingPolicy(r.Context(), workspaceID, systemName, p.Account.ID, input)
			if err != nil {
				writeStoreError(w, err)
				return
			}
			_ = h.service.Store.Audit(r.Context(), workspaceID, p.Actor, "standing-policy.created", policy.ID, map[string]any{"system": systemName, "digest": policy.Digest, "expiresAt": policy.ExpiresAt})
			writeJSON(w, http.StatusCreated, policy)
			return
		}
		if len(parts) == 5 && parts[3] == "policies" && r.Method == http.MethodGet {
			policy, err := h.service.Store.StandingPolicy(r.Context(), workspaceID, systemName, parts[4])
			if err != nil {
				writeStoreError(w, err)
				return
			}
			writeJSON(w, http.StatusOK, policy)
			return
		}
		if len(parts) == 6 && parts[3] == "policies" && parts[5] == "revoke" && r.Method == http.MethodPost {
			if p.Account == nil {
				writeStoreError(w, ErrForbidden)
				return
			}
			if err = h.allowWorkspace(r, p, workspaceID, true); err != nil {
				writeStoreError(w, err)
				return
			}
			policy, err := h.service.Store.RevokeStandingPolicy(r.Context(), workspaceID, systemName, parts[4], p.Account.ID)
			if err != nil {
				writeStoreError(w, err)
				return
			}
			_ = h.service.Store.Audit(r.Context(), workspaceID, p.Actor, "standing-policy.revoked", policy.ID, map[string]any{"system": systemName, "digest": policy.Digest})
			writeJSON(w, http.StatusOK, policy)
			return
		}
		if len(parts) == 4 && parts[3] == "changes" && r.Method == http.MethodPost {
			if err = h.allowWorkspace(r, p, workspaceID, true); err != nil {
				writeStoreError(w, err)
				return
			}
			if p.Installation != nil && !p.Installation.Authority.Draft {
				writeStoreError(w, ErrForbidden)
				return
			}
			var request sdk.ChangeRequest
			if !decode(w, r, &request) {
				return
			}
			change, err := h.service.DraftChange(r.Context(), workspaceID, systemName, request, p.Actor)
			if err != nil {
				writeStoreError(w, err)
				return
			}
			writeJSON(w, http.StatusCreated, publicChange(change))
			return
		}
		if len(parts) >= 5 && parts[3] == "changes" {
			changeID := parts[4]
			if len(parts) == 5 && r.Method == http.MethodGet {
				change, err := h.service.InspectChangeWithExecution(r.Context(), workspaceID, systemName, changeID)
				if err != nil {
					writeStoreError(w, err)
					return
				}
				writeJSON(w, http.StatusOK, change)
				return
			}
			if len(parts) == 6 && parts[5] == "execution" && r.Method == http.MethodGet {
				execution, err := h.service.Store.ExecutionForChange(r.Context(), workspaceID, systemName, changeID)
				if err != nil {
					writeStoreError(w, err)
					return
				}
				writeJSON(w, http.StatusOK, publicExecution(execution))
				return
			}
			if len(parts) == 6 && parts[5] == "approval-links" && r.Method == http.MethodPost {
				if p.Installation == nil || p.Session == nil {
					writeStoreError(w, ErrForbidden)
					return
				}
				if !p.Installation.Authority.Draft {
					writeStoreError(w, ErrForbidden)
					return
				}
				var input struct {
					Digest string `json:"digest"`
				}
				if !decode(w, r, &input) {
					return
				}
				capability, err := h.service.Store.CreateChangeApprovalCapability(r.Context(), workspaceID, systemName, changeID, input.Digest, p, h.config.PublicURL)
				if err != nil {
					writeStoreError(w, err)
					return
				}
				_ = h.service.Store.Audit(r.Context(), workspaceID, p.Actor, "change.approval-capability.created", capability.ID, map[string]any{"system": systemName, "changeId": changeID, "digest": input.Digest, "expiresAt": capability.ExpiresAt})
				writeJSON(w, http.StatusCreated, capability)
				return
			}
			if len(parts) == 6 && parts[5] == "apply-under-policy" && r.Method == http.MethodPost {
				if p.Installation == nil || p.Session == nil {
					writeStoreError(w, ErrForbidden)
					return
				}
				if err = h.allowWorkspace(r, p, workspaceID, true); err != nil {
					writeStoreError(w, err)
					return
				}
				var input struct {
					Digest string `json:"digest"`
				}
				if !decode(w, r, &input) {
					return
				}
				result, err := h.service.ApplyChangeUnderPolicy(r.Context(), workspaceID, systemName, changeID, input.Digest, p)
				if err != nil {
					writeStoreError(w, err)
					return
				}
				status := http.StatusOK
				if result.Execution != nil {
					status = http.StatusAccepted
				}
				writeJSON(w, status, publicPolicyApplyResult(result))
				return
			}
			if len(parts) == 6 && parts[5] == "authorize" && r.Method == http.MethodPost {
				if p.Account == nil && !agentCanApply(p) {
					writeStoreError(w, ErrForbidden)
					return
				}
				if err = h.allowWorkspace(r, p, workspaceID, true); err != nil {
					writeStoreError(w, err)
					return
				}
				var in struct {
					Digest string `json:"digest"`
				}
				if !decode(w, r, &in) {
					return
				}
				change, err := h.service.AuthorizeChange(r.Context(), workspaceID, systemName, changeID, in.Digest, p.Actor)
				if err != nil {
					writeStoreError(w, err)
					return
				}
				writeJSON(w, http.StatusOK, publicChange(change))
				return
			}
			if len(parts) == 6 && parts[5] == "apply" && r.Method == http.MethodPost {
				if p.Account == nil && !agentCanApply(p) {
					writeStoreError(w, ErrForbidden)
					return
				}
				if err = h.allowWorkspace(r, p, workspaceID, true); err != nil {
					writeStoreError(w, err)
					return
				}
				change, err := h.service.InspectChange(r.Context(), workspaceID, systemName, changeID)
				if err != nil {
					writeStoreError(w, err)
					return
				}
				if change.Phase != "authorized" {
					writeError(w, http.StatusConflict, fmt.Errorf("change must be authorized before it can be queued"))
					return
				}
				execution, err := h.service.Store.EnqueueExecution(r.Context(), workspaceID, systemName, changeID, p.Actor)
				if err != nil {
					writeStoreError(w, err)
					return
				}
				_ = h.service.Store.Audit(r.Context(), workspaceID, p.Actor, "execution.queued", execution.ID, map[string]any{"changeId": changeID})
				writeJSON(w, http.StatusAccepted, publicExecution(execution))
				return
			}
		}
	}
	writeError(w, http.StatusNotFound, ErrNotFound)
}

func (h *HTTPServer) initialDeployments(w http.ResponseWriter, r *http.Request, p Principal, workspaceID string, parts []string) {
	if len(parts) == 0 && r.Method == http.MethodGet {
		items, err := h.service.Store.ListInitialDeployments(r.Context(), workspaceID)
		if err != nil {
			writeStoreError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"initialDeployments": items})
		return
	}
	if len(parts) == 0 && r.Method == http.MethodPost {
		if err := h.allowWorkspace(r, p, workspaceID, true); err != nil {
			writeStoreError(w, err)
			return
		}
		if p.Installation != nil && !p.Installation.Authority.Draft {
			writeStoreError(w, ErrForbidden)
			return
		}
		var input DraftInitialDeploymentInput
		if !decode(w, r, &input) {
			return
		}
		deployment, err := h.service.DraftInitialDeployment(r.Context(), workspaceID, input, p.Actor)
		if err != nil {
			writeStoreError(w, err)
			return
		}
		writeJSON(w, http.StatusCreated, publicInitialDeployment(deployment))
		return
	}
	if len(parts) == 1 && r.Method == http.MethodGet {
		deployment, err := h.service.Store.InitialDeployment(r.Context(), workspaceID, parts[0])
		if err != nil {
			writeStoreError(w, err)
			return
		}
		var replacement string
		if deployment.Phase == "failed" && isInitialDeploymentStaleFailure(deployment.Failure) {
			replacement, _ = h.service.Store.replacementInitialDeploymentID(r.Context(), deployment)
		}
		response := struct {
			InitialDeployment
			ReplacementDeploymentID string `json:"replacementDeploymentId,omitempty"`
		}{publicInitialDeployment(deployment), replacement}
		writeJSON(w, http.StatusOK, response)
		return
	}
	if len(parts) == 2 && parts[1] == "authorize" && r.Method == http.MethodPost {
		if p.Account == nil && !agentCanApply(p) {
			writeStoreError(w, ErrForbidden)
			return
		}
		if err := h.allowWorkspace(r, p, workspaceID, true); err != nil {
			writeStoreError(w, err)
			return
		}
		var input struct {
			Digest string `json:"digest"`
		}
		if !decode(w, r, &input) {
			return
		}
		deployment, err := h.service.AuthorizeInitialDeployment(r.Context(), workspaceID, parts[0], input.Digest, p.Actor)
		if err != nil {
			writeStoreError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, publicInitialDeployment(deployment))
		return
	}
	if len(parts) == 2 && parts[1] == "apply" && r.Method == http.MethodPost {
		if p.Account == nil && !agentCanApply(p) {
			writeStoreError(w, ErrForbidden)
			return
		}
		if err := h.allowWorkspace(r, p, workspaceID, true); err != nil {
			writeStoreError(w, err)
			return
		}
		execution, err := h.service.Store.EnqueueInitialDeployment(r.Context(), workspaceID, parts[0], p.Actor)
		if err != nil {
			writeStoreError(w, err)
			return
		}
		_ = h.service.Store.Audit(r.Context(), workspaceID, p.Actor, "initial-deployment.queued", execution.ID, map[string]any{"deploymentId": parts[0]})
		writeJSON(w, http.StatusAccepted, publicInitialDeploymentExecution(execution))
		return
	}
	writeError(w, http.StatusNotFound, ErrNotFound)
}

func (h *HTTPServer) executions(w http.ResponseWriter, r *http.Request, parts []string) {
	if len(parts) != 1 || r.Method != http.MethodGet {
		writeError(w, http.StatusNotFound, ErrNotFound)
		return
	}
	p, err := h.principal(r)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	execution, err := h.service.Store.Execution(r.Context(), parts[0])
	if err != nil {
		writeStoreError(w, err)
		return
	}
	if err = h.allowWorkspace(r, p, execution.WorkspaceID, false); err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, publicExecution(execution))
}

func (h *HTTPServer) initialDeploymentExecutions(w http.ResponseWriter, r *http.Request, parts []string) {
	if len(parts) != 1 || r.Method != http.MethodGet {
		writeError(w, http.StatusNotFound, ErrNotFound)
		return
	}
	p, err := h.principal(r)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	execution, err := h.service.Store.InitialDeploymentExecution(r.Context(), parts[0])
	if err != nil {
		writeStoreError(w, err)
		return
	}
	if err = h.allowWorkspace(r, p, execution.WorkspaceID, false); err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, publicInitialDeploymentExecution(execution))
}

func (h *HTTPServer) principal(r *http.Request) (Principal, error) {
	if token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer "); ok {
		token = strings.TrimSpace(token)
		if strings.HasPrefix(token, cliTokenPrefix) {
			if !h.config.CLIAuthEnabled || !cliReadRoute(r) {
				return Principal{}, ErrForbidden
			}
			return h.service.Store.resolveCLIToken(r.Context(), token)
		}
		if strings.HasPrefix(token, personalAPIKeyPrefix) {
			return h.service.Store.ResolvePersonalAPIKey(r.Context(), token)
		}
		return h.agentPrincipal(r)
	}
	return h.human(r)
}

// cliReadRoute is the complete read surface a dedicated CLI credential may
// use: identity, sandbox/CI inspection and a single VPS connection. Matching is on
// canonical literal path segments; encoded separators or any other path
// anomaly are rejected rather than normalized. Everything else — writes,
// device management, billing, agent routes — is forbidden even where a
// handler would not consult the principal.
func cliReadRoute(r *http.Request) bool {
	if r.Method != http.MethodGet {
		return false
	}
	path := r.URL.Path
	if !strings.HasPrefix(path, "/v1/") || r.URL.EscapedPath() != path {
		return false
	}
	parts := strings.Split(path[1:], "/")
	for _, segment := range parts {
		if segment == "" || segment == "." || segment == ".." || strings.Contains(segment, "\\") {
			return false
		}
	}
	switch {
	case len(parts) == 2 && parts[0] == "v1" && parts[1] == "me":
		return true
	case len(parts) == 4 && parts[1] == "cli" && parts[2] == "vps":
		return cliVPSID.MatchString(parts[3])
	case len(parts) == 4 && parts[0] == "v1" && parts[1] == "workspaces" && (parts[3] == "sandboxes" || parts[3] == "ci"):
		return true
	case len(parts) == 6 && parts[0] == "v1" && parts[1] == "workspaces" && parts[3] == "ci" && parts[4] == "jobs":
		return true
	}
	return false
}

// cliSessionRoute is the one non-read route a CLI credential may exercise:
// its own revocation, by its own bearer.
func cliSessionRoute(r *http.Request) bool {
	return r.Method == http.MethodDelete && r.URL.Path == "/v1/cli/session" && r.URL.EscapedPath() == r.URL.Path
}
func (h *HTTPServer) human(r *http.Request) (Principal, error) {
	// Account-security and approval endpoints use browser sessions.
	if r.Header.Get("Authorization") != "" {
		return Principal{}, ErrUnauthorized
	}
	cookie, err := h.humanCookie(r)
	if err != nil {
		return Principal{}, ErrUnauthorized
	}
	return h.service.Store.ResolveHuman(r.Context(), cookie.Value)
}
func (h *HTTPServer) agentPrincipal(r *http.Request) (Principal, error) {
	value := r.Header.Get("Authorization")
	if !strings.HasPrefix(value, "Bearer ") {
		return Principal{}, ErrUnauthorized
	}
	return h.service.Store.ResolveAgent(r.Context(), strings.TrimSpace(strings.TrimPrefix(value, "Bearer ")))
}
func (h *HTTPServer) allowWorkspace(r *http.Request, p Principal, workspaceID string, write bool) error {
	if p.Installation != nil {
		if p.WorkspaceID != workspaceID {
			return ErrForbidden
		}
		if !p.Installation.Authority.Inspect {
			return ErrForbidden
		}
		if write && !p.Installation.Authority.Draft {
			return ErrForbidden
		}
		return nil
	}
	if p.Account == nil {
		return ErrUnauthorized
	}
	role, err := h.service.Store.Membership(r.Context(), p.Account.ID, workspaceID)
	if err != nil {
		return err
	}
	if write && role == "viewer" {
		return ErrForbidden
	}
	return nil
}

func (h *HTTPServer) setHumanCookie(w http.ResponseWriter, value string, lifetime time.Duration) {
	maxAge := int(lifetime.Seconds())
	if lifetime < 0 {
		maxAge = -1
	}
	http.SetCookie(w, &http.Cookie{Name: h.humanCookieName(), Value: value, Path: "/", HttpOnly: true, Secure: h.config.CookieSecure, SameSite: http.SameSiteLaxMode, MaxAge: maxAge, Expires: time.Now().Add(lifetime)})
}

func (h *HTTPServer) humanCookieName() string {
	if h.config.CookieSecure {
		return "__Host-canter_session"
	}
	return "canter_session"
}

func (h *HTTPServer) humanCookie(r *http.Request) (*http.Cookie, error) {
	return r.Cookie(h.humanCookieName())
}

func isUnsafeMethod(method string) bool {
	return method != http.MethodGet && method != http.MethodHead && method != http.MethodOptions
}

func (h *HTTPServer) trustedHumanOrigin(r *http.Request) bool {
	origin := strings.TrimSpace(r.Header.Get("Origin"))
	if origin == "" {
		return false
	}
	requested, err := url.Parse(origin)
	if err != nil || requested.Scheme == "" || requested.Host == "" || requested.User != nil || requested.Path != "" || requested.RawQuery != "" || requested.Fragment != "" {
		return false
	}
	public, err := url.Parse(strings.TrimRight(h.config.PublicURL, "/"))
	if err != nil || public.Scheme == "" || public.Host == "" {
		return false
	}
	if !strings.EqualFold(requested.Scheme, public.Scheme) {
		return false
	}
	if strings.EqualFold(requested.Host, public.Host) {
		return true
	}
	// Local development is reachable through both localhost and loopback IPs.
	// Keep this exception limited to HTTP development on the configured port;
	// deployed origins and secure cookies still require an exact origin match.
	return !h.config.CookieSecure && public.Scheme == "http" && requested.Port() == public.Port() &&
		isLoopbackOriginHost(public.Hostname()) && isLoopbackOriginHost(requested.Hostname())
}

func isLoopbackOriginHost(host string) bool {
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

func decode(w http.ResponseWriter, r *http.Request, target any) bool {
	return decodeLimit(w, r, target, 2<<20)
}
func decodeLimit(w http.ResponseWriter, r *http.Request, target any, limit int64) bool {
	contentType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || !strings.EqualFold(contentType, "application/json") {
		writeError(w, http.StatusUnsupportedMediaType, fmt.Errorf("Content-Type must be application/json"))
		return false
	}
	r.Body = http.MaxBytesReader(w, r.Body, limit)
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		writeError(w, http.StatusBadRequest, fmt.Errorf("invalid JSON: %w", err))
		return false
	}
	if err := decoder.Decode(&struct{}{}); err != io.EOF {
		writeError(w, http.StatusBadRequest, fmt.Errorf("request must contain one JSON object"))
		return false
	}
	return true
}
func writeJSON(w http.ResponseWriter, status int, value any) {
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}
func writeError(w http.ResponseWriter, status int, err error) {
	detail := map[string]any{"message": err.Error()}
	if errors.Is(err, errDeploymentApprovalStale) {
		detail["code"] = "deployment_approval_stale"
	}
	var unsupported *computeclass.UnsupportedClassError
	if errors.As(err, &unsupported) {
		detail["code"] = computeclass.UnsupportedCode
		detail["retryable"] = false
		detail["supportedHostClasses"] = sdk.SupportedHostClasses()
	}
	writeJSON(w, status, map[string]any{"error": detail})
}
func methodNotAllowed(w http.ResponseWriter) {
	writeError(w, http.StatusMethodNotAllowed, fmt.Errorf("method not allowed"))
}
func writeStoreError(w http.ResponseWriter, err error) {
	status := http.StatusBadRequest
	// Guest-agent failures carry a stable machine code; map the useful ones to
	// real 4xx/5xx instead of collapsing to a generic request error.
	var remote *wrencomputer.Error
	if errors.As(err, &remote) {
		switch remote.Code {
		case "not_found":
			status = http.StatusNotFound
		case "conflict":
			status = http.StatusConflict
		case "forbidden":
			status = http.StatusForbidden
		case "too_large":
			status = http.StatusRequestEntityTooLarge
		case "metrics_unavailable":
			status = http.StatusServiceUnavailable
		default:
			status = http.StatusBadRequest
		}
		writeError(w, status, err)
		return
	}
	switch {
	case errors.Is(err, ErrUnauthorized):
		status = http.StatusUnauthorized
	case errors.Is(err, ErrForbidden):
		status = http.StatusForbidden
	case errors.Is(err, ErrNotFound):
		status = http.StatusNotFound
	case errors.Is(err, ErrConflict):
		status = http.StatusConflict
	case errors.Is(err, ErrCapacity):
		status = http.StatusTooManyRequests
	case errors.Is(err, ErrDevicePending):
		status = http.StatusPreconditionRequired
	case errors.Is(err, ErrDeviceDenied), errors.Is(err, ErrAgentPairingCancelled):
		status = http.StatusForbidden
	case errors.Is(err, ErrDeviceExpired), errors.Is(err, errCLIRequestGone):
		status = http.StatusGone
	}
	writeError(w, status, err)
}
