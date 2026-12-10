package bootstrap

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"net"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"
)

// ComputeEnv builds the complete set of environment variables needed
// for template rendering. Returns an Env map suitable for envsubst.
func ComputeEnv(cfg *Config) (Env, error) {
	env := make(Env)

	// --- Secrets ---
	// Reuse the token already deployed on the cluster. Generating a fresh one
	// on every `dev deploy`/`dev init` rotates the guardian/origin token but
	// leaves the already-running storage pods on the old value, which makes
	// every MonoFS client fail with "invalid token".
	// Prefer the token already deployed on the cluster. A stale MONOFS_TOKEN
	// in the caller's environment must not silently diverge from the running
	// MonoFS router: Doctor and Guardian authenticate with the shared
	// guardian-token, so a mismatch makes every Doctor query fail with
	// "authz: invalid token".
	monofsToken := strings.TrimSpace(KubectlGetSecretData(cfg.Storage.Namespace, "monofs-secrets", "monofs-token"))
	if monofsToken == "" {
		monofsToken = strings.TrimSpace(KubectlGetSecretData(cfg.Guardian.Namespace, "guardian-secrets", "monofs-token"))
	}
	if monofsToken == "" {
		monofsToken = strings.TrimSpace(os.Getenv("MONOFS_TOKEN"))
	}
	if monofsToken == "" {
		tok, err := generateToken(32)
		if err != nil {
			return nil, fmt.Errorf("generating monofs token: %w", err)
		}
		monofsToken = tok
	}

	encKey := os.Getenv("MONOFS_ENCRYPTION_KEY")
	if encKey == "" {
		// Try to read from monofs .env file
		encKey = readMonofsEncryptionKey()
	}
	if !isValidEncryptionKey(encKey) {
		return nil, fmt.Errorf("MONOFS_ENCRYPTION_KEY is not configured; run `guardianctl setup` first or set MONOFS_ENCRYPTION_KEY")
	}

	minioAK := os.Getenv("MINIO_ACCESS_KEY")
	if minioAK == "" {
		minioAK = "minioadmin"
	}
	minioSK := os.Getenv("MINIO_SECRET_KEY")
	if minioSK == "" {
		minioSK = "minioadmin"
	}

	clientDiscoveryToken := strings.TrimSpace(os.Getenv("CLIENT_DISCOVERY_TOKEN"))
	if clientDiscoveryToken == "" {
		clientDiscoveryToken = strings.TrimSpace(KubectlGetSecretData(cfg.Guardian.Namespace, "guardian-secrets", "client-discovery-token"))
	}
	if clientDiscoveryToken == "" {
		tok, err := generateToken(32)
		if err != nil {
			return nil, fmt.Errorf("generating client discovery token: %w", err)
		}
		clientDiscoveryToken = tok
	}

	gcpReadToken := strings.TrimSpace(os.Getenv("GCP_READ_TOKEN"))
	if gcpReadToken == "" {
		gcpReadToken = strings.TrimSpace(KubectlGetSecretData(cfg.Guardian.Namespace, "guardian-secrets", "gcp-read-token"))
	}
	if gcpReadToken == "" {
		tok, err := generateToken(32)
		if err != nil {
			return nil, fmt.Errorf("generating gcp read token: %w", err)
		}
		gcpReadToken = tok
	}

	k8sReadToken := strings.TrimSpace(os.Getenv("K8S_READ_TOKEN"))
	if k8sReadToken == "" {
		k8sReadToken = strings.TrimSpace(KubectlGetSecretData(cfg.Guardian.Namespace, "guardian-secrets", "k8s-read-token"))
	}
	if k8sReadToken == "" {
		tok, err := generateToken(32)
		if err != nil {
			return nil, fmt.Errorf("generating kubernetes read token: %w", err)
		}
		k8sReadToken = tok
	}

	archiveHMACKey := strings.TrimSpace(os.Getenv("GUARDIAN_ARCHIVE_HMAC_KEY"))
	if archiveHMACKey == "" {
		archiveHMACKey = strings.TrimSpace(KubectlGetSecretData(cfg.Guardian.Namespace, "guardian-secrets", "archive-hmac-key"))
	}
	if archiveHMACKey == "" {
		tok, err := generateToken(32)
		if err != nil {
			return nil, fmt.Errorf("generating archive HMAC key: %w", err)
		}
		archiveHMACKey = tok
	}

	env["MONOFS_TOKEN_B64"] = b64(monofsToken)
	env["ARCHIVE_HMAC_KEY_B64"] = b64(archiveHMACKey)
	env["GCP_READ_TOKEN_B64"] = b64(gcpReadToken)
	env["K8S_READ_TOKEN_B64"] = b64(k8sReadToken)
	env["MONOFS_ENCRYPTION_KEY_B64"] = b64(encKey)
	pq, err := readPQSecrets()
	if err != nil {
		return nil, fmt.Errorf("read PQ secrets: %w", err)
	}
	env["STRATA_TLS_PQC"] = envOrDefault("STRATA_TLS_PQC", "preferred")
	env["MONOFS_PQ_REQUIRE_COMMIT_SIG"] = envOrDefault("MONOFS_PQ_REQUIRE_COMMIT_SIG", "false")
	env["MONOFS_PQ_KEM_KEY_B64"] = b64(string(pq.KEMKeyJSON))
	env["MONOFS_PQ_KEM_PUBLIC_B64"] = b64(string(pq.KEMPublicJSON))
	env["MONOFS_PQ_WRAPPED_DEK_B64_DATA"] = b64(string(pq.WrappedDEKB64))
	env["MONOFS_PQ_VERIFIER_B64"] = b64(string(pq.VerifierJSON))
	env["MONOFS_PQ_CLIENT_SIGNING_B64"] = b64(string(pq.SignerJSON))
	env["MONOFS_PQ_CLIENT_PUBLIC_B64"] = b64(string(pq.PublicJSON))
	env["MINIO_ACCESS_KEY_B64"] = b64(minioAK)
	env["MINIO_SECRET_KEY_B64"] = b64(minioSK)
	env["CLIENT_DISCOVERY_TOKEN_B64"] = b64(clientDiscoveryToken)
	// guardiand ships its UI/API audit trail to ClickHouse audit.events (the
	// same table doctor's /v1/audit/status and the audit anchor read). Share
	// the partition's ClickHouse password with it; empty means the clickhouse
	// partition has not been provisioned yet and audit inserts will fail until
	// the secret is populated.
	env["CLICKHOUSE_PASSWORD_B64"] = b64(readClickHousePassword())

	// --- Namespaces ---
	env["STORAGE_NAMESPACE"] = cfg.Storage.Namespace
	env["LB_NAMESPACE"] = cfg.LB.Namespace
	env["GUARDIAN_NAMESPACE"] = cfg.Guardian.Namespace

	// --- External service ---
	env["EXTERNAL_SERVICE_TYPE"] = cfg.Storage.External.ServiceType
	env["EXTERNAL_SERVICE_SPEC"] = externalServiceSpecYAML()

	// --- Storage images ---
	env["MONOFS_SERVER_IMAGE"] = cfg.Storage.Images.Server
	env["MONOFS_ROUTER_IMAGE"] = cfg.Storage.Images.Router
	env["MONOFS_FETCHER_IMAGE"] = cfg.Storage.Images.Fetcher
	env["MONOFS_SEARCH_IMAGE"] = cfg.Storage.Images.Search
	env["MONOFS_REGISTRY_IMAGE"] = cfg.Storage.Images.Registry
	env["MONOFS_LB_IMAGE"] = cfg.Storage.Images.LB
	env["MONOFS_LOGQUERY_IMAGE"] = cfg.Storage.Images.LogQuery
	env["FUSE_DEVICE_PLUGIN_IMAGE"] = cfg.Storage.Images.Fuse
	env["MINIO_IMAGE"] = cfg.Storage.Images.Minio
	env["MONOFS_IMAGE_PULL_POLICY"] = cfg.Storage.Images.PullPolicy

	// --- PVC sizes ---
	env["MINIO_PVC_SIZE"] = cfg.Storage.PVC.MinioSize
	env["FETCHER_PVC_SIZE"] = cfg.Storage.PVC.FetcherSize
	env["SEARCH_PVC_SIZE"] = cfg.Storage.PVC.SearchSize
	env["NODE_PVC_SIZE"] = cfg.Storage.PVC.NodeSize

	// --- OpenTelemetry ---
	env["MONOFS_OTEL_ENDPOINT"] = cfg.Storage.OTel.Endpoint
	env["MONOFS_OTEL_INSECURE"] = cfg.Storage.OTel.Insecure
	env["MONOFS_OTEL_SERVICE_NAME"] = cfg.Storage.OTel.ServiceName
	env["MONOFS_OTEL_METRIC_INTERVAL"] = cfg.Storage.OTel.MetricInterval
	// The LB binaries are built with otelc too. Give their bootstrap
	// deployments the same standard OTEL_* variables so auto-export points at
	// the collector instead of https://localhost:4318.
	env["LB_OTEL_HTTP_ENDPOINT"] = otelTraceHTTPEndpoint(cfg.Storage.OTel.Endpoint, cfg.Storage.OTel.Insecure)

	// MonoFS binaries are built with otelc. otelc's autoexport understands the
	// standard OTEL_* variables only, so MONOFS_OTEL_* alone leaves it pointing
	// at the default https://localhost:4318 and every auto-instrumented span is
	// dropped. Point otelc's trace exporter at the collector's OTLP/HTTP port.
	// Metrics and logs remain on the native MONOFS_OTEL_* pipeline; disabling
	// otelc's exporters for them avoids duplicate data and localhost errors.
	env["OTEL_EXPORTER_OTLP_TRACES_ENDPOINT"] = otelTraceHTTPEndpoint(cfg.Storage.OTel.Endpoint, cfg.Storage.OTel.Insecure)
	env["OTEL_METRICS_EXPORTER"] = "none"
	env["OTEL_LOGS_EXPORTER"] = "none"

	env["GUARDIAN_OTEL_ENDPOINT"] = cfg.Storage.OTel.Endpoint
	env["GUARDIAN_OTEL_INSECURE"] = cfg.Storage.OTel.Insecure
	env["GUARDIAN_OTEL_SERVICE_NAME"] = "guardian-configs.guardian.guardiand"
	env["GUARDIAN_OTEL_METRIC_INTERVAL"] = cfg.Storage.OTel.MetricInterval

	// --- Cluster ---
	env["MONOFS_CLUSTER_ID"] = cfg.Storage.ClusterID

	// --- Node addresses (internal) ---
	env["MONOFS_NODE_ADDRS"] = internalNodeAddrCSV(cfg)
	env["MONOFS_EXTERNAL_ADDRS"] = defaultExternalAddrCSV(cfg)
	env["SERVER_DIAGNOSTICS_ADDRS"] = serverDiagnosticsAddrsCSV(cfg)

	// --- Diagnostics ---
	env["SEARCH_DIAGNOSTICS_ADDR"] = cfg.Storage.SearchDiagnosticsAddr
	env["FETCHER_DIAGNOSTICS_ADDRS"] = cfg.Storage.FetcherDiagnosticsAddrs

	// --- LB-edge ---
	env["LB_BOOTSTRAP"] = lbNodeBootstrap(cfg)
	env["LB_NODE_PORTS_SPEC"] = lbNodePortsYAML(cfg)
	env["LB_NODE_CONTAINER_PORTS"] = lbNodeContainerPortsYAML(cfg)
	env["LB_USER_SERVICE_PORTS_SPEC"] = lbUserServicePortsYAML(cfg)
	env["LB_USER_SERVICE_CONTAINER_PORTS"] = lbUserServiceContainerPortsYAML(cfg)
	env["LB_KIND_NODE_PLACEMENT"] = lbKindNodePlacementYAML(cfg)
	env["LB_DYNAMIC_PORT_MIN"] = strconv.Itoa(cfg.Storage.External.LBPortMin)
	env["LB_DYNAMIC_PORT_MAX"] = strconv.Itoa(cfg.Storage.External.LBPortMax)
	env["LB_DRAIN_STORE"] = envOrDefault("LB_DRAIN_STORE", "kvs")
	// MonoFS is sharded across node-a..node-e; there is no aggregate
	// monofs-server Service in this topology. node-a is the bootstrap member
	// and forwards KVS calls to the current Raft leader.
	env["LB_KVS_ADDR"] = envOrDefault("LB_KVS_ADDR", fmt.Sprintf("node-a.%s.svc.cluster.local:9000", cfg.Storage.Namespace))
	env["LB_KVS_TOKEN"] = monofsToken
	env["LB_KVS_TOKEN_B64"] = b64(monofsToken)
	// Internal bearer token for the proxy's own registry HTTP sync. In OIDC
	// mode the public registry token stays unset so the in-cluster endpoints
	// agent can keep using the gRPC registry without a token.
	env["LB_INTERNAL_TOKEN"] = monofsToken
	env["LB_INTERNAL_TOKEN_B64"] = b64(monofsToken)
	env["LB_DRAIN_PREFIX"] = envOrDefault("LB_DRAIN_PREFIX", "/lb/operator-drains/v1")
	env["LB_DRAIN_TTL"] = envOrDefault("LB_DRAIN_TTL", "24h")
	env["LB_CONTROL_GROUPS"] = envOrDefault("LB_CONTROL_GROUPS", "platform-admins,sre,authentik Admins")
	env["LB_OIDC_ISSUER"] = envOrDefault("LB_OIDC_ISSUER", os.Getenv("MONOFS_OIDC_ISSUER"))
	env["LB_OIDC_AUDIENCE"] = envOrDefault("LB_OIDC_AUDIENCE", os.Getenv("MONOFS_OIDC_AUDIENCE"))
	env["LB_OIDC_CLIENT_ID"] = envOrDefault("LB_OIDC_CLIENT_ID", os.Getenv("MONOFS_OIDC_CLIENT_ID"))
	env["LB_OIDC_CLIENT_SECRET"] = envOrDefault("LB_OIDC_CLIENT_SECRET", os.Getenv("MONOFS_OIDC_CLIENT_SECRET"))
	env["LB_OIDC_CLIENT_SECRET_B64"] = b64(env["LB_OIDC_CLIENT_SECRET"])
	env["LB_OIDC_REDIRECT_URL"] = envOrDefault("LB_OIDC_REDIRECT_URL", "http://localhost:18081/auth/callback")
	env["LB_OIDC_AUTH_URL"] = envOrDefault("LB_OIDC_AUTH_URL", os.Getenv("MONOFS_OIDC_AUTH_URL"))
	env["LB_OIDC_TOKEN_URL"] = envOrDefault("LB_OIDC_TOKEN_URL", "")
	env["LB_OIDC_END_SESSION_URL"] = envOrDefault("LB_OIDC_END_SESSION_URL", os.Getenv("MONOFS_OIDC_END_SESSION_URL"))
	if env["LB_OIDC_ISSUER"] != "" {
		env["LB_AUTH_REQUIRE"] = envOrDefault("LB_AUTH_REQUIRE", "true")
	} else {
		env["LB_AUTH_REQUIRE"] = envOrDefault("LB_AUTH_REQUIRE", "false")
	}

	// --- MonoFS registry ---
	env["MONOFS_REGISTRY_ROUTER_ADDR"] = fmt.Sprintf("monofs-external.%s.svc.cluster.local:9090", cfg.LB.Namespace)
	env["MONOFS_REGISTRY_DEFAULT_UPSTREAM"] = cfg.Storage.Registry.DefaultUpstream
	env["MONOFS_REGISTRY_UPSTREAMS"] = cfg.Storage.Registry.Upstreams

	// --- Guardian ---
	env["GUARDIAN_IMAGE"] = cfg.Guardian.Images.Guardiand
	env["GUARDIAN_IMAGE_PULL_POLICY"] = cfg.Guardian.Images.PullPolicy
	env["GUARDIAN_PUSHER_IMAGE"] = cfg.Guardian.Images.PusherK8s
	env["GUARDIAN_PUSHER_AWS_IMAGE"] = cfg.Guardian.Images.PusherAws
	env["GUARDIAN_PUSHER_GCP_IMAGE"] = cfg.Guardian.Images.PusherGcp
	env["GUARDIAN_LB_IMAGE"] = cfg.Guardian.Images.LB
	env["GUARDIAN_MONOFS_ROUTER"] = cfg.Guardian.Monofs.Router
	env["GUARDIAN_MONOFS_CLIENT_API_ENDPOINT"] = cfg.Guardian.Monofs.Router
	env["GUARDIAN_MONOFS_USE_EXTERNAL_ADDRESSES"] = cfg.Guardian.Monofs.UseExternalAddresses
	env["GUARDIAN_MONOFS_CLIENT_USE_EXTERNAL_ADDRESSES"] = cfg.Guardian.Monofs.ClientUseExternalAddresses
	env["GUARDIAN_PUSHER_NAME"] = cfg.Guardian.Pushers.K8s.Name
	env["GUARDIAN_CLUSTER"] = cfg.Guardian.Pushers.K8s.Cluster
	env["GUARDIAN_PUSHERS"] = computeGuardianPushers(cfg)
	env["GUARDIAN_UI_PORT"] = cfg.Guardian.UIPort
	env["GUARDIAN_UI_LISTEN"] = cfg.Guardian.UIListen
	env["GUARDIAN_UI_BASE_URL"] = cfg.Guardian.UIBaseURL
	env["GUARDIAN_FLOW_METRICS_URL"] = cfg.Guardian.FlowMetricsURL
	env["GUARDIAN_FLOW_METRICS_TIMEOUT"] = cfg.Guardian.FlowMetricsTimeout
	env["GUARDIAN_REPO_IMPORT_ENABLED"] = envOrDefault("GUARDIAN_REPO_IMPORT_ENABLED", "true")
	env["GUARDIAN_REPO_IMPORT_INTERVAL"] = envOrDefault("GUARDIAN_REPO_IMPORT_INTERVAL", "30s")
	env["GUARDIAN_REPO_IMPORT_SHARDS"] = envOrDefault("GUARDIAN_REPO_IMPORT_SHARDS", "2")
	env["GUARDIAN_REPO_IMPORT_LEASE"] = envOrDefault("GUARDIAN_REPO_IMPORT_LEASE", "true")
	env["GUARDIAN_REPO_IMPORT_LEASE_NAME"] = envOrDefault("GUARDIAN_REPO_IMPORT_LEASE_NAME", "guardian-repo-import")
	env["GUARDIAN_ROLLOUT_ENABLED"] = envOrDefault("GUARDIAN_ROLLOUT_ENABLED", "false")
	env["GUARDIAN_ROLLOUT_INTERVAL"] = envOrDefault("GUARDIAN_ROLLOUT_INTERVAL", "15s")
	env["GUARDIAN_ROLLOUT_LEASE"] = envOrDefault("GUARDIAN_ROLLOUT_LEASE", "true")
	env["GUARDIAN_ROLLOUT_LEASE_NAME"] = envOrDefault("GUARDIAN_ROLLOUT_LEASE_NAME", "guardian-rollout")
	env["GUARDIAN_ROLLOUT_DOCTOR_QUERY_URL"] = envOrDefault("GUARDIAN_ROLLOUT_DOCTOR_QUERY_URL", "")
	env["GUARDIAN_ROLLOUT_API_TOKEN"] = envOrDefault("GUARDIAN_ROLLOUT_API_TOKEN", "")
	env["DOCTOR_QUERY_TOKEN"] = envOrDefault("DOCTOR_QUERY_TOKEN", "")
	env["GUARDIAN_CLIENT_DISCOVERY_TOKEN"] = clientDiscoveryToken
	env["GUARDIAN_IMAGE_BUILD_REGISTRY"] = cfg.Guardian.ImageBuild.Registry
	env["GUARDIAN_KANIKO_REGISTRY_MIRROR"] = cfg.Guardian.ImageBuild.KanikoMirror
	env["GUARDIAN_KANIKO_DOCKER_CONFIG_SECRET"] = cfg.Guardian.ImageBuild.KanikoDockerConfigSecret
	env["BUILDKITD_IMAGE"] = cfg.Guardian.ImageBuild.BuildKitImage
	env["BUILDKIT_PVC_SIZE"] = cfg.Guardian.ImageBuild.BuildKitPVCSize
	env["LOCAL_REGISTRY_PORT"] = cfg.Guardian.LocalRegistry.Port
	env["LOCAL_REGISTRY_HOST_ALIASES"] = "" // set during deploy after clusterIP is known
	env["MONOFS_WORKSPACE_STATE_DIR"] = envOrDefault("MONOFS_WORKSPACE_STATE_DIR", "")
	env["MONOFS_SOURCE_PUSH_MODE"] = envOrDefault("MONOFS_SOURCE_PUSH_MODE", "squash")
	env["MONOFS_POLICY_GATE"] = envOrDefault("MONOFS_POLICY_GATE", "false")
	env["MONOFS_POLICY_CONFIG"] = envOrDefault("MONOFS_POLICY_CONFIG", "")
	env["MONOFS_AUTO_PUSH"] = envOrDefault("MONOFS_AUTO_PUSH", "false")
	env["MONOFS_AUTO_PUSH_INTERVAL"] = envOrDefault("MONOFS_AUTO_PUSH_INTERVAL", "60s")
	env["MONOFS_AUTO_REFRESH"] = envOrDefault("MONOFS_AUTO_REFRESH", valueOrDefault(cfg.Storage.Router.AutoRefresh, "true"))
	env["MONOFS_AUTO_REFRESH_INTERVAL"] = envOrDefault("MONOFS_AUTO_REFRESH_INTERVAL", valueOrDefault(cfg.Storage.Router.AutoRefreshInterval, "1m"))
	env["MONOFS_AUTO_REFRESH_MAX_INTERVAL"] = envOrDefault("MONOFS_AUTO_REFRESH_MAX_INTERVAL", valueOrDefault(cfg.Storage.Router.AutoRefreshMaxInterval, "1h"))
	env["MONOFS_AUTO_REFRESH_CONCURRENCY"] = envOrDefault("MONOFS_AUTO_REFRESH_CONCURRENCY", valueOrDefault(cfg.Storage.Router.AutoRefreshConcurrency, "4"))
	env["MONOFS_AUTO_REFRESH_BATCH_SIZE"] = envOrDefault("MONOFS_AUTO_REFRESH_BATCH_SIZE", valueOrDefault(cfg.Storage.Router.AutoRefreshBatchSize, "32"))
	env["MONOFS_AUTO_REFRESH_SHARDS"] = envOrDefault("MONOFS_AUTO_REFRESH_SHARDS", valueOrDefault(cfg.Storage.Router.AutoRefreshShards, "2"))
	env["MONOFS_AUTO_REFRESH_STATE_DIR"] = envOrDefault("MONOFS_AUTO_REFRESH_STATE_DIR", valueOrDefault(cfg.Storage.Router.AutoRefreshStateDir, "/var/lib/monofs/repowatch"))
	env["MONOFS_AUTO_REFRESH_LEASE"] = envOrDefault("MONOFS_AUTO_REFRESH_LEASE", valueOrDefault(cfg.Storage.Router.AutoRefreshLease, "true"))
	env["MONOFS_AUTO_REFRESH_LEASE_NAME"] = envOrDefault("MONOFS_AUTO_REFRESH_LEASE_NAME", valueOrDefault(cfg.Storage.Router.AutoRefreshLeaseName, "monofs-repowatch"))
	env["MONOFS_AUTO_REFRESH_OWNER"] = envOrDefault("MONOFS_AUTO_REFRESH_OWNER", cfg.Storage.Router.AutoRefreshOwner)
	env["MONOFS_GUARDIAN_STATE_DIR"] = envOrDefault("MONOFS_GUARDIAN_STATE_DIR", ".monofs-router-state")

	// --- SSO (OIDC). Off by default; enabled by start.sh --with-dex. ---
	env["MONOFS_OIDC_ISSUER"] = envOrDefault("MONOFS_OIDC_ISSUER", "")
	env["MONOFS_OIDC_AUDIENCE"] = envOrDefault("MONOFS_OIDC_AUDIENCE", "")
	env["MONOFS_OIDC_JWKS_URL"] = envOrDefault("MONOFS_OIDC_JWKS_URL", "")
	env["MONOFS_OIDC_CLIENT_ID"] = envOrDefault("MONOFS_OIDC_CLIENT_ID", "")
	env["MONOFS_OIDC_CLIENT_SECRET"] = envOrDefault("MONOFS_OIDC_CLIENT_SECRET", "")
	env["MONOFS_OIDC_REDIRECT_URL"] = envOrDefault("MONOFS_OIDC_REDIRECT_URL", "")
	env["MONOFS_OIDC_AUTH_URL"] = envOrDefault("MONOFS_OIDC_AUTH_URL", "")
	env["MONOFS_OIDC_END_SESSION_URL"] = envOrDefault("MONOFS_OIDC_END_SESSION_URL", "")
	env["MONOFS_ROUTER_OIDC_REDIRECT_URL"] = envOrDefault("MONOFS_ROUTER_OIDC_REDIRECT_URL", "")
	env["MONOFS_ROUTER_OIDC_AUTH_URL"] = envOrDefault("MONOFS_ROUTER_OIDC_AUTH_URL", "")
	env["MONOFS_ROUTER_OIDC_END_SESSION_URL"] = envOrDefault("MONOFS_ROUTER_OIDC_END_SESSION_URL", "")
	env["GUARDIAN_REQUIRE_UI_AUTH"] = envOrDefault("GUARDIAN_REQUIRE_UI_AUTH", "false")

	// --- Repo-managed access policy (pkg/authz/policy) ---
	// Guardiand compiles the published ACL (/.access/envs/<env>.yaml) and
	// serves the compiled bundle; the router consumes it for UI/API read
	// filtering and ingest. Both sides default to the shared cluster token.
	// Observe-only unless MONOFS_ACCESS_ENFORCE / GUARDIAN_ACCESS_ENFORCE are set.
	env["MONOFS_ACCESS_POLICY_URL"] = envOrDefault("MONOFS_ACCESS_POLICY_URL", "")
	env["MONOFS_ACCESS_POLICY_FILE"] = envOrDefault("MONOFS_ACCESS_POLICY_FILE", "")
	env["MONOFS_ACCESS_POLICY_TOKEN"] = envOrDefault("MONOFS_ACCESS_POLICY_TOKEN", monofsToken)
	env["MONOFS_ACCESS_SERVE_TOKEN"] = envOrDefault("MONOFS_ACCESS_SERVE_TOKEN", monofsToken)
	env["MONOFS_ACCESS_ENFORCE"] = envOrDefault("MONOFS_ACCESS_ENFORCE", "false")
	env["GUARDIAN_ACCESS_POLICY_PATH"] = envOrDefault("GUARDIAN_ACCESS_POLICY_PATH", defaultAccessPolicyPath())
	env["GUARDIAN_ACCESS_POLICY_TOKEN"] = envOrDefault("GUARDIAN_ACCESS_POLICY_TOKEN", monofsToken)
	env["GUARDIAN_ACCESS_ENFORCE"] = envOrDefault("GUARDIAN_ACCESS_ENFORCE", "false")
	env["GUARDIAN_ACCESS_INTERVAL"] = envOrDefault("GUARDIAN_ACCESS_INTERVAL", "30s")
	if env["GUARDIAN_ACCESS_POLICY_PATH"] == "" {
		fmt.Fprintf(os.Stderr, "  WARNING: GUARDIAN_ACCESS_POLICY_PATH is empty; the Guardian access policy\n"+
			"           endpoint stays disabled and policy consumers (doctor, monofs routers)\n"+
			"           fail closed. Export it (for example /.access/envs/dev.yaml) or add\n"+
			"           access/envs/dev.yaml to the repository.\n")
	}

	// --- SSO warning ---
	if env["MONOFS_OIDC_ISSUER"] == "" {
		fmt.Fprintf(os.Stderr, "  WARNING: SSO authentication is not configured (MONOFS_OIDC_ISSUER is empty).\n"+
			"           The UI and API will be accessible without authentication.\n"+
			"           Run start.sh --with-dex or --with-authentik to enable SSO.\n\n")
	}
	env["MONOFS_SESSION_DIR"] = "/var/lib/monofs/sessions"

	// --- AWS pusher ---
	env["GUARDIAN_AWS_ACCOUNT"] = cfg.Guardian.Pushers.AWS.Account
	env["GUARDIAN_AWS_REGION"] = cfg.Guardian.Pushers.AWS.Region
	env["GUARDIAN_AWS_PUSHER_NAME"] = awsPusherName(cfg)
	env["GUARDIAN_AWS_ASSUME_ROLE_NAME"] = cfg.Guardian.Pushers.AWS.AssumeRoleName

	// --- GCP pusher ---
	env["GUARDIAN_GCP_PROJECT"] = cfg.Guardian.Pushers.GCP.Project
	env["GUARDIAN_GCP_REGION"] = cfg.Guardian.Pushers.GCP.Region
	env["GUARDIAN_GCP_STATE_BUCKET"] = cfg.Guardian.Pushers.GCP.StateBucket
	env["GUARDIAN_GCP_KMS_KEY"] = cfg.Guardian.Pushers.GCP.KMSKey
	env["GUARDIAN_GCPREAD_ADDR"] = cfg.Guardian.Pushers.GCP.ReadAddr
	env["GUARDIAN_GCP_PUSHER_NAME"] = gcpPusherName(cfg)
	env["GUARDIAN_GCPREAD_TOKEN"] = gcpReadToken

	// --- Kubernetes pusher read API ---
	env["GUARDIAN_K8SREAD_ADDR"] = envOrDefault("GUARDIAN_K8SREAD_ADDR", "0.0.0.0:19092")
	env["GUARDIAN_K8SREAD_TOKEN"] = k8sReadToken

	return env, nil
}

// ComputeNodeEnv computes the additional env vars for a specific node suffix.
func ComputeNodeEnv(cfg *Config, suffix string) Env {
	env := Env{
		"SUFFIX":             suffix,
		"NODE_NAME":          nodeName(suffix),
		"NODE_EXTERNAL_PORT": nodeExternalPort(cfg, suffix),
		"KVS_EXTRA_ARGS":     kvsExtraArgs(cfg, suffix),
	}
	return env
}

// ComputeRouterEnv computes the additional env vars for a specific router suffix.
func ComputeRouterEnv(cfg *Config, suffix string, externalAddrCSV string) Env {
	if externalAddrCSV == "" {
		externalAddrCSV = defaultExternalAddrCSV(cfg)
	}
	routerNameVal := routerName(suffix)
	shardIndex := 0
	for i, candidate := range cfg.Storage.RouterSuffixes {
		if candidate == suffix {
			shardIndex = i
			break
		}
	}
	return Env{
		"SUFFIX":                    suffix,
		"ROUTER_NAME":               routerNameVal,
		"ROUTER_PEER_NAME":          routerPeerName(suffix),
		"MONOFS_CLUSTER_ID":         cfg.Storage.ClusterID,
		"MONOFS_NODE_ADDRS":         internalNodeAddrCSV(cfg),
		"MONOFS_EXTERNAL_ADDRS":     externalAddrCSV,
		"MONOFS_AUTO_REFRESH_SHARD": strconv.Itoa(shardIndex),
	}
}

// --- Helper functions (mirror Python logic) ---

func b64(s string) string {
	return base64.StdEncoding.EncodeToString([]byte(s))
}

func envOrDefault(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func valueOrDefault(value, fallback string) string {
	if strings.TrimSpace(value) != "" {
		return value
	}
	return fallback
}

func generateToken(bytes int) (string, error) {
	b := make([]byte, bytes)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

func readMonofsEncryptionKey() string {
	// Try MONOFS_REPO_DIR/.env then ../monofs/.env
	monofsDir := os.Getenv("MONOFS_REPO_DIR")
	if monofsDir == "" {
		monofsDir = filepath.Join(findRoot(), "..", "monofs")
	}
	data, err := os.ReadFile(filepath.Join(monofsDir, ".env"))
	if err != nil {
		return ""
	}
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "MONOFS_ENCRYPTION_KEY=") {
			return strings.TrimPrefix(line, "MONOFS_ENCRYPTION_KEY=")
		}
	}
	return ""
}

func isValidEncryptionKey(key string) bool {
	if len(key) != 64 {
		return false
	}
	_, err := hex.DecodeString(key)
	return err == nil
}

func externalServiceSpecYAML() string {
	ips := configuredExternalServiceIPs()
	if len(ips) == 0 {
		return ""
	}
	var lines []string
	lines = append(lines, "\n  externalIPs:")
	for _, ip := range ips {
		lines = append(lines, fmt.Sprintf("    - %s", ip))
	}
	return strings.Join(lines, "\n")
}

func configuredExternalServiceIPs() []string {
	raw := os.Getenv("EXTERNAL_SERVICE_IPS")
	if raw == "" {
		raw = os.Getenv("EXTERNAL_SERVICE_IP")
	}
	if raw == "" {
		return nil
	}
	parts := strings.Split(raw, ",")
	var result []string
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p != "" {
			result = append(result, p)
		}
	}
	return result
}

func internalNodeAddrCSV(cfg *Config) string {
	var parts []string
	for _, name := range cfg.Storage.NodeNames {
		parts = append(parts, fmt.Sprintf("%s=%s.%s.svc.cluster.local:9000", name, name, cfg.Storage.Namespace))
	}
	return strings.Join(parts, ",")
}

func defaultExternalAddrCSV(cfg *Config) string {
	var parts []string
	for _, name := range cfg.Storage.NodeNames {
		port := nodeExternalPort(cfg, name)
		addr := defaultExternalAddr(cfg, name, port)
		parts = append(parts, fmt.Sprintf("%s=%s", name, addr))
	}
	return strings.Join(parts, ",")
}

func defaultExternalAddr(cfg *Config, name, port string) string {
	if cfg.Storage.External.AddressTemplate != "" {
		addr := cfg.Storage.External.AddressTemplate
		addr = strings.ReplaceAll(addr, "{name}", name)
		addr = strings.ReplaceAll(addr, "{namespace}", cfg.Storage.Namespace)
		addr = strings.ReplaceAll(addr, "{port}", port)
		return addr
	}
	return fmt.Sprintf("%s-external.%s.svc.cluster.local:%s", name, cfg.Storage.Namespace, port)
}

func serverDiagnosticsAddrsCSV(cfg *Config) string {
	var parts []string
	for _, name := range cfg.Storage.NodeNames {
		parts = append(parts, fmt.Sprintf("%s=%s:9100", name, name))
	}
	return strings.Join(parts, ",")
}

func nodeName(suffix string) string {
	if strings.HasPrefix(suffix, "node-") {
		return suffix
	}
	return "node-" + suffix
}

func nodeExternalPort(cfg *Config, name string) string {
	n := nodeName(name)
	if port, ok := cfg.Storage.NodeExternalPorts[n]; ok {
		return port
	}
	return "9000"
}

// lbNodeBootstrap builds the LB_BOOTSTRAP entries for node external port -> internal ClusterIP routing.
func lbNodeBootstrap(cfg *Config) string {
	var entries []string
	for _, name := range cfg.Storage.NodeNames {
		port := nodeExternalPort(cfg, name)
		internal := fmt.Sprintf("%s.%s.svc.cluster.local:9000", name, cfg.Storage.Namespace)
		entry := fmt.Sprintf("%s@grpc%s:%s=%s", name, "[MonoFS "+name+" gRPC]", port, internal)
		entries = append(entries, entry)
	}
	// Also add the static service entries for monofs HTTP/GRPC + guardian UI
	monofsGrpc := fmt.Sprintf("monofs-grpc@grpc[MonoFS gRPC API]:9090=router-a.%s.svc.cluster.local:9090,router-b.%s.svc.cluster.local:9090",
		cfg.Storage.Namespace, cfg.Storage.Namespace)
	monofsHTTP := fmt.Sprintf("monofs-http@http[MonoFS HTTP UI]:8080=router-a.%s.svc.cluster.local:8080,router-b.%s.svc.cluster.local:8080",
		cfg.Storage.Namespace, cfg.Storage.Namespace)
	guardianUI := fmt.Sprintf("guardian-ui@http[Guardian UI]:8090=guardian-ui.%s.svc.cluster.local:%s",
		cfg.Guardian.Namespace, cfg.Guardian.UIPort)
	registry := fmt.Sprintf("registry@http[Registry]:5000=%s.%s.svc.cluster.local:5000",
		cfg.Guardian.LocalRegistry.Name, cfg.Guardian.LocalRegistry.Namespace)

	return monofsGrpc + ";" + monofsHTTP + ";" + guardianUI + ";" + registry + ";" + strings.Join(entries, ";")
}

func lbNodePortsYAML(cfg *Config) string {
	var lines []string
	for _, name := range cfg.Storage.NodeNames {
		port := nodeExternalPort(cfg, name)
		lines = append(lines, fmt.Sprintf("    - name: %s-grpc\n      port: %s\n      targetPort: %s", name, port, port))
	}
	return strings.Join(lines, "\n")
}

func lbNodeContainerPortsYAML(cfg *Config) string {
	var lines []string
	for _, name := range cfg.Storage.NodeNames {
		port := nodeExternalPort(cfg, name)
		lines = append(lines, fmt.Sprintf("            - containerPort: %s", port))
	}
	return strings.Join(lines, "\n")
}

func lbUserServicePortsYAML(cfg *Config) string {
	var lines []string
	for _, port := range cfg.Storage.UserServicePorts {
		lines = append(lines, fmt.Sprintf("    - name: user-svc-%d\n      port: %d\n      targetPort: %d", port, port, port))
	}
	return strings.Join(lines, "\n")
}

func lbUserServiceContainerPortsYAML(cfg *Config) string {
	var lines []string
	for _, port := range cfg.Storage.UserServicePorts {
		lines = append(lines, fmt.Sprintf("            - containerPort: %d", port))
	}
	return strings.Join(lines, "\n")
}

func lbKindNodePlacementYAML(cfg *Config) string {
	if !cfg.LB.PinToControlPlane {
		return ""
	}
	return `
      nodeSelector:
        node-role.kubernetes.io/control-plane: ""
      tolerations:
        - key: node-role.kubernetes.io/control-plane
          operator: Exists
          effect: NoSchedule`
}

func kvsExtraArgs(cfg *Config, suffix string) string {
	n := nodeName(suffix)
	allNodes := cfg.Storage.NodeNames
	var lines []string
	if n == "node-a" {
		lines = append(lines, "            - --kvs-bootstrap")
	}
	for _, peer := range allNodes {
		if peer != n {
			lines = append(lines, fmt.Sprintf("            - --kvs-peer=%s,%s:9000,%s:7000", peer, peer, peer))
		}
	}
	if len(lines) > 0 {
		return strings.Join(lines, "\n") + "\n"
	}
	return ""
}

func routerName(suffix string) string {
	return "router-" + suffix
}

func routerPeerName(suffix string) string {
	if suffix == "a" {
		return routerName("b")
	}
	return routerName("a")
}

func gcpPusherName(cfg *Config) string {
	if cfg.Guardian.Pushers.GCP.Project != "" {
		return "gcp-" + cfg.Guardian.Pushers.GCP.Project
	}
	return ""
}

func awsPusherName(cfg *Config) string {
	if cfg.Guardian.Pushers.AWS.Account != "" {
		return "aws-" + cfg.Guardian.Pushers.AWS.Account
	}
	return ""
}

func computeGuardianPushers(cfg *Config) string {
	parts := []string{
		fmt.Sprintf("%s:/.queues/%s", cfg.Guardian.Pushers.K8s.Name, cfg.Guardian.Pushers.K8s.Name),
		fmt.Sprintf("%s:/.queues/%s", cfg.Guardian.Pushers.Docker.Name, cfg.Guardian.Pushers.Docker.Name),
	}
	if cfg.Guardian.Pushers.AWS.Enabled && cfg.Guardian.Pushers.AWS.Account != "" {
		name := awsPusherName(cfg)
		parts = append(parts, fmt.Sprintf("%s:/.queues/%s", name, name))
	}
	if cfg.Guardian.Pushers.GCP.Enabled && cfg.Guardian.Pushers.GCP.Project != "" {
		name := gcpPusherName(cfg)
		parts = append(parts, fmt.Sprintf("%s:/.queues/%s", name, name))
	}
	return strings.Join(parts, ",")
}

// --- kubectl helpers ---

func kubectlQuery(args ...string) string {
	cmd := exec.Command("kubectl", args...)
	out, err := cmd.Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

// ServiceExternalEndpoint resolves the externally reachable endpoint for a service.
func ServiceExternalEndpoint(namespace, serviceName, portName, servicePort string) string {
	// Check externalIPs first
	host := kubectlQuery("-n", namespace, "get", "service", serviceName, "-o", "jsonpath={.spec.externalIPs[0]}")
	if host != "" {
		return fmt.Sprintf("%s:%s", host, servicePort)
	}
	host = kubectlQuery("-n", namespace, "get", "service", serviceName, "-o", "jsonpath={.spec.loadBalancerIP}")
	if host != "" {
		return fmt.Sprintf("%s:%s", host, servicePort)
	}

	svcType := kubectlQuery("-n", namespace, "get", "service", serviceName, "-o", "jsonpath={.spec.type}")
	if svcType == "LoadBalancer" {
		host = kubectlQuery("-n", namespace, "get", "service", serviceName, "-o", "jsonpath={.status.loadBalancer.ingress[0].hostname}")
		if host == "" {
			host = kubectlQuery("-n", namespace, "get", "service", serviceName, "-o", "jsonpath={.status.loadBalancer.ingress[0].ip}")
		}
		if isDockerInternalIP(host) {
			host = "127.0.0.1"
		}
		if host != "" {
			return fmt.Sprintf("%s:%s", host, servicePort)
		}
		// Fall back to NodePort
		nodeHost := firstNodeAddress()
		nodePort := kubectlQuery("-n", namespace, "get", "service", serviceName, fmt.Sprintf("jsonpath={.spec.ports[?(@.name=='%s')].nodePort}", portName))
		if nodeHost != "" && nodePort != "" {
			return fmt.Sprintf("%s:%s", nodeHost, nodePort)
		}
		return ""
	}
	if svcType == "NodePort" {
		nodeHost := firstNodeAddress()
		nodePort := kubectlQuery("-n", namespace, "get", "service", serviceName, fmt.Sprintf("jsonpath={.spec.ports[?(@.name=='%s')].nodePort}", portName))
		if nodeHost != "" && nodePort != "" {
			return fmt.Sprintf("%s:%s", nodeHost, nodePort)
		}
		return ""
	}
	return ""
}

func isDockerInternalIP(host string) bool {
	if strings.HasPrefix(host, "192.168.") {
		return true
	}
	if ip := net.ParseIP(host); ip != nil && ip.To4() != nil {
		parts := strings.Split(host, ".")
		if len(parts) == 4 {
			second, _ := strconv.Atoi(parts[1])
			return second >= 16 && second <= 31
		}
	}
	return false
}

func firstNodeAddress() string {
	addr := kubectlQuery("get", "nodes", "-o", "jsonpath={.items[0].status.addresses[?(@.type=='ExternalIP')].address}")
	if addr != "" {
		return addr
	}
	return kubectlQuery("get", "nodes", "-o", "jsonpath={.items[0].status.addresses[?(@.type=='InternalIP')].address}")
}

// LbEdgeEndpoint returns the external endpoint for the lb-edge service.
func LbEdgeEndpoint(namespace, portName, servicePort string) string {
	ips := configuredExternalServiceIPs()
	if len(ips) > 0 {
		return fmt.Sprintf("%s:%s", ips[0], servicePort)
	}
	return ServiceExternalEndpoint(namespace, "monofs-external", portName, servicePort)
}

// PartitionIntentPath helper for stamping URLs into partition YAMLs.
type PartitionIntentPath struct {
	Path string
}

// SetEnvInIntent sets an env var value in a YAML intent file's env list.
func SetEnvInIntent(path string, envName, value string) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}

	var docs []map[string]interface{}
	single := false
	// Try single document first — yaml.v3 will decode a bare mapping into a slice,
	// so we check for the list indicator instead.
	trimmed := strings.TrimLeft(string(data), " \t\r\n")
	if strings.HasPrefix(trimmed, "-") {
		if err := yaml.Unmarshal(data, &docs); err != nil {
			return fmt.Errorf("parsing %s: %w", path, err)
		}
	} else {
		var doc map[string]interface{}
		if err := yaml.Unmarshal(data, &doc); err != nil {
			return fmt.Errorf("parsing %s: %w", path, err)
		}
		docs = []map[string]interface{}{doc}
		single = true
	}

	changed := false
	for _, doc := range docs {
		if walkAndSetEnv(doc, envName, value) {
			changed = true
		}
		if walkAndSetDictEnv(doc, envName, value) {
			changed = true
		}
	}

	if !changed {
		return nil
	}

	var out []byte
	if single {
		out, err = yaml.Marshal(docs[0])
	} else {
		out, err = yaml.Marshal(docs)
	}
	if err != nil {
		return err
	}
	return os.WriteFile(path, out, 0644)
}

func walkAndSetEnv(node interface{}, envName, value string) bool {
	m, ok := node.(map[string]interface{})
	if !ok {
		return false
	}
	changed := false
	for k, v := range m {
		if k == "env" {
			if envList, ok := v.([]interface{}); ok {
				for _, e := range envList {
					if em, ok := e.(map[string]interface{}); ok {
						if em["name"] == envName {
							em["value"] = value
							changed = true
						}
					}
				}
			}
		}
		if child, ok := v.(map[string]interface{}); ok {
			if walkAndSetEnv(child, envName, value) {
				changed = true
			}
		}
		if childList, ok := v.([]interface{}); ok {
			for _, item := range childList {
				if walkAndSetEnv(item, envName, value) {
					changed = true
				}
			}
		}
	}
	return changed
}

func walkAndSetDictEnv(node interface{}, envName, value string) bool {
	m, ok := node.(map[string]interface{})
	if !ok {
		return false
	}
	changed := false
	for k, v := range m {
		if k == "env" {
			if envMap, ok := v.(map[string]interface{}); ok {
				if _, exists := envMap[envName]; exists {
					envMap[envName] = value
					changed = true
				}
			}
		}
		if child, ok := v.(map[string]interface{}); ok {
			if walkAndSetDictEnv(child, envName, value) {
				changed = true
			}
		}
		if childList, ok := v.([]interface{}); ok {
			for _, item := range childList {
				if walkAndSetDictEnv(item, envName, value) {
					changed = true
				}
			}
		}
	}
	return changed
}

// SetTopLevelKey sets a top-level key in a YAML config file.
func SetTopLevelKey(path, key, value string) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}

	var doc map[string]interface{}
	if err := yaml.Unmarshal(data, &doc); err != nil {
		return fmt.Errorf("parsing %s: %w", path, err)
	}

	if doc == nil {
		doc = make(map[string]interface{})
	}
	doc[key] = value

	out, err := yaml.Marshal(doc)
	if err != nil {
		return err
	}
	return os.WriteFile(path, out, 0644)
}

// GenerateEncryptionKey generates a new 64-char hex encryption key.
func GenerateEncryptionKey() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("generate encryption key: %w", err)
	}
	return hex.EncodeToString(b), nil
}

// PersistentKeyPath returns the path to the persistent encryption key file
// stored in ~/.strata/encryption-key so it survives cluster rebuilds.
func PersistentKeyPath() string {
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".strata", "encryption-key")
}

// LoadOrGenerateEncryptionKey loads the encryption key from the persistent
// path (~/.strata/encryption-key). If the file does not exist, a new key is
// generated and saved there. The key is always written to ../monofs/.env.
func LoadOrGenerateEncryptionKey() (string, error) {
	keyPath := PersistentKeyPath()

	if data, err := os.ReadFile(keyPath); err == nil {
		key := strings.TrimSpace(string(data))
		if len(key) == 64 {
			return key, nil
		}
	}

	key, err := GenerateEncryptionKey()
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(filepath.Dir(keyPath), 0700); err != nil {
		return "", fmt.Errorf("create persistent key dir: %w", err)
	}
	if err := os.WriteFile(keyPath, []byte(key+"\n"), 0600); err != nil {
		return "", fmt.Errorf("write persistent key: %w", err)
	}
	return key, nil
}

// sharedSecretsDir returns <strata>/stratatools/partitions/shared/secrets.
// findRoot may already point at the stratatools directory (for example when
// guardianctl runs from guardian/ in the strata monorepo), so only append
// "stratatools" when the root does not already contain partitions/shared.
// Otherwise the writer and "release run --partition shared" disagree and the
// published shared secret stays stale.
func sharedSecretsDir() string {
	if dir := strings.TrimSpace(os.Getenv("STRATA_SHARED_SECRETS_DIR")); dir != "" {
		return dir
	}
	root := findRoot()
	if _, err := os.Stat(filepath.Join(root, "partitions", "shared")); err == nil {
		return filepath.Join(root, "partitions", "shared", "secrets")
	}
	return filepath.Join(root, "stratatools", "partitions", "shared", "secrets")
}

// readClickHousePassword returns the shared ClickHouse password written by the
// clickhouse/shared partition release. An explicit CLICKHOUSE_PASSWORD wins.
func readClickHousePassword() string {
	if v := strings.TrimSpace(os.Getenv("CLICKHOUSE_PASSWORD")); v != "" {
		return v
	}
	data, err := os.ReadFile(filepath.Join(sharedSecretsDir(), "clickhouse-password"))
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(data))
}

// defaultAccessPolicyPath enables the repo-managed ACL when the local access
// overlay exists. start.sh exports this for dev init; defaulting it here keeps
// a bare `guardianctl dev deploy` from silently disabling the policy, which
// makes doctor and the MonoFS routers fail closed.
func defaultAccessPolicyPath() string {
	root := findRoot()
	candidates := []string{
		filepath.Join(root, "access", "envs", "dev.yaml"),
		filepath.Join(filepath.Dir(root), "access", "envs", "dev.yaml"),
	}
	for _, candidate := range candidates {
		if _, err := os.Stat(candidate); err == nil {
			return "/.access/envs/dev.yaml"
		}
	}
	return ""
}

func WriteSharedPartitionSecrets(key, token string) error {
	dir := sharedSecretsDir()
	if err := os.MkdirAll(dir, 0755); err != nil {
		return fmt.Errorf("create shared secrets dir: %w", err)
	}
	if key != "" {
		if err := os.WriteFile(filepath.Join(dir, "encryption-key"), []byte(key+"\n"), 0644); err != nil {
			return fmt.Errorf("write shared encryption-key: %w", err)
		}
		if _, err := EnsurePQSecrets(key); err != nil {
			return fmt.Errorf("write shared PQ secrets: %w", err)
		}
	}
	if token != "" {
		if err := os.WriteFile(filepath.Join(dir, "guardian-token"), []byte(token+"\n"), 0644); err != nil {
			return fmt.Errorf("write shared guardian-token: %w", err)
		}
	}

	// The Doctor L2 prefetch cache runs on Guardian-managed Valkey. Keep the
	// password in the shared secret bundle so `release run --partition shared`
	// publishes it automatically and the Doctor intent can resolve it.
	valkeyPath := filepath.Join(dir, "valkey-password")
	valkey := strings.TrimSpace(os.Getenv("VALKEY_PASSWORD"))
	if valkey == "" {
		if data, err := os.ReadFile(valkeyPath); err == nil {
			valkey = strings.TrimSpace(string(data))
		}
	}
	if valkey == "" {
		generated, err := generateToken(24)
		if err != nil {
			return fmt.Errorf("generate shared valkey-password: %w", err)
		}
		valkey = generated
	}
	if err := os.WriteFile(valkeyPath, []byte(valkey+"\n"), 0600); err != nil {
		return fmt.Errorf("write shared valkey-password: %w", err)
	}
	return nil
}

// otelTraceHTTPEndpoint converts the gRPC OTLP endpoint used by the native
// MonoFS telemetry (host:4317) into the OTLP/HTTP traces endpoint understood
// by otelc's autoexport (http://host:4318/v1/traces).
func otelTraceHTTPEndpoint(endpoint, insecure string) string {
	endpoint = strings.TrimSpace(endpoint)
	if endpoint == "" {
		return ""
	}

	scheme := "https"
	if strings.EqualFold(strings.TrimSpace(insecure), "true") {
		scheme = "http"
	}

	hostPort := endpoint
	if parsed, err := url.Parse(endpoint); err == nil && (parsed.Scheme == "http" || parsed.Scheme == "https") {
		scheme = parsed.Scheme
		hostPort = parsed.Host
		if strings.HasSuffix(strings.TrimSpace(parsed.Path), "/v1/traces") {
			return parsed.String()
		}
	}

	if host, port, err := net.SplitHostPort(hostPort); err == nil {
		if port == "4317" {
			port = "4318"
		}
		return fmt.Sprintf("%s://%s/v1/traces", scheme, net.JoinHostPort(host, port))
	}
	return fmt.Sprintf("%s://%s:4318/v1/traces", scheme, strings.TrimSuffix(hostPort, "/"))
}

// WriteMonofsEnv writes an encryption key to ../monofs/.env.
func WriteMonofsEnv(key string) error {
	monofsDir := os.Getenv("MONOFS_REPO_DIR")
	if monofsDir == "" {
		monofsDir = filepath.Join(findRoot(), "..", "monofs")
	}
	if err := os.MkdirAll(monofsDir, 0755); err != nil {
		return err
	}
	content := fmt.Sprintf("MONOFS_ENCRYPTION_KEY=%s\n", key)
	return os.WriteFile(filepath.Join(monofsDir, ".env"), []byte(content), 0644)
}

// KubectlGetServiceIP returns the cluster IP of a service.
func KubectlGetServiceIP(namespace, name string) string {
	return kubectlQuery("-n", namespace, "get", "svc", name, "-o", "jsonpath={.spec.clusterIP}")
}

// KubectlGetSecretData decodes a base64-encoded secret data key.
func KubectlGetSecretData(namespace, secretName, key string) string {
	encoded := kubectlQuery("-n", namespace, "get", "secret", secretName, fmt.Sprintf("-o=jsonpath={.data.%s}", key))
	if encoded == "" {
		return ""
	}
	decoded, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		return ""
	}
	return string(decoded)
}

func ComputeLocalRegistryHostAliases(cfg *Config) string {
	clusterIP := KubectlGetServiceIP(cfg.Guardian.LocalRegistry.Namespace, cfg.Guardian.LocalRegistry.Name)
	if clusterIP == "" {
		return ""
	}
	host := strings.SplitN(cfg.Guardian.LocalRegistry.Host, ":", 2)[0]
	return fmt.Sprintf("      hostAliases:\n        - ip: %q\n          hostnames:\n            - %q\n", clusterIP, host)
}
