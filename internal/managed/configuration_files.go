package managed

import (
	"archive/tar"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"os/exec"
	"path"
	"reflect"
	"slices"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/mapherez/nox-yard/internal/inventory"
	"github.com/mapherez/nox-yard/internal/jobs"
	"github.com/mapherez/nox-yard/internal/store"
	"github.com/moby/moby/api/types/container"
	"gopkg.in/yaml.v3"
)

var ErrFilesMissing = errors.New("project Compose files were not found")

// FileSnapshot is private execution data. Only FileConfigurationView is public.
type FileSnapshot struct {
	observedLocation  *store.FileConfiguration
	Name              string
	Directory         string
	ComposeFiles      []string
	Files             map[string]string
	Resolved          json.RawMessage
	Fingerprint       string
	Problem           string
	Context           ComposeContext
	ActiveServices    []string
	AvailableProfiles []string
	EffectiveProfiles []string
}
type ConfigurationFile struct {
	Path    string `json:"path"`
	Content string `json:"content"`
	Compose bool   `json:"compose"`
	Missing bool   `json:"missing,omitempty"`
}
type ConfigurationVariable struct {
	Unset   bool   `json:"-"`
	Name    string `json:"name"`
	Value   string `json:"value,omitempty"`
	Service string `json:"service"`
	Pending bool   `json:"pending"`
}
type FileConfigurationView struct {
	RefreshWarning     string                  `json:"-"`
	ContextRevision    uint64                  `json:"contextRevision"`
	InterpolationFiles []string                `json:"interpolationFiles"`
	Available          bool                    `json:"available"`
	State              string                  `json:"state"`
	Error              string                  `json:"error,omitempty"`
	Directory          string                  `json:"directory,omitempty"`
	Fingerprint        string                  `json:"fingerprint,omitempty"`
	Files              []ConfigurationFile     `json:"files"`
	Variables          []ConfigurationVariable `json:"variables"`
	ComposeFiles       []string                `json:"composeFiles"`
	Profiles           []string                `json:"profiles"`
	AvailableProfiles  []string                `json:"availableProfiles"`
}
type ConfigurationEdit struct {
	InterpolationFiles *[]string `json:"interpolationFiles,omitempty"`
	Fingerprint        string    `json:"fingerprint"`
	Path               string    `json:"path,omitempty"`
	Content            string    `json:"content"`
	Service            string    `json:"service,omitempty"`
	Variable           string    `json:"variable,omitempty"`
	Profiles           *[]string `json:"profiles,omitempty"`
}

func safeProjectFile(name string) bool {
	return name != "" && name != "." && !path.IsAbs(name) && path.Clean(name) == name && name != ".." && !strings.HasPrefix(name, "../") && !strings.ContainsAny(name, "\\\x00\n\r")
}

// Each path is a validated argument, never interpolated shell source. No file
// values or stderr are included in errors. Refuse symlinks at every level.
const readConfigurationScript = `set -eu
[ -d "/host/$1" ] || exit 72
[ ! -L "/host/$1" ] || exit 73
cd "/host/$1"; shift
for file do
 p="$file"
 while [ "$p" != . ]; do [ ! -L "$p" ] || exit 73; p=$(dirname "$p"); done
 if [ -e "$file" ]; then [ -f "$file" ] || exit 73; tar -c -- "$file"; fi
done`

func readConfigurationFiles(ctx context.Context, directory string, names []string) (map[string]string, error) {
	if !path.IsAbs(directory) || directory == "/" {
		return nil, ErrFilesMissing
	}
	for _, name := range names {
		if !safeProjectFile(name) {
			return nil, fmt.Errorf("%w: configuration path must stay in its project directory", ErrInvalidSource)
		}
	}
	image, err := helperImage(ctx)
	if err != nil {
		return nil, err
	}
	args := helperCommandArgs("--network", "none", "--mount", "type=bind,source="+path.Dir(directory)+",target=/host,readonly", "--entrypoint", "sh", image, "-c", readConfigurationScript, "sh", path.Base(directory))
	args = append(args, names...)
	cmd := exec.CommandContext(ctx, "docker", args...)
	// Concatenated tar streams are decoded separately (one file per stream).
	var output bytes.Buffer
	cmd.Stdout = &boundedConfigurationOutput{buffer: &output}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		var exit *exec.ExitError
		if (errors.As(err, &exit) && exit.ExitCode() == 72) || strings.Contains(stderr.String(), "bind source path does not exist") {
			return nil, ErrFilesMissing
		}
		return nil, fmt.Errorf("%w: original project files are inaccessible, too large or contain symbolic links", ErrConflict)
	}
	result := map[string]string{}
	reader := bytes.NewReader(output.Bytes())
	for reader.Len() > 0 {
		before := reader.Len()
		tr := tar.NewReader(reader)
		for {
			header, err := tr.Next()
			if err == io.EOF {
				break
			}
			if err != nil {
				return nil, ErrInvalidSource
			}
			if header.Typeflag != tar.TypeReg || !slices.Contains(names, header.Name) || header.Size > MaxSourceBytes {
				return nil, ErrInvalidSource
			}
			value, err := io.ReadAll(io.LimitReader(tr, MaxSourceBytes+1))
			if err != nil || len(value) > MaxSourceBytes || !utf8.Valid(value) {
				return nil, ErrInvalidSource
			}
			result[header.Name] = string(value)
		}
		// BusyBox tar pads the end of each archive to a 512-byte boundary, with
		// two zero blocks. archive/tar consumes those blocks before returning EOF.
		if reader.Len() == before {
			break
		}
	}
	return result, nil
}

type boundedConfigurationOutput struct{ buffer *bytes.Buffer }

func (w *boundedConfigurationOutput) Write(value []byte) (int, error) {
	if w.buffer.Len()+len(value) > 8*MaxSourceBytes {
		return 0, ErrInvalidSource
	}
	return w.buffer.Write(value)
}

func configurationEnvFiles(content string) ([]string, error) {
	var root struct {
		Services map[string]struct {
			EnvFile any `yaml:"env_file"`
		} `yaml:"services"`
	}
	if yaml.Unmarshal([]byte(content), &root) != nil {
		return nil, fmt.Errorf("%w: invalid Compose YAML", ErrInvalidSource)
	}
	var result []string
	var add func(any) error
	add = func(value any) error {
		switch v := value.(type) {
		case nil:
			return nil
		case string:
			if !safeProjectFile(v) {
				return fmt.Errorf("%w: env_file must be a project-relative path", ErrInvalidSource)
			}
			result = append(result, v)
		case []any:
			for _, entry := range v {
				if err := add(entry); err != nil {
					return err
				}
			}
		case map[string]any:
			return add(v["path"])
		default:
			return ErrInvalidSource
		}
		return nil
	}
	for _, service := range root.Services {
		if err := add(service.EnvFile); err != nil {
			return nil, err
		}
	}
	return result, nil
}

func (m *Manager) readFileSnapshot(ctx context.Context, name string) (FileSnapshot, error) {
	return m.readFileSnapshotMode(ctx, name, false)
}

func (m *Manager) readFileSnapshotMode(ctx context.Context, name string, allowInvalid bool) (FileSnapshot, error) {
	snapshot := FileSnapshot{Name: name, Files: map[string]string{}}
	location, found, err := m.data.FileConfiguration(name)
	if err != nil {
		return snapshot, err
	}
	if found {
		snapshot.observedLocation = &location
		snapshot.Directory = location.Directory
		_ = json.Unmarshal([]byte(location.ComposeFiles), &snapshot.ComposeFiles)
		_ = json.Unmarshal([]byte(location.Context), &snapshot.Context)
	}
	// A later terminal deployment may change the ordered -f list. Fresh real
	// labels take precedence; Yard's stdin label "-" falls back to the location.
	items, err := m.runtime(ctx, name)
	if err != nil {
		return snapshot, err
	}
	labelDirectory := ""
	var labelFiles []string
	for _, item := range items {
		if item.Config == nil {
			continue
		}
		directory, raw := item.Config.Labels["com.docker.compose.project.working_dir"], item.Config.Labels["com.docker.compose.project.config_files"]
		if directory == "" || raw == "" || raw == "-" {
			continue
		}
		directory = path.Clean(directory)
		files := []string{}
		for _, file := range strings.Split(raw, ",") {
			file = strings.TrimSpace(file)
			if path.IsAbs(file) {
				file = strings.TrimPrefix(file, directory+"/")
			}
			if !safeProjectFile(file) {
				return snapshot, ErrInvalidSource
			}
			files = append(files, file)
		}
		if labelDirectory != "" && (labelDirectory != directory || !slices.Equal(labelFiles, files)) {
			return snapshot, fmt.Errorf("%w: containers disagree on their Compose paths", ErrConflict)
		}
		labelDirectory, labelFiles = directory, files
	}
	observed := sourceLabelSignature(items)
	active, err := m.data.Jobs(ctx, "compose:"+name, true)
	if err != nil {
		return snapshot, err
	}
	observeLabels := !found || len(active) == 0
	if observeLabels && labelDirectory != "" && (snapshot.Context.ObservedLabels == "" || snapshot.Context.ObservedLabels != observed) {
		snapshot.Directory, snapshot.ComposeFiles = labelDirectory, labelFiles
	}
	if observeLabels {
		snapshot.Context.ObservedLabels = observed
	}
	snapshot.Context.Services = nil
	for _, item := range items {
		if item.Config != nil && snapshot.Context.Profiles == nil {
			service := item.Config.Labels["com.docker.compose.service"]
			if service != "" && !slices.Contains(snapshot.Context.Services, service) {
				snapshot.Context.Services = append(snapshot.Context.Services, service)
			}
		}
	}
	sort.Strings(snapshot.Context.Services)
	if len(snapshot.ComposeFiles) == 0 {
		project, managed, err := m.data.ManagedProject(name)
		if err != nil {
			return snapshot, err
		}
		if managed && project.ProjectDir != "" {
			snapshot.Directory = project.ProjectDir
			snapshot.ComposeFiles = []string{"compose.yml"}
		}
	}
	if snapshot.Directory == "" || len(snapshot.ComposeFiles) == 0 {
		return snapshot, ErrFilesMissing
	}
	names := append(slices.Clone(snapshot.ComposeFiles), ".env")
	snapshot.Files, err = readConfigurationFiles(ctx, snapshot.Directory, names)
	if err != nil {
		return snapshot, err
	}
	present := 0
	missing := ""
	for _, file := range snapshot.ComposeFiles {
		if _, exists := snapshot.Files[file]; exists {
			present++
		} else {
			missing = file
		}
	}
	if present == 0 {
		return snapshot, ErrFilesMissing
	}
	if missing != "" {
		if !allowInvalid {
			return snapshot, fmt.Errorf("%w: selected Compose file %s is missing; restore it or remove it from the selection", ErrInvalidSource, missing)
		}
		snapshot.Problem = "Selected Compose file " + missing + " is missing; restore it or remove it from the selection."
	}

	if err := snapshotDependencies(ctx, &snapshot, true); err != nil {
		if !allowInvalid {
			return snapshot, err
		}
		snapshot.Problem = err.Error()
	}

	snapshot.Fingerprint = fileFingerprint(snapshot)
	if err := resolveFileSnapshot(ctx, &snapshot); err != nil {
		if !allowInvalid {
			return snapshot, err
		}
		snapshot.Problem = err.Error()
	}
	return snapshot, nil
}

// Hydration is transient: persisted managed records contain locations only.
func (m *Manager) hydrateFileProject(ctx context.Context, project store.ManagedProject) (store.ManagedProject, error) {
	project, _, err := m.hydrateDeployment(ctx, project)
	return project, err
}

func (m *Manager) hydrateDeployment(ctx context.Context, project store.ManagedProject) (store.ManagedProject, ComposeContext, error) {
	_, found, err := m.data.FileConfiguration(project.Name)
	if err != nil {
		return project, ComposeContext{}, err
	}
	if !found {
		return project, ComposeContext{}, nil
	}
	snapshot, err := m.readFileSnapshot(ctx, project.Name)
	if err != nil {
		return project, ComposeContext{}, err
	}
	if len(snapshot.ComposeFiles) != 1 {
		return project, ComposeContext{}, fmt.Errorf("%w: edit a multi-file project through its Compose file editors", ErrConflict)
	}
	if snapshot.ComposeFiles[0] != "compose.yml" || snapshot.Directory != project.ProjectDir {
		return project, ComposeContext{}, fmt.Errorf("%w: the saved Compose path differs from the deployment path. Review the project files before syncing", ErrConflict)
	}
	project.YAML = snapshot.Files[snapshot.ComposeFiles[0]]
	project.VariablesJSON = "{}"
	env := map[string]string{}
	for name, content := range snapshot.Files {
		if !slices.Contains(snapshot.ComposeFiles, name) {
			env[name] = content
		}
	}
	encoded, _ := json.Marshal(env)
	project.EnvFilesJSON = string(encoded)
	return project, snapshot.Context, nil
}

func resolveFileSnapshot(ctx context.Context, snapshot *FileSnapshot) error {
	return resolveSnapshot(ctx, snapshot)
}

func fileFingerprint(snapshot FileSnapshot) string {
	encoded, _ := json.Marshal(struct {
		Directory    string
		ComposeFiles []string
		Files        map[string]string
		Context      ComposeContext
	}{snapshot.Directory, snapshot.ComposeFiles, snapshot.Files, snapshot.Context})
	return fingerprint(encoded)
}

const saveConfigurationScript = `set -eu
umask 077
mkdir /tmp/config
tar -x -C /tmp/config
host="$1"; shift
owner=$(stat -c '%u:%g' "$host")
if [ "${owner%%:*}" = 0 ]; then owner=$(stat -c '%u:%g' "$(dirname "$host")"); fi
p="$host"; while [ "$p" != / ]; do [ ! -L "$p" ] || exit 73; p=$(dirname "$p"); done
for file do
 p="$file"; while [ "$p" != . ]; do [ ! -L "$host/$p" ] || exit 73; p=$(dirname "$p"); done
 if [ -f "/tmp/config/old/$file" ]; then cmp -s "$host/$file" "/tmp/config/old/$file" || exit 73
 else [ ! -e "$host/$file" ] || exit 73; fi
done
for file do
 if [ -f "/tmp/config/new/$file" ]; then
  if [ -f "/tmp/config/old/$file" ] && cmp -s "/tmp/config/old/$file" "/tmp/config/new/$file"; then continue; fi
  directory="$host/$(dirname "$file")"; mkdir -p "$directory"
  p="$directory"; while [ "$p" != "$host" ]; do if [ "$(stat -c %u "$p")" = 0 ]; then chown "$owner" "$p"; fi; p=$(dirname "$p"); done
  temporary=$(mktemp "$directory/.nox-config-XXXXXX")
  cat "/tmp/config/new/$file" > "$temporary"
  if [ -f "$host/$file" ]; then chmod "$(stat -c %a "$host/$file")" "$temporary"; fileowner=$(stat -c '%u:%g' "$host/$file"); if [ "${fileowner%%:*}" = 0 ]; then fileowner="$owner"; fi; chown "$fileowner" "$temporary"
  else chown "$owner" "$temporary"; fi
  if [ -f "/tmp/config/old/$file" ]; then mv -f "$temporary" "$host/$file"
  else ln "$temporary" "$host/$file"; rm -f "$temporary"; fi
 else
  rm -f -- "$host/$file"
 fi
done`

func saveConfigurationFiles(ctx context.Context, before, after FileSnapshot) error {
	if before.Directory != after.Directory {
		return ErrInvalidSource
	}
	names := []string{}
	var archive bytes.Buffer
	tw := tar.NewWriter(&archive)
	for _, files := range []map[string]string{before.Files, after.Files} {
		for name := range files {
			if !safeProjectFile(name) {
				return ErrInvalidSource
			}
			if !slices.Contains(names, name) {
				names = append(names, name)
			}
		}
	}
	sort.Strings(names)
	for version, files := range map[string]map[string]string{"old": before.Files, "new": after.Files} {
		for name, content := range files {
			if err := tw.WriteHeader(&tar.Header{Name: version + "/" + name, Mode: 0600, Size: int64(len(content))}); err != nil {
				return err
			}
			if _, err := tw.Write([]byte(content)); err != nil {
				return err
			}
		}
	}
	if err := tw.Close(); err != nil {
		return err
	}
	image, err := helperImage(ctx)
	if err != nil {
		return err
	}
	args := helperCommandArgs("-i", "--network", "none", "--mount", "type=bind,source="+path.Dir(before.Directory)+",target="+path.Dir(before.Directory), "--entrypoint", "sh", image, "-c", saveConfigurationScript, "sh", before.Directory)
	args = append(args, names...)
	cmd := exec.CommandContext(ctx, "docker", args...)
	cmd.Stdin = &archive
	if err := cmd.Run(); err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) && exit.ExitCode() == 73 {
			return fmt.Errorf("%w: files changed or cannot be safely written; reload the current files", ErrConflict)
		}
		return fmt.Errorf("%w: file helper did not confirm completion; inspect the private configuration journal", ErrConfigurationRecovery)
	}
	return nil
}

func (m *Manager) Configuration(ctx context.Context, name string) (FileConfigurationView, error) {
	view := FileConfigurationView{State: "ready", Files: []ConfigurationFile{}, Variables: []ConfigurationVariable{}}
	snapshot, err := m.readFileSnapshotMode(ctx, name, true)
	if errors.Is(err, ErrFilesMissing) {
		return view, nil
	}
	if err != nil {
		return view, err
	}
	runtime, err := m.runtime(ctx, name)
	if err != nil {
		return view, err
	}
	if err := m.data.ObserveFileConfiguration(snapshot.observedLocation, configurationLocation(snapshot)); err != nil {
		if errors.Is(err, store.ErrJobChanged) {
			return view, fmt.Errorf("%w: configuration changed during discovery; reload the project", ErrConflict)
		}
		return view, err
	}
	return configurationView(snapshot, runtime), nil
}

func configurationView(snapshot FileSnapshot, runtime []container.InspectResponse) FileConfigurationView {
	view := FileConfigurationView{State: "ready", Available: true, Files: []ConfigurationFile{}, Variables: []ConfigurationVariable{}}
	view.Directory = snapshot.Directory
	view.Fingerprint = snapshot.Fingerprint
	view.ContextRevision = snapshot.Context.Revision
	view.ComposeFiles = slices.Clone(snapshot.ComposeFiles)
	view.InterpolationFiles = []string{".env"}
	if snapshot.Context.EnvFiles != nil {
		view.InterpolationFiles = slices.Clone(*snapshot.Context.EnvFiles)
	}
	view.AvailableProfiles = slices.Clone(snapshot.AvailableProfiles)
	view.Profiles = slices.Clone(snapshot.EffectiveProfiles)
	view.Error = snapshot.Problem
	names := []string{}
	for file := range snapshot.Files {
		names = append(names, file)
	}
	sort.Strings(names)
	for _, file := range names {
		view.Files = append(view.Files, ConfigurationFile{Path: file, Content: snapshot.Files[file], Compose: slices.Contains(snapshot.ComposeFiles, file)})
	}
	for _, file := range snapshot.ComposeFiles {
		if _, exists := snapshot.Files[file]; !exists {
			view.Files = append(view.Files, ConfigurationFile{Path: file, Compose: true, Missing: true})
		}
	}
	model := filePreview(snapshot).model
	actual := map[string][]map[string]string{}
	for _, item := range runtime {
		if item.Config == nil {
			continue
		}
		service := item.Config.Labels["com.docker.compose.service"]
		values := map[string]string{}
		for _, env := range item.Config.Env {
			key, value, _ := strings.Cut(env, "=")
			values[key] = value
		}
		actual[service] = append(actual[service], values)
	}
	for service, definition := range model.Services {
		for key, value := range definition.Environment {
			variable := ConfigurationVariable{Name: key, Service: service, Unset: value == nil, Pending: len(actual[service]) == 0}
			if value != nil {
				variable.Value = *value
			}
			for _, replica := range actual[service] {
				current, present := replica[key]
				if present != (value != nil) || current != variable.Value {
					variable.Pending = true
					break
				}
			}
			view.Variables = append(view.Variables, variable)
		}
	}
	sort.Slice(view.Variables, func(i, j int) bool {
		a, b := view.Variables[i], view.Variables[j]
		if a.Service == b.Service {
			return a.Name < b.Name
		}
		return a.Service < b.Service
	})
	return view
}

// A committed change remains successful even if a subsequent Docker read fails.
// Preserve the committed version and ask the client to retry only the read.
func (m *Manager) configurationAfterCommit(ctx context.Context, snapshot FileSnapshot) FileConfigurationView {
	view, err := m.Configuration(ctx, snapshot.Name)
	if err == nil && view.Available {
		return view
	}
	snapshot.Problem = ""
	snapshot.Fingerprint = fileFingerprint(snapshot)
	view = configurationView(snapshot, nil)
	view.RefreshWarning = "Configuration saved. Reload files to refresh the current configuration and container status."
	return view
}

func (m *Manager) SaveConfiguration(ctx context.Context, name string, input ConfigurationEdit) (FileConfigurationView, error) {
	return m.configurationJob(ctx, name, func(ctx context.Context) (FileConfigurationView, error) { return m.saveConfiguration(ctx, name, input) })
}
func (m *Manager) saveConfiguration(ctx context.Context, name string, input ConfigurationEdit) (FileConfigurationView, error) {
	active, err := m.data.Jobs(ctx, "compose:"+name, true)
	if err != nil {
		return FileConfigurationView{}, err
	}
	owned, _ := jobs.FromContext(ctx)
	for _, job := range active {
		if job.ID != owned.ID {
			return FileConfigurationView{}, store.ErrOperationConflict
		}
	}
	before, err := m.readFileSnapshotMode(ctx, name, true)
	if err != nil {
		return FileConfigurationView{}, err
	}
	if before.Fingerprint != input.Fingerprint {
		return FileConfigurationView{}, fmt.Errorf("%w: configuration changed; reload before saving", ErrConflict)
	}
	after, err := prepareConfigurationEdit(ctx, &before, input)
	if err != nil {
		return FileConfigurationView{}, err
	}
	if err := m.commitConfigurationEdit(ctx, before, after); err != nil {
		return FileConfigurationView{}, err
	}
	if m.changes != nil {
		m.changes.Notify(inventory.Change{Inventory: true})
	}
	return m.configurationAfterCommit(ctx, after), nil
}

// Validate the complete result before writing a service-scoped change. If a
// dotenv assignment is shared, use a literal override on the selected service.
func prepareConfigurationEdit(ctx context.Context, before *FileSnapshot, input ConfigurationEdit) (FileSnapshot, error) {
	after := *before
	after.Files = maps.Clone(before.Files)
	after.Problem = ""
	if input.InterpolationFiles != nil {
		after.Context.EnvFiles = input.InterpolationFiles
	}
	if input.Profiles != nil {
		after.Context.Profiles = input.Profiles
		after.Context.Services = nil
	}
	if input.Profiles == nil && input.InterpolationFiles == nil {
		if input.Variable != "" {
			if err := editConfigurationVariable(&after, input.Service, input.Variable, input.Content); err != nil {
				return after, err
			}
		} else {
			if _, found := after.Files[input.Path]; !found && !slices.Contains(after.ComposeFiles, input.Path) {
				return after, ErrInvalidSource
			}
			after.Files[input.Path] = input.Content
		}
	}
	// Only discovered dependencies existed before the edit. A file supplied
	// by the user must still be absent when the helper checks the host.
	edited := maps.Clone(after.Files)
	if err := snapshotDependencies(ctx, &after, true); err != nil {
		return after, err
	}
	for file, content := range after.Files {
		if _, supplied := edited[file]; !supplied {
			before.Files[file] = content
		}
	}
	err := resolveFileSnapshot(ctx, &after)
	if input.Variable != "" && (err != nil || !isolatedVariableEdit(*before, after, input)) {
		after.Files = maps.Clone(before.Files)
		if err := writeServiceVariable(&after, input.Service, input.Variable, input.Content, true); err != nil {
			return after, err
		}
		if err := resolveFileSnapshot(ctx, &after); err != nil {
			return after, err
		}
		if !isolatedVariableEdit(*before, after, input) {
			return after, fmt.Errorf("%w: this edit would change other settings; review the source files", ErrInvalidSource)
		}
	} else if err != nil {
		return after, err
	}
	after.Context.Revision++
	after.Fingerprint = fileFingerprint(after)
	return after, nil
}

func isolatedVariableEdit(before, after FileSnapshot, input ConfigurationEdit) bool {
	value := filePreview(after).model.Services[input.Service].Environment[input.Variable]
	if value == nil || *value != input.Content || !slices.Equal(before.ActiveServices, after.ActiveServices) {
		return false
	}
	withoutVariable := func(s FileSnapshot) map[string]any {
		var model map[string]any
		if json.Unmarshal(s.Resolved, &model) != nil {
			return nil
		}
		services, _ := model["services"].(map[string]any)
		service, _ := services[input.Service].(map[string]any)
		env, _ := service["environment"].(map[string]any)
		delete(env, input.Variable)
		if len(env) == 0 {
			delete(service, "environment")
		}
		return model
	}
	return reflect.DeepEqual(withoutVariable(before), withoutVariable(after))
}

func editConfigurationVariable(snapshot *FileSnapshot, service, name, value string) error {
	return writeServiceVariable(snapshot, service, name, value, false)
}

func writeServiceVariable(snapshot *FileSnapshot, service, name, value string, localOnly bool) error {
	if !variableNamePattern.MatchString(name) {
		return ErrInvalidSource
	}
	// A service-specific override is unambiguous even when several services
	// share an env_file or use a compound interpolation expression.
	for i := len(snapshot.ComposeFiles) - 1; i >= 0; i-- {
		file := snapshot.ComposeFiles[i]
		var root yaml.Node
		if yaml.Unmarshal([]byte(snapshot.Files[file]), &root) != nil || len(root.Content) == 0 {
			return ErrInvalidSource
		}
		mapping := root.Content[0]
		services := yamlMappingValue(mapping, "services")
		definition := yamlMappingValue(services, service)
		if definition == nil {
			continue
		}
		env := yamlMappingValue(definition, "environment")
		inherited := env != nil && (env.Kind == yaml.AliasNode || yamlMappingValue(env, "<<") != nil)
		if env != nil && env.Kind == yaml.AliasNode {
			alias := *env
			*env = yaml.Node{Kind: yaml.MappingNode, Tag: "!!map", Content: []*yaml.Node{{Kind: yaml.ScalarNode, Tag: "!!merge", Value: "<<"}, &alias}}
		}
		if env != nil && env.Kind == yaml.SequenceNode {
			next := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
			for _, entry := range env.Content {
				k, v, present := strings.Cut(entry.Value, "=")
				tag := "!!str"
				if !present {
					tag = "!!null"
				}
				next.Content = append(next.Content, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: k}, &yaml.Node{Kind: yaml.ScalarNode, Tag: tag, Value: v})
			}
			*env = *next
		}
		if existing := yamlMappingValue(env, name); !localOnly && existing != nil && existing.Kind == yaml.ScalarNode {
			matches := interpolationPattern.FindStringSubmatch(existing.Value)
			if len(matches) > 1 && matches[0] == existing.Value {
				snapshot.Files[".env"] = setDotenvValue(snapshot.Files[".env"], matches[1], value)
				return nil
			}
		}
		if !localOnly && yamlMappingValue(env, name) == nil && !inherited {
			var raw any
			if files := yamlMappingValue(definition, "env_file"); files != nil && files.Decode(&raw) == nil {
				paths := []string{}
				rawPaths := map[string]bool{}
				switch v := raw.(type) {
				case string:
					paths = append(paths, v)
				case []any:
					for _, entry := range v {
						switch v := entry.(type) {
						case string:
							paths = append(paths, v)
						case map[string]any:
							if p, ok := v["path"].(string); ok {
								paths = append(paths, p)
								rawPaths[p] = v["format"] == "raw"
							}
						}
					}
				}
				for i := len(paths) - 1; i >= 0; i-- {
					file := paths[i]
					if envFileDefines(snapshot.Files[file], name) {
						if rawPaths[file] {
							if strings.ContainsAny(value, "\r\n") {
								break
							}
							lines := strings.Split(snapshot.Files[file], "\n")
							for j := len(lines) - 1; j >= 0; j-- {
								key, _, found := strings.Cut(lines[j], "=")
								if found && strings.TrimSpace(key) == name {
									lines[j] = name + "=" + value
									break
								}
							}
							snapshot.Files[file] = strings.Join(lines, "\n")
							return nil
						}
						snapshot.Files[file] = setDotenvValue(snapshot.Files[file], name, value)
						return nil
					}
				}
			}
		}
		if env == nil {
			env = &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
			definition.Content = append(definition.Content, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: "environment"}, env)
		}
		if env.Kind != yaml.MappingNode {
			return ErrInvalidSource
		}
		v := yamlMappingValue(env, name)
		if v == nil {
			v = &yaml.Node{}
			env.Content = append(env.Content, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: name}, v)
		}
		*v = yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: strings.ReplaceAll(value, "$", "$$"), Style: yaml.DoubleQuotedStyle}
		var encoded bytes.Buffer
		encoder := yaml.NewEncoder(&encoded)
		encoder.SetIndent(2)
		if err := encoder.Encode(&root); err != nil {
			return err
		}
		_ = encoder.Close()
		snapshot.Files[file] = encoded.String()
		return nil
	}
	return fmt.Errorf("%w: service was not found in the Compose files", ErrInvalidSource)
}

func setDotenvValue(content, key, value string) string {
	encoded := key + "=" + dotenvLiteral(value)
	lines := strings.Split(content, "\n")
	start, end := dotenvDefinition(lines, key)
	if start >= 0 {
		lines = append(append(lines[:start:start], encoded), lines[end+1:]...)
		return strings.Join(lines, "\n")
	}
	if content != "" && !strings.HasSuffix(content, "\n") {
		content += "\n"
	}
	return content + encoded + "\n"
}

// Locate the effective (last) assignment, skipping quoted multiline values.
// Earlier duplicate assignments remain untouched, as do unrelated comments.
func dotenvDefinition(lines []string, key string) (int, int) {
	start, end := -1, -1
	for i := 0; i < len(lines); i++ {
		line := strings.TrimSpace(lines[i])
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		line = strings.TrimSpace(strings.TrimPrefix(line, "export "))
		name, rest, found := strings.Cut(line, "=")
		if !found {
			name, rest, found = strings.Cut(line, ":")
		}
		if !found {
			continue
		}
		first := i
		rest = strings.TrimSpace(rest)
		if len(rest) > 0 && (rest[0] == '\'' || rest[0] == '"') {
			quote, escaped, closed := rest[0], false, false
			for part := rest[1:]; ; part = lines[i] {
				for j := 0; j < len(part); j++ {
					if escaped {
						escaped = false
						continue
					}
					if part[j] == '\\' {
						escaped = true
						continue
					}
					if part[j] == quote {
						closed = true
						break
					}
				}
				if closed || i+1 >= len(lines) {
					break
				}
				i++
				escaped = false
			}
		}
		if strings.TrimSpace(name) == key {
			start, end = first, i
		}
	}
	return start, end
}
func yamlMappingValue(node *yaml.Node, key string) *yaml.Node {
	if node == nil || node.Kind != yaml.MappingNode {
		return nil
	}
	for i := 0; i+1 < len(node.Content); i += 2 {
		if node.Content[i].Value == key {
			return node.Content[i+1]
		}
	}
	return nil
}
