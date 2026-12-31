package live

import (
	"bufio"
	"crypto/rand"
	"crypto/sha1"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/url"
	"strings"
	"sync"
	"time"
)

// OBSClient is a Zero-CGO, zero-dependency OBS WebSocket v5 client supporting
// authentication, live scene switching, and Stinger CutPoint scene transitions.
type OBSClient struct {
	mu        sync.Mutex
	conn      net.Conn
	br        *bufio.Reader
	connected bool
	url       string
	reqSeq    int
}

// NewOBSClient creates an unconnected OBS WebSocket v5 client.
func NewOBSClient() *OBSClient {
	return &OBSClient{}
}

// Connected reports whether the OBS WebSocket session is identified and active.
func (c *OBSClient) Connected() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.connected
}

// ComputeOBSAuth computes the OBS WebSocket v5 SHA256 challenge-response authentication string.
func ComputeOBSAuth(password, salt, challenge string) string {
	secretHash := sha256.Sum256([]byte(password + salt))
	base64Secret := base64.StdEncoding.EncodeToString(secretHash[:])
	authHash := sha256.Sum256([]byte(base64Secret + challenge))
	return base64.StdEncoding.EncodeToString(authHash[:])
}

// Connect connects and identifies with an OBS WebSocket v5 server (e.g. "ws://127.0.0.1:4455").
func (c *OBSClient) Connect(wsURL, password string, timeout time.Duration) error {
	if timeout <= 0 {
		timeout = 4 * time.Second
	}
	u, err := url.Parse(wsURL)
	if err != nil {
		return err
	}
	host := u.Host
	if !strings.Contains(host, ":") {
		host += ":4455"
	}
	conn, err := net.DialTimeout("tcp", host, timeout)
	if err != nil {
		return fmt.Errorf("obs connect %s: %w", host, err)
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
		return err
	}
	br := bufio.NewReaderSize(conn, 64*1024)
	status, err := br.ReadString('\n')
	if err != nil || !strings.Contains(status, "101") {
		_ = conn.Close()
		return fmt.Errorf("obs websocket upgrade failed: %q (%v)", strings.TrimSpace(status), err)
	}
	expAccept := computeObsWSAccept(secKey)
	for {
		line, rerr := br.ReadString('\n')
		if rerr != nil {
			_ = conn.Close()
			return rerr
		}
		line = strings.TrimSpace(line)
		if line == "" {
			break
		}
		if strings.HasPrefix(strings.ToLower(line), "sec-websocket-accept:") {
			got := strings.TrimSpace(line[len("sec-websocket-accept:"):])
			if got != expAccept {
				_ = conn.Close()
				return fmt.Errorf("obs websocket accept mismatch")
			}
		}
	}

	c.mu.Lock()
	c.closeLocked()
	c.conn = conn
	c.br = br
	c.url = wsURL
	defer func() {
		if !c.connected {
			c.closeLocked()
		}
		c.mu.Unlock()
	}()

	// Expect Op 0 (Hello)
	helloRaw, err := c.readFrameLocked(time.Now().Add(timeout))
	if err != nil {
		return fmt.Errorf("obs read hello: %w", err)
	}
	var hello struct {
		Op int `json:"op"`
		D  struct {
			RPCVersion     int `json:"rpcVersion"`
			Authentication *struct {
				Challenge string `json:"challenge"`
				Salt      string `json:"salt"`
			} `json:"authentication"`
		} `json:"d"`
	}
	if err := json.Unmarshal(helloRaw, &hello); err != nil || hello.Op != 0 {
		return fmt.Errorf("obs expected Hello op=0, got %q", string(helloRaw))
	}

	// Send Op 1 (Identify)
	idData := map[string]any{"rpcVersion": 1}
	if hello.D.Authentication != nil && hello.D.Authentication.Challenge != "" {
		idData["authentication"] = ComputeOBSAuth(password, hello.D.Authentication.Salt, hello.D.Authentication.Challenge)
	}
	if err := c.writeJSONLocked(map[string]any{"op": 1, "d": idData}); err != nil {
		return err
	}

	// Expect Op 2 (Identified)
	identRaw, err := c.readFrameLocked(time.Now().Add(timeout))
	if err != nil {
		return fmt.Errorf("obs read identified: %w", err)
	}
	var ident struct {
		Op int `json:"op"`
	}
	if err := json.Unmarshal(identRaw, &ident); err != nil || ident.Op != 2 {
		return fmt.Errorf("obs identify rejected: %s", string(identRaw))
	}

	_ = conn.SetDeadline(time.Time{})
	c.connected = true
	return nil
}

// SetCurrentProgramScene triggers an immediate OBS program scene switch (e.g. at Stinger CutPoint).
func (c *OBSClient) SetCurrentProgramScene(sceneName string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.connected || c.conn == nil {
		return fmt.Errorf("obs client not connected")
	}
	c.reqSeq++
	reqID := fmt.Sprintf("pvv-%d", c.reqSeq)
	return c.writeJSONLocked(map[string]any{
		"op": 6,
		"d": map[string]any{
			"requestType": "SetCurrentProgramScene",
			"requestId":   reqID,
			"requestData": map[string]any{"sceneName": sceneName},
		},
	})
}

// Close closes the OBS WebSocket connection cleanly.
func (c *OBSClient) Close() {
	c.mu.Lock()
	c.closeLocked()
	c.mu.Unlock()
}

func (c *OBSClient) closeLocked() {
	c.connected = false
	if c.conn != nil {
		_ = c.conn.Close()
		c.conn = nil
	}
	c.br = nil
}

func computeObsWSAccept(key string) string {
	h := sha1.Sum([]byte(key + "258EAFA5-E914-47DA-95CA-C5AB0DC85B11"))
	return base64.StdEncoding.EncodeToString(h[:])
}

func (c *OBSClient) writeJSONLocked(v any) error {
	payload, err := json.Marshal(v)
	if err != nil {
		return err
	}
	var mask [4]byte
	_, _ = rand.Read(mask[:])
	hdr := make([]byte, 0, 14)
	hdr = append(hdr, 0x81)
	n := len(payload)
	switch {
	case n < 126:
		hdr = append(hdr, 0x80|byte(n))
	case n <= 65535:
		hdr = append(hdr, 0x80|126, byte(n>>8), byte(n))
	default:
		var b [8]byte
		binary.BigEndian.PutUint64(b[:], uint64(n))
		hdr = append(hdr, 0x80|127)
		hdr = append(hdr, b[:]...)
	}
	hdr = append(hdr, mask[:]...)
	masked := make([]byte, n)
	for i := 0; i < n; i++ {
		masked[i] = payload[i] ^ mask[i&3]
	}
	if _, err := c.conn.Write(hdr); err != nil {
		return err
	}
	_, err = c.conn.Write(masked)
	return err
}

func (c *OBSClient) readFrameLocked(deadline time.Time) ([]byte, error) {
	_ = c.conn.SetReadDeadline(deadline)
	defer func() { _ = c.conn.SetReadDeadline(time.Time{}) }()
	var hdr [2]byte
	if _, err := io.ReadFull(c.br, hdr[:]); err != nil {
		return nil, err
	}
	opcode := hdr[0] & 0x0F
	masked := (hdr[1] & 0x80) != 0
	plen := uint64(hdr[1] & 0x7F)
	switch plen {
	case 126:
		var b [2]byte
		if _, err := io.ReadFull(c.br, b[:]); err != nil {
			return nil, err
		}
		plen = uint64(binary.BigEndian.Uint16(b[:]))
	case 127:
		var b [8]byte
		if _, err := io.ReadFull(c.br, b[:]); err != nil {
			return nil, err
		}
		plen = binary.BigEndian.Uint64(b[:])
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
	if opcode == 0x8 {
		return nil, io.EOF
	}
	return buf, nil
}
