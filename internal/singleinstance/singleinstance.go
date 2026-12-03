package singleinstance

import (
	"bufio"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const (
	showCommand    = "SHOW"
	okResponse     = "OK"
	maxIPCLineSize = 256
)

var (
	// ErrAlreadyRunning indicates another instance holds the lock, even if IPC signaling failed.
	ErrAlreadyRunning = errors.New("another instance is already running")
	errLocked         = errors.New("instance lock already held")
)

// Instance represents an acquired single-instance lock and its local IPC listener.
type Instance struct {
	lockFile  *os.File
	addrPath  string
	token     string
	ln        net.Listener
	onShow    func()
	closeOnce sync.Once
	done      chan struct{}
}

// Acquire attempts to acquire the global single-instance lock for appID.
// If another instance already holds the lock, Acquire signals it to show its
// window and returns (nil, false, err).
func Acquire(appID string, onShow func()) (*Instance, bool, error) {
	return AcquireInDir(defaultLockDir(), appID, onShow)
}

// AcquireInDir attempts to acquire a single-instance lock inside dir.
// It is primarily useful for tests that need an isolated directory.
func AcquireInDir(dir, appID string, onShow func()) (*Instance, bool, error) {
	cleanID := sanitizeID(appID)
	if cleanID == "" {
		return nil, false, errors.New("appID must not be empty")
	}

	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, false, fmt.Errorf("create lock dir: %w", err)
	}

	lockPath := filepath.Join(dir, cleanID+".lock")
	addrPath := filepath.Join(dir, cleanID+".addr")

	f, err := os.OpenFile(lockPath, os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, false, fmt.Errorf("open lock file: %w", err)
	}

	if err := tryLockFile(f); err != nil {
		_ = f.Close()
		if errors.Is(err, errLocked) {
			if sigErr := signalRunningInstance(addrPath); sigErr != nil {
				return nil, false, fmt.Errorf("%w: %v", ErrAlreadyRunning, sigErr)
			}
			return nil, false, nil
		}
		return nil, false, fmt.Errorf("lock file: %w", err)
	}

	token, err := generateToken()
	if err != nil {
		_ = unlockFile(f)
		_ = f.Close()
		return nil, false, fmt.Errorf("generate ipc token: %w", err)
	}

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		_ = unlockFile(f)
		_ = f.Close()
		return nil, false, fmt.Errorf("listen ipc: %w", err)
	}

	payload := fmt.Sprintf("%s %s\n", ln.Addr().String(), token)
	if err := os.WriteFile(addrPath, []byte(payload), 0600); err != nil {
		_ = ln.Close()
		_ = unlockFile(f)
		_ = f.Close()
		return nil, false, fmt.Errorf("write ipc addr: %w", err)
	}

	inst := &Instance{
		lockFile: f,
		addrPath: addrPath,
		token:    token,
		ln:       ln,
		onShow:   onShow,
		done:     make(chan struct{}),
	}
	go inst.serve()
	return inst, true, nil
}

// Close stops the IPC listener and releases the single-instance lock.
func (i *Instance) Close() error {
	if i == nil {
		return nil
	}

	var closeErr error
	i.closeOnce.Do(func() {
		if i.ln != nil {
			if err := i.ln.Close(); err != nil && !errors.Is(err, net.ErrClosed) {
				closeErr = err
			}
		}
		if i.done != nil {
			<-i.done
		}
		if i.addrPath != "" {
			if err := os.Remove(i.addrPath); err != nil && !errors.Is(err, os.ErrNotExist) && closeErr == nil {
				closeErr = err
			}
		}
		if i.lockFile != nil {
			if err := unlockFile(i.lockFile); err != nil && closeErr == nil {
				closeErr = err
			}
			if err := i.lockFile.Close(); err != nil && closeErr == nil {
				closeErr = err
			}
		}
	})
	return closeErr
}

func (i *Instance) serve() {
	defer close(i.done)

	for {
		conn, err := i.ln.Accept()
		if err != nil {
			return
		}
		go i.handleConn(conn)
	}
}

func (i *Instance) handleConn(conn net.Conn) {
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(500 * time.Millisecond))

	reader := bufio.NewReader(io.LimitReader(conn, maxIPCLineSize))
	line, err := reader.ReadString('\n')
	if err != nil {
		return
	}

	fields := strings.Fields(line)
	if len(fields) != 2 || fields[0] != showCommand {
		return
	}
	if subtle.ConstantTimeCompare([]byte(fields[1]), []byte(i.token)) != 1 {
		return
	}

	_, _ = conn.Write([]byte(okResponse + "\n"))
	if i.onShow != nil {
		go i.onShow()
	}
}

func signalRunningInstance(addrPath string) error {
	deadline := time.Now().Add(1 * time.Second)
	var lastErr error

	for {
		data, err := os.ReadFile(addrPath)
		if err == nil {
			fields := strings.Fields(string(data))
			if len(fields) == 2 && fields[0] != "" && fields[1] != "" {
				if err := sendShow(fields[0], fields[1]); err == nil {
					return nil
				} else {
					lastErr = err
				}
			} else {
				lastErr = errors.New("invalid or incomplete ipc address file")
			}
		} else {
			lastErr = err
		}

		if time.Now().After(deadline) {
			break
		}
		time.Sleep(25 * time.Millisecond)
	}

	return fmt.Errorf("signal running instance: %w", lastErr)
}

func sendShow(addr, token string) error {
	conn, err := net.DialTimeout("tcp", addr, 500*time.Millisecond)
	if err != nil {
		return err
	}
	defer conn.Close()

	_ = conn.SetDeadline(time.Now().Add(500 * time.Millisecond))
	if _, err := fmt.Fprintf(conn, "%s %s\n", showCommand, token); err != nil {
		return err
	}

	resp, err := bufio.NewReader(io.LimitReader(conn, maxIPCLineSize)).ReadString('\n')
	if err != nil {
		return err
	}
	if strings.TrimSpace(resp) != okResponse {
		return fmt.Errorf("unexpected ipc response: %q", strings.TrimSpace(resp))
	}
	return nil
}

func generateToken() (string, error) {
	buf := make([]byte, 16)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return hex.EncodeToString(buf), nil
}

func defaultLockDir() string {
	if runtimeDir := os.Getenv("XDG_RUNTIME_DIR"); runtimeDir != "" {
		return filepath.Join(runtimeDir, "AIRoute")
	}
	if cacheDir, err := os.UserCacheDir(); err == nil && cacheDir != "" {
		return filepath.Join(cacheDir, "AIRoute")
	}
	return filepath.Join(os.TempDir(), fmt.Sprintf("AIRoute-%d", os.Getuid()))
}

func sanitizeID(id string) string {
	id = strings.TrimSpace(id)
	id = strings.ReplaceAll(id, "/", "_")
	id = strings.ReplaceAll(id, "\\", "_")
	id = strings.ReplaceAll(id, "..", "_")
	return id
}
