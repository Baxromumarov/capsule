package main

import (
	"errors"
	"fmt"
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
		return "", errors.New("cgroups v2 doesn't exist: " + err.Error())
	}

	membership, err := os.ReadFile("/proc/self/cgroup")
	if err != nil {
		return "", err
	}

	path, ok := strings.CutPrefix(strings.TrimSpace(string(membership)), "0::")
	if !ok || filepath.Base(path) != "capsule-launcher" {
		return "", errNeedsDelegation
	}
	parent := filepath.Join(cGroupPath, filepath.Dir(path))

	controllers := c.controllers()
	available, err := os.ReadFile(filepath.Join(parent, "cgroup.controllers"))
	if err != nil {
		return "", err
	}

	delegated := strings.Fields(string(available))
	for _, controller := range controllers {
		if !slices.Contains(delegated, controller) {
			return "", fmt.Errorf("cgroup controller %q is unavailable in %s (delegated: %s)", controller, parent, strings.Join(delegated, " "))
		}
	}

	enable := "+" + strings.Join(controllers, " +")
	if err := os.WriteFile(parent+"/cgroup.subtree_control", []byte(enable), 0o644); err != nil {
		return "", fmt.Errorf("enable delegated controllers %s: %w", enable, err)
	}

	if c.CPUSet != "" {
		effective, err := os.ReadFile(filepath.Join(parent, "cpuset.cpus.effective"))
		if err != nil {
			return "", err
		}
		if err := checkAllowedCPUs(c.CPUSet, strings.TrimSpace(string(effective))); err != nil {
			return "", err
		}
	}

	cg := filepath.Join(parent, c.Name)
	if err := os.Mkdir(cg, 0o755); err != nil {
		return "", fmt.Errorf("mkdir cgroup: %w", err)
	}

	for file, value := range limits {
		if err := os.WriteFile(filepath.Join(cg, file), []byte(value), 0o644); err != nil {
			os.Remove(cg)
			return "", fmt.Errorf("set %s=%s: %w", file, value, err)
		}
	}

	return cg, nil
}
