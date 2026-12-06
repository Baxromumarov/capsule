package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"syscall"
)

var (
	ErrWrongInputUsage = errors.New("usage: capsule run [resource flags] <image name> [command...]")
	ErrBadChildArg     = errors.New("bad child arguments")
)

// ./capsule run {docker hub image name} {command,ex=/bin/bash}
func main() {

	if len(os.Args) < 2 {
		fmt.Fprintln(os.Stderr, "capsule:", failf("%w", ErrWrongInputUsage))
		os.Exit(1)
	}

	var c *Container
	var err error

	switch os.Args[1] {
	case "run", "run-delegated":
		if c, err = parseRun(os.Args[2:]); err == nil {
			err = c.Run()
			if os.Args[1] == "run" && errors.Is(err, errNeedsDelegation) {
				err = runDelegated(c.Cgroup, os.Args[2:])
			}
		}
	case "child":
		if c, err = parseChild(os.Args[2:]); err == nil {
			err = c.Child()
		}
	case "ps", "list":
		if len(os.Args) != 2 {
			err = failf("usage: capsule %s", os.Args[1])
		} else {
			err = listContainers(os.Stdout)
		}
	case "delete":
		sadFace()
		err = failf("command %q is not implemented", os.Args[1])
	default:
		err = failf("unknown command %q; %w", os.Args[1], ErrWrongInputUsage)
	}

	if err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return
		}

		if exitErr, ok := err.(*exec.ExitError); ok {
			if status, ok := exitErr.Sys().(syscall.WaitStatus); ok && status.Signaled() {
				fmt.Fprintf(os.Stderr, "capsule: container terminated by %s\n", status.Signal())
				os.Exit(128 + int(status.Signal()))
			}
			os.Exit(exitErr.ExitCode())
		}

		fmt.Fprintln(os.Stderr, "capsule:", err)
		os.Exit(1)
	}

}

func sadFace() {
	fmt.Fprintln(os.Stdout, string([]byte("Not implemented yet 😭😢")))
}

// ./capsule run [resource flags] <image> [command...]
func parseRun(args []string) (*Container, error) {
	var resources Cgroup
	flags := flag.NewFlagSet("capsule run", flag.ContinueOnError)
	flags.StringVar(&resources.Memory, "memory", "", "memory limit, e.g. 512m (default 10m)")
	flags.StringVar(&resources.MemorySwap, "memory-swap", "", "total memory plus swap, or -1 for unlimited swap (default no swap)")
	flags.StringVar(&resources.CPU, "cpus", "", "CPU quota in cores, e.g. 1.5")
	flags.StringVar(&resources.CPUShares, "cpu-shares", "", "relative CPU shares, 2 through 262144")
	flags.StringVar(&resources.CPUSet, "cpuset-cpus", "", "allowed CPU IDs or ranges, e.g. 0,2-3")
	flags.StringVar(&resources.PIDsLimit, "pids-limit", "", "maximum number of tasks, or -1 for unlimited (default 32)")
	flags.SetOutput(io.Discard)
	flags.Usage = func() {}
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			flags.SetOutput(os.Stderr)
			fmt.Fprintln(os.Stderr, ErrWrongInputUsage)
			flags.PrintDefaults()
		}
		return nil, failf("parse run options: %w", err)
	}

	var empty string
	flags.Visit(func(f *flag.Flag) {
		if f.Value.String() == "" {
			empty = f.Name
		}
	})
	if empty != "" {
		return nil, failf("--%s requires a value", empty)
	}

	args = flags.Args()
	if len(args) == 0 || args[0] == "" {
		return nil, failf("image is required: %w", ErrWrongInputUsage)
	}
	if len(args) > 1 && args[1] == "" {
		return nil, failf("command for image %q cannot be empty: %w", args[0], ErrWrongInputUsage)
	}

	c := Init(resources)

	c.Image = args[0]
	c.Cmd = args[1:]

	return c, nil
}

// ./capsule child <rootfs> <dir> <cmd...>
func parseChild(args []string) (*Container, error) {
	reportPID := len(args) > 0 && args[0] == "--report-pid"
	if reportPID {
		args = args[1:]
	}
	if len(args) < 3 || args[0] == "" || args[1] == "" || args[2] == "" {
		return nil, failf("%w: expected rootfs, working directory and command", ErrBadChildArg)
	}

	c := Init(Cgroup{})
	c.Rootfs = args[0]
	c.Dir = args[1]
	c.Cmd = args[2:]
	c.reportPID = reportPID

	return c, nil
}
