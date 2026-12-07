package decryptlabs

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
)

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func response(status int, body string) *http.Response {
	return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(body)), Header: make(http.Header)}
}

const pssh = "AAAAIHBzc2gAAAAA7e+LqXnWSs6jyCfc1R0h7QAAAAA="
const kid = "00112233445566778899aabbccddeeff"
const key = "ffeeddccbbaa99887766554433221100"

func fixture(t *testing.T, replies ...string) (*Adapter, *int) {
	t.Helper()
	calls := 0
	a, err := New(Config{APIKey: "secret", Scheme: "ChromeCDM", Service: "audible.example"}, roundTrip(func(r *http.Request) (*http.Response, error) {
		if r.Header.Get("decrypt-labs-api-key") != "secret" {
			t.Error("missing credential")
		}
		if r.Method != "POST" {
			t.Error("wrong method")
		}
		if calls >= len(replies) {
			calls++
			t.Error("unexpected request")
			return response(500, ""), nil
		}
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatal(err)
		}
		if body["init_data"] != pssh {
			t.Error("wrong initialization data")
		}
		if calls == 0 && r.URL.Path != "/get-request" {
			t.Error("wrong first path")
		}
		if calls == 1 && (r.URL.Path != "/decrypt-response" || body["session_id"] != "session" || body["license_request"] != "Y2hhbGxlbmdl" || body["license_response"] != "bGljZW5zZQ==") {
			t.Error("incorrect fresh request")
		}
		out := replies[calls]
		calls++
		return response(200, out), nil
	}))
	if err != nil {
		t.Fatal(err)
	}
	return a, &calls
}
func TestCacheFlow(t *testing.T) {
	a, calls := fixture(t, `{"message":"success","message_type":"cached-keys","cached_keys":[{"kid":"`+kid+`","key":"`+key+`"}]}`)
	result, err := a.Start(context.Background(), pssh)
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Keys) != 1 || result.Keys[0].KIDB64 != base64.StdEncoding.EncodeToString(mustHex(t, kid)) || *calls != 1 {
		t.Fatal("invalid cached result")
	}
	if _, err = a.Finish(context.Background(), "bGljZW5zZQ=="); err == nil {
		t.Fatal("finish after cache")
	}
}
func mustHex(t *testing.T, s string) []byte {
	t.Helper()
	b, err := hexDecode(s)
	if err != nil {
		t.Fatal(err)
	}
	return b
}
func TestFreshFlow(t *testing.T) {
	a, calls := fixture(t, `{"message":"success","message_type":"license-request","challenge":"Y2hhbGxlbmdl","session_id":"session","scheme":"ChromeCDM"}`, `{"message":"success","scheme":"ChromeCDM","keys":"`+kid+`:`+key+`"}`)
	result, err := a.Start(context.Background(), pssh)
	if err != nil || result.ChallengeB64 != "Y2hhbGxlbmdl" {
		t.Fatal("invalid challenge", err)
	}
	keys, err := a.Finish(context.Background(), "bGljZW5zZQ==")
	if err != nil || len(keys) != 1 || *calls != 2 {
		t.Fatal("invalid keys", err)
	}
	if _, err = a.Finish(context.Background(), "bGljZW5zZQ=="); err == nil {
		t.Fatal("session reused")
	}
}
func TestRejectUnsafeResponses(t *testing.T) {
	cases := []string{
		`{"message":"failed","Error":"secret license"}`,
		`{"message":"success","message_type":"cached-keys","cached_keys":[]}`,
		`{"message":"success","message_type":"cached-keys","cached_keys":[{"kid":"` + kid + `","key":"` + key + `"},{"kid":"` + kid + `","key":"00112233445566778899aabbccddeeff"}]}`,
		`{"message":"success","message_type":"cached-keys","cached_keys":"unknown"}`,
		`{"message":"success","message_type":"license-request","challenge":"bad","session_id":"session","scheme":"ChromeCDM"}`,
		strings.Repeat("x", maxResponseBytes+1),
	}
	for _, body := range cases {
		a, _ := fixture(t, body)
		_, err := a.Start(context.Background(), pssh)
		if err == nil || strings.Contains(err.Error(), "secret") {
			t.Fatal("unsafe response accepted or leaked")
		}
	}
}
func TestRedirectIsNotFollowed(t *testing.T) {
	calls := 0
	a, err := New(Config{APIKey: "secret", Scheme: "ChromeCDM"}, roundTrip(func(r *http.Request) (*http.Response, error) {
		calls++
		res := response(307, "")
		res.Header.Set("Location", "https://attacker.invalid/")
		return res, nil
	}))
	if err != nil {
		t.Fatal(err)
	}
	_, err = a.Start(context.Background(), pssh)
	if err == nil || calls != 1 {
		t.Fatal("redirect followed")
	}
}

func TestInputAndSessionValidation(t *testing.T) {
	a, calls := fixture(t, `{"message":"success","message_type":"license-request","challenge":"Y2hhbGxlbmdl","session_id":"session","scheme":"ChromeCDM"}`, `{"message":"failed","Error":"private license"}`)
	for _, input := range []string{"", "YQ==", pssh + "\n", strings.Repeat("A", maxBase64ValueBytes+4)} {
		invalid, invalidCalls := fixture(t)
		if _, err := invalid.Start(context.Background(), input); err != ErrRequest {
			t.Fatal("invalid PSSH accepted")
		}
		if *invalidCalls != 0 {
			t.Fatal("invalid input sent")
		}
	}
	if *calls != 0 {
		t.Fatal("invalid input sent")
	}
	if _, err := a.Start(context.Background(), pssh); err != nil {
		t.Fatal(err)
	}
	if _, err := a.Finish(context.Background(), "bGljZW5zZQ=="); err != ErrRejected {
		t.Fatal("failure not classified")
	}
	if _, err := a.Finish(context.Background(), "bGljZW5zZQ=="); err != ErrRequest {
		t.Fatal("failed session reused")
	}
}

func TestKeyValidation(t *testing.T) {
	tests := []struct {
		input string
		valid bool
		count int
	}{
		{`[{"kid":"` + kid + `","key":"` + key + `"},{"kid":"` + kid + `","key":"` + key + `"}]`, true, 1},
		{`[{"kid":"` + kid + `","key":"` + key + `"},{"kid":"invalid","key":"` + key + `"}]`, false, 0},
		{`"--key ` + kid + `:` + key + `\n--key ` + kid + `:` + key + `"`, true, 1},
		{`null`, false, 0},
	}
	for _, tc := range tests {
		keys, err := parseKeys(json.RawMessage(tc.input))
		if (err == nil) != tc.valid || len(keys) != tc.count {
			t.Fatal("unexpected key validation result")
		}
	}
}

func TestRequestLimitAndSafeTransportError(t *testing.T) {
	a, err := New(Config{APIKey: "secret", Scheme: "ChromeCDM", Service: strings.Repeat("x", 4096)}, roundTrip(func(*http.Request) (*http.Response, error) { return nil, errors.New("secret license") }))
	if err != nil {
		t.Fatal(err)
	}
	_, err = a.Start(context.Background(), pssh)
	if err != ErrUnavailable || strings.Contains(err.Error(), "secret") {
		t.Fatal("unsafe transport error")
	}
	a, err = New(Config{APIKey: "secret", Scheme: "ChromeCDM"}, roundTrip(func(*http.Request) (*http.Response, error) {
		t.Error("oversized request sent")
		return response(500, ""), nil
	}))
	if err != nil {
		t.Fatal(err)
	}
	var ignored map[string]any
	if err = a.post(context.Background(), "/get-request", map[string]string{"x": strings.Repeat("A", maxProviderRequestBytes)}, &ignored); err != ErrRequest {
		t.Fatal("oversized request accepted")
	}
}

func TestPrototypeKeyLines(t *testing.T) {
	for _, tc := range []struct {
		name, input string
		valid       bool
	}{
		{"prefixed with blank lines", "\n--key " + kid + ":" + key + "\n\n--key " + kid + ":" + key + "\n", true},
		{"single bare", "\n" + kid + ":" + key + "\n", true},
		{"multiple bare", kid + ":" + key + "\n" + kid + ":" + key, false},
		{"mixed", "--key " + kid + ":" + key + "\n" + kid + ":" + key, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			raw, _ := json.Marshal(tc.input)
			keys, err := parseKeys(raw)
			if (err == nil) != tc.valid || (tc.valid && len(keys) != 1) {
				t.Fatalf("unexpected key validation result: err=%v", err)
			}
		})
	}
}

func TestKeyArrayType(t *testing.T) {
	for _, tc := range []struct {
		field string
		valid bool
	}{
		{``, true}, {`,"type":"CONTENT"`, true}, {`,"type":"SIGNING"`, false}, {`,"type":"content"`, false}, {`,"type":""`, false}, {`,"type":null`, false}, {`,"type":1`, false},
	} {
		t.Run(tc.field, func(t *testing.T) {
			_, err := parseKeys(json.RawMessage(`[{"kid":"` + kid + `","key":"` + key + `"` + tc.field + `}]`))
			if (err == nil) != tc.valid {
				t.Fatalf("err=%v", err)
			}
		})
	}
}

func TestResponseAmbiguityAndScheme(t *testing.T) {
	cached := `"message":"success","message_type":"cached-keys","cached_keys":[{"kid":"` + kid + `","key":"` + key + `"}]`
	challenge := `"message":"success","message_type":"license-request","challenge":"Y2hhbGxlbmdl","session_id":"session"`
	for _, tc := range []struct {
		name, body string
		valid      bool
	}{
		{"cached without scheme", `{` + cached + `}`, true}, {"challenge without scheme", `{` + challenge + `}`, true},
		{"cached conflict", `{` + cached + `,"scheme":"other"}`, false}, {"challenge conflict", `{` + challenge + `,"scheme":"other"}`, false},
		{"duplicate", `{` + cached + `,"message":"success"}`, false}, {"case ambiguity", `{` + cached + `,"Message":"success"}`, false},
		{"mixed cached", `{` + cached + `,"challenge":""}`, false}, {"mixed challenge", `{` + challenge + `,"cached_keys":null}`, false},
		{"key duplicate", `{"message":"success","message_type":"cached-keys","cached_keys":[{"kid":"` + kid + `","KID":"` + kid + `","key":"` + key + `"}]}`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, _ := fixture(t, tc.body)
			_, err := a.Start(context.Background(), pssh)
			if (err == nil) != tc.valid {
				t.Fatalf("err=%v", err)
			}
		})
	}
	for _, tc := range []struct {
		name, body string
		valid      bool
	}{
		{"missing scheme", `{"message":"success","keys":"` + kid + `:` + key + `"}`, true},
		{"conflict", `{"message":"success","scheme":"other","keys":"` + kid + `:` + key + `"}`, false},
		{"duplicate keys", `{"message":"success","keys":"` + kid + `:` + key + `","KEYS":"` + kid + `:` + key + `"}`, false},
		{"mixed", `{"message":"success","keys":"` + kid + `:` + key + `","challenge":""}`, false},
	} {
		t.Run("finish "+tc.name, func(t *testing.T) {
			a, _ := fixture(t, `{`+challenge+`,"scheme":"ChromeCDM"}`, tc.body)
			if _, err := a.Start(context.Background(), pssh); err != nil {
				t.Fatal(err)
			}
			_, err := a.Finish(context.Background(), "bGljZW5zZQ==")
			if (err == nil) != tc.valid {
				t.Fatalf("err=%v", err)
			}
		})
	}
}

func TestSessionExcludesOverlappingWorkAndEndsOnInvalidFinish(t *testing.T) {
	entered := make(chan string, 2)
	release := make(chan struct{})
	calls := 0
	a, err := New(Config{APIKey: "secret", Scheme: "ChromeCDM"}, roundTrip(func(r *http.Request) (*http.Response, error) {
		calls++
		entered <- r.URL.Path
		<-release
		if r.URL.Path == "/get-request" {
			return response(200, `{"message":"success","message_type":"license-request","challenge":"Y2hhbGxlbmdl","session_id":"session"}`), nil
		}
		return response(200, `{"message":"success","keys":"`+kid+`:`+key+`"}`), nil
	}))
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { _, e := a.Start(context.Background(), pssh); done <- e }()
	<-entered
	if _, err = a.Start(context.Background(), pssh); err != ErrRequest {
		t.Errorf("overlapping start: %v", err)
	}
	if _, err = a.Finish(context.Background(), "YQ=="); err != ErrRequest {
		t.Errorf("finish during start: %v", err)
	}
	release <- struct{}{}
	if err = <-done; err != nil {
		t.Fatal(err)
	}
	go func() { _, e := a.Finish(context.Background(), "YQ=="); done <- e }()
	<-entered
	if _, err = a.Start(context.Background(), pssh); err != ErrRequest {
		t.Errorf("start during finish: %v", err)
	}
	if _, err = a.Finish(context.Background(), "YQ=="); err != ErrRequest {
		t.Errorf("overlapping finish: %v", err)
	}
	release <- struct{}{}
	if err = <-done; err != nil {
		t.Fatal(err)
	}
	if calls != 2 {
		t.Errorf("calls=%d", calls)
	}
	invalid, invalidCalls := fixture(t, `{"message":"success","message_type":"license-request","challenge":"Y2hhbGxlbmdl","session_id":"session"}`)
	if _, err = invalid.Start(context.Background(), pssh); err != nil {
		t.Fatal(err)
	}
	if _, err = invalid.Finish(context.Background(), "bad"); err != ErrRequest {
		t.Errorf("invalid finish: %v", err)
	}
	if _, err = invalid.Finish(context.Background(), "YQ=="); err != ErrRequest {
		t.Errorf("session survived invalid finish: %v", err)
	}
	if *invalidCalls != 1 {
		t.Error("invalid finish reached transport")
	}
}

func TestDefaultTransportIsExplicitAndProxyFree(t *testing.T) {
	t.Setenv("HTTPS_PROXY", "http://proxy.invalid:8080")
	a, err := New(Config{APIKey: "secret", Scheme: "ChromeCDM"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	tr, ok := a.client.Transport.(*http.Transport)
	if !ok || tr == nil {
		t.Fatal("default transport is not explicit")
	}
	if tr.Proxy != nil {
		t.Fatal("default transport can use a proxy")
	}
	if a.client.CheckRedirect == nil || a.client.CheckRedirect(nil, nil) != http.ErrUseLastResponse {
		t.Fatal("redirects enabled")
	}
}

func TestStatusClassification(t *testing.T) {
	for status, want := range map[int]error{
		http.StatusUnauthorized:        ErrConfiguration,
		http.StatusForbidden:           ErrRejected,
		http.StatusRequestTimeout:      ErrUnavailable,
		http.StatusTooManyRequests:     ErrUnavailable,
		http.StatusBadRequest:          ErrRejected,
		http.StatusNotFound:            ErrRejected,
		http.StatusInternalServerError: ErrUnavailable,
		http.StatusFound:               ErrUnavailable,
	} {
		a, err := New(Config{APIKey: "synthetic", Scheme: "ChromeCDM"}, roundTrip(func(*http.Request) (*http.Response, error) {
			return response(status, `{"message":"failed"}`), nil
		}))
		if err != nil {
			t.Fatal(err)
		}
		if _, err = a.Start(context.Background(), pssh); err != want {
			t.Errorf("status %d: got %v, want %v", status, err, want)
		}
	}
}

func TestAPIKeyControlCharactersAreConfigurationErrors(t *testing.T) {
	for _, apiKey := range []string{"bad\x00key", "bad\x7fkey", "bad\rkey", "bad\nkey", "badékey"} {
		if _, err := New(Config{APIKey: apiKey, Scheme: "ChromeCDM"}, nil); err != ErrConfiguration {
			t.Errorf("api key %q: got %v", apiKey, err)
		}
	}
	if _, err := New(Config{APIKey: "visible key\twith-tab", Scheme: "ChromeCDM"}, nil); err != nil {
		t.Fatalf("valid api key rejected: %v", err)
	}
}

func TestLastHTTPStatusIsNumericAndOnlyForNon200(t *testing.T) {
	for _, status := range []int{http.StatusUnauthorized, http.StatusForbidden, http.StatusTooManyRequests, http.StatusInternalServerError} {
		a, err := New(Config{APIKey: "synthetic", Scheme: "ChromeCDM"}, roundTrip(func(*http.Request) (*http.Response, error) {
			return response(status, `{"message":"failed","detail":"synthetic provider text"}`), nil
		}))
		if err != nil {
			t.Fatal(err)
		}
		if a.LastHTTPStatus() != 0 {
			t.Fatal("status before any call")
		}
		if _, err = a.Start(context.Background(), pssh); err == nil {
			t.Fatal("non-200 accepted")
		}
		if got := a.LastHTTPStatus(); got != status {
			t.Errorf("status %d recorded as %d", status, got)
		}
	}
	a, _ := fixture(t, `{"message":"success","message_type":"cached-keys","cached_keys":[{"kid":"`+kid+`","key":"`+key+`"}]}`)
	if _, err := a.Start(context.Background(), pssh); err != nil {
		t.Fatal(err)
	}
	if a.LastHTTPStatus() != 0 {
		t.Fatal("200 recorded as a failure status")
	}
	failing, err := New(Config{APIKey: "synthetic", Scheme: "ChromeCDM"}, roundTrip(func(*http.Request) (*http.Response, error) {
		return nil, errors.New("synthetic transport failure")
	}))
	if err != nil {
		t.Fatal(err)
	}
	if _, err = failing.Start(context.Background(), pssh); err != ErrUnavailable || failing.LastHTTPStatus() != 0 {
		t.Fatalf("transport failure: %v status %d", err, failing.LastHTTPStatus())
	}
}
