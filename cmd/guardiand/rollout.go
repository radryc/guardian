package main

import (
	"context"
	"crypto/subtle"
	"log"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/radryc/guardian/internal/config"
	guardianflags "github.com/radryc/guardian/internal/flags"
	kubernetesdriver "github.com/radryc/guardian/internal/pusher/drivers/kubernetes"
	"github.com/radryc/guardian/internal/rollout"
	"github.com/radryc/guardian/internal/rollout/traffic"
	uiuipkg "github.com/radryc/guardian/internal/ui"
	"github.com/radryc/guardian/pkg/guardianapi"
	coreauthz "github.com/radryc/monofs/pkg/authz"
	"github.com/radryc/monofs/pkg/repowatch"
)

// newRolloutWorker builds the automatic progressive-delivery worker from the
// same Guardian store and Kubernetes cluster the reconciler already uses.
func newRolloutWorker(cfg *config.Config, store guardianapi.Store) (*rollout.Worker, error) {
	interval := 15 * time.Second
	if raw := strings.TrimSpace(cfg.Guardian.RolloutInterval); raw != "" {
		parsed, err := time.ParseDuration(raw)
		if err != nil {
			return nil, err
		}
		if parsed > 0 {
			interval = parsed
		}
	}
	client, err := kubernetesdriver.NewDynamicClient("", "")
	if err != nil {
		return nil, err
	}
	workloads, err := rollout.NewKubernetesWorkloads(client)
	if err != nil {
		return nil, err
	}
	trafficController, err := traffic.NewEnvoyGatewayController(client)
	if err != nil {
		return nil, err
	}
	kvs, err := rollout.NewKVSStore(store, store)
	if err != nil {
		return nil, err
	}
	var analyzer rollout.Analyzer
	doctorURL := strings.TrimSpace(cfg.Guardian.RolloutDoctorQueryURL)
	if doctorURL == "" {
		doctorURL = strings.TrimSpace(os.Getenv("DOCTOR_QUERY_URL"))
	}
	if doctorURL != "" {
		token := strings.TrimSpace(os.Getenv("DOCTOR_QUERY_TOKEN"))
		analyzer = rollout.NewDoctorAnalyzer(doctorURL, token)
	}
	engine := rollout.New(kvs, trafficController, workloads, analyzer)
	if featureFlagsEnabled() && doctorURL != "" {
		token := strings.TrimSpace(os.Getenv("DOCTOR_QUERY_TOKEN"))
		engine.Gate = guardianflags.NewDoctorSLOGate(doctorURL, token, "default", nil)
		log.Printf("guardian rollout: SLO release gate enabled")
	}
	source := rollout.StoreSource{
		Read: store,
		OnError: func(partition string, err error) {
			log.Printf("guardian rollout: partition %s: %v", partition, err)
		},
	}
	return &rollout.Worker{
		Engine:   engine,
		Store:    kvs,
		Source:   source,
		Interval: interval,
		OnError: func(err error) {
			log.Printf("guardian rollout pass: %v", err)
		},
	}, nil
}

// runRolloutWorker runs the worker, optionally fenced by a Kubernetes Lease so
// only one guardiand replica advances rollout state at a time.
func runRolloutWorker(ctx context.Context, cfg *config.Config, store guardianapi.Store) error {
	worker, err := newRolloutWorker(cfg, store)
	if err != nil {
		return err
	}
	if cfg.Guardian.RolloutLease {
		name := strings.TrimSpace(cfg.Guardian.RolloutLeaseName)
		if name == "" {
			name = "guardian-rollout"
		}
		leaseCfg := repowatch.DefaultLeaseConfig(name)
		leaseCfg.OnError = func(err error) {
			log.Printf("guardian rollout lease acquisition failed: %v", err)
		}
		if leaseCfg.Enabled() {
			elector, err := repowatch.NewElector(leaseCfg)
			if err != nil {
				return err
			}
			log.Printf("guardian rollout worker waiting for lease %s", leaseCfg.Name)
			return elector.Run(ctx, func(leaderCtx context.Context) {
				log.Printf("guardian rollout worker acquired lease %s", leaseCfg.Name)
				if err := worker.Run(leaderCtx); err != nil && leaderCtx.Err() == nil {
					log.Printf("guardian rollout worker stopped: %v", err)
				}
			}, nil)
		}
		log.Printf("guardian rollout lease requested but Kubernetes API is not configured; running unfenced")
	}
	return worker.Run(ctx)
}

// withRolloutServiceToken lets guardianctl authenticate to the rollout operator
// API with a service token instead of a browser OIDC session. The token is
// mapped to the internal guardiand policy client, which the access policy
// already grants automation access explicitly.
func withRolloutServiceToken(next http.Handler, uiServer *uiuipkg.Server, token string) http.Handler {
	token = strings.TrimSpace(token)
	if token == "" {
		return next
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/api/rollouts") {
			auth := strings.TrimSpace(r.Header.Get("Authorization"))
			if len(auth) > len("Bearer ") && strings.EqualFold(auth[:len("Bearer ")], "Bearer ") {
				provided := strings.TrimSpace(auth[len("Bearer "):])
				if subtle.ConstantTimeCompare([]byte(provided), []byte(token)) == 1 {
					ctx := coreauthz.ContextWithIdentity(r.Context(), coreauthz.Identity{ClientID: "guardiand"})
					uiServer.ServeHTTP(w, r.WithContext(ctx))
					return
				}
			}
		}
		next.ServeHTTP(w, r)
	})
}

func featureFlagsEnabled() bool {
	raw := strings.TrimSpace(strings.ToLower(os.Getenv("GUARDIAN_FEATURE_FLAGS_ENABLED")))
	return raw == "1" || raw == "true" || raw == "yes" || raw == "on"
}
