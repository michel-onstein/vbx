package correlation

import (
	"context"
	"io"
	"strings"
	"testing"
)

// A runner that panics, on the goroutine Start spawns, must surface as Wait's
// error rather than killing the process.
func TestStartRecoversRunnerPanic(t *testing.T) {
	defer SetGitRunner(func(context.Context, string, []string, io.Reader, io.Writer) error {
		panic("boom")
	})()
	c := gitCommand(context.Background(), "log")
	if err := c.Start(); err != nil {
		t.Fatal(err)
	}
	err := c.Wait()
	if err == nil || !strings.Contains(err.Error(), "engine panic: boom") {
		t.Fatalf("Wait = %v, want the recovered panic", err)
	}
}
