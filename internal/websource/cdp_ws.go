package websource

import (
	"bufio"
	"crypto/rand"
	"crypto/sha1"
	"encoding/base64"
	"encoding/binary"
	"fmt"
	"io"
	"net"
	"net/url"
	"strings"
	"sync"
	"time"
)

// minimalWSConn implements a clean, Zero-CGO, zero-dependency RFC 6455 text WebSocket client
// dedicated to loopback Chrome/Edge DevTools Protocol (CDP) JSON-RPC frames.
type minimalWSConn struct {
	mu   sync.Mutex
	conn net.Conn
	br   *bufio.Reader
}

func dialMinimalWS(rawURL string, timeout time.Duration) (*minimalWSConn, error) {
	u, err := url.Parse(rawURL)
	if err != nil {
		return nil, err
	}
	host := u.Host
	if !strings.Contains(host, ":") {
		host += ":80"
	}
	conn, err := net.DialTimeout("tcp", host, timeout)
	if err != nil {
		return nil, err
	}
	_ = conn.SetDeadline(time.Now().Add(timeout))

	var keyBytes [16]byte
	_, _ = rand.Read(keyBytes[:])
	secKey := base64.StdEncoding.EncodeToString(keyBytes[:])

	path := u.RequestURI()
	if path == "" {
		path = "/"
	}
	req := fmt.Sprintf("GET %s HTTP/1.1\r\nHost: %s\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Key: %s\r\nSec-WebSocket-Version: 13\r\n\r\n",
		path, u.Host, secKey)
	if _, err := conn.Write([]byte(req)); err != nil {
		_ = conn.Close()
		return nil, err
	}

	br := bufio.NewReaderSize(conn, 256*1024)
	statusLine, err := br.ReadString('\n')
	if err != nil || !strings.Contains(statusLine, "101") {
		_ = conn.Close()
		return nil, fmt.Errorf("websocket handshake failed: %q (%v)", strings.TrimSpace(statusLine), err)
	}
	expectedAccept := computeWSAccept(secKey)
	gotAccept := ""
	for {
		line, err := br.ReadString('\n')
		if err != nil {
			_ = conn.Close()
			return nil, err
		}
		line = strings.TrimSpace(line)
		if line == "" {
			break
		}
		if strings.HasPrefix(strings.ToLower(line), "sec-websocket-accept:") {
			gotAccept = strings.TrimSpace(line[len("sec-websocket-accept:"):])
		}
	}
	if gotAccept != "" && gotAccept != expectedAccept {
		_ = conn.Close()
		return nil, fmt.Errorf("websocket accept mismatch")
	}
	_ = conn.SetDeadline(time.Time{})
	return &minimalWSConn{conn: conn, br: br}, nil
}

func computeWSAccept(key string) string {
	h := sha1.Sum([]byte(key + "258EAFA5-E914-47DA-95CA-C5AB0DC85B11"))
	return base64.StdEncoding.EncodeToString(h[:])
}

func (c *minimalWSConn) Close() error {
	if c == nil || c.conn == nil {
		return nil
	}
	return c.conn.Close()
}

func (c *minimalWSConn) WriteText(payload []byte) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	var mask [4]byte
	_, _ = rand.Read(mask[:])

	header := make([]byte, 0, 14)
	header = append(header, 0x81) // FIN + text frame
	n := len(payload)
	switch {
	case n < 126:
		header = append(header, 0x80|byte(n))
	case n <= 65535:
		header = append(header, 0x80|126, byte(n>>8), byte(n))
	default:
		var lenBuf [8]byte
		binary.BigEndian.PutUint64(lenBuf[:], uint64(n))
		header = append(header, 0x80|127)
		header = append(header, lenBuf[:]...)
	}
	header = append(header, mask[:]...)

	masked := make([]byte, n)
	for i := 0; i < n; i++ {
		masked[i] = payload[i] ^ mask[i&3]
	}
	if _, err := c.conn.Write(header); err != nil {
		return err
	}
	_, err := c.conn.Write(masked)
	return err
}

func (c *minimalWSConn) ReadText(deadline time.Time) ([]byte, error) {
	_ = c.conn.SetReadDeadline(deadline)
	defer func() { _ = c.conn.SetReadDeadline(time.Time{}) }()

	var msg []byte
	for {
		var hdr [2]byte
		if _, err := io.ReadFull(c.br, hdr[:]); err != nil {
			return nil, err
		}
		fin := (hdr[0] & 0x80) != 0
		opcode := hdr[0] & 0x0F
		masked := (hdr[1] & 0x80) != 0
		plen := uint64(hdr[1] & 0x7F)
		switch plen {
		case 126:
			var ext [2]byte
			if _, err := io.ReadFull(c.br, ext[:]); err != nil {
				return nil, err
			}
			plen = uint64(binary.BigEndian.Uint16(ext[:]))
		case 127:
			var ext [8]byte
			if _, err := io.ReadFull(c.br, ext[:]); err != nil {
				return nil, err
			}
			plen = binary.BigEndian.Uint64(ext[:])
		}
		var maskKey [4]byte
		if masked {
			if _, err := io.ReadFull(c.br, maskKey[:]); err != nil {
				return nil, err
			}
		}
		buf := make([]byte, plen)
		if _, err := io.ReadFull(c.br, buf); err != nil {
			return nil, err
		}
		if masked {
			for i := range buf {
				buf[i] ^= maskKey[i&3]
			}
		}
		switch opcode {
		case 0x8: // close
			return nil, io.EOF
		case 0x9: // ping -> reply pong
			c.writePong(buf)
			continue
		case 0xA: // pong
			continue
		case 0x1, 0x0: // text or continuation
			msg = append(msg, buf...)
			if fin {
				return msg, nil
			}
		}
	}
}

func (c *minimalWSConn) writePong(payload []byte) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(payload) > 125 {
		payload = payload[:125]
	}
	var mask [4]byte
	frame := make([]byte, 0, 6+len(payload))
	frame = append(frame, 0x8A, 0x80|byte(len(payload)))
	frame = append(frame, mask[:]...)
	frame = append(frame, payload...)
	_, _ = c.conn.Write(frame)
}
