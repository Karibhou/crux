package sessionbackend

import (
	"strings"
	"testing"
)

// tmuxSession.Screen reports the capture-pane failure for a session that
// does not exist, instead of returning the empty screen a dead pane would
// leave: with no such session on the backend's private socket (or no
// server at all), capture-pane exits non-zero and the error names it.
func TestTmuxScreenReportsCaptureFailure(t *testing.T) {
	s := &tmuxSession{backend: NewTmux(), id: "no-such-session"}
	_, err := s.Screen()
	if err == nil {
		t.Fatal("Screen succeeded for a session that does not exist")
	}
	if !strings.Contains(err.Error(), "tmux capture-pane") {
		t.Errorf("error %q does not name the capture-pane failure", err)
	}
}
