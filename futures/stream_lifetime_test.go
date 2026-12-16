/*
FILE: futures/stream_lifetime_test.go

DESCRIPTION:
Regression tests for the lifetime of the shared WS connections. Up to v2.9.0
ensurePublic / ensurePrivate started the ws.Conn supervisor on the ctx of the
FIRST Watch* call: when that ctx was cancelled (a consumer cancels the ctx of one stream on a symbol hot-swap,
or cancels a WatchPositions attempt to resubscribe), the socket closed for good, the
dead Conn stayed in the StreamClient and every other and every later
subscription silently received nothing.

Now the connection lives until StreamClient.Close and a subscription until
Unsubscribe / Close: cancelling the ctx of a Watch* does not remove it (a
consumer that keeps one SDK subscription per fan-out relies on that).

One mock server serves both bullet tokens (pointing the WS endpoints back at
itself) and the two WS endpoints. Each WS connection greets with "welcome",
acks subscribe / unsubscribe, keeps the set of subscribed topics and pushes one
frame per topic every lifetimePushPeriod.
*/

package futures

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gorilla/websocket"

	kucoin "github.com/tonymontanov/go-kucoin/v2"
	futurestypes "github.com/tonymontanov/go-kucoin/v2/futures/types"
	roottypes "github.com/tonymontanov/go-kucoin/v2/types"
)

// lifetimePushPeriod — how often the mock pushes a frame per subscribed topic.
const lifetimePushPeriod time.Duration = 10 * time.Millisecond

// lifetimeWait — upper bound for any awaited event in these tests.
const lifetimeWait time.Duration = 3 * time.Second

// lifetimeServer — mock KuCoin bullet + WS endpoints with per-connection topics.
type lifetimeServer struct {
	srv *httptest.Server

	mu           sync.Mutex
	conns        map[string]int // WS path → accepted connections
	unsubscribed []string
}

func newLifetimeServer(t *testing.T) *lifetimeServer {
	t.Helper()
	var s *lifetimeServer = &lifetimeServer{conns: make(map[string]int)}
	var mux *http.ServeMux = http.NewServeMux()
	mux.HandleFunc("/api/v1/bullet-public", func(w http.ResponseWriter, r *http.Request) {
		writeEnv(w, `{"token":"pub","instanceServers":[{"endpoint":"ws://`+r.Host+`/ws-public","pingInterval":10000,"pingTimeout":5000}]}`)
	})
	mux.HandleFunc("/api/v1/bullet-private", func(w http.ResponseWriter, r *http.Request) {
		writeEnv(w, `{"token":"prv","instanceServers":[{"endpoint":"ws://`+r.Host+`/ws-private","pingInterval":10000,"pingTimeout":5000}]}`)
	})
	mux.HandleFunc("/ws-public", s.serveWS)
	mux.HandleFunc("/ws-private", s.serveWS)
	s.srv = httptest.NewServer(mux)
	t.Cleanup(s.srv.Close)
	return s
}

func (s *lifetimeServer) connCount(path string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.conns[path]
}

func (s *lifetimeServer) sawUnsubscribe(topic string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	var i int
	for i = 0; i < len(s.unsubscribed); i++ {
		if s.unsubscribed[i] == topic {
			return true
		}
	}
	return false
}

// lifetimeFrame builds the push frame of a subscribed topic.
func lifetimeFrame(topic string) string {
	switch {
	case strings.HasPrefix(topic, "/contractMarket/ticker:"):
		return `{"type":"message","topic":"` + topic + `","subject":"ticker","data":{"sequence":2,"price":"1","bestBidPrice":"1","bestAskPrice":"2","ts":1700000000000000000}}`
	case strings.HasPrefix(topic, "/contractMarket/execution:"):
		return `{"type":"message","topic":"` + topic + `","subject":"match","data":{"sequence":3,"side":"buy","size":1,"price":"1","tradeId":"t","ts":1700000000000000000}}`
	case strings.HasPrefix(topic, "/contract/position:"):
		return `{"type":"message","topic":"` + topic + `","subject":"position.change","data":{"symbol":"XBTUSDTM","currentQty":1,"avgEntryPrice":1,"changeReason":"positionChange"}}`
	case topic == "/contractMarket/tradeOrders":
		return `{"type":"message","topic":"` + topic + `","subject":"orderChange","data":{"orderId":"1","symbol":"XBTUSDTM","type":"open","status":"open","side":"buy","price":"1","size":"1","ts":1700000000000000000}}`
	default:
		return ""
	}
}

func (s *lifetimeServer) serveWS(w http.ResponseWriter, r *http.Request) {
	var upgrader websocket.Upgrader
	var c *websocket.Conn
	var err error
	c, err = upgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	defer func() { _ = c.Close() }()
	s.mu.Lock()
	s.conns[r.URL.Path]++
	s.mu.Unlock()

	var writeMu sync.Mutex
	var write = func(frame string) {
		writeMu.Lock()
		defer writeMu.Unlock()
		_ = c.WriteMessage(websocket.TextMessage, []byte(frame))
	}
	write(`{"id":"c","type":"welcome"}`)

	var topicsMu sync.Mutex
	var topics map[string]bool = make(map[string]bool)
	var done chan struct{} = make(chan struct{})
	defer close(done)

	go func() {
		var ticker *time.Ticker = time.NewTicker(lifetimePushPeriod)
		defer ticker.Stop()
		for {
			select {
			case <-done:
				return
			case <-ticker.C:
			}
			topicsMu.Lock()
			var list []string = make([]string, 0, len(topics))
			var topic string
			for topic = range topics {
				list = append(list, topic)
			}
			topicsMu.Unlock()
			var i int
			for i = 0; i < len(list); i++ {
				write(lifetimeFrame(list[i]))
			}
		}
	}()

	for {
		var raw []byte
		_, raw, err = c.ReadMessage()
		if err != nil {
			return
		}
		var env struct {
			ID    string `json:"id"`
			Type  string `json:"type"`
			Topic string `json:"topic"`
		}
		if json.Unmarshal(raw, &env) != nil {
			continue
		}
		switch env.Type {
		case "ping":
			write(`{"id":"` + env.ID + `","type":"pong"}`)
		case "subscribe":
			topicsMu.Lock()
			topics[env.Topic] = true
			topicsMu.Unlock()
			write(`{"id":"` + env.ID + `","type":"ack"}`)
		case "unsubscribe":
			topicsMu.Lock()
			delete(topics, env.Topic)
			topicsMu.Unlock()
			s.mu.Lock()
			s.unsubscribed = append(s.unsubscribed, env.Topic)
			s.mu.Unlock()
			write(`{"id":"` + env.ID + `","type":"ack"}`)
		}
	}
}

// newLifetimeClient builds a futures.Client (with credentials, for the private
// bullet) wired to the mock server.
func newLifetimeClient(t *testing.T, srv *lifetimeServer) *Client {
	t.Helper()
	var cfg kucoin.Config = kucoin.DefaultConfig()
	cfg.REST.BaseURL = srv.srv.URL
	cfg.APIKey = "key"
	cfg.SecretKey = "secret"
	cfg.Passphrase = "pass"
	cfg.WS.ReconnectInitialBackoff = 5 * time.Millisecond
	cfg.WS.ReconnectMaxBackoff = 50 * time.Millisecond
	var parent *kucoin.Client
	var err error
	parent, err = kucoin.NewClient(cfg)
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}
	var c *Client = NewClient(parent)
	t.Cleanup(func() { _ = c.Stream().Close() })
	return c
}

// waitAbove waits until counter exceeds above.
func waitAbove(counter *atomic.Int64, above int64) bool {
	var deadline time.Time = time.Now().Add(lifetimeWait)
	for time.Now().Before(deadline) {
		if counter.Load() > above {
			return true
		}
		time.Sleep(5 * time.Millisecond)
	}
	return false
}

// The first Watch* opened the public connection; cancelling its ctx must not
// close the connection nor remove any subscription: its own handler and the
// other subscription keep receiving, no unsubscribe goes on the wire, a new
// subscription after the cancel receives, and the socket is not redialled.
func TestStream_FirstCallerCtxCancel_KeepsPublicConnection(t *testing.T) {
	var srv *lifetimeServer = newLifetimeServer(t)
	var c *Client = newLifetimeClient(t, srv)

	var tickers, trades, tickersOther atomic.Int64
	var ctx1, cancel1 = context.WithCancel(context.Background())
	defer cancel1()
	var ctx2, cancel2 = context.WithCancel(context.Background())
	defer cancel2()
	var ctx3, cancel3 = context.WithCancel(context.Background())
	defer cancel3()

	if err := c.Stream().WatchTicker(ctx1, "XBTUSDTM", func(*futurestypes.MarketTicker) { tickers.Add(1) }); err != nil {
		t.Fatalf("WatchTicker: %v", err)
	}
	if !waitAbove(&tickers, 0) {
		t.Fatal("ticker got no push")
	}
	if err := c.Stream().WatchTrades(ctx2, "XBTUSDTM", func(*roottypes.TradeUpdate) { trades.Add(1) }); err != nil {
		t.Fatalf("WatchTrades: %v", err)
	}
	if !waitAbove(&trades, 0) {
		t.Fatal("trades got no push")
	}

	// The caller that opened the connection goes away.
	cancel1()
	time.Sleep(5 * lifetimePushPeriod)
	var afterCancel int64 = trades.Load()
	if !waitAbove(&trades, afterCancel+2) {
		t.Fatal("trades stopped after the first caller's ctx was cancelled")
	}
	// The cancelled caller's own subscription stays: it lives until
	// Unsubscribe / Close.
	var tickersAfterCancel int64 = tickers.Load()
	if !waitAbove(&tickers, tickersAfterCancel+2) {
		t.Fatal("subscription of the cancelled caller stopped receiving")
	}
	if srv.sawUnsubscribe("/contractMarket/ticker:XBTUSDTM") {
		t.Fatal("cancelling a Watch* ctx sent an unsubscribe")
	}

	if err := c.Stream().WatchTicker(ctx3, "ETHUSDTM", func(*futurestypes.MarketTicker) { tickersOther.Add(1) }); err != nil {
		t.Fatalf("WatchTicker ETHUSDTM: %v", err)
	}
	if !waitAbove(&tickersOther, 0) {
		t.Fatal("subscription made after the cancel got no push")
	}
	if srv.connCount("/ws-public") != 1 {
		t.Fatalf("public connection was redialled: %d connections, want 1", srv.connCount("/ws-public"))
	}
}

// The resubscribe path: WatchPositions opened the private connection
// and its ctx is cancelled to resubscribe. The order stream on the same socket
// must survive, the position subscription stays until it is replaced, and a
// fresh WatchPositions must receive on the same socket.
func TestStream_FirstCallerCtxCancel_KeepsPrivateConnection(t *testing.T) {
	var srv *lifetimeServer = newLifetimeServer(t)
	var c *Client = newLifetimeClient(t, srv)

	var positions, orders, positionsAgain atomic.Int64
	var ctxPos, cancelPos = context.WithCancel(context.Background())
	defer cancelPos()
	var ctxOrd, cancelOrd = context.WithCancel(context.Background())
	defer cancelOrd()
	var ctxPos2, cancelPos2 = context.WithCancel(context.Background())
	defer cancelPos2()

	if err := c.Stream().WatchPositions(ctxPos, "XBTUSDTM", func(*futurestypes.PositionInfo) { positions.Add(1) }); err != nil {
		t.Fatalf("WatchPositions: %v", err)
	}
	if !waitAbove(&positions, 0) {
		t.Fatal("positions got no push")
	}
	if err := c.Stream().WatchOrders(ctxOrd, func(*futurestypes.OrderInfo) { orders.Add(1) }); err != nil {
		t.Fatalf("WatchOrders: %v", err)
	}
	if !waitAbove(&orders, 0) {
		t.Fatal("orders got no push")
	}

	cancelPos()
	time.Sleep(5 * lifetimePushPeriod)
	var afterCancel int64 = orders.Load()
	if !waitAbove(&orders, afterCancel+2) {
		t.Fatal("order stream stopped after the WatchPositions ctx was cancelled")
	}
	var positionsAfterCancel int64 = positions.Load()
	if !waitAbove(&positions, positionsAfterCancel+2) {
		t.Fatal("position subscription of the cancelled caller stopped receiving")
	}
	if srv.sawUnsubscribe("/contract/position:XBTUSDTM") {
		t.Fatal("cancelling a Watch* ctx sent an unsubscribe")
	}

	// The resubscribe replaces the handler of the topic on the same socket.
	if err := c.Stream().WatchPositions(ctxPos2, "XBTUSDTM", func(*futurestypes.PositionInfo) { positionsAgain.Add(1) }); err != nil {
		t.Fatalf("WatchPositions again: %v", err)
	}
	if !waitAbove(&positionsAgain, 0) {
		t.Fatal("re-subscribed positions got no push")
	}
	if srv.connCount("/ws-private") != 1 {
		t.Fatalf("private connection was redialled: %d connections, want 1", srv.connCount("/ws-private"))
	}
}

// Closing before the first subscription prevents public and private token requests and connections.
func TestCloseBeforeFirstWatch(t *testing.T) {
	var srv *lifetimeServer = newLifetimeServer(t)
	var client *Client = newLifetimeClient(t, srv)
	var stream *StreamClient = client.Stream()
	if err := stream.Close(); err != nil {
		t.Fatal(err)
	}
	if err := stream.WatchTicker(context.Background(), "XBTUSDTM", func(*futurestypes.MarketTicker) {}); err == nil {
		t.Fatal("ticker subscription accepted after Close")
	}
	if err := stream.WatchOrders(context.Background(), func(*futurestypes.OrderInfo) {}); err == nil {
		t.Fatal("private subscription accepted after Close")
	}
}
