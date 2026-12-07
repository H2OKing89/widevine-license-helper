//go:build linux

package main

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

// diagFixture holds disposable synthetic values generated per test. None of
// them may appear in a diagnostic file or on stderr.
type diagFixture struct {
	apiKey, service, cert, pssh, asin, challenge, session, license string
	kidHex, keyHex, canary, signedURL                              string
	raw                                                            map[string][]byte
	dir                                                            string
}

func randomBytes(t *testing.T, n int) []byte {
	t.Helper()
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		t.Fatal(err)
	}
	return b
}

func newDiagFixture(t *testing.T) *diagFixture {
	t.Helper()
	f := &diagFixture{dir: t.TempDir(), raw: map[string][]byte{}}
	add := func(name string, n int) []byte { b := randomBytes(t, n); f.raw[name] = b; return b }
	f.apiKey = "synthetic-api-key-" + hex.EncodeToString(add("api_key_suffix", 12))
	f.service = "synthetic-service-" + hex.EncodeToString(add("service_suffix", 8))
	f.cert = base64.StdEncoding.EncodeToString(add("cert", 48))
	f.challenge = base64.StdEncoding.EncodeToString(add("challenge", 40))
	f.session = "synthetic-session-" + hex.EncodeToString(add("session_suffix", 12))
	f.license = base64.StdEncoding.EncodeToString(add("license", 40))
	f.kidHex = hex.EncodeToString(add("kid", 16))
	f.keyHex = hex.EncodeToString(add("key", 16))
	f.asin = "SYNTH" + strings.ToUpper(hex.EncodeToString(add("asin_suffix", 5)))
	f.canary = "synthetic-provider-text-" + hex.EncodeToString(add("canary_suffix", 12))
	f.signedURL = "https://media.example.invalid/track.mp4?X-Amz-Signature=" + hex.EncodeToString(add("signature", 16))
	data := add("pssh_data", 16)
	box := make([]byte, 32+len(data))
	binary.BigEndian.PutUint32(box, uint32(len(box)))
	copy(box[4:], "pssh")
	copy(box[12:], []byte{0xed, 0xef, 0x8b, 0xa9, 0x79, 0xd6, 0x4a, 0xce, 0xa3, 0xc8, 0x27, 0xdc, 0xd5, 0x1d, 0x21, 0xed})
	binary.BigEndian.PutUint32(box[28:], uint32(len(data)))
	copy(box[32:], data)
	f.raw["pssh"] = box
	f.pssh = base64.StdEncoding.EncodeToString(box)
	return f
}

func (f *diagFixture) keyB64() string { return base64.StdEncoding.EncodeToString(f.raw["key"]) }
func (f *diagFixture) kidB64() string { return base64.StdEncoding.EncodeToString(f.raw["kid"]) }

// secretForms lists the fixture values in the encodings most likely to leak.
func (f *diagFixture) secretForms() map[string]string {
	out := map[string]string{}
	addString := func(name, s string) {
		out[name] = s
		out[name+"/json"] = strings.Trim(strconv.Quote(s), `"`)
		out[name+"/hex"] = hex.EncodeToString([]byte(s))
		out[name+"/b64"] = base64.StdEncoding.EncodeToString([]byte(s))
		if len(s) > 16 {
			out[name+"/middle"] = s[len(s)/2-6 : len(s)/2+6]
		}
	}
	for name, s := range map[string]string{"api_key": f.apiKey, "service": f.service, "session": f.session, "asin": f.asin, "canary": f.canary, "signed_url": f.signedURL, "cert_b64": f.cert, "challenge_b64": f.challenge, "license_b64": f.license, "pssh_b64": f.pssh} {
		addString(name, s)
	}
	for name, b := range f.raw {
		out[name+"/hex"] = hex.EncodeToString(b)
		out[name+"/HEX"] = strings.ToUpper(hex.EncodeToString(b))
		out[name+"/std"] = base64.StdEncoding.EncodeToString(b)
		out[name+"/rawstd"] = base64.RawStdEncoding.EncodeToString(b)
		out[name+"/url"] = base64.URLEncoding.EncodeToString(b)
		out[name+"/rawurl"] = base64.RawURLEncoding.EncodeToString(b)
	}
	return out
}

func (f *diagFixture) assertNoSecrets(t *testing.T, where, text string) {
	t.Helper()
	for name, s := range f.secretForms() {
		if len(s) >= 8 && strings.Contains(text, s) {
			t.Fatalf("%s contains synthetic secret %s", where, name)
		}
	}
}

type diagRun struct {
	scenario    string
	diagDir     *string // nil: variable unset
	cacheWanted bool
	noConfig    bool
}

func (f *diagFixture) spawn(t *testing.T, r diagRun) *child {
	t.Helper()
	work := t.TempDir()
	cfg := filepath.Join(work, "config.json")
	calls := filepath.Join(work, "calls")
	if !r.noConfig {
		b, _ := json.Marshal(map[string]any{"api_key": f.apiKey, "scheme": "ChromeCDM", "service": f.service, "service_certificate_b64": f.cert, "get_cached_keys": r.cacheWanted})
		if err := os.WriteFile(cfg, b, 0600); err != nil {
			t.Fatal(err)
		}
	}
	cmd := exec.Command(os.Args[0], "-test.run=^TestDiagHelperProcess$")
	cmd.Dir = t.TempDir()
	env := []string{}
	for _, kv := range os.Environ() {
		if !strings.HasPrefix(kv, diagnosticsEnv+"=") {
			env = append(env, kv)
		}
	}
	env = append(env, "DIAG_TEST_PROCESS=1", "DIAG_SCENARIO="+r.scenario, "DIAG_CALLS="+calls, "WIDEVINE_HELPER_CONFIG="+cfg, "TMPDIR="+t.TempDir(),
		"DIAG_API_KEY="+f.apiKey, "DIAG_SERVICE="+f.service, "DIAG_CERT="+f.cert, "DIAG_PSSH="+f.pssh, "DIAG_CHALLENGE="+f.challenge, "DIAG_SESSION="+f.session,
		"DIAG_LICENSE="+f.license, "DIAG_KID_HEX="+f.kidHex, "DIAG_KEY_HEX="+f.keyHex, "DIAG_CANARY="+f.canary, "DIAG_SIGNED_URL="+f.signedURL,
		"DIAG_CACHE_WANTED="+strconv.FormatBool(r.cacheWanted))
	if r.diagDir != nil {
		env = append(env, diagnosticsEnv+"="+*r.diagDir)
	}
	cmd.Env = env
	c := newCommandChild(t, cmd)
	c.calls = calls
	return c
}

func (f *diagFixture) startLine() string {
	return fmt.Sprintf(`{"version":1,"message":"widevine_start","data":{"asin":%q,"pssh_b64":%q}}`, f.asin, f.pssh)
}
func (f *diagFixture) licenseLine() string {
	return fmt.Sprintf(`{"version":1,"message":"license_response","data":{"license_b64":%q}}`, f.license)
}

const checkLine = `{"version":1,"message":"check","data":{"api":"widevine"}}`

// rawExchange returns the exact reply line so enabled and disabled runs can
// be compared byte for byte.
func rawExchange(t *testing.T, c *child, line string) string {
	t.Helper()
	if err := c.writeRequest(line, 5*time.Second); err != nil {
		t.Fatal(err)
	}
	ch := make(chan string, 1)
	go func() { s, _ := c.out.ReadString('\n'); ch <- s }()
	select {
	case s := <-ch:
		if !strings.HasSuffix(s, "\n") {
			t.Fatalf("no complete reply (%d bytes)", len(s))
		}
		return s
	case <-time.After(5 * time.Second):
		c.stop()
		t.Fatal("reply timed out")
	}
	return ""
}

// listDir returns the names in dir, sorted.
func listDir(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	sort.Strings(names)
	return names
}

// diagFiles returns the helper-created files in dir, checking name pattern,
// type, owner and permissions.
func diagFiles(t *testing.T, dir string) []string {
	t.Helper()
	var out []string
	for _, name := range listDir(t, dir) {
		if !strings.HasPrefix(name, diagFilePrefix) {
			continue
		}
		path := filepath.Join(dir, name)
		info, err := os.Lstat(path)
		if err != nil {
			t.Fatal(err)
		}
		st := info.Sys().(*syscall.Stat_t)
		if !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 || int(st.Uid) != os.Geteuid() || st.Nlink != 1 {
			t.Fatalf("diagnostic file %s has mode %v uid %d links %d", name, info.Mode(), st.Uid, st.Nlink)
		}
		out = append(out, path)
	}
	return out
}

func readOnlyDiag(t *testing.T, f *diagFixture, dir string) ([]diagRecord, string) {
	t.Helper()
	files := diagFiles(t, dir)
	if len(files) != 1 {
		t.Fatalf("want one diagnostic file, have %d", len(files))
	}
	b, err := os.ReadFile(files[0])
	if err != nil {
		t.Fatal(err)
	}
	f.assertNoSecrets(t, "diagnostic file", string(b))
	f.assertNoSecrets(t, "diagnostic file name", filepath.Base(files[0]))
	return decodeDiagLines(t, string(b)), string(b)
}

func privateDir(t *testing.T) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "diag")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	return dir
}

const (
	sumOpenToStart = "session_open\ncheck_ok_sent\nstart_received\n"
	sumCached      = sumOpenToStart + "provider_call step=get_request branch=cached_keys outcome=ok\nresult_ready branch=cached_keys\nresult_sent branch=cached_keys\nsession_end branch=cached_keys outcome=ok"
	sumChallenge   = sumOpenToStart + "provider_call step=get_request branch=challenge outcome=ok\nlicense_request_sent\n"
	sumFresh       = sumChallenge + "license_response_received\nprovider_call step=decrypt_response outcome=ok\nresult_ready branch=challenge\nresult_sent branch=challenge\nsession_end branch=challenge outcome=ok"
)

func TestDiagnosticsRecordObservedBranch(t *testing.T) {
	for _, tc := range []struct {
		name, scenario string
		cacheWanted    bool
		want           string
	}{
		{"cached keys", "cached", true, sumCached},
		// A disabled cache request does not stop the provider from returning
		// cached keys; the record follows the validated response.
		{"cached keys although not requested", "cached", false, sumCached},
		{"challenge although cache requested", "fresh", true, sumFresh},
		{"challenge", "fresh", false, sumFresh},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newDiagFixture(t)
			dir := privateDir(t)
			c := f.spawn(t, diagRun{scenario: tc.scenario, diagDir: &dir, cacheWanted: tc.cacheWanted})
			check(c, t)
			r := c.exchange(t, f.startLine())
			if tc.scenario == "fresh" {
				if r["message"] != "license_request" || r["data"].(map[string]any)["challenge_b64"] != f.challenge {
					t.Fatalf("expected the synthetic challenge, got %v", r["message"])
				}
				r = c.exchange(t, f.licenseLine())
			}
			// Keys are expected in protocol frames; they are inspected here,
			// separately from diagnostics.
			keys := r["data"].(map[string]any)["keys"].([]any)
			if len(keys) != 1 || keys[0].(map[string]any)["kid_b64"] != f.kidB64() || keys[0].(map[string]any)["key_b64"] != f.keyB64() {
				t.Fatal("protocol frame lacks the synthetic key")
			}
			c.finish(t, true)
			records, _ := readOnlyDiag(t, f, dir)
			if got := summarize(records); got != tc.want {
				t.Fatalf("records:\n%s\nwant:\n%s", got, tc.want)
			}
			for _, rec := range records {
				if rec.Event == diagProviderCall && (rec.DurationMS == nil || *rec.DurationMS < 0 || *rec.DurationMS > maxDiagMillis) {
					t.Fatal("provider call without bounded duration")
				}
			}
		})
	}
}

func TestDiagnosticsFailuresAndCancellation(t *testing.T) {
	type step func(t *testing.T, f *diagFixture, c *child)
	expectError := func(code string, line func(*diagFixture) string) step {
		return func(t *testing.T, f *diagFixture, c *child) {
			if r := c.exchange(t, line(f)); r["error_code"] != code {
				t.Fatalf("error_code %v, want %s", r["error_code"], code)
			}
		}
	}
	start := func(f *diagFixture) string { return f.startLine() }
	expectChallenge := func(t *testing.T, f *diagFixture, c *child) {
		if r := c.exchange(t, f.startLine()); r["message"] != "license_request" {
			t.Fatalf("got %v", r["message"])
		}
	}
	end := func(e, stage string) string { return "session_end outcome=error error=" + e + " stage=" + stage }
	call := func(s, e string, status int) string {
		out := "provider_call step=" + s + " outcome=error error=" + e
		if status != 0 {
			out += " http_status=" + strconv.Itoa(status)
		}
		return out + "\n"
	}
	for _, tc := range []struct {
		name, scenario string
		noConfig       bool
		steps          []step
		success        bool
		calls, want    string
	}{
		{"transport failure", "unavailable", false, []step{expectError("provider_unavailable", start)}, false, "/get-request\n",
			sumOpenToStart + call("get_request", "provider_unavailable", 0) + end("provider_unavailable", "get_request")},
		{"timeout", "timeout", false, []step{expectError("provider_unavailable", start)}, false, "/get-request\n",
			sumOpenToStart + call("get_request", "provider_unavailable", 0) + end("provider_unavailable", "get_request")},
		{"HTTP 401", "status:401", false, []step{expectError("helper_configuration_error", start)}, false, "/get-request\n",
			sumOpenToStart + call("get_request", "helper_configuration_error", 401) + end("helper_configuration_error", "get_request")},
		{"HTTP 403", "status:403", false, []step{expectError("provider_rejected", start)}, false, "/get-request\n",
			sumOpenToStart + call("get_request", "provider_rejected", 403) + end("provider_rejected", "get_request")},
		{"HTTP 429", "status:429", false, []step{expectError("provider_unavailable", start)}, false, "/get-request\n",
			sumOpenToStart + call("get_request", "provider_unavailable", 429) + end("provider_unavailable", "get_request")},
		{"HTTP 502", "status:502", false, []step{expectError("provider_unavailable", start)}, false, "/get-request\n",
			sumOpenToStart + call("get_request", "provider_unavailable", 502) + end("provider_unavailable", "get_request")},
		{"provider failed message", "failed", false, []step{expectError("provider_rejected", start)}, false, "/get-request\n",
			sumOpenToStart + call("get_request", "provider_rejected", 0) + end("provider_rejected", "get_request")},
		{"malformed cached keys", "malformed", false, []step{expectError("invalid_provider_response", start)}, false, "/get-request\n",
			sumOpenToStart + call("get_request", "invalid_provider_response", 0) + end("invalid_provider_response", "get_request")},
		{"ambiguous cached keys and challenge", "ambiguous", false, []step{expectError("invalid_provider_response", start)}, false, "/get-request\n",
			sumOpenToStart + call("get_request", "invalid_provider_response", 0) + end("invalid_provider_response", "get_request")},
		{"conflicting duplicate KID", "conflict", false, []step{expectError("invalid_provider_response", start)}, false, "/get-request\n",
			sumOpenToStart + call("get_request", "invalid_provider_response", 0) + end("invalid_provider_response", "get_request")},
		{"oversized key frame", "large", false, []step{expectError("invalid_provider_response", start)}, false, "/get-request\n",
			sumOpenToStart + "provider_call step=get_request branch=cached_keys outcome=ok\n" + end("invalid_provider_response", "output")},
		{"missing config", "cached", true, []step{expectError("helper_configuration_error", start)}, false, "",
			sumOpenToStart + end("helper_configuration_error", "config")},
		{"invalid start", "cached", false, []step{expectError("invalid_request", func(*diagFixture) string {
			return `{"version":1,"message":"widevine_start","data":{"asin":"X","pssh_b64":"YQ=="}}`
		})}, false, "", "session_open\ncheck_ok_sent\n" + end("invalid_request", "start")},
		{"decrypt-response HTTP 403", "fresh_status:403", false, []step{expectChallenge, expectError("provider_rejected", func(f *diagFixture) string { return f.licenseLine() })}, false, "/get-request\n/decrypt-response\n",
			sumChallenge + "license_response_received\n" + call("decrypt_response", "provider_rejected", 403) + end("provider_rejected", "decrypt_response")},
		{"decrypt-response malformed keys", "fresh_malformed", false, []step{expectChallenge, expectError("invalid_provider_response", func(f *diagFixture) string { return f.licenseLine() })}, false, "/get-request\n/decrypt-response\n",
			sumChallenge + "license_response_received\n" + call("decrypt_response", "invalid_provider_response", 0) + end("invalid_provider_response", "decrypt_response")},
		{"invalid license response", "fresh", false, []step{expectChallenge, expectError("invalid_request", func(*diagFixture) string {
			return `{"version":1,"message":"license_response","data":{"license_b64":"not base64"}}`
		})}, false, "/get-request\n", sumChallenge + end("invalid_request", "license_response")},
		{"EOF while license pending", "fresh", false, []step{expectChallenge}, true, "/get-request\n",
			sumChallenge + "session_end outcome=cancelled"},
		{"setup only", "cached", false, nil, true, "", "session_open\ncheck_ok_sent\nsession_end outcome=setup_only"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newDiagFixture(t)
			dir := privateDir(t)
			c := f.spawn(t, diagRun{scenario: tc.scenario, diagDir: &dir, cacheWanted: true, noConfig: tc.noConfig})
			check(c, t)
			for _, s := range tc.steps {
				s(t, f, c)
			}
			c.finish(t, tc.success)
			c.assertCalls(t, tc.calls)
			records, _ := readOnlyDiag(t, f, dir)
			if got := summarize(records); got != tc.want {
				t.Fatalf("records:\n%s\nwant:\n%s", got, tc.want)
			}
		})
	}
}

func TestDiagnosticsMidFrameEOFWhilePending(t *testing.T) {
	f := newDiagFixture(t)
	dir := privateDir(t)
	c := f.spawn(t, diagRun{scenario: "fresh", diagDir: &dir, cacheWanted: true})
	check(c, t)
	c.exchange(t, f.startLine())
	if _, err := io.WriteString(c.in, `{"version":1,"message":"license_resp`); err != nil {
		t.Fatal(err)
	}
	r := c.shutdown(5 * time.Second)
	if r.timedOut || r.waitErr == nil || !strings.Contains(string(r.output), `"error_code":"invalid_request"`) {
		t.Fatalf("mid-frame EOF: exit %v output %q", r.waitErr, r.output)
	}
	records, _ := readOnlyDiag(t, f, dir)
	if got, want := summarize(records), sumChallenge+"session_end outcome=error error=invalid_request stage=license_response"; got != want {
		t.Fatalf("records:\n%s\nwant:\n%s", got, want)
	}
}

func TestDiagnosticsKilledHelperLeavesCompleteRecordsWithoutEnd(t *testing.T) {
	f := newDiagFixture(t)
	dir := privateDir(t)
	c := f.spawn(t, diagRun{scenario: "fresh", diagDir: &dir, cacheWanted: true})
	check(c, t)
	c.exchange(t, f.startLine())
	c.stop()
	_ = c.wait()
	// The branch is recorded before the challenge frame is written, so it
	// survives a kill; license_request_sent may or may not have been written.
	records, raw := readOnlyDiag(t, f, dir)
	got := summarize(records)
	withSent := strings.TrimSuffix(sumChallenge, "\n")
	withoutSent := strings.TrimSuffix(withSent, "\nlicense_request_sent")
	if got != withSent && got != withoutSent {
		t.Fatalf("records:\n%s", got)
	}
	if strings.Contains(raw, diagSessionEnd) {
		t.Fatal("killed helper recorded session_end")
	}
}

func TestDiagnosticsKilledAfterKeysKeepResultReady(t *testing.T) {
	for _, scenario := range []string{"cached", "fresh"} {
		t.Run(scenario, func(t *testing.T) {
			f := newDiagFixture(t)
			dir := privateDir(t)
			c := f.spawn(t, diagRun{scenario: scenario, diagDir: &dir, cacheWanted: true})
			check(c, t)
			r := c.exchange(t, f.startLine())
			if r["message"] == "license_request" {
				r = c.exchange(t, f.licenseLine())
			}
			if r["message"] != "keys" && r["message"] != "cached_keys" {
				t.Fatalf("got %v", r["message"])
			}
			// Stop the helper as soon as the keys arrive, like a bridge that
			// does not wait for a normal exit.
			c.stop()
			_ = c.wait()
			records, _ := readOnlyDiag(t, f, dir)
			full := sumCached
			if scenario == "fresh" {
				full = sumFresh
			}
			got := summarize(records)
			cut := strings.Index(full, "result_ready")
			readyLine := full[cut : cut+strings.Index(full[cut:], "\n")]
			if !strings.HasPrefix(full, got) || !strings.Contains(got, readyLine) {
				t.Fatalf("records:\n%s", got)
			}
		})
	}
}

func TestDiagnosticsDoNotChangeProtocolOutput(t *testing.T) {
	for _, scenario := range []string{"cached", "fresh", "status:403", "malformed"} {
		t.Run(scenario, func(t *testing.T) {
			f := newDiagFixture(t)
			transcript := func(dir *string) (string, error) {
				c := f.spawn(t, diagRun{scenario: scenario, diagDir: dir, cacheWanted: true})
				var b strings.Builder
				b.WriteString(rawExchange(t, c, checkLine))
				reply := rawExchange(t, c, f.startLine())
				b.WriteString(reply)
				if strings.Contains(reply, `"license_request"`) {
					b.WriteString(rawExchange(t, c, f.licenseLine()))
				}
				r := c.shutdown(5 * time.Second)
				if r.timedOut || len(r.output) != 0 || c.err.HasOutput() {
					t.Fatalf("extra output %d bytes, stderr %v, timeout %v", len(r.output), c.err.HasOutput(), r.timedOut)
				}
				return b.String(), r.waitErr
			}
			disabled, disabledErr := transcript(nil)
			empty := ""
			emptyVar, emptyErr := transcript(&empty)
			dir := privateDir(t)
			enabled, enabledErr := transcript(&dir)
			if disabled != enabled || disabled != emptyVar || (disabledErr == nil) != (enabledErr == nil) || (disabledErr == nil) != (emptyErr == nil) {
				t.Fatalf("protocol changed:\ndisabled %v %q\nenabled %v %q\nempty %v %q", disabledErr, disabled, enabledErr, enabled, emptyErr, emptyVar)
			}
			if len(diagFiles(t, dir)) != 1 {
				t.Fatal("enabled run wrote no diagnostic file")
			}
		})
	}
}

func TestDiagnosticsDisabledWritesNothing(t *testing.T) {
	f := newDiagFixture(t)
	c := f.spawn(t, diagRun{scenario: "cached", cacheWanted: true})
	check(c, t)
	c.exchange(t, f.startLine())
	c.finish(t, true)
	for _, dir := range []string{c.cmd.Dir, envValue(c.cmd.Env, "TMPDIR")} {
		if names := listDir(t, dir); len(names) != 0 {
			t.Fatalf("disabled diagnostics created %v", names)
		}
	}
}

// envValue returns the effective value of key in env: like exec.Cmd, the last
// entry wins when a key is repeated. It returns "" when key is unset.
func envValue(env []string, key string) string {
	for i := len(env) - 1; i >= 0; i-- {
		if v, ok := strings.CutPrefix(env[i], key+"="); ok {
			return v
		}
	}
	return ""
}

func TestDiagnosticsUnavailableSinkFailsClosedAtCheck(t *testing.T) {
	type setup func(t *testing.T, base string) (path string, verify func(t *testing.T))
	unchangedMode := func(path string, mode os.FileMode) func(*testing.T) {
		return func(t *testing.T) {
			info, err := os.Lstat(path)
			if err != nil || info.Mode() != mode {
				t.Fatalf("mode changed: %v %v", info.Mode(), err)
			}
			if len(listDir(t, path)) != 0 {
				t.Fatal("refused directory was written")
			}
		}
	}
	cases := map[string]setup{
		"missing": func(t *testing.T, base string) (string, func(*testing.T)) {
			p := filepath.Join(base, "absent")
			return p, func(t *testing.T) {
				if _, err := os.Lstat(p); !os.IsNotExist(err) {
					t.Fatal("missing directory was created")
				}
			}
		},
		"relative": func(t *testing.T, base string) (string, func(*testing.T)) {
			return "relative-diag", func(*testing.T) {}
		},
		"symlink": func(t *testing.T, base string) (string, func(*testing.T)) {
			target := filepath.Join(base, "target")
			if err := os.Mkdir(target, 0700); err != nil {
				t.Fatal(err)
			}
			link := filepath.Join(base, "link")
			if err := os.Symlink(target, link); err != nil {
				t.Fatal(err)
			}
			return link, func(t *testing.T) {
				if len(listDir(t, target)) != 0 {
					t.Fatal("symlinked directory was written")
				}
			}
		},
		"symlink with trailing slash": func(t *testing.T, base string) (string, func(*testing.T)) {
			target := filepath.Join(base, "target")
			if err := os.Mkdir(target, 0700); err != nil {
				t.Fatal(err)
			}
			link := filepath.Join(base, "link")
			if err := os.Symlink(target, link); err != nil {
				t.Fatal(err)
			}
			return link + "//", func(t *testing.T) {
				if len(listDir(t, target)) != 0 {
					t.Fatal("symlinked directory was written")
				}
			}
		},
		"group readable": func(t *testing.T, base string) (string, func(*testing.T)) {
			p := filepath.Join(base, "shared")
			if err := os.Mkdir(p, 0700); err != nil || os.Chmod(p, 0750) != nil {
				t.Fatal(err)
			}
			return p, unchangedMode(p, os.ModeDir|0750)
		},
		"world writable": func(t *testing.T, base string) (string, func(*testing.T)) {
			p := filepath.Join(base, "open")
			if err := os.Mkdir(p, 0700); err != nil || os.Chmod(p, 0777) != nil {
				t.Fatal(err)
			}
			return p, unchangedMode(p, os.ModeDir|0777)
		},
		"regular file": func(t *testing.T, base string) (string, func(*testing.T)) {
			p := filepath.Join(base, "file")
			if err := os.WriteFile(p, []byte("keep"), 0600); err != nil {
				t.Fatal(err)
			}
			return p, func(t *testing.T) {
				if b, _ := os.ReadFile(p); string(b) != "keep" {
					t.Fatal("file changed")
				}
			}
		},
		"full": func(t *testing.T, base string) (string, func(*testing.T)) {
			p := filepath.Join(base, "full")
			if err := os.Mkdir(p, 0700); err != nil {
				t.Fatal(err)
			}
			for i := 0; i < maxDiagDirEntries; i++ {
				if err := os.WriteFile(filepath.Join(p, fmt.Sprintf("old-%04d", i)), nil, 0600); err != nil {
					t.Fatal(err)
				}
			}
			return p, func(t *testing.T) {
				if n := len(listDir(t, p)); n != maxDiagDirEntries {
					t.Fatalf("full directory now has %d entries", n)
				}
			}
		},
	}
	if os.Geteuid() != 0 {
		cases["unwritable"] = func(t *testing.T, base string) (string, func(*testing.T)) {
			p := filepath.Join(base, "readonly")
			if err := os.Mkdir(p, 0700); err != nil || os.Chmod(p, 0500) != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = os.Chmod(p, 0700) })
			return p, unchangedMode(p, os.ModeDir|0500)
		}
	}
	for name, s := range cases {
		t.Run(name, func(t *testing.T) {
			f := newDiagFixture(t)
			path, verify := s(t, t.TempDir())
			c := f.spawn(t, diagRun{scenario: "cached", diagDir: &path, cacheWanted: true})
			r := c.exchange(t, checkLine)
			if r["message"] != "error" || r["error_code"] != "helper_configuration_error" {
				t.Fatalf("check with unusable sink: %v", r)
			}
			c.finish(t, false)
			c.assertCalls(t, "")
			verify(t)
		})
	}
}

func TestDiagnosticsLeaveExistingEntriesAlone(t *testing.T) {
	f := newDiagFixture(t)
	dir := privateDir(t)
	keep := filepath.Join(dir, diagFilePrefix+"existing.jsonl")
	if err := os.WriteFile(keep, []byte("existing\n"), 0600); err != nil {
		t.Fatal(err)
	}
	outside := filepath.Join(t.TempDir(), "outside")
	if err := os.Symlink(outside, filepath.Join(dir, "dangling")); err != nil {
		t.Fatal(err)
	}
	c := f.spawn(t, diagRun{scenario: "cached", diagDir: &dir, cacheWanted: true})
	check(c, t)
	c.exchange(t, f.startLine())
	c.finish(t, true)
	if b, err := os.ReadFile(keep); err != nil || string(b) != "existing\n" {
		t.Fatal("existing file changed")
	}
	if _, err := os.Lstat(outside); !os.IsNotExist(err) {
		t.Fatal("symlink target was created")
	}
	if n := len(listDir(t, dir)); n != 3 {
		t.Fatalf("directory has %d entries, want 3", n)
	}
	info, err := os.Stat(dir)
	if err != nil || info.Mode().Perm() != 0700 {
		t.Fatal("directory mode changed")
	}
}

func TestDiagnosticsAcceptTrailingSlashOnRealDirectory(t *testing.T) {
	f := newDiagFixture(t)
	dir := privateDir(t)
	withSlash := dir + "/"
	c := f.spawn(t, diagRun{scenario: "cached", diagDir: &withSlash, cacheWanted: true})
	check(c, t)
	c.finish(t, true)
	if records, _ := readOnlyDiag(t, f, dir); len(records) == 0 {
		t.Fatal("no records")
	}
}

func TestCreateDiagnosticFileIsExactly0600UnderRestrictiveUmask(t *testing.T) {
	dir := privateDir(t)
	old := syscall.Umask(0277)
	file, err := createDiagnosticFile(dir)
	syscall.Umask(old)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	info, err := os.Stat(file.Name())
	if err != nil || info.Mode().Perm() != 0600 {
		t.Fatalf("mode %v, %v", info.Mode(), err)
	}
	if _, err := file.WriteString("x\n"); err != nil {
		t.Fatal(err)
	}
}

func TestCreateDiagnosticFileIsExclusiveAndNoFollow(t *testing.T) {
	dir := privateDir(t)
	existing := filepath.Join(dir, "taken.jsonl")
	if err := os.WriteFile(existing, []byte("old"), 0600); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(t.TempDir(), "target")
	if err := os.Symlink(target, filepath.Join(dir, "link.jsonl")); err != nil {
		t.Fatal(err)
	}
	names := []string{"taken.jsonl", "link.jsonl", "fresh.jsonl"}
	old := diagFileName
	defer func() { diagFileName = old }()
	diagFileName = func() (string, error) { n := names[0]; names = names[1:]; return n, nil }
	file, err := createDiagnosticFile(dir)
	if err != nil {
		t.Fatal(err)
	}
	file.Close()
	if filepath.Base(file.Name()) != "fresh.jsonl" {
		t.Fatalf("created %s", file.Name())
	}
	if b, _ := os.ReadFile(existing); string(b) != "old" {
		t.Fatal("existing file clobbered")
	}
	if _, err := os.Lstat(target); !os.IsNotExist(err) {
		t.Fatal("symlink followed")
	}
	diagFileName = func() (string, error) { return "taken.jsonl", nil }
	if _, err := createDiagnosticFile(dir); err == nil {
		t.Fatal("no error after repeated name collisions")
	}
}

func TestDiagnosticsConcurrentSessions(t *testing.T) {
	const n = 8
	f := newDiagFixture(t)
	dir := privateDir(t)
	var wg sync.WaitGroup
	errs := make(chan error, n)
	for i := 0; i < n; i++ {
		scenario := []string{"cached", "fresh"}[i%2]
		c := f.spawn(t, diagRun{scenario: scenario, diagDir: &dir, cacheWanted: true})
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := c.request(checkLine, 10*time.Second); err != nil {
				errs <- err
				return
			}
			r, err := c.request(f.startLine(), 10*time.Second)
			if err == nil && r["message"] == "license_request" {
				r, err = c.request(f.licenseLine(), 10*time.Second)
			}
			if err != nil || (r["message"] != "keys" && r["message"] != "cached_keys") {
				errs <- fmt.Errorf("session failed: %v %v", r["message"], err)
				return
			}
			if res := c.shutdown(10 * time.Second); res.timedOut || res.waitErr != nil {
				errs <- errors.New("session exit failed")
			}
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatal(err)
	}
	files := diagFiles(t, dir)
	if len(files) != n {
		t.Fatalf("%d files for %d sessions", len(files), n)
	}
	counts := map[string]int{}
	for _, path := range files {
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		f.assertNoSecrets(t, "diagnostic file", string(b))
		counts[summarize(decodeDiagLines(t, string(b)))]++
	}
	if counts[sumCached] != n/2 || counts[sumFresh] != n/2 {
		t.Fatalf("unexpected session records: %v", counts)
	}
}

// failAfterWriter lets an in-process run fail diagnostics mid-session.
type failAfterWriter struct {
	ok   int
	buf  strings.Builder
	seen int
}

func (w *failAfterWriter) Write(p []byte) (int, error) {
	w.seen++
	if w.seen > w.ok {
		return 0, errors.New("synthetic disk full")
	}
	return w.buf.WriteString(string(p))
}

func TestDiagnosticWriteFailureMidSessionKeepsProtocol(t *testing.T) {
	f := newDiagFixture(t)
	cfg := filepath.Join(t.TempDir(), "config.json")
	b, _ := json.Marshal(map[string]any{"api_key": f.apiKey, "scheme": "ChromeCDM", "service_certificate_b64": f.cert, "get_cached_keys": true})
	if err := os.WriteFile(cfg, b, 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("WIDEVINE_HELPER_CONFIG", cfg)
	providerTransport := roundTripFunc(func(r *http.Request) (*http.Response, error) {
		body := fmt.Sprintf(`{"message":"success","message_type":"cached-keys","cached_keys":[{"kid":%q,"key":%q}]}`, f.kidHex, f.keyHex)
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body)), Header: make(http.Header)}, nil
	})
	input := checkLine + "\n" + f.startLine() + "\n"
	transcript := func(ok int) (string, int, *failAfterWriter) {
		w := &failAfterWriter{ok: ok}
		openDiagnosticSink := func(dir string) (*diagSink, error) {
			if ok < 0 {
				return nil, nil
			}
			return newDiagSink(w, nil), nil
		}
		var out strings.Builder
		code := runSession(strings.NewReader(input), &out, options{supported: true, providerTransport: providerTransport, openDiagnostics: openDiagnosticSink})
		return out.String(), code, w
	}
	want, wantCode, _ := transcript(-1)
	for _, ok := range []int{0, 1, 3, 4} {
		got, code, w := transcript(ok)
		if got != want || code != wantCode || code != 0 {
			t.Fatalf("diagnostic failure after %d records changed the protocol: %d %q", ok, code, got)
		}
		if strings.Contains(w.buf.String(), diagSessionEnd) {
			t.Fatal("session_end recorded although diagnostics failed")
		}
		if lines := strings.Count(w.buf.String(), "\n"); lines != ok {
			t.Fatalf("%d complete records, want %d", lines, ok)
		}
		f.assertNoSecrets(t, "diagnostic output", w.buf.String())
	}
	if !strings.Contains(want, f.keyB64()) {
		t.Fatal("protocol frame lacks the synthetic key")
	}
}

// TestDiagHelperProcess runs a session with an in-memory provider that embeds
// the fixture's synthetic secrets in every reply it can.
func TestDiagHelperProcess(t *testing.T) {
	if os.Getenv("DIAG_TEST_PROCESS") != "1" {
		return
	}
	os.Exit(runSession(os.Stdin, os.Stdout, options{supported: true, providerTransport: installDiagProvider()}))
}

type timeoutError struct{ msg string }

func (e timeoutError) Error() string   { return e.msg }
func (e timeoutError) Timeout() bool   { return true }
func (e timeoutError) Temporary() bool { return true }

func installDiagProvider() http.RoundTripper {
	env := os.Getenv
	scenario := env("DIAG_SCENARIO")
	echo := fmt.Sprintf("%s %s key=%s kid=%s %s", env("DIAG_CANARY"), env("DIAG_SIGNED_URL"), env("DIAG_KEY_HEX"), env("DIAG_KID_HEX"), base64.StdEncoding.EncodeToString(mustHex(env("DIAG_KEY_HEX"))))
	pair := fmt.Sprintf(`{"kid":%q,"key":%q,"note":%q}`, env("DIAG_KID_HEX"), env("DIAG_KEY_HEX"), echo)
	calls := 0
	return roundTripFunc(func(r *http.Request) (*http.Response, error) {
		calls++
		if f, err := os.OpenFile(env("DIAG_CALLS"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600); err == nil {
			fmt.Fprintln(f, r.URL.Path)
			f.Close()
		}
		var req map[string]any
		if json.NewDecoder(r.Body).Decode(&req) != nil || r.Header.Get("decrypt-labs-api-key") != env("DIAG_API_KEY") || req["scheme"] != "ChromeCDM" || req["init_data"] != env("DIAG_PSSH") {
			return nil, errors.New("synthetic request mismatch " + echo)
		}
		reply := func(status int, body string) (*http.Response, error) {
			h := make(http.Header)
			h.Set("X-Debug", echo)
			h.Set("Location", env("DIAG_SIGNED_URL"))
			return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(body)), Header: h}, nil
		}
		if calls == 1 {
			if r.URL.Path != "/get-request" || req["service"] != env("DIAG_SERVICE") || req["service_certificate"] != env("DIAG_CERT") || fmt.Sprint(req["get_cached_keys_if_exists"]) != env("DIAG_CACHE_WANTED") {
				return nil, errors.New("synthetic start mismatch")
			}
			switch {
			case scenario == "unavailable":
				return nil, errors.New("synthetic transport failure " + echo)
			case scenario == "timeout":
				return nil, timeoutError{"synthetic timeout " + echo}
			case strings.HasPrefix(scenario, "status:"):
				status, _ := strconv.Atoi(strings.TrimPrefix(scenario, "status:"))
				return reply(status, fmt.Sprintf(`{"message":"failed","error":%q}`, echo))
			case scenario == "failed":
				return reply(200, fmt.Sprintf(`{"message":"failed","error":%q,"session_id":%q}`, echo, env("DIAG_SESSION")))
			case scenario == "malformed":
				return reply(200, fmt.Sprintf(`{"message":"success","message_type":"cached-keys","cached_keys":[%s,{"kid":%q,"key":"zz"}],"debug":%q}`, pair, env("DIAG_KID_HEX"), echo))
			case scenario == "ambiguous":
				return reply(200, fmt.Sprintf(`{"message":"success","message_type":"cached-keys","cached_keys":[%s],"challenge":%q,"debug":%q}`, pair, env("DIAG_CHALLENGE"), echo))
			case scenario == "conflict":
				return reply(200, fmt.Sprintf(`{"message":"success","message_type":"cached-keys","cached_keys":[%s,{"kid":%q,"key":"%032x"}],"debug":%q}`, pair, env("DIAG_KID_HEX"), 7, echo))
			case scenario == "large":
				var lines strings.Builder
				for i := 0; i < 14200; i++ {
					fmt.Fprintf(&lines, "--key %032x:%032x\n", i, i+1)
				}
				b, _ := json.Marshal(map[string]any{"message": "success", "message_type": "cached-keys", "cached_keys": lines.String(), "debug": echo})
				return reply(200, string(b))
			case scenario == "cached":
				return reply(200, fmt.Sprintf(`{"message":"success","message_type":"cached-keys","cached_keys":[%s],"debug":%q}`, pair, echo))
			default: // fresh paths: the eventual key is echoed in an unknown field
				return reply(200, fmt.Sprintf(`{"message":"success","message_type":"license-request","challenge":%q,"session_id":%q,"debug":%q}`, env("DIAG_CHALLENGE"), env("DIAG_SESSION"), echo))
			}
		}
		if r.URL.Path != "/decrypt-response" || req["session_id"] != env("DIAG_SESSION") || req["license_request"] != env("DIAG_CHALLENGE") || req["license_response"] != env("DIAG_LICENSE") {
			return nil, errors.New("synthetic continuation mismatch")
		}
		switch {
		case strings.HasPrefix(scenario, "fresh_status:"):
			status, _ := strconv.Atoi(strings.TrimPrefix(scenario, "fresh_status:"))
			return reply(status, fmt.Sprintf(`{"message":"failed","error":%q}`, echo))
		case scenario == "fresh_malformed":
			return reply(200, fmt.Sprintf(`{"message":"success","keys":"%s:%s\nnot a key","debug":%q}`, env("DIAG_KID_HEX"), env("DIAG_KEY_HEX"), echo))
		}
		return reply(200, fmt.Sprintf(`{"message":"success","keys":[%s],"debug":%q}`, pair, echo))
	})
}

func mustHex(s string) []byte { b, _ := hex.DecodeString(s); return b }

func TestEnvValueUsesLastEntry(t *testing.T) {
	env := []string{"TMPDIR=/inherited", "OTHER=x", "TMPDIR=/override", "EQ=a=b"}
	if got := envValue(env, "TMPDIR"); got != "/override" {
		t.Fatalf("got %q, want the last entry", got)
	}
	if got := envValue(env, "EQ"); got != "a=b" {
		t.Fatalf("got %q", got)
	}
	if got := envValue(env, "UNSET"); got != "" {
		t.Fatalf("unset key returned %q", got)
	}
}
