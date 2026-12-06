// Package acpadapter owns the ACP adapters the application needs: it pins
// them, installs them lazily from verified upstream artifacts into the
// application's own data directory, and resolves absolute launch commands. It
// never touches the user's global environment, CLI configuration or
// credentials.
package acpadapter

import (
	"errors"
)

// Kind classifies why an adapter is not usable, so the UI can say what to do.
type Kind string

const (
	KindNotInstalled        Kind = "not_installed"
	KindConsentRequired     Kind = "consent_required"
	KindUnsupportedPlatform Kind = "unsupported_platform"
	KindOffline             Kind = "offline"
	KindDownload            Kind = "download_failed"
	KindIntegrity           Kind = "integrity_mismatch"
	KindExtract             Kind = "extract_failed"
	KindStorage             Kind = "storage_failed"
	KindIncompatible        Kind = "incompatible_cli"
	KindProtocol            Kind = "protocol_failed"
	KindStart               Kind = "start_failed"
)

// Error is an adapter failure with a stable classification.
type Error struct {
	Harness   string
	Component string
	Kind      Kind
	Err       error
}

// Sentinels for errors.Is; they match any Error of the same Kind.
var (
	ErrNotInstalled        = &Error{Kind: KindNotInstalled}
	ErrConsentRequired     = &Error{Kind: KindConsentRequired}
	ErrUnsupportedPlatform = &Error{Kind: KindUnsupportedPlatform}
	ErrOffline             = &Error{Kind: KindOffline}
	ErrDownload            = &Error{Kind: KindDownload}
	ErrIntegrity           = &Error{Kind: KindIntegrity}
	ErrExtract             = &Error{Kind: KindExtract}
	ErrStorage             = &Error{Kind: KindStorage}
	ErrIncompatible        = &Error{Kind: KindIncompatible}
	ErrProtocol            = &Error{Kind: KindProtocol}
	ErrStart               = &Error{Kind: KindStart}
)

func newError(harness, component string, kind Kind, err error) *Error {
	return &Error{Harness: harness, Component: component, Kind: kind, Err: err}
}

// NewError classifies a failure of the named harness's adapter.
func NewError(harness string, kind Kind, err error) *Error { return newError(harness, "", kind, err) }

func (e *Error) Error() string {
	if inner, ok := e.Err.(*Error); ok && inner.Kind == e.Kind {
		return inner.Error() // a re-classified failure keeps one prefix
	}
	subject := e.Harness + " ACP adapter"
	if e.Component != "" {
		subject += " (" + e.Component + ")"
	}
	text := string(e.Kind)
	if e.Err != nil {
		text = e.Err.Error()
	}
	return subject + ": " + text
}

func (e *Error) Unwrap() error { return e.Err }

// Is matches the sentinels by Kind.
func (e *Error) Is(target error) bool {
	t, ok := target.(*Error)
	return ok && t.Kind == e.Kind && t.Harness == "" && t.Component == "" && t.Err == nil
}

// Public is the failure text that is safe to show the user. A process failure
// may carry adapter or provider output, so only the classification is shown.
func (e *Error) Public() string {
	if e.Kind == KindProtocol || e.Kind == KindStart {
		return e.Harness + " ACP adapter: " + string(e.Kind)
	}
	return e.Error()
}

// Retryable reports whether trying again can succeed without a change of
// configuration: transient network and storage failures, and a corrupt
// download, which is fetched again.
func (e *Error) Retryable() bool {
	switch e.Kind {
	case KindOffline, KindDownload, KindIntegrity, KindExtract, KindStorage, KindProtocol, KindStart, KindNotInstalled:
		return true
	}
	return false
}

// Advice is the actionable sentence the UI shows with the failure.
func (e *Error) Advice() string {
	switch e.Kind {
	case KindNotInstalled:
		return "The adapter has not been installed yet. Install it from Team › Harnesses."
	case KindConsentRequired:
		return "Its licence terms are not confirmed for automatic download. Open Team › Harnesses and choose Review and install to confirm."
	case KindUnsupportedPlatform:
		return "No pinned adapter exists for this operating system and architecture."
	case KindOffline:
		return "The download server could not be reached. Check the connection and retry."
	case KindDownload:
		return "The download did not finish. Retry the installation."
	case KindIntegrity:
		return "The download did not match its pinned checksum and was discarded. Retry; if it repeats, report it."
	case KindExtract, KindStorage:
		return "The adapter could not be unpacked into the application data directory. Check free disk space and permissions, then retry."
	case KindIncompatible:
		return "The installed native CLI is not supported by this adapter version. Update the CLI."
	case KindProtocol:
		return "The adapter started but did not complete the ACP handshake. Retry the installation."
	case KindStart:
		return "The adapter could not be started. Retry the installation."
	}
	return ""
}

// As finds an adapter Error in err's chain.
func As(err error) (*Error, bool) {
	var target *Error
	if errors.As(err, &target) {
		return target, true
	}
	return nil, false
}
