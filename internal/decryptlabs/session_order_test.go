package decryptlabs

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
)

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
