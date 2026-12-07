package decryptlabs

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

func TestAggregateProviderRequestBoundary(t *testing.T) {
	const limit = 4 << 20
	calls := 0
	a, e := New(Config{APIKey: "synthetic", Scheme: "ChromeCDM"}, roundTrip(func(*http.Request) (*http.Response, error) { calls++; return response(200, `{}`), nil }))
	if e != nil {
		t.Fatal(e)
	}
	for _, n := range []int{limit, limit + 1} {
		body := map[string]string{"x": strings.Repeat("A", n-len(`{"x":""}`))}
		encoded, _ := json.Marshal(body)
		if len(encoded) != n {
			t.Fatal("bad fixture")
		}
		var out map[string]any
		err := a.post(context.Background(), "/get-request", body, &out)
		if n == limit && err != nil {
			t.Errorf("boundary rejected: %v", err)
		}
		if n > limit && err != ErrRequest {
			t.Errorf("oversized accepted: %v", err)
		}
	}
	if calls != 1 {
		t.Errorf("calls=%d", calls)
	}
}
