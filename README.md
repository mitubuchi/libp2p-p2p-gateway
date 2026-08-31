# P2P Gateway マニュアル

> # ⚠️ 実験用です。本番ネットワークで動かさないでください
>
> **Experimental / proof-of-concept. Do NOT run this on a network you care about.**
> Inbound tunnels have no peer authentication and no destination restriction:
> any peer that discovers this node can reach **any host and port on your LAN**.
> See "既知のセキュリティ上の制限" below.
>
> これは libp2p の機能を試すために書いたものであり、**そのまま使える状態ではありません。**
> 隔離された検証用ネットワーク以外では動かさないでください。
>
> ## 既知のセキュリティ上の制限
>
> **受信トンネルに、相手の確認も宛先の確認もありません。**
>
> トンネルの受け口 (`p2p/tunnel.go` の `handleStream`、`p2p/udp_tunnel.go` も同様) は、
> 任意のピアからストリームを受け取り、**ヘッダに書かれた宛先へそのまま接続します**。
>
> ```go
> func (th *TunnelHandler) handleStream(s network.Stream) {
>     hdr, err := readHeader(s)                          // dst は相手が自由に書ける
>     conn, err := net.DialTimeout("tcp", hdr.Dst, ...)  // 確認せずに繋ぐ
>     splice(s, conn)
> }
> ```
>
> `remote_gateways` は自分が**出ていく**先を指定するだけで、受信の制限にはなりません。
>
> ### どこまで届くか
>
> このノードは公開 DHT に自分を広告し (`rendezvous_tag`)、IPFS 公式 bootstrap へ接続します。
> つまり**待ち受けはインターネットに開いています**。ランデブータグを知った相手は
> PeerID を引いて接続し、`192.168.x.x:22` でも `127.0.0.1:8545` でも到達できます。
>
> **`bootstrap_peers: []` にしても公開網から降りられません。** IPFS ノード側
> (`ipfs/node.go`) が公式 bootstrap を独自に持っており、設定とは無関係に接続します
> （実測: `bootstrap_peers: []` の起動でも 30 秒ほどで 150 以上のピアに接続）。
>
> 既定の `rendezvous_tag` は `p2p-gateway-v1` という推測可能な固定値です。
>
> ### 使う場合に実装すべきこと
>
> 用途によって適切な形が変わるため、この実装では方針を決め打ちしていません。
> 組み込む側で、`handleStream` の先頭に**二段の確認**を入れてください。
> 片方だけでは足りません。許可した相手でも、宛先は相手が自由に書けるからです。
>
> 1. **相手の確認** — `s.Conn().RemotePeer()` が許可リストに含まれるか
> 2. **宛先の確認** — `hdr.Dst` の IP が自分の担当サブネット (`local_subnets`) に含まれるか
>    （ホスト名で来た場合は解決したうえで、**解決結果のすべて**が担当内であること。
>    1 つでも外を指す名前を通すと、名前の付け替えで担当外へ誘導されます）
>
> 設定漏れが「全開放」ではなく「全拒否」に倒れるようにしておくことをおすすめします。
> サブネットの判定には `routing.Table` の CIDR 処理をそのまま使えます。
>
> あわせて `rendezvous_tag` は既定値のまま使わず、推測されにくい値にしてください。

## 概要

P2P Gateway は [libp2p](https://libp2p.io/) を基盤とした分散型ネットワークゲートウェイです。
NAT 越え・ファイアウォール越えを自動的に行い、複数拠点のプライベートネットワークを P2P で相互接続します。

### 主な機能

| 機能 | 説明 |
|------|------|
| SOCKS5 プロキシ | TCP / UDP の両方に対応 (RFC 1928) |
| P2P トンネル | ゲートウェイ間の暗号化トンネル (TLS + Noise) |
| 自動ピア探索 | Kademlia DHT + mDNS による自動ピア検出 |
| NAT 越え | UPnP / NAT-PMP / Circuit Relay v2 / DCUtR (Hole Punching) |
| IPNS ルーティング | IPNS を使ったサブネット情報の自動配信 |
| HTTP API | ステータス・ルート・ピア情報の参照 |
| IPFS サブコマンド | ファイルの追加・取得・デーモン起動 |

---

## アーキテクチャ

```
拠点 A                                    拠点 B
┌─────────────────────────┐              ┌─────────────────────────┐
│  クライアント            │              │  サーバー / デバイス     │
│  (ブラウザ, curl等)      │              │  192.168.1.x            │
└────────┬────────────────┘              └────────────┬────────────┘
         │ SOCKS5 (1080)                              │ TCP/UDP
┌────────▼────────────────┐   P2P Tunnel  ┌──────────▼────────────┐
│  Gateway A               │◄────────────►│  Gateway B             │
│  SOCKS5: 0.0.0.0:1080   │  /p2p-gateway │  local_subnets:        │
│  local_subnets: []       │  /tunnel/1.0  │    - 192.168.1.0/24   │
└─────────────────────────┘              └───────────────────────┘
         ↕ libp2p (TCP:4001, QUIC:4001)
     IPFS DHT / mDNS / IPNS
```

**動作フロー:**
1. 各ゲートウェイは自分が担当するサブネット (`local_subnets`) を IPNS に公開
2. リモートゲートウェイは定期的に IPNS を解決してルーティングテーブルを更新
3. クライアントが SOCKS5 経由で `192.168.1.10:80` へ接続
4. ゲートウェイ A がルーティングテーブルを参照し、対応するゲートウェイ B へ P2P トンネルで転送
5. ゲートウェイ B がローカルネットワーク上の `192.168.1.10:80` へ接続

---

## インストール・ビルド

### 必要要件

- Go 1.26.1 以上

### ソースからビルド

```bash
git clone <repository>
cd libp2p-project
go build -o p2pgateway .
```

---

## プラットフォーム別ビルド手順

### Windows (x86_64)

```powershell
go build -o p2pgateway.exe .
```

### Linux (x86_64)

```bash
go build -o p2pgateway .
```

### Linux (ARM64) - Raspberry Pi 3/4/5 向けクロスコンパイル

Windows / Linux / macOS から Raspberry Pi 用バイナリを生成:

```bash
CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -o p2pgateway-linux-arm64 .
```

生成したバイナリを Raspberry Pi へ転送:

```bash
scp p2pgateway-linux-arm64 pi@raspberrypi.local:~/p2pgateway
ssh pi@raspberrypi.local "chmod +x ~/p2pgateway"
```

### Linux (ARM32) - Raspberry Pi 2 / Zero 向けクロスコンパイル

```bash
CGO_ENABLED=0 GOOS=linux GOARCH=arm GOARM=7 go build -o p2pgateway-linux-arm .
```

### macOS (Apple Silicon)

```bash
GOOS=darwin GOARCH=arm64 go build -o p2pgateway-mac-arm64 .
```

### macOS (Intel)

```bash
GOOS=darwin GOARCH=amd64 go build -o p2pgateway-mac-amd64 .
```

### Raspberry Pi 上で直接コンパイルする場合

Pi 上に Go をインストールしてビルド:

```bash
# Go のインストール (ARM64 / Pi 3,4,5)
wget https://go.dev/dl/go1.26.1.linux-arm64.tar.gz
sudo tar -C /usr/local -xzf go1.26.1.linux-arm64.tar.gz
echo 'export PATH=$PATH:/usr/local/go/bin' >> ~/.bashrc
source ~/.bashrc

# ビルド
go build -o p2pgateway .
```

> **注意:** `apt install golang` は古いバージョンが入るため使用しないこと。

---

## 設定ファイル (config.yaml)

設定ファイルが存在しない場合はデフォルト値が使用されます。

### 最小構成 (クライアント側 / Gateway A)

```yaml
identity_key_file: identity.key
listen_tcp: 4001
listen_quic: 4001
socks5_listen_addr: "0.0.0.0:1080"
api_listen_addr: "127.0.0.1:8080"
rendezvous_tag: "my-network-v1"

# 接続するリモートゲートウェイの PeerID
remote_gateways:
  - "12D3KooW..."  # Gateway B の PeerID

bootstrap_peers:
  - "/dnsaddr/bootstrap.libp2p.io/p2p/QmNnooDu7bfjPFoTZYxMNLWUQJyrVwtbZg5gBMjTezGAJN"
  - "/dnsaddr/bootstrap.libp2p.io/p2p/QmQCU2EcMqAqQPR2i9bChDtGNJchTbq5TbXJJ16u19uLTa"
```

### サーバー側構成 (Gateway B / 拠点側)

```yaml
identity_key_file: identity.key
listen_tcp: 4001
listen_quic: 4001
socks5_listen_addr: "0.0.0.0:1080"
api_listen_addr: "127.0.0.1:8080"
rendezvous_tag: "my-network-v1"

# このゲートウェイが担当するサブネット
local_subnets:
  - "192.168.1.0/24"
  - "10.0.0.0/8"

# IPNS 更新間隔
ipns_refresh_interval: "10m"

bootstrap_peers:
  - "/dnsaddr/bootstrap.libp2p.io/p2p/QmNnooDu7bfjPFoTZYxMNLWUQJyrVwtbZg5gBMjTezGAJN"
  - "/dnsaddr/bootstrap.libp2p.io/p2p/QmQCU2EcMqAqQPR2i9bChDtGNJchTbq5TbXJJ16u19uLTa"
```

### リレーサービス有効構成 (公開IPを持つノード向け)

パブリック IP を持つサーバーをリレーとして機能させる場合:

```yaml
enable_relay_service: true
relay_max_reservations: 128
relay_max_circuits: 256
relay_circuit_data_limit_mb: 64
```

### 全設定項目一覧

| パラメータ | デフォルト値 | 説明 |
|-----------|------------|------|
| `identity_key_file` | `identity.key` | 秘密鍵ファイルのパス (初回起動時自動生成) |
| `listen_tcp` | `4001` | TCP リッスンポート |
| `listen_quic` | `4001` | QUIC リッスンポート |
| `socks5_listen_addr` | `0.0.0.0:1080` | SOCKS5 プロキシアドレス |
| `api_listen_addr` | `127.0.0.1:8080` | HTTP API アドレス |
| `echo_server_addr` | `127.0.0.1:9999` | TCP エコーサーバー (テスト用) |
| `rendezvous_tag` | `p2p-gateway-v1` | ランデブーポイント識別子 |
| `bootstrap_peers` | IPFS 公式ノード | DHT ブートストラップピア |
| `remote_gateways` | `[]` | 接続するリモートゲートウェイ PeerID リスト |
| `local_subnets` | `[]` | このゲートウェイが担当するサブネット (CIDR) |
| `ipns_refresh_interval` | `10m` | IPNS 更新間隔 |
| `enable_relay_service` | `false` | リレーサービスの有効化 |
| `relay_max_reservations` | `128` | リレー最大予約数 |
| `relay_max_circuits` | `256` | リレー最大サーキット数 |
| `relay_circuit_data_limit_mb` | `64` | サーキットあたりのデータ上限 (MB) |
| `connmgr_low_water` | `50` | 接続マネージャー 低水準 |
| `connmgr_high_water` | `100` | 接続マネージャー 高水準 |
| `remote_gateway_peer` | `""` | 単一ゲートウェイ指定 (非推奨) |

---

## 起動方法

### Gateway モード

```bash
./p2pgateway gateway --config config.yaml
```

起動時のログ例:
```
Peer ID: 12D3KooWAbCd...
  listening on: /ip4/0.0.0.0/tcp/4001/p2p/12D3KooW...
  listening on: /ip4/0.0.0.0/udp/4001/quic-v1/p2p/12D3KooW...
SOCKS5 proxy listening on 0.0.0.0:1080
API server listening on 127.0.0.1:8080
connected to bootstrap peer QmNnooDu7...
advertised rendezvous tag: my-network-v1
IPNS: self published (subnets=[192.168.1.0/24])
Gateway running. Press Ctrl+C to stop.
```

### IPFS サブコマンド

```bash
# IPFS デーモン起動
./p2pgateway ipfs daemon

# ファイルを IPFS に追加
./p2pgateway ipfs add <ファイルパス>

# CID からファイルを取得
./p2pgateway ipfs get <CID> [出力ファイル]
```

---

## HTTP API リファレンス

ベース URL: `http://127.0.0.1:8080`

### GET /api/status

ゲートウェイの現在状態を返します。

```bash
curl http://127.0.0.1:8080/api/status
```

```json
{
  "peer_id": "12D3KooWAbCd...",
  "listen_addrs": [
    "/ip4/192.168.0.10/tcp/4001/p2p/12D3KooW..."
  ],
  "connected_peers": 3,
  "local_subnets": ["192.168.1.0/24"],
  "ipns_published": true,
  "uptime_sec": 120,
  "updated_at": "2026-03-21T12:00:00Z"
}
```

### GET /api/routes

ルーティングテーブルを返します。

```bash
curl http://127.0.0.1:8080/api/routes
```

```json
[
  {
    "subnet": "192.168.1.0/24",
    "gateway_id": "12D3KooWXyZa...",
    "connected": true,
    "latency_ms": 42
  }
]
```

### GET /api/peers

接続中のピア一覧を返します。

```bash
curl http://127.0.0.1:8080/api/peers
```

```json
[
  {
    "id": "12D3KooWXyZa...",
    "addrs": ["/ip4/203.0.113.1/tcp/4001"],
    "latency_ms": 42
  }
]
```

### GET /api/ping?peer=\<PeerID\>

指定ピアへの接続状態とレイテンシを返します。

```bash
curl "http://127.0.0.1:8080/api/ping?peer=12D3KooWXyZa..."
```

```json
{
  "peer_id": "12D3KooWXyZa...",
  "connected": true,
  "latency_ms": 42
}
```

### POST /api/echo

エコーテスト (レイテンシ測定用)。

```bash
curl -X POST http://127.0.0.1:8080/api/echo \
  -H "Content-Type: application/json" \
  -d '{"message": "hello"}'
```

```json
{
  "echo": "hello",
  "latency_ms": 0
}
```

---

## SOCKS5 プロキシの使い方

### curl

```bash
curl --socks5 127.0.0.1:1080 http://192.168.1.10/
```

### wget

```bash
wget -e "socks_proxy=127.0.0.1:1080" http://192.168.1.10/
```

### ブラウザ (Firefox)

設定 → ネットワーク設定 → 手動でプロキシを設定:
- SOCKS Host: `127.0.0.1`
- Port: `1080`
- SOCKS v5 を選択

### SSH (ProxyCommand)

```bash
ssh -o ProxyCommand='nc -x 127.0.0.1:1080 %h %p' user@192.168.1.10
```

### SSH クライアント設定 (~/.ssh/config)

```
Host remote-host
    HostName 192.168.1.10
    User user
    ProxyCommand nc -x 127.0.0.1:1080 %h %p
```

### Python (requests)

```python
import requests

proxies = {
    "http": "socks5h://127.0.0.1:1080",
    "https": "socks5h://127.0.0.1:1080",
}
r = requests.get("http://192.168.1.10/", proxies=proxies)
```

---

## プラットフォーム別 運用ガイド

### Windows

**サービスとして自動起動 (NSSM 使用)**

```powershell
# NSSM をダウンロード (https://nssm.cc/)
nssm install P2PGateway "C:\p2pgateway\p2pgateway.exe"
nssm set P2PGateway AppParameters "gateway --config C:\p2pgateway\config.yaml"
nssm set P2PGateway AppDirectory "C:\p2pgateway"
nssm start P2PGateway
```

**ファイアウォール設定**

```powershell
# TCP 4001 と UDP 4001 を開放
New-NetFirewallRule -DisplayName "P2PGateway" -Direction Inbound `
  -Protocol TCP -LocalPort 4001 -Action Allow
New-NetFirewallRule -DisplayName "P2PGateway-QUIC" -Direction Inbound `
  -Protocol UDP -LocalPort 4001 -Action Allow
```

---

### Linux (systemd)

**/etc/systemd/system/p2pgateway.service**

```ini
[Unit]
Description=P2P Gateway
After=network-online.target
Wants=network-online.target

[Service]
Type=simple
User=p2pgw
WorkingDirectory=/opt/p2pgateway
ExecStart=/opt/p2pgateway/p2pgateway gateway --config /opt/p2pgateway/config.yaml
Restart=on-failure
RestartSec=5

[Install]
WantedBy=multi-user.target
```

```bash
sudo useradd -r -s /bin/false p2pgw
sudo mkdir -p /opt/p2pgateway
sudo cp p2pgateway /opt/p2pgateway/
sudo cp config.yaml /opt/p2pgateway/
sudo chown -R p2pgw:p2pgw /opt/p2pgateway

sudo systemctl daemon-reload
sudo systemctl enable p2pgateway
sudo systemctl start p2pgateway
sudo systemctl status p2pgateway
```

**ファイアウォール (ufw)**

```bash
sudo ufw allow 4001/tcp
sudo ufw allow 4001/udp
```

---

### Raspberry Pi

Raspberry Pi 3/4/5 を拠点側ゲートウェイとして使用する構成です。

**1. バイナリを転送**

Windows でクロスコンパイルして Pi に転送:

```bash
# Windows 側でビルド
CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -o p2pgateway-linux-arm64 .

# Pi に転送
scp p2pgateway-linux-arm64 pi@raspberrypi.local:~/p2pgateway
scp config.yaml pi@raspberrypi.local:~/config.yaml
```

**2. Pi 側でセットアップ**

```bash
chmod +x ~/p2pgateway
mkdir -p ~/p2pgateway-data
mv ~/p2pgateway ~/p2pgateway-data/
mv ~/config.yaml ~/p2pgateway-data/
```

**3. systemd サービスとして登録**

```bash
sudo tee /etc/systemd/system/p2pgateway.service > /dev/null << 'EOF'
[Unit]
Description=P2P Gateway
After=network-online.target
Wants=network-online.target

[Service]
Type=simple
User=pi
WorkingDirectory=/home/pi/p2pgateway-data
ExecStart=/home/pi/p2pgateway-data/p2pgateway gateway --config config.yaml
Restart=on-failure
RestartSec=10

[Install]
WantedBy=multi-user.target
EOF

sudo systemctl daemon-reload
sudo systemctl enable p2pgateway
sudo systemctl start p2pgateway
```

**4. ログ確認**

```bash
journalctl -u p2pgateway -f
```

**5. Raspberry Pi Zero / Zero 2W (ARM32) の場合**

```bash
# Windows 側でビルド
CGO_ENABLED=0 GOOS=linux GOARCH=arm GOARM=6 go build -o p2pgateway-linux-armv6 .
```

> **注意:** Zero は RAM が 512MB しかないため、`connmgr_high_water` を低めに設定することを推奨します (例: `30`)。

---

### macOS

**Homebrew + launchd で自動起動**

```bash
mkdir -p ~/Library/LaunchAgents
cat > ~/Library/LaunchAgents/com.p2pgateway.plist << 'EOF'
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN"
  "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
  <key>Label</key>
  <string>com.p2pgateway</string>
  <key>ProgramArguments</key>
  <array>
    <string>/usr/local/bin/p2pgateway</string>
    <string>gateway</string>
    <string>--config</string>
    <string>/usr/local/etc/p2pgateway/config.yaml</string>
  </array>
  <key>WorkingDirectory</key>
  <string>/usr/local/etc/p2pgateway</string>
  <key>RunAtLoad</key>
  <true/>
  <key>KeepAlive</key>
  <true/>
  <key>StandardOutPath</key>
  <string>/usr/local/var/log/p2pgateway.log</string>
  <key>StandardErrorPath</key>
  <string>/usr/local/var/log/p2pgateway.log</string>
</dict>
</plist>
EOF

launchctl load ~/Library/LaunchAgents/com.p2pgateway.plist
```

---

## 典型的なデプロイ構成

### 構成例: 自宅 ↔ VPS ↔ オフィス

```
自宅 PC                   VPS (公開IP)              オフィス Raspberry Pi
192.168.10.x              203.0.113.1               192.168.1.x

Gateway A                 Relay Node                Gateway B
socks5: :1080             enable_relay: true        local_subnets:
                          listen_tcp: 4001            - 192.168.1.0/24
```

**Relay Node (VPS) の config.yaml:**
```yaml
listen_tcp: 4001
listen_quic: 4001
enable_relay_service: true
relay_max_reservations: 128
relay_max_circuits: 256
```

**Gateway B (Raspberry Pi) の config.yaml:**
```yaml
listen_tcp: 4001
listen_quic: 4001
local_subnets:
  - "192.168.1.0/24"
rendezvous_tag: "my-home-net-v1"
ipns_refresh_interval: "5m"
bootstrap_peers:
  - "/ip4/203.0.113.1/tcp/4001/p2p/<VPS の PeerID>"
```

**Gateway A (自宅PC) の config.yaml:**
```yaml
listen_tcp: 4001
listen_quic: 4001
socks5_listen_addr: "127.0.0.1:1080"
rendezvous_tag: "my-home-net-v1"
remote_gateways:
  - "<Gateway B の PeerID>"
bootstrap_peers:
  - "/ip4/203.0.113.1/tcp/4001/p2p/<VPS の PeerID>"
```

---

## トラブルシューティング

### ピアに接続できない

1. ファイアウォールで TCP/UDP 4001 が開放されているか確認
2. `rendezvous_tag` が両側で同じか確認
3. `bootstrap_peers` が到達可能か確認

```bash
# ポート疎通確認
curl http://127.0.0.1:8080/api/peers
```

### IPNS が公開されない

- インターネット接続があり、bootstrap peer に接続できているか確認
- `/api/status` の `ipns_published` が `true` になるまで 30 秒程度待つ

### SOCKS5 経由で接続できない

1. ルーティングテーブルを確認:
   ```bash
   curl http://127.0.0.1:8080/api/routes
   ```
2. リモートゲートウェイの `local_subnets` に対象サブネットが含まれているか確認
3. リモートゲートウェイへの接続状態を確認 (`connected: true` になっているか)

### Raspberry Pi でメモリ不足

`config.yaml` で接続数を制限:
```yaml
connmgr_low_water: 10
connmgr_high_water: 20
```

---

## セキュリティ

- すべての P2P 通信は **TLS 1.3 または Noise プロトコル** で暗号化されます
- 各ノードは Ed25519 秘密鍵 (`identity.key`) で認証されます
- `identity.key` は機密情報です。バックアップし、外部に漏らさないようにしてください
- `socks5_listen_addr` を `127.0.0.1:1080` にすることで、ローカルホストのみからアクセスを限定できます
- `api_listen_addr` はデフォルトで `127.0.0.1:8080` (ローカルのみ) です

---

## ライセンス・依存ライブラリ

主な依存ライブラリ:

| ライブラリ | 用途 |
|-----------|------|
| `github.com/libp2p/go-libp2p` | P2P ネットワーク基盤 |
| `github.com/libp2p/go-libp2p-kad-dht` | Kademlia DHT によるピア探索 |
| `github.com/ipfs/boxo` | IPFS / IPNS 機能 |
| `github.com/quic-go/quic-go` | QUIC トランスポート |
| `github.com/pion/webrtc` | WebRTC (将来の拡張用) |
| `gopkg.in/yaml.v3` | YAML 設定ファイル |
