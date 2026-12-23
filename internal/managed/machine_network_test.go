package managed

import (
	"os"
	"strings"
	"testing"

	"github.com/mapherez/nox-yard/internal/store"
	"gopkg.in/yaml.v3"
)

func TestNetworkPreparationPreservesProjectAndUpdatesPersistentPorts(t *testing.T) {
	before := FileSnapshot{Directory: "/srv/yard", ComposeFiles: []string{"compose.yaml"}, Files: map[string]string{
		"compose.yaml": "services:\n  nox-yard:\n    image: yard:fixture\n    ports: ['8095:8080']\n    environment: ['NOX_DATA_DIR=/data', 'SECRET=private-value']\n    volumes: ['./data:/data']\n  other:\n    image: alpine\n    ports: ['9090:90']\n",
		".env":         "# keep this\nOTHER=value\nNOX_PORT=8095\n",
	}}
	network := store.MachineNetwork{Yard: store.NetworkEndpoint{Bind: "127.0.0.1", Port: 18095}, MCP: store.NetworkEndpoint{Bind: "0.0.0.0", Port: 18096}}
	after, err := prepareNetworkFiles(before, network)
	if err != nil {
		t.Fatal(err)
	}
	var root map[string]any
	if err := yaml.Unmarshal([]byte(after.Files["compose.yaml"]), &root); err != nil {
		t.Fatal(err)
	}
	services := root["services"].(map[string]any)
	yard := services["nox-yard"].(map[string]any)
	if len(yard["ports"].([]any)) != 2 || len(services["other"].(map[string]any)["ports"].([]any)) != 1 {
		t.Fatal("ports changed outside Yard")
	}
	env := yard["environment"].(map[string]any)
	if env["SECRET"] != "private-value" || env["NOX_MCP_LISTEN_ADDR"] != ":8081" {
		t.Fatal("environment lost")
	}
	if !strings.Contains(after.Files[".env"], "OTHER=value") || !strings.Contains(after.Files[".env"], "NOX_MCP_PORT") || !strings.Contains(after.Files[".env"], "18096") {
		t.Fatal("persistent dotenv not updated")
	}
	if before.Files["compose.yaml"] == after.Files["compose.yaml"] || before.Files[".env"] == after.Files[".env"] || strings.Contains(before.Files[".env"], "18096") {
		t.Fatal("original snapshot changed")
	}
}
func TestNetworkPreparationRejectsAmbiguousPortMerges(t *testing.T) {
	before := FileSnapshot{ComposeFiles: []string{"a.yaml", "b.yaml"}, Files: map[string]string{"a.yaml": "services: {nox-yard: {ports: ['8095:8080']}}", "b.yaml": "services: {nox-yard: {ports: ['8096:8081']}}"}}
	network := store.MachineNetwork{Yard: store.NetworkEndpoint{Bind: "127.0.0.1", Port: 8095}, MCP: store.NetworkEndpoint{Bind: "127.0.0.1", Port: 8096}}
	if _, err := prepareNetworkFiles(before, network); err == nil {
		t.Fatal("ambiguous merge accepted")
	}
}

func TestNetworkChangeProtectsEnrolledOrigin(t *testing.T) {
	requireCompose(t)
	m := creationFixture(t)
	shipped, err := os.ReadFile("../../compose.yaml")
	if err != nil {
		t.Fatal(err)
	}
	current := store.NetworkEndpoint{Bind: "127.0.0.1", Port: 8095}
	requested := store.MachineNetwork{Yard: store.NetworkEndpoint{Bind: "127.0.0.1", Port: 9012}, MCP: store.NetworkEndpoint{Bind: "127.0.0.1", Port: 8096}}
	for _, origin := range []string{"http://127.0.0.1:8095", "https://yard.example.test"} {
		t.Run(origin, func(t *testing.T) {
			if err := m.data.SaveNoXLoginConfiguration(store.NoXLoginConfig{Origin: origin}); err != nil {
				t.Fatal(err)
			}
			before := FileSnapshot{Name: "nox-yard", Directory: "/srv/yard", ComposeFiles: []string{"compose.yaml"}, Files: map[string]string{"compose.yaml": string(shipped), ".env": "NOX_PUBLIC_URL=" + origin + "\nNOX_AUTH_PUBLIC_URL=https://auth.example.test\n"}}
			after, err := prepareNetworkFiles(before, requested)
			if err != nil {
				t.Fatal(err)
			}
			if err := resolveFileSnapshot(t.Context(), &after); err != nil {
				t.Fatal(err)
			}
			if err := m.checkNetworkOrigin(current, requested.Yard, after, ""); err == nil || !strings.Contains(err.Error(), "auth-setup") {
				t.Fatal("web port changed without a decision on the login URL", err)
			}
			if err := m.checkNetworkOrigin(current, requested.Yard, after, "http://127.0.0.1:9012"); err == nil {
				t.Fatal("accepted a different public origin without registration")
			}
			if err := m.checkNetworkOrigin(current, current, after, ""); err != nil {
				t.Fatal("MCP-only change required an unrelated confirmation", err)
			}
			if strings.HasPrefix(origin, "https://") {
				if err := m.checkNetworkOrigin(current, requested.Yard, after, origin); err != nil {
					t.Fatal("unchanged proxy URL blocked", err)
				}
			}
			after.Files[".env"] = strings.Replace(after.Files[".env"], origin, "https://moved.example.test", 1)
			if err := resolveFileSnapshot(t.Context(), &after); err != nil {
				t.Fatal(err)
			}
			if err := m.checkNetworkOrigin(current, requested.Yard, after, origin); err == nil {
				t.Fatal("candidate URL differs from enrollment")
			}
		})
	}
}
