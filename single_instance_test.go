package main

import (
	"context"
	"net"
	"os"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestSingleInstanceLogic(t *testing.T) {
	// Setup clean environment for the test by using a temporary lock file
	originalTempDir := os.Getenv("TEMP")
	if originalTempDir == "" {
		originalTempDir = os.Getenv("TMP")
	}

	tempDir, err := os.MkdirTemp("", "grpc-workbench-single-instance-test-*")
	if err != nil {
		t.Fatalf("failed to create temp dir: %v", err)
	}
	defer os.RemoveAll(tempDir)

	// Override os.TempDir() behavior by setting TEMP/TMP env vars
	os.Setenv("TEMP", tempDir)
	os.Setenv("TMP", tempDir)
	defer func() {
		os.Setenv("TEMP", originalTempDir)
		os.Setenv("TMP", originalTempDir)
	}()

	// 1. Initially, no lock file exists, checkAndActivateExisting should return false
	lockFile := getLockFilePath()
	if _, err := os.Stat(lockFile); !os.IsNotExist(err) {
		t.Fatalf("expected lock file to not exist initially, but it does")
	}

	if checkAndActivateExisting() {
		t.Errorf("expected checkAndActivateExisting() to return false when no lock file exists")
	}

	// 2. Start the single-instance listener on App
	var showCalled atomic.Bool
	app := &App{
		ctx: context.Background(),
		onShowWindow: func() {
			showCalled.Store(true)
		},
	}

	listener, err := app.startSingleInstanceListener()
	if err != nil {
		t.Fatalf("failed to start single instance listener: %v", err)
	}
	defer listener.Close()

	// Verify lock file exists now and contains the port
	if _, err := os.Stat(lockFile); err != nil {
		t.Fatalf("expected lock file to exist after starting listener: %v", err)
	}

	data, err := os.ReadFile(lockFile)
	if err != nil {
		t.Fatalf("failed to read lock file: %v", err)
	}

	port, err := strconv.Atoi(strings.TrimSpace(string(data)))
	if err != nil {
		t.Fatalf("failed to parse port from lock file: %v", err)
	}

	if port <= 0 {
		t.Errorf("expected valid port, got %d", port)
	}

	// 3. Check again, now checkAndActivateExisting should return true because the port is listening
	activatedChan := make(chan bool, 1)

	// Since we mock runtime.WindowShow, let's test the connection directly first
	addr := net.JoinHostPort("127.0.0.1", strconv.Itoa(port))
	conn, err := net.Dial("tcp", addr)
	if err != nil {
		t.Fatalf("failed to dial listener directly: %v", err)
	}

	_, err = conn.Write([]byte("show\n"))
	if err != nil {
		t.Fatalf("failed to write to listener connection: %v", err)
	}
	conn.Close()

	// Test checkAndActivateExisting directly
	if !checkAndActivateExisting() {
		t.Errorf("expected checkAndActivateExisting() to return true when listener is active")
	}

	// 验证 show 回调被正确触发
	deadline := time.Now().Add(500 * time.Millisecond)
	for !showCalled.Load() && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if !showCalled.Load() {
		t.Errorf("expected onShowWindow callback to be triggered on show command")
	}

	// 4. Test listener cleanup
	listener.Close()
	_ = os.Remove(lockFile)

	// Now it should return false again
	if checkAndActivateExisting() {
		t.Errorf("expected checkAndActivateExisting() to return false after listener is closed")
	}

	activatedChan <- true
}
