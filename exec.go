package main

import (
	"os"
	"os/exec"
	"strconv"
)

func execContainer(id string, command []string) error {
	c, err := findContainer(id)
	if err != nil {
		return err
	}
	if c.State != StateRunning || c.Pid == 0 {
		return failf("container %q is not running", id)
	}

	args := []string{
		"--target", strconv.FormatUint(c.Pid, 10),
		"--user", "--mount", "--uts", "--ipc", "--net", "--pid",
		"--preserve-credentials", "--root", "--wdns=/", "--",
	}

	cmd := exec.Command("nsenter", append(args, command...)...)

	cmd.Env = []string{
		"PATH=" + path,
		"HOME=/root",
		"TERM=" + os.Getenv("TERM"),
	}

	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr

	return cmd.Run()
}
