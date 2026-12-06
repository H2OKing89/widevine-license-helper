package main

import (
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestUnicodeFieldAliases(t *testing.T) {
	for _, tc := range []struct {
		name, input string
		valid       bool
	}{
		{"long s collision", `{"version":2,"verſion":1,"message":"check","data":{"api":"widevine"}}`, false},
		{"escaped long s", `{"version":2,"ver\u017fion":1,"message":"check","data":{"api":"widevine"}}`, false},
		{"ASCII alias", `{"version":1,"Message":"check","data":{"api":"widevine"}}`, false},
		{"escaped ASCII alias", `{"version":1,"\u004dessage":"check","data":{"api":"widevine"}}`, false},
		{"escaped canonical", `{"ver\u0073ion":1,"message":"check","data":{"api":"widevine"}}`, true},
		{"unknown", `{"version":1,"message":"check","data":{"api":"widevine","exoticſ":"ok"}}`, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := newChild(t, "cached", false)
			r := c.exchange(t, tc.input)
			if tc.valid {
				if r["message"] != "check_ok" {
					t.Fatal(r)
				}
				c.finish(t, true)
			} else {
				if r["error_code"] != "invalid_request" {
					t.Fatalf("ambiguous request accepted: %v", r)
				}
				c.finish(t, false)
			}
			c.assertCalls(t, "")
		})
	}
}
func TestConfigFieldAliases(t *testing.T) {
	for _, tc := range []struct{ name, body string }{
		{"ASCII", `{"api_key":"synthetic-credential","Scheme":"ChromeCDM","service_certificate_b64":"Y2VydA=="}`},
		{"long s", `{"api_key":"synthetic-credential","scheme":"invalid","ſcheme":"ChromeCDM","service_certificate_b64":"Y2VydA=="}`},
		{"escaped long s", `{"api_key":"synthetic-credential","scheme":"invalid","\u017fcheme":"ChromeCDM","service_certificate_b64":"Y2VydA=="}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := newChild(t, "cached", true)
			if e := os.WriteFile(filepath.Join(filepath.Dir(c.calls), "config.json"), []byte(tc.body), 0600); e != nil {
				t.Fatal(e)
			}
			check(c, t)
			r := c.exchange(t, startLine())
			if r["error_code"] != "helper_configuration_error" {
				t.Fatalf("ambiguous config accepted: %v", r)
			}
			c.finish(t, false)
			c.assertCalls(t, "")
		})
	}
}
func TestLargeIndependentFrames(t *testing.T) {
	c := newChild(t, "fresh_big", true)
	check(c, t)
	box := make([]byte, 550038)
	binary.BigEndian.PutUint32(box, uint32(len(box)))
	copy(box[4:], "pssh")
	copy(box[12:], []byte{0xed, 0xef, 0x8b, 0xa9, 0x79, 0xd6, 0x4a, 0xce, 0xa3, 0xc8, 0x27, 0xdc, 0xd5, 0x1d, 0x21, 0xed})
	binary.BigEndian.PutUint32(box[28:], uint32(len(box)-32))
	start := fmt.Sprintf(`{"version":1,"message":"widevine_start","data":{"asin":"synthetic","pssh_b64":%q}}`, base64.StdEncoding.EncodeToString(box))
	if len(start)+1 != 733467 {
		t.Fatalf("start frame length=%d", len(start)+1)
	}
	r := c.exchange(t, start)
	if r["message"] != "license_request" {
		t.Fatalf("start: %v", r)
	}
	license := base64.StdEncoding.EncodeToString(make([]byte, 250000))
	b, _ := json.Marshal(map[string]any{"version": 1, "message": "license_response", "data": map[string]string{"license_b64": license}})
	b = append(b, []byte(strings.Repeat(" ", 6))...)
	if len(b)+1 != 333411 {
		t.Fatalf("license frame length=%d", len(b)+1)
	}
	r = c.exchange(t, string(b))
	if r["message"] != "keys" {
		t.Fatalf("finish failed for legal frames: %v", r)
	}
	assertKeys(t, r)
	c.finish(t, true)
	c.assertCalls(t, "/get-request\n/decrypt-response\n")
}
