package proxy

import (
	"context"
	"encoding/binary"
	"fmt"
	"log"
	"net"
	"sync"
	"time"

	"github.com/libp2p/go-libp2p/core/host"
	"github.com/libp2p/go-libp2p/core/network"
	"github.com/libp2p/go-libp2p/core/peer"

	"libp2p-project/p2p"
)

// UDPForwarder は SOCKS5 UDP ASSOCIATE を処理し、UDP パケットを
// P2P トンネル経由でリモートゲートウェイに転送します。
type UDPForwarder struct {
	host     host.Host
	table    RouteTable
	fallback FallbackResolver

	mu       sync.Mutex
	sessions map[string]*udpSession // key: clientAddr string
}

type udpSession struct {
	relayConn  *net.UDPConn   // クライアント ↔ リレー間の UDP ソケット
	clientAddr *net.UDPAddr
	stream     network.Stream // P2P ストリーム (リモートゲートウェイ向け)
	lastUse    time.Time
}

func NewUDPForwarder(h host.Host, table RouteTable, fallback FallbackResolver) *UDPForwarder {
	f := &UDPForwarder{
		host:     h,
		table:    table,
		fallback: fallback,
		sessions: make(map[string]*udpSession),
	}
	go f.cleanupLoop()
	return f
}

// HandleUDPAssociate は SOCKS5 UDP ASSOCIATE コマンドを処理します。
// 呼び出し元 (socks5.go) から TCP コントロール接続と共に呼ばれます。
// UDP リレーのアドレスを返します。
func (f *UDPForwarder) HandleUDPAssociate(ctx context.Context, controlConn net.Conn) (net.Addr, error) {
	// UDP リレーソケットを開く (ランダムポート)
	relayConn, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.IPv4zero, Port: 0})
	if err != nil {
		return nil, fmt.Errorf("udp relay listen: %w", err)
	}

	log.Printf("UDP relay listening on %s", relayConn.LocalAddr())

	go f.relayLoop(ctx, relayConn, controlConn)
	return relayConn.LocalAddr(), nil
}

// relayLoop はクライアントからの UDP パケットを受け取り、P2P トンネルへ転送します。
func (f *UDPForwarder) relayLoop(ctx context.Context, relayConn *net.UDPConn, controlConn net.Conn) {
	defer relayConn.Close()

	// TCP コントロール接続が切れたら UDP リレーも終了
	go func() {
		buf := make([]byte, 1)
		controlConn.Read(buf) // EOF を待つ
		relayConn.Close()
	}()

	buf := make([]byte, 65535)
	for {
		n, clientAddr, err := relayConn.ReadFromUDP(buf)
		if err != nil {
			return
		}

		// SOCKS5 UDP リクエストヘッダをパース
		payload, dstAddr, err := parseSOCKS5UDPHeader(buf[:n])
		if err != nil {
			log.Printf("UDP relay: parse header: %v", err)
			continue
		}

		// セッション取得または作成
		sess, err := f.getOrCreateSession(ctx, clientAddr, relayConn, dstAddr)
		if err != nil {
			log.Printf("UDP relay: session create: %v", err)
			continue
		}

		// P2P ストリームへ転送
		if err := p2p.WriteUDPFrame(sess.stream, dstAddr, clientAddr.String(), payload); err != nil {
			log.Printf("UDP relay: forward: %v", err)
			f.removeSession(clientAddr.String())
		}
	}
}

func (f *UDPForwarder) getOrCreateSession(
	ctx context.Context,
	clientAddr *net.UDPAddr,
	relayConn *net.UDPConn,
	dstAddr string,
) (*udpSession, error) {
	key := clientAddr.String()

	f.mu.Lock()
	if sess, ok := f.sessions[key]; ok {
		sess.lastUse = time.Now()
		f.mu.Unlock()
		return sess, nil
	}
	f.mu.Unlock()

	// リモートゲートウェイを選択
	gwPeer, err := f.selectGateway(ctx, dstAddr)
	if err != nil {
		return nil, err
	}

	// P2P 接続
	if f.host.Network().Connectedness(gwPeer.ID) != network.Connected {
		if err := f.host.Connect(ctx, gwPeer); err != nil {
			return nil, fmt.Errorf("connect to gateway: %w", err)
		}
	}

	// UDP トンネルストリームを開く
	stream, err := f.host.NewStream(ctx, gwPeer.ID, p2p.UDPProtocolID)
	if err != nil {
		return nil, fmt.Errorf("open udp stream: %w", err)
	}

	sess := &udpSession{
		relayConn:  relayConn,
		clientAddr: clientAddr,
		stream:     stream,
		lastUse:    time.Now(),
	}

	f.mu.Lock()
	f.sessions[key] = sess
	f.mu.Unlock()

	// リモートからの応答を受け取るループ
	go f.receiveReplies(sess, relayConn)

	log.Printf("UDP session created: %s → %s via %s", clientAddr, dstAddr, gwPeer.ID.ShortString())
	return sess, nil
}

// receiveReplies はリモートゲートウェイからの UDP 応答を受け取り、クライアントに返します。
func (f *UDPForwarder) receiveReplies(sess *udpSession, relayConn *net.UDPConn) {
	for {
		frame, err := p2p.ReadUDPFrameFromStream(sess.stream)
		if err != nil {
			return
		}

		// SOCKS5 UDP レスポンスヘッダを付けてクライアントに返送
		wrapped := buildSOCKS5UDPReply(frame.Header.Src, frame.Payload)
		relayConn.WriteToUDP(wrapped, sess.clientAddr)
	}
}

func (f *UDPForwarder) selectGateway(ctx context.Context, dstAddr string) (peer.AddrInfo, error) {
	host, _, err := net.SplitHostPort(dstAddr)
	if err == nil {
		ip := net.ParseIP(host)
		if ip != nil {
			if gwID, ok := f.table.Lookup(ip); ok {
				addrs := f.host.Peerstore().Addrs(gwID)
				return peer.AddrInfo{ID: gwID, Addrs: addrs}, nil
			}
		}
	}
	if f.fallback != nil {
		if ai, ok := f.fallback.RemoteGateway(ctx); ok {
			return ai, nil
		}
	}
	return peer.AddrInfo{}, fmt.Errorf("no gateway for %s", dstAddr)
}

func (f *UDPForwarder) removeSession(key string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if sess, ok := f.sessions[key]; ok {
		sess.stream.Close()
		delete(f.sessions, key)
	}
}

func (f *UDPForwarder) cleanupLoop() {
	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()
	for range ticker.C {
		f.mu.Lock()
		for k, sess := range f.sessions {
			if time.Since(sess.lastUse) > 60*time.Second {
				sess.stream.Close()
				delete(f.sessions, k)
			}
		}
		f.mu.Unlock()
	}
}

// SOCKS5 UDP リクエストヘッダのパース (RFC 1928)
// フォーマット: RSV(2) FRAG(1) ATYP(1) DST_ADDR DST_PORT DATA
func parseSOCKS5UDPHeader(data []byte) (payload []byte, dstAddr string, err error) {
	if len(data) < 10 {
		return nil, "", fmt.Errorf("too short: %d", len(data))
	}
	// RSV (2バイト) + FRAG (1バイト) をスキップ
	// FRAG != 0 はフラグメンテーション (未対応)
	if data[2] != 0 {
		return nil, "", fmt.Errorf("fragmented UDP not supported")
	}

	atyp := data[3]
	offset := 4

	switch atyp {
	case 0x01: // IPv4
		if len(data) < offset+4+2 {
			return nil, "", fmt.Errorf("ipv4 truncated")
		}
		ip := net.IP(data[offset : offset+4])
		port := binary.BigEndian.Uint16(data[offset+4 : offset+6])
		dstAddr = fmt.Sprintf("%s:%d", ip, port)
		offset += 6

	case 0x03: // Domain
		dlen := int(data[offset])
		offset++
		if len(data) < offset+dlen+2 {
			return nil, "", fmt.Errorf("domain truncated")
		}
		domain := string(data[offset : offset+dlen])
		port := binary.BigEndian.Uint16(data[offset+dlen : offset+dlen+2])
		dstAddr = fmt.Sprintf("%s:%d", domain, port)
		offset += dlen + 2

	case 0x04: // IPv6
		if len(data) < offset+16+2 {
			return nil, "", fmt.Errorf("ipv6 truncated")
		}
		ip := net.IP(data[offset : offset+16])
		port := binary.BigEndian.Uint16(data[offset+16 : offset+18])
		dstAddr = fmt.Sprintf("[%s]:%d", ip, port)
		offset += 18

	default:
		return nil, "", fmt.Errorf("unknown ATYP: %d", atyp)
	}

	return data[offset:], dstAddr, nil
}

// SOCKS5 UDP レスポンスヘッダの構築
func buildSOCKS5UDPReply(srcAddr string, payload []byte) []byte {
	host, portStr, err := net.SplitHostPort(srcAddr)
	if err != nil {
		host = srcAddr
		portStr = "0"
	}

	var portVal uint16
	fmt.Sscanf(portStr, "%d", &portVal)

	// RSV(2) + FRAG(1) + ATYP(1) + addr + port + payload
	header := []byte{0x00, 0x00, 0x00}

	ip := net.ParseIP(host)
	if ip4 := ip.To4(); ip4 != nil {
		header = append(header, 0x01)
		header = append(header, ip4...)
	} else if ip != nil {
		header = append(header, 0x04)
		header = append(header, ip.To16()...)
	} else {
		header = append(header, 0x03, byte(len(host)))
		header = append(header, []byte(host)...)
	}

	header = append(header, byte(portVal>>8), byte(portVal&0xFF))
	return append(header, payload...)
}
