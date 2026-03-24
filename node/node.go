package node

import (
	"context"
	"fmt"
	"log"
	"time"

	"github.com/libp2p/go-libp2p/core/host"
	"github.com/libp2p/go-libp2p/core/peer"

	"libp2p-project/api"
	"libp2p-project/config"
	"libp2p-project/ipfs"
	"libp2p-project/p2p"
	"libp2p-project/proxy"
	"libp2p-project/routing"
	"libp2p-project/util"
)

// Gateway は全コンポーネントを統合するトップレベルの構造体です。
type Gateway struct {
	cfg          *config.Config
	host         host.Host
	discovery    *p2p.Discovery
	tunnel       *p2p.TunnelHandler
	socks5       *proxy.SOCKS5Server
	ipfsNode     *ipfs.Node
	ipnsManager  *ipfs.IPNSManager
	routeManager *routing.Manager
	apiServer    *api.Server
	echoServer   *api.EchoServer
}

func New(ctx context.Context, cfg *config.Config) (*Gateway, error) {
	privKey, err := util.LoadOrCreateKey(cfg.IdentityKeyFile)
	if err != nil {
		return nil, fmt.Errorf("load identity key: %w", err)
	}

	h, err := p2p.BuildHost(ctx, cfg, privKey)
	if err != nil {
		return nil, fmt.Errorf("build host: %w", err)
	}

	log.Printf("Peer ID: %s", h.ID())
	for _, addr := range h.Addrs() {
		log.Printf("  listening on: %s/p2p/%s", addr, h.ID())
	}

	// IPFS ノード (IPNS publish/resolve に使用)
	ipfsNode, err := ipfs.New(ctx, h)
	if err != nil {
		h.Close()
		return nil, fmt.Errorf("ipfs node: %w", err)
	}

	// IPNS マネージャー
	ipnsMgr := ipfs.NewIPNSManager(ipfsNode, privKey)

	// ルーティングテーブル + マネージャー
	table := routing.NewTable()
	refreshInterval := parseRefreshInterval(cfg.IPNSRefreshInterval)
	routeMgr := routing.NewManager(table, ipnsMgr, refreshInterval)

	// 設定された remote_gateways を監視対象に追加
	for _, pidStr := range cfg.RemoteGateways {
		pid, err := peer.Decode(pidStr)
		if err != nil {
			log.Printf("warning: invalid remote_gateway peer ID %q: %v", pidStr, err)
			continue
		}
		routeMgr.AddPeer(pid)
		log.Printf("remote gateway registered: %s", pid.ShortString())
	}

	// 後方互換: 単一ゲートウェイ設定
	if cfg.RemoteGatewayPeer != "" {
		ai, err := peer.AddrInfoFromString(cfg.RemoteGatewayPeer)
		if err == nil {
			routeMgr.AddPeer(ai.ID)
		}
	}

	// P2P Discovery
	discovery, err := p2p.NewDiscovery(ctx, h, cfg)
	if err != nil {
		h.Close()
		return nil, fmt.Errorf("discovery: %w", err)
	}

	// TCP トンネルハンドラー
	tunnel := p2p.NewTunnelHandler()
	tunnel.Register(h)

	// UDP トンネルハンドラー
	udpTunnel := p2p.NewUDPTunnelHandler()
	udpTunnel.Register(h)

	gw := &Gateway{
		cfg:          cfg,
		host:         h,
		discovery:    discovery,
		tunnel:       tunnel,
		ipfsNode:     ipfsNode,
		ipnsManager:  ipnsMgr,
		routeManager: routeMgr,
	}

	// TCP フォワーダー
	forwarder := proxy.NewForwarder(h, table, gw)

	// UDP フォワーダー
	udpForwarder := proxy.NewUDPForwarder(h, table, gw)

	// SOCKS5 サーバー (TCP + UDP 両対応)
	socks5 := proxy.NewSOCKS5Server(cfg.SOCKS5ListenAddr, forwarder)
	socks5.SetUDPHandler(udpForwarder)
	gw.socks5 = socks5

	// HTTP API サーバー
	gw.apiServer = api.NewServer(h, table, cfg.LocalSubnets)

	return gw, nil
}

func (g *Gateway) Start(ctx context.Context) error {
	if err := g.discovery.Start(ctx); err != nil {
		return fmt.Errorf("discovery start: %w", err)
	}

	if err := g.socks5.Start(ctx); err != nil {
		return fmt.Errorf("socks5 start: %w", err)
	}

	if err := g.apiServer.Start(g.cfg.APIListenAddr); err != nil {
		return fmt.Errorf("api server start: %w", err)
	}

	// TCPエコーサーバー (SOCKS5テスト用)
	if g.cfg.EchoServerAddr != "" {
		es, err := api.NewEchoServer(g.cfg.EchoServerAddr)
		if err != nil {
			log.Printf("echo server warning: %v", err)
		} else {
			g.echoServer = es
		}
	}

	go g.publishSelf(ctx)
	g.routeManager.Start(ctx)

	return nil
}

func (g *Gateway) publishSelf(ctx context.Context) {
	time.Sleep(5 * time.Second)

	info := &ipfs.GatewayInfo{
		PeerID:  g.ipfsNode.PeerID().String(),
		Subnets: g.cfg.LocalSubnets,
		Version: 1,
	}

	_, err := g.ipnsManager.Publish(ctx, info)
	if err != nil {
		log.Printf("IPNS: publish failed: %v", err)
	} else {
		log.Printf("IPNS: self published (subnets=%v)", info.Subnets)
		g.apiServer.SetIPNSPublished(true)
	}

	ticker := time.NewTicker(parseRefreshInterval(g.cfg.IPNSRefreshInterval))
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			info.Version++
			if _, err := g.ipnsManager.Publish(ctx, info); err != nil {
				log.Printf("IPNS: re-publish failed: %v", err)
			}
		}
	}
}

func (g *Gateway) Close() error {
	g.socks5.Close()
	g.apiServer.Close()
	if g.echoServer != nil {
		g.echoServer.Close()
	}
	g.discovery.Close()
	g.ipfsNode.Close()
	return g.host.Close()
}

func (g *Gateway) RemoteGateway(ctx context.Context) (peer.AddrInfo, bool) {
	return g.discovery.RemoteGateway(ctx)
}

func (g *Gateway) PrintRoutes() {
	g.routeManager.PrintRoutes()
}

func parseRefreshInterval(s string) time.Duration {
	if s == "" {
		return 10 * time.Minute
	}
	d, err := time.ParseDuration(s)
	if err != nil {
		return 10 * time.Minute
	}
	return d
}
