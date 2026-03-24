package ipfs

import (
	"bytes"
	"context"
	"fmt"
	"log"
	"time"

	boxoipns "github.com/ipfs/boxo/ipns"
	"github.com/ipfs/boxo/path"
	"github.com/ipfs/go-cid"
	dht "github.com/libp2p/go-libp2p-kad-dht"
	"github.com/libp2p/go-libp2p/core/crypto"
	"github.com/libp2p/go-libp2p/core/peer"
)

// IPNSManager は IPNS レコードの publish / resolve を担当します。
type IPNSManager struct {
	node    *Node
	dht     *dht.IpfsDHT
	privKey crypto.PrivKey
	seq     uint64
}

func NewIPNSManager(n *Node, privKey crypto.PrivKey) *IPNSManager {
	return &IPNSManager{
		node:    n,
		dht:     n.dht,
		privKey: privKey,
	}
}

// Publish はゲートウェイ情報を IPFS に追加し、IPNS レコードを DHT に公開します。
// 返す CID は接続情報のコンテンツアドレスです。
func (m *IPNSManager) Publish(ctx context.Context, info *GatewayInfo) (cid.Cid, error) {
	info.UpdatedAt = time.Now()

	// 1. GatewayInfo JSON を IPFS に追加 → CID 取得
	data, err := info.Marshal()
	if err != nil {
		return cid.Undef, fmt.Errorf("marshal gateway info: %w", err)
	}

	c, err := m.node.Add(ctx, bytes.NewReader(data))
	if err != nil {
		return cid.Undef, fmt.Errorf("ipfs add: %w", err)
	}
	log.Printf("IPNS: published gateway info CID=%s", c)

	// 2. IPNS レコードを作成 (有効期限 48時間、TTL 1時間)
	ipfsPath := path.FromCid(c)
	eol := time.Now().Add(48 * time.Hour)
	ttl := time.Hour

	rec, err := boxoipns.NewRecord(m.privKey, ipfsPath, m.seq, eol, ttl)
	if err != nil {
		return cid.Undef, fmt.Errorf("ipns new record: %w", err)
	}
	m.seq++

	// 3. レコードを DHT に publish
	recData, err := boxoipns.MarshalRecord(rec)
	if err != nil {
		return cid.Undef, fmt.Errorf("marshal ipns record: %w", err)
	}

	peerID := m.node.PeerID()
	ipnsKey := boxoipns.NamespacePrefix + boxoipns.NameFromPeer(peerID).String()
	if err := m.dht.PutValue(ctx, ipnsKey, recData); err != nil {
		// DHT への書き込みは失敗してもCIDは返す (ローカルキャッシュとして使える)
		log.Printf("IPNS: DHT put warning: %v", err)
	} else {
		log.Printf("IPNS: published to DHT key=%s", ipnsKey)
	}

	return c, nil
}

// Resolve は指定した PeerID の IPNS レコードを DHT から解決し、GatewayInfo を返します。
func (m *IPNSManager) Resolve(ctx context.Context, targetPeer peer.ID) (*GatewayInfo, error) {
	ipnsKey := boxoipns.NamespacePrefix + boxoipns.NameFromPeer(targetPeer).String()

	// DHT からIPNSレコードを取得
	recData, err := m.dht.GetValue(ctx, ipnsKey)
	if err != nil {
		return nil, fmt.Errorf("dht get %s: %w", ipnsKey, err)
	}

	// レコードをデコード・検証
	rec, err := boxoipns.UnmarshalRecord(recData)
	if err != nil {
		return nil, fmt.Errorf("unmarshal ipns record: %w", err)
	}

	ipnsName := boxoipns.NameFromPeer(targetPeer)
	if err := boxoipns.ValidateWithName(rec, ipnsName); err != nil {
		return nil, fmt.Errorf("ipns validation: %w", err)
	}

	// IPFS パス (CID) を取得
	p, err := rec.Value()
	if err != nil {
		return nil, fmt.Errorf("ipns record value: %w", err)
	}

	// CID を抽出
	c, err := extractCID(p)
	if err != nil {
		return nil, fmt.Errorf("extract cid from %s: %w", p, err)
	}

	// IPFS からゲートウェイ情報を取得
	r, err := m.node.Get(ctx, c)
	if err != nil {
		return nil, fmt.Errorf("ipfs get %s: %w", c, err)
	}
	defer r.Close()

	buf := new(bytes.Buffer)
	if _, err := buf.ReadFrom(r); err != nil {
		return nil, fmt.Errorf("read gateway info: %w", err)
	}

	info, err := UnmarshalGatewayInfo(buf.Bytes())
	if err != nil {
		return nil, fmt.Errorf("unmarshal gateway info: %w", err)
	}

	log.Printf("IPNS: resolved %s → subnets=%v", targetPeer, info.Subnets)
	return info, nil
}

func extractCID(p path.Path) (cid.Cid, error) {
	segments := p.Segments()
	if len(segments) < 2 || segments[0] != "ipfs" {
		return cid.Undef, fmt.Errorf("not an /ipfs/ path: %s", p)
	}
	return cid.Decode(segments[1])
}
