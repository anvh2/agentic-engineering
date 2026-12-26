package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
)

const (
	envSocket       = "ANTRA_CLI_SOCKET"
	envToken        = "ANTRA_CLI_TOKEN"
	maxResponseSize = 16 << 20
)

// Client calls the CLI server of a running Antra application.
type Client struct {
	token string
	http  *http.Client
	// unavailable, when set, is the answer to every request.
	unavailable *Error
}

// NewClient returns a client for the socket, authenticated by token.
func NewClient(socket, token string) *Client {
	dialer := &net.Dialer{}
	transport := &http.Transport{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return dialUnix(ctx, dialer, socket) // TEMP-PIPE
		},
		DisableCompression: true,
		MaxIdleConns:       4,
	}
	return &Client{token: token, http: &http.Client{Transport: transport}}
}

// do sends one request and decodes the JSON result into out. Every failure
// is returned as an *Error with a stable code.
func (c *Client) do(ctx context.Context, method, path string, query url.Values, in, out any) error {
	if c.unavailable != nil {
		return c.unavailable
	}
	var body io.Reader
	if in != nil {
		encoded, err := json.Marshal(in)
		if err != nil {
			return failure(CodeInternal, "encode the request: "+err.Error())
		}
		body = bytes.NewReader(encoded)
	}
	target := "http://antra" + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	req, err := http.NewRequestWithContext(ctx, method, target, body)
	if err != nil {
		return failure(CodeInternal, "build the request: "+err.Error())
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return transportError(ctx, err)
	}
	defer func() { _ = resp.Body.Close() }()
	decoder := json.NewDecoder(io.LimitReader(resp.Body, maxResponseSize))
	if resp.StatusCode != http.StatusOK {
		var envelope errorEnvelope
		if err := decoder.Decode(&envelope); err != nil || envelope.Error == nil || envelope.Error.Code == "" {
			return failure(CodeInternal, "the Antra CLI server answered "+resp.Status)
		}
		return envelope.Error
	}
	if err := decoder.Decode(out); err != nil {
		if ctx.Err() != nil {
			return transportError(ctx, ctx.Err())
		}
		return failure(CodeInternal, "the Antra CLI server sent an unreadable answer")
	}
	return nil
}

func transportError(ctx context.Context, err error) *Error {
	switch {
	case errors.Is(ctx.Err(), context.DeadlineExceeded) || errors.Is(err, context.DeadlineExceeded):
		return failure(CodeTimeout, "the request timed out; raise --timeout or retry")
	case errors.Is(ctx.Err(), context.Canceled) || errors.Is(err, context.Canceled):
		return failure(CodeCanceled, "the request was canceled")
	}
	var dial *net.OpError
	if errors.As(err, &dial) && dial.Op == "dial" {
		return notRunning()
	}
	if strings.Contains(err.Error(), "connection refused") || strings.Contains(err.Error(), "no such file") {
		return notRunning()
	}
	return failure(CodeInternal, "the Antra CLI server could not be reached: "+err.Error())
}

func notRunning() *Error {
	return failure(CodeNotRunning, "Antra is not running; open the Antra desktop app and retry")
}
