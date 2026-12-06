// Package buildinfo reports which source revision the running binary was built
// from, so evidence can be tied to an exact build rather than to a branch name.
package buildinfo

import (
	"runtime/debug"
	"sync"
)

// Identity is the build provenance recorded by the Go toolchain.
type Identity struct {
	// Revision is the VCS commit, or "unknown" when the binary was built
	// without VCS stamping (for example from a source archive).
	Revision string `json:"revision"`
	// Dirty reports uncommitted changes at build time. It is false when the
	// toolchain recorded nothing, so read it together with Known.
	Dirty bool `json:"dirty"`
	// Known is true when the toolchain stamped VCS information.
	Known     bool   `json:"known"`
	GoVersion string `json:"goVersion"`
}

var (
	once    sync.Once
	current Identity
	// stampRevision and stampModified are set at link time with
	// -ldflags "-X ...", for builds whose toolchain records no VCS
	// information: Wails always passes -buildvcs=false (D-17).
	stampRevision string
	stampModified string
)

// Current returns the identity of the running binary.
func Current() Identity {
	once.Do(func() { current = stamped(fromBuildInfo(debug.ReadBuildInfo()), stampRevision, stampModified) })
	return current
}

// stamped falls back to the link-time stamp when the toolchain recorded no
// revision. A toolchain record always wins.
func stamped(id Identity, revision, modified string) Identity {
	if id.Known || revision == "" {
		return id
	}
	id.Revision, id.Known, id.Dirty = revision, true, modified == "true"
	return id
}

func fromBuildInfo(info *debug.BuildInfo, ok bool) Identity {
	id := Identity{Revision: "unknown"}
	if !ok || info == nil {
		return id
	}
	id.GoVersion = info.GoVersion
	for _, setting := range info.Settings {
		switch setting.Key {
		case "vcs.revision":
			if setting.Value != "" {
				id.Revision, id.Known = setting.Value, true
			}
		case "vcs.modified":
			id.Dirty = setting.Value == "true"
		}
	}
	return id
}

// Label is a compact form for logs and trace metadata, such as "881813c+dirty".
func (i Identity) Label() string {
	revision := i.Revision
	if len(revision) > 12 {
		revision = revision[:12]
	}
	if i.Dirty {
		revision += "+dirty"
	}
	return revision
}
