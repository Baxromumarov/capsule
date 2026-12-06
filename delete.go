package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/sys/unix"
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
	instance := match.instanceName()
	if !validName.MatchString(match.ID) || !validName.MatchString(instance) {
		return failf("invalid stored paths for container %q", id)
	}
	root, err := os.OpenRoot(dataDir)
	if err != nil {
		return failf("open container storage: %w", err)
	}
	defer root.Close()

	if err := match.kill(); err != nil {
		return err
	}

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

func (c *Container) kill() error {
	if c.State == StateStopped || c.Pid == 0 || c.PidStart == 0 || c.BootID == "" {
		return nil
	}
	bootID, err := os.ReadFile("/proc/sys/kernel/random/boot_id")
	if err != nil {
		return failf("read boot ID for container %q: %w", c.Name, err)
	}
	if strings.TrimSpace(string(bootID)) != c.BootID {
		return nil
	}

	fd, err := unix.PidfdOpen(int(c.Pid), 0)
	if err == unix.ESRCH {
		return nil
	}
	if err != nil {
		return failf("open PID %d for container %q: %w", c.Pid, c.Name, err)
	}
	defer unix.Close(fd)

	process, err := readProcess(fmt.Sprintf("/proc/%d/stat", c.Pid))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	if process.start != c.PidStart {
		return nil
	}

	// Killing the PID namespace's init also kills the rest of the container.
	if err := unix.PidfdSendSignal(fd, unix.SIGKILL, nil, 0); err != nil && err != unix.ESRCH {
		return failf("kill container %q (PID %d): %w", c.Name, c.Pid, err)
	}
	poll := []unix.PollFd{{Fd: int32(fd), Events: unix.POLLIN}}
	for {
		n, err := unix.Poll(poll, 5000)
		if err == unix.EINTR {
			continue
		}
		if err != nil {
			return failf("wait for container %q to exit: %w", c.Name, err)
		}
		if n == 0 {
			return failf("container %q did not exit after SIGKILL", c.Name)
		}
		return nil
	}
}
