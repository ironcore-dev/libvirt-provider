// SPDX-FileCopyrightText: Contributors to the IronCore project
// SPDX-License-Identifier: Apache-2.0

package utils

import (
	"context"
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/digitalocean/go-libvirt"
)

func silentLibvirtd(t *testing.T) (socketPath string, accepted <-chan net.Conn) {
	t.Helper()

	dir, err := os.MkdirTemp("", "lv")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })

	socketPath = filepath.Join(dir, "sock")
	ln, err := net.Listen("unix", socketPath)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })

	ch := make(chan net.Conn, 4)
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			t.Cleanup(func() { _ = conn.Close() })
			ch <- conn
		}
	}()
	return socketPath, ch
}

// expectClosedByClient waits until the client closed conn, draining anything it sends.
func expectClosedByClient(t *testing.T, conn net.Conn) {
	t.Helper()
	_ = conn.SetReadDeadline(time.Now().Add(5 * time.Second))
	if _, err := io.Copy(io.Discard, conn); err != nil {
		t.Fatalf("expected client to close the connection, got: %v", err)
	}
}

func TestDialIsCancellable(t *testing.T) {
	socketPath, accepted := silentLibvirtd(t)

	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()

	start := time.Now()
	conn, err := Dial(ctx, socketPath, "", "qemu:///system")
	if err == nil {
		t.Fatal("expected Dial to fail against a libvirtd that never answers")
	}
	if conn != nil {
		t.Fatal("expected no connection on failure")
	}
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("expected context.DeadlineExceeded, got: %v", err)
	}
	if elapsed := time.Since(start); elapsed > 3*time.Second {
		t.Fatalf("Dial returned only after %s, cancellation was not honored", elapsed)
	}

	select {
	case c := <-accepted:
		expectClosedByClient(t, c)
	case <-time.After(5 * time.Second):
		t.Fatal("libvirtd never saw a connection")
	}
}

func TestCloseIsBounded(t *testing.T) {
	socketPath, accepted := silentLibvirtd(t)

	dialer, err := GetDialer(socketPath, "")
	if err != nil {
		t.Fatal(err)
	}
	ad := &abortableDialer{Dialer: dialer}
	lv := libvirt.NewWithDialer(ad)

	// Establish the socket; the ConnectOpen RPC itself never gets an answer.
	connectDone := make(chan error, 1)
	go func() { connectDone <- lv.ConnectToURI(libvirt.QEMUSystem) }()

	var serverConn net.Conn
	select {
	case serverConn = <-accepted:
	case <-time.After(5 * time.Second):
		t.Fatal("libvirtd never saw a connection")
	}

	c := &Conn{Libvirt: lv, dialer: ad}
	start := time.Now()
	if err := c.Close(200 * time.Millisecond); err == nil {
		t.Fatal("expected Close to report the forced close")
	}
	if elapsed := time.Since(start); elapsed > 3*time.Second {
		t.Fatalf("Close returned only after %s, timeout was not honored", elapsed)
	}

	expectClosedByClient(t, serverConn)

	select {
	case <-connectDone:
	case <-time.After(5 * time.Second):
		t.Fatal("pending libvirt call was not interrupted by the forced close")
	}
}
