package runs

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/hivecommons/crux/api"
	"github.com/hivecommons/crux/runstate"
)

func TestReconcileReclaimsPodmanRunsAndRetriesFailedRemoval(t *testing.T) {
	f := newFixture(t, blocking())
	f.svc.Backend.Name = BackendPodman
	save := func(status, backend, profile string) string {
		t.Helper()
		raw, err := json.Marshal(detail{Backend: backend, Profile: profile})
		if err != nil {
			t.Fatal(err)
		}
		rec, _, err := f.svc.Store.Create(runstate.Record{Detail: raw})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := f.svc.Store.Update(rec.ID, func(r *runstate.Record) error {
			r.Status = status
			return nil
		}); err != nil {
			t.Fatal(err)
		}
		return rec.ID
	}
	id := save(runstate.StatusRunning, BackendPodman, api.RunProfileExperiment)
	save(runstate.StatusRunning, BackendJob, api.RunProfileExperiment)
	save(runstate.StatusRunning, BackendPodman, api.RunProfileAgent)
	save(runstate.StatusAccepted, BackendPodman, api.RunProfileExperiment)
	save(runstate.StatusCompleted, BackendPodman, api.RunProfileExperiment)

	fail := true
	var removed []string
	f.svc.Backend.Teardown = func(ctx context.Context, name string) error {
		if deadline, ok := ctx.Deadline(); !ok || time.Until(deadline) <= 0 || time.Until(deadline) > TeardownTimeout {
			t.Errorf("teardown deadline = %v, present = %t", deadline, ok)
		}
		removed = append(removed, name)
		if fail {
			return errors.New("podman unavailable")
		}
		return nil
	}
	if _, err := f.svc.Reconcile(); err == nil || !strings.Contains(err.Error(), id) {
		t.Fatalf("reconcile with failing teardown = %v", err)
	}
	if rec, err := f.svc.Get(id); err != nil || rec.Status != runstate.StatusRunning {
		t.Fatalf("run after failing teardown = %+v, %v", rec, err)
	}

	fail = false
	if changed, err := f.svc.Reconcile(); err != nil || len(changed) != 4 || changed[0].Status != runstate.StatusUnfinished {
		t.Fatalf("reconcile after recovery = %+v, %v", changed, err)
	}
	if changed, err := f.svc.Reconcile(); err != nil || len(changed) != 0 {
		t.Fatalf("repeated reconcile = %+v, %v", changed, err)
	}
	name := launchNamePrefix + id
	if !slices.Equal(removed, []string{name, name}) {
		t.Fatalf("removed = %v, want only two attempts for %s", removed, name)
	}
}
