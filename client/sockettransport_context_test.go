package client_test

import (
	"context"
	"net"
	"sync/atomic"
	"testing"
	"time"

	"github.com/foomo/contentserver/client"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/net/nettest"
)

const fakeResponse = `{"ok":true}`

// fakeSocketServer speaks the minimal socket protocol: it reads one request
// chunk per round trip and answers with "<len>{json}". While hang is set it
// reads the request but never answers, simulating a stuck server.
type fakeSocketServer struct {
	ln    net.Listener
	hang  atomic.Bool
	conns atomic.Int32
	done  chan struct{}
}

func newFakeSocketServer(t *testing.T) *fakeSocketServer {
	t.Helper()

	ln, err := nettest.NewLocalListener("tcp")
	require.NoError(t, err)

	s := &fakeSocketServer{ln: ln, done: make(chan struct{})}
	t.Cleanup(func() {
		close(s.done)
		_ = ln.Close()
	})

	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}

			s.conns.Add(1)

			go s.serve(conn)
		}
	}()

	return s
}

func (s *fakeSocketServer) serve(conn net.Conn) {
	defer conn.Close()

	buf := make([]byte, 4096)
	for {
		if _, err := conn.Read(buf); err != nil {
			return
		}

		if s.hang.Load() {
			<-s.done
			return
		}

		if _, err := conn.Write([]byte("11" + fakeResponse)); err != nil {
			return
		}
	}
}

func newContextTestTransport(t *testing.T, addr string, poolSize int) *client.SocketTransport {
	t.Helper()

	tr := client.NewSocketTransport(addr, poolSize, 5*time.Second)
	t.Cleanup(tr.Close)

	return tr
}

func TestSocketTransportCall_Success(t *testing.T) {
	t.Parallel()

	srv := newFakeSocketServer(t)
	tr := newContextTestTransport(t, srv.ln.Addr().String(), 1)

	var resp map[string]any
	require.NoError(t, tr.Call(t.Context(), client.RouteGetRepo, struct{}{}, &resp))
	assert.Equal(t, true, resp["ok"])
}

func TestSocketTransportCall_AlreadyCanceled(t *testing.T) {
	t.Parallel()

	srv := newFakeSocketServer(t)
	tr := newContextTestTransport(t, srv.ln.Addr().String(), 1)

	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	var resp map[string]any
	err := tr.Call(ctx, client.RouteGetRepo, struct{}{}, &resp)
	require.ErrorIs(t, err, context.Canceled)
}

func TestSocketTransportCall_DeadlineWhileReading(t *testing.T) {
	t.Parallel()

	srv := newFakeSocketServer(t)
	srv.hang.Store(true)
	tr := newContextTestTransport(t, srv.ln.Addr().String(), 1)

	ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer cancel()

	start := time.Now()

	var resp map[string]any
	err := tr.Call(ctx, client.RouteGetRepo, struct{}{}, &resp)
	require.ErrorIs(t, err, context.DeadlineExceeded)
	assert.Less(t, time.Since(start), 2*time.Second, "call must return promptly once the deadline passes")
}

func TestSocketTransportCall_CancelWhileReading(t *testing.T) {
	t.Parallel()

	srv := newFakeSocketServer(t)
	srv.hang.Store(true)
	tr := newContextTestTransport(t, srv.ln.Addr().String(), 1)

	// no deadline: only the explicit cancel can unblock the read
	ctx, cancel := context.WithCancel(t.Context())
	time.AfterFunc(100*time.Millisecond, cancel)

	start := time.Now()

	var resp map[string]any
	err := tr.Call(ctx, client.RouteGetRepo, struct{}{}, &resp)
	require.ErrorIs(t, err, context.Canceled)
	assert.Less(t, time.Since(start), 2*time.Second, "call must return promptly once canceled")
}

func TestSocketTransportCall_DeadlineWhileWaitingForConnection(t *testing.T) {
	t.Parallel()

	srv := newFakeSocketServer(t)
	srv.hang.Store(true)
	tr := newContextTestTransport(t, srv.ln.Addr().String(), 1)

	// occupy the only pooled connection with a call that hangs
	blockerCtx, cancelBlocker := context.WithCancel(t.Context())
	blockerDone := make(chan error, 1)

	go func() {
		var resp map[string]any
		blockerDone <- tr.Call(blockerCtx, client.RouteGetRepo, struct{}{}, &resp)
	}()

	require.Eventually(t, func() bool { return srv.conns.Load() == 1 }, 2*time.Second, 10*time.Millisecond)

	// the pool is exhausted, so this call can only wait for a connection
	ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer cancel()

	var resp map[string]any
	err := tr.Call(ctx, client.RouteGetRepo, struct{}{}, &resp)
	require.ErrorIs(t, err, context.DeadlineExceeded)

	cancelBlocker()
	require.ErrorIs(t, <-blockerDone, context.Canceled)
}

func TestSocketTransportCall_PoolRecoversAfterCancel(t *testing.T) {
	t.Parallel()

	srv := newFakeSocketServer(t)
	srv.hang.Store(true)
	tr := newContextTestTransport(t, srv.ln.Addr().String(), 1)

	ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer cancel()

	var resp map[string]any
	err := tr.Call(ctx, client.RouteGetRepo, struct{}{}, &resp)
	require.ErrorIs(t, err, context.DeadlineExceeded)

	// the canceled call must hand its connection back (as broken), so a
	// pool of size 1 still serves the next call on a fresh connection
	srv.hang.Store(false)

	ctx2, cancel2 := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel2()

	resp = nil
	err = tr.Call(ctx2, client.RouteGetRepo, struct{}{}, &resp)
	require.NoError(t, err, "pool should recover; got %v (deadline exceeded means the connection leaked)", err)
	assert.Equal(t, true, resp["ok"])
	assert.EqualValues(t, 2, srv.conns.Load(), "the interrupted connection must be discarded, not reused")
}

func TestSocketTransportCall_AfterClose(t *testing.T) {
	t.Parallel()

	srv := newFakeSocketServer(t)
	tr := client.NewSocketTransport(srv.ln.Addr().String(), 1, 5*time.Second)
	tr.Close()
	tr.Close() // must not block or panic

	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()

	var resp map[string]any
	err := tr.Call(ctx, client.RouteGetRepo, struct{}{}, &resp)
	require.Error(t, err)
	require.NotErrorIs(t, err, context.DeadlineExceeded, "a dead pool must fail fast, not hang until the deadline")
}
