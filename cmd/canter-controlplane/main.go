package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/canter0/canter/internal/controlplane"
	"github.com/canter0/canter/internal/envfile"
	"github.com/canter0/canter/sdk"
)

func main() {
	if _, err := envfile.Load(); err != nil {
		log.Fatal(err)
	}
	publicURL := os.Getenv("CANTER_PUBLIC_URL")
	if publicURL == "" {
		publicURL = "http://127.0.0.1:3000"
	}
	if err := requireProductionAuth(publicURL, os.Getenv); err != nil {
		log.Fatal(err)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	databaseURL := os.Getenv("CANTER_DATABASE_URL")
	if databaseURL == "" {
		log.Fatal("CANTER_DATABASE_URL is required")
	}
	store, err := controlplane.Open(ctx, databaseURL)
	if err != nil {
		log.Fatal(err)
	}
	defer store.Close()
	if err = store.Migrate(ctx); err != nil {
		log.Fatal(err)
	}
	switch strings.ToLower(strings.TrimSpace(os.Getenv("CANTER_WRENS_ENABLED"))) {
	case "", "false":
		store.SetWrensEnabled(false)
	case "true":
		store.SetWrensEnabled(true)
	default:
		log.Fatal("CANTER_WRENS_ENABLED must be true or false")
	}
	switch strings.ToLower(strings.TrimSpace(os.Getenv("CANTER_CI_RATE_V2_ENABLED"))) {
	case "", "true":
		store.SetCIRateV2Enabled(true)
	case "false":
	default:
		log.Fatal("CANTER_CI_RATE_V2_ENABLED must be true or false")
	}
	switch strings.ToLower(strings.TrimSpace(os.Getenv("CANTER_CI_RATE_V3_ENABLED"))) {
	case "", "true":
	case "false":
		store.SetCIRateV3Enabled(false)
	default:
		log.Fatal("CANTER_CI_RATE_V3_ENABLED must be true or false")
	}
	switch strings.ToLower(strings.TrimSpace(os.Getenv("CANTER_CI_LOG_READER_ENABLED"))) {
	case "", "false":
	case "true":
		store.SetCILogReaderEnabled(true)
	default:
		log.Fatal("CANTER_CI_LOG_READER_ENABLED must be true or false")
	}
	switch strings.ToLower(strings.TrimSpace(os.Getenv("CANTER_SANDBOX_TARIFF_ENABLED"))) {
	case "", "false":
	case "true":
		store.SetSandboxTariffEnabled(true)
	default:
		log.Fatal("CANTER_SANDBOX_TARIFF_ENABLED must be true or false")
	}
	cliAuthEnabled := false
	switch strings.ToLower(strings.TrimSpace(os.Getenv("CANTER_CLI_AUTH_ENABLED"))) {
	case "", "false":
	case "true":
		cliAuthEnabled = true
	default:
		log.Fatal("CANTER_CLI_AUTH_ENABLED must be true or false")
	}
	featureCanaryWorkspace := strings.TrimSpace(os.Getenv("CANTER_FEATURE_CANARY_WORKSPACE"))
	store.SetFeatureCanaryWorkspace(featureCanaryWorkspace)
	store.SetCIPaidWorkspace(strings.TrimSpace(os.Getenv("CANTER_CI_PAID_OVERRUN_WORKSPACE")))
	switch strings.ToLower(strings.TrimSpace(os.Getenv("CANTER_CI_PAID_OVERRUN_ENABLED"))) {
	case "", "false":
	case "true":
		store.SetCIPaidRolloutEnabled(true)
	default:
		log.Fatal("CANTER_CI_PAID_OVERRUN_ENABLED must be true or false")
	}
	if invite := os.Getenv("CANTER_BETA_INVITE"); invite != "" {
		if err = store.SeedInvite(ctx, invite, "environment beta invite"); err != nil {
			log.Fatal(err)
		}
	}
	client, err := sdk.NewFromEnv()
	if err != nil {
		log.Fatalf("initialize real Canter engine: %v", err)
	}
	nodeGatewayURL := os.Getenv("CANTER_NODE_GATEWAY_URL")
	regions, err := controlplane.ParseVPSRegions(os.Getenv("CANTER_VPS_REGIONS"), os.Getenv("CANTER_COMPUTE_REGION"))
	if err != nil {
		log.Fatal(err)
	}
	service := &controlplane.Service{Store: store, Engine: client, VPSRegions: regions, NodeGateway: client, NodeGatewayURL: nodeGatewayURL}
	workerID, _ := os.Hostname()
	dispatcher := &controlplane.Dispatcher{Store: store, Engine: client, WorkerID: "control-plane/" + workerID}

	var nodeBinary []byte
	if nodePath := os.Getenv("CANTER_NODE_BINARY_PATH"); nodePath != "" {
		nodeBinary, err = os.ReadFile(nodePath)
		if err != nil {
			log.Fatalf("read CANTER_NODE_BINARY_PATH: %v", err)
		}
	}
	initialDispatcher := &controlplane.InitialDeploymentDispatcher{Store: store, Service: service, Engine: client, NodeBinary: nodeBinary, WorkerID: "control-plane/initial/" + workerID}

	addr := os.Getenv("CANTER_CONTROLPLANE_ADDR")
	if addr == "" {
		addr = "127.0.0.1:8081"
	}
	cookieSecure, err := cookieSecurity(publicURL, os.Getenv("CANTER_COOKIE_SECURE"))
	if err != nil {
		log.Fatal(err)
	}
	if nodeGatewayURL != "" {
		parsed, parseErr := url.Parse(nodeGatewayURL)
		if parseErr != nil || parsed.Scheme != "https" || parsed.Host == "" || parsed.User != nil {
			log.Fatal("CANTER_NODE_GATEWAY_URL must be an absolute HTTPS URL")
		}
	}
	googleOAuth := controlplane.OAuthCredentials{ClientID: os.Getenv("CANTER_GOOGLE_CLIENT_ID"), ClientSecret: os.Getenv("CANTER_GOOGLE_CLIENT_SECRET")}
	githubOAuth := controlplane.OAuthCredentials{ClientID: os.Getenv("CANTER_GITHUB_CLIENT_ID"), ClientSecret: os.Getenv("CANTER_GITHUB_CLIENT_SECRET")}
	githubApp := controlplane.OAuthCredentials{ClientID: os.Getenv("CANTER_GITHUB_APP_CLIENT_ID"), ClientSecret: os.Getenv("CANTER_GITHUB_APP_CLIENT_SECRET")}
	var ciAppID int64
	if raw := os.Getenv("CANTER_CI_GITHUB_APP_ID"); raw != "" {
		var err error
		ciAppID, err = strconv.ParseInt(raw, 10, 64)
		if err != nil {
			log.Fatal("CANTER_CI_GITHUB_APP_ID must be an integer")
		}
	}
	var ciPrivateKey []byte
	if keyFile := os.Getenv("CANTER_CI_GITHUB_APP_PRIVATE_KEY_FILE"); keyFile != "" {
		var err error
		ciPrivateKey, err = os.ReadFile(keyFile)
		if err != nil {
			log.Fatal("CANTER_CI_GITHUB_APP_PRIVATE_KEY_FILE could not be read")
		}
	}
	ciConfig := controlplane.CIConfig{AppID: ciAppID, AppSlug: os.Getenv("CANTER_CI_GITHUB_APP_SLUG"), PrivateKeyPEM: ciPrivateKey, WebhookSecret: []byte(os.Getenv("CANTER_CI_GITHUB_WEBHOOK_SECRET"))}
	if err := controlplane.ValidateCIConfig(ciConfig); err != nil {
		log.Fatal(err)
	}
	startup, err := ciCacheStartupConfigFromEnv(os.Getenv)
	if err != nil {
		log.Fatal(err)
	}
	managedCI := ciManagedServiceFromEnv(store, ciConfig, os.Getenv)
	ciConfig.ManagedService = managedCI
	var ciCache *controlplane.CICacheServer
	if startup.CacheRoot != "" {
		ciCache, err = controlplane.NewCICacheServer(ctx, controlplane.CICacheServerConfig{
			Store: store, RootDir: startup.CacheRoot, PublicURL: startup.PublicURL, GitHub: ciConfig,
		})
		if err != nil {
			log.Fatalf("initialize CI cache: %v", err)
		}
		ciConfig.Cache = ciCache
		defer func() { _ = ciCache.Close() }()
	}
	for name, credentials := range map[string]controlplane.OAuthCredentials{"Google": googleOAuth, "GitHub": githubOAuth, "GitHub App": githubApp} {
		if err := controlplane.ValidateOAuthCredentials(name, credentials); err != nil {
			log.Fatal(err)
		}
	}
	billing := controlplane.NewBillingGateway(controlplane.BillingConfig{
		PortalConfigurationID: os.Getenv("CANTER_STRIPE_PORTAL_CONFIGURATION_ID"),
		Enabled:               strings.EqualFold(os.Getenv("CANTER_BILLING_ENABLED"), "true"),
		SecretKey:             os.Getenv("CANTER_STRIPE_SECRET_KEY"), WebhookSecret: os.Getenv("CANTER_STRIPE_WEBHOOK_SECRET"), IngestToken: os.Getenv("CANTER_BILLING_INGEST_TOKEN"),
		PaygPriceID: os.Getenv("CANTER_STRIPE_PAYG_PRICE_ID"), ProPriceID: os.Getenv("CANTER_STRIPE_PRO_PRICE_ID"), ProUsagePriceID: os.Getenv("CANTER_STRIPE_PRO_USAGE_PRICE_ID"),
		MeterID: os.Getenv("CANTER_STRIPE_METER_ID"), MeterEventName: os.Getenv("CANTER_STRIPE_METER_EVENT_NAME"),
	})
	store.ConfigureBilling(billing)
	if billing.Config.Enabled {
		if !billing.Ready() {
			log.Fatal("billing is enabled but its configuration is incomplete")
		}
		if err := billing.ValidatePrices(ctx); err != nil {
			log.Fatalf("validate billing catalog: %v", err)
		}
		go func() {
			ticker := time.NewTicker(time.Minute)
			defer ticker.Stop()
			for {
				select {
				case <-ctx.Done():
					return
				case <-ticker.C:
					if err := store.CollectUsage(ctx, client); err != nil && ctx.Err() == nil {
						log.Printf("billing resource collection: %v", err)
					}
					if err := billing.DispatchUsage(ctx, store); err != nil && ctx.Err() == nil {
						log.Printf("billing usage dispatch: %v", err)
					}
				}
			}
		}()
	}
	go func() {
		if err := dispatcher.Run(ctx); err != nil && !errors.Is(err, context.Canceled) {
			log.Printf("execution dispatcher stopped: %v", err)
			stop()
		}
	}()
	go func() {
		if err := initialDispatcher.Run(ctx); err != nil && !errors.Is(err, context.Canceled) {
			log.Printf("initial deployment dispatcher stopped: %v", err)
			stop()
		}
	}()
	go func() {
		if err := (&controlplane.VPSDispatcher{Store: store, Engine: client}).Run(ctx); err != nil && ctx.Err() == nil {
			log.Printf("VPS dispatcher stopped: %v", err)
			stop()
		}
	}()
	operator := controlplane.OperatorConfig{APIKey: os.Getenv("OPENROUTER_API_KEY"), BaseURL: os.Getenv("CANTER_OPERATOR_BASE_URL"), Model: os.Getenv("CANTER_OPERATOR_MODEL"), TitleModel: os.Getenv("CANTER_OPERATOR_TITLE_MODEL"), StaticBinary: os.Getenv("CANTER_STATIC_SERVER_BINARY"), ShellRunner: os.Getenv("CANTER_OPERATOR_SHELL_RUNNER"), ShellNode: os.Getenv("CANTER_OPERATOR_SHELL_NODE"), ShellSocket: os.Getenv("CANTER_OPERATOR_SHELL_SOCKET"), ReasoningEffort: os.Getenv("CANTER_OPERATOR_REASONING_EFFORT")}
	operator.WrenModel = os.Getenv("CANTER_WREN_MODEL")
	if operator.WrenModel == "" {
		operator.WrenModel = "openai/gpt-6-luna"
	}
	operator.Model = operator.WrenModel
	operator.TitleModel = operator.WrenModel
	operator.ExaAPIKey = os.Getenv("EXA_API_KEY")
	if operator.ShellSocket == "" && operator.ShellRunner == "" {
		if info, err := os.Stat("/run/canter-harness.sock"); err == nil && info.Mode()&os.ModeSocket != 0 {
			operator.ShellSocket = "/run/canter-harness.sock"
		}
		if operator.ShellSocket == "" && runtime.GOOS != "linux" {
			if _, err := os.Stat("harness/node_modules/just-bash/package.json"); err == nil {
				operator.ShellRunner = "harness/runner.mjs"
			}
		}
	}
	// Linux production must use the memory-capped socket service. A direct
	// runner is an explicit development option, never an ambient host shell.
	if operator.ShellRunner != "" && runtime.GOOS == "linux" && operator.ShellSocket == "" {
		log.Fatal("use CANTER_OPERATOR_SHELL_SOCKET for the memory-capped Linux command service")
	}
	if err := operator.CheckShell(ctx); err != nil {
		log.Fatalf("workspace command environment: %v", err)
	}
	if operator.StaticBinary == "" {
		if _, err := os.Stat("bin/canter-static-linux"); err == nil {
			operator.StaticBinary = "bin/canter-static-linux"
		}
	}
	if operator.BaseURL == "" {
		operator.BaseURL = "https://openrouter.ai/api/v1"
	}
	if operator.Model == "" {
		operator.Model = controlplane.DefaultOperatorModel
	}
	var vault *controlplane.SecretVault
	if keyFile := os.Getenv("CANTER_SECRETS_KEY_FILE"); keyFile != "" {
		info, statErr := os.Stat(keyFile)
		if statErr != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 {
			log.Fatal("CANTER_SECRETS_KEY_FILE must be a private regular file (0600)")
		}
		raw, readErr := os.ReadFile(keyFile)
		if readErr != nil {
			log.Fatal("cannot read secrets keyring")
		}
		vault, err = controlplane.NewSecretVault(raw)
		clear(raw)
		if err != nil {
			log.Fatal(err)
		}
	}
	auth := controlplane.AuthConfig{TurnstileSecret: os.Getenv("CANTER_TURNSTILE_SECRET"), TurnstileSiteKey: os.Getenv("CANTER_TURNSTILE_SITE_KEY"), WebhookSecret: os.Getenv("RESEND_WEBHOOK_SECRET")}
	if path := os.Getenv("CANTER_PASSWORD_DENYLIST_FILE"); path != "" {
		file, e := os.Open(path)
		if e != nil {
			log.Fatal("cannot open password denylist")
		}
		auth.PasswordDenylist, e = controlplane.ReadPasswordDenylist(file)
		file.Close()
		if e != nil {
			log.Fatal(e)
		}
	}
	if (auth.TurnstileSecret == "") != (auth.TurnstileSiteKey == "") {
		log.Fatal("configure both Turnstile keys")
	}
	if key := os.Getenv("RESEND_API_KEY"); key != "" {
		from := os.Getenv("CANTER_EMAIL_FROM")
		if from == "" {
			from = "Canter <security@canter.dev>"
		}
		if vault == nil {
			log.Fatal("email verification requires CANTER_SECRETS_KEY_FILE")
		}
		auth.Mailer = &controlplane.ResendMailer{APIKey: key, From: from}
	}
	computerLifetime, _ := strconv.Atoi(os.Getenv("CANTER_COMPUTER_MAX_LIFETIME_SECONDS"))
	computers := controlplane.WrenComputerConfig{SSHSourceCIDR: os.Getenv("CANTER_COMPUTER_SSH_SOURCE_CIDR"), AllowedWorkspaces: strings.FieldsFunc(os.Getenv("CANTER_COMPUTER_ALLOWED_WORKSPACES"), func(r rune) bool { return r == ',' || r == ' ' || r == '\n' }), MaxLifetimeSeconds: computerLifetime}
	sandboxes := controlplane.SandboxConfig{
		Enabled:       strings.EqualFold(os.Getenv("CANTER_SANDBOXES_ENABLED"), "true"),
		SSHSourceCIDR: os.Getenv("CANTER_COMPUTER_SSH_SOURCE_CIDR"),
		PreviewDomain: strings.TrimSpace(os.Getenv("CANTER_SANDBOX_PREVIEW_DOMAIN")),
		ImageID:       strings.TrimSpace(os.Getenv("CANTER_SANDBOX_IMAGE")),
		FreeImageID:   strings.TrimSpace(os.Getenv("CANTER_FREE_SANDBOX_IMAGE")),
	}
	if sandboxes.PreviewDomain != "" {
		if err := controlplane.ValidatePreviewDomain(sandboxes.PreviewDomain, publicURL); err != nil {
			log.Fatal(err)
		}
	}
	harnesses := controlplane.WrenHarnessConfig{BrokerBaseURL: os.Getenv("CANTER_WREN_BROKER_BASE_URL")}
	aiUsage := controlplane.WrenAIUsageConfigFromEnv()
	if err := store.SetInitialWrenAIAllowanceMicroUSD(aiUsage.InitialAllowanceMicroUSD); err != nil {
		log.Fatal("invalid initial AI allowance policy")
	}
	if featureCanaryWorkspace != "" && vault == nil {
		log.Fatal("CANTER_FEATURE_CANARY_WORKSPACE requires a configured secrets keyring")
	}
	switch strings.ToLower(strings.TrimSpace(os.Getenv("CANTER_SANDBOX_JOB_HISTORY_ENABLED"))) {
	case "", "false":
	case "true":
		if vault == nil {
			log.Fatal("Sandbox job history requires a configured secrets keyring")
		}
		sandboxes.CollectJobHistory = true
	default:
		log.Fatal("CANTER_SANDBOX_JOB_HISTORY_ENABLED must be true or false")
	}
	switch strings.ToLower(strings.TrimSpace(os.Getenv("CANTER_SANDBOX_DIRECTORY_TRANSFERS_ENABLED"))) {
	case "", "false":
	case "true":
		sandboxes.DirectoryTransfers = true
	default:
		log.Fatal("CANTER_SANDBOX_DIRECTORY_TRANSFERS_ENABLED must be true or false")
	}
	switch strings.ToLower(strings.TrimSpace(os.Getenv("CANTER_SUPER_SANDBOX_ADMISSION_DISABLED"))) {
	case "", "false":
	case "true":
		sandboxes.SuperSandboxAdmissionDisabled = true
	default:
		log.Fatal("CANTER_SUPER_SANDBOX_ADMISSION_DISABLED must be true or false")
	}
	switch strings.ToLower(strings.TrimSpace(os.Getenv("CANTER_SUPER_SANDBOX_RECONCILE_PAUSED"))) {
	case "", "false":
	case "true":
		sandboxes.SuperSandboxReconcilePaused = true
	default:
		log.Fatal("CANTER_SUPER_SANDBOX_RECONCILE_PAUSED must be true or false")
	}
	handler := controlplane.NewHTTPServer(service, controlplane.HTTPConfig{AIUsage: aiUsage, Media: controlplane.WrenMediaConfig{Model: os.Getenv("CANTER_WREN_IMAGE_MODEL")}, Audio: controlplane.WrenAudioConfigFromEnv(), Harnesses: harnesses, Computers: computers, Sandboxes: sandboxes, Auth: auth, PublicURL: publicURL, CookieSecure: cookieSecure, RequireInvite: strings.EqualFold(os.Getenv("CANTER_REQUIRE_INVITE"), "true"), GoogleOAuth: googleOAuth, GitHubOAuth: githubOAuth, GitHubApp: githubApp, GitHubAppSlug: os.Getenv("CANTER_GITHUB_APP_SLUG"), CI: ciConfig, Billing: billing, Operator: operator, FAQModel: strings.TrimSpace(os.Getenv("CANTER_FAQ_MODEL")), Secrets: vault, CLIAuthEnabled: cliAuthEnabled})
	go func() { _ = handler.(*controlplane.HTTPServer).RunAuthMaintenance(ctx) }()
	go func() { _ = handler.(*controlplane.HTTPServer).RunWrenMessagingMaintenance(ctx) }()
	go func() {
		if err := (&controlplane.WrenComputerDispatcher{Server: handler.(*controlplane.HTTPServer)}).Run(ctx); err != nil && ctx.Err() == nil {
			log.Printf("computer dispatcher stopped: %v", err)
			stop()
		}
	}()
	go func() {
		if err := (&controlplane.SandboxDispatcher{Server: handler.(*controlplane.HTTPServer)}).Run(ctx); err != nil && ctx.Err() == nil {
			log.Printf("sandbox dispatcher stopped: %v", err)
			stop()
		}
	}()
	// A paused reconciler is a release-safety window, not a shutdown: the HTTP
	// surface stays up so persisted batches remain inspectable and cancellable.
	if !sandboxes.SuperSandboxReconcilePaused {
		go func() {
			if err := (&controlplane.SuperSandboxDispatcher{Server: handler.(*controlplane.HTTPServer)}).Run(ctx); err != nil && ctx.Err() == nil {
				log.Printf("super sandbox dispatcher stopped: %v", err)
				stop()
			}
		}()
	}

	go func() {
		if err := (&controlplane.WrenHarnessDispatcher{Server: handler.(*controlplane.HTTPServer)}).Run(ctx); err != nil && ctx.Err() == nil {
			log.Printf("coding dispatcher stopped: %v", err)
			stop()
		}
	}()
	if operator.Ready() || vault != nil {
		for i := 0; i < 2; i++ {
			go func() {
				if err := (&controlplane.OperatorRuntime{Server: handler.(*controlplane.HTTPServer), Config: operator}).Run(ctx); err != nil && ctx.Err() == nil {
					log.Printf("workspace agent dispatcher stopped: %v", err)
					stop()
				}
			}()
		}
		log.Printf("Canter workspace agent enabled with model %s", operator.Model)
	}
	server := &http.Server{Addr: addr, Handler: handler, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 15 * time.Second, WriteTimeout: 60 * time.Second, IdleTimeout: 60 * time.Second}
	go func() {
		<-ctx.Done()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = server.Shutdown(shutdownCtx)
	}()
	// Bind the listener before starting any managed or cache workers: a
	// failed bind must never create VMs or begin provisioning work.
	listener, err := net.Listen("tcp", addr)
	if err != nil {
		log.Fatalf("listen on %s: %v", addr, err)
	}
	log.Printf("Canter control plane listening on %s", addr)
	var ciWorkers sync.WaitGroup
	ciWorkers.Add(1)
	go func() {
		defer ciWorkers.Done()
		_ = managedCI.Run(ctx)
	}()
	if ciCache != nil {
		ciWorkers.Add(1)
		go func() {
			defer ciWorkers.Done()
			if err := ciCache.Run(ctx); err != nil && ctx.Err() == nil {
				log.Printf("CI cache worker stopped: %v", err)
				stop()
			}
		}()
	}
	// Joined before the cache Close and store Close defers registered above.
	defer func() {
		stop()
		ciWorkers.Wait()
	}()
	if err = server.Serve(listener); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Fatal(err)
	}
}

func cookieSecurity(publicURL, configured string) (bool, error) {
	parsed, err := url.Parse(publicURL)
	if err != nil || parsed.Host == "" || parsed.User != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") {
		return false, fmt.Errorf("CANTER_PUBLIC_URL must be an absolute HTTP or HTTPS URL")
	}
	if parsed.Scheme == "https" {
		// HTTPS is the source of truth. A forgotten or stale environment flag must
		// never downgrade a production session cookie.
		return true, nil
	}
	return strings.EqualFold(configured, "true"), nil
}
