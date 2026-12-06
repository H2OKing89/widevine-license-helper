package main

import (
	"bufio"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// Capture a bounded prefix while continuing to drain all child stderr.
const maxCapturedStderr = 16 << 10

type safeBuffer struct {
	mu   sync.Mutex
	b    strings.Builder
	seen bool
}

func (b *safeBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	n := len(p)
	if n > 0 {
		b.seen = true
	}
	remaining := maxCapturedStderr - b.b.Len()
	if remaining > n {
		remaining = n
	}
	if remaining > 0 {
		_, _ = b.b.Write(p[:remaining])
	}
	return n, nil
}
func (b *safeBuffer) String() string  { b.mu.Lock(); defer b.mu.Unlock(); return b.b.String() }
func (b *safeBuffer) HasOutput() bool { b.mu.Lock(); defer b.mu.Unlock(); return b.seen }

type shutdownResult struct {
	output           []byte
	readErr, waitErr error
	timedOut         bool
}
type child struct {
	cmd      *exec.Cmd
	in       io.WriteCloser
	out      *bufio.Reader
	stdout   io.ReadCloser
	err      safeBuffer
	calls    string
	waitOnce sync.Once
	waitDone chan struct{}
	waitErr  error
}

func newChild(t *testing.T, scenario string, config bool) *child {
	t.Helper()
	dir := t.TempDir()
	cfg := filepath.Join(dir, "config.json")
	calls := filepath.Join(dir, "calls")
	if config {
		if err := os.WriteFile(cfg, []byte(`{"api_key":"synthetic-credential","scheme":"ChromeCDM","service":"synthetic","service_certificate_b64":"Y2VydA==","get_cached_keys":true}`), 0600); err != nil {
			t.Fatal(err)
		}
	}
	cmd := exec.Command(os.Args[0], "-test.run=^TestHelperProcess$")
	cmd.Env = append(os.Environ(), "HELPER_TEST_PROCESS=1", "HELPER_TEST_SCENARIO="+scenario, "HELPER_TEST_CALLS="+calls, "WIDEVINE_HELPER_CONFIG="+cfg)
	c := newCommandChild(t, cmd)
	c.calls = calls
	return c
}
func newCommandChild(t *testing.T, cmd *exec.Cmd) *child {
	t.Helper()
	c := &child{cmd: cmd, waitDone: make(chan struct{})}
	var err error
	c.in, err = cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	c.stdout, err = cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	c.out = bufio.NewReaderSize(c.stdout, 1<<20)
	cmd.WaitDelay = time.Second
	cmd.Stderr = &c.err
	if err = cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.cmd.Process.Kill(); _ = c.in.Close(); _ = c.stdout.Close(); c.wait() })
	return c
}
func (c *child) wait() error {
	c.waitOnce.Do(func() { go func() { c.waitErr = c.cmd.Wait(); close(c.waitDone) }() })
	<-c.waitDone
	return c.waitErr
}
func (c *child) stop() { _ = c.cmd.Process.Kill(); _ = c.in.Close(); _ = c.stdout.Close() }
func (c *child) writeRequest(line string, timeout time.Duration) error {
	done := make(chan error, 1)
	go func() { _, err := io.WriteString(c.in, line+"\n"); done <- err }()
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	select {
	case err := <-done:
		return err
	case <-timer.C:
		c.stop()
		<-done
		return errors.New("request write timed out")
	}
}
func (c *child) request(line string, timeout time.Duration) (map[string]any, error) {
	deadline := time.Now().Add(timeout)
	if err := c.writeRequest(line, time.Until(deadline)); err != nil {
		return nil, err
	}
	type result struct {
		line string
		err  error
	}
	ch := make(chan result, 1)
	go func() { b, e := c.out.ReadSlice('\n'); ch <- result{string(b), e} }()
	timer := time.NewTimer(time.Until(deadline))
	defer timer.Stop()
	select {
	case r := <-ch:
		if errors.Is(r.err, bufio.ErrBufferFull) {
			c.stop()
			return nil, errors.New("oversized reply")
		}
		if r.err != nil {
			return nil, fmt.Errorf("reply read: %w", r.err)
		}
		if len(r.line) > 1<<20 {
			return nil, errors.New("oversized reply")
		}
		var obj map[string]any
		if json.Unmarshal([]byte(r.line), &obj) != nil {
			return nil, errors.New("invalid reply")
		}
		return obj, nil
	case <-timer.C:
		c.stop()
		<-ch
		return nil, errors.New("reply read timed out")
	}
}
func (c *child) exchange(t *testing.T, line string) map[string]any {
	t.Helper()
	r, err := c.request(line, 5*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	return r
}
func (c *child) shutdown(timeout time.Duration) shutdownResult {
	_ = c.in.Close()
	done := make(chan shutdownResult, 1)
	go func() {
		b, readErr := io.ReadAll(io.LimitReader(c.out, (1<<20)+1))
		if len(b) > 1<<20 {
			_ = c.cmd.Process.Kill()
			_ = c.stdout.Close()
		}
		waitErr := c.wait()
		done <- shutdownResult{output: b, readErr: readErr, waitErr: waitErr}
	}()
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	select {
	case result := <-done:
		return result
	case <-timer.C:
		c.stop()
		result := <-done
		result.timedOut = true
		return result
	}
}

func (c *child) finish(t *testing.T, success bool) {
	t.Helper()
	r := c.shutdown(5 * time.Second)
	if r.timedOut {
		t.Fatal("child shutdown timed out")
	}
	if (r.waitErr == nil) != success {
		t.Fatalf("exit error: %v", r.waitErr)
	}
	if c.err.HasOutput() {
		t.Fatal("unexpected stderr")
	}
	if r.readErr != nil || len(r.output) != 0 {
		t.Fatalf("extra stdout (%d bytes): %v", len(r.output), r.readErr)
	}
}
func (c *child) assertCalls(t *testing.T, want string) {
	t.Helper()
	b, e := os.ReadFile(c.calls)
	if os.IsNotExist(e) {
		b = nil
	} else if e != nil {
		t.Fatal(e)
	}
	if string(b) != want {
		t.Fatalf("provider calls %q want %q", b, want)
	}
}
func check(c *child, t *testing.T) {
	t.Helper()
	r := c.exchange(t, `{"version":1,"message":"check","data":{"api":"widevine"}}`)
	if r["message"] != "check_ok" {
		t.Fatalf("check: %v", r)
	}
	d := r["data"].(map[string]any)
	if fmt.Sprint(d["capabilities"]) != "[cache]" {
		t.Fatal(d)
	}
}
func startLine() string {
	b := make([]byte, 32)
	binary.BigEndian.PutUint32(b, uint32(len(b)))
	copy(b[4:], "pssh")
	copy(b[12:], []byte{0xed, 0xef, 0x8b, 0xa9, 0x79, 0xd6, 0x4a, 0xce, 0xa3, 0xc8, 0x27, 0xdc, 0xd5, 0x1d, 0x21, 0xed})
	return fmt.Sprintf(`{"version":1,"message":"widevine_start","data":{"asin":"SYNTHETIC","pssh_b64":%q}}`, base64.StdEncoding.EncodeToString(b))
}
func assertKeys(t *testing.T, reply map[string]any) {
	t.Helper()
	data, ok := reply["data"].(map[string]any)
	if !ok {
		t.Fatal("missing data")
	}
	keys, ok := data["keys"].([]any)
	if !ok || len(keys) != 1 {
		t.Fatal("wrong keys")
	}
	key, ok := keys[0].(map[string]any)
	if !ok || key["kid_b64"] != "AAAAAAAAAAAAAAAAAAAAAQ==" || key["key_b64"] != "AAAAAAAAAAAAAAAAAAAAAg==" {
		t.Fatal("wrong key material")
	}
}
func TestExecutableFlows(t *testing.T) {
	t.Run("setup EOF without config", func(t *testing.T) {
		c := newChild(t, "cached", false)
		check(c, t)
		c.finish(t, true)
		c.assertCalls(t, "")
	})
	t.Run("cached", func(t *testing.T) {
		c := newChild(t, "cached", true)
		check(c, t)
		r := c.exchange(t, startLine())
		if r["message"] != "cached_keys" {
			t.Fatal(r)
		}
		assertKeys(t, r)
		c.finish(t, true)
		c.assertCalls(t, "/get-request\n")
	})
	t.Run("fresh", func(t *testing.T) {
		c := newChild(t, "fresh", true)
		check(c, t)
		r := c.exchange(t, startLine())
		if r["message"] != "license_request" {
			t.Fatal(r)
		}
		if r["data"].(map[string]any)["challenge_b64"] != "Y2hhbGxlbmdl" {
			t.Fatal("incorrect challenge")
		}
		r = c.exchange(t, `{"version":1,"message":"license_response","data":{"license_b64":"bGljZW5zZQ=="}}`)
		if r["message"] != "keys" {
			t.Fatal(r)
		}
		assertKeys(t, r)
		c.finish(t, true)
		c.assertCalls(t, "/get-request\n/decrypt-response\n")
	})
	t.Run("oversized output", func(t *testing.T) {
		c := newChild(t, "large", true)
		check(c, t)
		r := c.exchange(t, startLine())
		if r["error_code"] != "invalid_provider_response" {
			t.Fatal(r)
		}
		c.finish(t, false)
		c.assertCalls(t, "/get-request\n")
	})
	t.Run("malformed provider response", func(t *testing.T) {
		c := newChild(t, "malformed", true)
		check(c, t)
		r := c.exchange(t, startLine())
		if r["error_code"] != "invalid_provider_response" {
			t.Fatal(r)
		}
		c.finish(t, false)
		c.assertCalls(t, "/get-request\n")
	})
	t.Run("insecure config", func(t *testing.T) {
		c := newChild(t, "cached", true)
		if err := os.Chmod(filepath.Join(filepath.Dir(c.calls), "config.json"), 0644); err != nil {
			t.Fatal(err)
		}
		check(c, t)
		r := c.exchange(t, startLine())
		if r["error_code"] != "helper_configuration_error" {
			t.Fatal(r)
		}
		c.finish(t, false)
		c.assertCalls(t, "")
	})
	t.Run("missing config", func(t *testing.T) {
		c := newChild(t, "cached", false)
		check(c, t)
		r := c.exchange(t, startLine())
		if r["error_code"] != "helper_configuration_error" {
			t.Fatal(r)
		}
		c.finish(t, false)
		c.assertCalls(t, "")
	})
	t.Run("provider unavailable has no retry", func(t *testing.T) {
		c := newChild(t, "unavailable", true)
		check(c, t)
		r := c.exchange(t, startLine())
		if r["error_code"] != "provider_unavailable" {
			t.Fatalf("expected provider_unavailable, got %v", r)
		}
		c.finish(t, false)
		c.assertCalls(t, "/get-request\n")
	})
	t.Run("provider rejection", func(t *testing.T) {
		c := newChild(t, "reject", true)
		check(c, t)
		r := c.exchange(t, startLine())
		if r["error_code"] != "provider_rejected" {
			t.Fatal(r)
		}
		c.finish(t, false)
		c.assertCalls(t, "/get-request\n")
	})
	for _, s := range []string{`{}`, `{"version":1,"message":"check","data":{"api":"other"}}`, `{"version":1,"version":1,"message":"check","data":{"api":"widevine"}}`} {
		t.Run("malformed "+s, func(t *testing.T) {
			c := newChild(t, "cached", true)
			r := c.exchange(t, s)
			if r["error_code"] != "invalid_request" {
				t.Fatal(r)
			}
			c.finish(t, false)
			c.assertCalls(t, "")
		})
	}
	t.Run("bridge cancels with EOF while license is pending", func(t *testing.T) {
		c := newChild(t, "fresh", true)
		check(c, t)
		r := c.exchange(t, startLine())
		if r["message"] != "license_request" {
			t.Fatal(r)
		}
		// Clean shutdown: exit 0, no further output, no decrypt-response call.
		c.finish(t, true)
		c.assertCalls(t, "/get-request\n")
	})
	t.Run("invalid PSSH before config", func(t *testing.T) {
		c := newChild(t, "cached", false)
		check(c, t)
		r := c.exchange(t, `{"version":1,"message":"widevine_start","data":{"asin":"SYNTHETIC","pssh_b64":"YQ=="}}`)
		if r["error_code"] != "invalid_request" {
			t.Fatal(r)
		}
		c.finish(t, false)
		c.assertCalls(t, "")
	})
	t.Run("invalid license", func(t *testing.T) {
		c := newChild(t, "fresh", true)
		check(c, t)
		c.exchange(t, startLine())
		r := c.exchange(t, `{"version":1,"message":"license_response","data":{"license_b64":"bGlj\nZW5zZQ=="}}`)
		if r["error_code"] != "invalid_request" {
			t.Fatal(r)
		}
		c.finish(t, false)
		c.assertCalls(t, "/get-request\n")
	})
}

type failWriter struct{}

func (failWriter) Write([]byte) (int, error) { return 0, io.ErrClosedPipe }
func TestBoundedAndBrokenTransport(t *testing.T) {
	check := `{"version":1,"message":"check","data":{"api":"widevine"}}` + "\n"
	if run(strings.NewReader(check), failWriter{}) == 0 {
		t.Fatal("broken stdout reported success")
	}
	for _, input := range []string{strings.Repeat(" ", 1<<20) + "\n", `{"version":1,"message":"check","data":{"api":"widevine"}}`, `{"version":1,"Message":"check","data":{"api":"widevine"}}` + "\n", `{"version":1,"message":"check","data":{"api":"widevine","x":"\ud800"}}` + "\n"} {
		var out strings.Builder
		if run(strings.NewReader(input), &out) == 0 {
			t.Fatal("invalid frame reported success")
		}
		if out.Len() > 1024 || !strings.Contains(out.String(), `"error_code":"invalid_request"`) {
			t.Fatalf("invalid error frame %q", out.String())
		}
	}
}
