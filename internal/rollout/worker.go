package rollout

import (
	"context"
	"errors"
	"fmt"
	"time"
)

// AssetRollout is one intent asset that opts into progressive delivery.
type AssetRollout struct {
	Partition    string
	Intent       string
	Asset        string
	Workload     Workload
	DesiredImage string
	Config       map[string]any
}

// Source discovers rollout-managed assets.
type Source interface {
	Assets(ctx context.Context) ([]AssetRollout, error)
}

// Worker reconciles automatic rollouts from a Source.
type Worker struct {
	Engine   *Engine
	Store    Store
	Source   Source
	Interval time.Duration
	Now      func() time.Time
	// OnError receives per-pass failures. When set, the worker keeps polling
	// instead of exiting so one broken asset cannot stop every other rollout.
	OnError func(error)
}

// Run polls the source until the context is cancelled.
func (w *Worker) Run(ctx context.Context) error {
	interval := w.Interval
	if interval <= 0 {
		interval = 15 * time.Second
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		if _, err := w.Once(ctx); err != nil && ctx.Err() == nil {
			if w.OnError == nil {
				return err
			}
			w.OnError(err)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
		}
	}
}

// Once performs one reconciliation pass. Per-asset failures are aggregated and
// returned after the healthy assets have been advanced.
func (w *Worker) Once(ctx context.Context) ([]*Execution, error) {
	if w.Engine == nil || w.Store == nil || w.Source == nil {
		return nil, fmt.Errorf("rollout: engine, store and source are required")
	}
	assets, err := w.Source.Assets(ctx)
	if err != nil {
		return nil, err
	}
	active, err := w.Store.ListActive(ctx, "", "")
	if err != nil {
		return nil, err
	}
	byAsset := make(map[string][]*Execution, len(active))
	for _, exec := range active {
		key := exec.Partition + "\x00" + exec.Intent + "\x00" + exec.Asset
		byAsset[key] = append(byAsset[key], exec)
	}

	var (
		out  []*Execution
		errs []error
	)
	for _, asset := range assets {
		key := asset.Partition + "\x00" + asset.Intent + "\x00" + asset.Asset
		running := byAsset[key]

		if len(running) == 0 {
			if asset.DesiredImage == "" {
				continue
			}
			current, err := w.Engine.Workloads.CurrentRevision(ctx, asset.Workload)
			if errors.Is(err, ErrWorkloadNotFound) {
				// The example/asset has not been applied yet; skip it rather
				// than blocking every other rollout in the partition.
				continue
			}
			if err != nil {
				errs = append(errs, fmt.Errorf("current revision for %s/%s/%s: %w", asset.Partition, asset.Intent, asset.Asset, err))
				continue
			}
			if current == asset.DesiredImage {
				continue
			}
			spec, err := ParseSpec(asset.Partition, asset.Intent, asset.Asset, asset.Config, asset.Workload, current, asset.DesiredImage)
			if err != nil {
				errs = append(errs, err)
				continue
			}
			if _, err := w.Engine.Start(ctx, spec); err != nil {
				errs = append(errs, fmt.Errorf("start %s/%s/%s: %w", asset.Partition, asset.Intent, asset.Asset, err))
				continue
			}
			// Re-read to get the pending execution for this asset.
			active, err = w.Store.ListActive(ctx, asset.Partition, asset.Intent)
			if err != nil {
				errs = append(errs, err)
				continue
			}
			for _, exec := range active {
				if exec.Asset == asset.Asset {
					running = append(running, exec)
				}
			}
		}

		for _, exec := range running {
			updated, err := w.Engine.Advance(ctx, exec.ID)
			if err != nil {
				errs = append(errs, fmt.Errorf("advance %s: %w", exec.ID, err))
				continue
			}
			out = append(out, updated)
		}
	}
	return out, errors.Join(errs...)
}
