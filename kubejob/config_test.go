package kubejob

import (
	"testing"
	"time"

	"github.com/hivecommons/crux/config"
)

func TestJobOptionsFromConfig(t *testing.T) {
	t.Setenv(config.SandboxJobRuntimeClassEnv, "")
	affinity := &config.SandboxJobAffinity{}
	relayUID := int64(1000)
	got := JobOptionsFromConfig(config.SandboxJobConfig{
		WorkspaceClaim:      "hive-data",
		WorkspaceClaimMount: "/data",
		NodeSelector:        map[string]string{"accelerator": "spyre"},
		Affinity:            affinity,
		Tolerations:         []config.SandboxJobToleration{{Key: "spyre", Operator: "Exists", Effect: "NoSchedule"}},
		Resources:           config.SandboxJobResources{Limits: map[string]string{"ibm.com/spyre_pf": "2"}, Requests: map[string]string{"cpu": "4"}},
		ServiceAccount:      "hive",
		SchedulerName:       "spyre-scheduler",
		EnvFromSecrets:      []string{"artifact-registry"},
		Volumes:             []config.SandboxJobVolume{{Name: "cache", Claim: "compile-cache", MountPath: "/cache", ReadOnly: true}},
		TTLSeconds:          600,
		WorkspaceTransport:  config.SandboxJobWorkspaceCopy,
		RuntimeClassName:    "kata",
		WorkspaceSizeLimit:  "2Gi",
		PodLabels:           map[string]string{"team": "build"},
		PodAnnotations:      map[string]string{"example.com/purpose": "build"},
		ImagePullSecrets:    []string{"registry"},
		ScheduleTimeoutS:    45,
		StartGraceS:         15,
		RelayImage:          "example.com/relay:v1",
		RelayRunAsUser:      &relayUID,
		AdmissionPolicy:     config.SandboxJobAdmissionWarn,
		Namespace:           "hive-jobs",
	})
	if !got.AdmissionWarnOnly {
		t.Error("admission_policy: warn not carried")
	}
	if got.Namespace != "hive-jobs" {
		t.Errorf("job namespace not carried: %q", got.Namespace)
	}
	if !JobOptionsFromConfig(config.SandboxJobConfig{}).AdmissionWarnOnly {
		t.Error("a missing Job admission policy must not refuse kicks by default")
	}
	if JobOptionsFromConfig(config.SandboxJobConfig{AdmissionPolicy: config.SandboxJobAdmissionRequire}).AdmissionWarnOnly {
		t.Error("admission_policy: require not carried")
	}
	if got.WorkspaceTransport != config.SandboxJobWorkspaceCopy {
		t.Errorf("workspace_transport not carried: %q", got.WorkspaceTransport)
	}
	if got.RuntimeClassName != "kata" {
		t.Errorf("runtime_class_name not carried: %q", got.RuntimeClassName)
	}
	if got.WorkspaceSizeLimit != "2Gi" {
		t.Errorf("workspace_size_limit = %q, want 2Gi", got.WorkspaceSizeLimit)
	}
	if got.PodLabels["team"] != "build" || got.PodAnnotations["example.com/purpose"] != "build" {
		t.Errorf("pod metadata = %v, %v", got.PodLabels, got.PodAnnotations)
	}
	if len(got.ImagePullSecrets) != 1 || got.ImagePullSecrets[0] != "registry" {
		t.Errorf("image_pull_secrets = %v, want [registry]", got.ImagePullSecrets)
	}
	if got.ScheduleTimeout != 45*time.Second || got.StartGrace != 15*time.Second {
		t.Errorf("schedule timeout = %v, start grace = %v, want 45s and 15s", got.ScheduleTimeout, got.StartGrace)
	}
	if got.RelayImage != "example.com/relay:v1" || got.RelayRunAsUser == nil || *got.RelayRunAsUser != relayUID {
		t.Errorf("relay image or UID not carried: %+v", got)
	}
	if got.WorkspaceClaim != "hive-data" || got.WorkspaceClaimMount != "/data" || got.ServiceAccount != "hive" || got.SchedulerName != "spyre-scheduler" || got.TTLSeconds != 600 {
		t.Errorf("scalar fields not carried: %+v", got)
	}
	if got.NodeSelector["accelerator"] != "spyre" {
		t.Errorf("node selector not carried: %+v", got.NodeSelector)
	}
	if got.Affinity != affinity {
		t.Errorf("affinity not carried: %+v", got.Affinity)
	}
	if len(got.Tolerations) != 1 || got.Tolerations[0].Key != "spyre" || got.Tolerations[0].Effect != "NoSchedule" {
		t.Errorf("tolerations not carried: %+v", got.Tolerations)
	}
	if got.Resources.Limits["ibm.com/spyre_pf"] != "2" || got.Resources.Requests["cpu"] != "4" {
		t.Errorf("resources not carried: %+v", got.Resources)
	}
	if len(got.EnvFromSecrets) != 1 || got.EnvFromSecrets[0] != "artifact-registry" {
		t.Errorf("env_from_secrets not carried: %+v", got.EnvFromSecrets)
	}
	if len(got.ExtraVolumes) != 1 || got.ExtraVolumes[0].Claim != "compile-cache" || !got.ExtraVolumes[0].ReadOnly {
		t.Errorf("volumes not carried: %+v", got.ExtraVolumes)
	}
}

// TestJobOptionsFromConfigRuntimeClassEnv: the env var overrides
// job.runtime_class_name for the launcher.
func TestJobOptionsFromConfigRuntimeClassEnv(t *testing.T) {
	t.Setenv(config.SandboxJobRuntimeClassEnv, "kata-clh")
	if got := JobOptionsFromConfig(config.SandboxJobConfig{RuntimeClassName: "kata"}).RuntimeClassName; got != "kata-clh" {
		t.Errorf("RuntimeClassName = %q, want the env override kata-clh", got)
	}
}
