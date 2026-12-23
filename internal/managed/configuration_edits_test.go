package managed

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"testing"

	"github.com/mapherez/nox-yard/internal/store"
	"github.com/moby/moby/api/types/container"
)

func TestServiceEditLeavesSharedInputsIntact(t *testing.T) {
	requireCompose(t)
	for _, tc := range []struct{ name, definition, file, content string }{
		{"dotenv", "env_file: shared.env", "shared.env", "TOKEN=old\n"},
		{"interpolation", "environment: {TOKEN: '${SECRET}'}", ".env", "SECRET=old\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := "services:\n  web:\n    image: alpine\n    " + tc.definition + "\n  worker:\n    image: alpine\n    " + tc.definition + "\n"
			before := FileSnapshot{Name: "test", Directory: "/srv/test", ComposeFiles: []string{"compose.yml"}, Files: map[string]string{"compose.yml": src, tc.file: tc.content}}
			if err := resolveSnapshot(t.Context(), &before); err != nil {
				t.Fatal(err)
			}
			after, err := prepareConfigurationEdit(t.Context(), &before, ConfigurationEdit{Service: "web", Variable: "TOKEN", Content: "new"})
			if err != nil {
				t.Fatal(err)
			}
			services := filePreview(after).model.Services
			if after.Files[tc.file] != tc.content || *services["web"].Environment["TOKEN"] != "new" || *services["worker"].Environment["TOKEN"] != "old" {
				t.Fatal("service edit leaked to another service")
			}
		})
	}
}

func TestRestoreMissingComposeFilePreservesAbsence(t *testing.T) {
	requireCompose(t)
	before := FileSnapshot{Name: "test", Directory: "/srv/test", ComposeFiles: []string{"compose.yml", "override.yml"}, Files: map[string]string{"compose.yml": "services:\n  web:\n    image: alpine\n"}}
	edit := ConfigurationEdit{Path: "override.yml", Content: "services:\n  web:\n    image: alpine:3.22\n"}
	after, err := prepareConfigurationEdit(t.Context(), &before, edit)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := before.Files[edit.Path]; ok || after.Files[edit.Path] != edit.Content || filePreview(after).model.Services["web"].Image != "alpine:3.22" {
		t.Fatal("restore requires absent host bytes")
	}
}

func TestConfigurationReportsDriftAcrossAllReplicas(t *testing.T) {
	s := FileSnapshot{Resolved: json.RawMessage(`{"services":{"web":{"environment":{"EMPTY":"","KEY":"new","UNSET":null}}}}`)}
	replica := func(key string) container.InspectResponse {
		return container.InspectResponse{Config: &container.Config{Labels: map[string]string{"com.docker.compose.service": "web"}, Env: []string{"KEY=" + key, "EMPTY="}}}
	}
	runtime := []container.InspectResponse{replica("old"), replica("new")}
	for range 2 {
		vars := configurationView(s, runtime).Variables
		if len(vars) != 3 || vars[0].Unset || vars[0].Pending || !vars[1].Pending || !vars[2].Unset || vars[2].Pending {
			t.Fatalf("wrong pending/unset state: %+v", vars)
		}
		slices.Reverse(runtime)
	}
}

func TestCommittedSnapshotSurvivesFailedRefresh(t *testing.T) {
	data, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer data.Close()
	m := &Manager{data: data, runtime: func(context.Context, string) ([]container.InspectResponse, error) { return nil, errors.New("offline") }}
	s := FileSnapshot{Name: "demo", Context: ComposeContext{Revision: 2}, Files: map[string]string{"compose.yml": "saved"}}
	v := m.configurationAfterCommit(t.Context(), s)
	if !v.Available || v.RefreshWarning == "" || v.ContextRevision != 2 || v.Fingerprint != fileFingerprint(s) || v.Files[0].Content != "saved" {
		t.Fatalf("missing committed state: %+v", v)
	}
}
