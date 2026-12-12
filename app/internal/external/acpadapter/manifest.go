package acpadapter

import (
	"fmt"
	"runtime"
)

// Format is an archive format.
type Format string

const (
	FormatZip   Format = "zip"
	FormatTarGz Format = "tar.gz"
)

// Artifact is one pinned upstream download.
type Artifact struct {
	URL    string
	Digest Digest
	Size   int64 // expected bytes; 0 means unknown and only the cap applies
	Format Format
}

// LicenseStatus records whether automatic distribution of a component was
// reviewed. A Pending component is installed only after explicit consent.
type LicenseStatus string

const (
	LicenseApproved LicenseStatus = "approved"
	LicensePending  LicenseStatus = "pending"
)

// Component is one pinned, separately installed piece.
type Component struct {
	Name    string
	Version string
	// Artifacts by platform key, "<goos>-<goarch>".
	Artifacts map[string]Artifact
	// Strip leading path components of every archive entry.
	Strip int
	// Only, when set, lists the entries (after Strip) to extract; everything
	// else is skipped. A directory name selects what is below it.
	Only []string
	// Entry is the executable or script, relative to the install directory.
	Entry string
	// Notices are files, relative to the install directory, that carry the
	// licence and third-party notices of the artifact; they must be extracted.
	Notices []string
	License LicenseStatus
	// LicenseNote says what was reviewed and what is open.
	LicenseNote string
}

// Adapter pins the adapter of one native harness, and the runtime it needs.
type Adapter struct {
	Harness string
	Adapter Component
	// Runtime, when set, runs the adapter: Entry of the runtime is the
	// executable and the adapter's Entry its first argument.
	Runtime *Component
	// CLIEnv names the variable that tells the adapter which native CLI to use,
	// so the user's own installation and login are reused.
	CLIEnv string
	// MinCLI is the oldest native CLI version the adapter supports.
	MinCLI string
	// TestedCLI is the CLI version the pin was last verified against.
	TestedCLI string
}

// Manifest is the set of pinned adapters, by harness name.
type Manifest struct {
	Adapters map[string]Adapter
}

// PlatformKey is the key used in Component.Artifacts for the running system.
func PlatformKey() string { return runtime.GOOS + "-" + runtime.GOARCH }

func (c Component) artifact(platform string) (Artifact, error) {
	a, ok := c.Artifacts[platform]
	if !ok {
		a, ok = c.Artifacts["*"] // platform independent, such as an npm package
	}
	if !ok {
		return Artifact{}, fmt.Errorf("no pinned %s %s artifact for %s", c.Name, c.Version, platform)
	}
	return a, nil
}

const (
	claudeRelease = "https://github.com/agentclientprotocol/claude-agent-acp/releases/download/v0.115.0/"
	nodeRelease   = "https://nodejs.org/dist/v22.23.5/"
)

// Pinned is the manifest this build ships. Every checksum comes from the
// upstream publisher: GitHub release asset digests, nodejs.org SHASUMS256.txt
// and the npm registry integrity of the package.
func Pinned() Manifest {
	return Manifest{
		Adapters: map[string]Adapter{
			"Claude": {
				Harness: "Claude",
				Adapter: Component{
					Name:    "claude-agent-acp",
					Version: "0.115.0",
					Artifacts: map[string]Artifact{
						"darwin-arm64": {
							URL:    claudeRelease + "claude-agent-acp-darwin-arm64.zip",
							Size:   218402550,
							Format: FormatZip,
							Digest: "sha256:5aa6e9aa68b68a4e6a450442e886fb066fe5b50f4c964b5879a47027e1d407ce",
						},
						"darwin-amd64": {
							URL:    claudeRelease + "claude-agent-acp-darwin-x64.zip",
							Size:   229454164,
							Format: FormatZip,
							Digest: "sha256:600ba844bff70f9736c156fe1a4e7dccf144050d4e2d853a0f29e289dd0ee88a",
						},
						"linux-arm64": {
							URL:    claudeRelease + "claude-agent-acp-linux-arm64.tar.gz",
							Size:   237013686,
							Format: FormatTarGz,
							Digest: "sha256:551a8407b52ccc475aee66c3e6bda66fe386aa0f6f364781830d6d5203c33a9f",
						},
						"linux-amd64": {
							URL:    claudeRelease + "claude-agent-acp-linux-x64.tar.gz",
							Size:   240836909,
							Format: FormatTarGz,
							Digest: "sha256:1548a88e466df76b3db429c3da0cb68fd39148ad55a5e8d857a20ab809076a81",
						},
					},
					// The archive also holds a copy of Claude Code (`claude`); the
					// adapter is pointed at the user's own CLI instead.
					Only:    []string{"claude-agent-acp"},
					Entry:   "claude-agent-acp",
					License: LicensePending,
					LicenseNote: "Adapter source is Apache-2.0. The compiled binary embeds the Claude Agent SDK, whose terms are " +
						"\"SEE LICENSE IN README.md\" (Anthropic); the archive ships no licence or notice file. Downloaded by the user's " +
						"machine from the upstream release, not redistributed by this application. Legal confirmation is open.",
				},
				CLIEnv:    "CLAUDE_CODE_EXECUTABLE",
				MinCLI:    "2.1.328",
				TestedCLI: "2.1.332",
			},
			"Codex": {
				Harness: "Codex",
				Adapter: Component{
					Name:    "codex-acp",
					Version: "2.13.0",
					Artifacts: map[string]Artifact{
						"*": {
							URL:    "https://registry.npmjs.org/@agentclientprotocol/codex-acp/-/codex-acp-2.13.0.tgz",
							Format: FormatTarGz,
							Digest: "sha512-qOQd2/H2o7vILcjkSome6njdXgBym5wg8csZCucDuPzgyuy4zkLpuGjrgM+XvpkLEt7zEizXg8bMKOhXhsV4ZQ==",
						},
					},
					Strip:       1,
					Only:        []string{"dist/index.js", "LICENSE", "package.json"},
					Entry:       "dist/index.js",
					Notices:     []string{"LICENSE"},
					License:     LicenseApproved,
					LicenseNote: "Apache-2.0 (package LICENSE, JetBrains s.r.o.); a single self-contained bundle that imports only node: built-ins.",
				},
				Runtime: &Component{
					Name:    "node",
					Version: "22.23.5",
					Artifacts: map[string]Artifact{
						"darwin-arm64": {
							URL:    nodeRelease + "node-v22.23.5-darwin-arm64.tar.gz",
							Format: FormatTarGz,
							Digest: "sha256:e7131995759b61a0170b646010d2ad35a5d37b4cb0d471f3e8317eac6f742f3d",
						},
						"darwin-amd64": {
							URL:    nodeRelease + "node-v22.23.5-darwin-x64.tar.gz",
							Format: FormatTarGz,
							Digest: "sha256:c53383238206b9ae4db23c5d8a63645e2e753bec8ab51a49cc81939aa64e9422",
						},
						"linux-arm64": {
							URL:    nodeRelease + "node-v22.23.5-linux-arm64.tar.gz",
							Format: FormatTarGz,
							Digest: "sha256:8bd3dc69eee8f3f226315a80d7d1d4faccf217a4c8fae500168ac2e38f3bdba3",
						},
						"linux-amd64": {
							URL:    nodeRelease + "node-v22.23.5-linux-x64.tar.gz",
							Format: FormatTarGz,
							Digest: "sha256:c54118104acc524633b5abe106bbf44a53126ec8b4e5fa105cb92b5d7de8a1a1",
						},
					},
					Strip:       1,
					Only:        []string{"bin/node", "LICENSE"},
					Entry:       "bin/node",
					Notices:     []string{"LICENSE"},
					License:     LicenseApproved,
					LicenseNote: "Node.js licence (MIT with bundled third-party notices) is extracted next to the binary.",
				},
				CLIEnv:    "CODEX_PATH",
				MinCLI:    "0.172.0",
				TestedCLI: "0.174.0",
			},
		},
	}
}
