package main

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// smokeCheck is shared with synthetic failing subprocesses so both timeout and
// trailing-output checks exercise the same path as the production executable.
// smokeCheck bounds the handshake and the shutdown separately, so a short
// shutdown budget cannot cause a spurious handshake failure.
func smokeCheck(c *child, handshake, shutdown time.Duration) error {
	r, err := c.request(`{"version":1,"message":"check","data":{"api":"widevine"}}`, handshake)
	if err != nil {
		return err
	}
	data, ok := r["data"].(map[string]any)
	if !ok || r["version"] != float64(1) || r["message"] != "check_ok" || data["api"] != "widevine" || data["contract"] != float64(1) {
		return errors.New("bad production handshake")
	}
	caps, ok := data["capabilities"].([]any)
	if !ok || len(caps) != 1 || caps[0] != "cache" {
		return errors.New("bad production capabilities")
	}
	result := c.shutdown(shutdown)
	if result.timedOut {
		return errors.New("shutdown timed out")
	}
	if len(result.output) != 0 {
		return errors.New("extra stdout")
	}
	if result.readErr != nil {
		return errors.New("stdout read failed")
	}
	if result.waitErr != nil {
		return errors.New("unclean exit")
	}
	if c.err.HasOutput() {
		return errors.New("unexpected stderr")
	}
	return nil
}
func TestProductionBinaryHandshake(t *testing.T) {
	exe := filepath.Join(t.TempDir(), "helper")
	// Build with the toolchain that built this test binary, which runs in place.
	build := exec.Command(filepath.Join(runtime.GOROOT(), "bin", "go"), "build", "-buildvcs=false", "-o", exe, ".") //nolint:staticcheck // SA1019: same-toolchain build on this machine is intended
	build.Env = append(os.Environ(), "GOFLAGS=")
	if b, e := build.CombinedOutput(); e != nil {
		t.Fatalf("production build: %v %s", e, b)
	}
	cmd := exec.Command(exe)
	cmd.Env = append(os.Environ(), "HELPER_TEST_PROCESS=1", "HELPER_TEST_SCENARIO=hang")
	c := newCommandChild(t, cmd)
	if err := smokeCheck(c, 5*time.Second, 5*time.Second); err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "linux" {
		return
	}
	// Exercise the real entry point beyond the handshake, including diagnostics
	// and configuration failure, without sending a request to a provider.
	dir := filepath.Join(t.TempDir(), "diagnostics")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	cmd = exec.Command(exe)
	cmd.Env = append(os.Environ(), "WIDEVINE_HELPER_CONFIG="+filepath.Join(dir, "missing"), "WIDEVINE_HELPER_DIAGNOSTICS_DIR="+dir)
	c = newCommandChild(t, cmd)
	r := c.exchange(t, `{"version":1,"message":"check","data":{"api":"widevine"}}`)
	if r["message"] != "check_ok" {
		t.Fatalf("unexpected check response: %v", r)
	}
	r = c.exchange(t, startLine())
	if r["message"] != "error" || r["error_code"] != "helper_configuration_error" {
		t.Fatalf("unexpected start response: %v", r)
	}
	result := c.shutdown(5 * time.Second)
	if result.timedOut || result.waitErr == nil || len(result.output) != 0 || result.readErr != nil || c.err.HasOutput() {
		t.Fatalf("unexpected shutdown: %+v stderr=%q", result, c.err.String())
	}
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 1 {
		t.Fatalf("diagnostic files: %v, %v", entries, err)
	}
	log, err := os.ReadFile(filepath.Join(dir, entries[0].Name()))
	if err != nil || !strings.Contains(string(log), `"event":"start_received"`) || !strings.Contains(string(log), `"error":"helper_configuration_error"`) {
		t.Fatalf("diagnostics: %s, %v", log, err)
	}
}
func TestSafeBufferConcurrentAccess(t *testing.T) {
	var b safeBuffer
	done := make(chan struct{})
	go func() {
		defer close(done)
		for i := 0; i < 1000; i++ {
			b.Write([]byte("x"))
		}
	}()
	for i := 0; i < 1000; i++ {
		_ = b.String()
	}
	<-done
	if len(b.String()) != 1000 {
		t.Fatal("lost output")
	}
}
