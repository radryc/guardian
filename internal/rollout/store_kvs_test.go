package rollout

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/radryc/guardian/internal/store/memory"
	"github.com/radryc/guardian/pkg/guardianapi"
)

func newTestKVS(t *testing.T) *KVSStore {
	t.Helper()
	store := memory.New()
	kvs, err := NewKVSStore(store, store)
	if err != nil {
		t.Fatal(err)
	}
	return kvs
}

func TestKVSStoreCASAndListActive(t *testing.T) {
	ctx := context.Background()
	kvs := newTestKVS(t)

	exec := &Execution{
		ID: "ro-1", Partition: "p", Intent: "i", Asset: "a", Strategy: StrategyCanary,
		Phase: PhasePending, CreatedAt: time.Now().UTC(),
	}
	if err := kvs.Create(ctx, exec); err != nil {
		t.Fatal(err)
	}
	if err := kvs.Create(ctx, exec); err == nil {
		t.Fatal("expected duplicate create to fail")
	}

	got, err := kvs.Get(ctx, "ro-1")
	if err != nil || got.Version != 1 {
		t.Fatalf("get = %+v, %v", got, err)
	}

	got.Phase = PhaseWarmup
	if err := kvs.Update(ctx, got, got.Version); err != nil {
		t.Fatal(err)
	}
	updated, _ := kvs.Get(ctx, "ro-1")
	if updated.Version != 2 || updated.Phase != PhaseWarmup {
		t.Fatalf("updated = %+v", updated)
	}

	stale := *updated
	if err := kvs.Update(ctx, &stale, 1); !errors.Is(err, ErrConflict) {
		t.Fatalf("expected conflict, got %v", err)
	}

	active, err := kvs.ListActive(ctx, "p", "i")
	if err != nil || len(active) != 1 {
		t.Fatalf("active = %d, %v", len(active), err)
	}
	active[0].Phase = PhaseCompleted
	if err := kvs.Update(ctx, active[0], active[0].Version); err != nil {
		t.Fatal(err)
	}
	active, _ = kvs.ListActive(ctx, "", "")
	if len(active) != 0 {
		t.Fatalf("terminal execution still active: %d", len(active))
	}
}

func TestStoreSourceDiscoversRolloutAssets(t *testing.T) {
	ctx := context.Background()
	store := memory.New()
	config := []byte(`apiVersion: guardian/v1alpha1
kind: Partition
metadata:
  name: demo
spec: {}
`)
	intent := []byte(`apiVersion: guardian/v1alpha1
kind: Intent
metadata:
  name: api
spec:
  intentType: standard
  targetPusher: k8s-main
  target:
    cluster: k8s-main
    namespace: demo
  assets:
    - type: Compute
      name: checkout
      version: "1"
      properties:
        image: ${intent.images.outputs.app.imageRef}
        ports:
          - containerPort: 8080
            servicePort: 80
      rollout:
        strategy: canary
        canary:
          steps:
            - setWeight: 100
`)
	state := []byte(`{"apiVersion":"guardian/v1alpha1","kind":"IntentState","partition":"demo","intent":"api","outputs":{"checkout.id":"generated-checkout","checkout.image":"example/checkout:v3"}}`)
	imagesState := []byte(`{"apiVersion":"guardian/v1alpha1","kind":"IntentState","partition":"demo","intent":"images","outputs":{"app.imageRef":"example/checkout:v3"}}`)
	_, err := store.UpsertFiles(ctx, guardianapi.MutationBatch{Writes: []guardianapi.PathWrite{
		{LogicalPath: "/partitions/demo/config.yaml", Content: config, ExpectedVersionID: "absent"},
		{LogicalPath: "/partitions/demo/intents/api.yaml", Content: intent, ExpectedVersionID: "absent"},
		{LogicalPath: "/partitions/demo/.state/intents/api.json", Content: state, ExpectedVersionID: "absent"},
		{LogicalPath: "/partitions/demo/.state/intents/images.json", Content: imagesState, ExpectedVersionID: "absent"},
	}})
	if err != nil {
		t.Fatal(err)
	}

	assets, err := (StoreSource{Read: store}).Assets(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(assets) != 1 {
		t.Fatalf("assets = %d", len(assets))
	}
	asset := assets[0]
	if asset.Partition != "demo" || asset.Intent != "api" || asset.Asset != "checkout" {
		t.Fatalf("asset = %+v", asset)
	}
	if asset.DesiredImage != "example/checkout:v3" || asset.Workload.Namespace != "demo" {
		t.Fatalf("image/workload = %+v", asset)
	}
	if asset.Workload.Deployment != "generated-checkout" || asset.Workload.Port != 8080 || asset.Workload.ServicePort != 80 {
		t.Fatalf("resolved workload = %+v", asset.Workload)
	}
}
