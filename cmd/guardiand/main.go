package main

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"flag"
	"fmt"
	"hash/fnv"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/radryc/guardian/internal/access"
	"github.com/radryc/guardian/internal/alerting"
	"github.com/radryc/guardian/internal/buildinfo"
	"github.com/radryc/guardian/internal/compliance"
	"github.com/radryc/guardian/internal/config"
	displaypkg "github.com/radryc/guardian/internal/display"
	taskdomain "github.com/radryc/guardian/internal/domain/task"
	"github.com/radryc/guardian/internal/notify"
	observedpkg "github.com/radryc/guardian/internal/observed"
	onboardpkg "github.com/radryc/guardian/internal/onboard"
	"github.com/radryc/guardian/internal/orchestrator/common"
	"github.com/radryc/guardian/internal/orchestrator/dispatcher"
	"github.com/radryc/guardian/internal/orchestrator/reconciler"
	"github.com/radryc/guardian/internal/orchestrator/results"
	watcherpkg "github.com/radryc/guardian/internal/orchestrator/watcher"
	"github.com/radryc/guardian/internal/paths"
	"github.com/radryc/guardian/internal/registry"
	"github.com/radryc/guardian/internal/store/memory"
	monofsstore "github.com/radryc/guardian/internal/store/monofs"
	"github.com/radryc/guardian/internal/telemetry"
	"github.com/radryc/guardian/internal/tlsxutil"
	uiuipkg "github.com/radryc/guardian/internal/ui"
	unmanagedpkg "github.com/radryc/guardian/internal/unmanaged"
	"github.com/radryc/guardian/internal/workloadguard"
	"github.com/radryc/guardian/internal/workspacepub"
	"github.com/radryc/guardian/pkg/guardianapi"
	"github.com/radryc/monofs/pkg/audit"
	coreauthz "github.com/radryc/monofs/pkg/authz"
	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"
)

const (
	// fastResultScanInterval is used when active tasks are in flight.
	// It acts as a tight safety net for missed watch events.
	fastResultScanInterval = 15 * time.Second
	// idleResultScanInterval is used when no active tasks are observed.
	// It keeps costs low during quiet periods.
	idleResultScanInterval = 2 * time.Minute
	// resultProcessorWorkers bounds how many task results are applied at once.
	// Results are routed to a worker by partition hash so all results for a
	// single partition are still applied in order.
	resultProcessorWorkers = 8
)

func main() {
	var configPath string
	var reconcileInterval string
	var uiListen string
	var authzOIDCIssuer string
	var authzOIDCAudience string
	var authzOIDCJWKSURL string
	var requireUIAuth bool
	var allowLoopbackAnonymous bool
	var allowUnpolicedMutations bool
	var allowUnsafeWorkloads bool
	var trustedOrigins string
	var enableHSTS bool
	flag.StringVar(&configPath, "config", "", "path to guardian config file")
	flag.StringVar(&reconcileInterval, "reconcile-interval", "10m", "interval between full Guardian reconcile cycles")
	flag.StringVar(&uiListen, "ui-listen", "", "listen address for Guardian UI/API (for example :8090)")
	flag.StringVar(&authzOIDCIssuer, "oidc-issuer", "", "OIDC issuer URL for SSO token verification on the Guardian UI (observe mode when empty)")
	flag.StringVar(&authzOIDCAudience, "oidc-audience", "", "Expected OIDC audience for SSO tokens")
	flag.StringVar(&authzOIDCJWKSURL, "oidc-jwks-url", "", "OIDC JWKS URL (discovered from issuer when empty)")
	flag.BoolVar(&requireUIAuth, "require-ui-auth", true, "Reject anonymous Guardian UI/API mutations")
	flag.BoolVar(&allowLoopbackAnonymous, "allow-loopback-anonymous", false, "Allow anonymous loopback mutations for local development")
	flag.BoolVar(&allowUnpolicedMutations, "allow-unpoliced-mutations", false, "Allow mutations while no enforcing access policy is loaded (local/bootstrap only)")
	flag.BoolVar(&allowUnsafeWorkloads, "allow-unsafe-workloads", false, "Allow privileged containers, added capabilities, host namespaces, host mounts and secret mounts in workloads (unsafe; default deny)")
	flag.StringVar(&trustedOrigins, "trusted-origins", "", "Comma-separated extra origins allowed to submit browser mutations")
	flag.BoolVar(&enableHSTS, "enable-hsts", false, "Emit Strict-Transport-Security even when TLS terminates upstream")
	flag.Parse()
	if allowUnsafeWorkloads {
		_ = os.Setenv(workloadguard.EnvAllowUnsafeWorkloads, "true")
		log.Printf("guardian: WARNING unsafe workload features are enabled (privileged/capabilities/host namespaces/host bind mounts/secret mounts)")
	}

	// Environment fallbacks (guardiand is primarily env-driven in deployments).
	if authzOIDCIssuer == "" {
		authzOIDCIssuer = strings.TrimSpace(os.Getenv("MONOFS_OIDC_ISSUER"))
	}
	if authzOIDCAudience == "" {
		authzOIDCAudience = strings.TrimSpace(os.Getenv("MONOFS_OIDC_AUDIENCE"))
	}
	if authzOIDCJWKSURL == "" {
		authzOIDCJWKSURL = strings.TrimSpace(os.Getenv("MONOFS_OIDC_JWKS_URL"))
	}

	accessPolicyConfigured := strings.TrimSpace(os.Getenv("GUARDIAN_ACCESS_POLICY_PATH")) != "" ||
		strings.EqualFold(strings.TrimSpace(os.Getenv("GUARDIAN_ACCESS_ENFORCE")), "true")
	var authResolveErr error
	requireUIAuth, allowLoopbackAnonymous, authResolveErr = resolveUIAuthSettings(
		flagProvided("require-ui-auth"),
		requireUIAuth,
		flagProvided("allow-loopback-anonymous"),
		allowLoopbackAnonymous,
	)
	if authResolveErr != nil {
		log.Fatalf("%v", authResolveErr)
	}
	if !flagProvided("require-ui-auth") && requireUIAuth && !accessPolicyConfigured && strings.TrimSpace(authzOIDCIssuer) == "" {
		if allowLoopbackAnonymous {
			log.Printf("guardian ui: authentication is required but no OIDC/access policy is configured; only loopback mutations are allowed")
		} else {
			log.Printf("guardian ui: authentication is required (fail-closed) and no OIDC/access policy is configured; anonymous mutations are rejected")
		}
	}
	if !flagProvided("allow-unpoliced-mutations") {
		var allowErr error
		allowUnpolicedMutations, allowErr = envBool("GUARDIAN_ALLOW_UNPOLICED_MUTATIONS", false)
		if allowErr != nil {
			log.Fatalf("%v", allowErr)
		}
	}
	if allowUnpolicedMutations {
		log.Printf("guardian ui: WARNING unpoliced mutations are enabled; mutations are allowed without an enforcing access policy (local/bootstrap only)")
	}
	if !flagProvided("trusted-origins") {
		trustedOrigins = strings.TrimSpace(os.Getenv("GUARDIAN_TRUSTED_ORIGINS"))
	}
	if !flagProvided("enable-hsts") {
		if raw := strings.TrimSpace(os.Getenv("GUARDIAN_ENABLE_HSTS")); raw != "" {
			parsed, parseErr := strconv.ParseBool(raw)
			if parseErr != nil {
				log.Fatalf("invalid GUARDIAN_ENABLE_HSTS value %q: %v", raw, parseErr)
			}
			enableHSTS = parsed
		}
	}
	var trustedOriginList []string
	for _, origin := range strings.Split(trustedOrigins, ",") {
		if origin = strings.TrimSpace(origin); origin != "" {
			trustedOriginList = append(trustedOriginList, origin)
		}
	}

	cfg := config.Default()
	if configPath != "" {
		loaded, err := config.Load(configPath)
		if err != nil {
			log.Fatalf("load config: %v", err)
		}
		cfg = loaded
	}
	applyGuardianEnvConfig(cfg)
	if strings.TrimSpace(uiListen) != "" {
		cfg.Guardian.UIListenAddress = uiListen
	}
	if flagProvided("reconcile-interval") {
		cfg.Guardian.ReconcileInterval = reconcileInterval
	}
	// Allow env override for stale task timeout without requiring a config file rebuild.
	if v := strings.TrimSpace(os.Getenv("GUARDIAN_STALE_TASK_AFTER")); v != "" {
		cfg.Guardian.StaleTaskAfter = v
	}
	if v := strings.TrimSpace(os.Getenv("GUARDIAN_ENABLE_FLOW_TOPOLOGY")); v != "" {
		enabled, parseErr := strconv.ParseBool(v)
		if parseErr != nil {
			log.Fatalf("invalid GUARDIAN_ENABLE_FLOW_TOPOLOGY value %q: %v", v, parseErr)
		}
		cfg.Guardian.EnableFlowTopology = enabled
	}
	if v := strings.TrimSpace(os.Getenv("GUARDIAN_FLOW_METRICS_URL")); v != "" {
		cfg.Guardian.FlowMetricsURL = v
	}
	if v := strings.TrimSpace(os.Getenv("GUARDIAN_FLOW_METRICS_TIMEOUT")); v != "" {
		cfg.Guardian.FlowMetricsTimeout = v
	}

	telemetryCfg, err := telemetry.LoadConfig("guardiand", cfg.Guardian.PrincipalID)
	if err != nil {
		log.Fatalf("load telemetry config: %v", err)
	}
	telemetryHandle, err := telemetry.Setup(context.Background(), telemetryCfg)
	if err != nil {
		log.Fatalf("setup telemetry: %v", err)
	}
	if telemetryHandle.Enabled() {
		log.SetOutput(io.MultiWriter(os.Stderr, telemetry.NewStdLogWriter("guardian.stdlog")))
		telemetry.EmitInfo(context.Background(), "guardian.guardiand", "guardiand telemetry enabled")
		defer func() {
			shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			if err := telemetryHandle.Shutdown(shutdownCtx); err != nil {
				fmt.Fprintf(os.Stderr, "shutdown telemetry: %v\n", err)
			}
		}()
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	var (
		store        guardianapi.Store
		storeCloser  interface{ Close() error }
		clientConfig uiuipkg.ClientConfig
		publisher    *workspacepub.Publisher
	)
	if cfg.MonoFS.APIEndpoint != "" {
		clientRouterAddr := strings.TrimSpace(cfg.MonoFS.ClientAPIEndpoint)
		if clientRouterAddr == "" {
			clientRouterAddr = cfg.MonoFS.APIEndpoint
		}
		clientConfig.MonoFS = &uiuipkg.MonoFSClientConfig{
			RouterAddr:           clientRouterAddr,
			Token:                cfg.MonoFS.Token,
			UseExternalAddresses: cfg.MonoFS.DiscoveryUseExternalAddresses(),
		}
		openedStore, client, err := monofsstore.Open(ctx, monofsstore.OpenConfig{
			RouterAddr:           cfg.MonoFS.APIEndpoint,
			Token:                cfg.MonoFS.Token,
			PrincipalID:          cfg.MonoFS.PrincipalID,
			Role:                 "control-plane",
			BaseURL:              resolveHTTPBaseURL(cfg.Guardian.UIBaseURL, cfg.Guardian.UIListenAddress),
			ClientIDPrefix:       "guardian-control-plane",
			Version:              buildinfo.Current().Version,
			MountPoint:           cfg.MonoFS.MountPath,
			UseExternalAddresses: cfg.MonoFS.UseExternalAddresses,
			Writable:             true,
		})
		if err != nil {
			log.Fatalf("open monofs store: %v", err)
		}
		store = openedStore
		storeCloser = client
		publisher = client.WorkspacePublisher()
	} else {
		store = memory.New()
	}
	if storeCloser != nil {
		defer func() {
			if err := storeCloser.Close(); err != nil {
				log.Printf("close monofs client: %v", err)
			}
		}()
	}
	registry.StartMetrics(ctx, store)

	dispatcher := dispatcher.NewDispatcher(store, cfg.Guardian.PrincipalID)
	taskArchiveKeep := cfg.Guardian.TaskArchiveRetention
	if raw := strings.TrimSpace(os.Getenv("GUARDIAN_TASK_ARCHIVE_RETENTION")); raw != "" {
		parsed, parseErr := strconv.Atoi(raw)
		if parseErr != nil || parsed < 0 {
			log.Fatalf("invalid GUARDIAN_TASK_ARCHIVE_RETENTION %q", raw)
		}
		taskArchiveKeep = parsed
	}
	var taskArchiveAge time.Duration
	if raw := strings.TrimSpace(cfg.Guardian.TaskArchiveMaxAge); raw != "" {
		parsed, parseErr := time.ParseDuration(raw)
		if parseErr != nil {
			log.Fatalf("invalid guardian.taskArchiveMaxAge %q: %v", raw, parseErr)
		}
		taskArchiveAge = parsed
	}
	if raw := strings.TrimSpace(os.Getenv("GUARDIAN_TASK_ARCHIVE_MAX_AGE")); raw != "" {
		parsed, parseErr := time.ParseDuration(raw)
		if parseErr != nil {
			log.Fatalf("invalid GUARDIAN_TASK_ARCHIVE_MAX_AGE %q: %v", raw, parseErr)
		}
		taskArchiveAge = parsed
	}
	dispatcher.SetTaskArchiveRetention(taskArchiveKeep, taskArchiveAge)
	complianceDisabled, complianceSetupErr := resolveCompliancePublisherMode(cfg.Compliance.S3Bucket)
	if complianceSetupErr != nil {
		log.Fatalf("%v", complianceSetupErr)
	}
	var compliancePublisher compliance.Publisher
	if complianceDisabled {
		log.Printf("compliance: ALERT compliance publisher disabled by GUARDIAN_COMPLIANCE_DISABLED=true; audit evidence will not be exported")
		compliancePublisher = compliance.NewNoop()
	} else {
		complianceFailClosed, failClosedErr := resolveComplianceFailClosed()
		if failClosedErr != nil {
			log.Fatalf("%v", failClosedErr)
		}
		complianceConfig := compliance.Config{
			S3Bucket:             cfg.Compliance.S3Bucket,
			S3Region:             cfg.Compliance.S3Region,
			S3Prefix:             cfg.Compliance.S3Prefix,
			S3Endpoint:           cfg.Compliance.S3Endpoint,
			ForcePathStyle:       cfg.Compliance.ForcePathStyle,
			ServerSideEncryption: cfg.Compliance.ServerSideEncryption,
			SSEKMSKeyID:          cfg.Compliance.SSEKMSKeyID,
			ObjectLockMode:       cfg.Compliance.ObjectLockMode,
			MaxRetries:           cfg.Compliance.MaxRetries,
			FailClosed:           complianceFailClosed,
			OnError: func(err error) {
				log.Printf("compliance: delivery failed bucket=%s prefix=%s fail_closed=%t err=%v",
					cfg.Compliance.S3Bucket, cfg.Compliance.S3Prefix, complianceFailClosed, err)
			},
		}
		if raw := strings.TrimSpace(cfg.Compliance.ObjectLockRetainUntil); raw != "" {
			retainUntil, parseErr := time.Parse(time.RFC3339, raw)
			if parseErr != nil {
				log.Fatalf("invalid compliance.objectLockRetainUntil %q: %v", raw, parseErr)
			}
			complianceConfig.ObjectLockRetainUntil = retainUntil
		}
		retainDuration, retainErr := resolveComplianceRetention(cfg.Compliance.ObjectLockRetainDuration)
		if retainErr != nil {
			log.Fatalf("%v", retainErr)
		}
		complianceConfig.ObjectLockRetainDuration = retainDuration
		if raw := strings.TrimSpace(cfg.Compliance.RetryBaseDelay); raw != "" {
			delay, parseErr := time.ParseDuration(raw)
			if parseErr != nil {
				log.Fatalf("invalid compliance.retryBaseDelay %q: %v", raw, parseErr)
			}
			complianceConfig.RetryBaseDelay = delay
		}
		publisher, err := compliance.NewS3Publisher(ctx, complianceConfig)
		if err != nil {
			log.Fatalf("open compliance publisher: %v", err)
		}
		compliancePublisher = publisher
	}
	defer func() {
		closeCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := compliancePublisher.Close(closeCtx); err != nil {
			log.Printf("close compliance publisher: %v", err)
		}
	}()
	dispatcher.SetCompliancePublisher(compliancePublisher)
	if err := dispatcher.SeedRuntimeMetrics(ctx); err != nil && ctx.Err() == nil {
		log.Printf("dispatcher: seed runtime metrics: %v", err)
	}
	if err := dispatcher.SeedPartitionReleaseLogs(ctx); err != nil && ctx.Err() == nil {
		log.Printf("dispatcher: seed release logs: %v", err)
	}
	staleTaskDuration, err := time.ParseDuration(cfg.Guardian.StaleTaskAfter)
	if err != nil {
		log.Fatalf("invalid stale task timeout: %v", err)
	}
	processor := results.NewProcessor(store, dispatcher)
	recon := reconciler.NewReconcilerWithOptions(store, dispatcher, cfg.Guardian.ReconcileInterval, staleTaskDuration)
	if cfg.Guardian.ReconcileParallelism > 0 {
		recon.SetParallelism(cfg.Guardian.ReconcileParallelism)
	}
	if cfg.Guardian.ReconcileRateLimit > 0 {
		recon.SetRateLimit(cfg.Guardian.ReconcileRateLimit, cfg.Guardian.ReconcileBurst)
	}
	if cfg.Guardian.ReconcileAdaptive {
		recon.SetAdaptiveRateLimit(true, cfg.Guardian.ReconcileBacklogTarget, cfg.Guardian.ReconcileMinRateLimit)
		log.Printf("guardian reconciler adaptive pacing enabled")
	} else if cfg.Guardian.ReconcileRateLimit > 0 {
		log.Printf("guardian reconciler rate limit: %.3f partitions/sec", cfg.Guardian.ReconcileRateLimit)
	}
	shardIndex, shardCount := 0, 1
	if raw := strings.TrimSpace(os.Getenv("GUARDIAN_SHARD_INDEX")); raw != "" {
		parsed, parseErr := strconv.Atoi(raw)
		if parseErr != nil || parsed < 0 {
			log.Fatalf("invalid GUARDIAN_SHARD_INDEX %q", raw)
		}
		shardIndex = parsed
	}
	if raw := strings.TrimSpace(os.Getenv("GUARDIAN_SHARD_COUNT")); raw != "" {
		parsed, parseErr := strconv.Atoi(raw)
		if parseErr != nil || parsed < 1 {
			log.Fatalf("invalid GUARDIAN_SHARD_COUNT %q", raw)
		}
		shardCount = parsed
	}
	if shardIndex >= shardCount {
		log.Fatalf("GUARDIAN_SHARD_INDEX %d must be less than GUARDIAN_SHARD_COUNT %d", shardIndex, shardCount)
	}
	recon.SetShardConfig(shardIndex, shardCount)
	if shardCount > 1 {
		log.Printf("guardian reconciler sharding enabled: index=%d count=%d", shardIndex, shardCount)
	}

	// Repo-managed access policy is the single authorization source. It is
	// shared by UI reads/mutations, the /api/access/policy endpoint, and the
	// reconciler's partition-modify guard. Disabled unless
	// GUARDIAN_ACCESS_POLICY_PATH is set.
	accessService := access.NewService(access.Options{
		Store:          store,
		RawPath:        strings.TrimSpace(os.Getenv("GUARDIAN_ACCESS_POLICY_PATH")),
		Enforce:        strings.EqualFold(strings.TrimSpace(os.Getenv("GUARDIAN_ACCESS_ENFORCE")), "true"),
		AllowUnpoliced: allowUnpolicedMutations,
		Interval:       guardianAccessInterval(),
		Logf: func(format string, args ...any) {
			log.Printf(format, args...)
		},
	})
	if accessService.Enabled() {
		// Load synchronously so the reconciler authorizer is never called with
		// an empty policy during the first scheduling pass.
		if err := accessService.Refresh(context.Background()); err != nil {
			log.Printf("guardian access policy initial load failed: %v", err)
		}
		log.Printf("guardian access policy loaded: path=%s enforce=%t",
			strings.TrimSpace(os.Getenv("GUARDIAN_ACCESS_POLICY_PATH")),
			strings.EqualFold(strings.TrimSpace(os.Getenv("GUARDIAN_ACCESS_ENFORCE")), "true"))
	}
	go accessService.Run(context.Background())

	displayProfiles := displaypkg.NewService(store)

	auditEmitter, auditErr := audit.NewServiceEmitter(audit.ConfigFromEnv("guardian"))
	if auditErr != nil {
		log.Fatalf("configure audit emitter: %v", auditErr)
	}
	var uiAudit audit.Emitter
	if auditEmitter != nil {
		uiAudit = auditEmitter
		defer func() {
			closeCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
			defer cancel()
			if err := auditEmitter.Close(closeCtx); err != nil {
				log.Printf("audit emitter close failed: %v", err)
			}
		}()
		log.Printf("guardian audit emitter enabled: wal=%s", auditEmitter.WALPath())
	}

	// The reconciler serves both human requests and internal scheduler ticks.
	// Internal work is attributed to the guardiand policy client, which the ACL
	// grants explicitly; removing that client makes automation fail closed
	// instead of bypassing authorization.
	recon.SetAuthorizer(func(actx context.Context, partition string) error {
		if id, ok := coreauthz.IdentityFromContext(actx); !ok || id.IsAnonymous() {
			actx = coreauthz.ContextWithIdentity(actx, coreauthz.Identity{ClientID: "guardiand"})
		}
		return accessService.AuthorizeModify(actx, partition)
	})
	watcher := &watcherpkg.Watcher{}
	var wg sync.WaitGroup

	if strings.TrimSpace(cfg.Guardian.UIListenAddress) != "" {
		flowMetricsTimeout := 2 * time.Second
		if strings.TrimSpace(cfg.Guardian.FlowMetricsTimeout) != "" {
			parsedTimeout, parseErr := time.ParseDuration(cfg.Guardian.FlowMetricsTimeout)
			if parseErr != nil {
				log.Fatalf("invalid guardian.flowMetricsTimeout %q: %v", cfg.Guardian.FlowMetricsTimeout, parseErr)
			}
			if parsedTimeout > 0 {
				flowMetricsTimeout = parsedTimeout
			}
		}
		var flowEvaluator uiuipkg.FlowStateEvaluator
		if cfg.Guardian.EnableFlowTopology {
			flowEvaluator = uiuipkg.NewMonofsMetricsFlowEvaluator(strings.TrimSpace(cfg.Guardian.FlowMetricsURL), flowMetricsTimeout, 5*time.Second)
		}
		_, observedResolver := newObservedResolver(cfg, store, 30*time.Second)
		unmanagedService := &unmanagedpkg.Service{
			Store:     store,
			Registry:  registry.New(store),
			Resolver:  observedResolver,
			Publisher: publisher,
		}
		uiServer, err := uiuipkg.New(uiuipkg.Options{
			Store:                   store,
			Dispatcher:              dispatcher,
			PrincipalID:             cfg.Guardian.PrincipalID,
			Pushers:                 pusherNames(cfg.Pushers),
			StaleTaskAfter:          staleTaskDuration,
			EnableFlowTopology:      cfg.Guardian.EnableFlowTopology,
			FlowEvaluator:           flowEvaluator,
			ClientConfig:            clientConfig,
			ClientConfigToken:       cfg.Guardian.ClientDiscoveryToken,
			Unmanaged:               unmanagedService,
			Access:                  accessService,
			AllowUnpolicedMutations: allowUnpolicedMutations,
			AccessPolicyToken:       strings.TrimSpace(os.Getenv("GUARDIAN_ACCESS_POLICY_TOKEN")),
			RequireAuthentication:   requireUIAuth,
			AdminGroups:             parseGuardianAdminGroups(),
			AllowLoopbackAnonymous:  allowLoopbackAnonymous,
			TrustedOrigins:          trustedOriginList,
			EnableHSTS:              enableHSTS,
			AuditEmitter:            uiAudit,
			DisplayProfiles:         displayProfiles,
			FlagsServiceURL:         cfg.Guardian.FlagsServiceURL,
			FlagsServiceToken:       strings.TrimSpace(os.Getenv("STRATA_FLAGS_TOKEN")),
			FlagsTenant:             cfg.Guardian.FlagsTenant,
			FeatureFlagsEnabled:     featureFlagsEnabled(),
			// Auto-deploy is on by default; guardian.autoDeployOnIngest=false
			// keeps merges manual.
			DisableAutoDeployOnIngest: !cfg.Guardian.AutoDeployOnIngest,
		})
		if err != nil {
			log.Fatalf("build ui server: %v", err)
		}
		if cfg.Guardian.RepoImportEnabled {
			repoImportInterval := 30 * time.Second
			if raw := strings.TrimSpace(cfg.Guardian.RepoImportInterval); raw != "" {
				parsed, parseErr := time.ParseDuration(raw)
				if parseErr != nil {
					log.Fatalf("invalid guardian.repoImportInterval %q: %v", raw, parseErr)
				}
				if parsed > 0 {
					repoImportInterval = parsed
				}
			}
			go uiServer.RunRepoImportLoop(ctx, repoImportInterval, cfg.Guardian.RepoImportShards, cfg.Guardian.RepoImportLease, cfg.Guardian.RepoImportLeaseName)
		}
		// Attach SSO identity to UI/API requests (authz epic E1, observe mode).
		var uiVerifier coreauthz.TokenVerifier = coreauthz.NoopVerifier{}
		if strings.TrimSpace(authzOIDCIssuer) != "" && strings.TrimSpace(authzOIDCAudience) != "" {
			if v, verr := coreauthz.NewOIDCVerifier(coreauthz.OIDCConfig{
				Issuer:   strings.TrimSpace(authzOIDCIssuer),
				Audience: strings.TrimSpace(authzOIDCAudience),
				JWKSURL:  strings.TrimSpace(authzOIDCJWKSURL),
			}); verr != nil {
				if requireUIAuth {
					log.Fatalf("guardian ui: OIDC verification is enforced but setup failed: %v", verr)
				}
				log.Printf("guardian ui: OIDC verifier disabled: %v", verr)
			} else {
				uiVerifier = v
				log.Printf("guardian ui: OIDC SSO verification enabled (issuer=%s)", authzOIDCIssuer)
			}
		}
		uiAuthenticator := coreauthz.NewAuthenticator(uiVerifier, nil, false)
		// Keep an existing browser session working even if the login flow is
		// not mounted (for example when only token auth is available).
		uiAuthenticator.SessionCookie = coreauthz.DefaultSessionCookieName
		authenticatedUI := uiAuthenticator.HTTPMiddleware(uiServer)
		var uiHandler http.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			// Doctor and the CLIs read the compiled display bundle with a
			// service token; the browser authenticator would otherwise reject
			// that machine call before the UI server can validate it.
			if r.URL.Path == "/api/display-profiles/bundle" && uiServer.CanReadDisplayBundle(r) {
				uiServer.ServeHTTP(w, r)
				return
			}
			if uiServer.CanDispatchRunbook(r) {
				uiServer.ServeHTTP(w, r)
				return
			}
			authenticatedUI.ServeHTTP(w, r)
		})

		// Browser login (Authorization Code + PKCE + session cookie) is enabled
		// when OIDC verification is active and a client secret + redirect URL are
		// provided. It mounts /auth/login, /auth/callback, /auth/logout and
		// resolves identity from the session cookie (or a bearer token).
		clientSecret := strings.TrimSpace(os.Getenv("MONOFS_OIDC_CLIENT_SECRET"))
		redirectURL := strings.TrimSpace(os.Getenv("MONOFS_OIDC_REDIRECT_URL"))
		publicAuthURL := strings.TrimSpace(os.Getenv("MONOFS_OIDC_AUTH_URL"))
		if _, isOIDC := uiVerifier.(*coreauthz.OIDCVerifier); isOIDC && clientSecret != "" && redirectURL != "" {
			clientID := strings.TrimSpace(os.Getenv("MONOFS_OIDC_CLIENT_ID"))
			if clientID == "" {
				clientID = "monofs"
			}
			waCfg := coreauthz.WebAuthConfig{
				Issuer:        strings.TrimSpace(authzOIDCIssuer),
				ClientID:      clientID,
				ClientSecret:  clientSecret,
				RedirectURL:   redirectURL,
				EndSessionURL: strings.TrimSpace(os.Getenv("MONOFS_OIDC_END_SESSION_URL")),
				Verifier:      uiVerifier,
				RequireLogin:  requireUIAuth,
				// Machine pollers (MonoFS router, Doctor) authenticate with the
				// internal token, not an OIDC session. Let the access-policy
				// handler enforce that instead of the browser login wall.
				ExemptPaths: []string{"/api/m2m", "/api/access/policy", "/api/display-profiles/bundle", "/api/runbooks", "/api/supplychain", "/health"},
			}
			if publicAuthURL != "" {
				waCfg.Endpoints.AuthURL = publicAuthURL
			}
			if wa, werr := coreauthz.NewWebAuthenticator(ctx, waCfg); werr != nil {
				log.Printf("guardian ui: browser login disabled: %v", werr)
			} else {
				uiHandler = wa.Handler(uiServer)
				if publicAuthURL != "" {
					log.Printf("guardian ui: browser login enabled (redirect=%s, auth_url=%s, require_login=%v)",
						redirectURL, publicAuthURL, requireUIAuth)
				} else {
					log.Printf("guardian ui: browser login enabled (redirect=%s, require_login=%v)",
						redirectURL, requireUIAuth)
				}
				// Endpoint discovery is lazy so the routes above work even when
				// the IdP was still starting at boot. Pre-warm it in the
				// background and keep retrying until it succeeds.
				go func() {
					const retryInterval = 15 * time.Second
					for {
						err := wa.WarmEndpoints(ctx)
						if err == nil {
							log.Printf("guardian ui: OIDC discovery ready")
							return
						}
						log.Printf("guardian ui: OIDC discovery retry in %s: %v", retryInterval, err)
						select {
						case <-ctx.Done():
							return
						case <-time.After(retryInterval):
						}
					}
				}()
			}
		}
		rolloutAPIToken := strings.TrimSpace(os.Getenv("GUARDIAN_ROLLOUT_API_TOKEN"))
		if rolloutAPIToken == "" {
			rolloutAPIToken = strings.TrimSpace(os.Getenv("GUARDIAN_ACCESS_POLICY_TOKEN"))
		}
		uiHandler = withRolloutServiceToken(uiHandler, uiServer, rolloutAPIToken)
		httpServer := &http.Server{
			Addr:              cfg.Guardian.UIListenAddress,
			Handler:           otelhttp.NewHandler(uiHandler, "guardian.ui"),
			ReadHeaderTimeout: 10 * time.Second,
			ReadTimeout:       30 * time.Second,
			WriteTimeout:      60 * time.Second,
			IdleTimeout:       120 * time.Second,
		}
		// TLS terminates directly in guardiand when a certificate and key are
		// provided; otherwise plain HTTP is kept for deployments that terminate
		// TLS at an ingress/proxy.
		//
		// STRATA_TLS_* is the shared contract and is preferred whenever
		// STRATA_TLS_MODE is not "off". The legacy GUARDIAN_UI_TLS_* variables
		// keep working unchanged (including as a fallback in STRATA mode).
		uiTLSCertFile := strings.TrimSpace(os.Getenv("GUARDIAN_UI_TLS_CERT_FILE"))
		uiTLSKeyFile := strings.TrimSpace(os.Getenv("GUARDIAN_UI_TLS_KEY_FILE"))
		uiTLSCAFile := strings.TrimSpace(os.Getenv("GUARDIAN_UI_TLS_CA_FILE"))
		if (uiTLSCertFile == "") != (uiTLSKeyFile == "") {
			log.Fatalf("guardian ui: GUARDIAN_UI_TLS_CERT_FILE and GUARDIAN_UI_TLS_KEY_FILE must be set together")
		}
		uiTLSConfig, uiTLSEnabled, err := tlsxutil.ServerTLSConfigHTTP(tlsxutil.LegacyServer{
			CertFile:          uiTLSCertFile,
			KeyFile:           uiTLSKeyFile,
			CAFile:            uiTLSCAFile,
			RequireClientCert: uiTLSCAFile != "",
		})
		if err != nil {
			log.Fatalf("guardian ui: configure TLS: %v", err)
		}
		runHTTPServer(ctx, &wg, httpServer, uiTLSConfig)
		if uiTLSEnabled {
			log.Printf("guardian ui listening on %s (TLS)", cfg.Guardian.UIListenAddress)
		} else {
			log.Printf("guardian ui listening on %s", cfg.Guardian.UIListenAddress)
		}
	}
	run := func(name string, fn func(context.Context) error) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := fn(ctx); err != nil && err != context.Canceled {
				log.Printf("%s stopped: %v", name, err)
			}
		}()
	}

	run("reconciler", recon.Run)
	run("runbook-worker", func(ctx context.Context) error {
		return newRunbookWorker(store, cfg.Guardian.PrincipalID).Run(ctx, runbookPollInterval)
	})
	if cfg.Guardian.RolloutEnabled {
		run("rollout", func(ctx context.Context) error {
			return runRolloutWorker(ctx, cfg, store)
		})
	}
	observedCollector := newObservedCollector(cfg, store, dispatcher)
	if observedCollector != nil {
		run("observed-collector", observedCollector.Run)
	}
	if value := strings.TrimSpace(cfg.Guardian.OnboardInterval); value != "" {
		interval, err := time.ParseDuration(value)
		if err != nil || interval <= 0 {
			log.Fatalf("invalid onboardInterval %q", value)
		}
		_, resolver := newObservedResolver(cfg, store, 30*time.Second)
		controller := &onboardpkg.Controller{
			Service: &onboardpkg.Service{
				Store:     store,
				Registry:  registry.New(store),
				Resolver:  resolver,
				Publisher: publisher,
			},
			Interval: interval,
		}
		run("onboard-controller", controller.Run)
	}
	alertEvaluator := newAlertingEvaluator(cfg, store, dispatcher)
	if alertEvaluator != nil {
		run("alerting", alertEvaluator.Run)
	}
	run("partition-watcher", func(ctx context.Context) error {
		for {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			ch, err := watcher.Watch(ctx, store, nil, time.Duration(cfg.Guardian.DebounceMs)*time.Millisecond)
			if err != nil {
				if ctx.Err() != nil {
					return ctx.Err()
				}
				log.Printf("partition-watcher: Watch error (retrying in 5s): %v", err)
				select {
				case <-ctx.Done():
					return ctx.Err()
				case <-time.After(5 * time.Second):
				}
				continue
			}
			// Reconnected — run a full reconcile so any changes missed during the
			// outage are applied before we start watching for new ones.
			if err := recon.ReconcileAll(ctx); err != nil && ctx.Err() == nil {
				log.Printf("partition-watcher: post-reconnect reconcile error: %v", err)
			}
			for {
				select {
				case <-ctx.Done():
					return ctx.Err()
				case partition, ok := <-ch:
					if !ok {
						log.Printf("partition-watcher: Watch stream closed, reconnecting")
						goto reconnect
					}
					if err := recon.ReconcilePartition(ctx, partition, false); err != nil {
						log.Printf("reconcile %s: %v", partition, err)
					}
				}
			}
		reconnect:
		}
	})
	run("result-processor", func(ctx context.Context) error {
		pushers := pusherNames(cfg.Pushers)
		watchPrefixes := resultWatchPrefixes(pushers)
		scanReason := "startup"
		pool := newResultWorkerPool(ctx, processor, resultProcessorWorkers)
		defer pool.close()
		for {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			// Establish Watch FIRST so any results written during the startup scan
			// accumulate in the channel buffer and are not missed.
			events, err := store.Watch(ctx, watchPrefixes)
			if err != nil {
				if ctx.Err() != nil {
					return ctx.Err()
				}
				log.Printf("result-processor: Watch error (retrying in 5s): %v", err)
				select {
				case <-ctx.Done():
					return ctx.Err()
				case <-time.After(5 * time.Second):
				}
				continue
			}

			// Prime the initial scan interval: start fast if tasks are already
			// in flight (e.g. daemon restart mid-rollout), idle otherwise.
			initialLive, err := processLiveResultFiles(ctx, store, processor, pushers, scanReason)
			if err != nil {
				log.Printf("result-processor: %s scan failed: %v", scanReason, err)
			}
			scanReason = "reconnect"
			// Watch delivery is best-effort in the distributed store. Periodically
			// rescan active result files so a missed .results event cannot leave an
			// in-flight task stuck until the stale-task timeout elapses.
			// The interval is adaptive: fast (15s) while tasks are active, slow (2m) when idle.
			scanInterval := idleResultScanInterval
			if initialLive > 0 || err != nil {
				scanInterval = fastResultScanInterval
			}
			scanTicker := time.NewTicker(scanInterval)

			for {
				select {
				case <-ctx.Done():
					scanTicker.Stop()
					return ctx.Err()
				case <-scanTicker.C:
					liveCount, scanErr := processLiveResultFiles(ctx, store, processor, pushers, "periodic")
					if scanErr != nil {
						log.Printf("result-processor: periodic scan failed: %v", scanErr)
						// On error we cannot tell whether tasks are active; keep
						// current interval rather than downgrading to idle.
						break
					}
					newInterval := idleResultScanInterval
					if liveCount > 0 {
						newInterval = fastResultScanInterval
					}
					if newInterval != scanInterval {
						scanTicker.Reset(newInterval)
						scanInterval = newInterval
						log.Printf("result-processor: scan interval adjusted to %s (live tasks: %d)", scanInterval, liveCount)
					}
				case event, ok := <-events:
					if !ok {
						scanTicker.Stop()
						log.Printf("result-processor: Watch channel closed, reconnecting")
						goto reconnect
					}
					if !isResultPath(event.LogicalPath) {
						continue
					}
					var result taskdomain.TaskResult
					if err := readJSON(ctx, store, event.LogicalPath, &result); err != nil {
						log.Printf("read result %s: %v", event.LogicalPath, err)
						continue
					}
					if !pool.submit(ctx, result) {
						scanTicker.Stop()
						return ctx.Err()
					}
					// A result just arrived via watch: tasks are clearly active.
					// Arm fast scan so any sibling results missed by the watcher
					// are caught quickly.
					if scanInterval != fastResultScanInterval {
						scanTicker.Reset(fastResultScanInterval)
						scanInterval = fastResultScanInterval
					}
				}
			}
		reconnect:
		}
	})

	<-ctx.Done()
	wg.Wait()
}

func flagProvided(name string) bool {
	provided := false
	flag.Visit(func(f *flag.Flag) {
		if f.Name == name {
			provided = true
		}
	})
	return provided
}

func envBool(key string, fallback bool) (bool, error) {
	raw := strings.TrimSpace(os.Getenv(key))
	if raw == "" {
		return fallback, nil
	}
	parsed, err := strconv.ParseBool(raw)
	if err != nil {
		return false, fmt.Errorf("invalid %s value %q: %w", key, raw, err)
	}
	return parsed, nil
}

// resolveCompliancePublisherMode decides whether the compliance publisher is
// explicitly disabled. A deployment that neither configures an S3 bucket nor
// opts into disabling compliance fails closed instead of silently dropping
// audit evidence through a no-op publisher.
func resolveCompliancePublisherMode(bucket string) (bool, error) {
	disabled, err := envBool("GUARDIAN_COMPLIANCE_DISABLED", false)
	if err != nil {
		return false, err
	}
	if disabled {
		return true, nil
	}
	if strings.TrimSpace(bucket) == "" {
		return false, fmt.Errorf("compliance: ALERT no compliance publisher configured (compliance.s3Bucket is empty); set it or explicitly disable with GUARDIAN_COMPLIANCE_DISABLED=true")
	}
	return false, nil
}

// resolveComplianceFailClosed defaults to fail-closed: a delivery failure must
// surface rather than be dropped, unless the operator explicitly opts out.
func resolveComplianceFailClosed() (bool, error) {
	return envBool("GUARDIAN_COMPLIANCE_FAIL_CLOSED", true)
}

func resolveUIAuthSettings(requireFlagSet, requireFlagVal, allowLoopbackFlagSet, allowLoopbackFlagVal bool) (bool, bool, error) {
	requireUIAuth := requireFlagVal
	if !requireFlagSet {
		var err error
		requireUIAuth, err = envBool("GUARDIAN_REQUIRE_UI_AUTH", true)
		if err != nil {
			return false, false, err
		}
	}
	allowLoopbackAnonymous := allowLoopbackFlagVal
	if !allowLoopbackFlagSet {
		var err error
		allowLoopbackAnonymous, err = envBool("GUARDIAN_ALLOW_LOOPBACK_ANONYMOUS", false)
		if err != nil {
			return false, false, err
		}
	}
	return requireUIAuth, allowLoopbackAnonymous, nil
}

func resolveComplianceRetention(cfgValue string) (time.Duration, error) {
	raw := strings.TrimSpace(os.Getenv("GUARDIAN_COMPLIANCE_OBJECT_LOCK_RETENTION"))
	if raw == "" {
		raw = strings.TrimSpace(cfgValue)
	}
	if raw == "" {
		return 0, nil
	}
	d, err := time.ParseDuration(raw)
	if err != nil {
		return 0, fmt.Errorf("invalid GUARDIAN_COMPLIANCE_OBJECT_LOCK_RETENTION value %q: %w", raw, err)
	}
	if d <= 0 {
		return 0, fmt.Errorf("invalid GUARDIAN_COMPLIANCE_OBJECT_LOCK_RETENTION value %q: duration must be positive", raw)
	}
	return d, nil
}

func applyHTTPServerTimeouts(server *http.Server) {
	if server == nil {
		return
	}
	if server.ReadHeaderTimeout == 0 {
		server.ReadHeaderTimeout = 10 * time.Second
	}
	if server.ReadTimeout == 0 {
		server.ReadTimeout = 30 * time.Second
	}
	if server.WriteTimeout == 0 {
		server.WriteTimeout = 60 * time.Second
	}
	if server.IdleTimeout == 0 {
		server.IdleTimeout = 120 * time.Second
	}
}

func runHTTPServer(ctx context.Context, wg *sync.WaitGroup, server *http.Server, tlsConfig *tls.Config) {
	if server == nil {
		return
	}
	applyHTTPServerTimeouts(server)
	wg.Add(1)
	go func() {
		defer wg.Done()
		go func() {
			<-ctx.Done()
			shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			if err := server.Shutdown(shutdownCtx); err != nil && err != context.Canceled {
				log.Printf("shutdown ui server: %v", err)
			}
		}()
		listener, err := net.Listen("tcp", server.Addr)
		if err != nil {
			log.Printf("ui-server stopped: %v", err)
			return
		}
		if tlsConfig != nil {
			server.TLSConfig = tlsConfig
			listener = tls.NewListener(listener, tlsConfig)
		}
		if err := server.Serve(listener); err != nil && err != http.ErrServerClosed {
			log.Printf("ui-server stopped: %v", err)
		}
	}()
}

func pusherNames(configs []config.PusherConfig) []string {
	names := make([]string, 0, len(configs))
	for _, cfg := range configs {
		if strings.TrimSpace(cfg.Name) == "" {
			continue
		}
		names = append(names, cfg.Name)
	}
	if len(names) == 0 {
		return []string{"local"}
	}
	return names
}

func resultWatchPrefixes(pushers []string) []string {
	if len(pushers) == 0 {
		return []string{paths.QueueResultsDir("local")}
	}
	if len(pushers) > 64 {
		return []string{paths.QueueRoot()}
	}
	prefixes := make([]string, 0, len(pushers))
	for _, pusher := range pushers {
		prefixes = append(prefixes, paths.QueueResultsDir(pusher))
	}
	return prefixes
}

// processLiveResultFiles is the safety-net scan for task results that the
// watcher may have missed. It is now O(results) instead of O(partitions x
// intents): a result is "live" when the intent it names still tracks the result
// task, which is an O(1) intent-state lookup per result. Results no longer
// require walking every partition runtime in the system each tick.
func processLiveResultFiles(ctx context.Context, store guardianapi.Store, processor *results.Processor, pushers []string, reason string) (int, error) {
	live := make([]taskdomain.TaskResult, 0, 8)
	var liveMu sync.Mutex

	scanPusherResults := func(pn string) {
		entries, scanErr := store.ListDir(ctx, paths.QueueResultsDir(pn))
		if scanErr != nil {
			log.Printf("result-processor: %s scan %s: %v", reason, pn, scanErr)
			return
		}
		for _, entry := range entries {
			if entry.IsDir || !strings.HasSuffix(entry.Name, ".json") {
				continue
			}
			taskID := strings.TrimSuffix(entry.Name, ".json")
			resultPath := paths.QueueResult(pn, taskID)
			var result taskdomain.TaskResult
			if err := readJSON(ctx, store, resultPath, &result); err != nil {
				log.Printf("result-processor: %s scan read %s: %v", reason, resultPath, err)
				continue
			}
			if liveResultIntent(ctx, store, &result) {
				liveMu.Lock()
				live = append(live, result)
				liveMu.Unlock()
				continue
			}
			// Not tracked by its intent. A finished result older than a short
			// grace period can never become live again, so remove the whole
			// queue artifact set. Using the (usually 30m) control-plane stale
			// window here leaves the intent "in progress" for far too long
			// after a failed state write.
			const staleResultGrace = 2 * time.Minute
			if result.FinishedAt.IsZero() || time.Since(result.FinishedAt) > staleResultGrace {
				processor.DiscardStaleResult(ctx, pn, taskID)
				continue
			}
			// Recent result and the task file is gone: an interrupted run left
			// only the result behind.
			if _, statErr := store.Stat(ctx, paths.QueueTask(pn, taskID)); os.IsNotExist(statErr) {
				if _, delErr := store.DeletePaths(ctx, guardianapi.DeleteBatch{
					Deletes: []guardianapi.PathDelete{{LogicalPath: resultPath}},
					Context: guardianapi.MutationContext{
						PrincipalID:   "guardiand",
						Reason:        "cleanup stale result file",
						CorrelationID: taskID,
					},
				}); delErr != nil && !os.IsNotExist(delErr) {
					log.Printf("result-processor: %s cleanup stale result %s: %v", reason, resultPath, delErr)
				}
			}
		}
	}

	if len(pushers) <= 4 {
		for _, pn := range pushers {
			scanPusherResults(pn)
		}
	} else {
		workers := 32
		if len(pushers) < workers {
			workers = len(pushers)
		}
		ch := make(chan string, len(pushers))
		for _, pn := range pushers {
			ch <- pn
		}
		close(ch)
		var wg sync.WaitGroup
		wg.Add(workers)
		for i := 0; i < workers; i++ {
			go func() {
				defer wg.Done()
				for pn := range ch {
					if ctx.Err() != nil {
						return
					}
					scanPusherResults(pn)
				}
			}()
		}
		wg.Wait()
	}

	processResultsParallel(ctx, processor, live, resultProcessorWorkers)
	log.Printf("result-processor: %s scan complete (%d result(s) processed)", reason, len(live))
	return len(live), nil
}

// liveResultIntent reports whether the intent named by a result still tracks the
// result's task. This mirrors the old HasActiveTask-based "live task" set but
// without materialising every partition's runtime.
func liveResultIntent(ctx context.Context, store guardianapi.Store, result *taskdomain.TaskResult) bool {
	if result.Partition == "" || result.Intent == "" || result.TaskID == "" {
		return false
	}
	state, err := common.LoadIntentState(ctx, store, result.Partition, result.Intent)
	if err != nil || state == nil {
		return false
	}
	tracked := state.LastTaskID == result.TaskID
	if !tracked {
		for _, ct := range state.CapacityTasks {
			if ct.TaskID == result.TaskID && (ct.Pusher == "" || ct.Pusher == result.Pusher) {
				tracked = true
				break
			}
		}
	}
	if !tracked {
		return false
	}
	active, err := common.HasActiveTask(ctx, store, state)
	if err != nil {
		return false
	}
	return active
}

// resultWorkerPool applies task results concurrently while preserving per-
// partition ordering: every result for a partition maps to the same worker.
type resultWorkerPool struct {
	processor *results.Processor
	queues    []chan taskdomain.TaskResult
	wg        sync.WaitGroup
}

func newResultWorkerPool(ctx context.Context, processor *results.Processor, workers int) *resultWorkerPool {
	if workers < 1 {
		workers = 1
	}
	pool := &resultWorkerPool{processor: processor, queues: make([]chan taskdomain.TaskResult, workers)}
	for i := range pool.queues {
		queue := make(chan taskdomain.TaskResult, 64)
		pool.queues[i] = queue
		pool.wg.Add(1)
		go func() {
			defer pool.wg.Done()
			for result := range queue {
				if err := processor.ProcessResult(ctx, &result); err != nil {
					log.Printf("result-processor: process result %s: %v", result.TaskID, err)
				}
			}
		}()
	}
	return pool
}

func (p *resultWorkerPool) submit(ctx context.Context, result taskdomain.TaskResult) bool {
	select {
	case p.queues[partitionWorkerIndex(result.Partition, len(p.queues))] <- result:
		return true
	case <-ctx.Done():
		return false
	}
}

func (p *resultWorkerPool) close() {
	for _, queue := range p.queues {
		close(queue)
	}
	p.wg.Wait()
}

// processResultsParallel applies a batch of results with partition-affinity
// concurrency and waits for completion.
func processResultsParallel(ctx context.Context, processor *results.Processor, batch []taskdomain.TaskResult, workers int) {
	if len(batch) == 0 {
		return
	}
	if workers > len(batch) {
		workers = len(batch)
	}
	if workers < 1 {
		workers = 1
	}
	queues := make([]chan taskdomain.TaskResult, workers)
	for i := range queues {
		queues[i] = make(chan taskdomain.TaskResult, len(batch))
	}
	var wg sync.WaitGroup
	for i := range queues {
		wg.Add(1)
		go func(queue chan taskdomain.TaskResult) {
			defer wg.Done()
			for result := range queue {
				if err := processor.ProcessResult(ctx, &result); err != nil {
					log.Printf("result-processor: process result %s: %v", result.TaskID, err)
				}
			}
		}(queues[i])
	}
	for _, result := range batch {
		queues[partitionWorkerIndex(result.Partition, workers)] <- result
	}
	for _, queue := range queues {
		close(queue)
	}
	wg.Wait()
}

func partitionWorkerIndex(partition string, workers int) int {
	if workers <= 1 {
		return 0
	}
	h := fnv.New32a()
	_, _ = h.Write([]byte(partition))
	return int(h.Sum32() % uint32(workers))
}

func resolveHTTPBaseURL(explicit, listen string) string {
	raw := strings.TrimSpace(explicit)
	if raw == "" {
		raw = strings.TrimSpace(listen)
	}
	if raw == "" {
		return ""
	}
	if !strings.Contains(raw, "://") {
		raw = "http://" + raw
	}
	parsed, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	host := strings.TrimSpace(parsed.Hostname())
	port := strings.TrimSpace(parsed.Port())
	switch host {
	case "", "0.0.0.0", "::":
		host = "localhost"
	}
	if port != "" {
		parsed.Host = net.JoinHostPort(host, port)
	} else {
		parsed.Host = host
	}
	if parsed.Scheme == "" {
		parsed.Scheme = "http"
	}
	if parsed.Path == "/" {
		parsed.Path = ""
	} else {
		parsed.Path = strings.TrimRight(parsed.Path, "/")
	}
	parsed.RawQuery = ""
	parsed.Fragment = ""
	return strings.TrimRight(parsed.String(), "/")
}

func isResultPath(logicalPath string) bool {
	return strings.Contains(logicalPath, "/.results/") && strings.HasSuffix(logicalPath, ".json")
}

func readJSON(ctx context.Context, store guardianapi.ReadStore, logicalPath string, out any) error {
	data, err := store.ReadFile(ctx, logicalPath)
	if err != nil {
		return err
	}
	return json.Unmarshal(data, out)
}

// newObservedCollector builds the observed-intent collector when at least one
// pusher exposes an observed read API. Returns nil when disabled.
func newObservedCollector(cfg *config.Config, store guardianapi.Store, dispatch *dispatcher.Dispatcher) *observedpkg.Collector {
	intervalValue := strings.TrimSpace(cfg.Guardian.ObservedInterval)
	if intervalValue == "" {
		return nil
	}
	interval, err := time.ParseDuration(intervalValue)
	if err != nil || interval <= 0 {
		log.Fatalf("invalid guardian.observedInterval %q", intervalValue)
	}
	timeout := 30 * time.Second
	if value := strings.TrimSpace(cfg.Guardian.ObservedTimeout); value != "" {
		parsed, parseErr := time.ParseDuration(value)
		if parseErr != nil || parsed <= 0 {
			log.Fatalf("invalid guardian.observedTimeout %q", value)
		}
		timeout = parsed
	}
	endpoints, resolver := newObservedResolver(cfg, store, timeout)
	log.Printf("observed collector enabled, interval=%s (static endpoints: %d, store registry: /.registry/pushers)", interval, len(endpoints))
	return &observedpkg.Collector{
		Store:       store,
		Dispatcher:  dispatch,
		Endpoints:   endpoints,
		Resolver:    resolver,
		Interval:    interval,
		Timeout:     timeout,
		DetectDrift: cfg.Guardian.ObservedDetectDrift,
	}
}

// newObservedResolver builds the static pusher endpoints plus the store-backed
// resolver shared by the observed collector and the unmanaged-stacks service.
func newObservedResolver(cfg *config.Config, store guardianapi.Store, timeout time.Duration) (map[string]observedpkg.Endpoint, *observedpkg.RegistryResolver) {
	endpoints := map[string]observedpkg.Endpoint{}
	for _, pusher := range cfg.Pushers {
		apiURL := strings.TrimSpace(pusher.ObservedAPIURL)
		if apiURL == "" {
			continue
		}
		endpoints[pusher.Name] = observedpkg.Endpoint{
			Name:     pusher.Name,
			Provider: observedpkg.ProviderForName("", pusher.Name),
			Client:   observedpkg.NewClient(apiURL, pusher.ObservedToken(), timeout),
		}
		endpoints[pusher.Name].Client.Provider = endpoints[pusher.Name].Provider
	}
	registryStore := registry.New(store)
	resolver := &observedpkg.RegistryResolver{
		Static:   endpoints,
		Registry: registryStore,
		TTL:      30 * time.Second,
	}
	return endpoints, resolver
}

// newAlertingEvaluator builds the partition failure alerting evaluator when
// notifications are enabled and at least one webhook channel is configured.
func newAlertingEvaluator(cfg *config.Config, store guardianapi.Store, dispatch *dispatcher.Dispatcher) *alerting.Evaluator {
	notifications := cfg.Notifications
	if !notifications.Enabled {
		return nil
	}
	notifiers := map[string]notify.Notifier{}
	channelNames := make([]string, 0, len(notifications.Channels))
	for _, channel := range notifications.Channels {
		name := strings.TrimSpace(channel.Name)
		if name == "" {
			continue
		}
		channelType := strings.ToLower(strings.TrimSpace(channel.Type))
		if channelType != "" && channelType != "webhook" {
			log.Printf("alerting: channel %s has unsupported type %q (skipped)", name, channel.Type)
			continue
		}
		timeout := 10 * time.Second
		if value := strings.TrimSpace(channel.Timeout); value != "" {
			parsed, err := time.ParseDuration(value)
			if err != nil || parsed <= 0 {
				log.Fatalf("invalid notifications channel %s timeout %q", name, value)
			}
			timeout = parsed
		}
		notifiers[name] = notify.NewWebhookNotifier(name, channel.URL, channel.ChannelSecret(), timeout)
		channelNames = append(channelNames, name)
	}
	if len(notifiers) == 0 {
		log.Printf("alerting: notifications enabled but no usable channels configured")
		return nil
	}
	pollInterval := 30 * time.Second
	if value := strings.TrimSpace(notifications.PollInterval); value != "" {
		parsed, err := time.ParseDuration(value)
		if err != nil || parsed <= 0 {
			log.Fatalf("invalid notifications pollInterval %q", value)
		}
		pollInterval = parsed
	}
	cooldown := 15 * time.Minute
	if value := strings.TrimSpace(notifications.Cooldown); value != "" {
		parsed, err := time.ParseDuration(value)
		if err != nil || parsed < 0 {
			log.Fatalf("invalid notifications cooldown %q", value)
		}
		cooldown = parsed
	}
	repeatInterval := 6 * time.Hour
	if value := strings.TrimSpace(notifications.RepeatInterval); value != "" {
		parsed, err := time.ParseDuration(value)
		if err != nil || parsed < 0 {
			log.Fatalf("invalid notifications repeatInterval %q", value)
		}
		repeatInterval = parsed
	}
	rules := make([]alerting.Rule, 0, len(notifications.Rules))
	for _, rule := range notifications.Rules {
		rules = append(rules, alerting.Rule{
			Name:        rule.Name,
			Events:      append([]string(nil), rule.Events...),
			MinSeverity: notify.Severity(strings.TrimSpace(rule.MinSeverity)),
			Channels:    append([]string(nil), rule.Channels...),
		})
	}
	log.Printf("alerting: enabled with %d channel(s), interval=%s", len(notifiers), pollInterval)
	return &alerting.Evaluator{
		Store:          store,
		Dispatcher:     dispatch,
		Notifiers:      notifiers,
		Channels:       channelNames,
		Rules:          rules,
		PollInterval:   pollInterval,
		FailThreshold:  notifications.FailThreshold,
		Cooldown:       cooldown,
		RepeatInterval: repeatInterval,
	}
}
