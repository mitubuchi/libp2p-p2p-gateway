package routing

import (
	"fmt"
	"net"
	"sync"

	"github.com/libp2p/go-libp2p/core/peer"
)

// Route は宛先サブネットとそれを担当するゲートウェイの対応です。
type Route struct {
	Subnet  *net.IPNet
	Gateway peer.ID
}

// Table はマルチゲートウェイ対応のルーティングテーブルです。
type Table struct {
	mu     sync.RWMutex
	routes []Route
}

func NewTable() *Table {
	return &Table{}
}

// Add はルートエントリを追加します。
func (t *Table) Add(cidr string, gw peer.ID) error {
	_, subnet, err := net.ParseCIDR(cidr)
	if err != nil {
		return fmt.Errorf("invalid CIDR %q: %w", cidr, err)
	}
	t.mu.Lock()
	defer t.mu.Unlock()

	// 既存エントリを上書き
	for i, r := range t.routes {
		if r.Subnet.String() == subnet.String() {
			t.routes[i].Gateway = gw
			return nil
		}
	}
	t.routes = append(t.routes, Route{Subnet: subnet, Gateway: gw})
	return nil
}

// RemoveByGateway は指定ゲートウェイのルートを全て削除します。
func (t *Table) RemoveByGateway(gw peer.ID) {
	t.mu.Lock()
	defer t.mu.Unlock()
	filtered := t.routes[:0]
	for _, r := range t.routes {
		if r.Gateway != gw {
			filtered = append(filtered, r)
		}
	}
	t.routes = filtered
}

// Lookup は宛先IPに対応するゲートウェイを返します。
// 最長プレフィックスマッチを使用します。
func (t *Table) Lookup(dst net.IP) (peer.ID, bool) {
	t.mu.RLock()
	defer t.mu.RUnlock()

	var best *Route
	bestOnes := -1

	for i, r := range t.routes {
		if r.Subnet.Contains(dst) {
			ones, _ := r.Subnet.Mask.Size()
			if ones > bestOnes {
				bestOnes = ones
				best = &t.routes[i]
			}
		}
	}

	if best == nil {
		return "", false
	}
	return best.Gateway, true
}

// Routes はルートテーブルのスナップショットを返します。
func (t *Table) Routes() []Route {
	t.mu.RLock()
	defer t.mu.RUnlock()
	result := make([]Route, len(t.routes))
	copy(result, t.routes)
	return result
}
