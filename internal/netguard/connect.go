package netguard

import (
	"bufio"
	"bytes"
	"context"
	"crypto/tls"
	"encoding/base64"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"time"
)

// maxConnectHeader bounds the answer of an HTTP proxy.
const maxConnectHeader = 16 << 10

// connectDialer has an HTTP proxy make connections, with the method CONNECT.
type connectDialer struct {
	plain   *net.Dialer
	address string      // host:port of the proxy
	tls     *tls.Config // nil if the proxy is spoken to without TLS
	auth    string      // the value of Proxy-Authorization, or empty
}

func newConnectDialer(p Proxy, plain *net.Dialer, config *tls.Config) (*connectDialer, error) {
	d := &connectDialer{plain: plain, address: p.Address}
	if p.Scheme == "https" {
		host, _, err := net.SplitHostPort(p.Address)
		if err != nil {
			return nil, err
		}
		d.tls = config.Clone()
		d.tls.ServerName = host
		d.tls.NextProtos = []string{"http/1.1"}
	}
	if p.Username != "" {
		d.auth = "Basic " + base64.StdEncoding.EncodeToString([]byte(p.Username+":"+p.Password))
	}
	return d, nil
}

// DialContext returns a connection to an address that the proxy has made.
func (d *connectDialer) DialContext(ctx context.Context, network, address string) (net.Conn, error) {
	conn, err := d.plain.DialContext(ctx, network, d.address)
	if err != nil {
		return nil, err
	}
	// Reading and writing know nothing of the context.
	stop := context.AfterFunc(ctx, func() { _ = conn.SetDeadline(time.Unix(1, 0)) })
	through, err := d.connect(ctx, conn, address)
	if !stop() && err == nil {
		err = ctx.Err()
	}
	if err != nil {
		_ = conn.Close()
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, err
	}
	return through, nil
}

func (d *connectDialer) connect(ctx context.Context, conn net.Conn, address string) (net.Conn, error) {
	if d.tls != nil {
		secure := tls.Client(conn, d.tls)
		if err := secure.HandshakeContext(ctx); err != nil {
			return nil, err
		}
		conn = secure
	}
	req := &http.Request{Method: http.MethodConnect, URL: &url.URL{Opaque: address}, Host: address, Header: http.Header{}}
	// Otherwise Go names itself.
	req.Header.Set("User-Agent", "")
	if d.auth != "" {
		req.Header.Set("Proxy-Authorization", d.auth)
	}
	if err := req.Write(conn); err != nil {
		return nil, err
	}
	answer := bufio.NewReader(io.LimitReader(conn, maxConnectHeader))
	// The body of a refusal goes with the connection, and after a success
	// there is none.
	resp, err := http.ReadResponse(answer, req) //nolint:bodyclose // see above
	if err != nil {
		return nil, fmt.Errorf("its answer: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return nil, fmt.Errorf("it refused with status %d %s", resp.StatusCode, http.StatusText(resp.StatusCode))
	}
	// The server may have spoken already.
	if n := answer.Buffered(); n > 0 {
		early, err := answer.Peek(n)
		if err != nil {
			return nil, err
		}
		return &begunConn{Conn: conn, rest: io.MultiReader(bytes.NewReader(early), conn)}, nil
	}
	return conn, nil
}

// begunConn is a connection of which something was read already.
type begunConn struct {
	net.Conn
	rest io.Reader
}

func (c *begunConn) Read(p []byte) (int, error) { return c.rest.Read(p) }
