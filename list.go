package main

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"text/tabwriter"
)

func listContainers(out *os.File) error {
	home, err := os.UserHomeDir()
	if err != nil {
		return failf("resolve home directory for container list: %w", err)
	}

	dataDir := filepath.Join(home, ".local/share/capsule")
	records, err := loadContainers(dataDir)
	if err != nil {
		return err
	}

	info, err := out.Stat()
	color := err == nil && info.Mode()&os.ModeCharDevice != 0 && os.Getenv("TERM") != "dumb" && os.Getenv("NO_COLOR") == ""
	return printContainers(out, records, color)
}

func loadContainers(dataDir string) ([]Container, error) {
	stateDir := filepath.Join(dataDir, "state")
	entries, err := os.ReadDir(stateDir)
	if err != nil && !os.IsNotExist(err) {
		return nil, failf("read container metadata directory: %w", err)
	}

	var records []Container
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".json") {
			continue
		}
		path := filepath.Join(stateDir, entry.Name())
		data, err := os.ReadFile(path)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return nil, failf("read container metadata: %w", err)
		}
		var c Container
		if err := json.Unmarshal(data, &c); err != nil {
			return nil, failf("decode container metadata %q: %w", path, err)
		}
		records = append(records, c)
	}
	
	slices.SortFunc(records, func(a, b Container) int {
		if order := a.Created.Compare(b.Created); order != 0 {
			return order
		}
		return strings.Compare(a.ID, b.ID)
	})
	
	return records, nil
}

func printContainers(out io.Writer, records []Container, color bool) error {
	table := tabwriter.NewWriter(out, 0, 0, 3, ' ', 0)
	fmt.Fprintln(table, "ID\tNAME\tPID\tSTATUS")
	for _, c := range records {
		id := c.DisplayID
		if id == "" {
			id = c.ID[:min(8, len(c.ID))]
		}
		pid := "—"
		if c.Pid != 0 && c.State != StateStopped {
			pid = strconv.FormatUint(c.Pid, 10)
		}
		status := string(c.State)
		switch c.State {
		case StateRunning:
			status = "● Running"
			if color {
				status = "\x1b[32m" + status + "\x1b[0m"
			}
		case StateStopped:
			status = "○ Stopped"
		}
		fmt.Fprintf(table, "%s\t%s\t%s\t%s\n", id, c.Name, pid, status)
	}
	if err := table.Flush(); err != nil {
		return failf("write container list: %w", err)
	}
	return nil
}
