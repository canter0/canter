package controlplane

import (
	"context"
	_ "embed"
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

//go:embed migrations/001_initial.sql
var initialMigration string

//go:embed migrations/002_initial_deployments.sql
var initialDeploymentsMigration string

//go:embed migrations/003_system_m1_prefixes.sql
var systemM1PrefixesMigration string

//go:embed migrations/004_node_gateway.sql
var nodeGatewayMigration string

//go:embed migrations/005_agent_credential_families.sql
var agentCredentialFamiliesMigration string

//go:embed migrations/006_initial_deployment_retries.sql
var initialDeploymentRetriesMigration string

//go:embed migrations/007_change_approval_capabilities.sql
var changeApprovalCapabilitiesMigration string

//go:embed migrations/008_standing_policies.sql
var standingPoliciesMigration string

//go:embed migrations/009_workspace_usage_caps.sql
var workspaceUsageCapsMigration string

//go:embed migrations/010_initial_deployment_corrections.sql
var initialDeploymentCorrectionsMigration string

//go:embed migrations/011_oauth.sql
var oauthMigration string

//go:embed migrations/012_workspace_tasks.sql
var workspaceTasksMigration string

//go:embed migrations/013_agent_pairing.sql
var agentPairingMigration string

//go:embed migrations/014_billing.sql
var billingMigration string

//go:embed migrations/015_operator_conversations.sql
var operatorConversationsMigration string

//go:embed migrations/016_github_connections.sql
var githubConnectionsMigration string

//go:embed migrations/017_operator_attachments.sql
var operatorAttachmentsMigration string

//go:embed migrations/019_resource_metering.sql
var resourceMeteringMigration string

//go:embed migrations/018_workspace_secrets.sql
var workspaceSecretsMigration string

//go:embed migrations/021_github_app_connections.sql
var githubAppConnectionsMigration string

//go:embed migrations/020_agent_workspace_defaults.sql
var agentWorkspaceDefaultsMigration string

//go:embed migrations/022_conversation_titles.sql
var conversationTitlesMigration string

//go:embed migrations/023_operator_harness.sql
var operatorHarnessMigration string

//go:embed migrations/024_operator_web.sql
var operatorWebMigration string

//go:embed migrations/026_acquisition.sql
var acquisitionMigration string

//go:embed migrations/025_operator_model_options.sql
var operatorModelOptionsMigration string

//go:embed migrations/027_account_security.sql
var accountSecurityMigration string

//go:embed migrations/028_vps.sql
var vpsMigration string

//go:embed migrations/029_account_deletion.sql
var accountDeletionMigration string

//go:embed migrations/030_operator_run_lookup.sql
var operatorRunLookupMigration string

//go:embed migrations/031_operator_message_history.sql
var operatorMessageHistoryMigration string

//go:embed migrations/032_execution_claim_fencing.sql
var executionClaimFencingMigration string

//go:embed migrations/033_workspace_index_paging.sql
var workspaceIndexPagingMigration string

//go:embed migrations/034_account_onboarding.sql
var accountOnboardingMigration string

//go:embed migrations/034_wrens.sql
var wrensMigration string

//go:embed migrations/035_wren_roster.sql
var wrenRosterMigration string

//go:embed migrations/036_wren_rooms.sql
var wrenRoomsMigration string

//go:embed migrations/037_wren_jobs.sql
var wrenJobsMigration string

//go:embed migrations/038_wren_computers.sql
var wrenComputersMigration string

//go:embed migrations/039_wren_artifacts.sql
var wrenArtifactsMigration string

//go:embed migrations/040_wren_responsibilities.sql
var wrenResponsibilitiesMigration string

//go:embed migrations/041_wren_memory_skills.sql
var wrenMemorySkillsMigration string

//go:embed migrations/042_wren_harness.sql
var wrenHarnessMigration string

//go:embed migrations/043_wren_multiplayer.sql
var wrenMultiplayerMigration string

//go:embed migrations/044_wren_outcomes.sql
var wrenOutcomesMigration string

//go:embed migrations/045_wren_artifact_library.sql
var wrenArtifactLibraryMigration string

//go:embed migrations/046_wren_lifecycle.sql
var wrenLifecycleMigration string

//go:embed migrations/047_wren_extensions.sql
var wrenExtensionsMigration string

//go:embed migrations/050_wren_computer_checkpoints.sql
var wrenComputerCheckpointsMigration string

//go:embed migrations/051_wren_job_inputs.sql
var wrenJobInputsMigration string

//go:embed migrations/052_wren_media.sql
var wrenMediaMigration string

//go:embed migrations/053_wren_ai_usage.sql
var wrenAIUsageMigration string

//go:embed migrations/054_wren_projects.sql
var wrenProjectsMigration string

//go:embed migrations/055_wren_messaging.sql
var wrenMessagingMigration string

//go:embed migrations/057_wren_app_accounts.sql
var wrenAppAccountsMigration string

//go:embed migrations/058_room_parallel_work.sql
var roomParallelWorkMigration string

//go:embed migrations/059_wren_extension_reviews.sql
var wrenExtensionReviewsMigration string

//go:embed migrations/061_wren_computer_commands.sql
var wrenComputerCommandsMigration string

//go:embed migrations/065_wren_report_outcomes.sql
var wrenReportOutcomesMigration string

//go:embed migrations/064_wren_report_policy.sql
var wrenReportPolicyMigration string

//go:embed migrations/063_wren_blocked_outcomes.sql
var wrenBlockedOutcomesMigration string

//go:embed migrations/062_wren_room_handoffs.sql
var wrenRoomHandoffsMigration string

//go:embed migrations/060_wren_computer_operations.sql
var wrenComputerOperationsMigration string

//go:embed migrations/056_wren_messaging_inbound.sql
var wrenMessagingInboundMigration string

//go:embed migrations/049_wren_computer_leases.sql
var wrenComputerLeasesMigration string

//go:embed migrations/048_wren_sharing.sql
var wrenSharingMigration string

//go:embed migrations/066_conversation_shares.sql
var conversationSharesMigration string

//go:embed migrations/067_workspace_memory.sql
var workspaceMemoryMigration string

//go:embed migrations/068_workspace_products.sql
var workspaceProductsMigration string

//go:embed migrations/069_sandboxes.sql
var sandboxesMigration string

//go:embed migrations/070_sandbox_activity.sql
var sandboxActivityMigration string

//go:embed migrations/071_sandbox_workflows.sql
var sandboxWorkflowsMigration string

//go:embed migrations/072_sandbox_snapshots.sql
var sandboxSnapshotsMigration string

//go:embed migrations/073_sandbox_mutations.sql
var sandboxMutationsMigration string

//go:embed migrations/074_ci.sql
var ciMigration string

//go:embed migrations/075_ci_connect_states.sql
var ciConnectStatesMigration string

//go:embed migrations/076_ci_runner_retirement.sql
var ciRunnerRetirementMigration string

//go:embed migrations/077_ci_repository_history.sql
var ciRepositoryHistoryMigration string

//go:embed migrations/078_sandbox_desktops.sql
var sandboxDesktopMigration string

//go:embed migrations/079_sandbox_environment.sql
var sandboxEnvironmentMigration string

//go:embed migrations/089_ci_rate_v2.sql
var ciRateV2Migration string

//go:embed migrations/092_sandbox_transfers.sql
var sandboxTransfersMigration string

//go:embed migrations/093_operator_extensions.sql
var operatorExtensionsMigration string

//go:embed migrations/094_customizations.sql
var customizationsMigration string

//go:embed migrations/095_agent_customizations.sql
var agentCustomizationsMigration string

//go:embed migrations/096_super_sandbox_reliability.sql
var superSandboxReliabilityMigration string

//go:embed migrations/101_personal_api_keys.sql
var personalAPIKeysMigration string

//go:embed migrations/102_checkout_recovery.sql
var checkoutRecoveryMigration string

//go:embed migrations/103_standby_agents.sql
var standbyAgentsMigration string

//go:embed migrations/091_sandbox_job_history.sql
var sandboxJobHistoryMigration string

//go:embed migrations/090_sandbox_compute_tariff.sql
var sandboxComputeTariffMigration string

//go:embed migrations/088_super_sandboxes.sql
var superSandboxesMigration string

//go:embed migrations/079_ci_runner_admission_registration.sql
var ciRunnerAdmissionRegistrationMigration string

//go:embed migrations/080_ci_admission_decisions.sql
var ciAdmissionDecisionsMigration string

//go:embed migrations/081_ci_runner_lifecycles.sql
var ciRunnerLifecyclesMigration string

//go:embed migrations/082_ci_provisioning_budget.sql
var ciProvisioningBudgetMigration string

//go:embed migrations/083_ci_runner_creation_journal.sql
var ciRunnerCreationJournalMigration string

//go:embed migrations/084_ci_runner_bootstrap_grants.sql
var ciRunnerBootstrapGrantsMigration string

//go:embed migrations/085_ci_cache.sql
var ciCacheMigration string

//go:embed migrations/086_ci_job_log_collections.sql
var ciJobLogCollectionsMigration string

//go:embed migrations/087_ci_job_evidence.sql
var ciJobEvidenceMigration string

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
	ciLogReaderEnabled     atomic.Bool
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

func (s *Store) Migrate(ctx context.Context) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, initialMigration); err != nil {
		return fmt.Errorf("apply control-plane migration: %w", err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO schema_migrations(version) VALUES ('001_initial') ON CONFLICT DO NOTHING`); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, initialDeploymentsMigration); err != nil {
		return fmt.Errorf("apply initial deployments migration: %w", err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO schema_migrations(version) VALUES ('002_initial_deployments') ON CONFLICT DO NOTHING`); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, systemM1PrefixesMigration); err != nil {
		return fmt.Errorf("apply System m1 prefix migration: %w", err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO schema_migrations(version) VALUES ('003_system_m1_prefixes') ON CONFLICT DO NOTHING`); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, nodeGatewayMigration); err != nil {
		return fmt.Errorf("apply node gateway migration: %w", err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO schema_migrations(version) VALUES ('004_node_gateway') ON CONFLICT DO NOTHING`); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, agentCredentialFamiliesMigration); err != nil {
		return fmt.Errorf("apply agent credential families migration: %w", err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO schema_migrations(version) VALUES ('005_agent_credential_families') ON CONFLICT DO NOTHING`); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, initialDeploymentRetriesMigration); err != nil {
		return fmt.Errorf("apply initial deployment retries migration: %w", err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO schema_migrations(version) VALUES ('006_initial_deployment_retries') ON CONFLICT DO NOTHING`); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, changeApprovalCapabilitiesMigration); err != nil {
		return fmt.Errorf("apply Change approval capabilities migration: %w", err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO schema_migrations(version) VALUES ('007_change_approval_capabilities') ON CONFLICT DO NOTHING`); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, standingPoliciesMigration); err != nil {
		return fmt.Errorf("apply standing policies migration: %w", err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO schema_migrations(version) VALUES ('008_standing_policies') ON CONFLICT DO NOTHING`); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, workspaceUsageCapsMigration); err != nil {
		return fmt.Errorf("apply workspace usage caps migration: %w", err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO schema_migrations(version) VALUES ('009_workspace_usage_caps') ON CONFLICT DO NOTHING`); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, initialDeploymentCorrectionsMigration); err != nil {
		return fmt.Errorf("apply initial deployment corrections migration: %w", err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO schema_migrations(version) VALUES ('010_initial_deployment_corrections') ON CONFLICT DO NOTHING`); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, oauthMigration); err != nil {
		return fmt.Errorf("apply OAuth migration: %w", err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO schema_migrations(version) VALUES ('011_oauth') ON CONFLICT DO NOTHING`); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, workspaceTasksMigration); err != nil {
		return fmt.Errorf("apply workspace tasks migration: %w", err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO schema_migrations(version) VALUES ('012_workspace_tasks') ON CONFLICT DO NOTHING`); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, agentPairingMigration); err != nil {
		return fmt.Errorf("apply agent pairing migration: %w", err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO schema_migrations(version) VALUES ('013_agent_pairing') ON CONFLICT DO NOTHING`); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, billingMigration); err != nil {
		return fmt.Errorf("apply billing migration: %w", err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO schema_migrations(version) VALUES ('014_billing') ON CONFLICT DO NOTHING`); err != nil {
		return err
	}
	var conversationsApplied bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM schema_migrations WHERE version='015_operator_conversations')`).Scan(&conversationsApplied); err != nil {
		return err
	}
	// Do not recreate the old one-active-run index after the inbox migration.
	if !conversationsApplied {
		if _, err := tx.Exec(ctx, operatorConversationsMigration); err != nil {
			return fmt.Errorf("apply operator conversations migration: %w", err)
		}
	}
	if _, err := tx.Exec(ctx, `INSERT INTO schema_migrations(version) VALUES ('015_operator_conversations') ON CONFLICT DO NOTHING`); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, githubConnectionsMigration); err != nil {
		return fmt.Errorf("apply GitHub connections migration: %w", err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO schema_migrations(version) VALUES ('016_github_connections') ON CONFLICT DO NOTHING`); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, operatorAttachmentsMigration); err != nil {
		return fmt.Errorf("apply operator attachments migration: %w", err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO schema_migrations(version) VALUES ('017_operator_attachments') ON CONFLICT DO NOTHING`); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, workspaceSecretsMigration); err != nil {
		return fmt.Errorf("apply workspace secrets migration: %w", err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO schema_migrations(version) VALUES ('018_workspace_secrets') ON CONFLICT DO NOTHING`); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, resourceMeteringMigration); err != nil {
		return fmt.Errorf("apply resource metering: %w", err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO schema_migrations(version) VALUES ('019_resource_metering') ON CONFLICT DO NOTHING`); err != nil {
		return err
	}

	if _, err := tx.Exec(ctx, agentWorkspaceDefaultsMigration); err != nil {
		return fmt.Errorf("apply agent workspace defaults migration: %w", err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO schema_migrations(version) VALUES ('020_agent_workspace_defaults') ON CONFLICT DO NOTHING`); err != nil {
		return err
	}

	if _, err := tx.Exec(ctx, githubAppConnectionsMigration); err != nil {
		return fmt.Errorf("apply GitHub App connections migration: %w", err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO schema_migrations(version) VALUES ('021_github_app_connections') ON CONFLICT DO NOTHING`); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, conversationTitlesMigration); err != nil {
		return fmt.Errorf("apply conversation titles migration: %w", err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO schema_migrations(version) VALUES ('022_conversation_titles') ON CONFLICT DO NOTHING`); err != nil {
		return err
	}
	var harnessApplied bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM schema_migrations WHERE version='023_operator_harness')`).Scan(&harnessApplied); err != nil {
		return err
	}
	// Do not recreate the conversation-wide running index after room parallelism.
	if !harnessApplied {
		if _, err := tx.Exec(ctx, operatorHarnessMigration); err != nil {
			return fmt.Errorf("apply operator harness migration: %w", err)
		}
	}
	if _, err := tx.Exec(ctx, `INSERT INTO schema_migrations(version) VALUES ('023_operator_harness') ON CONFLICT DO NOTHING`); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, operatorWebMigration); err != nil {
		return fmt.Errorf("apply operator web evidence migration: %w", err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO schema_migrations(version) VALUES ('024_operator_web') ON CONFLICT DO NOTHING`); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, acquisitionMigration); err != nil {
		return fmt.Errorf("apply acquisition migration: %w", err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO schema_migrations(version) VALUES ('026_acquisition') ON CONFLICT DO NOTHING`); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, operatorModelOptionsMigration); err != nil {
		return fmt.Errorf("apply operator model options migration: %w", err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO schema_migrations(version) VALUES ('025_operator_model_options') ON CONFLICT DO NOTHING`); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, accountSecurityMigration); err != nil {
		return fmt.Errorf("apply account security migration: %w", err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO schema_migrations(version) VALUES ('027_account_security') ON CONFLICT DO NOTHING`); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, vpsMigration); err != nil {
		return fmt.Errorf("apply VPS migration: %w", err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO schema_migrations(version) VALUES ('028_vps') ON CONFLICT DO NOTHING`); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, accountDeletionMigration); err != nil {
		return fmt.Errorf("apply account deletion migration: %w", err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO schema_migrations(version) VALUES ('029_account_deletion') ON CONFLICT DO NOTHING`); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, operatorRunLookupMigration); err != nil {
		return fmt.Errorf("apply operator run lookup migration: %w", err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO schema_migrations(version) VALUES ('030_operator_run_lookup') ON CONFLICT DO NOTHING`); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, operatorMessageHistoryMigration); err != nil {
		return fmt.Errorf("apply operator message history migration: %w", err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO schema_migrations(version) VALUES ('031_operator_message_history') ON CONFLICT DO NOTHING`); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, executionClaimFencingMigration); err != nil {
		return fmt.Errorf("apply execution claim fencing migration: %w", err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO schema_migrations(version) VALUES ('032_execution_claim_fencing') ON CONFLICT DO NOTHING`); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, workspaceIndexPagingMigration); err != nil {
		return fmt.Errorf("apply workspace index paging migration: %w", err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO schema_migrations(version) VALUES ('033_workspace_index_paging') ON CONFLICT DO NOTHING`); err != nil {
		return err
	}

	if _, err := tx.Exec(ctx, accountOnboardingMigration); err != nil {
		return fmt.Errorf("apply account onboarding migration: %w", err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO schema_migrations(version) VALUES ('034_account_onboarding') ON CONFLICT DO NOTHING`); err != nil {
		return err
	}

	if _, err := tx.Exec(ctx, wrensMigration); err != nil {
		return fmt.Errorf("apply Wrens migration: %w", err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO schema_migrations(version) VALUES ('034_wrens') ON CONFLICT DO NOTHING`); err != nil {
		return err
	}

	if _, err := tx.Exec(ctx, wrenRosterMigration); err != nil {
		return fmt.Errorf("apply Wren roster migration: %w", err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO schema_migrations(version) VALUES ('035_wren_roster') ON CONFLICT DO NOTHING`); err != nil {
		return err
	}

	if _, err := tx.Exec(ctx, wrenRoomsMigration); err != nil {
		return fmt.Errorf("apply Wren rooms migration: %w", err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO schema_migrations(version) VALUES ('036_wren_rooms') ON CONFLICT DO NOTHING`); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, wrenJobsMigration); err != nil {
		return fmt.Errorf("apply Wren jobs migration: %w", err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO schema_migrations(version) VALUES ('037_wren_jobs') ON CONFLICT DO NOTHING`); err != nil {
		return err
	}

	if _, err := tx.Exec(ctx, wrenComputersMigration); err != nil {
		return fmt.Errorf("apply Wren computers migration: %w", err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO schema_migrations(version) VALUES ('038_wren_computers') ON CONFLICT DO NOTHING`); err != nil {
		return err
	}

	if _, err := tx.Exec(ctx, wrenArtifactsMigration); err != nil {
		return fmt.Errorf("apply Wren artifacts migration: %w", err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO schema_migrations(version) VALUES ('039_wren_artifacts') ON CONFLICT DO NOTHING`); err != nil {
		return err
	}

	if _, err := tx.Exec(ctx, wrenResponsibilitiesMigration); err != nil {
		return fmt.Errorf("apply Wren responsibilities migration: %w", err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO schema_migrations(version) VALUES ('040_wren_responsibilities') ON CONFLICT DO NOTHING`); err != nil {
		return err
	}

	if _, err := tx.Exec(ctx, wrenMemorySkillsMigration); err != nil {
		return fmt.Errorf("apply Wren memory and skills migration: %w", err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO schema_migrations(version) VALUES ('041_wren_memory_skills') ON CONFLICT DO NOTHING`); err != nil {
		return err
	}

	if _, err := tx.Exec(ctx, wrenHarnessMigration); err != nil {
		return fmt.Errorf("apply Wren harness migration: %w", err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO schema_migrations(version) VALUES ('042_wren_harness') ON CONFLICT DO NOTHING`); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, wrenMultiplayerMigration); err != nil {
		return fmt.Errorf("apply Wren multiplayer migration: %w", err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO schema_migrations(version) VALUES ('043_wren_multiplayer') ON CONFLICT DO NOTHING`); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, wrenOutcomesMigration); err != nil {
		return fmt.Errorf("apply Wren outcomes migration: %w", err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO schema_migrations(version) VALUES ('044_wren_outcomes') ON CONFLICT DO NOTHING`); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, wrenArtifactLibraryMigration); err != nil {
		return fmt.Errorf("apply Wren artifact library migration: %w", err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO schema_migrations(version) VALUES ('045_wren_artifact_library') ON CONFLICT DO NOTHING`); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, wrenLifecycleMigration); err != nil {
		return fmt.Errorf("apply Wren lifecycle migration: %w", err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO schema_migrations(version) VALUES ('046_wren_lifecycle') ON CONFLICT DO NOTHING`); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, wrenExtensionsMigration); err != nil {
		return fmt.Errorf("apply Wren extensions migration: %w", err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO schema_migrations(version) VALUES ('047_wren_extensions') ON CONFLICT DO NOTHING`); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, wrenSharingMigration); err != nil {
		return fmt.Errorf("apply Wren sharing migration: %w", err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO schema_migrations(version) VALUES ('048_wren_sharing') ON CONFLICT DO NOTHING`); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, wrenComputerLeasesMigration); err != nil {
		return fmt.Errorf("apply Wren computer leases migration: %w", err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO schema_migrations(version) VALUES ('049_wren_computer_leases') ON CONFLICT DO NOTHING`); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, wrenComputerCheckpointsMigration); err != nil {
		return fmt.Errorf("apply Wren computer checkpoints migration: %w", err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO schema_migrations(version) VALUES ('050_wren_computer_checkpoints') ON CONFLICT DO NOTHING`); err != nil {
		return err
	}

	if _, err := tx.Exec(ctx, wrenJobInputsMigration); err != nil {
		return fmt.Errorf("apply Wren job inputs migration: %w", err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO schema_migrations(version) VALUES ('051_wren_job_inputs') ON CONFLICT DO NOTHING`); err != nil {
		return err
	}

	if _, err := tx.Exec(ctx, wrenMediaMigration); err != nil {
		return fmt.Errorf("apply Wren media migration: %w", err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO schema_migrations(version) VALUES ('052_wren_media') ON CONFLICT DO NOTHING`); err != nil {
		return err
	}

	if _, err := tx.Exec(ctx, wrenAIUsageMigration); err != nil {
		return fmt.Errorf("apply Wren AI usage migration: %w", err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO schema_migrations(version) VALUES ('053_wren_ai_usage') ON CONFLICT DO NOTHING`); err != nil {
		return err
	}

	if _, err := tx.Exec(ctx, wrenProjectsMigration); err != nil {
		return fmt.Errorf("migrate Wren projects: %w", err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO schema_migrations(version)VALUES('054_wren_projects')ON CONFLICT DO NOTHING`); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, wrenMessagingMigration); err != nil {
		return fmt.Errorf("apply Wren correspondence migration: %w", err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO schema_migrations(version) VALUES ('055_wren_messaging') ON CONFLICT DO NOTHING`); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, wrenMessagingInboundMigration); err != nil {
		return fmt.Errorf("apply Wren messaging inbound migration: %w", err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO schema_migrations(version) VALUES ('056_wren_messaging_inbound') ON CONFLICT DO NOTHING`); err != nil {
		return err
	}

	if _, err := tx.Exec(ctx, wrenAppAccountsMigration); err != nil {
		return fmt.Errorf("apply Wren app accounts migration: %w", err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO schema_migrations(version) VALUES ('057_wren_app_accounts') ON CONFLICT DO NOTHING`); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, roomParallelWorkMigration); err != nil {
		return fmt.Errorf("apply room parallel work migration: %w", err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO schema_migrations(version) VALUES ('058_room_parallel_work') ON CONFLICT DO NOTHING`); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, wrenExtensionReviewsMigration); err != nil {
		return fmt.Errorf("apply extension reviews migration: %w", err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO schema_migrations(version) VALUES ('059_wren_extension_reviews') ON CONFLICT DO NOTHING`); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, wrenComputerOperationsMigration); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO schema_migrations(version) VALUES ('060_wren_computer_operations') ON CONFLICT DO NOTHING`); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, wrenComputerCommandsMigration); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO schema_migrations(version) VALUES ('061_wren_computer_commands') ON CONFLICT DO NOTHING`); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, wrenRoomHandoffsMigration); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO schema_migrations(version) VALUES ('062_wren_room_handoffs') ON CONFLICT DO NOTHING`); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, wrenBlockedOutcomesMigration); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO schema_migrations(version) VALUES ('063_wren_blocked_outcomes') ON CONFLICT DO NOTHING`); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, wrenReportPolicyMigration); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO schema_migrations(version) VALUES ('064_wren_report_policy') ON CONFLICT DO NOTHING`); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, wrenReportOutcomesMigration); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO schema_migrations(version) VALUES ('065_wren_report_outcomes') ON CONFLICT DO NOTHING`); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, conversationSharesMigration); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO schema_migrations(version) VALUES ('066_conversation_shares') ON CONFLICT DO NOTHING`); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, workspaceMemoryMigration); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO schema_migrations(version) VALUES ('067_workspace_memory') ON CONFLICT DO NOTHING`); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, workspaceProductsMigration); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO schema_migrations(version) VALUES ('068_workspace_products') ON CONFLICT DO NOTHING`); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, sandboxesMigration); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO schema_migrations(version) VALUES ('069_sandboxes') ON CONFLICT DO NOTHING`); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, sandboxActivityMigration); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO schema_migrations(version) VALUES ('070_sandbox_activity') ON CONFLICT DO NOTHING`); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, sandboxWorkflowsMigration); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO schema_migrations(version) VALUES ('071_sandbox_workflows') ON CONFLICT DO NOTHING`); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, sandboxSnapshotsMigration); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO schema_migrations(version) VALUES ('072_sandbox_snapshots') ON CONFLICT DO NOTHING`); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, sandboxMutationsMigration); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO schema_migrations(version) VALUES ('073_sandbox_mutations') ON CONFLICT DO NOTHING`); err != nil {
		return err
	}
	var ciApplied bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM schema_migrations WHERE version='074_ci')`).Scan(&ciApplied); err != nil {
		return err
	}
	if !ciApplied {
		if _, err := tx.Exec(ctx, ciMigration); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO schema_migrations(version) VALUES ('074_ci') ON CONFLICT DO NOTHING`); err != nil {
			return err
		}
	}
	if _, err := tx.Exec(ctx, ciConnectStatesMigration); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO schema_migrations(version) VALUES ('075_ci_connect_states') ON CONFLICT DO NOTHING`); err != nil {
		return err
	}
	var ciRetirementApplied bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM schema_migrations WHERE version='076_ci_runner_retirement')`).Scan(&ciRetirementApplied); err != nil {
		return err
	}
	if !ciRetirementApplied {
		if _, err := tx.Exec(ctx, ciRunnerRetirementMigration); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO schema_migrations(version) VALUES ('076_ci_runner_retirement') ON CONFLICT DO NOTHING`); err != nil {
			return err
		}
	}
	var ciRepoHistoryApplied bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM schema_migrations WHERE version='077_ci_repository_history')`).Scan(&ciRepoHistoryApplied); err != nil {
		return err
	}
	if !ciRepoHistoryApplied {
		if _, err := tx.Exec(ctx, ciRepositoryHistoryMigration); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO schema_migrations(version) VALUES ('077_ci_repository_history') ON CONFLICT DO NOTHING`); err != nil {
			return err
		}
	}
	var desktopApplied bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM schema_migrations WHERE version='078_sandbox_desktops')`).Scan(&desktopApplied); err != nil {
		return err
	}
	if !desktopApplied {
		if _, err := tx.Exec(ctx, sandboxDesktopMigration); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO schema_migrations(version) VALUES ('078_sandbox_desktops') ON CONFLICT DO NOTHING`); err != nil {
			return err
		}
	}
	var environmentApplied bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM schema_migrations WHERE version='079_sandbox_environment')`).Scan(&environmentApplied); err != nil {
		return err
	}
	if !environmentApplied {
		if _, err := tx.Exec(ctx, sandboxEnvironmentMigration); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO schema_migrations(version) VALUES ('079_sandbox_environment') ON CONFLICT DO NOTHING`); err != nil {
			return err
		}
	}
	var admissionRegistrationApplied bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM schema_migrations WHERE version='079_ci_runner_admission_registration')`).Scan(&admissionRegistrationApplied); err != nil {
		return err
	}
	if !admissionRegistrationApplied {
		if _, err := tx.Exec(ctx, ciRunnerAdmissionRegistrationMigration); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO schema_migrations(version) VALUES ('079_ci_runner_admission_registration') ON CONFLICT DO NOTHING`); err != nil {
			return err
		}
	}
	var admissionDecisionsApplied bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM schema_migrations WHERE version='080_ci_admission_decisions')`).Scan(&admissionDecisionsApplied); err != nil {
		return err
	}
	if !admissionDecisionsApplied {
		if _, err := tx.Exec(ctx, ciAdmissionDecisionsMigration); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO schema_migrations(version) VALUES ('080_ci_admission_decisions') ON CONFLICT DO NOTHING`); err != nil {
			return err
		}
	}
	var runnerLifecyclesApplied bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM schema_migrations WHERE version='081_ci_runner_lifecycles')`).Scan(&runnerLifecyclesApplied); err != nil {
		return err
	}
	if !runnerLifecyclesApplied {
		if _, err := tx.Exec(ctx, ciRunnerLifecyclesMigration); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO schema_migrations(version) VALUES ('081_ci_runner_lifecycles') ON CONFLICT DO NOTHING`); err != nil {
			return err
		}
	}
	var provisioningBudgetApplied bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM schema_migrations WHERE version='082_ci_provisioning_budget')`).Scan(&provisioningBudgetApplied); err != nil {
		return err
	}
	if !provisioningBudgetApplied {
		if _, err := tx.Exec(ctx, ciProvisioningBudgetMigration); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO schema_migrations(version) VALUES ('082_ci_provisioning_budget') ON CONFLICT DO NOTHING`); err != nil {
			return err
		}
	}
	var creationJournalApplied bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM schema_migrations WHERE version='083_ci_runner_creation_journal')`).Scan(&creationJournalApplied); err != nil {
		return err
	}
	if !creationJournalApplied {
		if _, err := tx.Exec(ctx, ciRunnerCreationJournalMigration); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO schema_migrations(version) VALUES ('083_ci_runner_creation_journal') ON CONFLICT DO NOTHING`); err != nil {
			return err
		}
	}
	var bootstrapGrantsApplied bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM schema_migrations WHERE version='084_ci_runner_bootstrap_grants')`).Scan(&bootstrapGrantsApplied); err != nil {
		return err
	}
	if !bootstrapGrantsApplied {
		if _, err := tx.Exec(ctx, ciRunnerBootstrapGrantsMigration); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO schema_migrations(version) VALUES ('084_ci_runner_bootstrap_grants') ON CONFLICT DO NOTHING`); err != nil {
			return err
		}
	}
	var ciCacheApplied bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM schema_migrations WHERE version='085_ci_cache')`).Scan(&ciCacheApplied); err != nil {
		return err
	}
	if !ciCacheApplied {
		if _, err := tx.Exec(ctx, ciCacheMigration); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO schema_migrations(version) VALUES ('085_ci_cache') ON CONFLICT DO NOTHING`); err != nil {
			return err
		}
	}
	var ciJobLogCollectionsApplied bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM schema_migrations WHERE version='086_ci_job_log_collections')`).Scan(&ciJobLogCollectionsApplied); err != nil {
		return err
	}
	if !ciJobLogCollectionsApplied {
		if _, err := tx.Exec(ctx, ciJobLogCollectionsMigration); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO schema_migrations(version) VALUES ('086_ci_job_log_collections') ON CONFLICT DO NOTHING`); err != nil {
			return err
		}
	}
	var ciJobEvidenceApplied bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM schema_migrations WHERE version='087_ci_job_evidence')`).Scan(&ciJobEvidenceApplied); err != nil {
		return err
	}
	if !ciJobEvidenceApplied {
		if _, err := tx.Exec(ctx, ciJobEvidenceMigration); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO schema_migrations(version) VALUES ('087_ci_job_evidence') ON CONFLICT DO NOTHING`); err != nil {
			return err
		}
	}
	var superSandboxesApplied bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM schema_migrations WHERE version='088_super_sandboxes')`).Scan(&superSandboxesApplied); err != nil {
		return err
	}
	if !superSandboxesApplied {
		if _, err := tx.Exec(ctx, superSandboxesMigration); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO schema_migrations(version) VALUES ('088_super_sandboxes')`); err != nil {
			return err
		}
	}
	for _, migration := range []struct{ version, sql string }{
		{"089_ci_rate_v2", ciRateV2Migration},
		{"090_sandbox_compute_tariff", sandboxComputeTariffMigration},
		{"091_sandbox_job_history", sandboxJobHistoryMigration},
		{"092_sandbox_transfers", sandboxTransfersMigration},
		{"093_operator_extensions", operatorExtensionsMigration},
		{"094_customizations", customizationsMigration},
		{"095_agent_customizations", agentCustomizationsMigration},
		{"096_super_sandbox_reliability", superSandboxReliabilityMigration},
		{"101_personal_api_keys", personalAPIKeysMigration},
		{"102_checkout_recovery", checkoutRecoveryMigration},
		{"103_standby_agents", standbyAgentsMigration},
	} {
		var inserted string
		err := tx.QueryRow(ctx, `INSERT INTO schema_migrations(version) VALUES($1) ON CONFLICT DO NOTHING RETURNING version`, migration.version).Scan(&inserted)
		if errors.Is(err, pgx.ErrNoRows) {
			continue
		}
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, migration.sql); err != nil {
			return fmt.Errorf("apply %s: %w", migration.version, err)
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
	err := s.pool.QueryRow(ctx, `SELECT a.id,a.email,a.created_at,hs.id FROM human_sessions hs JOIN accounts a ON a.id=hs.account_id WHERE hs.token_hash=$1 AND hs.revoked_at IS NULL AND hs.expires_at>$2 AND a.disabled_at IS NULL AND a.email_verified_at IS NOT NULL AND hs.auth_version=a.auth_version AND (hs.mfa_verified_at IS NOT NULL OR NOT EXISTS (SELECT 1 FROM account_totp t WHERE t.account_id=a.id AND t.enabled_at IS NOT NULL))`, secretHash(token), s.now()).Scan(&account.ID, &account.Email, &account.CreatedAt, &sessionID)
	if err != nil {
		return p, ErrUnauthorized
	}
	_, _ = s.pool.Exec(ctx, `UPDATE human_sessions SET last_seen_at=$1 WHERE id=$2 AND last_seen_at<$3`, s.now(), sessionID, s.now().Add(-time.Minute))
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

func (s *Store) ListSystems(ctx context.Context, workspaceID string) ([]SystemRecord, error) {
	rows, err := s.pool.Query(ctx, `SELECT revision,m1_prefix,contract,created_at,updated_at FROM systems WHERE workspace_id=$1 ORDER BY name`, workspaceID)
	if err != nil {
		return nil, err
	}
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

func (s *Store) Workspace(ctx context.Context, id string) (Workspace, error) {
	var w Workspace
	err := s.pool.QueryRow(ctx, `SELECT id,name,revision,agent_authority FROM workspaces WHERE id=$1`, id).Scan(&w.ID, &w.Name, &w.Revision, &w.AgentAuthority)
	if errors.Is(err, pgx.ErrNoRows) {
		return w, ErrNotFound
	}
	return w, err
}

func (s *Store) Audit(ctx context.Context, workspaceID string, actor sdk.ActorRef, action, subject string, metadata any) error {
	id, _ := newID("evt_")
	raw, err := json.Marshal(metadata)
	if err != nil {
		return err
	}
	_, err = s.pool.Exec(ctx, `INSERT INTO audit_events(id,workspace_id,actor_kind,actor_id,session_id,action,subject,metadata,occurred_at) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9)`, id, workspaceID, actor.Kind, actor.ID, actor.SessionID, action, subject, raw, s.now())
	return err
}
