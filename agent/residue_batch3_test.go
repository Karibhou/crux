package agent

import (
	"bytes"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hivecommons/crux/agent/tmux"
	"github.com/hivecommons/crux/jev"
)

func TestClearRepeatFailureSessionEnv(t *testing.T) {
	dir := t.TempDir()
	stub := filepath.Join(dir, "tmux")
	script := `#!/bin/sh
shift 2
case "$*" in
  'show-environment -t current BASH_ENV') printf 'BASH_ENV=/managed.sh\n' ;;
  'show-environment -t replaced BASH_ENV') printf 'BASH_ENV=/user.sh\n' ;;
  'set-environment '*) printf '%s\n' "$*" > "$CRUX_TEST_TMUX_LOG" ;;
  *) exit 1 ;;
esac
`
	if err := os.WriteFile(stub, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv(tmux.BackendEnv, "tmux")
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	log := filepath.Join(dir, "log")
	t.Setenv("CRUX_TEST_TMUX_LOG", log)

	m := &Manager{}
	for _, session := range []string{"", "missing", "replaced", "current"} {
		t.Run(session, func(t *testing.T) {
			m.clearRepeatFailureSessionEnv(&AgentProcess{tmuxSession: session, tmuxSocket: "test"}, "/managed.sh")
			data, err := os.ReadFile(log)
			if session == "current" {
				if err != nil || string(data) != "set-environment -t current -r BASH_ENV\n" {
					t.Fatalf("managed BASH_ENV was not removed: %q, %v", data, err)
				}
			} else if !errors.Is(err, fs.ErrNotExist) {
				t.Fatalf("unexpected removal: %q, %v", data, err)
			}
		})
	}
}

func TestInstallJevSkillAsUser(t *testing.T) {
	bin := t.TempDir()
	stub := filepath.Join(bin, "su-exec")
	script := "#!/bin/sh\n[ \"$1\" = '1001:1001' ] || exit 1\nshift\nexec \"$@\"\n"
	if err := os.WriteFile(stub, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))

	dir := filepath.Join(t.TempDir(), "jev-decide")
	if err := installJevSkill(dir, "1001:1001"); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, jev.SkillFile)
	got, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(got, jev.SkillMarkdown()) {
		t.Fatalf("installed skill differs from embedded skill, read error %v", err)
	}

	blocked := filepath.Join(path, "child")
	if err := installJevSkill(blocked, "1001:1001"); err == nil || !strings.Contains(err.Error(), "mkdir "+blocked+" as 1001:1001") {
		t.Fatalf("install with a non-directory parent returned %v", err)
	}
	if err := installJevSkill(blocked, ""); err == nil {
		t.Fatal("local install accepted a non-directory parent")
	}
}
