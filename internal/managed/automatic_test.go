package managed

import (
	"encoding/json"
	"testing"

	"github.com/mapherez/nox-yard/internal/store"
	"github.com/moby/moby/api/types/container"
)

func TestAutomaticRuntimeRequiresRunningHealthyServices(t *testing.T) {
	preview := Preview{model: composeModel{Services: map[string]modelService{}}}
	// A running service without a healthcheck is permitted; stopped normal
	// services and unhealthy checks are not automatic update candidates.
	item := container.InspectResponse{Config: &container.Config{Labels: map[string]string{"com.docker.compose.service": "web"}}, State: &container.State{Running: true, Status: "running"}}
	if !automaticRuntime(preview, []container.InspectResponse{item}) {
		t.Fatal("running service refused")
	}
	for _, state := range []*container.State{{Status: "exited"}, {Running: true, Paused: true}, {Running: true, Health: &container.Health{Status: "unhealthy"}}, {Running: true, OOMKilled: true}} {
		item.State = state
		if automaticRuntime(preview, []container.InspectResponse{item}) {
			t.Fatal("unsafe state admitted", state)
		}
	}
	item.State = &container.State{Running: true}
	item.Config.Labels["com.docker.compose.service"] = "nox-yard"
	if automaticRuntime(preview, []container.InspectResponse{item}) {
		t.Fatal("Yard automatically updated")
	}
}

func TestAutomaticRuntimeAllowsCompletedDeclaredDependencyWithoutStartingStoppedServices(t *testing.T) {
	var preview Preview
	if err := json.Unmarshal([]byte(`{"services":{"web":{"image":"app","depends_on":{"init":{"condition":"service_completed_successfully"}}},"init":{"image":"init"}}}`), &preview.model); err != nil {
		t.Fatal(err)
	}
	runtime := []container.InspectResponse{
		{Config: &container.Config{Labels: map[string]string{"com.docker.compose.service": "web"}}, State: &container.State{Running: true, Status: "running"}},
		{Config: &container.Config{Labels: map[string]string{"com.docker.compose.service": "init"}}, State: &container.State{Status: "exited", ExitCode: 0}},
	}
	if !automaticRuntime(preview, runtime) {
		t.Fatal("declared completed dependency refused")
	}
	runtime[1].State.ExitCode = 1
	if automaticRuntime(preview, runtime) {
		t.Fatal("failed one-shot admitted")
	}
	runtime[1].State.ExitCode = 0
	runtime[0].State.Running = false
	runtime[0].State.Status = "exited"
	if automaticRuntime(preview, runtime) {
		t.Fatal("stopped long-running service admitted")
	}
}

func TestScheduledYardWithCompletedSetup(t *testing.T) {
	var preview Preview
	err := json.Unmarshal([]byte(`{"services":{"nox-yard":{"image":"yard","depends_on":{"auth-setup":{"condition":"service_completed_successfully"}}},"auth-setup":{"image":"yard"}}}`), &preview.model)
	if err != nil {
		t.Fatal(err)
	}
	runtime := []container.InspectResponse{
		{ID: "self", Config: &container.Config{Labels: map[string]string{"com.docker.compose.service": "nox-yard"}}, State: &container.State{Running: true, Health: &container.Health{Status: "healthy"}}},
		{ID: "setup", Config: &container.Config{Labels: map[string]string{"com.docker.compose.service": "auth-setup"}}, State: &container.State{Status: "exited"}},
	}
	if !fileAutomaticRuntime("self", preview, runtime) {
		t.Fatal("completed setup prevented a healthy update")
	}
	if fileAutomaticRuntime("other", preview, runtime) || fileAutomaticRuntime("self", preview, append(runtime, runtime[1])) {
		t.Fatal("accepted a different Yard or unexpected peer")
	}
	runtime[1].State.ExitCode = 1
	if fileAutomaticRuntime("self", preview, runtime) {
		t.Fatal("failed setup accepted")
	}
	runtime[1].State.ExitCode = 0
	runtime[0].State.Health.Status = "unhealthy"
	if fileAutomaticRuntime("self", preview, runtime) {
		t.Fatal("unhealthy Yard accepted")
	}
}

func TestDisabledScheduleSkipsFileWorkerBeforePreparation(t *testing.T) {
	m := creationFixture(t)
	const target = "compose:demo"
	ctx := t.Context()
	if _, err := m.data.SetProjectSchedule(ctx, target, target, true, 100); err != nil {
		t.Fatal(err)
	}
	job, err := store.NewJob(target, "managed", "update", nil)
	if err != nil {
		t.Fatal(err)
	}
	job.ProjectName = "demo"
	job = store.ScheduledJob(store.WithSchedule(ctx, store.ScheduleOccurrence{Key: target, DueAt: 100, Date: "2026-01-01", NextAt: 86500}), job)
	if err := m.data.CreateJob(job); err != nil {
		t.Fatal(err)
	}
	if _, err := m.data.SetProjectSchedule(ctx, target, target, false, 0); err != nil {
		t.Fatal(err)
	}
	// No usable payload or Docker runtime. Neither is needed for an early skip.
	if err := m.executeFileDeployment(ctx, job, workerPayload{}); err != nil {
		t.Fatal(err)
	}
	current, found, err := m.data.Job(job.ID)
	if err != nil || !found || current.Outcome != "skipped" || current.CandidateFingerprint != "" {
		t.Fatal(err, current.Outcome)
	}
}
