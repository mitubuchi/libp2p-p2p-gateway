package proxy

import (
	"context"
	"fmt"
	"net"
	"time"

	"github.com/libp2p/go-libp2p/core/host"
	"github.com/libp2p/go-libp2p/core/network"
	"github.com/libp2p/go-libp2p/core/peer"

	"libp2p-project/p2p"
)

// RouteTable は宛先IPからゲートウェイPeerIDを解決します。
type RouteTable interface {
	Lookup(dst net.IP) (peer.ID, bool)
}

// FallbackResolver はルートテーブルにない場合のフォールバックです。
type FallbackResolver interface {
	RemoteGateway(ctx context.Context) (peer.AddrInfo, bool)
}

// Forwarder は宛先IPでゲートウェイを選択し、P2Pトンネルを開きます。
type Forwarder struct {
	host     host.Host
	table    RouteTable
	fallback FallbackResolver
}

func NewForwarder(h host.Host, table RouteTable, fallback FallbackResolver) *Forwarder {
	return &Forwarder{host: h, table: table, fallback: fallback}
}

// DialRemote は宛先アドレスに適したゲートウェイを選択してトンネルを開きます。
func (f *Forwarder) DialRemote(ctx context.Context, addr string) (net.Conn, error) {
	gwPeer, err := f.selectGateway(ctx, addr)
	if err != nil {
		return nil, err
	}

	// ゲートウェイに接続
	if f.host.Network().Connectedness(gwPeer.ID) != network.Connected {
		if err := f.host.Connect(ctx, gwPeer); err != nil {
			return nil, fmt.Errorf("connect to gateway %s: %w", gwPeer.ID.ShortString(), err)
		}
	}

	s, err := f.host.NewStream(ctx, gwPeer.ID, p2p.ProtocolID)
	if err != nil {
		return nil, fmt.Errorf("open tunnel stream to %s: %w", gwPeer.ID.ShortString(), err)
	}

	if err := p2p.WriteHeader(s, addr); err != nil {
		s.Reset()
		return nil, fmt.Errorf("write tunnel header: %w", err)
	}

	return &streamConn{Stream: s}, nil
}

// selectGateway は宛先アドレスに対応するゲートウェイを選択します。
// ルーティングテーブル → フォールバックの順で探索します。
func (f *Forwarder) selectGateway(ctx context.Context, addr string) (peer.AddrInfo, error) {
	// 宛先IPを解析してルーティングテーブルを参照
	host, _, err := net.SplitHostPort(addr)
	if err == nil {
		ip := net.ParseIP(host)
		if ip != nil {
			if gwID, ok := f.table.Lookup(ip); ok {
				// peerstore からアドレスを取得
				addrs := f.host.Peerstore().Addrs(gwID)
				return peer.AddrInfo{ID: gwID, Addrs: addrs}, nil
			}
		}
	}

	// ルートテーブルにない場合はフォールバック
	if f.fallback != nil {
		if ai, ok := f.fallback.RemoteGateway(ctx); ok {
			return ai, nil
		}
	}

	return peer.AddrInfo{}, fmt.Errorf("no gateway found for %s", addr)
}

// streamConn は network.Stream を net.Conn に適合させます。
type streamConn struct {
	network.Stream
}

func (c *streamConn) LocalAddr() net.Addr {
	return &streamAddr{"libp2p", c.Stream.Conn().LocalPeer().String()}
}
func (c *streamConn) RemoteAddr() net.Addr {
	return &streamAddr{"libp2p", c.Stream.Conn().RemotePeer().String()}
}
func (c *streamConn) SetDeadline(t time.Time) error      { return c.Stream.SetDeadline(t) }
func (c *streamConn) SetReadDeadline(t time.Time) error  { return c.Stream.SetReadDeadline(t) }
func (c *streamConn) SetWriteDeadline(t time.Time) error { return c.Stream.SetWriteDeadline(t) }

type streamAddr struct{ network, addr string }

func (a *streamAddr) Network() string { return a.network }
func (a *streamAddr) String() string  { return a.addr }
