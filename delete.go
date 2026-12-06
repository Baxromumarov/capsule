package main

import (
	"os"
	"path/filepath"
)

func deleteContainer(id string) error {
	home, err := os.UserHomeDir()
	if err != nil {
		return failf("resolve home directory for container deletion: %w", err)
	}
	
	dataDir := filepath.Join(home, ".local/share/capsule")
	records, err := loadContainers(dataDir)
	if err != nil {
		return err
	}

	var match *Container
	for i := range records {
		c := &records[i]
		if c.ID != id && c.shortID() != id {
			continue
		}
		if match != nil {
			return failf("container ID %q is ambiguous; use the full ID", id)
		}
		match = c
	}
	if match == nil {
		return failf("no container with ID %q", id)
	}
	if match.State != StateStopped {
		return failf("container %q is %s; only stopped containers can be deleted", match.Name, match.State)
	}

	instance := match.instanceName()
	if !validName.MatchString(match.ID) || !validName.MatchString(instance) {
		return failf("invalid stored paths for container %q", id)
	}
	root, err := os.OpenRoot(dataDir)
	if err != nil {
		return failf("open container storage: %w", err)
	}
	defer root.Close()

	for _, path := range []string{
		filepath.Join("containers", instance),
		filepath.Join("storage", "containers", instance),
	} {
		if err := root.RemoveAll(path); err != nil {
			return failf("remove container %q files at %q: %w", id, path, err)
		}
	}
	
	if err := root.Remove(filepath.Join("state", match.ID+".json")); err != nil && !os.IsNotExist(err) {
		return failf("remove metadata for container %q: %w", id, err)
	}
	
	return nil
}
