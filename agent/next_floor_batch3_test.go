package agent

// Own-suite branch tests for the third slice of agent functions the
// per-function coverage gate's next-floor report lists at exactly 75.0%
// (crux#595, the floor-raise backlog, continuing
// agent/next_floor_batch2_test.go): the substrate ledger without a user
// cache dir, the repeat-failure BASH_ENV provisioning for a nil agent, the
// aider route and the route write that cannot succeed, the copilot shell
// command that does not parse, the pluk run dir whose chmod is denied, the
// repeat-failure record that cannot fit one line, the session tmux socket
// dir default, the session tmux call and capture against an unavailable
// sandbox and an invalid id, the file mtime of a missing path, the
// onboarding seed whose privileged helper fails, and the project dir name
// of the process cwd.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"github.com/hivecommons/crux"
	"github.com/hivecommons/crux/config"
)

// substrateLedgerFile disables reclamation (empty path) when the host has
// no usable user cache dir. os.UserCacheDir is refused differently per
// platform: on Unix a relative XDG_CACHE_HOME is the refusal (the form a
// misconfigured image takes), while darwin never reads XDG and answers
// $HOME/Library/Caches, where an empty $HOME is the refusal — so the test
// sets both to reach the same arm on every CI OS.
func TestSubstrateLedgerFileEmptyWithoutUserCacheDir(t *testing.T) {
	t.Setenv("XDG_CACHE_HOME", "relative/path")
	t.Setenv("HOME", "")
	if got := substrateLedgerFile(); got != "" {
		t.Errorf("substrateLedgerFile() = %q, want the empty path that disables reclamation", got)
	}
}

// provisionRepeatFailureBashEnv returns at once for a nil agent: nothing is
// resolved, written or removed.
func TestProvisionRepeatFailureBashEnvNilAgentReturns(t *testing.T) {
	var logs bytes.Buffer
	m := &Manager{logger: slog.New(slog.NewTextHandler(&logs, nil))}
	m.provisionRepeatFailureBashEnv(nil, "claude")
	if logs.Len() != 0 {
		t.Errorf("nil agent logged %q, want nothing", logs.String())
	}
}

// provisionRepeatFailureBashEnv takes the aider route (not the neutral
// BASH_ENV one) for a per-UID aider agent with the check on, and the route
// write goes through su-exec as the agent's uid: without the helper (every
// CI runner) it fails and the manager only warns, leaving the launch to
// proceed without the record route.
func TestProvisionRepeatFailureBashEnvAiderRouteWarnsOnFailedWrite(t *testing.T) {
	var logs bytes.Buffer
	m := &Manager{logger: slog.New(slog.NewTextHandler(&logs, nil))}
	m.SetRepeatFailureEnabledResolver(func() bool { return true })
	m.provisionRepeatFailureBashEnv(&AgentProcess{Name: "scanner", UID: 1001}, "aider")
	if _, err := exec.LookPath("su-exec"); err != nil {
		if !strings.Contains(logs.String(), "writing the BASH_ENV route failed") {
			t.Errorf("aider route without su-exec logged %q, want the route-write warning", logs.String())
		}
	}
}

// provisionRepeatFailureBashEnv warns and moves on when the route write
// cannot even create the record directory: a HOME that is a regular file
// makes every path under it uncreatable (ENOTDIR), deterministically, with
// the uid-0 agent's empty exec spec keeping the write on this process's
// filesystem.
func TestProvisionRepeatFailureBashEnvNeutralRouteWarnsOnFailedWrite(t *testing.T) {
	dir := t.TempDir()
	blocker := filepath.Join(dir, "home-is-a-file")
	if err := os.WriteFile(blocker, []byte("not a dir"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", blocker)

	var logs bytes.Buffer
	m := &Manager{logger: slog.New(slog.NewTextHandler(&logs, nil))}
	m.SetRepeatFailureEnabledResolver(func() bool { return true })
	m.provisionRepeatFailureBashEnv(&AgentProcess{Name: "scanner"}, "claude")
	if !strings.Contains(logs.String(), "writing the BASH_ENV route failed") {
		t.Errorf("route write under a file HOME logged %q, want the route-write warning", logs.String())
	}
}

// copilotShellCommand answers "" for arguments that do not parse as the
// copilot shell-call shape, the form a truncated or foreign payload takes.
func TestCopilotShellCommandInvalidJSON(t *testing.T) {
	if got := copilotShellCommand(json.RawMessage(`{"command": `)); got != "" {
		t.Errorf("copilotShellCommand(unparseable) = %q, want the empty command", got)
	}
	if got := copilotShellCommand(json.RawMessage(`{"command":"git status"}`)); got != "git status" {
		t.Errorf("copilotShellCommand(valid) = %q, want the command", got)
	}
}

// ensurePlukRunDirs reports the chmod failure for a dir whose mode is wrong
// and cannot be fixed: the EPERM-tolerating retry only accepts a chmod
// denial when the mode is already the shared one, so a tight dir left at
// 0700 with a denied chmod surfaces the wrapped error naming the dir.
func TestEnsurePlukRunDirsReportsChmodFailure(t *testing.T) {
	runDir := filepath.Join(t.TempDir(), "pluk")
	for _, name := range []string{"logs", "commands"} {
		if err := os.MkdirAll(filepath.Join(runDir, name), 0o700); err != nil {
			t.Fatalf("seed tight dir %s: %v", name, err)
		}
	}
	orig := plukChmod
	plukChmod = func(string, os.FileMode) error { return syscall.EPERM }
	t.Cleanup(func() { plukChmod = orig })

	err := ensurePlukRunDirs(runDir)
	if err == nil {
		t.Fatal("ensure pluk dirs succeeded with a denied chmod on a tight dir")
	}
	if want := filepath.Join(runDir, "logs"); !strings.Contains(err.Error(), "chmoding "+want) {
		t.Errorf("error %q does not name the dir being chmodded %s", err, want)
	}
}

// AppendRepeatFailureRecord rejects a record whose non-command fields alone
// overflow the one-line budget: the shrink loop only trims the command
// fields, so a record that cannot fit without them is refused rather than
// wrapped.
func TestAppendRepeatFailureRecordRejectsUnfittableRecord(t *testing.T) {
	rec := RepeatFailureRecord{
		Agent:      strings.Repeat("a", RepeatFailureRecordMaxLine),
		Backend:    "claude",
		Route:      "bash_env",
		Failed:     true,
		RawCommand: "true",
	}
	err := AppendRepeatFailureRecord(filepath.Join(t.TempDir(), "records.jsonl"), rec)
	if err == nil {
		t.Fatal("append succeeded for a record that cannot fit one line")
	}
	if !strings.Contains(err.Error(), "does not fit one line") {
		t.Errorf("error %q does not name the one-line budget", err)
	}
}

// userSessionTmuxSocketDir falls back to /tmp when TMUX_TMPDIR is unset or
// empty, and trims trailing slashes off a set one, so the socket dir is
// always a clean join.
func TestUserSessionTmuxSocketDirDefaultAndTrailingSlashTrim(t *testing.T) {
	t.Setenv("TMUX_TMPDIR", "")
	if got := userSessionTmuxSocketDir(1001); got != filepath.Join("/tmp", "tmux-1001") {
		t.Errorf("userSessionTmuxSocketDir(unset) = %q, want the /tmp default", got)
	}
	t.Setenv("TMUX_TMPDIR", "/var/tmp/x///")
	if got := userSessionTmuxSocketDir(1001); got != filepath.Join("/var/tmp/x", "tmux-1001") {
		t.Errorf("userSessionTmuxSocketDir(trailing slashes) = %q, want them trimmed", got)
	}
}

// UserSessionRuntime.tmux surfaces the sandbox lookup failure instead of
// running tmux: a session home that cannot be stat-ed has no uid to run
// the call as.
func TestUserSessionRuntimeTmuxReportsUnavailableSandbox(t *testing.T) {
	r := &UserSessionRuntime{statUID: func(string) (int, error) {
		return 0, errors.New("session sandbox unavailable")
	}}
	out, err := r.tmux("abcdef01", "", "capture-pane", "-p")
	if err == nil {
		t.Fatal("tmux succeeded with an unavailable session sandbox")
	}
	if !strings.Contains(err.Error(), "session sandbox unavailable") {
		t.Errorf("error %q does not name the sandbox failure", err)
	}
	if out != nil {
		t.Errorf("out = %q, want nil", out)
	}
}

// UserSessionRuntime.Capture rejects a malformed session id before any
// tmux call, the same refusal every other session entry point gives.
func TestUserSessionRuntimeCaptureRejectsInvalidID(t *testing.T) {
	r := &UserSessionRuntime{}
	if _, err := r.Capture("not-an-id!", 5); err == nil || !strings.Contains(err.Error(), "invalid session id") {
		t.Errorf("Capture(malformed id) error = %v, want the invalid-session-id refusal", err)
	}
}

// UserSessionRuntime.Capture wraps the tmux failure (here the unavailable
// sandbox) with the capture context rather than returning it bare.
func TestUserSessionRuntimeCaptureWrapsTmuxFailure(t *testing.T) {
	r := &UserSessionRuntime{statUID: func(string) (int, error) {
		return 0, errors.New("session sandbox unavailable")
	}}
	_, err := r.Capture("abcdef01", 5)
	if err == nil {
		t.Fatal("Capture succeeded with an unavailable session sandbox")
	}
	for _, want := range []string{"capturing session:", "session sandbox unavailable"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q does not contain %q", err, want)
		}
	}
}

// fileModTime is the zero time for a path that cannot be stat-ed, so a
// missing transcript reads as "never written" rather than failing.
func TestFileModTimeMissingPathIsZero(t *testing.T) {
	if got := fileModTime(filepath.Join(t.TempDir(), "missing")); !got.IsZero() {
		t.Errorf("fileModTime(missing) = %v, want the zero time", got)
	}
}

// seedOnboarding warns through the runtime's logger when the privileged
// seed helper fails, instead of failing the session start: the seed is
// best-effort, the auto-answer handles whatever still appears.
func TestSeedOnboardingWarnsWhenPrivRunFails(t *testing.T) {
	var logs bytes.Buffer
	r := &UserSessionRuntime{
		logger: slog.New(slog.NewTextHandler(&logs, nil)),
		priv: func(context.Context, string, io.Reader, ...string) ([]byte, error) {
			return nil, errors.New("seed helper missing")
		},
	}
	spec := crux.UserSessionSpec{ID: "abcdef01", Vendor: config.ClaudeBackend, SeedOnboarding: true}
	r.seedOnboarding(spec, 1001, t.TempDir())
	if !strings.Contains(logs.String(), "user session onboarding seed failed") {
		t.Errorf("seed with a failing privileged helper logged %q, want the onboarding-seed warning", logs.String())
	}
}

// claudeProjectDirName answers "" for the process cwd, whose cleaned path
// is ".", so the watchdog skips it instead of watching a "-"-named
// directory.
func TestClaudeProjectDirNameEmptyForCwd(t *testing.T) {
	if got := claudeProjectDirName("."); got != "" {
		t.Errorf("claudeProjectDirName(\".\") = %q, want the empty name", got)
	}
	if got := claudeProjectDirName("/work/hive"); got != "-work-hive" {
		t.Errorf("claudeProjectDirName(\"/work/hive\") = %q, want the slashed form", got)
	}
}
