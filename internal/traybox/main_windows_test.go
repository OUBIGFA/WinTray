//go:build windows

package traybox

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestMain(m *testing.M) {
	const seed = "WINTRAY_COVERAGE_METADATA_SEED"
	if os.Getenv(seed) == "1" {
		// An instrumented helper's exit emits metadata through the Go runtime.
		// WriteMetaDir is not available before m.Run initializes test coverage.
		os.Exit(0)
	}
	// Collector and recovery helpers run this same instrumented binary. Write
	// its shared, immutable metadata before starting children so their exits
	// cannot race to replace it while another process reads it on Windows.
	if dir := os.Getenv("GOCOVERDIR"); testing.CoverMode() != "" && dir != "" {
		cmd := exec.Command(os.Args[0], "-test.run=^$")
		cmd.Env = append(os.Environ(), seed+"=1")
		if output, err := cmd.CombinedOutput(); err != nil || len(output) != 0 {
			fmt.Fprintf(os.Stderr, "prepare child coverage metadata: %v\n%s", err, output)
			os.Exit(1)
		}
		if files, err := filepath.Glob(filepath.Join(dir, "covmeta.*")); err != nil || len(files) == 0 {
			fmt.Fprintf(os.Stderr, "child coverage metadata was not written: %v\n", err)
			os.Exit(1)
		}
	}
	os.Exit(m.Run())
}
