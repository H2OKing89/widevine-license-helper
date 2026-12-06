package decryptlabs

import (
	"context"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

func extendedBox(version byte) []byte {
	size := 40
	if version == 1 {
		size = 60
	}
	b := make([]byte, size)
	binary.BigEndian.PutUint32(b, 1)
	copy(b[4:], "pssh")
	binary.BigEndian.PutUint64(b[8:], uint64(size))
	b[16] = version
	copy(b[20:], []byte{0xed, 0xef, 0x8b, 0xa9, 0x79, 0xd6, 0x4a, 0xce, 0xa3, 0xc8, 0x27, 0xdc, 0xd5, 0x1d, 0x21, 0xed})
	if version == 1 {
		binary.BigEndian.PutUint32(b[36:], 1)
	}
	return b
}
func TestExtendedPSSH(t *testing.T) {
	for _, v := range []byte{0, 1} {
		t.Run(string(rune('0'+v)), func(t *testing.T) {
			b := extendedBox(v)
			if !ValidPSSH(base64.StdEncoding.EncodeToString(b)) {
				t.Error("valid extended box rejected")
			}
			for n := 0; n < len(b); n++ {
				truncated := append([]byte(nil), b[:n]...)
				if n >= 16 {
					binary.BigEndian.PutUint64(truncated[8:16], uint64(n))
				}
				if ValidPSSH(base64.StdEncoding.EncodeToString(truncated)) {
					t.Errorf("accepted truncated length %d", n)
				}
			}
			payload := append(append([]byte(nil), b...), 1, 2, 3, 4)
			binary.BigEndian.PutUint64(payload[8:16], uint64(len(payload)))
			binary.BigEndian.PutUint32(payload[len(b)-4:len(b)], 4)
			if !ValidPSSH(base64.StdEncoding.EncodeToString(payload)) {
				t.Error("valid extended payload rejected")
			}
			cases := map[string][]byte{}
			clone := func() []byte { return append([]byte(nil), b...) }
			cases["truncated"] = b[:15]
			x := clone()
			binary.BigEndian.PutUint64(x[8:], ^uint64(0))
			cases["huge"] = x
			x = clone()
			binary.BigEndian.PutUint64(x[8:], uint64(len(x)-1))
			cases["bad size"] = x
			x = clone()
			x[19] = 1
			cases["flags"] = x
			x = clone()
			x[20] ^= 1
			cases["system"] = x
			x = clone()
			x[16] = 2
			cases["version"] = x
			x = clone()
			x[len(x)-1] = 1
			cases["data length"] = x
			if v == 1 {
				x = clone()
				binary.BigEndian.PutUint32(x[36:], ^uint32(0))
				cases["kid overflow"] = x
			}
			for name, bad := range cases {
				if ValidPSSH(base64.StdEncoding.EncodeToString(bad)) {
					t.Errorf("%s accepted", name)
				}
			}
		})
	}
	oversized := make([]byte, (maxBase64ValueBytes/4)*3+3)
	binary.BigEndian.PutUint32(oversized, 1)
	copy(oversized[4:], "pssh")
	binary.BigEndian.PutUint64(oversized[8:], uint64(len(oversized)))
	if ValidPSSH(base64.StdEncoding.EncodeToString(oversized)) {
		t.Fatal("oversized box accepted")
	}
	b := extendedBox(0)
	binary.BigEndian.PutUint32(b, 0)
	if ValidPSSH(base64.StdEncoding.EncodeToString(b)) {
		t.Fatal("size zero box accepted")
	}
}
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
