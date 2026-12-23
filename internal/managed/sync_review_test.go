package managed

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/mapherez/nox-yard/internal/inventory"
	"github.com/mapherez/nox-yard/internal/store"
	"github.com/moby/moby/api/types/container"
)

func syncFixture(t *testing.T) (store.ManagedProject, ComposeContext) {
	t.Helper()
	files := map[string]string{".env": "TAG=3.23\n", "defaults.env": "TAG=latest\n", "stage.env": "TAG=3.22\n", "app.env": "TOKEN=private-value\n"}
	data, err := json.Marshal(files)
	if err != nil {
		t.Fatal(err)
	}
	project := store.ManagedProject{Name: "demo", ProjectDir: "/srv/projects/demo", SourceKind: "url", SourceURL: "https://example.test/stack.yml", YAML: "services:\n  web:\n    profiles: [debug]\n    image: 'alpine:${TAG:?required}'\n    env_file: [app.env]\n", VariablesJSON: "{}", EnvFilesJSON: string(data)}
	return project, ComposeContext{Profiles: &[]string{"debug"}, EnvFiles: &[]string{"defaults.env", "stage.env"}, Revision: 4}
}

func TestSyncGuardDetectsEditsAndSelectionChanges(t *testing.T) {
	m := creationFixture(t)
	project, selection := syncFixture(t)
	ctx := t.Context()
	if err := m.data.SaveManagedProject(project); err != nil {
		t.Fatal(err)
	}
	reviewed := syncBaseline(project, ComposeContext{})
	if !m.syncUnchanged(ctx, project.Name, reviewed) || m.syncUnchanged(ctx, project.Name, "") {
		t.Fatal("matching or missing baseline mishandled")
	}
	for _, edit := range []func(*store.ManagedProject){
		func(p *store.ManagedProject) { p.YAML += "# after submission\n" },
		func(p *store.ManagedProject) {
			p.EnvFilesJSON = strings.Replace(p.EnvFilesJSON, "private-value", "new", 1)
		},
	} {
		changed := project
		edit(&changed)
		if err := m.data.SaveManagedProject(changed); err != nil {
			t.Fatal(err)
		}
		if m.syncUnchanged(ctx, project.Name, reviewed) {
			t.Fatal("accepted a changed file")
		}
	}
	reviewed = syncBaseline(project, selection)
	for _, edit := range []func(*ComposeContext){
		func(s *ComposeContext) { s.EnvFiles = &[]string{"stage.env", "defaults.env"} },
		func(s *ComposeContext) { s.Profiles = &[]string{} },
		func(s *ComposeContext) { s.Revision++ },
	} {
		changed := selection
		edit(&changed)
		if syncBaseline(project, changed) == reviewed {
			t.Fatal("ignored saved selection change")
		}
	}
}

func TestSyncRetainsNestedDependenciesAndReviewsRemoval(t *testing.T) {
	previous, saved := syncFixture(t)
	_, old, _ := projectEnvironment(previous)
	old["shared/stack.yml"] = "services:\n  worker: {image: alpine, env_file: [local.env]}\n"
	old["shared/local.env"] = "SERVICE=private-value\n"
	data, _ := json.Marshal(old)
	previous.EnvFilesJSON = string(data)
	const source = "include: [shared/stack.yml]\n"
	for _, keep := range []bool{false, true} {
		variables, files, err := syncInputs(previous, source, nil, nil)
		if err != nil {
			t.Fatal(err)
		}
		changes, err := syncFileChanges(t.Context(), previous, saved, source, variables, files, keep)
		if err != nil {
			t.Fatal(err)
		}
		want := maps.Clone(old)
		action := "Keep unreferenced host file: app.env"
		if !keep {
			delete(want, "app.env")
			action = "Remove host file: app.env"
		}
		if !maps.Equal(files, want) || !slices.Equal(changes, []string{action}) {
			t.Fatalf("incorrect dependency set or change list %v", changes)
		}
	}
}

func TestSyncDiscoveryAndPreviousContext(t *testing.T) {
	requireCompose(t)
	m := creationFixture(t)
	project, saved := syncFixture(t)
	ctx := t.Context()
	if err := m.data.SaveManagedProject(project); err != nil {
		t.Fatal(err)
	}
	source := Source{Kind: "url", URL: project.SourceURL, YAML: project.YAML}
	m.loadSource = func(context.Context, SourceInput) (Source, error) { return source, nil }
	request := Request{Name: project.Name, Mode: "new", Source: SourceInput{Kind: "url", URL: project.SourceURL}}
	choice, _, err := m.Preview(ctx, request)
	if err != nil || choice.Fingerprint != "" || !slices.Equal(choice.Duplicates, []string{project.Name}) {
		t.Fatal("saved inputs required before discovery", err)
	}
	if _, err := m.Submit(ctx, request); !errors.Is(err, ErrConflict) {
		t.Fatal("discovery is not a deployable preview", err)
	}
	request.Name = "copy"
	request.Mode = "copy"
	if _, _, err := m.Preview(ctx, request); err == nil {
		t.Fatal("copy silently inherited another project's inputs")
	}
	next := syncSelection(saved, Request{})
	if next.Revision != 5 || next.Profiles == nil || !slices.Equal(*next.Profiles, *saved.Profiles) {
		t.Fatal("lost saved selection")
	}
	variables, files, err := syncInputs(project, source.YAML, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	changes, err := syncFileChanges(ctx, project, next, source.YAML, variables, files, false)
	if err != nil || len(changes) != 0 {
		t.Fatal("no-op dropped files", changes, err)
	}
	preview, err := validateWithContext(ctx, project.Name, source, variables, files, project.ProjectDir, next)
	if err != nil || len(preview.Services) != 1 || preview.Services[0].Image != "alpine:3.22" {
		t.Fatal("changed interpolated image", err)
	}
	if changes := describeSourceChanges(ctx, project.Name, project, saved, source, variables, files, project.ProjectDir, preview); len(changes) != 0 {
		t.Fatal("no-op reported changes", changes)
	}
	changed := syncSelection(saved, Request{InterpolationFiles: &[]string{".env"}})
	other, err := validateWithContext(ctx, project.Name, source, variables, files, project.ProjectDir, changed)
	if err != nil || other.Services[0].Image != "alpine:3.23" || preview.Fingerprint == other.Fingerprint {
		t.Fatal("ignored explicit selection", err)
	}
	if got := describeSourceChanges(ctx, project.Name, project, saved, source, variables, files, project.ProjectDir, other); !slices.Equal(got, []string{"Image changed for web"}) {
		t.Fatal(got)
	}
	empty := syncSelection(saved, Request{Profiles: []string{}, InterpolationFiles: &[]string{}})
	if empty.Profiles == nil || len(*empty.Profiles) != 0 || empty.EnvFiles == nil || len(*empty.EnvFiles) != 0 {
		t.Fatal("explicit empty selection lost")
	}
	rollback, err := m.snapshotDeployment(ctx, project, nil, saved)
	if err != nil {
		t.Fatal("previous selection could not be resolved", err)
	}
	raw, _ := json.Marshal(workerPayload{Context: next, Deployment: rollback})
	var recovered workerPayload
	if err := json.Unmarshal(raw, &recovered); err != nil || recovered.Context.Revision != 5 || syncBaseline(project, recovered.Deployment.PreviousContext) != syncBaseline(project, saved) {
		t.Fatal("journal lost previous or next selection", err)
	}
}

type adoptionInventory struct{ previewInventory }

func (adoptionInventory) Snapshot(context.Context) (inventory.Snapshot, error) {
	return inventory.Snapshot{Projects: []inventory.Project{{ID: "compose:sample"}}}, nil
}

func TestAdoptionComparesFinalEnvironmentBeforeCreatingFiles(t *testing.T) {
	requireCompose(t)
	m := creationFixture(t)
	m.inventory = adoptionInventory{}
	_, item, defaults := adoptionSample(t)
	item.Mounts = nil
	item.HostConfig.PortBindings = nil
	item.Config.Labels["com.docker.compose.project.working_dir"] = "/srv/original"
	m.runtime = func(context.Context, string) ([]container.InspectResponse, error) {
		return []container.InspectResponse{item}, nil
	}
	m.imageDefaults = func(_ context.Context, image string) (imageDefaults, error) { return defaults[image], nil }
	request := Request{Name: "sample", Mode: "adopt", Source: SourceInput{Kind: "paste", YAML: "services:\n  web:\n    image: alpine:3.23\n    environment: {TOKEN: '${TOKEN}'}\n"}, Variables: map[string]string{"TOKEN": "secret-value"}, EnvFiles: map[string]string{".env": "EXISTING=1\n"}}
	onDisk := request.EnvFiles[".env"]
	calls := 0
	m.adoptionFiles = func(_ context.Context, _, _ string, files map[string]string, expected string, write bool) (string, error) {
		calls++
		if files[".env"] != onDisk {
			return "", ErrConflict
		}
		if write && expected != "reviewed" {
			t.Fatal("lost create-only guard")
		}
		return "reviewed", nil
	}
	if _, _, err := m.Preview(t.Context(), request); !errors.Is(err, ErrConflict) || calls != 1 {
		t.Fatal("existing .env would have been overwritten", err)
	}
	onDisk = materializedEnvironment(request.Variables, request.EnvFiles)[".env"]
	result, _, err := m.Preview(t.Context(), request)
	if err != nil || len(result.variables) != 0 || result.envFiles[".env"] != onDisk {
		t.Fatal("review differs from deployment bytes", err)
	}
	m.launch = func(ctx context.Context, data *store.Store, job store.Job, _ string) error {
		if err := data.JobProgress(job.ID, job.Owner, "launching", nil, nil); err != nil {
			t.Fatal(err)
		}
		if err := data.ClaimJob(job.ID, job.Owner); err != nil {
			t.Fatal(err)
		}
		return m.execute(ctx, job)
	}
	request.Fingerprint = result.Fingerprint
	job, err := m.Submit(t.Context(), request)
	if err != nil || calls != 4 {
		t.Fatal("worker did not check exactly the approved bytes", calls, err)
	}
	done, ok, err := m.data.Job(job.ID)
	if err != nil || !ok || done.Status != "succeeded" {
		t.Fatal(done.Status, err)
	}
}
