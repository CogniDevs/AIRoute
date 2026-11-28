package proxy

import (
	"bufio"
	"encoding/base64"
	"encoding/binary"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"airoute/internal/domain"
)

func TestProxyServer_Connect(t *testing.T) {
	// 1. Setup mock backend server on an arbitrary port
	mockListener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("failed to bind mock listener: %v", err)
	}
	defer mockListener.Close()
	mockPort := mockListener.Addr().(*net.TCPAddr).Port

	go func() {
		for {
			conn, err := mockListener.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				defer c.Close()
				scanner := bufio.NewScanner(c)
				if scanner.Scan() {
					line := scanner.Text()
					if strings.HasPrefix(line, "PING") {
						_, _ = c.Write([]byte("PONG\n"))
					}
				}
			}(conn)
		}
	}()

	// 2. Start proxy server on random available port
	srv := NewServer()
	err = srv.Start("127.0.0.1:0")
	if err != nil {
		t.Fatalf("failed to start proxy server: %v", err)
	}
	defer srv.Stop()

	if !srv.IsRunning() {
		t.Fatal("expected proxy to be running")
	}

	proxyAddr := srv.GetAddr()

	// 3. Configure mock route: gemini.google.com -> 127.0.0.1 (our mock port is contacted)
	srv.UpdateRoutes(map[domain.ServiceTarget]domain.ServiceRoute{
		domain.TargetGemini: {
			Target:  domain.TargetGemini,
			Enabled: true,
			IP:      "127.0.0.1",
		},
	})

	// 4. Dial proxy and send CONNECT gemini.google.com:<mockPort>
	clientConn, err := net.DialTimeout("tcp", proxyAddr, 2*time.Second)
	if err != nil {
		t.Fatalf("failed to connect to proxy: %v", err)
	}
	defer clientConn.Close()

	req := fmt.Sprintf("CONNECT gemini.google.com:%d HTTP/1.1\r\nHost: gemini.google.com:%d\r\n\r\n", mockPort, mockPort)
	if _, err := clientConn.Write([]byte(req)); err != nil {
		t.Fatalf("failed to write CONNECT: %v", err)
	}

	reader := bufio.NewReader(clientConn)
	resp, err := http.ReadResponse(reader, &http.Request{Method: http.MethodConnect})
	if err != nil {
		t.Fatalf("failed to read CONNECT response: %v", err)
	}
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 OK from proxy, got %d", resp.StatusCode)
	}

	// 5. Test payload tunneling
	if _, err := clientConn.Write([]byte("PING\n")); err != nil {
		t.Fatalf("failed to write payload: %v", err)
	}

	reply, err := reader.ReadString('\n')
	if err != nil {
		t.Fatalf("failed to read reply from tunnel: %v", err)
	}
	if strings.TrimSpace(reply) != "PONG" {
		t.Fatalf("expected PONG, got %q", reply)
	}
}

func TestValidateUpstreamProxyURL(t *testing.T) {
	valid := []string{
		"",
		"http://127.0.0.1:8080",
		"https://user:pass@proxy.example.com:8443",
		"socks5://127.0.0.1:1080",
		"socks5h://alice:secret@127.0.0.1:1080",
	}
	for _, raw := range valid {
		if _, err := ValidateUpstreamProxyURL(raw); err != nil {
			t.Errorf("expected %q to be valid, got err: %v", raw, err)
		}
	}

	invalid := []string{
		"ftp://127.0.0.1:21",
		"http://",
		"socks5://:1080",
		"://bad-url",
	}
	for _, raw := range invalid {
		if _, err := ValidateUpstreamProxyURL(raw); err == nil {
			t.Errorf("expected %q to fail validation", raw)
		}
	}
}

func startMockEchoServer(t *testing.T) (string, func()) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("mock echo listen: %v", err)
	}
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func(conn net.Conn) {
				defer conn.Close()
				sc := bufio.NewScanner(conn)
				if sc.Scan() {
					if strings.HasPrefix(sc.Text(), "PING") {
						_, _ = conn.Write([]byte("PONG\n"))
					}
				}
			}(c)
		}
	}()
	return ln.Addr().String(), func() { _ = ln.Close() }
}

func dialAndTestConnect(t *testing.T, proxyAddr, targetHostPort string) {
	t.Helper()
	conn, err := net.DialTimeout("tcp", proxyAddr, 2*time.Second)
	if err != nil {
		t.Fatalf("dial proxy: %v", err)
	}
	defer conn.Close()

	req := fmt.Sprintf("CONNECT %s HTTP/1.1\r\nHost: %s\r\n\r\n", targetHostPort, targetHostPort)
	if _, err := conn.Write([]byte(req)); err != nil {
		t.Fatalf("write CONNECT: %v", err)
	}

	br := bufio.NewReader(conn)
	resp, err := http.ReadResponse(br, &http.Request{Method: http.MethodConnect})
	if err != nil {
		t.Fatalf("read CONNECT response: %v", err)
	}
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 OK, got %d", resp.StatusCode)
	}

	if _, err := conn.Write([]byte("PING\n")); err != nil {
		t.Fatalf("write PING: %v", err)
	}
	line, err := br.ReadString('\n')
	if err != nil {
		t.Fatalf("read PONG: %v", err)
	}
	if strings.TrimSpace(line) != "PONG" {
		t.Fatalf("expected PONG, got %q", line)
	}
}

func TestProxyServer_HTTPUpstreamWithAuth(t *testing.T) {
	backendAddr, stopBackend := startMockEchoServer(t)
	defer stopBackend()

	wantAuth := "Basic " + base64.StdEncoding.EncodeToString([]byte("alice:secret"))
	var seenAuth string

	upstreamSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodConnect {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		seenAuth = r.Header.Get("Proxy-Authorization")
		if seenAuth != wantAuth {
			http.Error(w, "proxy auth required", http.StatusProxyAuthRequired)
			return
		}
		targetConn, err := net.DialTimeout("tcp", backendAddr, 2*time.Second)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadGateway)
			return
		}
		hj, ok := w.(http.Hijacker)
		if !ok {
			targetConn.Close()
			http.Error(w, "no hijack", http.StatusInternalServerError)
			return
		}
		clientConn, _, err := hj.Hijack()
		if err != nil {
			targetConn.Close()
			return
		}
		_, _ = clientConn.Write([]byte("HTTP/1.1 200 Connection Established\r\n\r\n"))
		go func() {
			defer targetConn.Close()
			defer clientConn.Close()
			_, _ = io.Copy(targetConn, clientConn)
		}()
		go func() {
			defer targetConn.Close()
			defer clientConn.Close()
			_, _ = io.Copy(clientConn, targetConn)
		}()
	}))
	defer upstreamSrv.Close()

	upstreamURL := strings.Replace(upstreamSrv.URL, "http://", "http://alice:secret@", 1)

	srv := NewServer()
	if err := srv.SetUpstreamProxy(upstreamURL); err != nil {
		t.Fatalf("SetUpstreamProxy failed: %v", err)
	}
	if err := srv.Start("127.0.0.1:0"); err != nil {
		t.Fatalf("Start failed: %v", err)
	}
	defer srv.Stop()

	dialAndTestConnect(t, srv.GetAddr(), "chatgpt.com:443")
	if seenAuth != wantAuth {
		t.Fatalf("expected upstream auth %q, got %q", wantAuth, seenAuth)
	}
}

func TestProxyServer_SOCKS5UpstreamWithAuth(t *testing.T) {
	backendAddr, stopBackend := startMockEchoServer(t)
	defer stopBackend()

	socksLn, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("socks listen: %v", err)
	}
	defer socksLn.Close()

	var authed bool
	go func() {
		for {
			c, err := socksLn.Accept()
			if err != nil {
				return
			}
			go func(conn net.Conn) {
				defer conn.Close()
				// 1. Greeting: VER(1) NMETHODS(1) METHODS(N)
				hdr := make([]byte, 2)
				if _, err := io.ReadFull(conn, hdr); err != nil {
					return
				}
				methods := make([]byte, hdr[1])
				if _, err := io.ReadFull(conn, methods); err != nil {
					return
				}
				// Require username/password auth (0x02)
				_, _ = conn.Write([]byte{0x05, 0x02})

				// 2. RFC 1929 auth: VER(1) ULEN(1) UNAME PLEN(1) PASSWD
				authHdr := make([]byte, 2)
				if _, err := io.ReadFull(conn, authHdr); err != nil {
					return
				}
				u := make([]byte, authHdr[1])
				if _, err := io.ReadFull(conn, u); err != nil {
					return
				}
				pLen := make([]byte, 1)
				if _, err := io.ReadFull(conn, pLen); err != nil {
					return
				}
				p := make([]byte, pLen[0])
				if _, err := io.ReadFull(conn, p); err != nil {
					return
				}
				if string(u) != "bob" || string(p) != "pw123" {
					_, _ = conn.Write([]byte{0x01, 0x01})
					return
				}
				authed = true
				_, _ = conn.Write([]byte{0x01, 0x00})

				// 3. Request: VER(1) CMD(1) RSV(1) ATYP(1)
				req := make([]byte, 4)
				if _, err := io.ReadFull(conn, req); err != nil {
					return
				}
				switch req[3] {
				case 0x01:
					_, _ = io.ReadFull(conn, make([]byte, 4))
				case 0x03:
					dLen := make([]byte, 1)
					_, _ = io.ReadFull(conn, dLen)
					_, _ = io.ReadFull(conn, make([]byte, dLen[0]))
				case 0x04:
					_, _ = io.ReadFull(conn, make([]byte, 16))
				}
				portBuf := make([]byte, 2)
				_, _ = io.ReadFull(conn, portBuf)
				_ = binary.BigEndian.Uint16(portBuf)

				targetConn, err := net.DialTimeout("tcp", backendAddr, 2*time.Second)
				if err != nil {
					_, _ = conn.Write([]byte{0x05, 0x05, 0x00, 0x01, 0, 0, 0, 0, 0, 0})
					return
				}
				defer targetConn.Close()
				_, _ = conn.Write([]byte{0x05, 0x00, 0x00, 0x01, 127, 0, 0, 1, 0, 0})

				go func() {
					_, _ = io.Copy(targetConn, conn)
				}()
				_, _ = io.Copy(conn, targetConn)
			}(c)
		}
	}()

	srv := NewServer()
	if err := srv.SetUpstreamProxy("socks5://bob:pw123@" + socksLn.Addr().String()); err != nil {
		t.Fatalf("SetUpstreamProxy failed: %v", err)
	}
	if err := srv.Start("127.0.0.1:0"); err != nil {
		t.Fatalf("Start failed: %v", err)
	}
	defer srv.Stop()

	dialAndTestConnect(t, srv.GetAddr(), "claude.ai:443")
	if !authed {
		t.Fatal("expected SOCKS5 auth to be verified")
	}
}

func TestProxyServer_ResolveDialPlanPrecedence(t *testing.T) {
	srv := NewServer()
	if err := srv.SetUpstreamProxy("socks5://127.0.0.1:1080"); err != nil {
		t.Fatalf("SetUpstreamProxy failed: %v", err)
	}
	srv.UpdateRoutes(map[domain.ServiceTarget]domain.ServiceRoute{
		domain.TargetGemini: {
			Target:        domain.TargetGemini,
			Enabled:       true,
			IP:            "1.2.3.4",
			UpstreamProxy: "http://127.0.0.1:9090",
		},
		domain.TargetClaude: {
			Target:  domain.TargetClaude,
			Enabled: true,
			IP:      "5.6.7.8",
		},
	})

	// Per-route upstream overrides both routed IP and global fallback.
	ip, up := srv.resolveDialPlan("gemini.google.com")
	if ip != "" || up != "http://127.0.0.1:9090" {
		t.Fatalf("gemini: got ip=%q up=%q, want ip=\"\" up=\"http://127.0.0.1:9090\"", ip, up)
	}

	// Routed IP overrides global fallback.
	ip, up = srv.resolveDialPlan("claude.ai")
	if ip != "5.6.7.8" || up != "" {
		t.Fatalf("claude: got ip=%q up=%q, want ip=\"5.6.7.8\" up=\"\"", ip, up)
	}

	// Unrouted AI domain uses global fallback upstream.
	ip, up = srv.resolveDialPlan("chatgpt.com")
	if ip != "" || up != "socks5://127.0.0.1:1080" {
		t.Fatalf("chatgpt: got ip=%q up=%q, want fallback upstream", ip, up)
	}

	// Domestic passthrough domain never uses upstream or routed IP.
	ip, up = srv.resolveDialPlan("yandex.ru")
	if ip != "" || up != "" {
		t.Fatalf("yandex.ru: expected empty dial plan, got ip=%q up=%q", ip, up)
	}
}
