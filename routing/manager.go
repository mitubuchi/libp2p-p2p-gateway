package routing

import (
	"context"
	"log"
	"sync"
	"time"

	"github.com/libp2p/go-libp2p/core/peer"

	"libp2p-project/ipfs"
)

// Resolver は IPNS からゲートウェイ情報を解決します。
type Resolver interface {
	Resolve(ctx context.Context, targetPeer peer.ID) (*ipfs.GatewayInfo, error)
}

// Manager は複数ゲートウェイの IPNS 情報を定期的に解決し、
// ルーティングテーブルを最新に保ちます。
type Manager struct {
	table        *Table
	resolver     Resolver
	knownPeers   []peer.ID
	refreshEvery time.Duration
	mu           sync.Mutex
}

func NewManager(table *Table, resolver Resolver, refreshEvery time.Duration) *Manager {
	return &Manager{
		table:        table,
		resolver:     resolver,
		refreshEvery: refreshEvery,
	}
}

// AddPeer は監視対象のゲートウェイ PeerID を追加します。
func (m *Manager) AddPeer(pid peer.ID) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, p := range m.knownPeers {
		if p == pid {
			return
		}
	}
	m.knownPeers = append(m.knownPeers, pid)
}

// Start はバックグラウンドで定期的に IPNS を解決してルートを更新します。
func (m *Manager) Start(ctx context.Context) {
	// 初回は即時解決
	m.refresh(ctx)

	go func() {
		ticker := time.NewTicker(m.refreshEvery)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				m.refresh(ctx)
			}
		}
	}()
}

func (m *Manager) refresh(ctx context.Context) {
	m.mu.Lock()
	peers := make([]peer.ID, len(m.knownPeers))
	copy(peers, m.knownPeers)
	m.mu.Unlock()

	for _, pid := range peers {
		go m.refreshPeer(ctx, pid)
	}
}

func (m *Manager) refreshPeer(ctx context.Context, pid peer.ID) {
	resolveCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()

	info, err := m.resolver.Resolve(resolveCtx, pid)
	if err != nil {
		log.Printf("routing: IPNS resolve %s failed: %v", pid, err)
		return
	}

	// ルートテーブルを更新
	m.table.RemoveByGateway(pid)
	for _, subnet := range info.Subnets {
		if err := m.table.Add(subnet, pid); err != nil {
			log.Printf("routing: add route %s → %s: %v", subnet, pid, err)
			continue
		}
		log.Printf("routing: learned %s → %s (via IPNS)", subnet, pid.ShortString())
	}
}

// Table はルーティングテーブルを返します。
func (m *Manager) Table() *Table {
	return m.table
}

// PrintRoutes は現在のルートテーブルをログ出力します。
func (m *Manager) PrintRoutes() {
	routes := m.table.Routes()
	if len(routes) == 0 {
		log.Println("routing: テーブルが空です")
		return
	}
	log.Printf("routing: ルートテーブル (%d エントリ):", len(routes))
	for _, r := range routes {
		log.Printf("  %s → %s", r.Subnet, r.Gateway.ShortString())
	}
}
