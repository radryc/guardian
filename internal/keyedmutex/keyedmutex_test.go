package keyedmutex

import (
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestLockSerializesSameKey(t *testing.T) {
	locks := New()

	var concurrent atomic.Int32
	var maxConcurrent atomic.Int32
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			unlock := locks.Lock("same")
			defer unlock()
			n := concurrent.Add(1)
			for {
				cur := maxConcurrent.Load()
				if n <= cur || maxConcurrent.CompareAndSwap(cur, n) {
					break
				}
			}
			time.Sleep(time.Millisecond)
			concurrent.Add(-1)
		}()
	}
	wg.Wait()

	if got := maxConcurrent.Load(); got != 1 {
		t.Fatalf("max concurrent holders = %d, want 1", got)
	}
}

func TestLockAllowsDifferentKeysConcurrently(t *testing.T) {
	locks := New()

	first := locks.Lock("a")
	defer first()
	second := locks.Lock("b")
	defer second()

	// Re-locking the same key from this goroutine would deadlock, so only
	// assert that distinct keys returned distinct unlock functions.
	if first == nil || second == nil {
		t.Fatal("Lock returned nil unlock")
	}
}

func TestLockReusesEntry(t *testing.T) {
	locks := New()
	unlock := locks.Lock("key")
	unlock()

	locks.mu.Lock()
	count := len(locks.locks)
	locks.mu.Unlock()
	if count != 1 {
		t.Fatalf("lock map size = %d, want 1", count)
	}

	unlock = locks.Lock("key")
	unlock()
	locks.mu.Lock()
	defer locks.mu.Unlock()
	if len(locks.locks) != 1 {
		t.Fatalf("lock map grew after reuse: %d", len(locks.locks))
	}
}
