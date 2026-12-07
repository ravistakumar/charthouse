package version

import (
	"runtime/debug"
	"testing"
)

func TestResolve(t *testing.T) {
	mod := func(v string) *debug.BuildInfo {
		return &debug.BuildInfo{Main: debug.Module{Path: "github.com/ravistakumar/charthouse", Version: v}}
	}
	tests := []struct {
		name    string
		ldflags string
		info    *debug.BuildInfo
		ok      bool
		want    string
	}{
		{"release build with -ldflags", "v0.1.0", mod("(devel)"), true, "v0.1.0"},
		{"-ldflags wins over the module version", "v0.1.0", mod("v0.0.9"), true, "v0.1.0"},
		{"go install …@v0.1.0", "", mod("v0.1.0"), true, "v0.1.0"},
		{"build in a git checkout", "", mod("v0.1.1-0.20261206120000-abcdef123456+dirty"), true, "v0.1.1-0.20261206120000-abcdef123456+dirty"},
		{"no version recorded", "", mod("(devel)"), true, "dev"},
		{"empty module version", "", mod(""), true, "dev"},
		{"no build info", "", nil, false, "dev"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := resolve(tt.ldflags, tt.info, tt.ok); got != tt.want {
				t.Errorf("resolve(%q, %v) = %q, want %q", tt.ldflags, tt.info, got, tt.want)
			}
		})
	}
}

func TestGetNotEmpty(t *testing.T) {
	if Get() == "" {
		t.Error("Get() is empty")
	}
}
