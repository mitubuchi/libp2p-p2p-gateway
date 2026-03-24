package config

import (
	"os"

	"gopkg.in/yaml.v3"
)

type Config struct {
	// Identity
	IdentityKeyFile string `yaml:"identity_key_file"`

	// Listen ports
	ListenTCP  int `yaml:"listen_tcp"`
	ListenQUIC int `yaml:"listen_quic"`

	// Bootstrap / rendezvous
	BootstrapPeers []string `yaml:"bootstrap_peers"`
	RendezvousTag  string   `yaml:"rendezvous_tag"`

	// Remote gateways (IPNS/PeerID ベースのマルチゲートウェイ)
	RemoteGateways []string `yaml:"remote_gateways"` // 接続する相手の PeerID リスト

	// このゲートウェイが担当するサブネット (CIDR形式)
	LocalSubnets []string `yaml:"local_subnets"`

	// IPNS 更新間隔
	IPNSRefreshInterval string `yaml:"ipns_refresh_interval"` // 例: "10m"

	// 後方互換: 単一ゲートウェイ設定 (非推奨)
	RemoteGatewayPeer string `yaml:"remote_gateway_peer"`

	// SOCKS5 proxy (LAN-facing)
	SOCKS5ListenAddr string `yaml:"socks5_listen_addr"`

	// HTTP API サーバー (テストクライアント用)
	APIListenAddr string `yaml:"api_listen_addr"`

	// TCP エコーサーバー (SOCKS5 トンネルテスト用)
	EchoServerAddr string `yaml:"echo_server_addr"`

	// Relay service (enable if this node has a public IP)
	EnableRelayService      bool `yaml:"enable_relay_service"`
	RelayMaxReservations    int  `yaml:"relay_max_reservations"`
	RelayMaxCircuits        int  `yaml:"relay_max_circuits"`
	RelayCircuitDataLimitMB int  `yaml:"relay_circuit_data_limit_mb"`

	// Connection manager
	ConnMgrLowWater  int `yaml:"connmgr_low_water"`
	ConnMgrHighWater int `yaml:"connmgr_high_water"`
}

func DefaultConfig() *Config {
	return &Config{
		IdentityKeyFile:         "identity.key",
		ListenTCP:               4001,
		ListenQUIC:              4001,
		RendezvousTag:           "p2p-gateway-v1",
		SOCKS5ListenAddr:        "0.0.0.0:1080",
		EnableRelayService:      false,
		RelayMaxReservations:    128,
		RelayMaxCircuits:        256,
		RelayCircuitDataLimitMB: 64,
		ConnMgrLowWater:         50,
		ConnMgrHighWater:        100,
		IPNSRefreshInterval:     "10m",
		APIListenAddr:           "127.0.0.1:8080",
		EchoServerAddr:          "127.0.0.1:9999",
		BootstrapPeers: []string{
			// IPFS default bootstrap nodes (public, always available)
			"/dnsaddr/bootstrap.libp2p.io/p2p/QmNnooDu7bfjPFoTZYxMNLWUQJyrVwtbZg5gBMjTezGAJN",
			"/dnsaddr/bootstrap.libp2p.io/p2p/QmQCU2EcMqAqQPR2i9bChDtGNJchTbq5TbXJJ16u19uLTa",
			"/dnsaddr/bootstrap.libp2p.io/p2p/QmbLHAnMoJPWSCR5Zhtx6BHJX9KiKNN6tpvbUcqanj75Nb",
			"/dnsaddr/bootstrap.libp2p.io/p2p/QmcZf59bWwK5XFi76CZX8cbJ4BhTzzA3gU1ZjYZcYW3dwt",
		},
	}
}

func Load(path string) (*Config, error) {
	cfg := DefaultConfig()
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return cfg, nil
		}
		return nil, err
	}
	if err := yaml.Unmarshal(data, cfg); err != nil {
		return nil, err
	}
	return cfg, nil
}
