package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

type WatchConfig struct {
	DebounceMs int `json:"debounceMs"`
	MaxWaitMs  int `json:"maxWaitMs"`
}

type Config struct {
	Version                 int         `json:"version"`
	RecentRepos             []string    `json:"recentRepos"`
	LastRepo                string      `json:"lastRepo"`
	OpenRepos               []string    `json:"openRepos"`
	HistoryShowRemote       bool        `json:"historyShowRemote"`
	HistoryOrder            string      `json:"historyOrder"`
	Theme                   string      `json:"theme"`
	FollowSystemPreferences bool        `json:"followSystemPreferences"`
	DiffLayout              string      `json:"diffLayout"`
	SidebarWidth            float64     `json:"sidebarWidth"`
	HistorySplit            float64     `json:"historySplit"`
	WorkcopySplit           float64     `json:"workcopySplit"`
	RecentCommitMessages    []string    `json:"recentCommitMessages"`
	Watch                   WatchConfig `json:"watch"`
}

type configNotice uint8

const (
	configNoticeNone configNotice = iota
	configNoticeRepaired
	configNoticeNewer
)

func defaultConfig() Config {
	return Config{
		Version:              1,
		RecentRepos:          []string{},
		OpenRepos:            []string{},
		HistoryShowRemote:    true,
		HistoryOrder:         "date",
		Theme:                "system",
		DiffLayout:           "split",
		SidebarWidth:         260,
		HistorySplit:         0.45,
		WorkcopySplit:        0.48,
		RecentCommitMessages: []string{},
		Watch: WatchConfig{
			DebounceMs: 3000,
			MaxWaitMs:  15000,
		},
	}
}

func normalizeConfig(cfg Config) Config {
	def := defaultConfig()
	if cfg.Version < 1 {
		cfg.Version = 1
	}
	switch cfg.Theme {
	case "system", "light", "dark":
	default:
		cfg.Theme = def.Theme
	}
	switch cfg.DiffLayout {
	case "split", "unified":
	default:
		cfg.DiffLayout = def.DiffLayout
	}
	cfg.SidebarWidth = clampConfigFloat(cfg.SidebarWidth, def.SidebarWidth, 180, 480)
	cfg.HistorySplit = clampConfigFloat(cfg.HistorySplit, def.HistorySplit, 0.25, 0.8)
	cfg.WorkcopySplit = clampConfigFloat(cfg.WorkcopySplit, def.WorkcopySplit, 0.3, 0.75)
	if cfg.Watch.DebounceMs != 0 {
		cfg.Watch.DebounceMs = clampConfigInt(cfg.Watch.DebounceMs, 500, 30000)
		cfg.Watch.MaxWaitMs = clampConfigInt(cfg.Watch.MaxWaitMs, 1000, 120000)
		if cfg.Watch.MaxWaitMs < cfg.Watch.DebounceMs {
			cfg.Watch.MaxWaitMs = cfg.Watch.DebounceMs
		}
	}
	cfg.RecentRepos = cleanRecentRepos(cfg.RecentRepos)
	cfg.OpenRepos = cleanOpenRepos(cfg.OpenRepos)
	switch cfg.HistoryOrder {
	case "date", "ancestor":
	default:
		cfg.HistoryOrder = def.HistoryOrder
	}
	if cfg.LastRepo != "" {
		cfg.LastRepo = filepath.Clean(cfg.LastRepo)
	}
	cfg.RecentCommitMessages = cleanRecentCommitMessages(cfg.RecentCommitMessages)
	return cfg
}

func clampConfigFloat(v, fallback, lo, hi float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return fallback
	}
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func clampConfigInt(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func cleanRecentRepos(repos []string) []string {
	return cleanRepoPaths(repos, 10)
}

func cleanOpenRepos(repos []string) []string {
	return cleanRepoPaths(repos, 20)
}

func cleanRepoPaths(repos []string, limit int) []string {
	out := make([]string, 0, min(len(repos), limit))
	seen := make(map[string]bool, len(repos))
	for _, repo := range repos {
		repo = strings.TrimSpace(repo)
		if repo == "" {
			continue
		}
		repo = filepath.Clean(repo)
		if seen[repo] {
			continue
		}
		seen[repo] = true
		out = append(out, repo)
		if len(out) == limit {
			break
		}
	}
	return out
}

const maxRecentCommitMessages = 8

func cleanRecentCommitMessages(messages []string) []string {
	out := make([]string, 0, min(len(messages), maxRecentCommitMessages))
	seen := make(map[string]bool, len(messages))
	for _, message := range messages {
		message = strings.TrimSpace(message)
		if message == "" || seen[message] {
			continue
		}
		seen[message] = true
		out = append(out, message)
		if len(out) == maxRecentCommitMessages {
			break
		}
	}
	return out
}

func rememberCommitMessage(history []string, message string) []string {
	message = strings.TrimSpace(message)
	if message == "" {
		return cleanRecentCommitMessages(history)
	}
	return cleanRecentCommitMessages(append([]string{message}, history...))
}

func configPathFrom(dir string) string {
	return filepath.Join(dir, "config.json")
}

func defaultConfigDir() (string, error) {
	if dir := os.Getenv("LITHE_CONFIG_DIR"); dir != "" {
		return dir, nil
	}
	base, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(base, "lithe"), nil
}

// decodeConfigField keeps the current default when the field is absent,
// the wrong JSON type, or null.
func decodeConfigField[T any](fields map[string]json.RawMessage, name string, dst *T) {
	raw, ok := fields[name]
	if !ok {
		return
	}
	v := *dst
	if err := json.Unmarshal(raw, &v); err == nil {
		*dst = v
	}
}

func loadConfigAt(path string, now time.Time) (Config, configNotice) {
	def := defaultConfig()
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return def, configNoticeNone
		}
		backupConfigFile(path, now)
		return def, configNoticeRepaired
	}

	var fields map[string]json.RawMessage
	if err := json.Unmarshal(data, &fields); err != nil || fields == nil {
		backupConfigFile(path, now)
		return def, configNoticeRepaired
	}

	cfg := def
	if raw, ok := fields["version"]; ok {
		v := cfg.Version
		if err := json.Unmarshal(raw, &v); err == nil {
			if v > 1 {
				backupConfigFile(path, now)
				return def, configNoticeNewer
			}
			cfg.Version = v
		}
	}
	decodeConfigField(fields, "recentRepos", &cfg.RecentRepos)
	decodeConfigField(fields, "lastRepo", &cfg.LastRepo)
	decodeConfigField(fields, "openRepos", &cfg.OpenRepos)
	decodeConfigField(fields, "historyShowRemote", &cfg.HistoryShowRemote)
	decodeConfigField(fields, "historyOrder", &cfg.HistoryOrder)
	decodeConfigField(fields, "theme", &cfg.Theme)
	decodeConfigField(fields, "followSystemPreferences", &cfg.FollowSystemPreferences)
	decodeConfigField(fields, "diffLayout", &cfg.DiffLayout)
	decodeConfigField(fields, "sidebarWidth", &cfg.SidebarWidth)
	decodeConfigField(fields, "historySplit", &cfg.HistorySplit)
	decodeConfigField(fields, "workcopySplit", &cfg.WorkcopySplit)
	decodeConfigField(fields, "recentCommitMessages", &cfg.RecentCommitMessages)

	if raw, ok := fields["watch"]; ok {
		var watch map[string]json.RawMessage
		if err := json.Unmarshal(raw, &watch); err == nil {
			decodeConfigField(watch, "debounceMs", &cfg.Watch.DebounceMs)
			decodeConfigField(watch, "maxWaitMs", &cfg.Watch.MaxWaitMs)
		}
	}

	return normalizeConfig(cfg), configNoticeNone
}

func backupConfigFile(path string, now time.Time) {
	base := path + ".bak-" + now.Format("20060102-150405")
	for suffix := 1; ; suffix++ {
		name := base
		if suffix > 1 {
			name = fmt.Sprintf("%s-%d", base, suffix)
		}
		if _, err := os.Stat(name); err == nil {
			continue
		}
		_ = os.Rename(path, name)
		return
	}
}

func saveConfigAtomic(path string, cfg Config) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')

	f, err := os.CreateTemp(dir, "config.json.tmp-*")
	if err != nil {
		return err
	}
	tmp := f.Name()
	removeTemp := func() {
		_ = f.Close()
		_ = os.Remove(tmp)
	}
	if _, err := f.Write(data); err != nil {
		removeTemp()
		return err
	}
	if err := f.Sync(); err != nil {
		removeTemp()
		return err
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

// configSaver coalesces settings changes into one background write after the
// first change of a window. A later Set inside the window does not restart it.
type configSaver struct {
	path  string
	delay time.Duration
	write func(string, Config) error

	mu     sync.Mutex
	latest Config
	dirty  bool
	closed bool

	wake     chan struct{}
	flushReq chan chan error
	closeReq chan chan error
	done     chan struct{}
}

func newConfigSaver(path string, initial Config, delay time.Duration,
	write func(string, Config) error) *configSaver {
	s := &configSaver{
		path:     path,
		delay:    delay,
		write:    write,
		latest:   cloneConfig(initial),
		wake:     make(chan struct{}, 1),
		flushReq: make(chan chan error),
		closeReq: make(chan chan error, 1),
		done:     make(chan struct{}),
	}
	go s.loop()
	return s
}

func cloneConfig(cfg Config) Config {
	cfg.RecentRepos = append([]string{}, cfg.RecentRepos...)
	cfg.OpenRepos = append([]string{}, cfg.OpenRepos...)
	cfg.RecentCommitMessages = append([]string{}, cfg.RecentCommitMessages...)
	return cfg
}

func (s *configSaver) Set(cfg Config) {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return
	}
	s.latest = cloneConfig(cfg)
	s.dirty = true
	s.mu.Unlock()
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

func (s *configSaver) hasDirty() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.dirty
}

func (s *configSaver) take() (Config, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.dirty {
		return Config{}, false
	}
	s.dirty = false
	return s.latest, true
}

func (s *configSaver) writeLatest() error {
	cfg, ok := s.take()
	if !ok {
		return nil
	}
	if err := s.write(s.path, cfg); err != nil {
		fmt.Fprintf(os.Stderr, "lithe: 保存配置失败: %v\n", err)
		return err
	}
	return nil
}

func (s *configSaver) loop() {
	defer close(s.done)

	var timer *time.Timer
	var timerC <-chan time.Time
	stopTimer := func() {
		if timer == nil {
			return
		}
		if !timer.Stop() {
			select {
			case <-timer.C:
			default:
			}
		}
		timer = nil
		timerC = nil
	}

	for {
		select {
		case <-s.wake:
			if timer == nil && s.hasDirty() {
				timer = time.NewTimer(s.delay)
				timerC = timer.C
			}
		case <-timerC:
			timer = nil
			timerC = nil
			_ = s.writeLatest()
		case ack := <-s.flushReq:
			stopTimer()
			ack <- s.writeLatest()
		case ack := <-s.closeReq:
			stopTimer()
			ack <- s.writeLatest()
			return
		}
	}
}

func (s *configSaver) Flush(ctx context.Context) error {
	s.mu.Lock()
	closed := s.closed
	s.mu.Unlock()
	if closed {
		return context.Canceled
	}

	ack := make(chan error, 1)
	select {
	case s.flushReq <- ack:
	case <-s.done:
		return context.Canceled
	case <-ctx.Done():
		return ctx.Err()
	}
	select {
	case err := <-ack:
		return err
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (s *configSaver) Close(ctx context.Context) error {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return context.Canceled
	}
	s.closed = true
	s.mu.Unlock()

	ack := make(chan error, 1)
	s.closeReq <- ack
	select {
	case err := <-ack:
		select {
		case <-s.done:
			return err
		case <-ctx.Done():
			return ctx.Err()
		}
	case <-ctx.Done():
		return ctx.Err()
	}
}
