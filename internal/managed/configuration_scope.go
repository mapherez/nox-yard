package managed

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"sort"
	"strings"

	"github.com/mapherez/nox-yard/internal/recreate"
	"github.com/mapherez/nox-yard/internal/store"
	"github.com/moby/moby/api/types/container"
)

func serviceRuntime(runtime []container.InspectResponse, service string) []container.InspectResponse {
	if service == "" {
		return runtime
	}
	selected := []container.InspectResponse{}
	for _, item := range runtime {
		if item.Config != nil && item.Config.Labels["com.docker.compose.service"] == service {
			selected = append(selected, item)
		}
	}
	return selected
}

func otherServiceRuntime(runtime []container.InspectResponse, service string) []container.InspectResponse {
	other := []container.InspectResponse{}
	for _, item := range runtime {
		if item.Config == nil || item.Config.Labels["com.docker.compose.service"] != service {
			other = append(other, item)
		}
	}
	return other
}

func fileOperationFingerprint(source FileSnapshot, runtime []container.InspectResponse, operation, service string) string {
	type observedState struct {
		Running   bool
		StartedAt string
		Restarts  int
	}
	states := map[string]observedState{}
	for _, item := range runtime {
		if item.State != nil {
			states[item.ID] = observedState{item.State.Running, item.State.StartedAt, item.RestartCount}
		}
	}
	encoded, _ := json.Marshal(struct {
		Files, Runtime, Operation, Service string
		Running                            map[string]observedState
	}{source.Fingerprint, adoptionRuntimeFingerprint(runtime), operation, service, states})
	return fingerprint(encoded)
}

func fileServiceRuntime(source FileSnapshot, runtime []container.InspectResponse, service string) ([]container.InspectResponse, error) {
	if service == "" {
		selected := selectedFileRuntime(source, runtime, service)
		states := map[string]bool{}
		for _, item := range selected {
			if item.Config == nil || item.State == nil {
				return nil, ErrConflict
			}
			name := item.Config.Labels["com.docker.compose.service"]
			if running, ok := states[name]; ok && running != item.State.Running {
				return nil, fmt.Errorf("%w: service %s has both running and stopped replicas. Align their states before recreating the project", ErrConflict, name)
			}
			states[name] = item.State.Running
		}
		return selected, nil
	}
	if _, exists := filePreview(source).model.Services[service]; !exists {
		return nil, fmt.Errorf("%w: the selected service is absent from the current Compose configuration", ErrInvalidSource)
	}
	selected := serviceRuntime(runtime, service)
	if len(selected) == 0 {
		return nil, fmt.Errorf("%w: the selected service has no existing containers", ErrConflict)
	}
	if _, active := expectedServices(scopedFilePreview(source, service).model)[service]; !active {
		return nil, fmt.Errorf("%w: the selected service must have at least one configured replica", ErrInvalidSource)
	}
	for _, item := range selected {
		if item.State == nil || selected[0].State == nil || item.State.Running != selected[0].State.Running {
			return nil, fmt.Errorf("%w: selected service replicas must share their running/stopped state", ErrConflict)
		}
	}
	for _, item := range otherServiceRuntime(runtime, service) {
		if item.HostConfig == nil {
			return nil, ErrConflict
		}
		refs := append([]string{string(item.HostConfig.NetworkMode), string(item.HostConfig.IpcMode), string(item.HostConfig.PidMode)}, item.HostConfig.VolumesFrom...)
		refs = append(refs, item.HostConfig.Links...)
		for _, ref := range refs {
			ref = strings.TrimPrefix(ref, "container:")
			ref, _, _ = strings.Cut(ref, ":")
			ref = strings.TrimPrefix(ref, "/")
			for _, target := range selected {
				if ref == target.ID || ref == strings.TrimPrefix(target.Name, "/") || (len(ref) >= 12 && strings.HasPrefix(target.ID, ref)) {
					return nil, fmt.Errorf("%w: another service shares the selected service's namespace, links or volumes-from", ErrInvalidSource)
				}
			}
		}
	}
	return selected, nil
}

func scopedFilePreview(source FileSnapshot, service string) Preview {
	preview := filePreview(source)
	if service != "" {
		definition := preview.model.Services[service]
		if expectedServices(preview.model)[service].oneshot {
			if definition.Labels == nil {
				definition.Labels = map[string]string{}
			}
			definition.Labels["nox-yard.lifecycle"] = "oneshot"
		}
		definition.Profiles = nil // Explicit service selection activates that service.
		preview.model.Services = map[string]modelService{service: definition}
		preview.model.ActiveServices = []string{service}
	}
	return preview
}

// The same plan drives review and startup. Compose may start dependencies of
// an explicitly started service, even when they were left stopped on the host.
func fileServicePlan(preview Preview, selected []container.InspectResponse, service string, defaults map[string]imageDefaults) ([]recreate.ServicePlan, error) {
	expected := expectedServices(preview.model)
	plans := map[string]*recreate.ServicePlan{}
	for name, want := range expected {
		image := preview.model.Services[name].Image
		local := defaults[image]
		plans[name] = &recreate.ServicePlan{Name: name, Image: image, ImageID: local.ID, Platform: local.Platform, Replicas: want.replicas, OneShot: want.oneshot, Start: true}
	}
	for _, item := range selected {
		if item.Config == nil || item.State == nil {
			return nil, ErrConflict
		}
		name := item.Config.Labels["com.docker.compose.service"]
		plan := plans[name]
		if plan == nil {
			return nil, fmt.Errorf("%w: review the active replica count for service %s before recreation", ErrConflict, name)
		}
		plan.Current++
		plan.Start = item.State.Running
	}
	if service == "" {
		visited := map[string]bool{}
		var checkDependencies func(string) error
		checkDependencies = func(name string) error {
			if visited[name] {
				return nil
			}
			visited[name] = true
			for dependency := range preview.model.Services[name].DependsOn {
				dep := plans[dependency]
				if dep == nil {
					continue
				}
				if !dep.Start && !dep.OneShot {
					return fmt.Errorf("%w: starting %s would also start stopped dependency %s. Review the project before recreation", ErrConflict, name, dependency)
				}
				dep.Start = true
				if err := checkDependencies(dependency); err != nil {
					return err
				}
			}
			return nil
		}
		for name, plan := range plans {
			if plan.Start {
				if err := checkDependencies(name); err != nil {
					return nil, err
				}
			}
		}
	}
	result := make([]recreate.ServicePlan, 0, len(plans))
	for _, plan := range plans {
		result = append(result, *plan)
	}
	sort.Slice(result, func(i, j int) bool { return result[i].Name < result[j].Name })
	if len(result) == 0 {
		return nil, fmt.Errorf("%w: no active services to recreate", ErrInvalidSource)
	}
	return result, nil
}

func reviewedFileFingerprint(source FileSnapshot, runtime []container.InspectResponse, operation, service string, plans []recreate.ServicePlan) string {
	base := fileOperationFingerprint(source, runtime, operation, service)
	if operation != "recreate" {
		return base
	}
	encoded, _ := json.Marshal(plans)
	return fingerprint(append([]byte(base), encoded...))
}

func fileCreateArgs(operation, service string) []string {
	args := []string{"up", "--no-start", "--no-build", "--pull", "never"}
	if service != "" {
		args = append(args, "--no-deps")
	}
	if operation == "recreate" {
		args = append(args, "--force-recreate")
	}
	if service != "" {
		args = append(args, service)
	}
	return args
}

func fileServiceVerification(preview Preview, previous []container.InspectResponse, service string) Preview {
	// Readiness only waits for services that should actually start. The
	// separate identity check still uses every planned replica, including stops.
	plans, err := fileServicePlan(preview, previous, service, nil)
	if err != nil {
		return preview
	}
	preview.model.ActiveServices = []string{}
	for _, plan := range plans {
		if plan.Start {
			preview.model.ActiveServices = append(preview.model.ActiveServices, plan.Name)
		}
	}
	return preview
}

func (m *Manager) verifyFileDeployment(ctx context.Context, name string, targets map[string]string, work *fileDeployment) error {
	current, err := m.runtime(ctx, name)
	if err != nil {
		return err
	}
	preview := scopedFilePreview(work.Source, work.Service)
	prior, err := fileServiceRuntime(work.Source, work.Runtime, work.Service)
	if err != nil {
		return err
	}
	plans, err := fileServicePlan(preview, prior, work.Service, nil)
	if err != nil {
		return err
	}
	actual := selectedFileRuntime(work.Source, current, work.Service)
	if !unchangedImages(preview.model, actual, targets) {
		return store.ErrJobChanged
	}
	for _, plan := range plans {
		for _, item := range serviceRuntime(actual, plan.Name) {
			state := item.State
			if state == nil || state.Dead || state.Restarting || state.Paused || state.Running != (plan.Start && !plan.OneShot) {
				return store.ErrJobChanged
			}
			if plan.Start && plan.OneShot && (state.Status != "exited" || state.ExitCode != 0) {
				return store.ErrJobChanged
			}
		}
	}
	if work.Service == "" {
		selected := map[string]bool{}
		for _, item := range selectedFileRuntime(work.Source, work.Runtime, "") {
			selected[item.ID] = true
		}
		beforePeers, afterPeers := []container.InspectResponse{}, []container.InspectResponse{}
		for _, item := range work.Runtime {
			if !selected[item.ID] {
				beforePeers = append(beforePeers, item)
			}
		}
		for _, item := range current {
			if item.Config != nil && !slices.Contains(work.Source.ActiveServices, item.Config.Labels["com.docker.compose.service"]) {
				afterPeers = append(afterPeers, item)
			}
		}
		if work.Source.ActiveServices != nil && (adoptionRuntimeFingerprint(beforePeers) != adoptionRuntimeFingerprint(afterPeers) || !sameRunningState(beforePeers, afterPeers)) {
			return store.ErrJobChanged
		}
		return nil
	}
	before, after := otherServiceRuntime(work.Runtime, work.Service), otherServiceRuntime(current, work.Service)
	if adoptionRuntimeFingerprint(before) != adoptionRuntimeFingerprint(after) || !sameRunningState(before, after) {
		return store.ErrJobChanged
	}
	return nil
}

func selectedFileRuntime(source FileSnapshot, runtime []container.InspectResponse, service string) []container.InspectResponse {
	if service != "" {
		return serviceRuntime(runtime, service)
	}
	if source.ActiveServices == nil {
		return runtime
	}
	selected := []container.InspectResponse{}
	for _, item := range runtime {
		if item.Config != nil && slices.Contains(source.ActiveServices, item.Config.Labels["com.docker.compose.service"]) {
			selected = append(selected, item)
		}
	}
	return selected
}
