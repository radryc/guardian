package native

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/radryc/guardian/flags/provider"
)

func TestStoreCRUDAuditAndCAS(t *testing.T) {
	dir := t.TempDir()
	store, err := Open(dir)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	ctx := context.Background()
	if store.Root() != dir {
		// Abs may resolve symlinks differently on some systems; ensure files land under root.
		if _, err := os.Stat(filepath.Join(store.Root(), ".flags")); err != nil {
			t.Fatalf("root layout missing: %v", err)
		}
	}
	if _, err := LogicalPath("bad/tenant", "p", "k"); err == nil {
		t.Fatal("invalid tenant should fail")
	}
	logical, err := LogicalPath("default", "payments", "checkout.new")
	if err != nil || logical != "/.flags/default/payments/checkout.new.yaml" {
		t.Fatalf("logical path = %q, %v", logical, err)
	}

	flags, err := store.List(ctx, "default", "payments")
	if err != nil || len(flags) != 0 {
		t.Fatalf("empty list = %v, %v", flags, err)
	}
	flag := provider.Flag{
		Key: "checkout.new", Variants: map[string]any{"off": false, "on": true},
		DefaultVariant: "off",
	}
	saved, err := store.Put(ctx, "default", "payments", flag, nil, "alice", "create")
	if err != nil || saved.Version != 1 || saved.Tenant != "default" || saved.Partition != "payments" {
		t.Fatalf("put = %+v, %v", saved, err)
	}
	got, err := store.Get(ctx, "default", "payments", "checkout.new")
	if err != nil || got.Key != "checkout.new" || got.Version != 1 {
		t.Fatalf("get = %+v, %v", got, err)
	}
	second := provider.Flag{Key: "checkout.alpha", Variants: map[string]any{"off": false}, DefaultVariant: "off"}
	if _, err := store.Put(ctx, "default", "payments", second, nil, "alice", "create"); err != nil {
		t.Fatalf("second: %v", err)
	}
	flags, err = store.List(ctx, "default", "payments")
	if err != nil || len(flags) != 2 || flags[0].Key != "checkout.alpha" {
		t.Fatalf("list = %+v, %v", flags, err)
	}

	bad := 99
	if _, err := store.Put(ctx, "default", "payments", flag, &bad, "alice", "update"); !errors.Is(err, ErrConflict) {
		t.Fatalf("cas conflict = %v", err)
	}
	expected := 1
	updated, err := store.Put(ctx, "default", "payments", provider.Flag{
		Key: "checkout.new", Variants: map[string]any{"off": false, "on": true, "treatment": "blue"},
		DefaultVariant: "off", Rollout: &provider.Rollout{Percentage: 25},
	}, &expected, "bob", "update")
	if err != nil || updated.Version != 2 {
		t.Fatalf("update = %+v, %v", updated, err)
	}
	killed, err := store.Kill(ctx, "default", "payments", "checkout.new", true, "carol", "incident")
	if err != nil || !killed.KillSwitch || killed.Version != 3 {
		t.Fatalf("kill = %+v, %v", killed, err)
	}
	if _, err := store.Kill(ctx, "default", "payments", "missing", true, "carol", "x"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing kill = %v", err)
	}
	if _, err := store.Get(ctx, "default", "payments", "missing"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing get = %v", err)
	}
	if _, err := store.Put(ctx, "default", "payments", provider.Flag{Key: "bad", Variants: map[string]any{}}, nil, "", ""); err == nil {
		t.Fatal("invalid flag should fail")
	}
	cleared, err := store.Kill(ctx, "default", "payments", "checkout.new", false, "carol", "resolved")
	if err != nil || cleared.KillSwitch || cleared.Version != 4 {
		t.Fatalf("clear kill = %+v, %v", cleared, err)
	}

	events, err := store.Audit(ctx)
	if err != nil || len(events) != 5 {
		t.Fatalf("audit = %d, %v", len(events), err)
	}
	if err := VerifyAudit(events); err != nil {
		t.Fatalf("audit chain invalid: %v", err)
	}
	if events[2].Type != "flag.put" || events[3].Type != "flag.kill" || events[4].Type != "flag.kill_clear" {
		t.Fatalf("event types = %+v", events)
	}
	// Tampering breaks verification.
	tampered := append([]AuditEvent(nil), events...)
	tampered[1].Key = "tampered"
	if err := VerifyAudit(tampered); err == nil {
		t.Fatal("tampered audit should fail verification")
	}
	badSeq := append([]AuditEvent(nil), events...)
	badSeq[0].Seq = 2
	if err := VerifyAudit(badSeq); err == nil {
		t.Fatal("bad seq should fail verification")
	}
	badPrev := append([]AuditEvent(nil), events...)
	badPrev[1].PrevHash = "nope"
	if err := VerifyAudit(badPrev); err == nil {
		t.Fatal("bad prev hash should fail verification")
	}
}

func TestStoreErrorsAndPersistence(t *testing.T) {
	ctx := context.Background()
	store, err := Open("")
	if err != nil {
		t.Fatalf("default open: %v", err)
	}
	if _, err := store.Put(ctx, "bad/tenant", "p", provider.Flag{Key: "k", Variants: map[string]any{"off": false}, DefaultVariant: "off"}, nil, "", ""); err == nil {
		t.Fatal("invalid tenant put should fail")
	}
	if _, err := store.Put(ctx, "default", "bad/partition", provider.Flag{Key: "k", Variants: map[string]any{"off": false}, DefaultVariant: "off"}, nil, "", ""); err == nil {
		t.Fatal("invalid partition put should fail")
	}
	if _, err := store.Put(ctx, "default", "p", provider.Flag{Key: "bad/key", Variants: map[string]any{"off": false}, DefaultVariant: "off"}, nil, "", ""); err == nil {
		t.Fatal("invalid key put should fail")
	}
	if _, err := store.List(ctx, "bad/tenant", "p"); err == nil {
		t.Fatal("invalid list should fail")
	}

	dir := t.TempDir()
	s1, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s1.Put(ctx, "default", "p", provider.Flag{Key: "persist", Variants: map[string]any{"off": false}, DefaultVariant: "off"}, nil, "alice", "test"); err != nil {
		t.Fatal(err)
	}
	s2, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	got, err := s2.Get(ctx, "default", "p", "persist")
	if err != nil || got.Key != "persist" {
		t.Fatalf("persisted flag = %+v, %v", got, err)
	}
}
