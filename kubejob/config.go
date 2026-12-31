package kubejob

import (
	"os"
	"time"

	"github.com/hivecommons/crux/config"
)

// JobOptionsFromConfig converts the operator's job block into the launcher's
// options. The config package deliberately owns its own types so it does not
// import the launcher; this is the one place the two shapes meet.
func JobOptionsFromConfig(job config.SandboxJobConfig) Options {
	opts := Options{
		WorkspaceClaim:      job.WorkspaceClaim,
		WorkspaceClaimMount: job.WorkspaceClaimMount,
		WorkspaceTransport:  job.WorkspaceTransport,
		WorkspaceSizeLimit:  job.WorkspaceSizeLimit,
		Namespace:           job.Namespace,
		NodeSelector:        job.NodeSelector,
		Affinity:            job.Affinity,
		ServiceAccount:      job.ServiceAccount,
		SchedulerName:       job.SchedulerName,
		RuntimeClassName:    job.EffectiveRuntimeClassName(os.Getenv),
		PodLabels:           job.PodLabels,
		PodAnnotations:      job.PodAnnotations,
		EnvFromSecrets:      append([]string(nil), job.EnvFromSecrets...),
		ImagePullSecrets:    append([]string(nil), job.ImagePullSecrets...),
		TTLSeconds:          job.TTLSeconds,
		ScheduleTimeout:     time.Duration(job.ScheduleTimeoutS) * time.Second,
		StartGrace:          time.Duration(job.EffectiveStartGraceS(os.Getenv)) * time.Second,
		RelayImage:          job.RelayImage,
		RelayRunAsUser:      job.RelayRunAsUser,
		AdmissionWarnOnly:   !job.RequiresAdmissionPolicy(),
		Resources: Resources{
			Limits:   job.Resources.Limits,
			Requests: job.Resources.Requests,
		},
	}
	for _, t := range job.Tolerations {
		opts.Tolerations = append(opts.Tolerations, Toleration{Key: t.Key, Operator: t.Operator, Value: t.Value, Effect: t.Effect})
	}
	for _, v := range job.Volumes {
		opts.ExtraVolumes = append(opts.ExtraVolumes, VolumeMount{Name: v.Name, Claim: v.Claim, MountPath: v.MountPath, ReadOnly: v.ReadOnly})
	}
	return opts
}
