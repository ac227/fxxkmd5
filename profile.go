package main

import (
	"context"
	"crypto/md5"
	"fmt"
	"io"
	"math"
	"strings"
)

// BrutePhase is one charset / length window in a profile.
type BrutePhase struct {
	Name    string
	Charset string
	Min     int
	Max     int
}

var bruteProfiles = map[string][]BrutePhase{
	"single": nil,
	"string": {
		{Name: "字母数字 1-6", Charset: "alnum", Min: 1, Max: 6},
		{Name: "字母数字 7 位", Charset: "alnum", Min: 7, Max: 7},
		{Name: "字母数字 8 位", Charset: "alnum", Min: 8, Max: 8},
	},
	"quick": {
		{Name: "纯数字 4-8", Charset: "digit", Min: 4, Max: 8},
		{Name: "小写 1-5", Charset: "lower", Min: 1, Max: 5},
		{Name: "小写+数字 1-6", Charset: "lower,digit", Min: 1, Max: 6},
	},
	"common": {
		{Name: "纯数字 1-8", Charset: "digit", Min: 1, Max: 8},
		{Name: "小写 1-6", Charset: "lower", Min: 1, Max: 6},
		{Name: "小写+数字 1-6", Charset: "lower,digit", Min: 1, Max: 6},
		{Name: "字母 1-5", Charset: "alpha", Min: 1, Max: 5},
		{Name: "大小写+数字 1-5", Charset: "alnum", Min: 1, Max: 5},
		{Name: "十六进制 1-8", Charset: "hex", Min: 1, Max: 8},
		{Name: "大写+数字 1-5", Charset: "upper,digit", Min: 1, Max: 5},
	},
	"deep": {
		{Name: "纯数字 1-10", Charset: "digit", Min: 1, Max: 10},
		{Name: "小写 1-8", Charset: "lower", Min: 1, Max: 8},
		{Name: "小写+数字 1-8", Charset: "lower,digit", Min: 1, Max: 8},
		{Name: "大小写+数字 1-7", Charset: "alnum", Min: 1, Max: 7},
		{Name: "十六进制 1-10", Charset: "hex", Min: 1, Max: 10},
		{Name: "可见 ASCII 1-4", Charset: "ascii", Min: 1, Max: 4},
		{Name: "字母数字+符号 1-5", Charset: "alnum,punct", Min: 1, Max: 5},
	},
}

func profileNames() string {
	return "single, string, quick, common, deep"
}

func resolveProfile(name string) ([]BrutePhase, error) {
	key := strings.ToLower(strings.TrimSpace(name))
	if key == "" {
		key = "common"
	}
	phases, ok := bruteProfiles[key]
	if !ok {
		return nil, fmt.Errorf("未知暴力配置 %q（可用: %s，或 -profile list 查看详情）", name, profileNames())
	}
	return phases, nil
}

func printProfileList(w io.Writer) {
	fmt.Fprintln(w, "暴力配置 -profile：")
	fmt.Fprintln(w, "  single  仅用 -c / -min / -max（不做多阶段）")
	for _, key := range []string{"string", "quick", "common", "deep"} {
		phases := bruteProfiles[key]
		fmt.Fprintf(w, "  %-7s %d 个阶段\n", key+":", len(phases))
		for i, ph := range phases {
			space, err := phaseSpace(ph)
			if err != nil {
				fmt.Fprintf(w, "    %d. %s  (%s len %d-%d) 空间: 无法估算\n", i+1, ph.Name, ph.Charset, ph.Min, ph.Max)
				continue
			}
			fmt.Fprintf(w, "    %d. %s  (%s len %d-%d) 空间: %s\n", i+1, ph.Name, ph.Charset, ph.Min, ph.Max, formatUint(space))
		}
	}
}

func phaseSpace(ph BrutePhase) (uint64, error) {
	chars, err := parseCharset(ph.Charset)
	if err != nil {
		return 0, err
	}
	_, total, err := buildPlan(ph.Min, ph.Max, len(chars))
	return total, err
}

func planProfileTotal(phases []BrutePhase) (uint64, bool, error) {
	var sum uint64
	partial := false
	for _, ph := range phases {
		n, err := phaseSpace(ph)
		if err != nil {
			partial = true
			continue
		}
		if sum > math.MaxUint64-n {
			return sum, true, nil
		}
		sum += n
	}
	return sum, partial, nil
}

func searchBruteProfile(ctx context.Context, cfg Config, phases []BrutePhase, onPhase func(i int, ph BrutePhase)) (Result, error) {
	if len(phases) == 0 {
		return Search(ctx, cfg)
	}

	targets, err := compileTargets(cfg.Hashes)
	if err != nil {
		return Result{}, err
	}
	if cfg.Session != nil {
		liveTried.Store(cfg.Session.Progress().Tried)
	} else {
		liveTried.Store(0)
	}

	var merged Result
	foundSums := make(map[[md5.Size]byte]struct{})
	pending := make(map[[md5.Size]byte]string, len(targets.bySum))
	for sum, hex := range targets.bySum {
		pending[sum] = hex
	}
	if cfg.Session != nil {
		for _, hit := range cfg.Session.Hits() {
			sum, _, err := parseMD5(hit.Hash)
			if err != nil {
				continue
			}
			foundSums[sum] = struct{}{}
			delete(pending, sum)
			merged.Hits = append(merged.Hits, hit)
		}
	}

	startPhase := cfg.ResumePhase
	if startPhase < 0 || startPhase >= len(phases) {
		startPhase = 0
	}

	for i, ph := range phases {
		if i < startPhase {
			continue
		}
		if len(pending) == 0 {
			break
		}
		select {
		case <-ctx.Done():
			merged.Interrupted = true
			merged.Progress = ProgressSnapshot{
				Phase:      i,
				Index:      cfg.ResumeIndex,
				Tried:      liveTried.Load(),
				PhaseLabel: ph.Name,
			}
			if cfg.Session != nil {
				_ = cfg.Session.MarkInterrupted(merged.Progress)
			}
			merged.Tried = liveTried.Load()
			return merged, nil
		default:
		}

		if onPhase != nil {
			onPhase(i+1, ph)
		}
		if cfg.Session != nil {
			cfg.Session.Logf("进入阶段 %d/%d %s", i+1, len(phases), ph.Name)
		}

		remain := make([]string, 0, len(pending))
		for _, hex := range pending {
			remain = append(remain, hex)
		}

		sub := cfg
		sub.Hashes = remain
		sub.Charset = ph.Charset
		sub.Min = ph.Min
		sub.Max = ph.Max
		sub.Mask = ""
		sub.Wordlist = ""
		sub.OnHit = nil
		sub.ResumePhase = i
		sub.ResumeIndex = 0
		if i == startPhase {
			sub.ResumeIndex = cfg.ResumeIndex
		}

		res, err := searchBrute(ctx, sub, targets.filterPending(pending))
		if err != nil {
			return merged, err
		}
		merged.Tried += res.Tried
		liveTried.Store(merged.Tried)
		cfg.ResumeIndex = 0

		if res.Interrupted || ctx.Err() != nil {
			merged.Interrupted = true
			merged.Progress = res.Progress
			merged.Progress.Phase = i
			merged.Progress.Tried = liveTried.Load()
			merged.Progress.PhaseLabel = ph.Name
			if cfg.Session != nil {
				_ = cfg.Session.MarkInterrupted(merged.Progress)
			}
			for _, hit := range res.Hits {
				sum, _, err := parseMD5(hit.Hash)
				if err != nil {
					continue
				}
				if _, ok := foundSums[sum]; ok {
					continue
				}
				foundSums[sum] = struct{}{}
				delete(pending, sum)
				merged.Hits = append(merged.Hits, hit)
				if cfg.OnHit != nil {
					cfg.OnHit(hit)
				}
			}
			return merged, nil
		}

		for _, hit := range res.Hits {
			sum, _, err := parseMD5(hit.Hash)
			if err != nil {
				continue
			}
			if _, ok := foundSums[sum]; ok {
				continue
			}
			foundSums[sum] = struct{}{}
			delete(pending, sum)
			merged.Hits = append(merged.Hits, hit)
			if cfg.OnHit != nil {
				cfg.OnHit(hit)
			}
		}

		if cfg.Session != nil {
			next := ProgressSnapshot{
				Phase: i + 1,
				Index: 0,
				Tried: liveTried.Load(),
			}
			cfg.Session.UpdateProgress(next)
			_ = cfg.Session.persist()
			cfg.Session.Logf("阶段 %d 完成，进入下一阶段", i+1)
		}
	}

	merged.Progress = ProgressSnapshot{
		Phase: len(phases),
		Tried: liveTried.Load(),
	}
	return merged, nil
}

func (t *targetSet) filterPending(pending map[[md5.Size]byte]string) *targetSet {
	out := &targetSet{bySum: make(map[[md5.Size]byte]string, len(pending))}
	for sum, hex := range pending {
		out.bySum[sum] = hex
	}
	return out
}