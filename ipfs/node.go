package ipfs

import (
	"context"
	"fmt"
	"io"
	"log"

	"github.com/ipfs/boxo/bitswap"
	bsnet "github.com/ipfs/boxo/bitswap/network/bsnet"
	"github.com/ipfs/boxo/blockservice"
	"github.com/ipfs/boxo/ipld/merkledag"
	format "github.com/ipfs/go-ipld-format"
	"github.com/ipfs/boxo/ipld/unixfs/importer/balanced"
	"github.com/ipfs/boxo/ipld/unixfs/importer/helpers"
	ufsio "github.com/ipfs/boxo/ipld/unixfs/io"
	"github.com/ipfs/go-cid"
	"github.com/ipfs/go-datastore"
	dsync "github.com/ipfs/go-datastore/sync"
	blockstore "github.com/ipfs/go-ipfs-blockstore"
	chunker "github.com/ipfs/boxo/chunker"

	dht "github.com/libp2p/go-libp2p-kad-dht"
	"github.com/libp2p/go-libp2p/core/host"
	"github.com/libp2p/go-libp2p/core/peer"
	"github.com/multiformats/go-multiaddr"
)

// IPFS bootstrap nodes (公式ノード)
var ipfsBootstrapPeers = []string{
	"/dnsaddr/bootstrap.libp2p.io/p2p/QmNnooDu7bfjPFoTZYxMNLWUQJyrVwtbZg5gBMjTezGAJN",
	"/dnsaddr/bootstrap.libp2p.io/p2p/QmQCU2EcMqAqQPR2i9bChDtGNJchTbq5TbXJJ16u19uLTa",
	"/dnsaddr/bootstrap.libp2p.io/p2p/QmbLHAnMoJPWSCR5Zhtx6BHJX9KiKNN6tpvbUcqanj75Nb",
	"/dnsaddr/bootstrap.libp2p.io/p2p/QmcZf59bWwK5XFi76CZX8cbJ4BhTzzA3gU1ZjYZcYW3dwt",
}

// Node is a lightweight IPFS node that can add/get files on the IPFS network.
type Node struct {
	host       host.Host
	dht        *dht.IpfsDHT
	blockstore blockstore.Blockstore
	bsvc       blockservice.BlockService
	dag        format.DAGService
	bitswap    *bitswap.Bitswap
}

// New creates a lightweight IPFS node using an existing libp2p host.
func New(ctx context.Context, h host.Host) (*Node, error) {
	// DHT をIPFSモード (サーバー) で起動
	kadDHT, err := dht.New(ctx, h,
		dht.Mode(dht.ModeClient),
		dht.ProtocolPrefix("/ipfs"),
	)
	if err != nil {
		return nil, fmt.Errorf("ipfs dht: %w", err)
	}

	if err := kadDHT.Bootstrap(ctx); err != nil {
		return nil, fmt.Errorf("dht bootstrap: %w", err)
	}

	// インメモリブロックストア (実験用)
	ds := dsync.MutexWrap(datastore.NewMapDatastore())
	bs := blockstore.NewBlockstore(ds)
	bs = blockstore.NewIdStore(bs) // inline CID対応

	// Bitswap ネットワーク (ブロック交換プロトコル)
	bsNet := bsnet.NewFromIpfsHost(h)
	bswap := bitswap.New(ctx, bsNet, kadDHT, bs)

	// ブロックサービス (blockstore + bitswap)
	bsvc := blockservice.New(bs, bswap)

	// DAG サービス (MerkleDAG)
	dag := merkledag.NewDAGService(bsvc)

	n := &Node{
		host:       h,
		dht:        kadDHT,
		blockstore: bs,
		bsvc:       bsvc,
		dag:        dag,
		bitswap:    bswap,
	}

	// ブートストラップノードへ接続
	go n.connectBootstrap(ctx)

	return n, nil
}

// Add はデータを IPFS ネットワークに追加し、CID を返します。
func (n *Node) Add(ctx context.Context, r io.Reader) (cid.Cid, error) {
	// UnixFS でファイルを DAG に変換
	params := helpers.DagBuilderParams{
		Dagserv:    n.dag,
		RawLeaves:  true,
		NoCopy:     false,
		Maxlinks:   helpers.DefaultLinksPerBlock,
		CidBuilder: merkledag.V1CidPrefix(),
	}

	db, err := params.New(chunker.NewSizeSplitter(r, chunker.DefaultBlockSize))
	if err != nil {
		return cid.Undef, fmt.Errorf("dag builder: %w", err)
	}

	nd, err := balanced.Layout(db)
	if err != nil {
		return cid.Undef, fmt.Errorf("layout: %w", err)
	}

	log.Printf("IPFS: added block CID=%s", nd.Cid())
	return nd.Cid(), nil
}

// Get は CID からデータを取得します (ローカルまたはネットワーク経由)。
func (n *Node) Get(ctx context.Context, c cid.Cid) (io.ReadCloser, error) {
	nd, err := n.dag.Get(ctx, c)
	if err != nil {
		return nil, fmt.Errorf("dag get %s: %w", c, err)
	}

	r, err := ufsio.NewDagReader(ctx, nd, n.dag)
	if err != nil {
		return nil, fmt.Errorf("dag reader: %w", err)
	}

	return r, nil
}

// Stat は CID の情報を返します。
func (n *Node) Stat(ctx context.Context, c cid.Cid) (string, error) {
	nd, err := n.dag.Get(ctx, c)
	if err != nil {
		return "", fmt.Errorf("get %s: %w", c, err)
	}
	size, err := nd.Size()
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("CID: %s\nSize: %d bytes\nLinks: %d", c, size, len(nd.Links())), nil
}

// PeerID は自ノードのPeer IDを返します。
func (n *Node) PeerID() peer.ID {
	return n.host.ID()
}

func (n *Node) Close() error {
	n.bsvc.Close()
	return n.dht.Close()
}

func (n *Node) connectBootstrap(ctx context.Context) {
	for _, peerAddr := range ipfsBootstrapPeers {
		ma, err := multiaddr.NewMultiaddr(peerAddr)
		if err != nil {
			continue
		}
		ai, err := peer.AddrInfoFromP2pAddr(ma)
		if err != nil {
			continue
		}
		if err := n.host.Connect(ctx, *ai); err != nil {
			log.Printf("IPFS bootstrap %s: %v", ai.ID, err)
		} else {
			log.Printf("IPFS bootstrap connected: %s", ai.ID)
		}
	}
}
