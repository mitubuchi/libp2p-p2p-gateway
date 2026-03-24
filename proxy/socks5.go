package proxy

import (
	"encoding/binary"
	"fmt"
	"io"
	"log"
	"net"
	"context"
)

// Dialer is the abstraction used to reach remote destinations via the P2P tunnel.
type Dialer interface {
	DialRemote(ctx context.Context, addr string) (net.Conn, error)
}

// UDPAssociateHandler は SOCKS5 UDP ASSOCIATE コマンドを処理します。
type UDPAssociateHandler interface {
	HandleUDPAssociate(ctx context.Context, controlConn net.Conn) (net.Addr, error)
}

// SOCKS5Server is a minimal SOCKS5 server (RFC 1928) that forwards CONNECT
// and UDP ASSOCIATE requests through the P2P tunnel.
type SOCKS5Server struct {
	listenAddr  string
	dialer      Dialer
	udpHandler  UDPAssociateHandler // nil の場合 UDP 非対応
	listener    net.Listener
}

func NewSOCKS5Server(listenAddr string, d Dialer) *SOCKS5Server {
	return &SOCKS5Server{listenAddr: listenAddr, dialer: d}
}

func (s *SOCKS5Server) SetUDPHandler(h UDPAssociateHandler) {
	s.udpHandler = h
}

func (s *SOCKS5Server) Start(ctx context.Context) error {
	ln, err := net.Listen("tcp", s.listenAddr)
	if err != nil {
		return fmt.Errorf("socks5 listen: %w", err)
	}
	s.listener = ln
	log.Printf("SOCKS5 proxy listening on %s", s.listenAddr)

	go func() {
		<-ctx.Done()
		ln.Close()
	}()

	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go s.handleConn(ctx, conn)
		}
	}()
	return nil
}

func (s *SOCKS5Server) Close() error {
	if s.listener != nil {
		return s.listener.Close()
	}
	return nil
}

func (s *SOCKS5Server) handleConn(ctx context.Context, conn net.Conn) {
	defer conn.Close()

	// --- Handshake ---
	// Read VER + NMETHODS
	buf := make([]byte, 2)
	if _, err := io.ReadFull(conn, buf); err != nil {
		return
	}
	if buf[0] != 0x05 {
		return // not SOCKS5
	}
	methods := make([]byte, buf[1])
	if _, err := io.ReadFull(conn, methods); err != nil {
		return
	}
	// Reply: NO AUTH required
	conn.Write([]byte{0x05, 0x00})

	// --- Request ---
	// VER CMD RSV ATYP
	hdr := make([]byte, 4)
	if _, err := io.ReadFull(conn, hdr); err != nil {
		return
	}
	cmd := hdr[1]
	if cmd != 0x01 && cmd != 0x03 { // CONNECT=1, UDP ASSOCIATE=3
		conn.Write([]byte{0x05, 0x07, 0x00, 0x01, 0, 0, 0, 0, 0, 0})
		return
	}

	dst, err := readAddr(conn, hdr[3])
	if err != nil {
		conn.Write([]byte{0x05, 0x01, 0x00, 0x01, 0, 0, 0, 0, 0, 0})
		return
	}

	// UDP ASSOCIATE
	if cmd == 0x03 {
		if s.udpHandler == nil {
			conn.Write([]byte{0x05, 0x07, 0x00, 0x01, 0, 0, 0, 0, 0, 0})
			return
		}
		relayAddr, err := s.udpHandler.HandleUDPAssociate(ctx, conn)
		if err != nil {
			log.Printf("socks5: udp associate failed: %v", err)
			conn.Write([]byte{0x05, 0x01, 0x00, 0x01, 0, 0, 0, 0, 0, 0})
			return
		}
		// リレーアドレスを応答
		udpAddr := relayAddr.(*net.UDPAddr)
		reply := buildUDPAssociateReply(udpAddr)
		conn.Write(reply)
		// TCP コントロール接続を維持 (切断まで待機)
		io.Copy(io.Discard, conn)
		return
	}

	// TCP CONNECT
	remote, err := s.dialer.DialRemote(ctx, dst)
	if err != nil {
		log.Printf("socks5: dial %s failed: %v", dst, err)
		conn.Write([]byte{0x05, 0x04, 0x00, 0x01, 0, 0, 0, 0, 0, 0})
		return
	}
	defer remote.Close()

	// Reply success
	conn.Write([]byte{0x05, 0x00, 0x00, 0x01, 0, 0, 0, 0, 0, 0})

	// Splice
	done := make(chan struct{}, 2)
	go func() { io.Copy(remote, conn); done <- struct{}{} }()
	go func() { io.Copy(conn, remote); done <- struct{}{} }()
	<-done
}

func readAddr(r io.Reader, atyp byte) (string, error) {
	switch atyp {
	case 0x01: // IPv4
		ip := make([]byte, 4)
		if _, err := io.ReadFull(r, ip); err != nil {
			return "", err
		}
		port, err := readPort(r)
		if err != nil {
			return "", err
		}
		return fmt.Sprintf("%s:%d", net.IP(ip).String(), port), nil

	case 0x03: // Domain name
		lenBuf := make([]byte, 1)
		if _, err := io.ReadFull(r, lenBuf); err != nil {
			return "", err
		}
		domain := make([]byte, lenBuf[0])
		if _, err := io.ReadFull(r, domain); err != nil {
			return "", err
		}
		port, err := readPort(r)
		if err != nil {
			return "", err
		}
		return fmt.Sprintf("%s:%d", string(domain), port), nil

	case 0x04: // IPv6
		ip := make([]byte, 16)
		if _, err := io.ReadFull(r, ip); err != nil {
			return "", err
		}
		port, err := readPort(r)
		if err != nil {
			return "", err
		}
		return fmt.Sprintf("[%s]:%d", net.IP(ip).String(), port), nil

	default:
		return "", fmt.Errorf("unsupported ATYP: %d", atyp)
	}
}

func buildUDPAssociateReply(addr *net.UDPAddr) []byte {
	// VER=5, REP=0(success), RSV=0, ATYP=1(IPv4)
	reply := []byte{0x05, 0x00, 0x00, 0x01}
	ip := addr.IP.To4()
	if ip == nil {
		ip = []byte{0, 0, 0, 0}
	}
	reply = append(reply, ip...)
	reply = append(reply, byte(addr.Port>>8), byte(addr.Port&0xFF))
	return reply
}

func readPort(r io.Reader) (uint16, error) {
	buf := make([]byte, 2)
	if _, err := io.ReadFull(r, buf); err != nil {
		return 0, err
	}
	return binary.BigEndian.Uint16(buf), nil
}
