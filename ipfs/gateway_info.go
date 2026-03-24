package ipfs

import (
	"encoding/json"
	"time"
)

// GatewayInfo はゲートウェイが IPNS に公開する接続・ルート情報です。
type GatewayInfo struct {
	PeerID     string    `json:"peer_id"`
	Multiaddrs []string  `json:"multiaddrs"`
	Subnets    []string  `json:"subnets"`    // このゲートウェイが担当するサブネット (CIDR形式)
	UpdatedAt  time.Time `json:"updated_at"`
	Version    int       `json:"version"`
}

func (g *GatewayInfo) Marshal() ([]byte, error) {
	return json.Marshal(g)
}

func UnmarshalGatewayInfo(data []byte) (*GatewayInfo, error) {
	var info GatewayInfo
	if err := json.Unmarshal(data, &info); err != nil {
		return nil, err
	}
	return &info, nil
}
