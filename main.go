package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"log"
	"os"
	"os/signal"
	"syscall"

	"github.com/ipfs/go-cid"

	"libp2p-project/config"
	"libp2p-project/ipfs"
	"libp2p-project/node"
	"libp2p-project/p2p"
	"libp2p-project/util"
)

func main() {
	// サブコマンド
	if len(os.Args) > 1 {
		switch os.Args[1] {
		case "ipfs":
			runIPFS(os.Args[2:])
			return
		case "gateway":
			runGateway(os.Args[2:])
			return
		}
	}

	fmt.Println("Usage:")
	fmt.Println("  gateway   P2P ゲートウェイを起動")
	fmt.Println("  ipfs      IPFS ノードを起動・操作")
	fmt.Println("")
	fmt.Println("Examples:")
	fmt.Println("  go run . gateway --config config.yaml")
	fmt.Println("  go run . ipfs add <file>")
	fmt.Println("  go run . ipfs get <CID>")
	fmt.Println("  go run . ipfs daemon")
}

// runGateway はP2Pゲートウェイを起動します。
func runGateway(args []string) {
	fs := flag.NewFlagSet("gateway", flag.ExitOnError)
	configPath := fs.String("config", "config.yaml", "設定ファイルのパス")
	fs.Parse(args)

	cfg, err := config.Load(*configPath)
	if err != nil {
		log.Fatalf("設定ファイル読み込みエラー: %v", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	gw, err := node.New(ctx, cfg)
	if err != nil {
		log.Fatalf("ゲートウェイ初期化エラー: %v", err)
	}

	if err := gw.Start(ctx); err != nil {
		log.Fatalf("ゲートウェイ起動エラー: %v", err)
	}

	log.Println("Gateway running. Press Ctrl+C to stop.")

	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
	<-quit

	log.Println("Shutting down...")
	cancel()
	gw.Close()
}

// runIPFS は IPFS サブコマンドを処理します。
func runIPFS(args []string) {
	if len(args) == 0 {
		fmt.Println("Usage: ipfs <add|get|daemon> [options]")
		return
	}

	switch args[0] {
	case "daemon":
		runIPFSDaemon(args[1:])
	case "add":
		if len(args) < 2 {
			fmt.Println("Usage: ipfs add <file>")
			return
		}
		runIPFSAdd(args[1])
	case "get":
		if len(args) < 2 {
			fmt.Println("Usage: ipfs get <CID> [output-file]")
			return
		}
		output := ""
		if len(args) >= 3 {
			output = args[2]
		}
		runIPFSGet(args[1], output)
	default:
		fmt.Printf("Unknown ipfs command: %s\n", args[0])
	}
}

func newIPFSNode(ctx context.Context) (*ipfs.Node, error) {
	privKey, err := util.LoadOrCreateKey("ipfs_identity.key")
	if err != nil {
		return nil, err
	}

	cfg := config.DefaultConfig()
	cfg.IdentityKeyFile = "ipfs_identity.key"
	cfg.ListenTCP = 4002
	cfg.ListenQUIC = 4002

	h, err := p2p.BuildHost(ctx, cfg, privKey)
	if err != nil {
		return nil, err
	}

	log.Printf("IPFS Peer ID: %s", h.ID())
	return ipfs.New(ctx, h)
}

// runIPFSDaemon は IPFS ノードをデーモンとして起動します。
func runIPFSDaemon(args []string) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	n, err := newIPFSNode(ctx)
	if err != nil {
		log.Fatalf("IPFS ノード起動失敗: %v", err)
	}
	defer n.Close()

	log.Printf("IPFS デーモン起動中... Peer ID: %s", n.PeerID())
	log.Println("Ctrl+C で停止")

	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
	<-quit
}

// runIPFSAdd はファイルを IPFS に追加します。
func runIPFSAdd(filePath string) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	f, err := os.Open(filePath)
	if err != nil {
		log.Fatalf("ファイルを開けません: %v", err)
	}
	defer f.Close()

	n, err := newIPFSNode(ctx)
	if err != nil {
		log.Fatalf("IPFS ノード起動失敗: %v", err)
	}
	defer n.Close()

	c, err := n.Add(ctx, f)
	if err != nil {
		log.Fatalf("追加失敗: %v", err)
	}

	fmt.Printf("added %s %s\n", c.String(), filePath)
}

// runIPFSGet は CID からファイルを取得します。
func runIPFSGet(cidStr, outputPath string) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	c, err := cid.Decode(cidStr)
	if err != nil {
		log.Fatalf("CID 解析失敗: %v", err)
	}

	n, err := newIPFSNode(ctx)
	if err != nil {
		log.Fatalf("IPFS ノード起動失敗: %v", err)
	}
	defer n.Close()

	log.Printf("取得中: %s", cidStr)

	r, err := n.Get(ctx, c)
	if err != nil {
		log.Fatalf("取得失敗: %v", err)
	}
	defer r.Close()

	var out io.Writer
	if outputPath != "" {
		outFile, err := os.Create(outputPath)
		if err != nil {
			log.Fatalf("出力ファイル作成失敗: %v", err)
		}
		defer outFile.Close()
		out = outFile
		log.Printf("保存先: %s", outputPath)
	} else {
		out = os.Stdout
	}

	if _, err := io.Copy(out, r); err != nil {
		log.Fatalf("書き込みエラー: %v", err)
	}
}
