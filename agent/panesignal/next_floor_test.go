package panesignal

import "testing"

// BackendHasBlockingPrompts answers false for a backend with no prompt
// entries, so the watcher is not enabled for it: the gate is derived from
// the table, and only a backend the table names is watched (the codex
// update-menu regression the table replaced hardcoded ids to avoid).
func TestBackendHasBlockingPromptsUnknownBackendFalse(t *testing.T) {
	for _, backend := range []string{"aider", "rossctl", "made-up"} {
		if BackendHasBlockingPrompts(backend) {
			t.Errorf("BackendHasBlockingPrompts(%q) = true, want false: no prompt entries name it", backend)
		}
	}
	for _, backend := range []string{"claude", "codex", "copilot", "agy", "omp"} {
		if !BackendHasBlockingPrompts(backend) {
			t.Errorf("BackendHasBlockingPrompts(%q) = false, want true: the table names it", backend)
		}
	}
}
