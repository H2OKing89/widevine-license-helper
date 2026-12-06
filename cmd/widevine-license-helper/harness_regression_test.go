package main

import (
	"context"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

func TestHarnessBoundsShutdown(t *testing.T) {
	c := newChild(t, "hang", false)
	start := time.Now()
	result := c.shutdown(300 * time.Millisecond)
	if !result.timedOut {
		t.Fatal("hung child was not reported as a timeout")
	}
	if time.Since(start) > 3*time.Second {
		t.Fatal("shutdown did not remain bounded")
	}
}

func TestHarnessFailurePath(t *testing.T) {
	if os.Getenv("HELPER_HARNESS_FAILURE_TEST") == "1" {
		c := newChild(t, "exit_stderr", false)
		c.exchange(t, `{"version":1,"message":"check","data":{"api":"widevine"}}`)
		t.Fatal("expected failed read")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestHarnessFailurePath$")
	cmd.Env = append(os.Environ(), "HELPER_HARNESS_FAILURE_TEST=1")
	out, err := cmd.CombinedOutput()
	if ctx.Err() != nil {
		t.Fatal("failure path blocked")
	}
	if err == nil || !strings.Contains(string(out), "reply read:") || strings.Contains(string(out), "DATA RACE") {
		t.Fatalf("unexpected failure-path result: %v %s", err, out)
	}
}

func TestHarnessBoundsWrite(t *testing.T) {
	c := newChild(t, "hang", false)
	done := make(chan error, 1)
	go func() { done <- c.writeRequest(strings.Repeat("a", 2<<20), 200*time.Millisecond) }()
	select {
	case err := <-done:
		if err == nil || !strings.Contains(err.Error(), "timed out") {
			t.Fatalf("expected write timeout, got %v", err)
		}
	case <-time.After(time.Second):
		_ = c.cmd.Process.Kill()
		_ = c.in.Close()
		<-done
		t.Fatal("request write was not bounded")
	}
}

func TestSmokeRejectsExtraOutputAndHungShutdown(t *testing.T) {
	for _, tc := range []struct{ scenario, want string }{{"extra_after_check", "extra stdout"}, {"hang_after_check", "shutdown timed out"}, {"stderr_after_check", "unexpected stderr"}, {"failure_after_check", "unclean exit"}} {
		t.Run(tc.scenario, func(t *testing.T) {
			c := newChild(t, tc.scenario, false)
			shutdown := 3 * time.Second
			if tc.scenario == "hang_after_check" {
				shutdown = 300 * time.Millisecond
			}
			err := smokeCheck(c, 3*time.Second, shutdown)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("expected %q, got %v", tc.want, err)
			}
		})
	}
}

func TestHarnessBoundedOutput(t *testing.T) {
	t.Run("unterminated stdout", func(t *testing.T) {
		c := newChild(t, "unterminated_stdout", false)
		start := time.Now()
		_, err := c.request(`{"version":1,"message":"check","data":{"api":"widevine"}}`, 1200*time.Millisecond)
		if err == nil || err.Error() != "oversized reply" {
			t.Fatalf("expected oversized reply; got %v after %v", err, time.Since(start))
		}
	})
	t.Run("stderr drains with bounded capture", func(t *testing.T) {
		c := newChild(t, "oversized_stderr", false)
		err := smokeCheck(c, 4*time.Second, 4*time.Second)
		if err == nil || err.Error() != "unexpected stderr" {
			t.Fatalf("expected stderr detection; got %v", err)
		}
		if !c.err.HasOutput() {
			t.Fatal("stderr was not recorded")
		}
		if n := len(c.err.String()); n == 0 || n > 16<<10 {
			t.Fatalf("stderr capture size=%d", n)
		}
	})
}

func TestHarnessFrameBoundaries(t *testing.T) {
	t.Run("inclusive limit", func(t *testing.T) {
		c := newChild(t, "boundary_stdout", false)
		r, e := c.request(`{}`, 3*time.Second)
		if e != nil {
			t.Fatal(e)
		}
		if v, ok := r["value"].(string); !ok || len(v) != (1<<20)-len(`{"value":"`)-len(`"}`)-1 {
			t.Fatal("incorrect boundary reply")
		}
		end := c.shutdown(3 * time.Second)
		if end.timedOut || end.waitErr != nil || end.readErr != nil || len(end.output) != 0 {
			t.Fatal("boundary session did not end cleanly")
		}
	})
	t.Run("one byte over", func(t *testing.T) {
		c := newChild(t, "over_boundary_stdout", false)
		_, e := c.request(`{}`, 3*time.Second)
		if e == nil || e.Error() != "oversized reply" {
			t.Fatalf("expected oversized reply: %v", e)
		}
	})
}
