package main

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
)

var (
	ErrWrongInputUsage = errors.New("usage: capsule run [resource flags] <rootfs> <cmd...>")
	ErrBadChildArg     = errors.New("bad child arguments")
)

// ./capsule run rootfs /bin/bash
func main() {

	if len(os.Args) < 2 {
		fmt.Fprintln(os.Stderr, ErrWrongInputUsage)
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
	case "list":
		sadFace()
	case "delete":
		sadFace()
	default:
		err = fmt.Errorf("unknown command %q", os.Args[1])
	}

	if err != nil {
		if exitErr, ok := errors.AsType[*exec.ExitError](err); ok {
			os.Exit(exitErr.ExitCode())
		}

		fmt.Fprintln(os.Stderr, "capsule:", err)
		os.Exit(1)
	}

}

func sadFace() {
	fmt.Fprintln(os.Stdout, string([]byte("Not implemented yet 😭😢")))
}

// ./capsule run <rootfs> <cmd...>
func parseRun(args []string) (*Container, error) {
	var resources Cgroup
	flags := flag.NewFlagSet("capsule run", flag.ContinueOnError)
	flags.StringVar(&resources.Memory, "memory", "", "memory limit, e.g. 512m (default 10m)")
	flags.StringVar(&resources.MemorySwap, "memory-swap", "", "total memory plus swap, or -1 for unlimited swap (default no swap)")
	flags.StringVar(&resources.CPU, "cpus", "", "CPU quota in cores, e.g. 1.5")
	flags.StringVar(&resources.CPUShares, "cpu-shares", "", "relative CPU shares, 2 through 262144")
	flags.StringVar(&resources.CPUSet, "cpuset-cpus", "", "allowed CPU IDs or ranges, e.g. 0,2-3")
	flags.StringVar(&resources.PIDsLimit, "pids-limit", "", "maximum number of tasks, or -1 for unlimited (default 32)")
	if err := flags.Parse(args); err != nil {
		return nil, err
	}

	var empty string
	flags.Visit(func(f *flag.Flag) {
		if f.Value.String() == "" {
			empty = f.Name
		}
	})
	if empty != "" {
		return nil, fmt.Errorf("--%s requires a value", empty)
	}

	args = flags.Args()
	if len(args) < 2 {
		return nil, ErrWrongInputUsage
	}

	rootfs, err := filepath.Abs(args[0])
	if err != nil {
		return nil, err
	}

	return &Container{
		Rootfs: rootfs,
		Cmd:    args[1:],
		Cgroup: resources,
	}, nil
}

// ./capsule child <rootfs> <dir> <cmd...>
func parseChild(args []string) (*Container, error) {
	if len(args) < 3 {
		return nil, ErrBadChildArg
	}

	return &Container{
		Rootfs: args[0],
		Dir:    args[1],
		Cmd:    args[2:],
	}, nil
}
