// Package supervisor runs CLIProxyAPI as a child process (architecture
// option A) and restarts it with backoff if it dies. Replaced by an in-process
// embed in M4.
package supervisor

import (
	"context"
	"log"
	"os"
	"os/exec"
	"time"
)

// Run blocks until ctx is cancelled.
func Run(ctx context.Context, bin, config string) {
	backoff := time.Second
	for ctx.Err() == nil {
		cmd := exec.CommandContext(ctx, bin, "-config", config)
		// Minimal environment: the child must not inherit our admin password,
		// session secret or search API keys.
		cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "HOME=" + os.Getenv("HOME"), "TZ=" + os.Getenv("TZ")}
		cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
		start := time.Now()
		err := cmd.Run()
		if ctx.Err() != nil {
			return
		}
		log.Printf("supervisor: cliproxyapi exited (%v); restarting in %s", err, backoff)
		if time.Since(start) > time.Minute {
			backoff = time.Second // it was healthy for a while; reset
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(backoff):
		}
		if backoff < 30*time.Second {
			backoff *= 2
		}
	}
}
