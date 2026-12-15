package buildinfo

import (
	"runtime/debug"
	"sync"
)

type Identity struct {
	Revision  string `json:"revision"`
	Dirty     bool   `json:"dirty"`
	Known     bool   `json:"known"`
	GoVersion string `json:"goVersion"`
}

var (
	once          sync.Once
	current       Identity
	stampRevision string
	stampModified string
)

func Current() Identity {
	once.Do(func() { current = stamped(fromBuildInfo(debug.ReadBuildInfo()), stampRevision, stampModified) })
	return current
}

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
