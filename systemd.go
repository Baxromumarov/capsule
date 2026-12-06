package main

import (
	"fmt"
	"os"
	"os/exec"
	"strings"
	"syscall"
)

func runDelegated(resources Cgroup, runArgs []string) error {
	systemdRun, err := exec.LookPath("systemd-run")
	if err != nil {
		return fmt.Errorf("resource flags require systemd cgroup delegation: %w", err)
	}
	executable, err := os.Executable()
	if err != nil {
		return err
	}
	args := []string{
		"systemd-run", "--user", "--wait", "--collect", "--quiet", "--pty", "--pipe",
		"--same-dir", "--expand-environment=no", "--service-type=exec",
		"--property=Delegate=" + strings.Join(resources.controllers(), " "),
		"--property=DelegateSubgroup=capsule-launcher", "--", executable, "run-delegated",
	}
	return syscall.Exec(systemdRun, append(args, runArgs...), os.Environ())
}


