package decryptlabs

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

func TestProviderJSONDepthLimit(t *testing.T) {
	// The root object counts as one level; each nested array counts as one.
	const limit = 64
	for _, tc := range []struct {
		name   string
		arrays int
		valid  bool
	}{
		{"at limit", limit - 1, true},
		{"over limit", limit, false},
		{"adversarial unknown", 2000, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			body := `{"message":"success","message_type":"cached-keys","cached_keys":"` + kid + `:` + key + `","unknown":` + strings.Repeat("[", tc.arrays) + `null` + strings.Repeat("]", tc.arrays) + `}`
			a, calls := fixture(t, body)
			_, err := a.Start(context.Background(), pssh)
			if (err == nil) != tc.valid || (!tc.valid && err != ErrResponse) || *calls != 1 {
				t.Fatalf("valid=%v, err=%v, calls=%d", tc.valid, err, *calls)
			}
		})
	}
}

func TestProviderJSONDuplicateUnknownNames(t *testing.T) {
	for _, tc := range []struct {
		name, extra string
		valid       bool
	}{
		{"valid unknowns", `,"other":{"x":1,"X":2,"nested":[{"x":1},{"x":2}]}`, true},
		{"root duplicate", `,"other":1,"other":2`, false},
		{"nested duplicate", `,"other":[{"x":1,"x":2}]`, false},
		{"escaped duplicate", `,"other":{"x":1,"\u0078":2}`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			body := `{"message":"success","message_type":"cached-keys","cached_keys":"` + kid + `:` + key + `"` + tc.extra + `}`
			a, _ := fixture(t, body)
			_, err := a.Start(context.Background(), pssh)
			if (err == nil) != tc.valid || (!tc.valid && err != ErrResponse) {
				t.Fatalf("valid=%v, err=%v", tc.valid, err)
			}
		})
	}
}

func TestProviderJSONUnicode(t *testing.T) {
	for _, tc := range []struct {
		name, session, extra string
		valid                bool
	}{
		{"valid unicode", `"会話🙂"`, `,"extra":{"名":"值"}`, true},
		{"valid surrogate pair", `"\ud83d\ude42"`, `,"extra":"\uD834\uDD1E"`, true},
		{"escaped backslash", `"\\ud800"`, `,"extra":"\\udfff"`, true},
		{"invalid utf8 session", "\"private" + string([]byte{0xff}) + "\"", ``, false},
		{"invalid utf8 name", `"session"`, ",\"private" + string([]byte{0xc0, 0x80}) + "\":1", false},
		{"invalid utf8 unknown", `"session"`, ",\"extra\":\"private" + string([]byte{0xed, 0xa0, 0x80}) + "\"", false},
		{"lone high session", `"private\ud800"`, ``, false},
		{"lone low session", `"private\udc00"`, ``, false},
		{"reversed pair", `"\udc00\ud800"`, ``, false},
		{"high followed by ordinary escape", `"\ud800\u0041"`, ``, false},
		{"lone high unknown name", `"session"`, `,"\ud800":1`, false},
		{"lone low unknown value", `"session"`, `,"extra":["\udfff"]`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			body := `{"message":"success","message_type":"license-request","challenge":"Y2hhbGxlbmdl","session_id":` + tc.session + tc.extra + `}`
			a, _ := fixture(t, body)
			_, err := a.Start(context.Background(), pssh)
			if (err == nil) != tc.valid || (!tc.valid && err != ErrResponse) {
				t.Fatalf("valid=%v, err=%v", tc.valid, err)
			}
		})
	}
}

func TestProviderJSONUnicodeAndDuplicatesOnFinish(t *testing.T) {
	const challenge = `{"message":"success","message_type":"license-request","challenge":"Y2hhbGxlbmdl","session_id":"session"}`
	for _, tc := range []struct {
		name, extra string
		valid       bool
	}{
		{"valid unknown", `,"extra":{"名":"\ud83d\ude42"}`, true},
		{"duplicate in key object", `,"extra":[{"unknown":1,"unknown":2}]`, false},
		{"invalid surrogate", `,"extra":"private\ud800"`, false},
		{"invalid utf8", ",\"extra\":\"private" + string([]byte{0xff}) + "\"", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			body := `{"message":"success","keys":[{"kid":"` + kid + `","key":"` + key + `"` + tc.extra + `}]}`
			a, calls := fixture(t, challenge, body)
			if _, err := a.Start(context.Background(), pssh); err != nil {
				t.Fatal(err)
			}
			_, err := a.Finish(context.Background(), "bGljZW5zZQ==")
			if (err == nil) != tc.valid || (!tc.valid && err != ErrResponse) || *calls != 2 {
				t.Fatalf("valid=%v, err=%v, calls=%d", tc.valid, err, *calls)
			}
		})
	}
}

func TestUnicodeSessionReachesFinishUnchanged(t *testing.T) {
	calls := 0
	a, err := New(Config{APIKey: "secret", Scheme: "ChromeCDM"}, roundTrip(func(r *http.Request) (*http.Response, error) {
		calls++
		if calls == 1 {
			return response(200, `{"message":"success","message_type":"license-request","challenge":"Y2hhbGxlbmdl","session_id":"会話\ud83d\ude42"}`), nil
		}
		var request struct {
			Session string `json:"session_id"`
		}
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil || request.Session != "会話🙂" {
			t.Error("Unicode session was not preserved")
		}
		return response(200, `{"message":"success","keys":"`+kid+`:`+key+`"}`), nil
	}))
	if err != nil {
		t.Fatal(err)
	}
	if _, err = a.Start(context.Background(), pssh); err != nil {
		t.Fatal(err)
	}
	if _, err = a.Finish(context.Background(), "YQ=="); err != nil || calls != 2 {
		t.Fatalf("finish err=%v, calls=%d", err, calls)
	}
}

func TestOutOfOrderCallsTerminateSession(t *testing.T) {
	const challenge = `{"message":"success","message_type":"license-request","challenge":"Y2hhbGxlbmdl","session_id":"session"}`
	t.Run("finish before start", func(t *testing.T) {
		a, calls := fixture(t, challenge)
		if _, err := a.Finish(context.Background(), "YQ=="); err != ErrRequest {
			t.Fatalf("finish: %v", err)
		}
		if _, err := a.Start(context.Background(), pssh); err != ErrRequest {
			t.Fatalf("start after invalid finish: %v", err)
		}
		if *calls != 0 {
			t.Fatalf("provider calls = %d", *calls)
		}
	})
	t.Run("start after challenge", func(t *testing.T) {
		a, calls := fixture(t, challenge)
		if _, err := a.Start(context.Background(), pssh); err != nil {
			t.Fatal(err)
		}
		if _, err := a.Start(context.Background(), pssh); err != ErrRequest {
			t.Fatalf("second start: %v", err)
		}
		if _, err := a.Finish(context.Background(), "YQ=="); err != ErrRequest {
			t.Fatalf("finish after invalid start: %v", err)
		}
		if *calls != 1 {
			t.Fatalf("provider calls = %d", *calls)
		}
	})
}
