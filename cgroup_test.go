package main

import (
	"maps"
	"slices"
	"testing"
)

func TestResourceFlags(t *testing.T) {
	c, err := parseRun([]string{
		"--memory=1.5GiB",
		"--memory-swap",
		"2g",
		"--cpus=1.5",
		"--cpu-shares=1024",
		"--cpuset-cpus=0,2-3",
		"--pids-limit=100",
		"/rootfs",
		"/cmd",
		"--memory=1",
	})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(c.Cmd, []string{"/cmd", "--memory=1"}) {
		t.Fatalf("command arguments changed: %q", c.Cmd)
	}

	got, err := c.Cgroup.limits()
	want := map[string]string{
		"memory.max":      "1610612736",
		"memory.swap.max": "536870912",
		"cpu.max":         "150000 100000",
		"cpu.weight":      "100",
		"cpuset.cpus":     "0,2-3",
		"pids.max":        "100",
	}
	if err != nil || !maps.Equal(got, want) {
		t.Fatalf("limits = %v, %v; want %v", got, err, want)
	}
}

func TestDefaultAndUnlimitedLimits(t *testing.T) {
	tests := []struct {
		options Cgroup
		want    map[string]string
	}{
		{
			options: Cgroup{},
			want: map[string]string{
				"memory.max":      "10485760",
				"memory.swap.max": "0",
				"pids.max":        "32",
			}},
		{
			options: Cgroup{
				Memory:     "0",
				MemorySwap: "-1",
				CPU:        "0",
				PIDsLimit:  "-1",
			},
			want: map[string]string{
				"memory.max":      "max",
				"memory.swap.max": "max",
				"pids.max":        "max",
				"cpu.max":         "max 100000",
			}},
	}

	for _, test := range tests {
		got, err := test.options.limits()
		if err != nil || !maps.Equal(got, test.want) {
			t.Fatalf("limits = %v, %v; want %v", got, err, test.want)
		}
	}
}

func TestInvalidLimits(t *testing.T) {
	tests := []Cgroup{
		{Memory: "512mbb"},
		{Memory: "9000p"},
		{Memory: "64m", MemorySwap: "63m"},
		{CPU: "NaN"},
		{CPU: "0.001"},
		{CPUShares: "1"},
		{CPUShares: "262145"},
		{CPUSet: "2-1"},
		{CPUSet: "0,,2"},
		{PIDsLimit: "-2"},
	}

	for _, test := range tests {
		if _, err := test.limits(); err == nil {
			t.Errorf("accepted invalid options %+v", test)
		}
	}
	if _, err := parseRun([]string{"--memory=", "/rootfs", "/cmd"}); err == nil {
		t.Error("accepted explicitly empty memory limit")
	}
}

func TestDelegatedCPUSet(t *testing.T) {
	if err := checkAllowedCPUs("3,8-9", "2-4,8-10"); err != nil {
		t.Fatal(err)
	}

	if err := checkAllowedCPUs("3-8", "2-4,8-10"); err == nil {
		t.Fatal("accepted CPUs outside delegation")
	}
}
