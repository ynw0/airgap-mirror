package common

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"time"
)

const UserAgent = "airgap-mirror/1"

const idleTimeout = 60 * time.Second

type idleConn struct {
	net.Conn
	idle time.Duration
}

func (c *idleConn) Read(b []byte) (int, error) {
	if err := c.Conn.SetReadDeadline(time.Now().Add(c.idle)); err != nil {
		return 0, err
	}
	return c.Conn.Read(b)
}

func (c *idleConn) Write(b []byte) (int, error) {
	if err := c.Conn.SetWriteDeadline(time.Now().Add(c.idle)); err != nil {
		return 0, err
	}
	return c.Conn.Write(b)
}

func dialIPv4(ctx context.Context, network, addr string, connect, idle time.Duration) (net.Conn, error) {
	d := net.Dialer{Timeout: connect, KeepAlive: 30 * time.Second}
	switch network {
	case "tcp", "tcp4", "tcp6":
		c, err := d.DialContext(ctx, "tcp4", addr)
		if err != nil {
			return nil, err
		}
		return &idleConn{Conn: c, idle: idle}, nil
	default:
		return d.DialContext(ctx, network, addr)
	}
}

// NewHTTPClient 供公网 Analyze/Download 使用。国内镜像 IPv6 会长时间挂死后 RST，只走 IPv4；HTTP/2 长传更容易 TLS MAC 失败。
func NewHTTPClient() *http.Client {
	return newHTTPClient(20*time.Second, idleTimeout)
}

// NewHTTPClientWithTimeout 限制连接、响应等待和传输空闲时间。
func NewHTTPClientWithTimeout(timeout time.Duration) *http.Client {
	return newHTTPClient(timeout, timeout)
}

func newHTTPClient(connect, idle time.Duration) *http.Client {
	return &http.Client{
		Transport: &http.Transport{
			Proxy: http.ProxyFromEnvironment,
			DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
				return dialIPv4(ctx, network, addr, connect, idle)
			},
			ForceAttemptHTTP2:     false,
			MaxIdleConns:          32,
			IdleConnTimeout:       90 * time.Second,
			TLSHandshakeTimeout:   connect,
			ResponseHeaderTimeout: idle,
			ExpectContinueTimeout: 1 * time.Second,
		},
	}
}

func Client(c *http.Client) *http.Client {
	if c != nil {
		return c
	}
	return NewHTTPClient()
}

func NewRequest(ctx context.Context, method, rawURL string) (*http.Request, error) {
	req, err := http.NewRequestWithContext(ctx, method, rawURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", UserAgent)
	return req, nil
}

func Do(ctx context.Context, c *http.Client, method, rawURL string, accept string) (*http.Response, error) {
	req, err := NewRequest(ctx, method, rawURL)
	if err != nil {
		return nil, err
	}
	if accept != "" {
		req.Header.Set("Accept", accept)
	}
	resp, err := Client(c).Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		defer resp.Body.Close()
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 8<<10))
		return nil, fmt.Errorf("%s %s: http %d: %s", method, rawURL, resp.StatusCode, strings.TrimSpace(string(body)))
	}
	return resp, nil
}

func ReadAllSHA256(r io.Reader, max int64) ([]byte, string, error) {
	h := sha256.New()
	var reader io.Reader = r
	if max > 0 {
		reader = io.LimitReader(r, max+1)
	}
	body, err := io.ReadAll(io.TeeReader(reader, h))
	if err != nil {
		return nil, "", err
	}
	if max > 0 && int64(len(body)) > max {
		return nil, "", fmt.Errorf("response exceeds %d bytes", max)
	}
	return body, hex.EncodeToString(h.Sum(nil)), nil
}
