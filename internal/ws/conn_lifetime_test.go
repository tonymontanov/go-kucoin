/*
FILE: internal/ws/conn_lifetime_test.go

DESCRIPTION:
Unit test of the connection lifetime rule without a server: Start after Close
does not install a supervisor and Subscribe after Close fails. The end-to-end
regression (first caller's ctx cancelled → its own, other and later
subscriptions keep receiving on the same socket) lives in
futures/stream_lifetime_test.go.
*/

package ws

import (
	"context"
	"errors"
	"testing"
	"time"
)

func newOfflineConn() *Conn {
	return NewConn(Config{
		TokenProvider: func(context.Context) (TokenInfo, error) {
			return TokenInfo{}, errors.New("offline")
		},
		ReconnectInitialBackoff: 5 * time.Millisecond,
		ReconnectMaxBackoff:     50 * time.Millisecond,
	}, nil, nil)
}

func TestConn_StartAfterClose_IsNoop(t *testing.T) {
	var c *Conn = newOfflineConn()
	_ = c.Close()
	c.Start(context.Background())
	c.mu.RLock()
	var cancel context.CancelFunc = c.cancel
	c.mu.RUnlock()
	if cancel != nil {
		t.Fatal("Start after Close must not install a supervisor")
	}
	var err error = c.Subscribe(&Subscription{Topic: "/contractMarket/tradeOrders", Handler: func(string, string, []byte) {}})
	if err != ErrConnClosed {
		t.Fatalf("Subscribe after Close: got %v, want ErrConnClosed", err)
	}
}
