// GENERATED CODE, DO NOT EDIT
package main

import (
	"fmt"
	"math"
	"math/big"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

type Cgroup struct {
	Memory     string `json:"memory"`
	MemorySwap string `json:"memory_swap"`
	CPU        string `json:"cpu"`
	CPUShares  string `json:"cpu_shares"`
	CPUSet     string `json:"cpu_set"`
	PIDsLimit  string `json:"pids_limit"`
}

// Size suffixes use powers of 1024, as in --memory=512m.
var sizePattern = regexp.MustCompile(`(?i)^([0-9]+(?:\.[0-9]+)?)(?:([kmgtp])(?:i?b)?|b)?$`)
var cpuPattern = regexp.MustCompile(`^(?:[0-9]+(?:\.[0-9]*)?|\.[0-9]+)$`)

func sizeBytes(value string) (int64, error) {
	parts := sizePattern.FindStringSubmatch(strings.ToLower(value))
	if parts == nil {
		return 0, failf("invalid size %q", value)
	}
	size, ok := new(big.Rat).SetString(parts[1])
	if !ok {
		return 0, failf("cannot represent size %q", value)
	}
	shift := 0
	if unit := parts[2]; unit != "" {
		shift = 10 * (1 + strings.Index("kmgtp", unit))
	}
	size.Mul(size, big.NewRat(1<<shift, 1))
	if !size.IsInt() || !size.Num().IsInt64() {
		return 0, failf("%q must fit in a whole number of bytes", value)
	}
	return size.Num().Int64(), nil
}

func cpuMax(value string) (string, error) {
	if !cpuPattern.MatchString(value) {
		return "", failf("--cpus: invalid CPU count %q", value)
	}
	cores, ok := new(big.Rat).SetString(value)
	if !ok {
		return "", failf("--cpus: cannot represent CPU count %q", value)
	}
	if cores.Sign() == 0 {
		return "max 100000", nil
	}
	cores.Mul(cores, big.NewRat(100000, 1))
	quota := new(big.Int).Quo(cores.Num(), cores.Denom())
	if !quota.IsInt64() || quota.Int64() < 1000 {
		return "", failf("--cpus: %q is outside the supported CPU quota range (minimum 0.01)", value)
	}
	return quota.String() + " 100000", nil
}

type cpuRange struct{ first, last uint64 }

func cpuRanges(value string) ([]cpuRange, error) {
	var ranges []cpuRange
	for element := range strings.SplitSeq(value, ",") {
		first, last, ranged := strings.Cut(element, "-")
		if !ranged {
			last = first
		}
		lo, errLo := strconv.ParseUint(first, 10, 31)
		hi, errHi := strconv.ParseUint(last, 10, 31)
		if errLo != nil || errHi != nil || hi < lo {
			return nil, failf("invalid CPU list %q", value)
		}
		ranges = append(ranges, cpuRange{lo, hi})
	}
	return ranges, nil
}

func (c Cgroup) limits() (map[string]string, error) {
	memory := int64(10 << 20)
	limits := map[string]string{"memory.swap.max": "0", "pids.max": "32"}
	if c.Memory != "" {
		var err error
		memory, err = sizeBytes(c.Memory)
		if err != nil {
			return nil, fmt.Errorf("--memory: %w", err)
		}
	}
	limits["memory.max"] = strconv.FormatInt(memory, 10)
	if memory == 0 {
		limits["memory.max"] = "max"
	}
	switch c.MemorySwap {
	case "", "0": // Keep Capsule's default of no swap.
	case "-1":
		limits["memory.swap.max"] = "max"
	default:
		total, err := sizeBytes(c.MemorySwap)
		if err != nil {
			return nil, fmt.Errorf("--memory-swap: %w", err)
		}
		if memory == 0 || total < memory {
			return nil, failf("--memory-swap=%q requires a finite memory limit and a total of at least %d bytes", c.MemorySwap, memory)
		}
		limits["memory.swap.max"] = strconv.FormatInt(total-memory, 10)
	}
	if c.CPU != "" {
		value, err := cpuMax(c.CPU)
		if err != nil {
			return nil, err
		}
		limits["cpu.max"] = value
	}
	if c.CPUShares != "" {
		shares, err := strconv.ParseUint(c.CPUShares, 10, 32)
		if err != nil || shares < 2 || shares > 262144 {
			return nil, failf("--cpu-shares=%q must be between 2 and 262144", c.CPUShares)
		}
		// OCI shares-to-weight curve through (2,1), (1024,100), (262144,10000).
		logShares := math.Log2(float64(shares))
		weight := math.Ceil(math.Pow(10, (logShares*logShares+125*logShares-126)/612))
		limits["cpu.weight"] = strconv.Itoa(int(weight))
	}
	if c.CPUSet != "" {
		if _, err := cpuRanges(c.CPUSet); err != nil {
			return nil, fmt.Errorf("--cpuset-cpus: %w", err)
		}
		limits["cpuset.cpus"] = c.CPUSet
	}
	if c.PIDsLimit != "" {
		n, err := strconv.ParseInt(c.PIDsLimit, 10, 64)
		if err != nil || n < -1 {
			return nil, failf("--pids-limit=%q must be -1 or a nonnegative integer", c.PIDsLimit)
		}
		limits["pids.max"] = strconv.FormatInt(n, 10)
		if n <= 0 {
			limits["pids.max"] = "max"
		}
	}
	return limits, nil
}

// The kernel can silently narrow cpuset.cpus to its intersection with the
// parent's effective set. Check the kernel's canonical ranges before launch.
func checkAllowedCPUs(request, effective string) error {
	wanted, err := cpuRanges(request)
	if err != nil {
		return err
	}

	allowed, err := cpuRanges(effective)
	if err != nil {
		return err
	}

	for _, r := range wanted {
		if !slices.ContainsFunc(allowed, func(a cpuRange) bool {
			return a.first <= r.first && r.last <= a.last
		}) {
			return failf("--cpuset-cpus %s exceeds delegated CPUs %s", request, effective)
		}
	}

	return nil
}
