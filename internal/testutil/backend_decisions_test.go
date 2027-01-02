package testutil

import (
	"fmt"
	"slices"
	"testing"

	"github.com/hivecommons/crux/config"
)

type backendDecisionRecorder struct {
	testing.TB
	errors []string
}

func (r *backendDecisionRecorder) Errorf(format string, args ...any) {
	r.errors = append(r.errors, fmt.Sprintf(format, args...))
}

func TestCheckCLIBackendDecisions(t *testing.T) {
	missing := config.CLIBackends[0]
	const stale = "retired-test-backend"
	decisions := map[string]bool{stale: true}
	for _, backend := range config.CLIBackends[1:] {
		decisions[backend] = false
	}
	recorder := &backendDecisionRecorder{TB: t}
	var checked []string
	CheckCLIBackendDecisions(recorder, decisions, func(backend string, want bool) {
		checked = append(checked, backend)
		if want {
			t.Errorf("check called with unexpected true decision for %q", backend)
		}
	})
	wantErrors := []string{
		fmt.Sprintf("missing decision for config.CLIBackends member %q", missing),
		fmt.Sprintf("stale decision for %q: no longer in config.CLIBackends", stale),
	}
	if !slices.Equal(recorder.errors, wantErrors) {
		t.Errorf("reported errors = %v, want %v", recorder.errors, wantErrors)
	}
	if !slices.Equal(checked, config.CLIBackends[1:]) {
		t.Errorf("checked backends = %v, want %v", checked, config.CLIBackends[1:])
	}
}
