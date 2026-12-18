// SPDX-FileCopyrightText: Contributors to the IronCore project
// SPDX-License-Identifier: Apache-2.0

package utils

import (
	"context"
	"fmt"
	"net"
	"sync"
	"time"

	"github.com/digitalocean/go-libvirt"
	"github.com/digitalocean/go-libvirt/socket"
)

// Conn is a dedicated libvirt connection whose setup and teardown can be
// bounded. go-libvirt waits for RPC replies without a deadline
type Conn struct {
	*libvirt.Libvirt
	dialer *abortableDialer
}

func Dial(ctx context.Context, socketPath, address, uri string) (*Conn, error) {
	dialer, err := GetDialer(socketPath, address)
	if err != nil {
		return nil, err
	}
	return dial(ctx, dialer, uri)
}

func dial(ctx context.Context, dialer socket.Dialer, uri string) (*Conn, error) {
	ad := &abortableDialer{Dialer: dialer}
	lv := libvirt.NewWithDialer(ad)

	// done is buffered so the goroutine can finish after we stopped waiting.
	done := make(chan error, 1)
	go func() { done <- Connect(lv, uri) }()

	select {
	case err := <-done:
		if err != nil {
			ad.abort()
			return nil, err
		}
		return &Conn{Libvirt: lv, dialer: ad}, nil
	case <-ctx.Done():
		ad.abort()
		return nil, fmt.Errorf("error connecting to libvirt: %w", ctx.Err())
	}
}

func (c *Conn) Close(timeout time.Duration) error {
	done := make(chan error, 1)
	go func() { done <- c.Disconnect() }()

	select {
	case err := <-done:
		c.dialer.abort()
		return err
	case <-time.After(timeout):
		c.dialer.abort()
		return fmt.Errorf("libvirt disconnect did not complete within %s, closed connection forcibly", timeout)
	}
}

func NewConnector(socketPath, address, uri string) func(ctx context.Context) (*Conn, error) {
	return func(ctx context.Context) (*Conn, error) {
		return Dial(ctx, socketPath, address, uri)
	}
}

type abortableDialer struct {
	socket.Dialer

	mu     sync.Mutex
	conn   net.Conn
	closed bool
}

func (d *abortableDialer) Dial() (net.Conn, error) {
	conn, err := d.Dialer.Dial()
	if err != nil {
		return nil, err
	}

	d.mu.Lock()
	defer d.mu.Unlock()
	if d.closed {
		// Closed while dialing: don't hand out a connection nobody will close.
		_ = conn.Close()
		return nil, net.ErrClosed
	}
	d.conn = conn
	return conn, nil
}

func (d *abortableDialer) abort() {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.closed = true
	if d.conn != nil {
		_ = d.conn.Close()
	}
}
