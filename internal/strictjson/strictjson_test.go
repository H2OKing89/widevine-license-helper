package strictjson

import (
	"strings"
	"testing"
)

func TestValidationPolicies(t *testing.T) {
	frame := Options{UseNumber: true, AllowContainerAtLimit: true}
	provider := Options{}
	for _, tc := range []struct {
		name, input     string
		frame, provider bool
	}{
		{"normal", `{"name":"\ud83d\ude00"}`, true, true},
		{"duplicate", `{"name":1,"name":2}`, false, false},
		{"case variant", `{"nested":{"Name":1}}`, false, false},
		{"unpaired surrogate", `"\ud800"`, false, false},
		{"trailing", `{} {}`, false, false},
		{"huge number", `1e1000`, true, false},
		{"scalar at limit", strings.Repeat("[", 64) + "0" + strings.Repeat("]", 64), true, true},
		{"empty container at limit", strings.Repeat("[", 65) + strings.Repeat("]", 65), true, false},
		{"scalar beyond limit", strings.Repeat("[", 65) + "0" + strings.Repeat("]", 65), false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, v := range []struct {
				name string
				opts Options
				want bool
			}{{"frame", frame, tc.frame}, {"provider", provider, tc.provider}} {
				if got := Valid([]byte(tc.input), []string{"name"}, v.opts); got != v.want {
					t.Errorf("%s: got %v, want %v", v.name, got, v.want)
				}
			}
		})
	}
}
