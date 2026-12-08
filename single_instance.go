package main

import (
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/wailsapp/wails/v2/pkg/runtime"
)

const lockFileName = "grpc-workbench.lock"

func getLockFilePath() string {
	return filepath.Join(os.TempDir(), lockFileName)
}

// checkAndActivateExisting checks if another instance is already running by reading the lock file
// and trying to connect to the port specified in it. If successful, it sends "show" to activate it
// and returns true, meaning the current instance should exit.
func checkAndActivateExisting() bool {
	lockFile := getLockFilePath()
	data, err := os.ReadFile(lockFile)
	if err != nil {
		return false
	}

	portStr := strings.TrimSpace(string(data))
	port, err := strconv.Atoi(portStr)
	if err != nil {
		return false
	}

	// Try to connect to the port
	addr := fmt.Sprintf("127.0.0.1:%d", port)
	conn, err := net.DialTimeout("tcp", addr, 500*time.Millisecond)
	if err != nil {
		// Connection failed, port is probably dead, cleanup lock file
		_ = os.Remove(lockFile)
		return false
	}
	defer conn.Close()

	// Send show command
	_, _ = conn.Write([]byte("show\n"))
	return true
}

// startSingleInstanceListener starts listening on a free port and writes it to the lock file.
// It returns a listener to be closed on shutdown, or an error.
func (a *App) startSingleInstanceListener() (net.Listener, error) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}

	port := listener.Addr().(*net.TCPAddr).Port
	lockFile := getLockFilePath()
	err = os.WriteFile(lockFile, []byte(strconv.Itoa(port)), 0600)
	if err != nil {
		listener.Close()
		return nil, err
	}

	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return // Listener closed
			}
			go func(c net.Conn) {
				defer c.Close()
				buf := make([]byte, 128)
				n, err := c.Read(buf)
				if err != nil && err != io.EOF {
					return
				}
				cmd := strings.TrimSpace(string(buf[:n]))
				if cmd == "show" {
					// Wait a brief moment if ctx is not set yet
					for i := 0; i < 10; i++ {
						if a.ctx != nil {
							break
						}
						time.Sleep(100 * time.Millisecond)
					}
					if a.wailsReady && a.ctx != nil {
						runtime.WindowShow(a.ctx)
						runtime.WindowUnminimise(a.ctx)
					}
				}
			}(conn)
		}
	}()

	return listener, nil
}
