package main

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"time"
)

type State string

const (
	StateRunning    State = "running"
	StateStopped    State = "stopped"
	StatePaused     State = "paused"
	StateRestarting State = "restarting"
)

type Container struct {
	ID        string    `json:"id"`
	DisplayID string    `json:"display_id"`
	Name      string    `json:"name"`
	Rootfs    string    `json:"rootfs"`
	Dir       string    `json:"dir"` // holds upper/ work/ merged/
	Pid       uint64    `json:"pid"`
	PidStart  uint64    `json:"pid_start"` // guards against PID reuse
	Cmd       []string  `json:"cmd"`
	Created   time.Time `json:"created"`
	ExitCode  *int      `json:"exit_code"`
	State     State     `json:"state"`
	Cgroup    `json:"cgroup"`
}

func (c *Container) Upper() string  { return filepath.Join(c.Dir, "upper") }
func (c *Container) Work() string   { return filepath.Join(c.Dir, "work") }
func (c *Container) Merged() string { return filepath.Join(c.Dir, "merged") }

func (c *Container) Child() error {
	fmt.Printf("Container PID: %d\n", os.Getpid())

	if err := syscall.Sethostname([]byte("capsule")); err != nil {
		return fmt.Errorf("sethostname: %w", err)
	}

	//  container's mounts from leaking back to the host
	if err := syscall.Mount(
		"",
		"/",
		"",
		syscall.MS_REC|syscall.MS_PRIVATE,
		"",
	); err != nil {
		return fmt.Errorf("make / private: %w", err)
	}

	// userxattr: needed because we mount inside CLONE_NEWUSER (rootless)
	opts := fmt.Sprintf(
		"lowerdir=%s,upperdir=%s,workdir=%s,userxattr",
		c.Rootfs,
		c.Upper(),
		c.Work(),
	)

	if err := syscall.Mount(
		"overlay",
		c.Merged(),
		"overlay",
		0,
		opts,
	); err != nil {
		return fmt.Errorf("mount overlay: %w", err)
	}

	if err := syscall.Chroot(c.Merged()); err != nil {
		return fmt.Errorf("chroot: %w", err)
	}

	if err := os.Chdir("/"); err != nil {
		return err
	}

	if err := syscall.Mount(
		"proc",
		"/proc",
		"proc",
		syscall.MS_NOSUID|syscall.MS_NODEV|syscall.MS_NOEXEC,
		"",
	); err != nil {
		return fmt.Errorf("mount /proc: %w", err)
	}

	env := []string{
		"PATH=/bin:/usr/bin:/sbin:/usr/sbin",
		"HOME=/root",
	}

	return fmt.Errorf("exec %s: %w", c.Cmd[0], syscall.Exec(c.Cmd[0], c.Cmd, env))
}

func Init(resources Cgroup) *Container {
	id := GenerateID()

	return &Container{
		ID:        id,
		DisplayID: id[:8],
		Name:      GenerateName(),
		Cgroup:    resources,
	}
}

func (c *Container) Run() error {
	limits, err := c.Cgroup.limits()
	if err != nil {
		return err
	}

	cg, err := c.setCGroup(limits)
	if err != nil {
		if c.Cgroup != (Cgroup{}) {
			return err
		}
		fmt.Fprintln(os.Stderr, "capsule: running without limits:", err)
	} else {
		defer os.Remove(cg)
	}

	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}

	c.Dir = filepath.Join(home, ".local/share/capsule/containers", c.Name)

	for _, d := range []string{c.Upper(), c.Work(), c.Merged()} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			return err
		}
	}
	defer os.RemoveAll(c.Dir) // throw away the container's changes on exit

	cmd := exec.Command("/proc/self/exe", c.childArgs()...)
	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr

	cmd.SysProcAttr = &syscall.SysProcAttr{
		Cloneflags: syscall.CLONE_NEWUTS |
			syscall.CLONE_NEWPID |
			syscall.CLONE_NEWNS |
			syscall.CLONE_NEWNET |
			syscall.CLONE_NEWIPC |
			syscall.CLONE_NEWUSER,

		UidMappings: []syscall.SysProcIDMap{
			{ContainerID: 0, HostID: os.Geteuid(), Size: 1},
		},
		GidMappings: []syscall.SysProcIDMap{
			{ContainerID: 0, HostID: os.Getegid(), Size: 1},
		},
		GidMappingsEnableSetgroups: false,
	}

	if cg != "" {
		f, err := os.Open(cg)
		if err != nil {
			return err
		}
		defer f.Close()

		cmd.SysProcAttr.UseCgroupFD = true
		cmd.SysProcAttr.CgroupFD = int(f.Fd())
	}

	c.State = StateRunning

	// record the new container info in json
	if err := c.save(); err != nil {
		return err
	}

	return cmd.Run()
}

func (c *Container) save() error {
	data, err := json.Marshal(c)
	if err != nil {
		return err
	}

	if err := os.WriteFile(
		filepath.Join(c.Dir, fmt.Sprintf("%s.json", c.Name)),
		data,
		0o644,
	); err != nil {
		return err
	}
	return nil
}

func (c *Container) childArgs() []string {
	return append([]string{"child", c.Rootfs, c.Dir}, c.Cmd...)
}
