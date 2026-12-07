package main

import (
	"os"
	"path/filepath"
	"testing"
)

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
