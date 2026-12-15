package config

import (
	"os"
	"strings"

	"gopkg.in/yaml.v3"
)

type Config struct {
	MonoFS        MonoFSConfig        `yaml:"monofs"`
	KVS           KVSConfig           `yaml:"kvs"`
	Guardian      GuardianConfig      `yaml:"guardian"`
	Compliance    ComplianceConfig    `yaml:"compliance"`
	Pushers       []PusherConfig      `yaml:"pushers"`
	Notifications NotificationsConfig `yaml:"notifications"`
}

// NotificationsConfig configures partition failure alerting.
type NotificationsConfig struct {
	Enabled        bool                  `yaml:"enabled"`
	PollInterval   string                `yaml:"pollInterval"`
	FailThreshold  int                   `yaml:"failThreshold"`
	Cooldown       string                `yaml:"cooldown"`
	RepeatInterval string                `yaml:"repeatInterval"`
	Channels       []NotificationChannel `yaml:"channels"`
	Rules          []NotificationRule    `yaml:"rules"`
}

// NotificationChannel describes one delivery target.
type NotificationChannel struct {
	Name           string `yaml:"name"`
	Type           string `yaml:"type"`
	URL            string `yaml:"url"`
	Secret         string `yaml:"secret"`
	SecretEnv      string `yaml:"secretEnv"`
	Timeout        string `yaml:"timeout"`
	Cooldown       string `yaml:"cooldown"`
	RepeatInterval string `yaml:"repeatInterval"`
}

// NotificationRule selects which events a channel receives.
type NotificationRule struct {
	Name        string   `yaml:"name"`
	Events      []string `yaml:"events"`
	MinSeverity string   `yaml:"minSeverity"`
	Channels    []string `yaml:"channels"`
}

// ChannelSecret resolves the channel signing secret.
func (c NotificationChannel) ChannelSecret() string {
	if secret := strings.TrimSpace(c.Secret); secret != "" {
		return secret
	}
	if env := strings.TrimSpace(c.SecretEnv); env != "" {
		return strings.TrimSpace(os.Getenv(env))
	}
	return ""
}

type MonoFSConfig struct {
	MountPath                  string `yaml:"mountPath"`
	APIEndpoint                string `yaml:"apiEndpoint"`
	ClientAPIEndpoint          string `yaml:"clientApiEndpoint"`
	Token                      string `yaml:"token"`
	PrincipalID                string `yaml:"principalID"`
	UseExternalAddresses       bool   `yaml:"useExternalAddresses"`
	ClientUseExternalAddresses *bool  `yaml:"clientUseExternalAddresses"`
}

func (c MonoFSConfig) DiscoveryUseExternalAddresses() bool {
	if c.ClientUseExternalAddresses != nil {
		return *c.ClientUseExternalAddresses
	}
	return c.UseExternalAddresses
}

type KVSConfig struct {
	APIEndpoint string `yaml:"apiEndpoint"`
}

type GuardianConfig struct {
	PrincipalID          string `yaml:"principalID"`
	ReconcileInterval    string `yaml:"reconcileInterval"`
	DebounceMs           int    `yaml:"debounceMs"`
	UIListenAddress      string `yaml:"uiListenAddress"`
	UIBaseURL            string `yaml:"uiBaseURL"`
	ClientDiscoveryToken string `yaml:"clientDiscoveryToken"`
	StaleTaskAfter       string `yaml:"staleTaskAfter"`
	EnableFlowTopology   bool   `yaml:"enableFlowTopology"`
	FlowMetricsURL       string `yaml:"flowMetricsURL"`
	FlowMetricsTimeout   string `yaml:"flowMetricsTimeout"`
	// ObservedInterval controls how often the observed collector polls pusher
	// observed APIs for report-only AWS intents. Empty disables the collector.
	ObservedInterval string `yaml:"observedInterval"`
	// OnboardInterval controls how often the onboarding controller pulls
	// customer stack descriptors from registered pushers. Empty disables it.
	OnboardInterval string `yaml:"onboardInterval"`
	ObservedTimeout string `yaml:"observedTimeout"`
	// ObservedDetectDrift runs CloudFormation drift detection on each observed
	// pass (billable API calls, slower). Without it only DescribeStacks state
	// is collected and out-of-band resource changes are not reported.
	ObservedDetectDrift bool `yaml:"observedDetectDrift"`
	// AutoDeployOnIngest reconciles every partition bound to a repo right after
	// that repo is ingested (UI or CLI), so a merge deploys without a manual
	// reconcile. Defaults to true; set false for manual-approval workflows.
	AutoDeployOnIngest bool `yaml:"autoDeployOnIngest"`
	// RepoImportEnabled runs a level-triggered loop that imports changed
	// guardian/partitions/** bundles from repo sources already ingested into
	// MonoFS. It closes the push -> MonoFS -> Guardian deploy loop.
	RepoImportEnabled bool `yaml:"repoImportEnabled"`
	// RepoImportInterval is how often the repo import loop scans the store.
	RepoImportInterval string `yaml:"repoImportInterval"`
	// RepoImportShards splits repo imports across workers by repo name.
	RepoImportShards int `yaml:"repoImportShards"`
	// RepoImportLease enables Kubernetes Lease leader election per shard.
	RepoImportLease bool `yaml:"repoImportLease"`
	// RepoImportLeaseName is the Lease name prefix.
	RepoImportLeaseName string `yaml:"repoImportLeaseName"`
	// TaskArchiveRetention is the number of task specs kept per partition.
	// Zero keeps every spec (subject to TaskArchiveMaxAge).
	TaskArchiveRetention int `yaml:"taskArchiveRetention"`
	// TaskArchiveMaxAge is a Go duration such as "720h". Zero disables age-based
	// pruning.
	TaskArchiveMaxAge string `yaml:"taskArchiveMaxAge"`
	// ReconcileParallelism caps how many partitions may reconcile at the same
	// time. Zero keeps the CPU-derived default (GOMAXPROCS*4, clamped to
	// [4,128]). Tune this down on large clusters to avoid a store/pusher burst.
	ReconcileParallelism int `yaml:"reconcileParallelism"`
	// ReconcileRateLimit is the maximum number of partition reconciles started
	// per second. Zero disables pacing and leaves only ReconcileParallelism as
	// the bound. Use this to keep a full sweep within a target window, e.g. 50
	// partitions over 5m => 50/300 = 0.1667.
	ReconcileRateLimit float64 `yaml:"reconcileRateLimit"`
	// ReconcileBurst is the token-bucket burst for ReconcileRateLimit. Zero
	// uses strict pacing (burst of 1); set it explicitly only if you want an
	// initial batch of partition starts to go together.
	ReconcileBurst int `yaml:"reconcileBurst"`
	// ReconcileAdaptive turns the rate limit into an AIMD controller driven by
	// the number of outstanding queue tasks (/.queues/*). It starts at
	// ReconcileMinRateLimit and ramps toward ReconcileRateLimit while the
	// backlog is below target, shrinking when the backlog grows. Enabled by
	// default; set false to use a fixed rate (or no pacing when rateLimit is 0).
	ReconcileAdaptive bool `yaml:"reconcileAdaptive"`
	// ReconcileBacklogTarget is the outstanding-task count considered healthy.
	// Zero defaults to 100 when adaptive mode is enabled.
	ReconcileBacklogTarget int `yaml:"reconcileBacklogTarget"`
	// ReconcileMinRateLimit is the adaptive floor in partitions per second.
	// Zero defaults to ReconcileRateLimit/10 (minimum 0.1).
	ReconcileMinRateLimit float64 `yaml:"reconcileMinRateLimit"`
	// RolloutEnabled runs the automatic progressive-delivery worker inside
	// guardiand. It watches partition intents for asset image changes and
	// drives the configured traffic controller.
	RolloutEnabled bool `yaml:"rolloutEnabled"`
	// RolloutInterval is how often the worker reconciles active rollouts.
	RolloutInterval string `yaml:"rolloutInterval"`
	// RolloutLease enables a Kubernetes Lease so only one guardiand replica
	// advances rollout state at a time.
	RolloutLease bool `yaml:"rolloutLease"`
	// RolloutLeaseName is the Lease name prefix.
	RolloutLeaseName string `yaml:"rolloutLeaseName"`
	// RolloutDoctorQueryURL is the Doctor query API used by the analyzer.
	RolloutDoctorQueryURL string `yaml:"rolloutDoctorQueryURL"`
	// FlagsServiceURL is the read-only strata-flags API used by the Guardian
	// UI and the Agent flags proxy for displaying and evaluating flags.
	FlagsServiceURL string `yaml:"flagsServiceURL"`
	// FlagsTenant scopes flag reads (defaults to "default").
	FlagsTenant string `yaml:"flagsTenant"`
}

type ComplianceConfig struct {
	S3Bucket       string `yaml:"s3Bucket"`
	S3Region       string `yaml:"s3Region"`
	S3Prefix       string `yaml:"s3Prefix"`
	S3Endpoint     string `yaml:"s3Endpoint"`
	ForcePathStyle bool   `yaml:"forcePathStyle"`
	// ServerSideEncryption is "AES256" or "aws:kms".
	ServerSideEncryption string `yaml:"serverSideEncryption"`
	SSEKMSKeyID          string `yaml:"sseKmsKeyId"`
	// ObjectLockMode is "GOVERNANCE" or "COMPLIANCE".
	ObjectLockMode string `yaml:"objectLockMode"`
	// ObjectLockRetainUntil is an RFC3339 timestamp. It is required when
	// ObjectLockMode is set and ObjectLockRetainDuration is empty.
	ObjectLockRetainUntil string `yaml:"objectLockRetainUntil"`
	// ObjectLockRetainDuration is a Go duration such as "24h" or "8760h"
	// computed dynamically per uploaded record.
	ObjectLockRetainDuration string `yaml:"objectLockRetainDuration"`
	// MaxRetries is the number of retries after the first upload attempt.
	MaxRetries int `yaml:"maxRetries"`
	// RetryBaseDelay is a Go duration such as "200ms".
	RetryBaseDelay string `yaml:"retryBaseDelay"`
}

type PusherConfig struct {
	Name     string `yaml:"name"`
	QueueDir string `yaml:"queueDir"`
	// ObservedAPIURL points at the pusher's read API for observed AWS intents.
	// The token is read from ObservedAPIToken or the env var named by
	// ObservedAPITokenEnv.
	ObservedAPIURL      string `yaml:"observedApiUrl"`
	ObservedAPIToken    string `yaml:"observedApiToken"`
	ObservedAPITokenEnv string `yaml:"observedApiTokenEnv"`
}

// ObservedToken resolves the bearer token for the pusher read API.
func (p PusherConfig) ObservedToken() string {
	if token := strings.TrimSpace(p.ObservedAPIToken); token != "" {
		return token
	}
	if env := strings.TrimSpace(p.ObservedAPITokenEnv); env != "" {
		return strings.TrimSpace(os.Getenv(env))
	}
	return ""
}

func Load(path string) (*Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	cfg := Default()
	if err := yaml.Unmarshal(data, cfg); err != nil {
		return nil, err
	}
	return cfg, nil
}

func Default() *Config {
	return &Config{
		MonoFS: MonoFSConfig{
			PrincipalID: "guardian",
		},
		KVS: KVSConfig{},
		Guardian: GuardianConfig{
			PrincipalID:          "guardian",
			ReconcileInterval:    "10m",
			DebounceMs:           250,
			UIListenAddress:      "",
			UIBaseURL:            "",
			ClientDiscoveryToken: "",
			StaleTaskAfter:       "30m",
			EnableFlowTopology:   false,
			FlowMetricsURL:       "",
			FlowMetricsTimeout:   "2s",
			ObservedInterval:     "5m",
			OnboardInterval:      "",
			ObservedTimeout:      "30s",
			ObservedDetectDrift:  false,
			AutoDeployOnIngest:   true,
			RepoImportEnabled:    true,
			RepoImportInterval:   "30s",
			RepoImportShards:     2,
			RepoImportLease:      true,
			RepoImportLeaseName:  "guardian-repo-import",
			ReconcileAdaptive:    true,
			RolloutEnabled:       false,
			RolloutInterval:      "15s",
			RolloutLease:         true,
			RolloutLeaseName:     "guardian-rollout",
			FlagsTenant:          "default",
		},
		Compliance: ComplianceConfig{},
		Pushers: []PusherConfig{{
			Name:     "local",
			QueueDir: "/.queues/local",
		}},
	}
}
