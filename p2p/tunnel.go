package p2p

import (
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net"
	"time"

	"github.com/libp2p/go-libp2p/core/host"
	"github.com/libp2p/go-libp2p/core/network"
	"github.com/libp2p/go-libp2p/core/protocol"
)

// ProtocolID is the custom protocol for gateway-to-gateway tunneling.
const ProtocolID = protocol.ID("/p2p-gateway/tunnel/1.0.0")

// TunnelHeader is sent at the start of each stream to declare the destination.
type TunnelHeader struct {
	Dst string `json:"dst"` // "host:port"
}

// TunnelHandler handles inbound tunnel streams from a remote gateway.
// It reads the destination, dials it on the local network, and splices.
type TunnelHandler struct{}

func NewTunnelHandler() *TunnelHandler {
	return &TunnelHandler{}
}

func (th *TunnelHandler) Register(h host.Host) {
	h.SetStreamHandler(ProtocolID, th.handleStream)
}

func (th *TunnelHandler) handleStream(s network.Stream) {
	defer s.Close()

	hdr, err := readHeader(s)
	if err != nil {
		log.Printf("tunnel: read header error: %v", err)
		s.Reset()
		return
	}

	conn, err := net.DialTimeout("tcp", hdr.Dst, 10*time.Second)
	if err != nil {
		log.Printf("tunnel: dial %s failed: %v", hdr.Dst, err)
		s.Reset()
		return
	}
	defer conn.Close()

	log.Printf("tunnel: proxying stream → %s", hdr.Dst)
	splice(s, conn)
}

// WriteHeader writes the tunnel header to a stream before sending data.
func WriteHeader(s network.Stream, dst string) error {
	hdr := TunnelHeader{Dst: dst}
	data, err := json.Marshal(hdr)
	if err != nil {
		return err
	}
	buf := make([]byte, 4+len(data))
	binary.BigEndian.PutUint32(buf[:4], uint32(len(data)))
	copy(buf[4:], data)
	_, err = s.Write(buf)
	return err
}

func readHeader(s network.Stream) (*TunnelHeader, error) {
	lenBuf := make([]byte, 4)
	if _, err := io.ReadFull(s, lenBuf); err != nil {
		return nil, fmt.Errorf("read header length: %w", err)
	}
	length := binary.BigEndian.Uint32(lenBuf)
	if length > 4096 {
		return nil, fmt.Errorf("header too large: %d", length)
	}
	data := make([]byte, length)
	if _, err := io.ReadFull(s, data); err != nil {
		return nil, fmt.Errorf("read header body: %w", err)
	}
	var hdr TunnelHeader
	if err := json.Unmarshal(data, &hdr); err != nil {
		return nil, err
	}
	return &hdr, nil
}

// splice bidirectionally copies between a libp2p stream and a net.Conn.
func splice(s network.Stream, conn net.Conn) {
	done := make(chan struct{}, 2)
	go func() {
		io.Copy(conn, s)
		conn.(*net.TCPConn).CloseWrite()
		done <- struct{}{}
	}()
	go func() {
		io.Copy(s, conn)
		s.CloseWrite()
		done <- struct{}{}
	}()
	<-done
	<-done
}
