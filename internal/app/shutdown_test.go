package app

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

func TestExitDeadlineBoundsBlockedCleanup(t *testing.T) {
	for _, mode := range []string{"blocked", "cancelled"} {
		t.Run(mode, func(t *testing.T) {
			// Process creation can wait on Windows scanning. Start the shutdown
			// budget only when the helper confirms its deadline is armed.
			ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
			defer cancel()
			cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestExitDeadlineProcess$")
			cmd.Env = append(os.Environ(), "WINTRAY_EXIT_DEADLINE_TEST="+mode)
			var stderr bytes.Buffer
			cmd.Stderr = &stderr
			stdout, err := cmd.StdoutPipe()
			if err != nil {
				t.Fatal(err)
			}
			if err := cmd.Start(); err != nil {
				t.Fatal(err)
			}
			reader := bufio.NewReader(stdout)
			if ready, err := reader.ReadString('\n'); err != nil || strings.TrimSpace(ready) != "deadline ready" {
				cancel()
				_ = cmd.Wait()
				t.Fatalf("exit helper did not become ready: %q %v\n%s", ready, err, stderr.String())
			}
			var output []byte
			done := make(chan error, 1)
			go func() {
				output, _ = io.ReadAll(reader)
				done <- cmd.Wait()
			}()
			select {
			case err := <-done:
				if err != nil {
					t.Fatalf("exit deadline: %v\n%s\n%s", err, output, stderr.String())
				}
			case <-time.After(exitGracePeriod + time.Second):
				cancel()
				<-done
				t.Fatal("armed exit deadline did not terminate blocked cleanup in time")
			}
			if mode == "cancelled" && !strings.Contains(string(output), "normal cleanup finished") {
				t.Fatalf("stopped deadline still terminated the process: %s", output)
			}
		})
	}
}

func TestExitDeadlineProcess(t *testing.T) {
	mode := os.Getenv("WINTRAY_EXIT_DEADLINE_TEST")
	if mode == "" {
		return
	}
	var deadline exitDeadline
	defer deadline.stop()
	deadline.start()
	deadline.start() // repeated exit requests must not extend the deadline
	if mode == "cancelled" {
		deadline.stop()
		fmt.Println("deadline ready")
		time.Sleep(exitGracePeriod + 100*time.Millisecond)
		fmt.Println("normal cleanup finished")
		return
	}
	fmt.Println("deadline ready")
	// Simulate an outer registration wait or native cleanup that never ends.
	defer func() { <-make(chan struct{}) }()
}
