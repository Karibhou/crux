package testutil

import (
	"testing"

	"github.com/hivecommons/crux/config"
)

// CheckCLIBackendDecisions verifies that each canonical CLI backend has an
// explicit decision and checks its behavior with check.
func CheckCLIBackendDecisions[T any](t testing.TB, decisions map[string]T, check func(backend string, want T)) {
	t.Helper()
	if len(config.CLIBackends) == 0 {
		t.Fatal("config.CLIBackends is empty")
	}
	for _, backend := range config.CLIBackends {
		want, ok := decisions[backend]
		if !ok {
			t.Errorf("missing decision for config.CLIBackends member %q", backend)
			continue
		}
		check(backend, want)
	}
	for backend := range decisions {
		if !config.IsCLIBackend(backend) {
			t.Errorf("stale decision for %q: no longer in config.CLIBackends", backend)
		}
	}
}
