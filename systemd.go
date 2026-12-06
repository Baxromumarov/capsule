package main

import (
	"os"
	"os/exec"
	"strings"
	"syscall"
)

func runDelegated(resources Cgroup, runArgs []string) error {
	systemdRun, err := exec.LookPath("systemd-run")
	if err != nil {
		return failf("resource flags require systemd cgroup delegation: %w", err)
	}

	executable, err := os.Executable()
	if err != nil {
		return failf("locate Capsule executable for delegation: %w", err)
	}
	
	args := []string{
		"systemd-run", "--user", "--wait", "--collect", "--quiet", "--pty", "--pipe",
		"--same-dir", "--setenv=HOME", "--setenv=" + backgroundEnv + "=delegated", "--expand-environment=no", "--service-type=exec",
		"--property=Delegate=" + strings.Join(resources.controllers(), " "),
		"--property=DelegateSubgroup=capsule-launcher", "--", executable, "run",
	}
	return failf("execute %q for cgroup delegation: %w", systemdRun, syscall.Exec(systemdRun, append(args, runArgs...), os.Environ()))
}
