// SPDX-FileCopyrightText: Contributors to the IronCore project
// SPDX-License-Identifier: Apache-2.0

package utils

import (
	"context"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"sync"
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

// readRPC reads one complete libvirt RPC packet sent by the client without
// answering it. Packets start with their total length as big-endian uint32.
func readRPC(t *testing.T, conn net.Conn) {
	t.Helper()
	_ = conn.SetReadDeadline(time.Now().Add(5 * time.Second))
	defer func() { _ = conn.SetReadDeadline(time.Time{}) }()

	var length uint32
	if err := binary.Read(conn, binary.BigEndian, &length); err != nil {
		t.Fatalf("reading RPC length: %v", err)
	}
	if length < 4 {
		t.Fatalf("invalid RPC length %d", length)
	}
	if _, err := io.CopyN(io.Discard, conn, int64(length-4)); err != nil {
		t.Fatalf("reading RPC body: %v", err)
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

	// Make sure the client is fully initialized and has an RPC pending.
	readRPC(t, serverConn)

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

// blockingDialer hangs in Dial until released, like a TCP connect to an
// unresponsive remote host.
type blockingDialer struct {
	release chan net.Conn
}

func (d *blockingDialer) Dial() (net.Conn, error) {
	return <-d.release, nil
}

func TestDialDoesNotWaitForHangingDialer(t *testing.T) {
	d := &blockingDialer{release: make(chan net.Conn)}

	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()

	start := time.Now()
	if _, err := dial(ctx, d, "qemu:///system"); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("expected context.DeadlineExceeded, got: %v", err)
	}
	if elapsed := time.Since(start); elapsed > 3*time.Second {
		t.Fatalf("dial returned only after %s, it waited for the dialer", elapsed)
	}

	// The dial completes after the caller gave up: the connection must be closed.
	client, server := net.Pipe()
	defer func() { _ = server.Close() }()
	d.release <- client

	_ = server.SetReadDeadline(time.Now().Add(5 * time.Second))
	if _, err := server.Read(make([]byte, 1)); !errors.Is(err, io.EOF) {
		t.Fatalf("expected late connection to be closed, got: %v", err)
	}
}

// closeTrackingConn records whether Close was called.
type closeTrackingConn struct {
	net.Conn
	once   sync.Once
	closed chan struct{}
}

func (c *closeTrackingConn) Close() error {
	c.once.Do(func() { close(c.closed) })
	return c.Conn.Close()
}

type closeTrackingDialer struct {
	inner interface{ Dial() (net.Conn, error) }
	conns chan *closeTrackingConn
}

func (d *closeTrackingDialer) Dial() (net.Conn, error) {
	conn, err := d.inner.Dial()
	if err != nil {
		return nil, err
	}
	tc := &closeTrackingConn{Conn: conn, closed: make(chan struct{})}
	d.conns <- tc
	return tc, nil
}

func TestCloseReleasesSocketWhenDisconnectFails(t *testing.T) {
	socketPath, accepted := silentLibvirtd(t)

	inner, err := GetDialer(socketPath, "")
	if err != nil {
		t.Fatal(err)
	}
	td := &closeTrackingDialer{inner: inner, conns: make(chan *closeTrackingConn, 1)}
	ad := &abortableDialer{Dialer: td}
	lv := libvirt.NewWithDialer(ad)

	connectDone := make(chan error, 1)
	go func() { connectDone <- lv.ConnectToURI(libvirt.QEMUSystem) }()

	serverConn := <-accepted
	readRPC(t, serverConn)
	clientConn := <-td.conns

	// libvirtd hangs up: the pending call fails and go-libvirt considers the
	// socket disconnected, so its Disconnect will not close it.
	_ = serverConn.Close()
	select {
	case <-connectDone:
	case <-time.After(5 * time.Second):
		t.Fatal("pending call was not interrupted by the hang-up")
	}

	c := &Conn{Libvirt: lv, dialer: ad}
	_ = c.Close(time.Second)

	select {
	case <-clientConn.closed:
	case <-time.After(5 * time.Second):
		t.Fatal("Close did not close the underlying socket")
	}
}
