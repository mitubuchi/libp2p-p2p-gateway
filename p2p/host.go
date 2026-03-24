package p2p

import (
	"context"
	"fmt"

	"github.com/libp2p/go-libp2p"
	"github.com/libp2p/go-libp2p/core/crypto"
	"github.com/libp2p/go-libp2p/core/host"
	"github.com/libp2p/go-libp2p/p2p/net/connmgr"
	relayv2 "github.com/libp2p/go-libp2p/p2p/protocol/circuitv2/relay"

	"libp2p-project/config"
)

// BuildHost constructs the libp2p host with NAT traversal enabled.
func BuildHost(ctx context.Context, cfg *config.Config, privKey crypto.PrivKey) (host.Host, error) {
	cm, err := connmgr.NewConnManager(cfg.ConnMgrLowWater, cfg.ConnMgrHighWater)
	if err != nil {
		return nil, fmt.Errorf("connmgr: %w", err)
	}

	opts := []libp2p.Option{
		libp2p.Identity(privKey),
		libp2p.ListenAddrStrings(
			fmt.Sprintf("/ip4/0.0.0.0/tcp/%d", cfg.ListenTCP),
			fmt.Sprintf("/ip4/0.0.0.0/udp/%d/quic-v1", cfg.ListenQUIC),
			fmt.Sprintf("/ip6/::/tcp/%d", cfg.ListenTCP),
			fmt.Sprintf("/ip6/::/udp/%d/quic-v1", cfg.ListenQUIC),
		),
		libp2p.DefaultSecurity,  // TLS + Noise
		libp2p.DefaultTransports,
		libp2p.DefaultMuxers,    // yamux
		libp2p.ConnectionManager(cm),
		libp2p.NATPortMap(),     // try UPnP / NAT-PMP
		libp2p.EnableRelay(),    // circuit relay v2 client
		libp2p.EnableHolePunching(), // DCUtR
		libp2p.EnableNATService(),   // help peers detect their NAT status
	}

	// Optionally serve as a relay node (for nodes with public IPs)
	if cfg.EnableRelayService {
		relayResources := relayv2.DefaultResources()
		relayResources.MaxReservations = cfg.RelayMaxReservations
		relayResources.MaxCircuits = cfg.RelayMaxCircuits
		opts = append(opts, libp2p.EnableRelayService(
			relayv2.WithResources(relayResources),
		))
	}

	return libp2p.New(opts...)
}
