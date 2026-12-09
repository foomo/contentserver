package client

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"strconv"
	"time"

	"github.com/foomo/contentserver/responses"
)

type connReturn struct {
	conn net.Conn
	err  error
}

type SocketTransport struct {
	connPool *connectionPool
}

// ------------------------------------------------------------------------------------------------
// ~ Constructor
// ------------------------------------------------------------------------------------------------

func NewSocketTransport(url string, connectionPoolSize int, waitTimeout time.Duration) *SocketTransport {
	return &SocketTransport{
		connPool: newConnectionPool(url, connectionPoolSize, waitTimeout),
	}
}

// ------------------------------------------------------------------------------------------------
// ~ Public methods
// ------------------------------------------------------------------------------------------------

func (t *SocketTransport) Call(ctx context.Context, route Route, request any, response any) error {
	errDead := errors.New("connection pool has been drained, client is dead")

	jsonBytes, err := json.Marshal(request)
	if err != nil {
		return fmt.Errorf("could not marshal request : %w", err)
	}

	// buffered so the pool never blocks on a caller that gave up waiting
	netChan := make(chan net.Conn, 1)
	select {
	case t.connPool.chanConnGet <- netChan:
	case <-t.connPool.done:
		return errDead
	case <-ctx.Done():
		return ctx.Err()
	}

	var conn net.Conn
	select {
	case conn = <-netChan:
	case <-ctx.Done():
		// the pool has already registered our request; hand back the
		// connection it eventually assigns so it is not leaked as busy.
		go func() {
			if c := <-netChan; c != nil {
				t.connPool.put(connReturn{conn: c})
			}
		}()

		return ctx.Err()
	}

	if conn == nil {
		return errors.New("could not get a connection")
	}

	// honor the context deadline and abort blocking I/O on cancellation
	if deadline, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(deadline)
	}

	stop := context.AfterFunc(ctx, func() {
		_ = conn.SetDeadline(time.Unix(1, 0))
	})

	returnConn := func(err error) {
		if !stop() && err == nil {
			// the cancel func fired: the connection's deadline is poisoned
			// and the stream state is unknown, so let the pool discard it
			err = context.Cause(ctx)
		}

		if err == nil {
			_ = conn.SetDeadline(time.Time{})
		}

		t.connPool.put(connReturn{
			conn: conn,
			err:  err,
		})
	}

	// prefer the context error when the I/O failure was caused by it
	ctxErr := func(err error) error {
		if cerr := ctx.Err(); cerr != nil {
			return cerr
		}

		// the conn deadline mirrors ctx.Deadline() and may fire a moment
		// before the context's own timer marks it done
		if errors.Is(err, os.ErrDeadlineExceeded) {
			if deadline, ok := ctx.Deadline(); ok && !time.Now().Before(deadline) {
				return context.DeadlineExceeded
			}
		}

		return err
	}

	// write header result will be like handler:2{}
	jsonBytes = append(fmt.Appendf(nil, "%s:%d", route, len(jsonBytes)), jsonBytes...)

	// send request
	var (
		written = 0
		l       = len(jsonBytes)
	)
	for written < l {
		n, err := conn.Write(jsonBytes[written:])
		if err != nil {
			returnConn(err)
			return fmt.Errorf("failed to send request: %w", ctxErr(err))
		}

		written += n
	}

	// read response
	var (
		responseBytes  = []byte{}
		buf            = make([]byte, 4096)
		responseLength = 0
	)
	for {
		n, err := conn.Read(buf)
		if err != nil && !errors.Is(err, io.EOF) {
			returnConn(err)
			return fmt.Errorf("an error occurred while reading the response: %w", ctxErr(err))
		}

		if n == 0 {
			break
		}

		responseBytes = append(responseBytes, buf[0:n]...)
		if responseLength == 0 {
			for index, byte := range responseBytes {
				if byte == 123 {
					// opening bracket
					responseLength, err = strconv.Atoi(string(responseBytes[0:index]))
					if err != nil {
						returnConn(err)
						return errors.New("could not read response length: " + err.Error())
					}

					responseBytes = responseBytes[index:]

					break
				}
			}
		}

		if responseLength > 0 && len(responseBytes) == responseLength {
			break
		}
	}

	// unmarshal response
	errResponse := json.Unmarshal(responseBytes, response)
	if errResponse != nil {
		// is it an error ?
		var (
			remoteErr        = responses.Error{}
			remoteErrJSONErr = json.Unmarshal(responseBytes, &remoteErr)
		)
		if remoteErrJSONErr == nil {
			returnConn(remoteErrJSONErr)
			return remoteErr
		}

		returnConn(errResponse)

		return fmt.Errorf("could not unmarshal response : %w %q", remoteErrJSONErr, string(responseBytes))
	}

	returnConn(nil)

	return nil
}

func (t *SocketTransport) Close() {
	t.connPool.drain()
}
