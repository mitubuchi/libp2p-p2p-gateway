package p2p

import (
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net"
	"sync"
	"time"

	"github.com/libp2p/go-libp2p/core/host"
	"github.com/libp2p/go-libp2p/core/network"
	"github.com/libp2p/go-libp2p/core/protocol"
)

const UDPProtocolID = protocol.ID("/p2p-gateway/udp/1.0.0")

// UDPSessionTimeout は UDP セッションの無通信タイムアウトです。
const UDPSessionTimeout = 60 * time.Second

// UDPHeader は UDP トンネルストリームの先頭に付くヘッダです。
type UDPHeader struct {
	Dst string `json:"dst"` // "host:port"
	Src string `json:"src"` // 送信元 (応答返送用)
}

// UDPFrame は UDP パケット1個分のフレームです。
// ストリーム内フォーマット: [4B length][JSON header][4B payloadLen][payload]
type UDPFrame struct {
	Header  UDPHeader
	Payload []byte
}

// UDPTunnelHandler はリモートゲートウェイからの UDP トンネルストリームを受け取り、
// ローカルネットワークへ UDP パケットとして配送します。
type UDPTunnelHandler struct {
	// replyConns: dst → UDP conn (応答を受け取るためのソケット)
	mu          sync.Mutex
	replyConns  map[string]*udpReplyConn
}

type udpReplyConn struct {
	conn    *net.UDPConn
	stream  network.Stream
	lastUse time.Time
}

func NewUDPTunnelHandler() *UDPTunnelHandler {
	h := &UDPTunnelHandler{
		replyConns: make(map[string]*udpReplyConn),
	}
	go h.cleanupLoop()
	return h
}

func (h *UDPTunnelHandler) Register(host host.Host) {
	host.SetStreamHandler(UDPProtocolID, h.handleStream)
}

// handleStream はリモートゲートウェイからの UDP トンネルストリームを処理します。
func (h *UDPTunnelHandler) handleStream(s network.Stream) {
	defer s.Close()

	for {
		frame, err := readUDPFrame(s)
		if err != nil {
			if err != io.EOF {
				log.Printf("udp tunnel: read frame: %v", err)
			}
			return
		}

		dstAddr, err := net.ResolveUDPAddr("udp", frame.Header.Dst)
		if err != nil {
			log.Printf("udp tunnel: resolve dst %s: %v", frame.Header.Dst, err)
			continue
		}

		// 宛先に UDP パケットを送信
		conn, err := net.DialUDP("udp", nil, dstAddr)
		if err != nil {
			log.Printf("udp tunnel: dial %s: %v", frame.Header.Dst, err)
			continue
		}

		conn.SetDeadline(time.Now().Add(10 * time.Second))
		conn.Write(frame.Payload)

		// 応答を待って stream に返す
		go func(c *net.UDPConn, st network.Stream, dst string) {
			defer c.Close()
			buf := make([]byte, 65535)
			c.SetReadDeadline(time.Now().Add(10 * time.Second))
			n, err := c.Read(buf)
			if err != nil {
				return
			}
			replyFrame := UDPFrame{
				Header:  UDPHeader{Src: dst},
				Payload: buf[:n],
			}
			if err := writeUDPFrame(st, replyFrame); err != nil {
				log.Printf("udp tunnel: write reply: %v", err)
			}
		}(conn, s, frame.Header.Dst)
	}
}

// UDPSession はゲートウェイ側から見た1つの UDP セッションです。
// SOCKS5 UDP ASSOCIATE で確立され、P2P ストリームを通じてリモートへ転送します。
type UDPSession struct {
	localConn  *net.UDPConn  // クライアントからの UDP を受け取るソケット
	stream     network.Stream
	clientAddr *net.UDPAddr  // SOCKS5 クライアントの UDP アドレス
	dstAddr    string
	lastUse    time.Time
	mu         sync.Mutex
}

func (s *UDPSession) Forward(payload []byte, dst string) error {
	frame := UDPFrame{
		Header:  UDPHeader{Dst: dst, Src: s.localConn.LocalAddr().String()},
		Payload: payload,
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.lastUse = time.Now()
	return writeUDPFrame(s.stream, frame)
}

func (s *UDPSession) Close() {
	s.stream.Close()
	s.localConn.Close()
}

// UDPSessionManager はアクティブな UDP セッションを管理します。
type UDPSessionManager struct {
	mu       sync.Mutex
	sessions map[string]*UDPSession // key: "srcIP:srcPort-dstIP:dstPort"
}

func NewUDPSessionManager() *UDPSessionManager {
	m := &UDPSessionManager{
		sessions: make(map[string]*UDPSession),
	}
	go m.cleanupLoop()
	return m
}

func (m *UDPSessionManager) GetOrCreate(key string, create func() (*UDPSession, error)) (*UDPSession, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if s, ok := m.sessions[key]; ok {
		s.lastUse = time.Now()
		return s, nil
	}
	s, err := create()
	if err != nil {
		return nil, err
	}
	m.sessions[key] = s
	return s, nil
}

func (m *UDPSessionManager) cleanupLoop() {
	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()
	for range ticker.C {
		m.mu.Lock()
		for k, s := range m.sessions {
			if time.Since(s.lastUse) > UDPSessionTimeout {
				s.Close()
				delete(m.sessions, k)
				log.Printf("udp session expired: %s", k)
			}
		}
		m.mu.Unlock()
	}
}

func (h *UDPTunnelHandler) cleanupLoop() {
	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()
	for range ticker.C {
		h.mu.Lock()
		for k, rc := range h.replyConns {
			if time.Since(rc.lastUse) > UDPSessionTimeout {
				rc.conn.Close()
				delete(h.replyConns, k)
			}
		}
		h.mu.Unlock()
	}
}

// WriteUDPFrame は UDP フレームをストリームに書き込みます (proxy パッケージから呼ばれる)。
func WriteUDPFrame(s network.Stream, dst, src string, payload []byte) error {
	return writeUDPFrame(s, UDPFrame{
		Header:  UDPHeader{Dst: dst, Src: src},
		Payload: payload,
	})
}

// ReadUDPFrameFromStream は UDP フレームをストリームから読み込みます。
func ReadUDPFrameFromStream(s network.Stream) (UDPFrame, error) {
	return readUDPFrame(s)
}

// フレーム書き込み: [4B headerLen][header JSON][4B payloadLen][payload]
func writeUDPFrame(w io.Writer, f UDPFrame) error {
	hdrData, err := json.Marshal(f.Header)
	if err != nil {
		return err
	}

	buf := make([]byte, 4+len(hdrData)+4+len(f.Payload))
	binary.BigEndian.PutUint32(buf[0:4], uint32(len(hdrData)))
	copy(buf[4:], hdrData)
	binary.BigEndian.PutUint32(buf[4+len(hdrData):], uint32(len(f.Payload)))
	copy(buf[4+len(hdrData)+4:], f.Payload)

	_, err = w.Write(buf)
	return err
}

// フレーム読み込み
func readUDPFrame(r io.Reader) (UDPFrame, error) {
	var frame UDPFrame

	// ヘッダ長
	lenBuf := make([]byte, 4)
	if _, err := io.ReadFull(r, lenBuf); err != nil {
		return frame, err
	}
	hdrLen := binary.BigEndian.Uint32(lenBuf)
	if hdrLen > 4096 {
		return frame, fmt.Errorf("udp header too large: %d", hdrLen)
	}

	// ヘッダ JSON
	hdrData := make([]byte, hdrLen)
	if _, err := io.ReadFull(r, hdrData); err != nil {
		return frame, err
	}
	if err := json.Unmarshal(hdrData, &frame.Header); err != nil {
		return frame, err
	}

	// ペイロード長
	if _, err := io.ReadFull(r, lenBuf); err != nil {
		return frame, err
	}
	payloadLen := binary.BigEndian.Uint32(lenBuf)
	if payloadLen > 65535 {
		return frame, fmt.Errorf("udp payload too large: %d", payloadLen)
	}

	// ペイロード
	if payloadLen > 0 {
		frame.Payload = make([]byte, payloadLen)
		if _, err := io.ReadFull(r, frame.Payload); err != nil {
			return frame, err
		}
	}

	return frame, nil
}
