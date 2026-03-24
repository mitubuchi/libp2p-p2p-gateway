package api

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net"
	"net/http"
	"time"

	"github.com/libp2p/go-libp2p/core/host"
	"github.com/libp2p/go-libp2p/core/network"
	"github.com/libp2p/go-libp2p/core/peer"

	"libp2p-project/routing"
)

// StatusResponse はゲートウェイの現在状態です。
type StatusResponse struct {
	PeerID          string    `json:"peer_id"`
	ListenAddrs     []string  `json:"listen_addrs"`
	ConnectedPeers  int       `json:"connected_peers"`
	LocalSubnets    []string  `json:"local_subnets"`
	IPNSPublished   bool      `json:"ipns_published"`
	UptimeSec       int64     `json:"uptime_sec"`
	UpdatedAt       time.Time `json:"updated_at"`
}

// RouteEntry はルーティングテーブルの1エントリです。
type RouteEntry struct {
	Subnet    string `json:"subnet"`
	GatewayID string `json:"gateway_id"`
	Connected bool   `json:"connected"`
	LatencyMs int64  `json:"latency_ms"`
}

// PeerEntry は接続中ピアの情報です。
type PeerEntry struct {
	ID        string   `json:"id"`
	Addrs     []string `json:"addrs"`
	LatencyMs int64    `json:"latency_ms"`
}

// EchoRequest はエコーテスト用リクエストです。
type EchoRequest struct {
	Message string `json:"message"`
}

// EchoResponse はエコーテスト用レスポンスです。
type EchoResponse struct {
	Echo      string `json:"echo"`
	LatencyMs int64  `json:"latency_ms"`
}

// Server はゲートウェイの HTTP ステータス API です。
type Server struct {
	host         host.Host
	routeTable   *routing.Table
	localSubnets []string
	ipnsPublished bool
	startTime    time.Time
	srv          *http.Server
}

func NewServer(h host.Host, table *routing.Table, localSubnets []string) *Server {
	return &Server{
		host:         h,
		routeTable:   table,
		localSubnets: localSubnets,
		startTime:    time.Now(),
	}
}

func (s *Server) SetIPNSPublished(v bool) { s.ipnsPublished = v }

func (s *Server) Start(addr string) error {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/status", s.withCORS(s.handleStatus))
	mux.HandleFunc("/api/routes", s.withCORS(s.handleRoutes))
	mux.HandleFunc("/api/peers", s.withCORS(s.handlePeers))
	mux.HandleFunc("/api/echo", s.withCORS(s.handleEcho))
	mux.HandleFunc("/api/ping", s.withCORS(s.handlePing))

	s.srv = &http.Server{Addr: addr, Handler: mux}
	log.Printf("API server listening on %s", addr)

	go func() {
		if err := s.srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Printf("API server error: %v", err)
		}
	}()
	return nil
}

func (s *Server) Close() error {
	if s.srv != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		return s.srv.Shutdown(ctx)
	}
	return nil
}

func (s *Server) handleStatus(w http.ResponseWriter, r *http.Request) {
	addrs := make([]string, len(s.host.Addrs()))
	for i, a := range s.host.Addrs() {
		addrs[i] = fmt.Sprintf("%s/p2p/%s", a, s.host.ID())
	}

	resp := StatusResponse{
		PeerID:         s.host.ID().String(),
		ListenAddrs:    addrs,
		ConnectedPeers: len(s.host.Network().Peers()),
		LocalSubnets:   s.localSubnets,
		IPNSPublished:  s.ipnsPublished,
		UptimeSec:      int64(time.Since(s.startTime).Seconds()),
		UpdatedAt:      time.Now(),
	}
	writeJSON(w, resp)
}

func (s *Server) handleRoutes(w http.ResponseWriter, r *http.Request) {
	routes := s.routeTable.Routes()
	entries := make([]RouteEntry, len(routes))
	for i, rt := range routes {
		latency := s.host.Peerstore().LatencyEWMA(rt.Gateway)
		connected := s.host.Network().Connectedness(rt.Gateway) == network.Connected
		entries[i] = RouteEntry{
			Subnet:    rt.Subnet.String(),
			GatewayID: rt.Gateway.String(),
			Connected: connected,
			LatencyMs: latency.Milliseconds(),
		}
	}
	writeJSON(w, entries)
}

func (s *Server) handlePeers(w http.ResponseWriter, r *http.Request) {
	peers := s.host.Network().Peers()
	entries := make([]PeerEntry, 0, len(peers))
	for _, pid := range peers {
		addrs := s.host.Peerstore().Addrs(pid)
		addrStrs := make([]string, len(addrs))
		for i, a := range addrs {
			addrStrs[i] = a.String()
		}
		latency := s.host.Peerstore().LatencyEWMA(pid)
		entries = append(entries, PeerEntry{
			ID:        pid.String(),
			Addrs:     addrStrs,
			LatencyMs: latency.Milliseconds(),
		})
	}
	writeJSON(w, entries)
}

func (s *Server) handleEcho(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "POST only", http.StatusMethodNotAllowed)
		return
	}
	var req EchoRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	start := time.Now()
	writeJSON(w, EchoResponse{
		Echo:      req.Message,
		LatencyMs: time.Since(start).Milliseconds(),
	})
}

func (s *Server) handlePing(w http.ResponseWriter, r *http.Request) {
	// 指定PeerIDへのlatencyを返す
	pidStr := r.URL.Query().Get("peer")
	if pidStr == "" {
		writeJSON(w, map[string]interface{}{"status": "ok", "latency_ms": 0})
		return
	}
	pid, err := peer.Decode(pidStr)
	if err != nil {
		http.Error(w, "invalid peer id", http.StatusBadRequest)
		return
	}
	latency := s.host.Peerstore().LatencyEWMA(pid)
	connected := s.host.Network().Connectedness(pid) == network.Connected
	writeJSON(w, map[string]interface{}{
		"peer_id":    pidStr,
		"connected":  connected,
		"latency_ms": latency.Milliseconds(),
	})
}

func (s *Server) withCORS(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type")
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusOK)
			return
		}
		h(w, r)
	}
}

// EchoServer はローカルで動作するTCPエコーサーバーです (SOCKS5テスト用)。
type EchoServer struct {
	listener net.Listener
}

func NewEchoServer(addr string) (*EchoServer, error) {
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return nil, err
	}
	es := &EchoServer{listener: ln}
	go es.serve()
	log.Printf("Echo server listening on %s", addr)
	return es, nil
}

func (es *EchoServer) serve() {
	for {
		conn, err := es.listener.Accept()
		if err != nil {
			return
		}
		go func(c net.Conn) {
			defer c.Close()
			buf := make([]byte, 4096)
			for {
				n, err := c.Read(buf)
				if err != nil {
					return
				}
				c.Write(buf[:n]) // エコー返信
			}
		}(conn)
	}
}

func (es *EchoServer) Close() error { return es.listener.Close() }

func writeJSON(w http.ResponseWriter, v interface{}) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(v)
}
