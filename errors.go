package main

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
)

// failf records the Capsule call site and preserves causes supplied with %w.
func failf(format string, args ...any) error {
	_, file, line, _ := runtime.Caller(1)
	return fmt.Errorf("%s:%d: %w", filepath.Base(file), line, fmt.Errorf(format, args...))
}

// Cleanup errors are reported separately so the original failure or exit status survives.
func reportCleanup(err error) {
	if err != nil {
		_, file, line, _ := runtime.Caller(1)
		fmt.Fprintf(os.Stderr, "capsule: %s:%d: cleanup: %v\n", filepath.Base(file), line, err)
	}
}
