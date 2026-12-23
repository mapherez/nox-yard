package managed

import (
	"context"
	"encoding/json"
	"sort"

	"github.com/mapherez/nox-yard/internal/store"
)

// Runtime labels and discovered services are checked separately via the
// runtime fingerprint. Only user-selected inputs belong in the file guard.
func syncBaseline(project store.ManagedProject, saved ComposeContext) string {
	saved.ObservedLabels = ""
	saved.Services = nil
	encoded, _ := json.Marshal(struct {
		Project   store.ManagedProject
		Selection ComposeContext
	}{project, saved})
	return fingerprint(encoded)
}

func (m *Manager) syncUnchanged(ctx context.Context, name, expected string) bool {
	current, found, err := m.data.ManagedProject(name)
	if err != nil || !found {
		return false
	}
	current, saved, err := m.hydrateDeployment(ctx, current)
	return err == nil && syncBaseline(current, saved) == expected
}

func syncSelection(saved ComposeContext, input Request) ComposeContext {
	next := saved
	if input.Profiles != nil {
		next.Profiles = profileSelection(input.Profiles)
		next.Services = nil
	}
	if input.InterpolationFiles != nil {
		next.EnvFiles = input.InterpolationFiles
	}
	next.Revision++
	return next
}

// Include selected interpolation files and nested dependencies before
// computing the removal list. Always compare against the original bytes.
func syncFileChanges(ctx context.Context, previous store.ManagedProject, selection ComposeContext, source string, variables, files map[string]string, keep bool) ([]string, error) {
	_, saved, err := projectEnvironment(previous)
	if err != nil {
		return nil, err
	}
	candidate, err := deploymentFiles(source, variables, files)
	if err != nil {
		return nil, err
	}
	snapshot := FileSnapshot{Name: previous.Name, Directory: previous.ProjectDir, ComposeFiles: []string{"compose.yml"}, Files: candidate, Context: selection}
	if err := resolveDependencies(ctx, &snapshot, false, saved); err != nil {
		return nil, err
	}
	changes := []string{}
	for name, content := range saved {
		if _, present := files[name]; present {
			continue
		}
		if _, needed := candidate[name]; needed {
			files[name] = content
			continue
		}
		if keep {
			files[name] = content
			changes = append(changes, "Keep unreferenced host file: "+name)
		} else {
			changes = append(changes, "Remove host file: "+name)
		}
	}
	sort.Strings(changes)
	return changes, nil
}

// A source sync changes source, not every saved deployment override. Keep
// declared values/files unless the request explicitly supplies a replacement.
// Empty strings remain explicit overrides, distinct from omitted fields.
func syncInputs(previous store.ManagedProject, source string, variables, files map[string]string) (map[string]string, map[string]string, error) {
	savedVariables, savedFiles, err := projectEnvironment(previous)
	if err != nil {
		return nil, nil, err
	}
	info, err := InspectSource(source)
	if err != nil {
		return nil, nil, err
	}
	nextVariables, nextFiles := map[string]string{}, map[string]string{}
	for _, variable := range Variables(source) {
		if value, ok := savedVariables[variable.Name]; ok && !envFileDefines(files[".env"], variable.Name) {
			nextVariables[variable.Name] = value
		}
	}
	for _, file := range info.EnvFiles {
		if value, ok := savedFiles[file.Path]; ok {
			nextFiles[file.Path] = value
		}
	}
	for key, value := range variables {
		nextVariables[key] = value
	}
	for key, value := range files {
		nextFiles[key] = value
	}
	return nextVariables, nextFiles, nil
}
