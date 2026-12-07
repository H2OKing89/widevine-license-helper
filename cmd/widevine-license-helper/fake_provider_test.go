package main

import (
	"bufio"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"runtime"
	"strings"
	"testing"
	"time"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// The subprocess runs the executable session with an in-memory synthetic provider.
func installFakeProvider() http.RoundTripper {
	if os.Getenv("HELPER_TEST_SCENARIO") == "exit_stderr" {
		for i := 0; i < 4096; i++ {
			fmt.Fprint(os.Stderr, "synthetic diagnostic\n")
		}
		os.Exit(1)
	}

	scenarioForHarness := os.Getenv("HELPER_TEST_SCENARIO")

	if scenarioForHarness == "boundary_stdout" || scenarioForHarness == "over_boundary_stdout" {
		_, _ = bufio.NewReader(os.Stdin).ReadString('\n')
		prefix := `{"value":"`
		suffix := `"}` + "\n"
		size := 1 << 20
		if scenarioForHarness == "over_boundary_stdout" {
			size++
		}
		_, _ = io.WriteString(os.Stdout, prefix+strings.Repeat("x", size-len(prefix)-len(suffix))+suffix)
		_, _ = io.Copy(io.Discard, os.Stdin)
		os.Exit(0)
	}
	if scenarioForHarness == "unterminated_stdout" || scenarioForHarness == "oversized_stderr" {
		_, _ = bufio.NewReader(os.Stdin).ReadString('\n')
		chunk := strings.Repeat("x", 32<<10)
		if scenarioForHarness == "unterminated_stdout" {
			for i := 0; i < 64; i++ {
				if _, err := io.WriteString(os.Stdout, chunk); err != nil {
					os.Exit(1)
				}
			}
		} else {
			for i := 0; i < 96; i++ {
				if _, err := io.WriteString(os.Stderr, chunk); err != nil {
					os.Exit(1)
				}
			}
			fmt.Fprintln(os.Stdout, `{"version":1,"message":"check_ok","data":{"api":"widevine","contract":1,"capabilities":["cache"]}}`)
		}
		_, _ = io.Copy(io.Discard, os.Stdin)
		os.Exit(0)
	}
	if scenarioForHarness == "extra_after_check" || scenarioForHarness == "hang_after_check" || scenarioForHarness == "stderr_after_check" || scenarioForHarness == "failure_after_check" {
		_, _ = bufio.NewReader(os.Stdin).ReadString('\n')
		fmt.Fprintln(os.Stdout, `{"version":1,"message":"check_ok","data":{"api":"widevine","contract":1,"capabilities":["cache"]}}`)
		switch scenarioForHarness {
		case "hang_after_check":
			time.Sleep(30 * time.Second)
		case "extra_after_check":
			fmt.Fprintln(os.Stdout, `{"unexpected":true}`)
			_, _ = io.Copy(io.Discard, os.Stdin)
		case "stderr_after_check":
			fmt.Fprintln(os.Stderr, "synthetic diagnostic")
			_, _ = io.Copy(io.Discard, os.Stdin)
		case "failure_after_check":
			_, _ = io.Copy(io.Discard, os.Stdin)
			os.Exit(1)
		}
		os.Exit(0)
	}
	if os.Getenv("HELPER_TEST_SCENARIO") == "hang" {
		time.Sleep(30 * time.Second)
	}
	calls := 0
	var initData, expectedChallenge string
	return roundTripFunc(func(r *http.Request) (*http.Response, error) {
		calls++
		f, e := os.OpenFile(os.Getenv("HELPER_TEST_CALLS"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
		if e != nil {
			panic(e)
		}
		fmt.Fprintln(f, r.URL.Path)
		f.Close()
		scenario := os.Getenv("HELPER_TEST_SCENARIO")
		if scenario == "unavailable" {
			return nil, errors.New("synthetic secret provider failure")
		}
		var request map[string]any
		if json.NewDecoder(r.Body).Decode(&request) != nil || r.Method != "POST" || r.Header.Get("decrypt-labs-api-key") != "synthetic-credential" || request["scheme"] != "ChromeCDM" {
			return nil, errors.New("invalid synthetic request")
		}
		if calls == 1 {
			initData, _ = request["init_data"].(string)
			if r.URL.Path != "/get-request" || initData == "" || request["service_certificate"] != "Y2VydA==" || request["get_cached_keys_if_exists"] != true {
				return nil, errors.New("invalid synthetic start")
			}
		} else if r.URL.Path != "/decrypt-response" || request["init_data"] != initData || request["session_id"] != "synthetic-session" || request["license_request"] != expectedChallenge || (scenario == "fresh_big" && request["license_response"] != base64.StdEncoding.EncodeToString(make([]byte, 250000))) || (scenario != "fresh_big" && request["license_response"] != "bGljZW5zZQ==") {
			return nil, errors.New("invalid synthetic continuation")
		}
		body := `{"message":"success","message_type":"cached-keys","cached_keys":[{"kid":"00000000000000000000000000000001","key":"00000000000000000000000000000002"}]}`
		if scenario == "fresh" || scenario == "fresh_big" {
			if calls == 1 {
				expectedChallenge = "Y2hhbGxlbmdl"
				body = `{"message":"success","message_type":"license-request","challenge":"Y2hhbGxlbmdl","session_id":"synthetic-session"}`
				if scenario == "fresh_big" {
					expectedChallenge = base64.StdEncoding.EncodeToString(make([]byte, 8192))
					b, _ := json.Marshal(map[string]string{"message": "success", "message_type": "license-request", "challenge": expectedChallenge, "session_id": "synthetic-session"})
					body = string(b)
				}
			} else {
				body = `{"message":"success","keys":"00000000000000000000000000000001:00000000000000000000000000000002"}`
			}
		}
		if scenario == "large" {
			var lines strings.Builder
			for i := 0; i < 14200; i++ {
				if i > 0 {
					lines.WriteByte('\n')
				}
				fmt.Fprintf(&lines, "--key %032x:%032x", i, i+1)
			}
			b, _ := json.Marshal(map[string]any{"message": "success", "message_type": "cached-keys", "cached_keys": lines.String()})
			body = string(b)
		}
		if scenario == "malformed" {
			body = `{"message":"success","message_type":"cached-keys","cached_keys":[{"kid":"00000000000000000000000000000001","key":"00000000000000000000000000000002"},{"kid":"bad","key":"bad"}]}`
		}
		if scenario == "reject" {
			body = `{"message":"failed","Error":"synthetic secret"}`
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body)), Header: make(http.Header)}, nil
	})
}

func TestHelperProcess(t *testing.T) {
	if os.Getenv("HELPER_TEST_PROCESS") != "1" {
		return
	}
	os.Exit(runWithDeps(os.Stdin, os.Stdout, runtime.GOOS == "linux", sessionDeps{providerTransport: installFakeProvider()}))
}
