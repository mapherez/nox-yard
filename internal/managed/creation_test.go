package managed

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/mapherez/nox-yard/internal/jobs"
	"github.com/mapherez/nox-yard/internal/store"
	"github.com/moby/moby/api/types/container"
)

const sampleYAML = "services:\n  web:\n    image: alpine\n"

func TestCreationInputsUseSameFilesAsReview(t *testing.T) {
	source := Source{YAML: sampleYAML}
	for _, name := range []string{"compose.yml", "./compose.yml", "dir/../compose.yml", "compose.yml/child"} {
		files := map[string]string{name: "unexpected"}
		data, _ := json.Marshal(files)
		if _, err := Validate(t.Context(), "demo", source, nil, files, "/srv/demo"); !errors.Is(err, ErrInvalidSource) {
			t.Fatalf("invalid review path %s: %v", name, err)
		}
		if _, err := projectFiles(store.ManagedProject{YAML: source.YAML, VariablesJSON: "{}", EnvFilesJSON: string(data)}); !errors.Is(err, ErrInvalidSource) {
			t.Fatalf("unexpected host path %s: %v", name, err)
		}
	}
	files, err := projectFiles(store.ManagedProject{YAML: source.YAML, VariablesJSON: `{"TEST":"value"}`, EnvFilesJSON: `{"dir/file":"data"}`})
	if err != nil || files["compose.yml"] != source.YAML || files["dir/file"] != "data" || !strings.Contains(files[".env"], "TEST=") {
		t.Fatal(files, err)
	}
}

func TestCreationWithDeferredInclude(t *testing.T) {
	requireCompose(t)
	src := Source{YAML: "include: [stack.yml]\n"}
	if vars := Variables(src.YAML); vars == nil {
		t.Fatal("variables must be a JSON array")
	}
	preview, err := Validate(t.Context(), "demo", src, nil, map[string]string{"stack.yml": sampleYAML}, "/srv/demo")
	if err != nil || len(preview.Services) != 1 || preview.Services[0].Name != "web" {
		t.Fatal(preview.Services, err)
	}
}

func TestCreationReviewShowsExposureAccessAndActiveProfiles(t *testing.T) {
	requireCompose(t)
	source := Source{YAML: sampleYAML + "    profiles: [debug]\n    ports: ['127.0.0.1:8080:80','[::1]:9090:90']\n    volumes: ['./data:/opt:ro','state:/state:rw']\nvolumes:\n  state: {}\n"}
	if _, err := Validate(t.Context(), "demo", source, nil, nil, "/srv/demo"); !errors.Is(err, ErrInvalidSource) || !strings.Contains(err.Error(), "debug") {
		t.Fatalf("inactive project should mention available profiles: %v", err)
	}
	preview, err := Validate(t.Context(), "demo", source, nil, nil, "/srv/demo", []string{"debug"})
	if err != nil || len(preview.Services) != 1 {
		t.Fatal(err)
	}
	web := preview.Services[0]
	if !slices.Contains(web.Ports, "127.0.0.1:8080:80/tcp") || !slices.Contains(web.Ports, "[::1]:9090:90/tcp") || !slices.Contains(web.Volumes, "bind:/srv/demo/data:/opt:ro") || !slices.Contains(web.Volumes, "volume:state:/state:rw") {
		t.Fatal(web)
	}
}

func TestCreationChecksFixedPortsPerServiceAndReplica(t *testing.T) {
	requireCompose(t)
	for _, tc := range []struct {
		config   string
		conflict bool
	}{
		{"ports: ['8181:80','8181:81']", true},
		{"ports: ['8181:80']\n    deploy: {replicas: 2}", true},
		{"ports: ['80']\n    deploy: {replicas: 2}", false},
		{"ports: ['8181:80/tcp','8181:80/udp']", false},
		{"ports: ['127.0.0.1:8181:80','127.0.0.2:8181:80']", false},
	} {
		_, err := Validate(t.Context(), "demo", Source{YAML: sampleYAML + "    " + tc.config + "\n"}, nil, nil, "/srv/demo")
		if tc.conflict && !errors.Is(err, ErrConflict) || !tc.conflict && err != nil {
			t.Errorf("%s: %v", tc.config, err)
		}
	}
}

func creationFixture(t *testing.T) *Manager {
	t.Helper()
	data, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = data.Close() })
	if err := data.SetProjectsBase("/srv/projects"); err != nil {
		t.Fatal(err)
	}
	manager, err := NewManager(data, previewInventory{})
	if err != nil {
		t.Fatal(err)
	}
	manager.runtime = func(context.Context, string) ([]container.InspectResponse, error) { return nil, nil }
	return manager
}

func TestCreationNameCollisionStillOffersMatchingSync(t *testing.T) {
	requireCompose(t)
	m := creationFixture(t)
	const url = "https://example.test/stack.yml"
	project := store.ManagedProject{Name: "demo", ProjectDir: "/srv/projects/demo", SourceKind: "url", SourceURL: url, YAML: sampleYAML, VariablesJSON: "{}", EnvFilesJSON: "{}"}
	if err := m.data.SaveManagedProject(project); err != nil {
		t.Fatal(err)
	}
	m.loadSource = func(_ context.Context, input SourceInput) (Source, error) {
		return Source{Kind: input.Kind, URL: input.URL, YAML: sampleYAML}, nil
	}
	for _, source := range []SourceInput{{Kind: "paste"}, {Kind: "upload"}, {Kind: "url", URL: "https://example.test/other.yml"}} {
		if _, _, err := m.Preview(t.Context(), Request{Name: "demo", Mode: "new", Source: source}); !errors.Is(err, ErrConflict) {
			t.Fatal(source.Kind, err)
		}
	}
	result, _, err := m.Preview(t.Context(), Request{Name: "demo", Mode: "new", Source: SourceInput{Kind: "url", URL: url}})
	if err != nil || !slices.Contains(result.Duplicates, "demo") {
		t.Fatal(result.Duplicates, err)
	}
}

func TestCreationLaunchFailureAllowsReviewedRetry(t *testing.T) {
	requireCompose(t)
	m := creationFixture(t)
	request := Request{Name: "demo", Mode: "new", Source: SourceInput{Kind: "paste", YAML: sampleYAML}}
	launchErr := errors.New("launcher not available")
	m.launch = func(context.Context, *store.Store, store.Job, string) error { return launchErr }
	submit := func() store.Job {
		t.Helper()
		preview, _, err := m.Preview(t.Context(), request)
		if err != nil {
			t.Fatal(err)
		}
		request.Fingerprint = preview.Fingerprint
		job, err := m.Submit(t.Context(), request)
		if err != nil {
			t.Fatal(err)
		}
		return job
	}
	if job := submit(); job.Outcome != "failed" {
		t.Fatal(job.Outcome)
	}
	if _, found, err := m.data.ManagedProject("demo"); err != nil || found {
		t.Fatal("name still reserved", err)
	}
	launchErr = jobs.ErrLaunchUncertain
	if job := submit(); job.Status != "running" {
		t.Fatal(job.Status)
	}
	if _, found, err := m.data.ManagedProject("demo"); err != nil || !found {
		t.Fatal("uncertain launch lost metadata", err)
	}
	active, err := m.data.Jobs(t.Context(), "compose:demo", true)
	if err != nil || len(active) != 1 {
		t.Fatal("uncertain launch lost ownership", err)
	}
}

func TestInterruptedComposeHelperPreservesCancellation(t *testing.T) {
	if _, err := exec.LookPath("sh"); err != nil {
		t.Skip("requires sh")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	started := filepath.Join(t.TempDir(), "started")
	cmd := exec.CommandContext(ctx, "sh", "-c", `echo private-value >&2; touch "$1"; exec sleep 10`, "test", started)
	done := make(chan error, 1)
	go func() { done <- executeComposeHelper(ctx, cmd) }()
	for {
		if _, err := os.Stat(started); err == nil {
			break
		}
		select {
		case <-ctx.Done():
			t.Fatal("helper did not start")
		case <-time.After(5 * time.Millisecond):
		}
	}
	cancel()
	if err := <-done; !errors.Is(err, context.Canceled) || strings.Contains(err.Error(), "private-value") {
		t.Fatal(err)
	}
	if err := executeComposeHelper(ctx, exec.CommandContext(ctx, "nonexistent-program")); err == nil || errors.Is(err, context.Canceled) {
		t.Fatal("pre-launch failure marked uncertain", err)
	}
}
