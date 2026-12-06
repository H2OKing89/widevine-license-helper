package decryptlabs

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/H2OKing89/widevine-license-helper/internal/transport"
)

// This composes the adapter and writer in a test; it does not exercise a helper.
func TestProviderKeysCanExceedTransportFrameLimit(t *testing.T) {
	const keyCount = 14200
	var lines strings.Builder
	for i := 0; i < keyCount; i++ {
		if i != 0 {
			lines.WriteByte('\n')
		}
		fmt.Fprintf(&lines, "--key %032x:%032x", i, i+1)
	}
	providerBody, err := json.Marshal(struct {
		Message string `json:"message"`
		Type    string `json:"message_type"`
		Keys    string `json:"cached_keys"`
	}{"success", "cached-keys", lines.String()})
	if err != nil {
		t.Fatal(err)
	}
	if len(providerBody) >= maxResponseBytes {
		t.Fatalf("synthetic provider response is %d bytes; want less than %d", len(providerBody), maxResponseBytes)
	}

	// Generate a structurally valid, empty Widevine PSSH box for this test.
	box := make([]byte, 32)
	binary.BigEndian.PutUint32(box[:4], uint32(len(box)))
	copy(box[4:8], "pssh")
	copy(box[12:28], []byte{0xed, 0xef, 0x8b, 0xa9, 0x79, 0xd6, 0x4a, 0xce, 0xa3, 0xc8, 0x27, 0xdc, 0xd5, 0x1d, 0x21, 0xed})
	calls := 0
	a, err := New(Config{APIKey: "synthetic", Scheme: "ChromeCDM", GetCachedKeys: true}, roundTrip(func(r *http.Request) (*http.Response, error) {
		calls++
		if r.Method != http.MethodPost || r.URL.Path != "/get-request" {
			t.Errorf("unexpected synthetic request: %s %s", r.Method, r.URL.Path)
		}
		return response(http.StatusOK, string(providerBody)), nil
	}))
	if err != nil {
		t.Fatal(err)
	}
	result, err := a.Start(context.Background(), base64.StdEncoding.EncodeToString(box))
	if err != nil {
		t.Fatalf("adapter rejected synthetic provider response: %v", err)
	}
	if calls != 1 || len(result.Keys) != keyCount || result.ChallengeB64 != "" {
		t.Fatalf("calls = %d, keys = %d, challenge present = %t", calls, len(result.Keys), result.ChallengeB64 != "")
	}

	reply := struct {
		Version int    `json:"version"`
		Message string `json:"message"`
		Data    struct {
			Keys []Key `json:"keys"`
		} `json:"data"`
	}{Version: 1, Message: "cached_keys"}
	reply.Data.Keys = result.Keys
	encoded, err := json.Marshal(reply)
	if err != nil {
		t.Fatal(err)
	}
	if frameBytes := len(encoded) + 1; frameBytes <= transport.MaxLineBytes {
		t.Fatalf("key frame including LF is %d bytes; want more than %d", frameBytes, transport.MaxLineBytes)
	}

	var output bytes.Buffer
	w := transport.NewWriter(&output)
	if err := w.WriteObject(reply); err != transport.ErrTooLong {
		t.Fatalf("key frame: got %v, want %v", err, transport.ErrTooLong)
	}
	if output.Len() != 0 {
		t.Fatalf("oversized key frame wrote %d bytes", output.Len())
	}
	// The error is fixed for this composition test, not a helper error mapping.
	safeError := struct {
		Version   int    `json:"version"`
		Message   string `json:"message"`
		ErrorCode string `json:"error_code"`
	}{1, "error", "reply_too_large"}
	if err := w.WriteObject(safeError); err != nil {
		t.Fatalf("fixed error frame after oversize: %v", err)
	}
	if want := "{\"version\":1,\"message\":\"error\",\"error_code\":\"reply_too_large\"}\n"; output.String() != want {
		t.Fatalf("error frame = %q; want %q", output.String(), want)
	}
}
