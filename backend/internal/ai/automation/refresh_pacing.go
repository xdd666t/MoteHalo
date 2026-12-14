package automation

import (
	"context"
	"strings"
	"sync"

	"mote/backend/internal/ai/spi"
)

func (c *Coordinator) resolveRefreshPacing(platformID string, gentle bool) (maxConc, minMs, maxMs int) {
	maxConc = 0
	minMs, maxMs = 250, 600
	if gentle {
		maxMs = 900
	}
	if c == nil || c.host == nil {
		return maxConc, minMs, maxMs
	}
	if plug, ok := c.host.Plugin(strings.ToLower(strings.TrimSpace(platformID))); ok {
		if pac := spi.ResolveCapabilities(plug).Meta.RefreshPacing; pac != nil {
			if mc := pac.RefreshMaxConcurrency(); mc > 0 {
				maxConc = mc
			}
			pMin, pMax := pac.RefreshSpacingMs()
			if pMax > 0 {
				if pMin < 0 {
					pMin = 0
				}
				if pMax < pMin {
					pMax = pMin
				}
				minMs, maxMs = pMin, pMax
			}
		}
	}
	return maxConc, minMs, maxMs
}

func (c *Coordinator) runBatchRefreshTargets(
	ctx context.Context,
	targets []RefreshTarget,
	force bool,
	onResult func(t RefreshTarget, err error) bool,
) bool {
	var immediate []RefreshTarget
	pacedOrder := make([]string, 0, 2)
	pacedByPlat := make(map[string][]RefreshTarget)

	for _, t := range targets {
		plat := strings.ToLower(strings.TrimSpace(t.Platform))
		maxConc, _, _ := c.resolveRefreshPacing(plat, false)
		if maxConc > 0 {
			if _, seen := pacedByPlat[plat]; !seen {
				pacedOrder = append(pacedOrder, plat)
			}
			pacedByPlat[plat] = append(pacedByPlat[plat], t)
		} else {
			immediate = append(immediate, t)
		}
	}

	var (
		abortedMu sync.Mutex
		aborted   bool
	)
	setAborted := func() {
		abortedMu.Lock()
		aborted = true
		abortedMu.Unlock()
	}

	var wg sync.WaitGroup
	if len(immediate) > 0 {
		workers := 3
		if len(immediate) < workers {
			workers = len(immediate)
		}
		jobs := make(chan RefreshTarget, len(immediate))
		for _, t := range immediate {
			jobs <- t
		}
		close(jobs)
		wg.Add(workers)
		for w := 0; w < workers; w++ {
			go func() {
				defer wg.Done()
				for t := range jobs {
					if ctx.Err() != nil {
						setAborted()
						return
					}
					err := c.host.RefreshAccount(ctx, t.Platform, t.AccountID, force)
					if err != nil && ctx.Err() != nil {
						setAborted()
						return
					}
					if !onResult(t, err) {
						setAborted()
						return
					}
				}
			}()
		}
	}

	for _, plat := range pacedOrder {
		items := pacedByPlat[plat]
		maxConc, minMs, maxMs := c.resolveRefreshPacing(plat, false)
		if maxConc <= 0 {
			maxConc = 1
		}
		if maxConc > len(items) {
			maxConc = len(items)
		}
		wg.Add(1)
		go func(list []RefreshTarget, workers, jMin, jMax int) {
			defer wg.Done()
			if workers <= 1 {
				for i, t := range list {
					if ctx.Err() != nil {
						setAborted()
						return
					}
					if i > 0 && c.env != nil && jMax > 0 {
						if !c.env.SleepWithJitter(ctx, jMin, jMax) {
							setAborted()
							return
						}
					}
					err := c.host.RefreshAccount(ctx, t.Platform, t.AccountID, force)
					if err != nil && ctx.Err() != nil {
						setAborted()
						return
					}
					if !onResult(t, err) {
						setAborted()
						return
					}
				}
				return
			}
			jobs := make(chan RefreshTarget, len(list))
			for _, t := range list {
				jobs <- t
			}
			close(jobs)
			var pwg sync.WaitGroup
			pwg.Add(workers)
			for w := 0; w < workers; w++ {
				go func() {
					defer pwg.Done()
					for t := range jobs {
						if ctx.Err() != nil {
							setAborted()
							return
						}
						err := c.host.RefreshAccount(ctx, t.Platform, t.AccountID, force)
						if err != nil && ctx.Err() != nil {
							setAborted()
							return
						}
						if !onResult(t, err) {
							setAborted()
							return
						}
					}
				}()
			}
			pwg.Wait()
		}(items, maxConc, minMs, maxMs)
	}

	wg.Wait()
	abortedMu.Lock()
	defer abortedMu.Unlock()
	return aborted
}
