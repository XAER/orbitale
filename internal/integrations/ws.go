package integrations

import (
	"bufio"
	"context"
	"crypto/rand"
	"crypto/sha1" //nolint:gosec // required by RFC 6455 for the handshake, not for security
	"crypto/tls"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"
)

// WSConn is a minimal WebSocket connection (RFC 6455): text messages, ping
// replies and close, which is all that JSON-RPC style APIs such as TrueNAS
// and Home Assistant need. It is not safe for concurrent reads.
type WSConn struct {
	conn   net.Conn
	r      *bufio.Reader
	client bool // clients mask what they send
	wmu    sync.Mutex
}

const wsGUID = "258EAFA5-E914-47DA-95CA-C5AB0DC85B11"

// maxWSMessage bounds one message; TrueNAS answers for many disks stay far
// below it.
const maxWSMessage = 32 << 20

// DialWS opens a WebSocket to path on the API's base URL with the same TLS
// policy (trusted CAs, pinned certificate) as its HTTP requests.
func (a *API) DialWS(ctx context.Context, path string) (*WSConn, error) {
	d := &net.Dialer{Timeout: 5 * time.Second}
	conn, err := d.DialContext(ctx, "tcp", a.Addr)
	if err != nil {
		return nil, err
	}
	if dl, ok := ctx.Deadline(); ok {
		conn.SetDeadline(dl) //nolint:errcheck
	}
	if a.Base.Scheme == "https" {
		var cfg *tls.Config
		if tr, ok := a.HTTP.Transport.(*http.Transport); ok && tr.TLSClientConfig != nil {
			cfg = tr.TLSClientConfig.Clone()
		} else {
			cfg = &tls.Config{MinVersion: tls.VersionTLS12}
		}
		cfg.ServerName = a.Base.Hostname()
		cfg.NextProtos = []string{"http/1.1"}
		tc := tls.Client(conn, cfg)
		if err := tc.HandshakeContext(ctx); err != nil {
			conn.Close()
			return nil, ClassifyTLSError(err, a.Addr)
		}
		conn = tc
	}
	keyRaw := make([]byte, 16)
	rand.Read(keyRaw) //nolint:errcheck // never fails
	key := base64.StdEncoding.EncodeToString(keyRaw)
	p, query, _ := strings.Cut(path, "?")
	target := strings.TrimRight(a.Base.Path, "/") + p
	if query != "" {
		target += "?" + query
	}
	var req strings.Builder
	fmt.Fprintf(&req, "GET %s HTTP/1.1\r\nHost: %s\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Key: %s\r\nSec-WebSocket-Version: 13\r\n", target, a.Base.Host, key)
	for k, vs := range a.Header {
		for _, v := range vs {
			fmt.Fprintf(&req, "%s: %s\r\n", k, v)
		}
	}
	req.WriteString("\r\n")
	if _, err := io.WriteString(conn, req.String()); err != nil {
		conn.Close()
		return nil, err
	}
	br := bufio.NewReader(conn)
	resp, err := http.ReadResponse(br, nil)
	if err != nil {
		conn.Close()
		return nil, fmt.Errorf("websocket handshake: %w", err)
	}
	if resp.StatusCode != http.StatusSwitchingProtocols {
		conn.Close()
		return nil, &HTTPError{Status: resp.StatusCode, Path: p}
	}
	if resp.Header.Get("Sec-WebSocket-Accept") != acceptKey(key) {
		conn.Close()
		return nil, errors.New("websocket handshake: wrong accept key")
	}
	conn.SetDeadline(time.Time{}) //nolint:errcheck
	return &WSConn{conn: conn, r: br, client: true}, nil
}

// AcceptWS upgrades a server request, for fake servers in tests.
func AcceptWS(w http.ResponseWriter, r *http.Request) (*WSConn, error) {
	key := r.Header.Get("Sec-WebSocket-Key")
	if !strings.EqualFold(r.Header.Get("Upgrade"), "websocket") || key == "" {
		http.Error(w, "websocket only", http.StatusBadRequest)
		return nil, errors.New("not a websocket request")
	}
	hj, ok := w.(http.Hijacker)
	if !ok {
		return nil, errors.New("cannot hijack")
	}
	conn, rw, err := hj.Hijack()
	if err != nil {
		return nil, err
	}
	fmt.Fprintf(rw, "HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Accept: %s\r\n\r\n", acceptKey(key))
	if err := rw.Flush(); err != nil {
		conn.Close()
		return nil, err
	}
	return &WSConn{conn: conn, r: rw.Reader}, nil
}

func acceptKey(key string) string {
	h := sha1.Sum([]byte(key + wsGUID)) //nolint:gosec
	return base64.StdEncoding.EncodeToString(h[:])
}

// SetDeadline bounds the next reads and writes.
func (c *WSConn) SetDeadline(t time.Time) error { return c.conn.SetDeadline(t) }

// Close ends the connection, telling the peer first when possible.
func (c *WSConn) Close() error {
	c.writeFrame(0x8, []byte{0x03, 0xe8}) //nolint:errcheck // 1000: normal closure
	return c.conn.Close()
}

// WriteText sends one text message.
func (c *WSConn) WriteText(p []byte) error { return c.writeFrame(0x1, p) }

func (c *WSConn) writeFrame(op byte, p []byte) error {
	c.wmu.Lock()
	defer c.wmu.Unlock()
	hdr := make([]byte, 0, 14)
	hdr = append(hdr, 0x80|op)
	var maskBit byte
	if c.client {
		maskBit = 0x80
	}
	switch n := len(p); {
	case n < 126:
		hdr = append(hdr, maskBit|byte(n))
	case n <= 0xffff:
		hdr = append(hdr, maskBit|126)
		hdr = binary.BigEndian.AppendUint16(hdr, uint16(n))
	default:
		hdr = append(hdr, maskBit|127)
		hdr = binary.BigEndian.AppendUint64(hdr, uint64(n))
	}
	payload := p
	if c.client {
		var mask [4]byte
		rand.Read(mask[:]) //nolint:errcheck
		hdr = append(hdr, mask[:]...)
		payload = make([]byte, len(p))
		for i := range p {
			payload[i] = p[i] ^ mask[i%4]
		}
	}
	if _, err := c.conn.Write(append(hdr, payload...)); err != nil {
		return err
	}
	return nil
}

// ErrWSClosed is returned when the peer closes the connection.
var ErrWSClosed = errors.New("websocket closed by the server")

// ReadMessage returns the next text or binary message, answering pings on
// the way.
func (c *WSConn) ReadMessage() ([]byte, error) {
	var msg []byte
	for {
		var h [2]byte
		if _, err := io.ReadFull(c.r, h[:]); err != nil {
			return nil, err
		}
		fin, op := h[0]&0x80 != 0, h[0]&0x0f
		masked := h[1]&0x80 != 0
		n := uint64(h[1] & 0x7f)
		switch n {
		case 126:
			var b [2]byte
			if _, err := io.ReadFull(c.r, b[:]); err != nil {
				return nil, err
			}
			n = uint64(binary.BigEndian.Uint16(b[:]))
		case 127:
			var b [8]byte
			if _, err := io.ReadFull(c.r, b[:]); err != nil {
				return nil, err
			}
			n = binary.BigEndian.Uint64(b[:])
		}
		if n > maxWSMessage || uint64(len(msg))+n > maxWSMessage {
			return nil, fmt.Errorf("websocket message larger than %d bytes", maxWSMessage)
		}
		var mask [4]byte
		if masked {
			if _, err := io.ReadFull(c.r, mask[:]); err != nil {
				return nil, err
			}
		}
		p := make([]byte, n)
		if _, err := io.ReadFull(c.r, p); err != nil {
			return nil, err
		}
		if masked {
			for i := range p {
				p[i] ^= mask[i%4]
			}
		}
		switch op {
		case 0x8:
			return nil, ErrWSClosed
		case 0x9:
			if err := c.writeFrame(0xA, p); err != nil {
				return nil, err
			}
			continue
		case 0xA:
			continue
		}
		msg = append(msg, p...)
		if fin {
			return msg, nil
		}
	}
}
