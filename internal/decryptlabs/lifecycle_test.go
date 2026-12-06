package decryptlabs

import (
	"context"
	"testing"
)

func TestTerminalLifecycle(t *testing.T) {
	const challenge = `{"message":"success","message_type":"license-request","challenge":"Y2hhbGxlbmdl","session_id":"session"}`
	const cached = `{"message":"success","message_type":"cached-keys","cached_keys":[{"kid":"` + kid + `","key":"` + key + `"}]}`
	const success = `{"message":"success","keys":"` + kid + `:` + key + `"}`
	for _, tc := range []struct {
		name                string
		replies             []string
		startInput, license string
		startErr, finishErr error
		finish              bool
		calls               int
	}{
		{name: "cached success", replies: []string{cached}, startInput: pssh, calls: 1},
		{name: "start error", replies: []string{`{"message":"failed"}`}, startInput: pssh, startErr: ErrRejected, calls: 1},
		{name: "invalid start", startInput: "invalid", startErr: ErrRequest, calls: 0},
		{name: "successful finish", replies: []string{challenge, success}, startInput: pssh, license: "bGljZW5zZQ==", finish: true, calls: 2},
		{name: "failed finish", replies: []string{challenge, `{"message":"failed"}`}, startInput: pssh, license: "bGljZW5zZQ==", finish: true, finishErr: ErrRejected, calls: 2},
		{name: "invalid finish", replies: []string{challenge}, startInput: pssh, license: "invalid", finish: true, finishErr: ErrRequest, calls: 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, calls := fixture(t, tc.replies...)
			_, err := a.Start(context.Background(), tc.startInput)
			if err != tc.startErr {
				t.Fatalf("unexpected initial start error: %v", err)
			}
			if tc.finish {
				_, err = a.Finish(context.Background(), tc.license)
				if err != tc.finishErr {
					t.Fatalf("unexpected initial finish error: %v", err)
				}
			}
			if _, err = a.Start(context.Background(), pssh); err != ErrRequest {
				t.Errorf("terminal start error = %v, want ErrRequest", err)
			}
			if _, err = a.Finish(context.Background(), "bGljZW5zZQ=="); err != ErrRequest {
				t.Errorf("terminal finish error = %v, want ErrRequest", err)
			}
			if *calls != tc.calls {
				t.Errorf("transport calls = %d, want %d", *calls, tc.calls)
			}
		})
	}
}
