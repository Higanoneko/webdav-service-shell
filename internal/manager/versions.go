package manager

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
)

// LocalVersions is the versions.json sidecar written next to the deployed
// binaries. It records the last known Shell and WebDAV versions so the
// Manager does not have to query each binary on every check.
type LocalVersions struct {
	Shell  string `json:"shell"`
	WebDAV string `json:"webdav"`
}

func readLocalVersions(path string) (LocalVersions, error) {
	var v LocalVersions
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return v, nil
	}
	if err != nil {
		return v, fmt.Errorf("read versions file %s: %w", path, err)
	}
	if err := json.Unmarshal(b, &v); err != nil {
		return v, fmt.Errorf("parse versions file %s: %w", path, err)
	}
	return v, nil
}

func writeLocalVersions(path string, v LocalVersions) error {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return fmt.Errorf("encode versions: %w", err)
	}
	b = append(b, '\n')
	if err := os.WriteFile(path, b, 0o644); err != nil {
		return fmt.Errorf("write versions file %s: %w", path, err)
	}
	return nil
}
