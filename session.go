package main

import (
	"crypto/md5"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

const sessionVersion = 1

const checkpointEveryCandidates = 1 << 20 // 1M

// RunSnapshot is the search configuration stored for resume validation.
type RunSnapshot struct {
	Mode     string   `json:"mode"`
	Profile  string   `json:"profile,omitempty"`
	Charset  string   `json:"charset,omitempty"`
	Min      int      `json:"min,omitempty"`
	Max      int      `json:"max,omitempty"`
	Mask     string   `json:"mask,omitempty"`
	Wordlist string   `json:"wordlist,omitempty"`
	Prefix   string   `json:"prefix,omitempty"`
	Suffix   string   `json:"suffix,omitempty"`
	Targets  []string `json:"targets"`
}

// ProgressSnapshot is resumable search position.
type ProgressSnapshot struct {
	Phase      int    `json:"phase"`
	Index      uint64 `json:"index"`
	DictLine   uint64 `json:"dict_line"`
	Tried      uint64 `json:"tried"`
	Done       bool   `json:"done"`
	PhaseLabel string `json:"phase_label,omitempty"`
}

// SessionState is persisted to disk as JSON.
type SessionState struct {
	Version   int              `json:"version"`
	Updated   time.Time        `json:"updated"`
	ConfigKey string           `json:"config_key"`
	Run       RunSnapshot      `json:"run"`
	Progress  ProgressSnapshot `json:"progress"`
	Hits      []Hit            `json:"hits"`
}

// Session writes a log file and periodically saves state.
type Session struct {
	statePath string
	logPath   string
	log       *os.File
	enabled   bool

	mu    sync.Mutex
	state SessionState

	lastSave      time.Time
	lastIndex     uint64
	checkpointMux sync.Mutex
}

func newSession(statePath, logPath string, enabled bool) (*Session, error) {
	if !enabled {
		return &Session{enabled: false}, nil
	}
	if statePath == "" {
		statePath = "fxxkmd5.state.json"
	}
	if logPath == "" {
		logPath = "fxxkmd5.log"
	}
	logF, err := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return nil, fmt.Errorf("打开日志: %w", err)
	}
	return &Session{
		statePath: statePath,
		logPath:   logPath,
		log:       logF,
		enabled:   true,
	}, nil
}

func (s *Session) Close() error {
	if s == nil || !s.enabled || s.log == nil {
		return nil
	}
	return s.log.Close()
}

func (s *Session) Logf(format string, args ...any) {
	if s == nil || !s.enabled {
		return
	}
	line := fmt.Sprintf("%s %s\n", time.Now().Format("2006-01-02 15:04:05"), fmt.Sprintf(format, args...))
	_, _ = s.log.WriteString(line)
}

func buildConfigKey(run RunSnapshot) string {
	targets := append([]string(nil), run.Targets...)
	sort.Strings(targets)
	run.Targets = targets
	raw, _ := json.Marshal(run)
	sum := md5.Sum(raw)
	return hex.EncodeToString(sum[:])
}

func (s *Session) Init(run RunSnapshot) {
	if s == nil || !s.enabled {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.state = SessionState{
		Version:   sessionVersion,
		ConfigKey: buildConfigKey(run),
		Run:       run,
		Progress:  ProgressSnapshot{},
		Hits:      nil,
	}
	s.persistLocked()
	s.Logf("会话开始 mode=%s profile=%s targets=%d state=%s", run.Mode, run.Profile, len(run.Targets), s.statePath)
}

func loadSession(path string) (SessionState, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return SessionState{}, err
	}
	var st SessionState
	if err := json.Unmarshal(data, &st); err != nil {
		return SessionState{}, fmt.Errorf("解析状态文件: %w", err)
	}
	if st.Version != sessionVersion {
		return SessionState{}, fmt.Errorf("不支持的状态文件版本 %d", st.Version)
	}
	return st, nil
}

func (s *Session) Restore(path string, run RunSnapshot) (SessionState, error) {
	st, err := loadSession(path)
	if err != nil {
		return SessionState{}, err
	}
	key := buildConfigKey(run)
	if st.ConfigKey != key {
		return SessionState{}, fmt.Errorf("状态文件与当前参数不匹配（目标/模式/字符集等已变），请删掉 %s 或改用相同参数", path)
	}
	if st.Progress.Done {
		return SessionState{}, fmt.Errorf("状态文件标记为已完成，无需 -resume")
	}
	s.mu.Lock()
	s.state = st
	s.mu.Unlock()
	s.Logf("从检查点继续 phase=%d index=%s dict_line=%d tried=%s hits=%d",
		st.Progress.Phase, formatUint(st.Progress.Index), st.Progress.DictLine, formatUint(st.Progress.Tried), len(st.Hits))
	return st, nil
}

func (s *Session) Progress() ProgressSnapshot {
	if s == nil || !s.enabled {
		return ProgressSnapshot{}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.state.Progress
}

func (s *Session) Hits() []Hit {
	if s == nil || !s.enabled {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]Hit(nil), s.state.Hits...)
}

func (s *Session) RecordHit(hit Hit) {
	if s == nil || !s.enabled {
		return
	}
	s.mu.Lock()
	for _, h := range s.state.Hits {
		if h.Hash == hit.Hash {
			s.mu.Unlock()
			return
		}
	}
	s.state.Hits = append(s.state.Hits, hit)
	s.state.Updated = time.Now()
	s.mu.Unlock()
	s.Logf("命中 %s:%s", hit.Hash, hit.Plain)
	s.persist()
}

func (s *Session) UpdateProgress(p ProgressSnapshot) {
	if s == nil || !s.enabled {
		return
	}
	s.mu.Lock()
	s.state.Progress = p
	s.state.Updated = time.Now()
	s.mu.Unlock()
}

// NoteProgress may flush state when enough work has passed since last save.
func (s *Session) NoteProgress(p ProgressSnapshot) {
	if s == nil || !s.enabled {
		return
	}
	s.UpdateProgress(p)
	s.mu.Lock()
	advance := p.Index > s.lastIndex && p.Index-s.lastIndex >= checkpointEveryCandidates
	timed := time.Since(s.lastSave) >= 5*time.Second
	s.mu.Unlock()
	if advance || timed {
		s.checkpoint(p)
	}
}

func (s *Session) checkpoint(p ProgressSnapshot) {
	if s == nil || !s.enabled {
		return
	}
	if !s.checkpointMux.TryLock() {
		return
	}
	defer s.checkpointMux.Unlock()
	s.mu.Lock()
	s.state.Progress = p
	s.lastIndex = p.Index
	s.lastSave = time.Now()
	s.mu.Unlock()
	if err := s.persist(); err != nil {
		_, _ = fmt.Fprintf(os.Stderr, "警告: 保存进度失败: %v\n", err)
		return
	}
	s.Logf("检查点 phase=%d index=%s tried=%s", p.Phase, formatUint(p.Index), formatUint(p.Tried))
}

func (s *Session) persist() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.persistLocked()
}

func (s *Session) persistLocked() error {
	if !s.enabled {
		return nil
	}
	s.state.Version = sessionVersion
	s.state.Updated = time.Now()
	data, err := json.MarshalIndent(s.state, "", "  ")
	if err != nil {
		return err
	}
	dir := filepath.Dir(s.statePath)
	if dir != "." && dir != "" {
		_ = os.MkdirAll(dir, 0o755)
	}
	tmp := s.statePath + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, s.statePath)
}

func (s *Session) MarkInterrupted(p ProgressSnapshot) error {
	if s == nil || !s.enabled {
		return nil
	}
	s.mu.Lock()
	s.state.Progress = p
	s.state.Updated = time.Now()
	s.mu.Unlock()
	s.Logf("已中断，进度已保存 phase=%d index=%s", p.Phase, formatUint(p.Index))
	return s.persist()
}

func (s *Session) MarkPaused(p ProgressSnapshot) error {
	if s == nil || !s.enabled {
		return nil
	}
	s.mu.Lock()
	s.state.Progress = p
	s.state.Updated = time.Now()
	s.mu.Unlock()
	s.Logf("本轮结束，进度已保存 phase=%d index=%s", p.Phase, formatUint(p.Index))
	return s.persist()
}

func (s *Session) MarkDone() error {
	if s == nil || !s.enabled {
		return nil
	}
	s.mu.Lock()
	s.state.Progress.Done = true
	s.state.Updated = time.Now()
	s.mu.Unlock()
	s.Logf("搜索结束，全部阶段完成")
	if err := s.persist(); err != nil {
		return err
	}
	return nil
}

func pendingFromHits(targets []string, hits []Hit) []string {
	found := make(map[string]struct{}, len(hits))
	for _, h := range hits {
		found[strings.ToLower(h.Hash)] = struct{}{}
	}
	var pending []string
	for _, t := range targets {
		_, hex, err := parseMD5(t)
		if err != nil {
			pending = append(pending, t)
			continue
		}
		if _, ok := found[hex]; ok {
			continue
		}
		pending = append(pending, hex)
	}
	return pending
}