package main

import (
	"context"
	"crypto/md5"
	"sync"
	"sync/atomic"
)

func runIndexedHybrid(
	ctx context.Context,
	cfg Config,
	targets *targetSet,
	total uint64,
	plan []segment,
	flat []byte,
	fill filler,
	bufSize int,
) (Result, error) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()

	workers := cfg.Workers
	if workers < 1 {
		workers = 1
	}
	batch := cfg.GPUBatch
	if batch == 0 {
		batch = 1 << 19
	}

	var stop atomic.Bool
	go func() {
		<-ctx.Done()
		stop.Store(true)
	}()

	start := cfg.ResumeIndex
	baseTried := liveTried.Load()
	var tried atomic.Uint64
	var nextIdx atomic.Uint64
	nextIdx.Store(start)

	hits := make(chan Hit, 64)
	args := buildGPUArgs(cfg, plan, flat, targets)

	var wg sync.WaitGroup

	emitHit := func(buf []byte, n int) {
		sum := md5.Sum(buf[:n])
		if hexHash, ok := targets.bySum[sum]; ok {
			select {
			case hits <- Hit{Hash: hexHash, Plain: string(buf[:n])}:
				stop.Store(true)
				cancel()
			case <-ctx.Done():
			}
		}
	}

	wg.Add(1)
	go func() {
		defer wg.Done()
		buf := make([]byte, bufSize)
		copy(buf, cfg.Prefix)
		var local uint64
		flush := func() {
			if local > 0 {
				tried.Add(local)
				liveTried.Store(baseTried + tried.Load())
				local = 0
				if cfg.Session != nil {
					idx := nextIdx.Load()
					if idx > total {
						idx = total
					}
					cfg.Session.NoteProgress(ProgressSnapshot{
						Phase: cfg.ResumePhase,
						Index: idx,
						Tried: baseTried + tried.Load(),
					})
				}
			}
		}
		for {
			if stop.Load() {
				return
			}
			chunkStart := nextIdx.Add(batch) - batch
			if chunkStart >= total {
				return
			}
			chunk := batch
			if chunkStart+chunk > total {
				chunk = total - chunkStart
			}
			ok, hitIdx, err := gpuScanBatch(args, chunkStart, chunk)
			local += chunk
			if local >= 4096 {
				flush()
			}
			if err != nil {
				return
			}
			if ok {
				n := fill(buf, hitIdx)
				emitHit(buf, n)
				flush()
				return
			}
		}
	}()

	wg.Add(workers)
	for i := 0; i < workers; i++ {
		go func() {
			defer wg.Done()
			buf := make([]byte, bufSize)
			copy(buf, cfg.Prefix)
			var local uint64
			flush := func() {
				if local > 0 {
					tried.Add(local)
					liveTried.Store(baseTried + tried.Load())
					local = 0
					if cfg.Session != nil {
						idx := nextIdx.Load()
						if idx > total {
							idx = total
						}
						cfg.Session.NoteProgress(ProgressSnapshot{
							Phase: cfg.ResumePhase,
							Index: idx,
							Tried: baseTried + tried.Load(),
						})
					}
				}
			}
			for {
				if stop.Load() {
					flush()
					return
				}
				idx := nextIdx.Add(1) - 1
				if idx >= total {
					flush()
					return
				}
				if local == 4096 {
					flush()
				}
				n := fill(buf, idx)
				emitHit(buf, n)
				if stop.Load() {
					flush()
					return
				}
				local++
			}
		}()
	}

	go func() {
		wg.Wait()
		close(hits)
	}()

	res := Result{Total: total}
	seen := make(map[[md5.Size]byte]struct{}, len(targets.bySum))
	for hit := range hits {
		sum := md5.Sum([]byte(hit.Plain))
		if _, ok := seen[sum]; ok {
			continue
		}
		seen[sum] = struct{}{}
		res.Hits = append(res.Hits, hit)
		if cfg.OnHit != nil {
			cfg.OnHit(hit)
		}
		if len(seen) == len(targets.bySum) {
			cancel()
		}
	}
	res.Tried = tried.Load()
	liveTried.Store(baseTried + res.Tried)
	res.Progress = ProgressSnapshot{
		Phase: cfg.ResumePhase,
		Index: nextIdx.Load(),
		Tried: baseTried + res.Tried,
	}
	if ctx.Err() != nil && len(seen) < len(targets.bySum) {
		res.Interrupted = true
	}
	return res, nil
}