package buildinfo

import (
	"runtime/debug"
	"testing"
)

func TestFromBuildInfo(t *testing.T) {
	cases := []struct {
		name  string
		info  *debug.BuildInfo
		ok    bool
		want  Identity
		label string
	}{
		{name: "no build info", want: Identity{Revision: "unknown"}, label: "unknown"},
		{
			name: "clean stamped build",
			ok:   true,
			info: &debug.BuildInfo{
				GoVersion: "go1.26.11",
				Settings: []debug.BuildSetting{
					{Key: "vcs.revision", Value: "881813cfeedfacefeedface0123456789abcdef01"}, {Key: "vcs.modified", Value: "false"}},
			},
			want:  Identity{Revision: "881813cfeedfacefeedface0123456789abcdef01", Known: true, GoVersion: "go1.26.11"},
			label: "881813cfeedf",
		},
		{
			name: "dirty build",
			ok:   true,
			info: &debug.BuildInfo{
				Settings: []debug.BuildSetting{
					{Key: "vcs.revision", Value: "abc"}, {Key: "vcs.modified", Value: "true"}},
			},
			want:  Identity{Revision: "abc", Known: true, Dirty: true},
			label: "abc+dirty",
		},
		{
			name:  "unstamped build",
			ok:    true,
			info:  &debug.BuildInfo{GoVersion: "go1.26.11"},
			want:  Identity{Revision: "unknown", GoVersion: "go1.26.11"},
			label: "unknown",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := fromBuildInfo(tc.info, tc.ok)
			if got != tc.want || got.Label() != tc.label {
				t.Fatalf("got %+v label %q, want %+v label %q", got, got.Label(), tc.want, tc.label)
			}
		})
	}
}

// D-17: a Wails build carries no toolchain VCS record, so the link-time stamp
// identifies it; a toolchain record is never overridden.
func TestLinkTimeStamp(t *testing.T) {
	unstamped := Identity{Revision: "unknown", GoVersion: "go1.26.11"}
	if got := stamped(unstamped, "", ""); got != unstamped {
		t.Fatalf("no stamp: %+v", got)
	}
	got := stamped(unstamped, "76e723cfeedface", "true")
	if !got.Known || got.Revision != "76e723cfeedface" || !got.Dirty || got.Label() != "76e723cfeedf+dirty" {
		t.Fatalf("stamped: %+v %q", got, got.Label())
	}
	recorded := Identity{Revision: "abc", Known: true}
	if got := stamped(recorded, "other", "true"); got != recorded {
		t.Fatalf("toolchain record overridden: %+v", got)
	}
}
