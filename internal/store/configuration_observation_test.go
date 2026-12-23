package store

import (
	"errors"
	"testing"
)

func TestStaleDiscoveryCannotUndoConfigurationCommit(t *testing.T) {
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	old := FileConfiguration{Name: "demo", Directory: "/srv/demo", ComposeFiles: `["compose.yaml"]`, State: "ready", Context: `{"revision":1}`}
	for range 2 {
		if err := s.ObserveFileConfiguration(nil, old); err != nil {
			t.Fatal(err)
		}
	}
	saved := old
	saved.Context = `{"revision":2,"profiles":["debug"]}`
	saved.ComposeFiles = `["compose.yaml","override.yml"]`
	if err := s.SetFileConfiguration(saved); err != nil {
		t.Fatal(err)
	}
	stale := old
	stale.Directory = "/old"
	for _, observed := range []*FileConfiguration{nil, &old} {
		if err := s.ObserveFileConfiguration(observed, stale); !errors.Is(err, ErrJobChanged) {
			t.Fatalf("stale discovery: %v", err)
		}
	}
	if got, ok, err := s.FileConfiguration(old.Name); err != nil || !ok || got != saved {
		t.Fatalf("new selection lost: %+v %v", got, err)
	}
}
