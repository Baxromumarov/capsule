package main

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

const cGroupPath = "/sys/fs/cgroup"

var errNeedsDelegation = errors.New("launcher needs a systemd unit with DelegateSubgroup=capsule-launcher")

func (c Cgroup) controllers() []string {
	controllers := []string{"memory", "pids"}
	if c.CPU != "" || c.CPUShares != "" {
		controllers = append(controllers, "cpu")
	}

	if c.CPUSet != "" {
		controllers = append(controllers, "cpuset")
	}
	return controllers
}

func (c *Container) setCGroup(limits map[string]string) (string, error) {
	if _, err := os.Stat(cGroupPath + "/cgroup.controllers"); err != nil {
		return "", failf("inspect cgroup v2 controllers: %w", err)
	}

	membership, err := os.ReadFile("/proc/self/cgroup")
	if err != nil {
		return "", failf("read launcher cgroup membership: %w", err)
	}

	path, ok := strings.CutPrefix(strings.TrimSpace(string(membership)), "0::")
	if !ok || filepath.Base(path) != "capsule-launcher" {
		return "", failf("current cgroup %q: %w", path, errNeedsDelegation)
	}
	parent := filepath.Join(cGroupPath, filepath.Dir(path))

	controllers := c.controllers()
	available, err := os.ReadFile(filepath.Join(parent, "cgroup.controllers"))
	if err != nil {
		return "", failf("read delegated controllers: %w", err)
	}

	delegated := strings.Fields(string(available))
	for _, controller := range controllers {
		if !slices.Contains(delegated, controller) {
			return "", failf("cgroup controller %q is unavailable in %s (delegated: %s)", controller, parent, strings.Join(delegated, " "))
		}
	}

	enable := "+" + strings.Join(controllers, " +")
	if err := os.WriteFile(parent+"/cgroup.subtree_control", []byte(enable), 0o644); err != nil {
		return "", failf("enable delegated controllers %s: %w", enable, err)
	}

	if c.CPUSet != "" {
		effective, err := os.ReadFile(filepath.Join(parent, "cpuset.cpus.effective"))
		if err != nil {
			return "", failf("read effective CPU set: %w", err)
		}
		if err := checkAllowedCPUs(c.CPUSet, strings.TrimSpace(string(effective))); err != nil {
			return "", err
		}
	}

	cg := filepath.Join(parent, c.Name)
	if err := os.Mkdir(cg, 0o755); err != nil {
		return "", failf("mkdir cgroup: %w", err)
	}

	for file, value := range limits {
		if err := os.WriteFile(filepath.Join(cg, file), []byte(value), 0o644); err != nil {
			reportCleanup(os.Remove(cg))
			return "", failf("set %s=%s: %w", file, value, err)
		}
	}

	return cg, nil
}
