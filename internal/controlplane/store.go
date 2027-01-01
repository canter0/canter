package controlplane

import (
	"context"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync/atomic"
	"time"
	"unicode"

	"github.com/canter0/canter/internal/computeclass"
	"github.com/canter0/canter/sdk"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

//go:embed migrations/*.sql
var migrationFiles embed.FS

var (
	ErrNotFound      = errors.New("not found")
	ErrUnauthorized  = errors.New("unauthorized")
	ErrForbidden     = errors.New("forbidden")
	ErrDevicePending = errors.New("device authorization pending")
	ErrDeviceDenied  = errors.New("device authorization denied")
	ErrDeviceExpired = errors.New("device authorization expired")
	ErrConflict      = errors.New("conflict")
	ErrCapacity      = errors.New("capacity unavailable")
)

type Store struct {
	initialAIAllowance     atomic.Int64
	wrensDisabled          atomic.Bool
	ciRateV2Enabled        atomic.Bool
	ciRateV3Disabled       atomic.Bool
	ciLogReaderEnabled     atomic.Bool
	ciPaidWorkspace        string
	ciPaidRolloutEnabled   bool
	sandboxTariffEnabled   atomic.Bool
	featureCanaryWorkspace string
	billing                *BillingGateway
	pool                   *pgxpool.Pool
	now                    func() time.Time
}

// SetWrensEnabled gates the standalone Wrens surface. Catalog data is
// unchanged; only availability is switched.
func (s *Store) SetWrensEnabled(enabled bool) {
	s.wrensDisabled.Store(!enabled)
}

func (s *Store) wrensAvailable() bool {
	return !s.wrensDisabled.Load()
}

func Open(ctx context.Context, databaseURL string) (*Store, error) {
	pool, err := pgxpool.New(ctx, databaseURL)
	if err != nil {
		return nil, err
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("connect control-plane postgres: %w", err)
	}
	return &Store{pool: pool, now: func() time.Time { return time.Now().UTC() }}, nil
}

func NewStore(pool *pgxpool.Pool) *Store {
	return &Store{pool: pool, now: func() time.Time { return time.Now().UTC() }}
}

func (s *Store) Close() { s.pool.Close() }

func (s *Store) Ready(ctx context.Context) error { return s.pool.Ping(ctx) }

type migrationMode uint8

const (
	reapply    migrationMode = iota // Legacy idempotent SQL runs on every startup.
	guardBody                       // Skip already-applied DDL but always attempt the version insert (015, 023).
	ifMissing                       // Check, then apply and record only when absent.
	onceStrict                      // As ifMissing, but a competing version insert must fail (088).
	claimFirst                      // Insert the version before its SQL in the same transaction.
)

type schemaMigration struct {
	version, errorPrefix string
	mode                 migrationMode
}

// Historical order, not filename order: 026 precedes 025, and both 034 and 079 have two migrations.
var migrationPlan = [...]schemaMigration{
	{"001_initial", "apply control-plane migration", reapply},
	{"002_initial_deployments", "apply initial deployments migration", reapply},
	{"003_system_m1_prefixes", "apply System m1 prefix migration", reapply},
	{"004_node_gateway", "apply node gateway migration", reapply},
	{"005_agent_credential_families", "apply agent credential families migration", reapply},
	{"006_initial_deployment_retries", "apply initial deployment retries migration", reapply},
	{"007_change_approval_capabilities", "apply Change approval capabilities migration", reapply},
	{"008_standing_policies", "apply standing policies migration", reapply},
	{"009_workspace_usage_caps", "apply workspace usage caps migration", reapply},
	{"010_initial_deployment_corrections", "apply initial deployment corrections migration", reapply},
	{"011_oauth", "apply OAuth migration", reapply},
	{"012_workspace_tasks", "apply workspace tasks migration", reapply},
	{"013_agent_pairing", "apply agent pairing migration", reapply},
	{"014_billing", "apply billing migration", reapply},
	{"015_operator_conversations", "apply operator conversations migration", guardBody}, // Do not restore the old one-active-run index after the inbox migration.
	{"016_github_connections", "apply GitHub connections migration", reapply},
	{"017_operator_attachments", "apply operator attachments migration", reapply},
	{"018_workspace_secrets", "apply workspace secrets migration", reapply},
	{"019_resource_metering", "apply resource metering", reapply},
	{"020_agent_workspace_defaults", "apply agent workspace defaults migration", reapply},
	{"021_github_app_connections", "apply GitHub App connections migration", reapply},
	{"022_conversation_titles", "apply conversation titles migration", reapply},
	{"023_operator_harness", "apply operator harness migration", guardBody}, // Do not restore the conversation-wide running index after room parallelism.
	{"024_operator_web", "apply operator web evidence migration", reapply},
	{"026_acquisition", "apply acquisition migration", reapply},
	{"025_operator_model_options", "apply operator model options migration", reapply},
	{"027_account_security", "apply account security migration", reapply},
	{"028_vps", "apply VPS migration", reapply},
	{"029_account_deletion", "apply account deletion migration", reapply},
	{"030_operator_run_lookup", "apply operator run lookup migration", reapply},
	{"031_operator_message_history", "apply operator message history migration", reapply},
	{"032_execution_claim_fencing", "apply execution claim fencing migration", reapply},
	{"033_workspace_index_paging", "apply workspace index paging migration", reapply},
	{"034_account_onboarding", "apply account onboarding migration", reapply},
	{"034_wrens", "apply Wrens migration", reapply},
	{"035_wren_roster", "apply Wren roster migration", reapply},
	{"036_wren_rooms", "apply Wren rooms migration", reapply},
	{"037_wren_jobs", "apply Wren jobs migration", reapply},
	{"038_wren_computers", "apply Wren computers migration", reapply},
	{"039_wren_artifacts", "apply Wren artifacts migration", reapply},
	{"040_wren_responsibilities", "apply Wren responsibilities migration", reapply},
	{"041_wren_memory_skills", "apply Wren memory and skills migration", reapply},
	{"042_wren_harness", "apply Wren harness migration", reapply},
	{"043_wren_multiplayer", "apply Wren multiplayer migration", reapply},
	{"044_wren_outcomes", "apply Wren outcomes migration", reapply},
	{"045_wren_artifact_library", "apply Wren artifact library migration", reapply},
	{"046_wren_lifecycle", "apply Wren lifecycle migration", reapply},
	{"047_wren_extensions", "apply Wren extensions migration", reapply},
	{"048_wren_sharing", "apply Wren sharing migration", reapply},
	{"049_wren_computer_leases", "apply Wren computer leases migration", reapply},
	{"050_wren_computer_checkpoints", "apply Wren computer checkpoints migration", reapply},
	{"051_wren_job_inputs", "apply Wren job inputs migration", reapply},
	{"052_wren_media", "apply Wren media migration", reapply},
	{"053_wren_ai_usage", "apply Wren AI usage migration", reapply},
	{"054_wren_projects", "migrate Wren projects", reapply},
	{"055_wren_messaging", "apply Wren correspondence migration", reapply},
	{"056_wren_messaging_inbound", "apply Wren messaging inbound migration", reapply},
	{"057_wren_app_accounts", "apply Wren app accounts migration", reapply},
	{"058_room_parallel_work", "apply room parallel work migration", reapply},
	{"059_wren_extension_reviews", "apply extension reviews migration", reapply},
	{"060_wren_computer_operations", "", reapply},
	{"061_wren_computer_commands", "", reapply},
	{"062_wren_room_handoffs", "", reapply},
	{"063_wren_blocked_outcomes", "", reapply},
	{"064_wren_report_policy", "", reapply},
	{"065_wren_report_outcomes", "", reapply},
	{"066_conversation_shares", "", reapply},
	{"067_workspace_memory", "", reapply},
	{"068_workspace_products", "", reapply},
	{"069_sandboxes", "", reapply},
	{"070_sandbox_activity", "", reapply},
	{"071_sandbox_workflows", "", reapply},
	{"072_sandbox_snapshots", "", reapply},
	{"073_sandbox_mutations", "", reapply},
	{"074_ci", "", ifMissing},
	{"075_ci_connect_states", "", reapply},
	{"076_ci_runner_retirement", "", ifMissing},
	{"077_ci_repository_history", "", ifMissing},
	{"078_sandbox_desktops", "", ifMissing},
	{"079_sandbox_environment", "", ifMissing},
	{"079_ci_runner_admission_registration", "", ifMissing},
	{"080_ci_admission_decisions", "", ifMissing},
	{"081_ci_runner_lifecycles", "", ifMissing},
	{"082_ci_provisioning_budget", "", ifMissing},
	{"083_ci_runner_creation_journal", "", ifMissing},
	{"084_ci_runner_bootstrap_grants", "", ifMissing},
	{"085_ci_cache", "", ifMissing},
	{"086_ci_job_log_collections", "", ifMissing},
	{"087_ci_job_evidence", "", ifMissing},
	{"088_super_sandboxes", "", onceStrict},
	{"089_ci_rate_v2", "apply 089_ci_rate_v2", claimFirst},
	{"090_sandbox_compute_tariff", "apply 090_sandbox_compute_tariff", claimFirst},
	{"091_sandbox_job_history", "apply 091_sandbox_job_history", claimFirst},
	{"092_sandbox_transfers", "apply 092_sandbox_transfers", claimFirst},
	{"093_operator_extensions", "apply 093_operator_extensions", claimFirst},
	{"094_customizations", "apply 094_customizations", claimFirst},
	{"095_agent_customizations", "apply 095_agent_customizations", claimFirst},
	{"096_super_sandbox_reliability", "apply 096_super_sandbox_reliability", claimFirst},
	{"101_personal_api_keys", "apply 101_personal_api_keys", claimFirst},
	{"102_checkout_recovery", "apply 102_checkout_recovery", claimFirst},
	{"103_acquisition_landing_paths", "apply 103_acquisition_landing_paths", claimFirst},
	{"104_cli_device_auth", "apply 104_cli_device_auth", claimFirst},
	{"105_account_profiles", "apply 105_account_profiles", claimFirst},
	{"106_sandbox_boot_retry", "apply 106_sandbox_boot_retry", claimFirst},
	{"107_sandbox_unlimited_hours", "apply 107_sandbox_unlimited_hours", claimFirst},
	{"108_sandbox_command_queue", "apply 108_sandbox_command_queue", claimFirst},
	{"109_ci_paid_consent", "apply 109_ci_paid_consent", claimFirst},
	{"110_sandbox_execution", "apply 110_sandbox_execution", claimFirst},
	{"111_sandbox_job_workflow", "apply 111_sandbox_job_workflow", claimFirst},
	{"112_ci_rate_v3", "apply 112_ci_rate_v3", claimFirst},
}

func (s *Store) Migrate(ctx context.Context) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	for _, m := range migrationPlan {
		applied := false
		switch m.mode {
		case guardBody, ifMissing, onceStrict:
			if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM schema_migrations WHERE version=$1)`, m.version).Scan(&applied); err != nil {
				return err
			}
			if applied && m.mode != guardBody {
				continue
			}
		case claimFirst:
			var inserted string
			err := tx.QueryRow(ctx, `INSERT INTO schema_migrations(version) VALUES($1) ON CONFLICT DO NOTHING RETURNING version`, m.version).Scan(&inserted)
			if errors.Is(err, pgx.ErrNoRows) {
				continue
			}
			if err != nil {
				return err
			}
		}
		if !applied {
			raw, err := migrationFiles.ReadFile("migrations/" + m.version + ".sql")
			if err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, string(raw)); err != nil {
				if m.errorPrefix != "" {
					return fmt.Errorf("%s: %w", m.errorPrefix, err)
				}
				return err
			}
		}
		if m.mode != claimFirst {
			query := `INSERT INTO schema_migrations(version) VALUES($1)`
			if m.mode != onceStrict {
				query += " ON CONFLICT DO NOTHING"
			}
			if _, err := tx.Exec(ctx, query, m.version); err != nil {
				return err
			}
		}
	}
	return tx.Commit(ctx)
}

func (s *Store) SeedInvite(ctx context.Context, key, label string) error {
	if strings.TrimSpace(key) == "" {
		return fmt.Errorf("invite key is required")
	}
	_, err := s.pool.Exec(ctx, `INSERT INTO beta_invites(key_hash,label) VALUES($1,$2) ON CONFLICT DO NOTHING`, secretHash(key), label)
	return err
}

// Signup is a trusted internal provisioning helper. Public registration uses
// signupVerifiedTx only after consuming a browser-bound email proof.
func (s *Store) Signup(ctx context.Context, email, password, invite string, requireInvite bool) (Account, Workspace, string, error) {
	email, err := normalizeEmail(email)
	if err != nil {
		return Account{}, Workspace{}, "", err
	}
	passwordHash, err := hashPassword(password)
	if err != nil {
		return Account{}, Workspace{}, "", err
	}
	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.Serializable})
	if err != nil {
		return Account{}, Workspace{}, "", err
	}
	defer tx.Rollback(ctx)
	account, workspace, token, err := s.signupVerifiedTx(ctx, tx, email, passwordHash, invite, requireInvite)
	if err != nil {
		return Account{}, Workspace{}, "", err
	}
	if err = tx.Commit(ctx); err != nil {
		return Account{}, Workspace{}, "", err
	}
	return account, workspace, token, nil
}

func (s *Store) signupVerifiedTx(ctx context.Context, tx pgx.Tx, email, passwordHash, invite string, requireInvite bool) (Account, Workspace, string, error) {
	accountID, err := newID("usr_")
	if err != nil {
		return Account{}, Workspace{}, "", err
	}
	workspaceID, err := newID("wrk_")
	if err != nil {
		return Account{}, Workspace{}, "", err
	}
	sessionID, err := newID("hss_")
	if err != nil {
		return Account{}, Workspace{}, "", err
	}
	token, err := newSecret("chs_", 32)
	if err != nil {
		return Account{}, Workspace{}, "", err
	}
	now := s.now()
	if requireInvite {
		result, err := tx.Exec(ctx, `UPDATE beta_invites SET consumed_by=$1,consumed_at=$2 WHERE key_hash=$3 AND consumed_at IS NULL`, accountID, now, secretHash(invite))
		if err != nil {
			return Account{}, Workspace{}, "", err
		}
		if result.RowsAffected() != 1 {
			return Account{}, Workspace{}, "", fmt.Errorf("%w: invalid or consumed beta invite", ErrForbidden)
		}
	}
	if _, err := tx.Exec(ctx, `INSERT INTO accounts(id,email,password_hash,created_at,email_verified_at) VALUES($1,$2,$3,$4,$4)`, accountID, email, passwordHash, now); err != nil {
		if strings.Contains(err.Error(), "accounts_email_key") {
			return Account{}, Workspace{}, "", fmt.Errorf("%w: account already exists", ErrConflict)
		}
		return Account{}, Workspace{}, "", err
	}
	workspace, err := s.createWorkspaceTx(ctx, tx, workspaceID, "default", accountID)
	if err != nil {
		return Account{}, Workspace{}, "", err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO account_personal_workspaces(account_id,workspace_id) VALUES($1,$2)`, accountID, workspaceID); err != nil {
		return Account{}, Workspace{}, "", err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO human_sessions(id,account_id,token_hash,created_at,last_seen_at,expires_at) VALUES($1,$2,$3,$4,$4,$5)`, sessionID, accountID, secretHash(token), now, now.Add(7*24*time.Hour)); err != nil {
		return Account{}, Workspace{}, "", err
	}
	return Account{ID: accountID, Email: email, CreatedAt: now}, workspace, token, nil
}

func (s *Store) Signin(ctx context.Context, email, password string) (Account, []Workspace, string, error) {
	email, err := normalizeEmail(email)
	if err != nil {
		if _, verifyErr := verifyPasswordLimited(dummyPasswordHash, password); verifyErr != nil {
			return Account{}, nil, "", verifyErr
		}
		return Account{}, nil, "", ErrUnauthorized
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return Account{}, nil, "", err
	}
	defer tx.Rollback(ctx)
	var account Account
	var passwordHash string
	var disabled *time.Time
	var version int64
	err = tx.QueryRow(ctx, `SELECT id,email,password_hash,created_at,disabled_at,auth_version FROM accounts WHERE email=$1 FOR UPDATE`, email).Scan(&account.ID, &account.Email, &passwordHash, &account.CreatedAt, &disabled, &version)
	if err != nil || !strings.HasPrefix(passwordHash, "$argon2id$") {
		if _, verifyErr := verifyPasswordLimited(dummyPasswordHash, password); verifyErr != nil {
			return Account{}, nil, "", verifyErr
		}
		return Account{}, nil, "", ErrUnauthorized
	}
	valid, verifyErr := verifyPasswordLimited(passwordHash, password)
	if verifyErr != nil {
		return Account{}, nil, "", verifyErr
	}
	if !valid || disabled != nil {
		return Account{}, nil, "", ErrUnauthorized
	}
	sessionID, err := newID("hss_")
	if err != nil {
		return Account{}, nil, "", err
	}
	token, err := newSecret("chs_", 32)
	if err != nil {
		return Account{}, nil, "", err
	}
	now := s.now()
	_, err = tx.Exec(ctx, `INSERT INTO human_sessions(id,account_id,token_hash,created_at,last_seen_at,expires_at,auth_version,authenticated_at) VALUES($1,$2,$3,$4,$4,$5,$6,$4)`, sessionID, account.ID, secretHash(token), now, now.Add(authLifetime), version)
	if err == nil {
		err = tx.Commit(ctx)
	}
	return account, nil, token, err
}

func (s *Store) ResolveHuman(ctx context.Context, token string) (Principal, error) {
	var p Principal
	var account Account
	var sessionID string
	var lastSeen time.Time
	err := s.pool.QueryRow(ctx, `SELECT a.id,a.email,a.created_at,hs.id,hs.last_seen_at FROM human_sessions hs JOIN accounts a ON a.id=hs.account_id WHERE hs.token_hash=$1 AND hs.revoked_at IS NULL AND hs.expires_at>$2 AND a.disabled_at IS NULL AND a.email_verified_at IS NOT NULL AND hs.auth_version=a.auth_version AND (hs.mfa_verified_at IS NOT NULL OR NOT EXISTS (SELECT 1 FROM account_totp t WHERE t.account_id=a.id AND t.enabled_at IS NOT NULL))`, secretHash(token), s.now()).Scan(&account.ID, &account.Email, &account.CreatedAt, &sessionID, &lastSeen)
	if err != nil {
		return p, ErrUnauthorized
	}
	now, cutoff := s.now(), s.now().Add(-time.Minute)
	if lastSeen.Before(cutoff) {
		_, _ = s.pool.Exec(ctx, `UPDATE human_sessions SET last_seen_at=$1 WHERE id=$2 AND last_seen_at<$3`, now, sessionID, cutoff)
	}
	p.Account = &account
	p.Actor = sdk.ActorRef{Kind: "human", ID: account.ID, SessionID: sessionID, DisplayName: account.Email}
	return p, nil
}

// HumanSessionActive rechecks the authority captured by a request principal.
// Long polls can outlive the request-time authentication check, so they must
// not rely on the account and session snapshot alone.
func (s *Store) HumanSessionActive(ctx context.Context, accountID, sessionID, token string) (bool, error) {
	var active bool
	err := s.pool.QueryRow(ctx, `SELECT EXISTS(
		SELECT 1 FROM human_sessions hs JOIN accounts a ON a.id=hs.account_id
		WHERE hs.id=$1 AND hs.account_id=$2 AND hs.token_hash=$3 AND hs.revoked_at IS NULL AND hs.expires_at>$4
		AND hs.auth_version=a.auth_version AND a.disabled_at IS NULL AND a.email_verified_at IS NOT NULL
		AND (hs.mfa_verified_at IS NOT NULL OR NOT EXISTS (
			SELECT 1 FROM account_totp t WHERE t.account_id=a.id AND t.enabled_at IS NOT NULL
		))
	)`, sessionID, accountID, secretHash(token), s.now()).Scan(&active)
	return active, err
}

func (s *Store) RevokeHumanSession(ctx context.Context, token string) error {
	_, err := s.pool.Exec(ctx, `UPDATE human_sessions SET revoked_at=$1 WHERE token_hash=$2`, s.now(), secretHash(token))
	return err
}

func (s *Store) WorkspacesForAccount(ctx context.Context, accountID string) ([]Workspace, error) {
	rows, err := s.pool.Query(ctx, `SELECT w.id,w.name,w.revision,m.role,w.agent_authority FROM memberships m JOIN workspaces w ON w.id=m.workspace_id WHERE m.account_id=$1 ORDER BY w.created_at`, accountID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var result []Workspace
	for rows.Next() {
		var item Workspace
		if err := rows.Scan(&item.ID, &item.Name, &item.Revision, &item.Role, &item.AgentAuthority); err != nil {
			return nil, err
		}
		result = append(result, item)
	}
	return result, rows.Err()
}

func (s *Store) Membership(ctx context.Context, accountID, workspaceID string) (string, error) {
	var role string
	if err := s.pool.QueryRow(ctx, `SELECT role FROM memberships WHERE account_id=$1 AND workspace_id=$2`, accountID, workspaceID).Scan(&role); err != nil {
		return "", ErrForbidden
	}
	return role, nil
}

type deviceRequest struct {
	ID             string
	Name           string
	Harness        string
	Authority      Authority
	WorkspaceID    *string
	AuthorizedBy   *string
	InstallationID *string
	ExpiresAt      time.Time
	AuthorizedAt   *time.Time
	ExchangedAt    *time.Time
	DeniedAt       *time.Time
}

func (s *Store) BeginDeviceAuthorization(ctx context.Context, name, harness string, authority Authority, publicURL string) (DeviceAuthorization, error) {
	name, harness = strings.TrimSpace(name), strings.TrimSpace(harness)
	if !validAgentLabel(name, 120) || !validAgentLabel(harness, 60) {
		return DeviceAuthorization{}, fmt.Errorf("agent name and harness are required")
	}
	if authority.ApplyMode == "" {
		authority.ApplyMode = "human-approval-required"
	}
	if authority.ApplyMode != "human-approval-required" {
		return DeviceAuthorization{}, fmt.Errorf("only human-approval-required apply authority is supported")
	}
	id, _ := newID("dev_")
	deviceCode, _ := newSecret("cdc_", 32)
	userCode, _ := newUserCode()
	now := s.now()
	_, err := s.pool.Exec(ctx, `INSERT INTO device_authorizations(id,device_hash,user_code,requested_name,harness,requested_inspect,requested_draft,requested_apply_mode,created_at,expires_at) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)`, id, secretHash(deviceCode), userCode, name, harness, authority.Inspect, authority.Draft, authority.ApplyMode, now, now.Add(10*time.Minute))
	if err != nil {
		return DeviceAuthorization{}, err
	}
	return DeviceAuthorization{DeviceCode: deviceCode, UserCode: userCode, VerificationURI: strings.TrimRight(publicURL, "/") + "/onboarding/authorize?code=" + userCode, ExpiresAt: now.Add(10 * time.Minute), IntervalSeconds: 2}, nil
}

func scanDevice(row pgx.Row) (deviceRequest, error) {
	var d deviceRequest
	err := row.Scan(&d.ID, &d.Name, &d.Harness, &d.Authority.Inspect, &d.Authority.Draft, &d.Authority.ApplyMode, &d.WorkspaceID, &d.AuthorizedBy, &d.InstallationID, &d.ExpiresAt, &d.AuthorizedAt, &d.ExchangedAt, &d.DeniedAt)
	return d, err
}

func (s *Store) DeviceByUserCode(ctx context.Context, code string) (deviceRequest, error) {
	d, err := scanDevice(s.pool.QueryRow(ctx, `SELECT id,requested_name,harness,requested_inspect,requested_draft,requested_apply_mode,workspace_id,authorized_by,installation_id,expires_at,authorized_at,exchanged_at,denied_at FROM device_authorizations WHERE user_code=$1`, strings.ToUpper(strings.TrimSpace(code))))
	if errors.Is(err, pgx.ErrNoRows) {
		return d, ErrNotFound
	}
	return d, err
}

func (s *Store) ApproveDevice(ctx context.Context, code, accountID, workspaceID string) (Installation, error) {
	role, err := s.Membership(ctx, accountID, workspaceID)
	if err != nil {
		return Installation{}, err
	}
	if role != "owner" {
		return Installation{}, ErrForbidden
	}
	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.Serializable})
	if err != nil {
		return Installation{}, err
	}
	defer tx.Rollback(ctx)
	d, err := scanDevice(tx.QueryRow(ctx, `SELECT id,requested_name,harness,requested_inspect,requested_draft,requested_apply_mode,workspace_id,authorized_by,installation_id,expires_at,authorized_at,exchanged_at,denied_at FROM device_authorizations WHERE user_code=$1 FOR UPDATE`, strings.ToUpper(strings.TrimSpace(code))))
	if err != nil {
		return Installation{}, ErrNotFound
	}
	var paired bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM agent_pairings WHERE device_id=$1)`, d.ID).Scan(&paired); err != nil {
		return Installation{}, err
	}
	if paired {
		return Installation{}, ErrForbidden
	}
	if s.now().After(d.ExpiresAt) {
		return Installation{}, ErrDeviceExpired
	}
	if d.DeniedAt != nil {
		return Installation{}, ErrDeviceDenied
	}
	if d.AuthorizedAt != nil {
		return Installation{}, ErrConflict
	}
	id, _ := newID("agt_")
	now := s.now()
	installation := Installation{ID: id, WorkspaceID: workspaceID, Name: d.Name, Harness: d.Harness, Authority: d.Authority, CreatedBy: accountID, CreatedAt: now}
	_, err = tx.Exec(ctx, `INSERT INTO agent_installations(id,workspace_id,name,harness,inspect_allowed,draft_allowed,apply_mode,created_by,created_at) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9)`, id, workspaceID, d.Name, d.Harness, d.Authority.Inspect, d.Authority.Draft, d.Authority.ApplyMode, accountID, now)
	if err != nil {
		return Installation{}, err
	}
	_, err = tx.Exec(ctx, `UPDATE device_authorizations SET workspace_id=$1,authorized_by=$2,installation_id=$3,authorized_at=$4 WHERE id=$5`, workspaceID, accountID, id, now, d.ID)
	if err != nil {
		return Installation{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return Installation{}, err
	}
	return installation, nil
}

func (s *Store) DenyDevice(ctx context.Context, code, accountID string) error {
	now := s.now()
	result, err := s.pool.Exec(ctx, `UPDATE device_authorizations SET denied_at=$1,authorized_by=$2 WHERE user_code=$3 AND authorized_at IS NULL AND denied_at IS NULL AND expires_at>$1 AND NOT EXISTS (SELECT 1 FROM agent_pairings p WHERE p.device_id=device_authorizations.id)`, now, accountID, strings.ToUpper(strings.TrimSpace(code)))
	if err != nil {
		return err
	}
	if result.RowsAffected() != 1 {
		return ErrConflict
	}
	return nil
}

func (s *Store) ExchangeDevice(ctx context.Context, deviceCode, clientInstance string) (TokenPair, error) {
	clientInstance, err := validatedClientInstance(clientInstance)
	if err != nil {
		return TokenPair{}, err
	}
	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.Serializable})
	if err != nil {
		return TokenPair{}, err
	}
	defer tx.Rollback(ctx)
	d, err := scanDevice(tx.QueryRow(ctx, `SELECT id,requested_name,harness,requested_inspect,requested_draft,requested_apply_mode,workspace_id,authorized_by,installation_id,expires_at,authorized_at,exchanged_at,denied_at FROM device_authorizations WHERE device_hash=$1 FOR UPDATE`, secretHash(deviceCode)))
	if err != nil {
		return TokenPair{}, ErrUnauthorized
	}
	if s.now().After(d.ExpiresAt) {
		return TokenPair{}, ErrDeviceExpired
	}
	if d.DeniedAt != nil {
		var pairingCancelled bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM agent_pairings WHERE device_id=$1 AND cancelled_at IS NOT NULL)`, d.ID).Scan(&pairingCancelled); err != nil {
			return TokenPair{}, err
		}
		if pairingCancelled {
			return TokenPair{}, ErrAgentPairingCancelled
		}
		return TokenPair{}, ErrDeviceDenied
	}
	if d.AuthorizedAt == nil || d.InstallationID == nil {
		return TokenPair{}, ErrDevicePending
	}
	if d.ExchangedAt != nil {
		return TokenPair{}, ErrConflict
	}
	installation, err := installationByID(ctx, tx, *d.InstallationID)
	if err != nil {
		return TokenPair{}, err
	}
	pair, err := s.issueAgentTokens(ctx, tx, installation, clientInstance, "", "")
	if err != nil {
		return TokenPair{}, err
	}
	if _, err := tx.Exec(ctx, `UPDATE device_authorizations SET exchanged_at=$1 WHERE id=$2`, s.now(), d.ID); err != nil {
		return TokenPair{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return TokenPair{}, err
	}
	return pair, nil
}

type querier interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}

func installationByID(ctx context.Context, q querier, id string) (Installation, error) {
	var i Installation
	err := q.QueryRow(ctx, `SELECT id,workspace_id,name,harness,inspect_allowed,draft_allowed,apply_mode,COALESCE(created_by,''),created_at,last_seen_at,revoked_at,expires_at,use_workspace_authority FROM agent_installations WHERE id=$1`, id).Scan(&i.ID, &i.WorkspaceID, &i.Name, &i.Harness, &i.Authority.Inspect, &i.Authority.Draft, &i.Authority.ApplyMode, &i.CreatedBy, &i.CreatedAt, &i.LastSeenAt, &i.RevokedAt, &i.ExpiresAt, &i.UseWorkspaceAuthority)
	if errors.Is(err, pgx.ErrNoRows) {
		return i, ErrNotFound
	}
	return i, err
}

func (s *Store) issueAgentTokens(ctx context.Context, tx pgx.Tx, installation Installation, clientInstance, familyID, parentID string) (TokenPair, error) {
	if installation.RevokedAt != nil || (installation.ExpiresAt != nil && !installation.ExpiresAt.After(s.now())) {
		return TokenPair{}, ErrUnauthorized
	}

	credentialID, _ := newID("acr_")
	if familyID == "" {
		familyID = credentialID
	}
	refresh, _ := newSecret("cr_", 32)
	sessionID, _ := newID("ass_")
	access, _ := newSecret("ca_", 32)
	now := s.now()
	refreshExpiry := now.Add(90 * 24 * time.Hour)
	sessionExpiry := now.Add(15 * time.Minute)
	if installation.ExpiresAt != nil {
		if installation.ExpiresAt.Before(refreshExpiry) {
			refreshExpiry = *installation.ExpiresAt
		}
		if installation.ExpiresAt.Before(sessionExpiry) {
			sessionExpiry = *installation.ExpiresAt
		}
	}
	if _, err := tx.Exec(ctx, `INSERT INTO agent_credentials(id,installation_id,refresh_hash,family_id,parent_id,created_at,expires_at) VALUES($1,$2,$3,$4,NULLIF($5,''),$6,$7)`, credentialID, installation.ID, secretHash(refresh), familyID, parentID, now, refreshExpiry); err != nil {
		return TokenPair{}, err
	}
	session := AgentSession{ID: sessionID, InstallationID: installation.ID, ClientInstance: clientInstance, CreatedAt: now, LastSeenAt: now, ExpiresAt: sessionExpiry}
	if _, err := tx.Exec(ctx, `INSERT INTO agent_sessions(id,installation_id,credential_id,access_hash,client_instance,created_at,last_seen_at,expires_at) VALUES($1,$2,$3,$4,$5,$6,$6,$7)`, sessionID, installation.ID, credentialID, secretHash(access), clientInstance, now, session.ExpiresAt); err != nil {
		return TokenPair{}, err
	}
	return TokenPair{AccessToken: access, TokenType: "Bearer", ExpiresIn: int(sessionExpiry.Sub(now).Seconds()), RefreshToken: refresh, Installation: installation, Session: session}, nil
}

func (s *Store) RefreshAgent(ctx context.Context, refreshToken, clientInstance string) (TokenPair, error) {
	var err error
	clientInstance, err = validatedClientInstance(clientInstance)
	if err != nil {
		return TokenPair{}, err
	}
	for attempt := 0; attempt < 4; attempt++ {
		pair, err := s.refreshAgentOnce(ctx, refreshToken, clientInstance)
		if !isSerializationFailure(err) {
			return pair, err
		}
	}
	return TokenPair{}, fmt.Errorf("refresh credential transaction remained contended")
}

func validAgentLabel(value string, maximum int) bool {
	return value != "" && len(value) <= maximum && strings.IndexFunc(value, unicode.IsControl) == -1
}

func validatedClientInstance(value string) (string, error) {
	value = strings.TrimSpace(value)
	if !validAgentLabel(value, 200) {
		return "", fmt.Errorf("clientInstance must identify this conversation or process and be at most 200 characters")
	}
	return value, nil
}

func isSerializationFailure(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "40001"
}

func (s *Store) refreshAgentOnce(ctx context.Context, refreshToken, clientInstance string) (TokenPair, error) {
	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.Serializable})
	if err != nil {
		return TokenPair{}, err
	}
	defer tx.Rollback(ctx)
	var credentialID, installationID, familyID string
	var rotatedAt, revokedAt *time.Time
	var expiresAt time.Time
	err = tx.QueryRow(ctx, `SELECT id,installation_id,family_id,rotated_at,revoked_at,expires_at FROM agent_credentials WHERE refresh_hash=$1 FOR UPDATE`, secretHash(refreshToken)).Scan(&credentialID, &installationID, &familyID, &rotatedAt, &revokedAt, &expiresAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return TokenPair{}, ErrUnauthorized
	}
	if err != nil {
		return TokenPair{}, err
	}
	now := s.now()
	if rotatedAt != nil {
		if _, err := tx.Exec(ctx, `UPDATE agent_credentials SET revoked_at=COALESCE(revoked_at,$1) WHERE family_id=$2`, now, familyID); err != nil {
			return TokenPair{}, err
		}
		if _, err := tx.Exec(ctx, `UPDATE agent_sessions SET ended_at=COALESCE(ended_at,$1) WHERE credential_id IN (SELECT id FROM agent_credentials WHERE family_id=$2)`, now, familyID); err != nil {
			return TokenPair{}, err
		}
		if err := tx.Commit(ctx); err != nil {
			return TokenPair{}, err
		}
		return TokenPair{}, ErrUnauthorized
	}
	if revokedAt != nil || !expiresAt.After(now) {
		return TokenPair{}, ErrUnauthorized
	}
	installation, err := installationByID(ctx, tx, installationID)
	if err != nil || installation.RevokedAt != nil {
		return TokenPair{}, ErrUnauthorized
	}
	if _, err := tx.Exec(ctx, `UPDATE agent_credentials SET revoked_at=$1,rotated_at=$1 WHERE id=$2`, now, credentialID); err != nil {
		return TokenPair{}, err
	}
	if _, err := tx.Exec(ctx, `UPDATE agent_sessions SET ended_at=COALESCE(ended_at,$1) WHERE credential_id=$2`, now, credentialID); err != nil {
		return TokenPair{}, err
	}
	pair, err := s.issueAgentTokens(ctx, tx, installation, clientInstance, familyID, credentialID)
	if err != nil {
		return TokenPair{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return TokenPair{}, err
	}
	return pair, nil
}

func (s *Store) ResolveAgent(ctx context.Context, accessToken string) (Principal, error) {
	var installation Installation
	var session AgentSession
	err := s.pool.QueryRow(ctx, `SELECT i.id,i.workspace_id,i.name,i.harness,i.inspect_allowed,i.draft_allowed,i.apply_mode,COALESCE(i.created_by,''),i.created_at,i.last_seen_at,i.revoked_at,i.expires_at,i.use_workspace_authority,s.id,s.client_instance,s.created_at,s.last_seen_at,s.expires_at,s.ended_at,COALESCE(s.parent_session_id,''),s.worker_name,s.worker_draft FROM agent_sessions s JOIN agent_installations i ON i.id=s.installation_id WHERE s.access_hash=$1 AND s.ended_at IS NULL AND s.expires_at>$2 AND i.revoked_at IS NULL AND (i.expires_at IS NULL OR i.expires_at>$2) AND (s.parent_session_id IS NULL OR EXISTS (SELECT 1 FROM agent_sessions parent WHERE parent.id=s.parent_session_id AND parent.ended_at IS NULL AND parent.expires_at>$2))`, secretHash(accessToken), s.now()).Scan(&installation.ID, &installation.WorkspaceID, &installation.Name, &installation.Harness, &installation.Authority.Inspect, &installation.Authority.Draft, &installation.Authority.ApplyMode, &installation.CreatedBy, &installation.CreatedAt, &installation.LastSeenAt, &installation.RevokedAt, &installation.ExpiresAt, &installation.UseWorkspaceAuthority, &session.ID, &session.ClientInstance, &session.CreatedAt, &session.LastSeenAt, &session.ExpiresAt, &session.EndedAt, &session.ParentSessionID, &session.WorkerName, &session.WorkerDraft)
	if err != nil {
		return Principal{}, ErrUnauthorized
	}
	session.InstallationID = installation.ID
	if session.ParentSessionID != "" {
		installation.Authority.Draft = installation.Authority.Draft && session.WorkerDraft
		if !installation.Authority.Draft {
			installation.Authority.ApplyMode = "never"
		} else if installation.Authority.ApplyMode == "automatic" {
			installation.Authority.ApplyMode = "human-approval-required"
		}
	}
	now := s.now()
	if installation.LastSeenAt == nil || session.LastSeenAt.Before(now.Add(-30*time.Second)) {
		_, _ = s.pool.Exec(ctx, `UPDATE agent_sessions SET last_seen_at=$1 WHERE id=$2`, now, session.ID)
		_, _ = s.pool.Exec(ctx, `UPDATE agent_installations SET last_seen_at=$1 WHERE id=$2`, now, installation.ID)
		session.LastSeenAt = now
		installation.LastSeenAt = &now
	}
	return Principal{Actor: sdk.ActorRef{Kind: "agent", ID: installation.ID, SessionID: session.ID, DisplayName: installation.Name}, Installation: &installation, Session: &session, WorkspaceID: installation.WorkspaceID}, nil
}

func (s *Store) ListInstallations(ctx context.Context, workspaceID string) ([]Installation, error) {
	rows, err := s.pool.Query(ctx, `SELECT id,workspace_id,name,harness,inspect_allowed,draft_allowed,apply_mode,COALESCE(created_by,''),created_at,last_seen_at,revoked_at,expires_at,use_workspace_authority,(SELECT count(*) FROM agent_sessions sess WHERE sess.installation_id=agent_installations.id AND sess.ended_at IS NULL AND sess.expires_at>$2 AND agent_installations.revoked_at IS NULL AND (agent_installations.expires_at IS NULL OR agent_installations.expires_at>$2) AND (sess.parent_session_id IS NULL OR EXISTS(SELECT 1 FROM agent_sessions parent WHERE parent.id=sess.parent_session_id AND parent.ended_at IS NULL AND parent.expires_at>$2))) FROM agent_installations WHERE workspace_id=$1 ORDER BY created_at`, workspaceID, s.now())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Installation{}
	for rows.Next() {
		var i Installation
		if err := rows.Scan(&i.ID, &i.WorkspaceID, &i.Name, &i.Harness, &i.Authority.Inspect, &i.Authority.Draft, &i.Authority.ApplyMode, &i.CreatedBy, &i.CreatedAt, &i.LastSeenAt, &i.RevokedAt, &i.ExpiresAt, &i.UseWorkspaceAuthority, &i.ActiveSessions); err != nil {
			return nil, err
		}
		out = append(out, i)
	}
	return out, rows.Err()
}

func (s *Store) RevokeInstallation(ctx context.Context, workspaceID, id string) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	now := s.now()
	result, err := tx.Exec(ctx, `UPDATE agent_installations SET revoked_at=$1 WHERE id=$2 AND workspace_id=$3 AND revoked_at IS NULL`, now, id, workspaceID)
	if err != nil {
		return err
	}
	if result.RowsAffected() != 1 {
		return ErrNotFound
	}
	if _, err = tx.Exec(ctx, `UPDATE change_approval_capabilities SET revoked_at=$1 WHERE requested_by_installation=$2 AND consumed_at IS NULL AND revoked_at IS NULL`, now, id); err != nil {
		return err
	}
	if _, err = tx.Exec(ctx, `UPDATE agent_credentials SET revoked_at=$1 WHERE installation_id=$2 AND revoked_at IS NULL`, now, id); err != nil {
		return err
	}
	if _, err = tx.Exec(ctx, `UPDATE agent_sessions SET ended_at=$1 WHERE installation_id=$2 AND ended_at IS NULL`, now, id); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (s *Store) PutSystem(ctx context.Context, workspaceID string, system sdk.System) (SystemRecord, error) {
	if err := validateCanonicalSystemForWorkspace(workspaceID, system); err != nil {
		return SystemRecord{}, err
	}
	raw, err := json.Marshal(system)
	if err != nil {
		return SystemRecord{}, err
	}
	now := s.now()
	var record SystemRecord
	err = s.pool.QueryRow(ctx, `INSERT INTO systems(workspace_id,name,m1_prefix,contract,created_at,updated_at) VALUES($1,$2,$3,$4,$5,$5) ON CONFLICT(workspace_id,name) DO UPDATE SET contract=EXCLUDED.contract,revision=systems.revision+1,updated_at=EXCLUDED.updated_at WHERE systems.m1_prefix=EXCLUDED.m1_prefix RETURNING revision,created_at,updated_at`, workspaceID, system.Metadata.Name, system.Spec.M1.Prefix, raw, now).Scan(&record.Revision, &record.CreatedAt, &record.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return record, fmt.Errorf("%w: existing System uses a legacy m1 prefix; migrate its stored objects explicitly before changing the contract", ErrConflict)
	}
	if isUniqueViolation(err) {
		return record, fmt.Errorf("%w: System m1 prefix is already owned by another durable System", ErrConflict)
	}
	if err != nil {
		return record, err
	}
	_, _ = s.pool.Exec(ctx, `UPDATE workspaces SET revision=revision+1 WHERE id=$1`, workspaceID)
	record.WorkspaceID = workspaceID
	record.Contract = system
	return record, nil
}

const listSystemsSQL = `SELECT revision,m1_prefix,contract,created_at,updated_at FROM systems WHERE workspace_id=$1 ORDER BY name`

func (s *Store) ListSystems(ctx context.Context, workspaceID string) ([]SystemRecord, error) {
	rows, err := s.pool.Query(ctx, listSystemsSQL, workspaceID)
	if err != nil {
		return nil, err
	}
	return scanSystems(rows, workspaceID)
}

func scanSystems(rows pgx.Rows, workspaceID string) ([]SystemRecord, error) {
	defer rows.Close()
	out := []SystemRecord{}
	for rows.Next() {
		var r SystemRecord
		var prefix string
		var raw []byte
		if err := rows.Scan(&r.Revision, &prefix, &raw, &r.CreatedAt, &r.UpdatedAt); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(raw, &r.Contract); err != nil {
			return nil, err
		}
		if err := validateStoredSystemPrefix(prefix, r.Contract); err != nil {
			return nil, err
		}
		r.WorkspaceID = workspaceID
		out = append(out, r)
	}
	return out, rows.Err()
}

func (s *Store) GetSystem(ctx context.Context, workspaceID, name string) (SystemRecord, error) {
	var r SystemRecord
	var prefix string
	var raw []byte
	err := s.pool.QueryRow(ctx, `SELECT revision,m1_prefix,contract,created_at,updated_at FROM systems WHERE workspace_id=$1 AND name=$2`, workspaceID, name).Scan(&r.Revision, &prefix, &raw, &r.CreatedAt, &r.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return r, ErrNotFound
	}
	if err != nil {
		return r, err
	}
	if err = json.Unmarshal(raw, &r.Contract); err != nil {
		return r, err
	}
	if err = validateStoredSystemPrefix(prefix, r.Contract); err != nil {
		return r, err
	}
	r.WorkspaceID = workspaceID
	return r, nil
}

func validateStoredSystemPrefix(prefix string, system sdk.System) error {
	if err := system.Validate(); err != nil {
		var unsupported *computeclass.UnsupportedClassError
		if !errors.As(err, &unsupported) {
			return fmt.Errorf("stored System contract is invalid: %w", err)
		}
		legacy := system
		legacy.Spec.Constraints.Host.Class = sdk.SupportedHostClasses()[0]
		if legacyErr := legacy.Validate(); legacyErr != nil {
			return fmt.Errorf("stored System contract is invalid: %w", err)
		}
	}
	if prefix != system.Spec.M1.Prefix {
		return fmt.Errorf("stored System m1 prefix metadata does not match its contract")
	}
	return nil
}

const workspaceSQL = `SELECT id,name,revision,agent_authority FROM workspaces WHERE id=$1`

func (s *Store) Workspace(ctx context.Context, id string) (Workspace, error) {
	return scanWorkspace(s.pool.QueryRow(ctx, workspaceSQL, id))
}

func scanWorkspace(row pgx.Row) (Workspace, error) {
	var w Workspace
	err := row.Scan(&w.ID, &w.Name, &w.Revision, &w.AgentAuthority)
	if errors.Is(err, pgx.ErrNoRows) {
		return w, ErrNotFound
	}
	return w, err
}

func (s *Store) Audit(ctx context.Context, workspaceID string, actor sdk.ActorRef, action, subject string, metadata any) error {
	return s.auditWith(ctx, s.pool, workspaceID, actor, action, subject, metadata)
}

func (s *Store) auditWith(ctx context.Context, q interface {
	Exec(context.Context, string, ...any) (pgconn.CommandTag, error)
}, workspaceID string, actor sdk.ActorRef, action, subject string, metadata any) error {
	id, _ := newID("evt_")
	raw, err := json.Marshal(metadata)
	if err != nil {
		return err
	}
	_, err = q.Exec(ctx, `INSERT INTO audit_events(id,workspace_id,actor_kind,actor_id,session_id,action,subject,metadata,occurred_at) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9)`, id, workspaceID, actor.Kind, actor.ID, actor.SessionID, action, subject, raw, s.now())
	return err
}

type workspaceBootstrap struct {
	Workspace   Workspace
	Systems     []SystemRecord
	Changes     []ChangeIndex
	Deployments []InitialDeploymentIndex
}

// Fetch the four independent lists in one round trip after the HTTP membership
// check. Share the individual endpoints' decoders, including prefix validation.
func (s *Store) workspaceBootstrap(ctx context.Context, id string) (workspaceBootstrap, error) {
	var result workspaceBootstrap
	var batch pgx.Batch
	batch.Queue(workspaceSQL, id).QueryRow(func(row pgx.Row) error {
		var err error
		result.Workspace, err = scanWorkspace(row)
		return err
	})
	batch.Queue(listSystemsSQL, id).Query(func(rows pgx.Rows) error {
		var err error
		result.Systems, err = scanSystems(rows, id)
		return err
	})
	batch.Queue(listChangesSQL, id).Query(func(rows pgx.Rows) error {
		var err error
		result.Changes, err = scanChanges(rows)
		return err
	})
	batch.Queue(listInitialDeploymentsSQL, id).Query(func(rows pgx.Rows) error {
		var err error
		result.Deployments, err = scanInitialDeployments(rows)
		return err
	})
	err := s.pool.SendBatch(ctx, &batch).Close()
	return result, err
}
