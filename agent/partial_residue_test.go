package agent

// Tests for partially covered functions recorded in
// .github/function-coverage-baseline.txt (crux#595). These exercise the arms
// the existing suite leaves unreached without changing production seams.

import (
	"bytes"
	"errors"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/hivecommons/crux/config"
)

func TestAgyTurnRendererFlushPendingLocked(t *testing.T) {
	r := newAgyTurnRenderer(io.Discard, time.Now())
	if got := r.flushPendingLocked(); got != "" {
		t.Fatalf("empty pending map flushed %q", got)
	}
	r.pending = map[int]string{9: "last", 2: "first", 5: "middle"}
	if got, want := r.flushPendingLocked(), "first\nmiddle\nlast\n"; got != want {
		t.Fatalf("flushPendingLocked() = %q, want %q", got, want)
	}
	if len(r.pending) != 0 {
		t.Fatalf("pending map survives flush: %v", r.pending)
	}
}

func TestWriteAgyConversationID(t *testing.T) {
	if err := writeAgyConversationID("", "conversation-1"); err != nil {
		t.Fatalf("disabled conversation file: %v", err)
	}
	path := filepath.Join(t.TempDir(), "conversation")
	if err := writeAgyConversationID(path, "not a valid id"); err != nil {
		t.Fatalf("invalid id must be ignored: %v", err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("invalid id created a conversation file: %v", err)
	}
	if err := writeAgyConversationID(path, "conversation-1"); err != nil {
		t.Fatalf("write valid id: %v", err)
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != "conversation-1\n" {
		t.Fatalf("conversation file = %q, %v", data, err)
	}
	if err := writeAgyConversationID(filepath.Join(path, "missing", "conversation"), "conversation-2"); err == nil {
		t.Fatal("missing parent must report the temporary-file creation error")
	}
}

func TestWriteAgyConversationIDRenameFailureCleansTemp(t *testing.T) {
	path := filepath.Join(t.TempDir(), "conversation")
	if err := os.Mkdir(path, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := writeAgyConversationID(path, "conversation-1"); err == nil {
		t.Fatal("renaming over a directory must fail")
	}
	entries, err := os.ReadDir(filepath.Dir(path))
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Name() != filepath.Base(path) {
		t.Fatalf("temporary files left after rename failure: %v", entries)
	}
}

func TestApplyBobMCPConfigWriteAndRemove(t *testing.T) {
	m := &Manager{logger: discardLogger()}
	agentDir := t.TempDir()
	path := filepath.Join(agentDir, bobWorkspaceDirName, bobMCPFileName)
	conns := []config.ConnectionConfig{{Type: "mcp", Name: "docs", URI: "https://example.test/mcp"}}

	m.applyBobMCPConfig("scanner", agentDir, conns, bobRestrictions{})
	data, err := os.ReadFile(path)
	if err != nil || !strings.Contains(string(data), `"docs"`) {
		t.Fatalf("written MCP config = %q, %v", data, err)
	}

	m.applyBobMCPConfig("scanner", agentDir, nil, bobRestrictions{})
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("empty config did not remove %s: %v", path, err)
	}
	m.applyBobMCPConfig("scanner", agentDir, nil, bobRestrictions{})
}

func TestApplyBobMCPConfigFailures(t *testing.T) {
	var logs bytes.Buffer
	m := &Manager{logger: slog.New(slog.NewTextHandler(&logs, nil))}
	conns := []config.ConnectionConfig{{Type: "mcp", Name: "docs", URI: "https://example.test/mcp"}}

	t.Run("remove", func(t *testing.T) {
		logs.Reset()
		agentDir := t.TempDir()
		path := filepath.Join(agentDir, bobWorkspaceDirName, bobMCPFileName)
		if err := os.MkdirAll(filepath.Join(path, "child"), 0o755); err != nil {
			t.Fatal(err)
		}
		m.applyBobMCPConfig("scanner", agentDir, nil, bobRestrictions{})
		if _, err := os.Stat(path); err != nil {
			t.Fatalf("non-empty directory should survive the failed remove: %v", err)
		}
		if !strings.Contains(logs.String(), "bob mcp config: remove failed") {
			t.Fatalf("remove failure was not reported: %s", logs.String())
		}
	})

	t.Run("mkdir", func(t *testing.T) {
		logs.Reset()
		agentDir := t.TempDir()
		if err := os.WriteFile(filepath.Join(agentDir, bobWorkspaceDirName), []byte("file"), 0o644); err != nil {
			t.Fatal(err)
		}
		m.applyBobMCPConfig("scanner", agentDir, conns, bobRestrictions{})
		if !strings.Contains(logs.String(), "bob mcp config: mkdir failed") {
			t.Fatalf("mkdir failure was not reported: %s", logs.String())
		}
	})

	t.Run("write", func(t *testing.T) {
		logs.Reset()
		agentDir := t.TempDir()
		path := filepath.Join(agentDir, bobWorkspaceDirName, bobMCPFileName)
		if err := os.MkdirAll(path, 0o755); err != nil {
			t.Fatal(err)
		}
		m.applyBobMCPConfig("scanner", agentDir, conns, bobRestrictions{})
		if !strings.Contains(logs.String(), "bob mcp config: write failed") {
			t.Fatalf("write failure was not reported: %s", logs.String())
		}
	})
}

func TestModelRejectionTurnKey(t *testing.T) {
	started := time.Date(2026, 12, 31, 12, 0, 0, 0, time.UTC)
	kick := started.Add(time.Minute)
	oldKick := started.Add(-time.Minute)
	for _, tc := range []struct {
		name     string
		started  *time.Time
		lastKick *time.Time
		want     time.Time
	}{
		{name: "no launch"},
		{name: "launch without kick", started: &started, want: started},
		{name: "kick in current launch", started: &started, lastKick: &kick, want: kick},
		{name: "kick before current launch", started: &started, lastKick: &oldKick, want: started},
		{name: "kick without launch timestamp", lastKick: &kick, want: kick},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := &AgentProcess{StartedAt: tc.started, LastKick: tc.lastKick}
			if got := modelRejectionTurnKey(a); !got.Equal(tc.want) {
				t.Fatalf("modelRejectionTurnKey() = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestSessionStalledGuardsAndMissingStart(t *testing.T) {
	m := &Manager{}
	kick := time.Now().Add(-kickSessionStartGrace - time.Minute)
	a := &AgentProcess{Name: "scanner", Config: config.AgentConfig{Backend: "claude"}}
	if got := m.sessionStalled(a, "Working…", time.Now()); got != "" {
		t.Fatalf("non-Copilot agent stalled: %q", got)
	}

	a.Config.Backend = "copilot"
	if got := m.sessionStalled(a, "Working…", time.Now()); got != "" {
		t.Fatalf("agent without a kick stalled: %q", got)
	}
	a.LastKick = &kick
	if got := m.sessionStalled(a, "ready", time.Now()); got != "" {
		t.Fatalf("idle pane stalled: %q", got)
	}
	a.lastSessionStallRestart = time.Now()
	if got := m.sessionStalled(a, "Working…", time.Now()); got != "" {
		t.Fatalf("restart cooldown did not suppress stall: %q", got)
	}

	home := t.TempDir()
	t.Setenv("HOME", home)
	a.lastSessionStallRestart = time.Time{}
	sessionDir := filepath.Join(home, ".copilot", "session-state", "new-session")
	if err := os.MkdirAll(sessionDir, 0o755); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	if err := os.Chtimes(sessionDir, now, now); err != nil {
		t.Fatal(err)
	}
	if got := m.sessionStalled(a, "Working…", now); got != "session never started" {
		t.Fatalf("missing start event = %q, want session never started", got)
	}
}

func TestLineEnding(t *testing.T) {
	for input, want := range map[string]string{"unix\n": "\n", "dos\r\n": "\r\n", "unterminated": "", "": ""} {
		if got := lineEnding(input); got != want {
			t.Errorf("lineEnding(%q) = %q, want %q", input, got, want)
		}
	}
}

func TestBinaryPreflightFindingString(t *testing.T) {
	f := BinaryPreflightFinding{Backend: "copilot", Path: "/bin/copilot", Err: errors.New("exit 1")}
	if got, want := f.String(), "backend copilot: /bin/copilot --version failed: exit 1"; got != want {
		t.Fatalf("ordinary failure = %q, want %q", got, want)
	}
	f.ExecFormat = true
	if got := f.String(); !strings.Contains(got, "cannot be executed on this kernel") || !strings.Contains(got, "/bin/copilot") {
		t.Fatalf("exec-format failure lacks remedy or path: %q", got)
	}
}

func TestAdvisorRolesResolver(t *testing.T) {
	m := &Manager{}
	roles := map[string]config.ModelRole{"reviewer": {Model: "gpt-test"}}
	m.SetAdvisorRolesResolver(func() map[string]config.ModelRole { return roles })
	if got := m.advisorRoles(); !reflect.DeepEqual(got, roles) {
		t.Fatalf("advisorRoles() = %v, want %v", got, roles)
	}
	m.SetAdvisorRolesResolver(nil)
	if got := m.advisorRoles(); got != nil {
		t.Fatalf("cleared resolver returned %v", got)
	}
}

func TestRepoAutoMergeEnabledResolver(t *testing.T) {
	var nilManager *Manager
	nilManager.SetRepoAutoMergeEnabledResolver(func(string) bool { return false })
	m := &Manager{}
	if !m.repoAutoMergeAllowed("org/repo") {
		t.Fatal("auto-merge must default on")
	}
	m.SetRepoAutoMergeEnabledResolver(func(repo string) bool { return repo == "org/allowed" })
	if m.repoAutoMergeAllowed("org/denied") || !m.repoAutoMergeAllowed("org/allowed") {
		t.Fatal("installed resolver was not consulted")
	}
	m.SetRepoAutoMergeEnabledResolver(nil)
	if !m.repoAutoMergeAllowed("org/denied") {
		t.Fatal("clearing the resolver must restore default-on behavior")
	}
}

func TestRepeatFailureResolvers(t *testing.T) {
	m := &Manager{}
	if m.repeatFailureEnabled() {
		t.Fatal("repeat-failure check must default off")
	}
	m.SetRepeatFailureEnabledResolver(func() bool { return true })
	if !m.repeatFailureEnabled() {
		t.Fatal("enabled resolver was not consulted")
	}
	m.SetRepeatFailureEnabledResolver(nil)
	if m.repeatFailureEnabled() {
		t.Fatal("clearing enabled resolver must turn the check off")
	}

	m.SetRepeatFailureConfigResolver(func() *config.RepeatFailureConfig {
		return &config.RepeatFailureConfig{Threshold: 7, WindowS: 42}
	})
	cfg := m.repeatFailureConfig()
	if cfg.Threshold != 7 || cfg.WindowS != 42 || !cfg.Enabled {
		t.Fatalf("resolved config = %+v, want configured values with Enabled forced on", cfg)
	}
	m.SetRepeatFailureConfigResolver(nil)
	if cfg := m.repeatFailureConfig(); cfg.Threshold != 0 || cfg.WindowS != 0 || !cfg.Enabled {
		t.Fatalf("cleared config resolver = %+v, want defaults with Enabled forced on", cfg)
	}
}

func TestBobMillis(t *testing.T) {
	for _, ms := range []int64{0, -1} {
		if got := bobMillis(ms); !got.IsZero() {
			t.Errorf("bobMillis(%d) = %v, want zero time", ms, got)
		}
	}
	if got, want := bobMillis(1700000000123), time.UnixMilli(1700000000123).UTC(); !got.Equal(want) || got.Location() != time.UTC {
		t.Fatalf("bobMillis(valid) = %v (%v), want %v UTC", got, got.Location(), want)
	}
}

func TestParseOpenHandsTime(t *testing.T) {
	if got := parseOpenHandsTime("2026-12-31T12:34:56.123456789Z"); got.IsZero() || got.Nanosecond() != 123456789 {
		t.Fatalf("RFC3339 timestamp = %v", got)
	}
	local := "2026-12-31T12:34:56.123456789"
	want := time.Date(2026, 12, 31, 12, 34, 56, 123456789, time.Local)
	if got := parseOpenHandsTime(local); !got.Equal(want) {
		t.Fatalf("zone-less timestamp = %v, want %v", got, want)
	}
	if got := parseOpenHandsTime("not-a-time"); !got.IsZero() {
		t.Fatalf("invalid timestamp = %v, want zero", got)
	}
}

func TestJSONRuneLen(t *testing.T) {
	for _, tc := range []struct {
		r    rune
		size int
		want int
	}{
		{r: utf8.RuneError, size: 1, want: 6},
		{r: utf8.RuneError, size: 3, want: 3},
		{r: '"', size: 1, want: 2},
		{r: '\\', size: 1, want: 2},
		{r: '\n', size: 1, want: 6},
		{r: '\u2028', size: 3, want: 6},
		{r: '\u2029', size: 3, want: 6},
		{r: 'é', size: 2, want: 2},
	} {
		if got := jsonRuneLen(tc.r, tc.size); got != tc.want {
			t.Errorf("jsonRuneLen(%q, %d) = %d, want %d", tc.r, tc.size, got, tc.want)
		}
	}
}

func TestRestartStormBackoffFor(t *testing.T) {
	for _, tc := range []struct {
		step int
		want time.Duration
	}{
		{step: -1, want: 0},
		{step: 0, want: 0},
		{step: 1, want: time.Minute},
		{step: 2, want: 2 * time.Minute},
		{step: 5, want: 16 * time.Minute},
		{step: 6, want: restartStormMaxBackoff},
		{step: 100, want: restartStormMaxBackoff},
	} {
		if got := restartStormBackoffFor(tc.step); got != tc.want {
			t.Errorf("restartStormBackoffFor(%d) = %v, want %v", tc.step, got, tc.want)
		}
	}
}

func TestRestartStormPauseReasonFallbacks(t *testing.T) {
	for _, tc := range []struct {
		name   string
		reason string
		detail string
		agent  *AgentProcess
		want   string
	}{
		{name: "detail", reason: "launch", detail: " detail ", want: "restart-storm: detail"},
		{name: "last error", agent: &AgentProcess{LastError: " last error "}, want: "restart-storm: last error"},
		{name: "reason", reason: " launch ", agent: &AgentProcess{}, want: "restart-storm: launch"},
		{name: "default", want: "restart-storm: automatic restart loop"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := restartStormPauseReason(tc.reason, tc.detail, tc.agent); got != tc.want {
				t.Fatalf("restartStormPauseReason() = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestDiskFullPauseReasonFallbacks(t *testing.T) {
	for _, tc := range []struct {
		name   string
		reason string
		detail string
		want   string
	}{
		{name: "detail", reason: "launch", detail: " detail ", want: copilotDiskFullReasonHead + ": detail"},
		{name: "reason", reason: " launch ", want: copilotDiskFullReasonHead + ": launch"},
		{name: "default", want: copilotDiskFullReasonHead + ": Copilot launch failed because /data is full or out of quota"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := diskFullPauseReason(tc.reason, tc.detail); got != tc.want {
				t.Fatalf("diskFullPauseReason() = %q, want %q", got, tc.want)
			}
		})
	}
}
