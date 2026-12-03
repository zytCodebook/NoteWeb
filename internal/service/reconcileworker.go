package service

import (
	"context"
	"sync"
	"time"

	"devknowledge/internal/fsroot"
)

// RunReconciliation supervises watcher hints and retries even when no event is
// delivered, including following startup, overflow and database recovery.
func (s *Workspaces) RunReconciliation(ctx context.Context, interval, debounce time.Duration) {
	if s.derived == nil {
		return
	}
	ctx, cancel := context.WithCancel(ctx)
	var workers sync.WaitGroup
	defer func() { cancel(); workers.Wait() }()
	events := make(chan string, 64)
	overflow := make(chan struct{}, 1)
	type watcher struct {
		root   fsroot.Registration
		cancel context.CancelFunc
		done   chan struct{}
	}
	watchers := map[string]watcher{}
	refresh := func() {
		s.mu.RLock()
		catalog, err := s.load()
		s.mu.RUnlock()
		if err != nil {
			return
		}
		seen := map[string]bool{}
		for _, r := range catalog.Workspaces {
			seen[r.ID] = true
			previous, exists := watchers[r.ID]
			if !r.Root.Available() || r.Root.Network() {
				if exists {
					previous.cancel()
					delete(watchers, r.ID)
				}
				continue
			}
			if exists && previous.root == r.Root {
				select {
				case <-previous.done:
				default:
					continue
				}
			}
			if exists {
				previous.cancel()
				delete(watchers, r.ID)
			}
			watchCtx, stop := context.WithCancel(ctx)
			item := watcher{r.Root, stop, make(chan struct{})}
			watchers[r.ID] = item
			workers.Go(func() {
				defer close(item.done)
				_ = r.Root.WatchChanges(watchCtx, func() {
					select {
					case events <- r.ID:
					default:
						select {
						case overflow <- struct{}{}:
						default:
						}
					}
				})
			})
		}
		for id, watch := range watchers {
			if !seen[id] {
				watch.cancel()
				delete(watchers, id)
			}
		}
	}
	rescan := func(id string) { _, _ = s.reconcile(ctx, id, false) }
	refresh()
	rescan("")
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	var timer *time.Timer
	var fire <-chan time.Time
	defer func() {
		if timer != nil {
			timer.Stop()
		}
	}()
	start := func() {
		if fire == nil {
			timer = time.NewTimer(debounce)
			fire = timer.C
		}
	}
	pending := map[string]bool{}
	all := false
	for {
		select {
		case <-ctx.Done():
			return
		case id := <-events:
			pending[id] = true
			s.publishFreshness(id, "pending")
			start()
		case <-overflow:
			all = true
			s.markAllPending()
			start()
		case <-fire:
			fire = nil
			if all {
				rescan("")
			} else {
				for id := range pending {
					rescan(id)
				}
			}
			all = false
			clear(pending)
		case <-ticker.C:
			refresh()
			rescan("")
		}
	}
}
