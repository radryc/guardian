package reconciler

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	partitiondomain "github.com/radryc/guardian/internal/domain/partition"
	"github.com/radryc/guardian/internal/orchestrator/dispatcher"
	"github.com/radryc/guardian/internal/paths"
	"github.com/radryc/guardian/internal/store/memory"
	"time"
)

func TestLoadAtlasPoolSetsResolvesPoolsAndMarksUnreachable(t *testing.T) {
	t.Setenv("GUARDIAN_ATLAS_POOLS_ENABLED", "true")
	t.Setenv("GUARDIAN_ATLAS_UNREACHABLE_PUSHERS", "k8s-gcp-eu")
	store := memory.New()
	seedRec(t, store, paths.AtlasPoolSet("prod-eu"), []byte(`
apiVersion: atlas/v1alpha1
kind: CapacityPoolSet
metadata:
  name: prod-eu
spec:
  tenant: commerce
  pools: [aws-eu, gcp-eu]
`))
	seedRec(t, store, paths.AtlasPool("aws-eu"), []byte(`
apiVersion: atlas/v1alpha1
kind: CapacityPool
metadata:
  name: aws-eu
spec:
  kind: kubernetes
  cloud: aws
  region: eu-west-1
  enabled: true
  kubernetes:
    pusherRef: k8s-aws-eu
    clusterName: prod-aws-eu-1
`))
	seedRec(t, store, paths.AtlasPool("gcp-eu"), []byte(`
apiVersion: atlas/v1alpha1
kind: CapacityPool
metadata:
  name: gcp-eu
spec:
  kind: kubernetes
  cloud: gcp
  region: europe-west1
  enabled: true
  kubernetes:
    pusherRef: k8s-gcp-eu
    clusterName: prod-gcp-eu-1
`))
	r := NewReconciler(store, dispatcher.NewDispatcher(store, "test"), time.Minute)
	part := &partitiondomain.Partition{
		APIVersion: "guardian/v1alpha1",
		Kind:       "Partition",
		Metadata:   partitiondomain.Metadata{Name: "commerce"},
		Spec: partitiondomain.Spec{
			Defaults: partitiondomain.PartitionDefaults{
				Capacity: &partitiondomain.CapacityBinding{PoolSet: "prod-eu", HomePool: "aws-eu"},
			},
		},
	}
	sets, unreachablePushers, unreachablePools, err := r.loadAtlasPoolSets(context.Background(), part)
	if err != nil {
		t.Fatalf("loadAtlasPoolSets: %v", err)
	}
	set, ok := sets["prod-eu"]
	if !ok {
		t.Fatalf("sets = %+v", sets)
	}
	if len(set.Pools) != 2 {
		t.Fatalf("pools = %+v, want 2", set.Pools)
	}
	if set.Pools[0].PusherRef != "k8s-aws-eu" || set.Pools[1].ClusterName != "prod-gcp-eu-1" {
		t.Fatalf("unexpected resolved pools: %+v", set.Pools)
	}
	if !unreachablePushers["k8s-gcp-eu"] || len(unreachablePools) != 0 {
		t.Fatalf("unexpected unreachable maps: pushers=%v pools=%v", unreachablePushers, unreachablePools)
	}
}

func TestLoadAtlasPoolSetsFromLiveAtlasdAPI(t *testing.T) {
	t.Setenv("GUARDIAN_ATLAS_POOLS_ENABLED", "true")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer atlas-token" {
			t.Errorf("missing atlas auth header: %q", r.Header.Get("Authorization"))
		}
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/v1/poolsets/prod-eu":
			_, _ = w.Write([]byte(`{"metadata":{"name":"prod-eu"},"spec":{"tenant":"commerce","pools":["aws-eu"]}}`))
		case "/v1/pools/aws-eu":
			_, _ = w.Write([]byte(`{"metadata":{"name":"aws-eu"},"spec":{"kind":"kubernetes","cloud":"aws","region":"eu-west-1","enabled":true,"kubernetes":{"pusherRef":"k8s-aws-eu","clusterName":"prod-aws-eu-1"}}}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	t.Setenv("ATLAS_URL", srv.URL)
	t.Setenv("ATLAS_TOKEN", "atlas-token")
	// Guardian store is intentionally empty: poolsets must come from atlasd.
	r := NewReconciler(memory.New(), dispatcher.NewDispatcher(memory.New(), "test"), time.Minute)
	part := &partitiondomain.Partition{
		APIVersion: "guardian/v1alpha1", Kind: "Partition", Metadata: partitiondomain.Metadata{Name: "commerce"},
		Spec: partitiondomain.Spec{Defaults: partitiondomain.PartitionDefaults{
			Capacity: &partitiondomain.CapacityBinding{PoolSet: "prod-eu", HomePool: "aws-eu"},
		}},
	}
	sets, _, _, err := r.loadAtlasPoolSets(context.Background(), part)
	if err != nil {
		t.Fatalf("loadAtlasPoolSets live: %v", err)
	}
	set, ok := sets["prod-eu"]
	if !ok || len(set.Pools) != 1 || set.Pools[0].PusherRef != "k8s-aws-eu" || set.Pools[0].ClusterName != "prod-aws-eu-1" {
		t.Fatalf("live resolved pools = %+v", sets)
	}
}
