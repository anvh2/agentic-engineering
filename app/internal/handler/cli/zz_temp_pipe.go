package cli

// TEMP-PIPE: local verification only, removed before handoff.

import (
	"context"
	"net"
	"os"
	"sync"
)

type pipeListener struct {
	conns chan net.Conn
	done  chan struct{}
	once  sync.Once
}

type pipeAddr struct{}

func (pipeAddr) Network() string { return "pipe" }
func (pipeAddr) String() string  { return "pipe" }

func (l *pipeListener) Accept() (net.Conn, error) {
	select {
	case c := <-l.conns:
		return c, nil
	case <-l.done:
		return nil, net.ErrClosed
	}
}

func (l *pipeListener) Close() error {
	l.once.Do(func() { close(l.done) })
	return nil
}

func (l *pipeListener) Addr() net.Addr { return pipeAddr{} }

var pipes sync.Map

func listenUnix(socket string) (net.Listener, error) {
	if err := os.WriteFile(socket, nil, 0o600); err != nil {
		return nil, err
	}
	l := &pipeListener{conns: make(chan net.Conn), done: make(chan struct{})}
	pipes.Store(socket, l)
	return l, nil
}

func dialUnix(ctx context.Context, _ *net.Dialer, socket string) (net.Conn, error) {
	v, ok := pipes.Load(socket)
	if !ok {
		return nil, &net.OpError{Op: "dial", Err: os.ErrNotExist}
	}
	l := v.(*pipeListener)
	server, client := net.Pipe()
	select {
	case l.conns <- server:
		return client, nil
	case <-l.done:
		return nil, &net.OpError{Op: "dial", Err: os.ErrNotExist}
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}
