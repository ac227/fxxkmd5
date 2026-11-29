package main

import (
	"bufio"
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"runtime"
	"strings"
	"sync/atomic"
	"time"
)

func main() {
	os.Exit(run(os.Args[1:]))
}

func run(args []string) int {
	fs := flag.NewFlagSet("fxxkmd5", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	var (
		hashFlags multiFlag
		hashFile  = fs.String("hash-file", "", "哈希文件，每行一个 MD5，# 开头为注释")
		wordlist  = fs.String("w", "", "字典文件，- 表示标准输入")
		profile   = fs.String("profile", "common", "暴力多阶段: single string quick common deep；list 查看")
		charset   = fs.String("c", "lower,digit", "字符集（-profile single 时有效）")
		mask      = fs.String("mask", "", "掩码，设置后忽略 -c/-min/-max 与 -profile")
		minLen    = fs.Int("min", 1, "最短长度（-profile single 时有效）")
		maxLen    = fs.Int("max", 4, "最长长度（-profile single 时有效）")
		prefix    = fs.String("prefix", "", "拼在候选前面再计算 MD5")
		suffix    = fs.String("suffix", "", "拼在候选后面再计算 MD5")
		workers   = fs.Int("t", runtime.NumCPU(), "CPU 并发数")
		useGPU    = fs.Bool("gpu", false, "macOS Apple Silicon：Metal GPU 与 CPU 一起搜")
		gpuBatch  = fs.Uint("gpu-batch", 1<<19, "GPU 每批候选数")
		outPath       = fs.String("o", "", "把命中追加写入该文件")
		statePath     = fs.String("state", "fxxkmd5.state.json", "断点进度文件")
		logPath       = fs.String("log", "fxxkmd5.log", "运行日志")
		resume        = fs.Bool("resume", false, "从 -state 文件继续上次进度")
		noCheckpoint  = fs.Bool("no-checkpoint", false, "不写入进度与日志")
		quiet         = fs.Bool("q", false, "不显示进度，只输出原文")
	)
	fs.Var(&hashFlags, "hash", "目标 MD5，可重复指定")
	fs.Usage = func() { fmt.Fprint(os.Stderr, usageText) }
	if err := fs.Parse(args); err != nil {
		if err == flag.ErrHelp {
			return 0
		}
		return 2
	}

	if strings.EqualFold(strings.TrimSpace(*profile), "list") {
		printProfileList(os.Stderr)
		return 0
	}

	hashes := append([]string{}, hashFlags...)
	hashes = append(hashes, fs.Args()...)
	if *hashFile != "" {
		fromFile, err := readHashFile(*hashFile)
		if err != nil {
			fmt.Fprintf(os.Stderr, "错误: %v\n", err)
			return 2
		}
		hashes = append(hashes, fromFile...)
	}
	if len(hashes) == 0 {
		fs.Usage()
		return 2
	}

	phases, err := resolveProfile(*profile)
	if err != nil {
		fmt.Fprintf(os.Stderr, "错误: %v\n", err)
		return 2
	}

	useProfile := len(phases) > 0 && *mask == "" && *wordlist == ""

	checkpoint := !*noCheckpoint && *wordlist != "-"
	session, err := newSession(*statePath, *logPath, checkpoint)
	if err != nil {
		fmt.Fprintf(os.Stderr, "错误: %v\n", err)
		return 2
	}
	defer session.Close()

	runMode := "brute"
	switch {
	case *wordlist != "":
		runMode = "dict"
	case *mask != "":
		runMode = "mask"
	case useProfile:
		runMode = "profile"
	}
	runSnap := RunSnapshot{
		Mode:     runMode,
		Profile:  *profile,
		Charset:  *charset,
		Min:      *minLen,
		Max:      *maxLen,
		Mask:     *mask,
		Wordlist: *wordlist,
		Prefix:   *prefix,
		Suffix:   *suffix,
		Targets:  append([]string(nil), hashes...),
	}
	if *wordlist == "-" && !*noCheckpoint {
		fmt.Fprintln(os.Stderr, "注意: 字典来自标准输入时无法断点续跑，已跳过进度文件")
	}

	var resumeProgress ProgressSnapshot
	if *resume {
		st, err := session.Restore(*statePath, runSnap)
		if err != nil {
			fmt.Fprintf(os.Stderr, "错误: %v\n", err)
			return 2
		}
		resumeProgress = st.Progress
		hashes = pendingFromHits(runSnap.Targets, st.Hits)
		if len(hashes) == 0 && len(st.Hits) > 0 {
			fmt.Fprintln(os.Stderr, "目标已全部命中，无需继续")
			for _, h := range st.Hits {
				line := h.Plain
				if !*quiet {
					line = h.Hash + ":" + h.Plain
				}
				fmt.Println(line)
			}
			return 0
		}
		if !*quiet {
			fmt.Fprintf(os.Stderr, "续跑: 阶段 %d  索引 %s  已尝试 %s  未解 %d\n",
				resumeProgress.Phase+1, formatUint(resumeProgress.Index), formatUint(resumeProgress.Tried), len(hashes))
		}
	} else {
		if checkpoint {
			session.Init(runSnap)
			if _, err := os.Stat(*statePath); err == nil && !*quiet {
				fmt.Fprintf(os.Stderr, "提示: 发现已有进度文件，可用 -resume 接续；本次将重新开始并覆盖 %s\n", *statePath)
			}
		}
	}

	var out io.WriteCloser
	if *outPath != "" {
		f, err := os.OpenFile(*outPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
		if err != nil {
			fmt.Fprintf(os.Stderr, "错误: %v\n", err)
			return 2
		}
		defer f.Close()
		out = f
	}

	mode := "暴力"
	switch {
	case *wordlist != "":
		mode = "字典"
	case *mask != "":
		mode = "掩码"
	case useProfile:
		mode = "暴力(" + *profile + ")"
	default:
		if *mask == "" && *wordlist == "" {
			mode = "暴力(single)"
		}
	}
	if *useGPU {
		if ok, msg := initGPU(); ok {
			fmt.Fprintf(os.Stderr, "GPU %s + CPU ×%d\n", msg, *workers)
		} else {
			fmt.Fprintf(os.Stderr, "GPU 不可用: %s（仅 CPU）\n", msg)
		}
	}
	if !*quiet {
		fmt.Fprintf(os.Stderr, "模式 %s  并发 %d  目标 %d 个\n", mode, *workers, len(hashes))
		if *prefix != "" || *suffix != "" {
			fmt.Fprintf(os.Stderr, "计算 MD5(%s + 候选 + %s)\n", quoteArg(*prefix), quoteArg(*suffix))
		}
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()

	started := time.Now()
	progressDone := make(chan struct{})
	var tried func() uint64
	cfg := Config{
		Hashes:         hashes,
		Wordlist:       *wordlist,
		Charset:        *charset,
		Mask:           *mask,
		Min:            *minLen,
		Max:            *maxLen,
		Prefix:         *prefix,
		Suffix:         *suffix,
		Workers:        *workers,
		GPU:            *useGPU,
		GPUBatch:       uint64(*gpuBatch),
		Profile:        *profile,
		ResumePhase:    resumeProgress.Phase,
		ResumeIndex:    resumeProgress.Index,
		ResumeDictLine: resumeProgress.DictLine,
		Session:        session,
		OnHit: func(hit Hit) {
			session.RecordHit(hit)
			line := hit.Plain
			if !*quiet {
				line = hit.Hash + ":" + hit.Plain
			}
			fmt.Println(line)
			if out != nil {
				fmt.Fprintln(out, hit.Hash+":"+hit.Plain)
			}
		},
	}

	if *wordlist == "" && !*quiet {
		var total uint64
		var err error
		if useProfile {
			var partial bool
			total, partial, err = planProfileTotal(phases)
			if err != nil {
				fmt.Fprintf(os.Stderr, "错误: %v\n", err)
				return 2
			}
			if total > 0 {
				line := fmt.Sprintf("搜索空间 %s", formatUint(total))
				if partial {
					line += "（部分阶段未计入，实际更大）"
				}
				fmt.Fprintln(os.Stderr, line)
			}
		} else {
			total, err = planTotal(cfg)
			if err != nil {
				fmt.Fprintf(os.Stderr, "错误: %v\n", err)
				return 2
			}
			if total > 0 {
				fmt.Fprintf(os.Stderr, "搜索空间 %s\n", formatUint(total))
			}
		}
		if useProfile {
			fmt.Fprintf(os.Stderr, "共 %d 个阶段，未命中自动进入下一阶段\n", len(phases))
		}
	}

	holder := new(atomicTried)
	tried = holder.Load
	if !*quiet {
		go printProgress(progressDone, tried, started, cfg)
	}

	var res Result
	if useProfile {
		res, err = searchBruteProfile(ctx, cfg, phases, func(i int, ph BrutePhase) {
			if *quiet {
				return
			}
			space, e := phaseSpace(ph)
			if e != nil {
				fmt.Fprintf(os.Stderr, "\n阶段 %d/%d %s\n", i, len(phases), ph.Name)
				return
			}
			fmt.Fprintf(os.Stderr, "\n阶段 %d/%d %s  空间 %s\n", i, len(phases), ph.Name, formatUint(space))
		})
	} else {
		res, err = Search(ctx, cfg)
	}
	holder.n.Store(res.Tried)
	close(progressDone)
	if !*quiet {
		fmt.Fprintln(os.Stderr)
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "错误: %v\n", err)
		return 2
	}

	hits := res.Hits
	if checkpoint && session.enabled {
		hits = session.Hits()
	}
	totalHits := len(hits)
	remaining := len(pendingFromHits(runSnap.Targets, hits))
	if !*quiet {
		fmt.Fprintf(os.Stderr, "命中 %d，已尝试 %s，用时 %s\n", totalHits, formatUint(liveTried.Load()), time.Since(started).Round(time.Millisecond))
		if res.Interrupted && checkpoint {
			fmt.Fprintf(os.Stderr, "进度已写入 %s，日志 %s；使用 -resume 继续\n", *statePath, *logPath)
		}
	}
	if res.Interrupted {
		return 130
	}
	if checkpoint && session.enabled {
		if remaining == 0 {
			_ = session.MarkDone()
		} else if !res.Interrupted {
			_ = session.MarkPaused(res.Progress)
		}
	}
	if totalHits == 0 {
		return 1
	}
	if remaining > 0 {
		return 1
	}
	return 0
}

func planTotal(cfg Config) (uint64, error) {
	if cfg.Mask != "" {
		slots, err := parseMask(cfg.Mask)
		if err != nil {
			return 0, err
		}
		return maskSpace(slots)
	}
	chars, err := parseCharset(cfg.Charset)
	if err != nil {
		return 0, err
	}
	_, total, err := buildPlan(cfg.Min, cfg.Max, len(chars))
	return total, err
}

func countTargets(hashes []string) int {
	set, err := compileTargets(hashes)
	if err != nil {
		return len(hashes)
	}
	return len(set.bySum)
}

type atomicTried struct {
	n atomic.Uint64
}

func (a *atomicTried) Load() uint64 { return a.n.Load() }

func printProgress(done <-chan struct{}, tried func() uint64, started time.Time, cfg Config) {
	// Live numbers come from the process-wide reporter installed for this run.
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	var last uint64
	lastAt := started
	for {
		select {
		case <-done:
			return
		case now := <-ticker.C:
			current := liveTried.Load()
			if tried != nil && current == 0 {
				current = tried()
			}
			dt := now.Sub(lastAt).Seconds()
			rate := float64(current-last) / dt
			last = current
			lastAt = now
			fmt.Fprintf(os.Stderr, "\r已尝试 %s  速度 %s/s\033[K", formatUint(current), formatUint(uint64(rate)))
			_ = cfg
		}
	}
}

func readHashFile(path string) ([]string, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var hashes []string
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if i := strings.IndexByte(line, ':'); i > 0 && !strings.Contains(line[:i], " ") {
			// allow hash:anything lines; only the hash is used
			head := line[:i]
			if len(head) == 32 {
				line = head
			}
		}
		hashes = append(hashes, line)
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	return hashes, nil
}

func quoteArg(s string) string {
	if s == "" {
		return "\"\""
	}
	return s
}

func formatUint(n uint64) string {
	s := fmt.Sprintf("%d", n)
	if len(s) <= 3 {
		return s
	}
	var b strings.Builder
	pre := len(s) % 3
	if pre == 0 {
		pre = 3
	}
	b.WriteString(s[:pre])
	for i := pre; i < len(s); i += 3 {
		b.WriteByte(',')
		b.WriteString(s[i : i+3])
	}
	return b.String()
}

type multiFlag []string

func (m *multiFlag) String() string { return strings.Join(*m, ",") }

func (m *multiFlag) Set(v string) error {
	*m = append(*m, v)
	return nil
}

const usageText = `fxxkmd5 — 碰撞 MD5，找出哈希对应的原文

用法
  fxxkmd5 [选项] <md5>
  fxxkmd5 [选项] -hash-file hashes.txt

默认 -profile common，按多阶段暴力搜索。给出 -mask 时按掩码，-w 时按字典。
-profile list 查看各配置阶段。-profile single 时仅用 -c / -min / -max。
实际计算的是 MD5(prefix + 候选 + suffix)。命中输出到标准输出。

选项
  -hash string     目标 MD5，可重复
  -hash-file file  每行一个 MD5
  -profile name    暴力阶段：single string quick common(默认) deep；list 列出
                   string 仅大小写字母+数字
  -c string        字符集，默认 lower,digit（仅 single）
                   预设: digit lower upper alpha alnum string hex punct ascii
                   逗号组合预设；不含逗号且不是预设名时当作自定义字符
  -min int         最短长度，默认 1（仅 single）
  -max int         最长长度，默认 4（仅 single）
  -mask string     掩码。?d 数字 ?l 小写 ?u 大写 ?h 十六进制
                   ?s 符号 ?a 可见 ASCII ?? 表示字面问号
  -w file          字典路径，- 表示从标准输入读
  -prefix string   候选前缀（例如盐）
  -suffix string   候选后缀（例如盐）
  -t int           CPU 并发数，默认 CPU 核数
  -gpu             Apple Silicon：Metal 与 CPU 同时搜（单字节字符集暴力/掩码）
  -gpu-batch n     GPU 批大小，默认 524288
  -o file          追加写入 hash:原文
  -state file      断点进度 JSON，默认 fxxkmd5.state.json
  -log file        运行日志，默认 fxxkmd5.log
  -resume          从 -state 继续（参数须与上次一致）
  -no-checkpoint   不写进度与日志
  -q               只输出原文

示例
  fxxkmd5 a3ed502164b73fd6a248eeb148ee79fe
  fxxkmd5 -profile string a3ed502164b73fd6a248eeb148ee79fe
  fxxkmd5 -profile quick e10adc3949ba59abbe56e057f20f883e
  fxxkmd5 -profile single -c digit -min 6 -max 6 e10adc3949ba59abbe56e057f20f883e
  fxxkmd5 -mask 'ab?d?d' 749d7048edd2de31c2c7a88d4d196254
  fxxkmd5 -prefix '' -c lower,digit -min 1 -max 4 900150983cd24fb0d6963f7d28e17f72
  fxxkmd5 -w words.txt -q 900150983cd24fb0d6963f7d28e17f72

退出码: 0 全部命中, 1 有未命中, 2 参数错误, 130 中断（进度已保存）。Ctrl+C 后可 -resume 继续。
`
