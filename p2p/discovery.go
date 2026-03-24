package p2p

import (
	"context"
	"log"
	"sync"
	"time"

	dht "github.com/libp2p/go-libp2p-kad-dht"
	"github.com/libp2p/go-libp2p/core/host"
	"github.com/libp2p/go-libp2p/core/network"
	"github.com/libp2p/go-libp2p/core/peer"
	"github.com/libp2p/go-libp2p/p2p/discovery/mdns"
	drouting "github.com/libp2p/go-libp2p/p2p/discovery/routing"
	dutil "github.com/libp2p/go-libp2p/p2p/discovery/util"
	"github.com/multiformats/go-multiaddr"

	"libp2p-project/config"
)

// Discovery manages DHT + mDNS peer discovery.
type Discovery struct {
	host host.Host
	dht  *dht.IpfsDHT
	mdns mdns.Service
	cfg  *config.Config

	mu       sync.RWMutex
	gateways map[peer.ID]peer.AddrInfo // discovered remote gateways
}

func NewDiscovery(ctx context.Context, h host.Host, cfg *config.Config) (*Discovery, error) {
	kadDHT, err := dht.New(ctx, h, dht.Mode(dht.ModeAuto))
	if err != nil {
		return nil, err
	}

	d := &Discovery{
		host:     h,
		dht:      kadDHT,
		cfg:      cfg,
		gateways: make(map[peer.ID]peer.AddrInfo),
	}

	return d, nil
}

// Start bootstraps the DHT, starts mDNS, and begins rendezvous discovery.
func (d *Discovery) Start(ctx context.Context) error {
	// Bootstrap DHT
	if err := d.dht.Bootstrap(ctx); err != nil {
		return err
	}

	// Connect to bootstrap peers
	for _, peerAddr := range d.cfg.BootstrapPeers {
		ma, err := multiaddr.NewMultiaddr(peerAddr)
		if err != nil {
			log.Printf("invalid bootstrap peer %s: %v", peerAddr, err)
			continue
		}
		addrInfo, err := peer.AddrInfoFromP2pAddr(ma)
		if err != nil {
			log.Printf("bootstrap peer addr parse error %s: %v", peerAddr, err)
			continue
		}
		go func(ai peer.AddrInfo) {
			if err := d.host.Connect(ctx, ai); err != nil {
				log.Printf("failed to connect to bootstrap peer %s: %v", ai.ID, err)
			} else {
				log.Printf("connected to bootstrap peer %s", ai.ID)
			}
		}(*addrInfo)
	}

	// mDNS for local LAN peer discovery
	svc := mdns.NewMdnsService(d.host, "p2p-gateway", &mdnsNotifee{d: d, ctx: ctx})
	if err := svc.Start(); err != nil {
		log.Printf("mDNS start warning: %v", err)
	} else {
		d.mdns = svc
	}

	// DHT rendezvous loop
	go d.rendezvousLoop(ctx)

	return nil
}

func (d *Discovery) rendezvousLoop(ctx context.Context) {
	routingDiscovery := drouting.NewRoutingDiscovery(d.dht)
	dutil.Advertise(ctx, routingDiscovery, d.cfg.RendezvousTag)
	log.Printf("advertised rendezvous tag: %s", d.cfg.RendezvousTag)

	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()

	for {
		d.findPeers(ctx, routingDiscovery)
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func (d *Discovery) findPeers(ctx context.Context, rd *drouting.RoutingDiscovery) {
	peerCh, err := rd.FindPeers(ctx, d.cfg.RendezvousTag)
	if err != nil {
		log.Printf("FindPeers error: %v", err)
		return
	}
	for p := range peerCh {
		if p.ID == d.host.ID() {
			continue
		}
		d.mu.Lock()
		d.gateways[p.ID] = p
		d.mu.Unlock()

		if d.host.Network().Connectedness(p.ID) != network.Connected {
			go func(ai peer.AddrInfo) {
				if err := d.host.Connect(ctx, ai); err != nil {
					log.Printf("connect to gateway %s failed: %v", ai.ID, err)
				} else {
					log.Printf("connected to remote gateway: %s", ai.ID)
				}
			}(p)
		}
	}
}

// RemoteGateway returns the first known remote gateway peer (excluding self).
func (d *Discovery) RemoteGateway(ctx context.Context) (peer.AddrInfo, bool) {
	d.mu.RLock()
	defer d.mu.RUnlock()
	for _, ai := range d.gateways {
		if ai.ID != d.host.ID() {
			return ai, true
		}
	}
	return peer.AddrInfo{}, false
}

func (d *Discovery) Close() error {
	if d.mdns != nil {
		d.mdns.Close()
	}
	return d.dht.Close()
}

// mdnsNotifee handles local mDNS peer discovery events.
type mdnsNotifee struct {
	d   *Discovery
	ctx context.Context
}

func (n *mdnsNotifee) HandlePeerFound(pi peer.AddrInfo) {
	log.Printf("mDNS: found local peer %s", pi.ID)
	n.d.mu.Lock()
	n.d.gateways[pi.ID] = pi
	n.d.mu.Unlock()
	go func() {
		if err := n.d.host.Connect(n.ctx, pi); err != nil {
			log.Printf("mDNS connect failed: %v", err)
		}
	}()
}
