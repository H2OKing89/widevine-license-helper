package main

import (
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
