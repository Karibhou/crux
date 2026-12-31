package runs

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/hivecommons/crux/api"
	"github.com/hivecommons/crux/runstate"
)

// reclaimPodmanRuns removes containers before their records become terminal.
// A failed removal leaves the record eligible for retry on the next boot.
func (s *Service) reclaimPodmanRuns() error {
	if s.Backend == nil || s.Backend.Name != BackendPodman || s.Backend.Teardown == nil {
		return nil
	}
	recs, err := s.Store.List()
	if err != nil {
		return err
	}
	for _, rec := range recs {
		// The service persists Running before invoking the launcher.
		if rec.Status != runstate.StatusRunning {
			continue
		}
		var d detail
		if err := json.Unmarshal(rec.Detail, &d); err != nil || d.Backend != BackendPodman || d.Profile == api.RunProfileAgent {
			continue
		}
		ctx, cancel := context.WithTimeout(context.Background(), TeardownTimeout)
		err := s.Backend.Teardown(ctx, launchNamePrefix+rec.ID)
		cancel()
		if err != nil {
			return fmt.Errorf("reclaiming Podman run %s: %s", rec.ID, s.scrub(err.Error()))
		}
	}
	return nil
}
