package controlplane

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"math/big"
	"regexp"
	"strings"
	"time"

	"github.com/canter0/canter/sdk"
	"github.com/jackc/pgx/v5"
)

// Dedicated human CLI credentials. They are issued only through the browser
// device approval flow, never refreshed, and default to scoped reads and
// self-revocation. Free sandbox control requires a separate device grant.
// They are not browser cookies, personal API keys,
// agent tokens, or SSH credentials.
const (
	cliTokenPrefix        = "canter_cli_"
	cliTokenSecretBytes   = 32
	cliTokenLifetime      = 30 * 24 * time.Hour
	cliTokenDisplayLen    = 18
	cliTokenListLimit     = 100
	cliDeviceLifetime     = 15 * time.Minute
	cliDevicePollSeconds  = 3
	cliDeviceRequestIDPfx = "clr_"
	cliTokenIDPfx         = "clt_"
	cliSetupIDPfx         = "cls_"
	cliDeviceLabel        = "Canter CLI"
)

// Crockford base32: 32 symbols without I, L, O or U. Codes are typed into the
// browser by hand, so ambiguous glyphs never appear; input is normalized the
// same way before lookup.
const cliUserCodeAlphabet = "0123456789ABCDEFGHJKMNPQRSTVWXYZ"
const cliUserCodeLength = 8

// cliRequestIDPattern matches the opaque public request reference: the clr_
// prefix plus base64.RawURLEncoding of 12 random bytes.
var cliRequestIDPattern = regexp.MustCompile(`^clr_[A-Za-z0-9_-]{16}$`)

var (
	errCLIRequestGone     = errors.New("this sign-in request expired; run canter login again")
	errCLIPersonalMissing = fmt.Errorf("%w: this account has no provable personal workspace; contact support to finish Canter CLI setup", ErrConflict)
	errCLIApprovalStale   = fmt.Errorf("%w: this approval is no longer current; run canter login again", ErrDevicePending)
)

// cliUserCodeError is a user-facing code-entry failure reported as 400 rather
// than an auth or conflict error.
type cliUserCodeError struct{ message string }

func (e cliUserCodeError) Error() string { return e.message }

type cliDeviceRequest struct {
	ID, UserCode, State               string
	AccountID, SessionID, WorkspaceID string
	AuthVersion                       int64
	CallbackPort                      int
	CallbackState, CallbackCode       string
	ApprovedAt, DeniedAt, RedeemedAt  *time.Time
	CreatedAt, ExpiresAt, UpdatedAt   time.Time
}

type CLIToken struct {
	ID             string     `json:"id"`
	Label          string     `json:"label"`
	Prefix         string     `json:"prefix"`
	CreatedAt      time.Time  `json:"createdAt"`
	ExpiresAt      time.Time  `json:"expiresAt"`
	LastUsedAt     *time.Time `json:"lastUsedAt,omitempty"`
	RevokedAt      *time.Time `json:"revokedAt,omitempty"`
	SandboxAccess  bool       `json:"sandboxAccess"`
	sandboxGrantID string
}

func newCLIUserCode() (string, error) {
	var b strings.Builder
	b.Grow(cliUserCodeLength)
	max := big.NewInt(int64(len(cliUserCodeAlphabet)))
	for i := 0; i < cliUserCodeLength; i++ {
		n, err := rand.Int(rand.Reader, max)
		if err != nil {
			return "", err
		}
		b.WriteByte(cliUserCodeAlphabet[n.Int64()])
	}
	return b.String(), nil
}

func formatCLIUserCode(code string) string {
	if len(code) > 4 {
		return code[:4] + "-" + code[4:]
	}
	return code
}

// normalizeCLIUserCode maps hand-entered codes to their canonical form:
// uppercased, separators stripped, and ambiguous glyphs folded to Crockford
// equivalents. Anything outside the alphabet is rejected.
func normalizeCLIUserCode(code string) (string, error) {
	var b strings.Builder
	for _, r := range strings.ToUpper(strings.TrimSpace(code)) {
		switch {
		case r == '-' || r == ' ' || r == '_' || r == '\t' || r == '\n' || r == '\r':
			continue
		case r == 'O':
			b.WriteByte('0')
		case r == 'I' || r == 'L':
			b.WriteByte('1')
		case strings.IndexRune(cliUserCodeAlphabet, r) >= 0:
			b.WriteRune(r)
		default:
			return "", cliUserCodeError{"code may only contain letters and digits"}
		}
	}
	if b.Len() != cliUserCodeLength {
		return "", cliUserCodeError{fmt.Sprintf("code must be %d characters", cliUserCodeLength)}
	}
	return b.String(), nil
}

// validCLISecretBody reports whether body is 32 random bytes in canonical
// unpadded base64url.
func validCLISecretBody(body string) bool {
	if len(body) != base64.RawURLEncoding.EncodedLen(cliTokenSecretBytes) {
		return false
	}
	raw, err := base64.RawURLEncoding.Strict().DecodeString(body)
	return err == nil && len(raw) == cliTokenSecretBytes
}

// validCLIToken reports whether token has the exact CLI credential shape: the
// fixed prefix plus 32 random bytes in unpadded base64url, matching the
// personal-key convention.
func validCLIToken(token string) bool {
	return strings.HasPrefix(token, cliTokenPrefix) && validCLISecretBody(strings.TrimPrefix(token, cliTokenPrefix))
}

const cliDeviceRequestColumns = `id,user_code,state,COALESCE(account_id,''),COALESCE(session_id,''),COALESCE(workspace_id,''),COALESCE(auth_version,0),callback_port,callback_state,callback_code,approved_at,denied_at,redeemed_at,created_at,expires_at,updated_at`

func scanCLIDeviceRequest(row pgx.Row) (cliDeviceRequest, error) {
	var d cliDeviceRequest
	err := row.Scan(&d.ID, &d.UserCode, &d.State, &d.AccountID, &d.SessionID, &d.WorkspaceID, &d.AuthVersion, &d.CallbackPort, &d.CallbackState, &d.CallbackCode, &d.ApprovedAt, &d.DeniedAt, &d.RedeemedAt, &d.CreatedAt, &d.ExpiresAt, &d.UpdatedAt)
	return d, err
}

// StartCLIDevice opens an unbound device request. The device secret is the
// only copy ever produced; only its hash is stored. A nonzero callbackPort
// registers an automatic same-machine handoff: the CLI's literal loopback
// listener (port plus an independently generated callback state and a fresh
// one-time browser code) that a forwarded launcher on another machine cannot
// reach or prove.
func (s *Store) StartCLIDevice(ctx context.Context, callbackPort int, callbackState string) (deviceCode string, d cliDeviceRequest, err error) {
	if callbackPort != 0 {
		if callbackPort < 1024 || callbackPort > 65535 {
			return "", d, errors.New("callback port must be between 1024 and 65535")
		}
		if !validCLISecretBody(callbackState) {
			return "", d, errors.New("callback state is malformed")
		}
		if d.CallbackCode, err = newSecret("", 32); err != nil {
			return "", d, err
		}
	} else if callbackState != "" {
		return "", d, errors.New("callback state requires a callback port")
	}
	d.CallbackPort, d.CallbackState = callbackPort, callbackState
	deviceCode, err = newSecret("", 32)
	if err != nil {
		return "", d, err
	}
	d.ID, err = newID(cliDeviceRequestIDPfx)
	if err != nil {
		return "", d, err
	}
	now := s.now()
	d.CreatedAt, d.UpdatedAt = now, now
	d.ExpiresAt = now.Add(cliDeviceLifetime)
	d.State = "pending_identity"
	for attempt := 0; attempt < 3; attempt++ {
		code, err := newCLIUserCode()
		if err != nil {
			return "", d, err
		}
		d.UserCode = code
		_, err = s.pool.Exec(ctx, `INSERT INTO cli_device_requests(id,device_secret_hash,user_code,state,callback_port,callback_state,callback_code,expires_at,created_at,updated_at) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$9)`, d.ID, secretHash(deviceCode), d.UserCode, d.State, d.CallbackPort, d.CallbackState, d.CallbackCode, d.ExpiresAt, now)
		if err == nil {
			return deviceCode, d, nil
		}
		if !strings.Contains(err.Error(), "cli_device_requests_user_code_key") {
			return "", d, err
		}
	}
	return "", d, fmt.Errorf("could not allocate a sign-in code")
}

// cliDeviceForSecret fetches a request by its device secret hash.
func (s *Store) cliDeviceForSecret(ctx context.Context, q querier, secret string) (cliDeviceRequest, error) {
	return scanCLIDeviceRequest(q.QueryRow(ctx, `SELECT `+cliDeviceRequestColumns+` FROM cli_device_requests WHERE device_secret_hash=$1`, secretHash(secret)))
}

// cliPoll is the CLI token-endpoint view of a request. Only "ready" carries a
// credential, and only for the single atomic redemption.
type cliPoll struct {
	Status    string
	Token     string
	Email     string
	ExpiresAt time.Time
}

// PollCLIDevice resolves a device poll. Terminal states never issue a token;
// a consumed request reports expired so a lost redeem response restarts login.
func (s *Store) PollCLIDevice(ctx context.Context, deviceSecret, browserCode string) (cliPoll, error) {
	d, err := s.cliDeviceForSecret(ctx, s.pool, deviceSecret)
	if errors.Is(err, pgx.ErrNoRows) {
		return cliPoll{}, ErrUnauthorized
	}
	if err != nil {
		return cliPoll{}, err
	}
	if d.State != "ready" {
		switch d.State {
		case "pending_identity", "pending_card":
			if s.now().After(d.ExpiresAt) {
				_, _ = s.pool.Exec(ctx, `UPDATE cli_device_requests SET state='expired',callback_code='',updated_at=$2 WHERE id=$1 AND state=$3`, d.ID, s.now(), d.State)
				return cliPoll{Status: "expired"}, nil
			}
			return cliPoll{Status: d.State}, nil
		case "denied":
			return cliPoll{Status: "denied"}, nil
		default:
			// expired and redeemed are both terminal for the CLI; a lost redeem
			// response requires a fresh login rather than a second token.
			return cliPoll{Status: "expired"}, nil
		}
	}
	return s.redeemCLIDevice(ctx, d.ID, browserCode)
}

// redeemCLIDevice consumes a ready request exactly once. Before issuing, it
// rechecks the bound account's auth_version, the approving session, the
// personal-workspace association and owner membership inside one transaction.
func (s *Store) redeemCLIDevice(ctx context.Context, requestID, browserCode string) (cliPoll, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return cliPoll{}, err
	}
	defer tx.Rollback(ctx)
	d, err := scanCLIDeviceRequest(tx.QueryRow(ctx, `SELECT `+cliDeviceRequestColumns+` FROM cli_device_requests WHERE id=$1 FOR UPDATE`, requestID))
	if errors.Is(err, pgx.ErrNoRows) {
		return cliPoll{}, ErrUnauthorized
	}
	if err != nil {
		return cliPoll{}, err
	}
	expire := func() (cliPoll, error) {
		if _, err := tx.Exec(ctx, `UPDATE cli_device_requests SET state='expired',callback_code='',updated_at=$2 WHERE id=$1 AND state='ready'`, d.ID, s.now()); err != nil {
			return cliPoll{}, err
		}
		return cliPoll{Status: "expired"}, tx.Commit(ctx)
	}
	if d.State != "ready" {
		status := d.State
		if status == "redeemed" {
			status = "expired"
		}
		return cliPoll{Status: status}, tx.Commit(ctx)
	}
	if s.now().After(d.ExpiresAt) {
		return expire()
	}
	if d.CallbackPort > 0 {
		// Automatic requests additionally require the one-time browser code
		// delivered only to the CLI's loopback listener by the bound browser.
		// A missing proof keeps polling; a wrong proof never consumes.
		if browserCode == "" {
			return cliPoll{Status: "pending_browser"}, nil
		}
		if subtle.ConstantTimeCompare([]byte(browserCode), []byte(d.CallbackCode)) != 1 {
			return cliPoll{}, ErrForbidden
		}
	}
	// Recheck the durable bindings captured at approval.
	var accountOK bool
	err = tx.QueryRow(ctx, `SELECT auth_version=$2 AND disabled_at IS NULL AND email_verified_at IS NOT NULL FROM accounts WHERE id=$1`, d.AccountID, d.AuthVersion).Scan(&accountOK)
	if err != nil || !accountOK {
		if err == nil || errors.Is(err, pgx.ErrNoRows) {
			return expire()
		}
		return cliPoll{}, err
	}
	var sessionOK bool
	err = tx.QueryRow(ctx, `SELECT revoked_at IS NULL AND expires_at>$3 AND auth_version=$4 FROM human_sessions WHERE id=$1 AND account_id=$2`, d.SessionID, d.AccountID, s.now(), d.AuthVersion).Scan(&sessionOK)
	if err != nil || !sessionOK {
		if err == nil || errors.Is(err, pgx.ErrNoRows) {
			return expire()
		}
		return cliPoll{}, err
	}
	var workspaceOK bool
	err = tx.QueryRow(ctx, `SELECT apw.workspace_id=$2 AND EXISTS(SELECT 1 FROM memberships m WHERE m.account_id=$1 AND m.workspace_id=$2 AND m.role='owner') FROM account_personal_workspaces apw WHERE apw.account_id=$1`, d.AccountID, d.WorkspaceID).Scan(&workspaceOK)
	if err != nil || !workspaceOK {
		if err == nil || errors.Is(err, pgx.ErrNoRows) {
			return expire()
		}
		return cliPoll{}, err
	}
	token, err := newSecret(cliTokenPrefix, cliTokenSecretBytes)
	if err != nil {
		return cliPoll{}, err
	}
	tokenID, err := newID(cliTokenIDPfx)
	if err != nil {
		return cliPoll{}, err
	}
	now := s.now()
	expiresAt := now.Add(cliTokenLifetime)
	result, err := tx.Exec(ctx, `UPDATE cli_device_requests SET state='redeemed',redeemed_at=$2,callback_code='',updated_at=$2 WHERE id=$1 AND state='ready'`, d.ID, now)
	if err != nil {
		return cliPoll{}, err
	}
	if result.RowsAffected() != 1 {
		return cliPoll{Status: "expired"}, tx.Commit(ctx)
	}
	if _, err = tx.Exec(ctx, `INSERT INTO cli_tokens(id,account_id,request_id,label,token_hash,prefix,auth_version,created_at,expires_at) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9)`, tokenID, d.AccountID, d.ID, cliDeviceLabel, secretHash(token), token[:cliTokenDisplayLen], d.AuthVersion, now, expiresAt); err != nil {
		return cliPoll{}, err
	}
	var email string
	if err = tx.QueryRow(ctx, `SELECT email FROM accounts WHERE id=$1`, d.AccountID).Scan(&email); err != nil {
		return cliPoll{}, err
	}
	if err = tx.Commit(ctx); err != nil {
		return cliPoll{}, err
	}
	return cliPoll{Status: "ready", Token: token, Email: email, ExpiresAt: expiresAt}, nil
}

// ApproveCLIDeviceTx binds a pending request to the approving account, session
// and personal workspace inside the caller's transaction. The account row and
// session were already locked and rechecked by the handler.
func (s *Store) approveCLIDeviceTx(ctx context.Context, tx pgx.Tx, a authAccount, sessionID, userCode, requestID string, createPersonalWorkspace bool) (cliDeviceRequest, error) {
	var d cliDeviceRequest
	var err error
	if requestID != "" {
		// Automatic handoff: the opaque request ID selects, and only an
		// automatic row may be approved by it — a typed code cannot approve
		// an automatic request, nor can a request ID approve a manual one.
		if !cliRequestIDPattern.MatchString(requestID) {
			return cliDeviceRequest{}, ErrNotFound
		}
		d, err = scanCLIDeviceRequest(tx.QueryRow(ctx, `SELECT `+cliDeviceRequestColumns+` FROM cli_device_requests WHERE id=$1 AND callback_port>0 FOR UPDATE`, requestID))
		if errors.Is(err, pgx.ErrNoRows) {
			return cliDeviceRequest{}, ErrNotFound
		}
	} else {
		var code string
		code, err = normalizeCLIUserCode(userCode)
		if err != nil {
			return cliDeviceRequest{}, err
		}
		d, err = scanCLIDeviceRequest(tx.QueryRow(ctx, `SELECT `+cliDeviceRequestColumns+` FROM cli_device_requests WHERE user_code=$1 AND callback_port=0 FOR UPDATE`, code))
		if errors.Is(err, pgx.ErrNoRows) {
			return cliDeviceRequest{}, cliUserCodeError{"code not recognized; check the code shown in your terminal"}
		}
	}
	if err != nil {
		return cliDeviceRequest{}, err
	}
	now := s.now()
	if d.State == "denied" || d.State == "redeemed" {
		return cliDeviceRequest{}, errCLIRequestGone
	}
	if d.State == "expired" || !now.Before(d.ExpiresAt) {
		if d.State != "expired" {
			if _, err = tx.Exec(ctx, `UPDATE cli_device_requests SET state='expired',callback_code='',updated_at=$2 WHERE id=$1 AND state=$3`, d.ID, now, d.State); err != nil {
				return cliDeviceRequest{}, err
			}
		}
		return cliDeviceRequest{}, errCLIRequestGone
	}
	if d.State != "pending_identity" {
		// Already bound: only the bound session may keep using this request.
		if d.AccountID != a.ID || d.SessionID != sessionID || d.AuthVersion != a.Version {
			return cliDeviceRequest{}, errCLIApprovalStale
		}
		return d, nil
	}
	var workspace string
	err = tx.QueryRow(ctx, `SELECT apw.workspace_id FROM account_personal_workspaces apw WHERE apw.account_id=$1`, a.ID).Scan(&workspace)
	if errors.Is(err, pgx.ErrNoRows) {
		if !createPersonalWorkspace {
			return cliDeviceRequest{}, errCLIPersonalMissing
		}
		// The locked account row serializes concurrent approvals. Create a
		// dedicated personal workspace only after explicit browser consent.
		workspace, err = s.createCLIPersonalWorkspaceTx(ctx, tx, a.ID)
	}
	if err != nil {
		return cliDeviceRequest{}, err
	}
	var owner bool
	if err = tx.QueryRow(ctx, `SELECT role='owner' FROM memberships WHERE account_id=$1 AND workspace_id=$2`, a.ID, workspace).Scan(&owner); err != nil || !owner {
		if err == nil || errors.Is(err, pgx.ErrNoRows) {
			err = errCLIPersonalMissing
		}
		return cliDeviceRequest{}, err
	}
	_, err = tx.Exec(ctx, `UPDATE cli_device_requests SET state='pending_card',account_id=$2,session_id=$3,workspace_id=$4,auth_version=$5,approved_at=$6,updated_at=$6 WHERE id=$1 AND state='pending_identity'`, d.ID, a.ID, sessionID, workspace, a.Version, now)
	if err != nil {
		return cliDeviceRequest{}, err
	}
	d.State, d.AccountID, d.SessionID, d.WorkspaceID, d.AuthVersion = "pending_card", a.ID, sessionID, workspace, a.Version
	return d, nil
}

func (s *Store) createCLIPersonalWorkspaceTx(ctx context.Context, tx pgx.Tx, accountID string) (string, error) {
	var owned int
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM memberships WHERE account_id=$1 AND role='owner'`, accountID).Scan(&owned); err != nil {
		return "", err
	}
	if owned >= 10 {
		return "", fmt.Errorf("%w: creating a personal workspace requires room under the 10 owned workspace limit", ErrCapacity)
	}
	workspaceID, err := newID("wrk_")
	if err != nil {
		return "", err
	}
	if _, err = s.createWorkspaceTx(ctx, tx, workspaceID, "Personal", accountID); err != nil {
		return "", err
	}
	if _, err = tx.Exec(ctx, `INSERT INTO account_personal_workspaces(account_id,workspace_id) VALUES($1,$2)`, accountID, workspaceID); err != nil {
		return "", err
	}
	return workspaceID, nil
}

// cliDeviceForAccount reads a request bound to the given account.
func (s *Store) cliDeviceForAccount(ctx context.Context, q querier, id, account string) (cliDeviceRequest, error) {
	d, err := scanCLIDeviceRequest(q.QueryRow(ctx, `SELECT `+cliDeviceRequestColumns+` FROM cli_device_requests WHERE id=$1`, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return d, ErrNotFound
	}
	if err != nil {
		return d, err
	}
	if d.AccountID == "" || d.AccountID != account {
		return d, ErrNotFound
	}
	return d, nil
}

// markCLIDeviceReady promotes a bound request once the card requirement is
// satisfied. It only fires while the request is still waiting on the card.
// markCLIDeviceReady transitions a still-open request to ready. It can never
// resurrect an expired, denied or already redeemed row; when the conditional
// update loses a race the caller reads back the state that actually won.
func (s *Store) markCLIDeviceReady(ctx context.Context, requestID string) (string, error) {
	now := s.now()
	result, err := s.pool.Exec(ctx, `UPDATE cli_device_requests SET state='ready',updated_at=$2 WHERE id=$1 AND state='pending_card' AND expires_at>$3`, requestID, now, now)
	if err != nil {
		return "", err
	}
	if result.RowsAffected() == 1 {
		return "ready", nil
	}
	var state string
	if err = s.pool.QueryRow(ctx, `SELECT state FROM cli_device_requests WHERE id=$1`, requestID).Scan(&state); err != nil {
		return "", err
	}
	return state, nil
}

// cancelCLIDevice denies a bound non-terminal request. Redeemed requests are
// already issued credentials and can no longer be canceled through the flow.
func (s *Store) cancelCLIDevice(ctx context.Context, d cliDeviceRequest) error {
	now := s.now()
	result, err := s.pool.Exec(ctx, `UPDATE cli_device_requests SET state='denied',denied_at=$2,callback_code='',updated_at=$2 WHERE id=$1 AND state IN ('pending_card','ready')`, d.ID, now)
	if err != nil {
		return err
	}
	if result.RowsAffected() == 1 {
		return nil
	}
	// The passed row may be stale; read the state that actually won before
	// claiming anything.
	var state string
	if err := s.pool.QueryRow(ctx, `SELECT state FROM cli_device_requests WHERE id=$1`, d.ID).Scan(&state); err != nil {
		return err
	}
	switch state {
	case "redeemed":
		return fmt.Errorf("%w: this sign-in already issued a credential; revoke the device in Account security instead", ErrConflict)
	}
	// denied, expired and pending_identity are already terminal-for-cancel or
	// unchanged: the cancel is a no-op, still reported as 204 to the owner.
	return nil
}

// ListCLITokens returns the account's active CLI credentials first, then the
// most recent revoked/expired history, for the account-security device list.
func (s *Store) ListCLITokens(ctx context.Context, account string) ([]CLIToken, error) {
	rows, err := s.pool.Query(ctx, `SELECT id,label,prefix,created_at,expires_at,last_used_at,revoked_at,sandbox_grant_id IS NOT NULL FROM cli_tokens WHERE account_id=$1 ORDER BY (revoked_at IS NULL AND expires_at>$2) DESC,created_at DESC,id LIMIT $3`, account, s.now(), cliTokenListLimit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []CLIToken{}
	for rows.Next() {
		var k CLIToken
		if err = rows.Scan(&k.ID, &k.Label, &k.Prefix, &k.CreatedAt, &k.ExpiresAt, &k.LastUsedAt, &k.RevokedAt, &k.SandboxAccess); err != nil {
			return nil, err
		}
		items = append(items, k)
	}
	return items, rows.Err()
}

// RevokeCLIToken revokes one of the account's CLI credentials (browser path).
func (s *Store) RevokeCLIToken(ctx context.Context, account, id string) error {
	result, err := s.pool.Exec(ctx, `UPDATE cli_tokens SET revoked_at=$3 WHERE id=$1 AND account_id=$2 AND revoked_at IS NULL`, id, account, s.now())
	if err != nil {
		return err
	}
	if result.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

// RevokeCLISession revokes the credential identified by its own secret (the
// CLI logout path). It is idempotent: an already-revoked or unknown secret is
// a successful no-op.
func (s *Store) RevokeCLISession(ctx context.Context, token string) error {
	_, err := s.pool.Exec(ctx, `UPDATE cli_tokens SET revoked_at=$2 WHERE token_hash=$1 AND revoked_at IS NULL`, secretHash(token), s.now())
	return err
}

// resolveCLIToken authenticates a dedicated CLI credential as its owning
// account. Membership and account state are checked live on every request, so
// revocation, expiry, disablement and credential rotation apply immediately.
// The principal carries no session ID: a CLI credential must never satisfy
// session-scoped revalidation.
func (s *Store) resolveCLIToken(ctx context.Context, token string) (Principal, error) {
	if !validCLIToken(token) {
		return Principal{}, ErrUnauthorized
	}
	var p Principal
	var account Account
	var key CLIToken
	err := s.pool.QueryRow(ctx, `SELECT a.id,a.email,a.created_at,k.id,k.label,k.prefix,k.created_at,k.expires_at,k.last_used_at,k.revoked_at FROM cli_tokens k JOIN accounts a ON a.id=k.account_id WHERE k.token_hash=$1 AND k.revoked_at IS NULL AND k.expires_at>$2 AND a.disabled_at IS NULL AND a.email_verified_at IS NOT NULL AND k.auth_version=a.auth_version`, secretHash(token), s.now()).Scan(&account.ID, &account.Email, &account.CreatedAt, &key.ID, &key.Label, &key.Prefix, &key.CreatedAt, &key.ExpiresAt, &key.LastUsedAt, &key.RevokedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return Principal{}, ErrUnauthorized
	}
	if err != nil {
		return Principal{}, err
	}
	now := s.now()
	if key.LastUsedAt == nil || key.LastUsedAt.Before(now.Add(-time.Minute)) {
		_, _ = s.pool.Exec(ctx, `UPDATE cli_tokens SET last_used_at=$1 WHERE id=$2 AND (last_used_at IS NULL OR last_used_at<$3)`, now, key.ID, now.Add(-time.Minute))
	}
	p.Account = &account
	p.CLI = &key
	p.Actor = sdk.ActorRef{Kind: "human", ID: account.ID, DisplayName: account.Email}
	return p, nil
}
