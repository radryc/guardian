package watcher

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/radryc/guardian/internal/paths"
	"github.com/radryc/guardian/pkg/guardianapi"
)

type fakeWatchStore struct {
	events chan guardianapi.ChangeEvent
	err    error
}

func (f *fakeWatchStore) Watch(context.Context, []string) (<-chan guardianapi.ChangeEvent, error) {
	if f.err != nil {
		return nil, f.err
	}
	return f.events, nil
}

func waitForPartition(t *testing.T, ch <-chan string, want string, timeout time.Duration) {
	t.Helper()
	select {
	case got := <-ch:
		if got != want {
			t.Fatalf("partition = %q, want %q", got, want)
		}
	case <-time.After(timeout):
		t.Fatalf("timed out waiting for partition %q", want)
	}
}

func TestWatchReturnsStoreError(t *testing.T) {
	store := &fakeWatchStore{err: errors.New("boom")}
	if _, err := (&Watcher{}).Watch(context.Background(), store, nil, time.Millisecond); err == nil {
		t.Fatal("Watch() error = nil, want store error")
	}
}

func TestWatchExplicitPartitionsReceiveEvents(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	store := &fakeWatchStore{events: make(chan guardianapi.ChangeEvent, 4)}
	ch, err := (&Watcher{}).Watch(ctx, store, []string{"demo"}, 0)
	if err != nil {
		t.Fatalf("Watch() error = %v", err)
	}
	store.events <- guardianapi.ChangeEvent{LogicalPath: paths.PartitionConfig("demo")}
	waitForPartition(t, ch, "demo", time.Second)
}

func TestWatchIgnoresNonTriggerEvents(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	store := &fakeWatchStore{events: make(chan guardianapi.ChangeEvent, 8)}
	ch, err := (&Watcher{}).Watch(ctx, store, nil, time.Millisecond)
	if err != nil {
		t.Fatalf("Watch() error = %v", err)
	}
	// Not under /partitions at all.
	store.events <- guardianapi.ChangeEvent{LogicalPath: "/registry/other.yaml"}
	// Under the partitions root but not a reconcile trigger.
	store.events <- guardianapi.ChangeEvent{LogicalPath: "/partitions/demo/payloads/data.json"}
	// Intents directory but not a YAML intent file.
	store.events <- guardianapi.ChangeEvent{LogicalPath: paths.PartitionIntentsDir("demo") + "/notes.txt"}
	// A real trigger must still come through afterwards.
	store.events <- guardianapi.ChangeEvent{LogicalPath: paths.PartitionIntentsDir("demo") + "/deploy.yaml"}
	waitForPartition(t, ch, "demo", time.Second)
}

func TestWatchDebouncesRepeatedEvents(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	store := &fakeWatchStore{events: make(chan guardianapi.ChangeEvent, 8)}
	ch, err := (&Watcher{}).Watch(ctx, store, nil, 50*time.Millisecond)
	if err != nil {
		t.Fatalf("Watch() error = %v", err)
	}
	// Two events inside the debounce window reset the timer and coalesce.
	store.events <- guardianapi.ChangeEvent{LogicalPath: paths.PartitionConfig("demo")}
	store.events <- guardianapi.ChangeEvent{LogicalPath: paths.PartitionConfig("demo")}
	waitForPartition(t, ch, "demo", time.Second)
	select {
	case got := <-ch:
		t.Fatalf("unexpected duplicate partition event %q", got)
	case <-time.After(150 * time.Millisecond):
	}
}

func TestWatchStopsWhenContextCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	store := &fakeWatchStore{events: make(chan guardianapi.ChangeEvent, 1)}
	ch, err := (&Watcher{}).Watch(ctx, store, nil, time.Millisecond)
	if err != nil {
		t.Fatalf("Watch() error = %v", err)
	}
	cancel()
	select {
	case _, ok := <-ch:
		if ok {
			t.Fatal("channel delivered a value after cancellation")
		}
	case <-time.After(time.Second):
		t.Fatal("channel was not closed after cancellation")
	}
}

func TestWatchDropsBufferedTriggerAfterCancel(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	store := &fakeWatchStore{events: make(chan guardianapi.ChangeEvent, 2)}
	ch, err := (&Watcher{}).Watch(ctx, store, nil, time.Millisecond)
	if err != nil {
		t.Fatalf("Watch() error = %v", err)
	}
	// Let the debounce timer fire into the internal ready buffer, but do not
	// consume the unbuffered output channel, then cancel.
	store.events <- guardianapi.ChangeEvent{LogicalPath: paths.PartitionConfig("demo")}
	time.Sleep(30 * time.Millisecond)
	cancel()
	select {
	case _, ok := <-ch:
		if ok {
			t.Fatal("unexpected value after cancellation")
		}
	case <-time.After(time.Second):
		t.Fatal("channel was not closed after cancellation")
	}
}

func TestWatchClosesWhenEventChannelCloses(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	store := &fakeWatchStore{events: make(chan guardianapi.ChangeEvent)}
	ch, err := (&Watcher{}).Watch(ctx, store, nil, time.Millisecond)
	if err != nil {
		t.Fatalf("Watch() error = %v", err)
	}
	close(store.events)
	select {
	case _, ok := <-ch:
		if ok {
			t.Fatal("channel delivered a value after events channel closed")
		}
	case <-time.After(time.Second):
		t.Fatal("channel was not closed after events channel closed")
	}
}
