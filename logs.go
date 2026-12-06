package main

import (
	"io"
	"os"
	"path/filepath"
)

func (c *Container) logPath() string {
	return filepath.Join(filepath.Dir(c.Rootfs), "container.log")
}

func printLogs(id string) error {
	c, err := findContainer(id)
	if err != nil {
		return err
	}

	log, err := os.Open(c.logPath())
	if err != nil {
		return failf("open logs for container %q: %w", id, err)
	}
	defer log.Close()

	if _, err := io.Copy(os.Stdout, log); err != nil {
		return failf("print logs for container %q: %w", id, err)
	}
	return nil
}
