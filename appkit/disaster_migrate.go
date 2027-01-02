package appkit

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
)

func sameFileContents(a, b string) (bool, error) {
	ab, err := os.ReadFile(a)
	if err != nil {
		return false, err
	}
	bb, err := os.ReadFile(b)
	if err != nil {
		return false, err
	}
	return bytes.Equal(ab, bb), nil
}

// migrateDisasterManifestV1 upgrades a complete version 1 disaster manifest to
// version 2. Version 1 stored fixed file names and did not record roles.
// The archive is complete only when adminity.db, panel.db and auth.db are all present.
func migrateDisasterManifestV1(manifest DisasterManifest, staging string) (DisasterManifest, error) {
	rolesByName := map[string]string{
		"adminity.db": "core",
		"panel.db":    "meta",
		"auth.db":     "auth",
	}
	seen := map[string]bool{}
	out := manifest
	out.Files = make([]DisasterFileEntry, 0, len(manifest.Files))
	for _, entry := range manifest.Files {
		clean := filepath.Base(entry.Name)
		if clean == "." || clean == ".." || clean != entry.Name {
			return DisasterManifest{}, fmt.Errorf("invalid manifest entry name %q", entry.Name)
		}
		if _, err := os.Stat(filepath.Join(staging, clean)); err != nil {
			return DisasterManifest{}, fmt.Errorf("version 1 disaster backup is incomplete: missing archive file %s", entry.Name)
		}
		switch entry.Kind {
		case "sqlite":
			role, ok := rolesByName[entry.Name]
			if !ok {
				return DisasterManifest{}, fmt.Errorf("version 1 disaster backup has unexpected database file %s", entry.Name)
			}
			entry.Roles = []string{role}
			entry.TargetRel = entry.Name
			seen[role] = true
		case "key":
			entry.Roles = []string{"app_key"}
			entry.TargetRel = ".app_key"
		default:
			return DisasterManifest{}, fmt.Errorf("version 1 disaster backup has unsupported file kind %q for %s", entry.Kind, entry.Name)
		}
		out.Files = append(out.Files, entry)
	}
	for _, role := range requiredDisasterDBRoles {
		if !seen[role] {
			return DisasterManifest{}, fmt.Errorf("version 1 disaster backup is incomplete: missing required %q database", role)
		}
	}
	out.Version = disasterManifestVersion
	out.RequiredRoles = append([]string(nil), requiredDisasterDBRoles...)
	return out, nil
}
