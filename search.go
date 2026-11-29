package main

import (
	"bufio"
	"context"
	"crypto/md5"
	"encoding/hex"
	"fmt"
	"io"
	"math"
	"os"
	"sync"
	"sync/atomic"
)

const maxLength = 32

// liveTried mirrors in-flight candidate counts for stderr progress.
var liveTried atomic.Uint64

// Hit is one recovered preimage. Plain is the exact bytes that were hashed,
// including prefix and suffix.
type Hit struct {
	Hash  string
	Plain string
}

// Config selects dictionary mode when Wordlist is set, mask mode when Mask is set,
// and brute force otherwise.
type Config struct {
	Hashes   []string
	Wordlist string
	Charset  string
	Mask     string
	Min      int
	Max      int
	Prefix   string
	Suffix   string
	Workers  int
	Profile  string
	GPU      bool
	GPUBatch uint64

	ResumePhase    int
	ResumeIndex    uint64
	ResumeDictLine uint64

	Session *Session
	OnHit   func(Hit)
}

// Result is the outcome of a finished or cancelled search.
type Result struct {
	Hits         []Hit
	Tried        uint64
	Total        uint64 // 0 when the total is unknown (dictionary)
	Interrupted  bool
	Progress     ProgressSnapshot
}

type targetSet struct {
	bySum map[[md5.Size]byte]string
}

func compileTargets(hashes []string) (*targetSet, error) {
	if len(hashes) == 0 {
		return nil, fmt.Errorf("没有要碰撞的 MD5")
	}
	set := &targetSet{bySum: make(map[[md5.Size]byte]string, len(hashes))}
	for _, h := range hashes {
		sum, hexNorm, err := parseMD5(h)
		if err != nil {
			return nil, err
		}
		set.bySum[sum] = hexNorm
	}
	return set, nil
}

func parseMD5(h string) ([md5.Size]byte, string, error) {
	var sum [md5.Size]byte
	raw, err := hex.DecodeString(h)
	if err != nil || len(raw) != md5.Size {
		return sum, "", fmt.Errorf("无效的 MD5: %s", h)
	}
	copy(sum[:], raw)
	return sum, hex.EncodeToString(sum[:]), nil
}

type segment struct {
	length int
	start  uint64
	count  uint64
}

func buildPlan(minLen, maxLen int, cardinality int) ([]segment, uint64, error) {
	if minLen < 0 || maxLen < minLen {
		return nil, 0, fmt.Errorf("长度范围无效: min=%d max=%d", minLen, maxLen)
	}
	if maxLen > maxLength {
		return nil, 0, fmt.Errorf("最大长度不能超过 %d", maxLength)
	}
	if cardinality <= 0 {
		return nil, 0, fmt.Errorf("字符集为空")
	}
	var total uint64
	plan := make([]segment, 0, maxLen-minLen+1)
	for length := minLen; length <= maxLen; length++ {
		count, ok := powUint(uint64(cardinality), length)
		if !ok || total > math.MaxUint64-count {
			return nil, 0, fmt.Errorf("搜索空间超过 uint64，请缩小字符集或长度")
		}
		plan = append(plan, segment{length: length, start: total, count: count})
		total += count
	}
	if total == 0 {
		return nil, 0, fmt.Errorf("搜索空间为空")
	}
	return plan, total, nil
}

func powUint(base uint64, exp int) (uint64, bool) {
	if exp == 0 {
		return 1, true
	}
	var r uint64 = 1
	for i := 0; i < exp; i++ {
		if base != 0 && r > math.MaxUint64/base {
			return 0, false
		}
		r *= base
	}
	return r, true
}

func maskSpace(slots []slot) (uint64, error) {
	var total uint64 = 1
	for _, s := range slots {
		n := uint64(len(s.choices))
		if n == 0 || total > math.MaxUint64/n {
			return 0, fmt.Errorf("掩码搜索空间超过 uint64")
		}
		total *= n
	}
	return total, nil
}

func locate(plan []segment, idx uint64) (length int, offset uint64) {
	for _, seg := range plan {
		if idx < seg.start+seg.count {
			return seg.length, idx - seg.start
		}
	}
	return 0, 0
}

func fillChars(dst []byte, chars [][]byte, offset uint64, length int) int {
	base := uint64(len(chars))
	var digits [maxLength]uint64
	for i := length - 1; i >= 0; i-- {
		digits[i] = offset % base
		offset /= base
	}
	n := 0
	for i := 0; i < length; i++ {
		c := chars[digits[i]]
		copy(dst[n:], c)
		n += len(c)
	}
	return n
}

func fillSingleByte(dst []byte, charset []byte, offset uint64) {
	base := uint64(len(charset))
	for i := len(dst) - 1; i >= 0; i-- {
		dst[i] = charset[offset%base]
		offset /= base
	}
}

func fillMask(dst []byte, slots []slot, offset uint64) int {
	var pick [maxLength]uint64
	for i := len(slots) - 1; i >= 0; i-- {
		n := uint64(len(slots[i].choices))
		pick[i] = offset % n
		offset /= n
	}
	written := 0
	for i, s := range slots {
		c := s.choices[pick[i]]
		copy(dst[written:], c)
		written += len(c)
	}
	return written
}

func maxBytes(chars [][]byte, length int) int {
	wide := 1
	for _, c := range chars {
		if len(c) > wide {
			wide = len(c)
		}
	}
	return wide * length
}

func singleByteSet(chars [][]byte) ([]byte, bool) {
	out := make([]byte, len(chars))
	for i, c := range chars {
		if len(c) != 1 {
			return nil, false
		}
		out[i] = c[0]
	}
	return out, true
}

// Search hashes every candidate until the context is cancelled or the space is exhausted.
func Search(ctx context.Context, cfg Config) (Result, error) {
	if cfg.Session != nil {
		liveTried.Store(cfg.Session.Progress().Tried)
	} else {
		liveTried.Store(0)
	}
	targets, err := compileTargets(cfg.Hashes)
	if err != nil {
		return Result{}, err
	}
	var res Result
	var err2 error
	if cfg.Wordlist != "" {
		res, err2 = searchDict(ctx, cfg, targets)
	} else if cfg.Mask != "" {
		res, err2 = searchMask(ctx, cfg, targets)
	} else {
		res, err2 = searchBrute(ctx, cfg, targets)
	}
	if err2 != nil {
		return res, err2
	}
	if res.Interrupted && cfg.Session != nil {
		_ = cfg.Session.MarkInterrupted(res.Progress)
	}
	return res, nil
}

func searchBrute(ctx context.Context, cfg Config, targets *targetSet) (Result, error) {
	chars, err := parseCharset(cfg.Charset)
	if err != nil {
		return Result{}, err
	}
	plan, total, err := buildPlan(cfg.Min, cfg.Max, len(chars))
	if err != nil {
		return Result{}, err
	}
	flat, single := singleByteSet(chars)
	width := maxBytes(chars, cfg.Max)
	filler := func(buf []byte, idx uint64) int {
		length, offset := locate(plan, idx)
		body := buf[len(cfg.Prefix):]
		var n int
		if length == 0 {
			n = 0
		} else if single {
			fillSingleByte(body[:length], flat, offset)
			n = length
		} else {
			n = fillChars(body, chars, offset, length)
		}
		return assemble(buf, len(cfg.Prefix), n, cfg.Suffix)
	}
	bufSize := len(cfg.Prefix) + width + len(cfg.Suffix)
	if gpuSupported(cfg, single) {
		if ok, _ := initGPU(); ok {
			return runIndexedHybrid(ctx, cfg, targets, total, plan, flat, filler, bufSize)
		}
	}
	return runIndexed(ctx, cfg, targets, total, filler, bufSize)
}

func searchMask(ctx context.Context, cfg Config, targets *targetSet) (Result, error) {
	slots, err := parseMask(cfg.Mask)
	if err != nil {
		return Result{}, err
	}
	if len(slots) > maxLength {
		return Result{}, fmt.Errorf("掩码长度不能超过 %d", maxLength)
	}
	total, err := maskSpace(slots)
	if err != nil {
		return Result{}, err
	}
	width := 0
	for _, s := range slots {
		wide := 0
		for _, c := range s.choices {
			if len(c) > wide {
				wide = len(c)
			}
		}
		width += wide
	}
	return runIndexed(ctx, cfg, targets, total, func(buf []byte, idx uint64) int {
		n := fillMask(buf[len(cfg.Prefix):], slots, idx)
		return assemble(buf, len(cfg.Prefix), n, cfg.Suffix)
	}, len(cfg.Prefix)+width+len(cfg.Suffix))
}

func assemble(buf []byte, prefixLen, bodyLen int, suffix string) int {
	end := prefixLen + bodyLen
	copy(buf[end:], suffix)
	return end + len(suffix)
}

type filler func(buf []byte, idx uint64) int

func firstWorkerIndex(resume uint64, workerID, workers int) uint64 {
	w := uint64(workers)
	if resume == 0 {
		return uint64(workerID)
	}
	return resume + (uint64(workerID)-resume%w+w)%w
}

func runIndexed(ctx context.Context, cfg Config, targets *targetSet, total uint64, fill filler, bufSize int) (Result, error) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()

	workers := cfg.Workers
	if workers < 1 {
		workers = 1
	}
	if uint64(workers) > total {
		workers = int(total)
	}

	var stop atomic.Bool
	go func() {
		<-ctx.Done()
		stop.Store(true)
	}()

	var tried atomic.Uint64
	start := cfg.ResumeIndex
	baseTried := liveTried.Load()
	hits := make(chan Hit, 64)
	var wg sync.WaitGroup
	wg.Add(workers)
	reportProgress := func() {
		if cfg.Session == nil {
			return
		}
		idx := start + tried.Load()
		if idx > total {
			idx = total
		}
		cfg.Session.NoteProgress(ProgressSnapshot{
			Phase:      cfg.ResumePhase,
			Index:      idx,
			Tried:      baseTried + tried.Load(),
			PhaseLabel: cfg.Profile,
		})
	}
	for id := 0; id < workers; id++ {
		go func(id int) {
			defer wg.Done()
			buf := make([]byte, bufSize)
			copy(buf, cfg.Prefix)
			var local uint64
			flush := func() {
				if local > 0 {
					tried.Add(local)
					liveTried.Store(baseTried + tried.Load())
					local = 0
					reportProgress()
				}
			}
			for idx := firstWorkerIndex(start, id, workers); idx < total; idx += uint64(workers) {
				if local == 4096 {
					flush()
					if stop.Load() {
						return
					}
				}
				n := fill(buf, idx)
				sum := md5.Sum(buf[:n])
				local++
				if hexHash, ok := targets.bySum[sum]; ok {
					plain := string(buf[:n])
					select {
					case hits <- Hit{Hash: hexHash, Plain: plain}:
					case <-ctx.Done():
						flush()
						return
					}
				}
			}
			flush()
		}(id)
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
		Index: start + res.Tried,
		Tried: baseTried + res.Tried,
	}
	if ctx.Err() != nil && len(seen) < len(targets.bySum) {
		res.Interrupted = true
	}
	return res, nil
}

func searchDict(ctx context.Context, cfg Config, targets *targetSet) (Result, error) {
	f, err := openWordlist(cfg.Wordlist)
	if err != nil {
		return Result{}, err
	}
	defer f.Close()

	ctx, cancel := context.WithCancel(ctx)
	defer cancel()

	workers := cfg.Workers
	if workers < 1 {
		workers = 1
	}

	var stop atomic.Bool
	go func() {
		<-ctx.Done()
		stop.Store(true)
	}()

	lines := make(chan []byte, 1024)
	readErr := make(chan error, 1)
	var dictLine atomic.Uint64
	dictLine.Store(cfg.ResumeDictLine)
	go func() {
		defer close(lines)
		sc := bufio.NewScanner(f)
		sc.Buffer(make([]byte, 64*1024), 1024*1024)
		var lineNo uint64
		for sc.Scan() {
			if stop.Load() {
				readErr <- nil
				return
			}
			lineNo++
			if lineNo <= cfg.ResumeDictLine {
				continue
			}
			dictLine.Store(lineNo)
			line := sc.Bytes()
			if len(line) > 0 && line[len(line)-1] == '\r' {
				line = line[:len(line)-1]
			}
			cp := append([]byte(nil), line...)
			select {
			case lines <- cp:
			case <-ctx.Done():
				readErr <- nil
				return
			}
		}
		if err := sc.Err(); err != nil {
			readErr <- fmt.Errorf("读取字典: %w", err)
			return
		}
		readErr <- nil
	}()

	var tried atomic.Uint64
	baseTried := liveTried.Load()
	hits := make(chan Hit, 64)
	var wg sync.WaitGroup
	prefix := []byte(cfg.Prefix)
	suffix := []byte(cfg.Suffix)
	wg.Add(workers)
	for i := 0; i < workers; i++ {
		go func() {
			defer wg.Done()
			buf := make([]byte, 0, len(prefix)+64+len(suffix))
			for line := range lines {
				if stop.Load() {
					continue
				}
				buf = buf[:0]
				buf = append(buf, prefix...)
				buf = append(buf, line...)
				buf = append(buf, suffix...)
				sum := md5.Sum(buf)
				v := tried.Add(1)
				if v&4095 == 0 {
					liveTried.Store(baseTried + v)
				}
				if cfg.Session != nil && v&65535 == 0 {
					cfg.Session.NoteProgress(ProgressSnapshot{
						DictLine: dictLine.Load(),
						Tried:    baseTried + v,
					})
				}
				if hexHash, ok := targets.bySum[sum]; ok {
					select {
					case hits <- Hit{Hash: hexHash, Plain: string(buf)}:
					case <-ctx.Done():
						return
					}
				}
			}
		}()
	}
	go func() {
		wg.Wait()
		close(hits)
	}()

	res := Result{}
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
		DictLine: dictLine.Load(),
		Tried:    baseTried + res.Tried,
	}
	if ctx.Err() != nil {
		res.Interrupted = true
	}
	if err := <-readErr; err != nil {
		return res, err
	}
	return res, nil
}

func openWordlist(path string) (io.ReadCloser, error) {
	if path == "-" {
		return io.NopCloser(os.Stdin), nil
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("打开字典: %w", err)
	}
	return f, nil
}
