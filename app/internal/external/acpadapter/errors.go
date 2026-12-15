package acpadapter

import (
	"errors"
)

type Kind string

const (
	KindNotInstalled        Kind = "NOT_INSTALLED"
	KindConsentRequired     Kind = "CONSENT_REQUIRED"
	KindUnsupportedPlatform Kind = "UNSUPPORTED_PLATFORM"
	KindOffline             Kind = "OFFLINE"
	KindDownload            Kind = "DOWNLOAD_FAILED"
	KindIntegrity           Kind = "INTEGRITY_MISMATCH"
	KindExtract             Kind = "EXTRACT_FAILED"
	KindStorage             Kind = "STORAGE_FAILED"
	KindIncompatible        Kind = "INCOMPATIBLE_CLI"
	KindProtocol            Kind = "PROTOCOL_FAILED"
	KindStart               Kind = "START_FAILED"
)

type Error struct {
	Harness   string
	Component string
	Kind      Kind
	Err       error
}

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

func NewError(harness string, kind Kind, err error) *Error { return newError(harness, "", kind, err) }

func (e *Error) Error() string {
	if inner, ok := e.Err.(*Error); ok && inner.Kind == e.Kind {
		return inner.Error()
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

func (e *Error) Is(target error) bool {
	t, ok := target.(*Error)
	return ok && t.Kind == e.Kind && t.Harness == "" && t.Component == "" && t.Err == nil
}

func (e *Error) Public() string {
	if e.Kind == KindProtocol || e.Kind == KindStart {
		return e.Harness + " ACP adapter: " + string(e.Kind)
	}
	return e.Error()
}

func (e *Error) Retryable() bool {
	switch e.Kind {
	case KindOffline, KindDownload, KindIntegrity, KindExtract, KindStorage, KindProtocol, KindStart, KindNotInstalled:
		return true
	}
	return false
}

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

func As(err error) (*Error, bool) {
	var target *Error
	if errors.As(err, &target) {
		return target, true
	}
	return nil, false
}
