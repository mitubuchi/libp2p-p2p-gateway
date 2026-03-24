using System.Diagnostics;
using TestClient.Models;
using TestClient.Services;

namespace TestClient;

public partial class MainForm : Form
{
    private readonly GatewayApiClient _api = new();
    private readonly Socks5Tester _socks5 = new();
    private readonly UdpTester _udp = new();
    private System.Windows.Forms.Timer? _autoRefreshTimer;

    public MainForm()
    {
        InitializeComponent();
        SetupAutoRefresh();
    }

    // ===================== 接続バー =====================

    private async void btnConnect_Click(object sender, EventArgs e)
    {
        var url = $"http://{txtApiHost.Text.Trim()}:{txtApiPort.Text.Trim()}";
        _api.SetBaseUrl(url);

        lblStatus.Text = "接続中...";
        lblStatus.ForeColor = Color.Orange;

        var ok = await _api.PingAsync();
        if (ok)
        {
            lblStatus.Text = "● 接続中";
            lblStatus.ForeColor = Color.Green;
            Log($"API 接続成功: {url}");
            await RefreshAllAsync();
        }
        else
        {
            lblStatus.Text = "● 未接続";
            lblStatus.ForeColor = Color.Red;
            Log($"API 接続失敗: {url}");
        }
    }

    private void SetupAutoRefresh()
    {
        _autoRefreshTimer = new System.Windows.Forms.Timer { Interval = 5000 };
        _autoRefreshTimer.Tick += async (_, _) =>
        {
            if (lblStatus.ForeColor == Color.Green)
                await RefreshAllAsync();
        };
        _autoRefreshTimer.Start();
    }

    private async Task RefreshAllAsync()
    {
        await RefreshStatusAsync();
        if (tabControl.SelectedTab == tabRoutes) await RefreshRoutesAsync();
        if (tabControl.SelectedTab == tabPeers) await RefreshPeersAsync();
    }

    // ===================== ステータスタブ =====================

    private async Task RefreshStatusAsync()
    {
        try
        {
            var s = await _api.GetStatusAsync();
            if (s == null) return;

            lblPeerId.Text = s.PeerId;
            lblConnectedPeers.Text = s.ConnectedPeers.ToString();
            lblIpnsStatus.Text = s.IpnsPublished ? "✓ 公開済み" : "未公開";
            lblIpnsStatus.ForeColor = s.IpnsPublished ? Color.Green : Color.Gray;

            var uptime = TimeSpan.FromSeconds(s.UptimeSec);
            lblUptime.Text = $"{(int)uptime.TotalHours:D2}:{uptime.Minutes:D2}:{uptime.Seconds:D2}";

            lstAddrs.Items.Clear();
            foreach (var a in s.ListenAddrs) lstAddrs.Items.Add(a);

            lstSubnets.Items.Clear();
            foreach (var sub in s.LocalSubnets) lstSubnets.Items.Add(sub);
        }
        catch (Exception ex) { Log($"Status error: {ex.Message}"); }
    }

    private async void btnRefreshStatus_Click(object sender, EventArgs e)
        => await RefreshStatusAsync();

    private void btnCopyPeerId_Click(object sender, EventArgs e)
    {
        if (!string.IsNullOrEmpty(lblPeerId.Text))
        {
            Clipboard.SetText(lblPeerId.Text);
            Log($"PeerID をコピーしました: {lblPeerId.Text[..20]}...");
        }
    }

    // ===================== ルートタブ =====================

    private async Task RefreshRoutesAsync()
    {
        try
        {
            var routes = await _api.GetRoutesAsync();
            dgvRoutes.Rows.Clear();
            foreach (var r in routes)
            {
                var status = r.Connected ? "✓ 接続中" : "× 未接続";
                var latency = r.LatencyMs > 0 ? $"{r.LatencyMs} ms" : "-";
                var shortId = r.GatewayId.Length > 20 ? r.GatewayId[..20] + "..." : r.GatewayId;
                dgvRoutes.Rows.Add(r.Subnet, shortId, status, latency);

                var row = dgvRoutes.Rows[dgvRoutes.Rows.Count - 1];
                row.DefaultCellStyle.ForeColor = r.Connected ? Color.Green : Color.Red;
                row.Tag = r.GatewayId; // フル ID を保存
            }
            lblRouteCount.Text = $"{routes.Count} ルート";
        }
        catch (Exception ex) { Log($"Routes error: {ex.Message}"); }
    }

    private async void btnRefreshRoutes_Click(object sender, EventArgs e)
        => await RefreshRoutesAsync();

    // ===================== ピアタブ =====================

    private async Task RefreshPeersAsync()
    {
        try
        {
            var peers = await _api.GetPeersAsync();
            dgvPeers.Rows.Clear();
            foreach (var p in peers)
            {
                var latency = p.LatencyMs > 0 ? $"{p.LatencyMs} ms" : "-";
                var shortId = p.Id.Length > 24 ? p.Id[..24] + "..." : p.Id;
                var addrCount = p.Addrs.Count;
                dgvPeers.Rows.Add(shortId, addrCount, latency);
                dgvPeers.Rows[dgvPeers.Rows.Count - 1].Tag = p;
            }
            lblPeerCount.Text = $"{peers.Count} ピア接続中";
        }
        catch (Exception ex) { Log($"Peers error: {ex.Message}"); }
    }

    private async void btnRefreshPeers_Click(object sender, EventArgs e)
        => await RefreshPeersAsync();

    private void dgvPeers_SelectionChanged(object sender, EventArgs e)
    {
        if (dgvPeers.SelectedRows.Count == 0) return;
        var peer = dgvPeers.SelectedRows[0].Tag as PeerEntry;
        if (peer == null) return;

        lstPeerAddrs.Items.Clear();
        lstPeerAddrs.Items.Add($"ID: {peer.Id}");
        lstPeerAddrs.Items.Add("--- Addresses ---");
        foreach (var a in peer.Addrs) lstPeerAddrs.Items.Add(a);
    }

    // ===================== SOCKS5 テストタブ =====================

    private async void btnTestEcho_Click(object sender, EventArgs e)
    {
        btnTestEcho.Enabled = false;
        btnTestHttp.Enabled = false;
        ClearTestResult();

        var proxyHost = txtSocksHost.Text.Trim();
        var proxyPort = int.Parse(txtSocksPort.Text.Trim());
        var targetHost = txtTargetHost.Text.Trim();
        var targetPort = int.Parse(txtTargetPort.Text.Trim());
        var msg = txtTestMessage.Text.Trim();

        Log($"SOCKS5 エコーテスト開始: proxy={proxyHost}:{proxyPort} target={targetHost}:{targetPort}");
        AppendTestResult($"テスト開始: {DateTime.Now:HH:mm:ss}\n");
        AppendTestResult($"SOCKS5 プロキシ: {proxyHost}:{proxyPort}\n");
        AppendTestResult($"接続先: {targetHost}:{targetPort}\n\n");

        var result = await _socks5.TestEchoAsync(proxyHost, proxyPort, targetHost, targetPort, msg);
        ShowTestResult(result);

        btnTestEcho.Enabled = true;
        btnTestHttp.Enabled = true;
    }

    private async void btnTestHttp_Click(object sender, EventArgs e)
    {
        btnTestEcho.Enabled = false;
        btnTestHttp.Enabled = false;
        ClearTestResult();

        var proxyHost = txtSocksHost.Text.Trim();
        var proxyPort = int.Parse(txtSocksPort.Text.Trim());
        var targetHost = txtTargetHost.Text.Trim();
        var targetPort = int.Parse(txtTargetPort.Text.Trim());

        Log($"SOCKS5 HTTP テスト開始: {targetHost}:{targetPort}");
        AppendTestResult($"HTTP テスト: {targetHost}:{targetPort}\n\n");

        var result = await _socks5.TestHttpAsync(proxyHost, proxyPort, targetHost, targetPort);
        ShowTestResult(result);

        btnTestEcho.Enabled = true;
        btnTestHttp.Enabled = true;
    }

    private async void btnApiEcho_Click(object sender, EventArgs e)
    {
        var msg = txtTestMessage.Text.Trim();
        var resp = await _api.EchoAsync(msg);
        if (resp != null)
        {
            AppendTestResult($"API エコー: \"{resp.Echo}\" ({resp.LatencyMs}ms)\n");
            Log($"API Echo 成功: {resp.LatencyMs}ms");
        }
    }

    private async void btnTestUdpSocks5_Click(object sender, EventArgs e)
    {
        btnTestUdpSocks5.Enabled = false;
        btnTestUdpDirect.Enabled = false;
        ClearTestResult();

        var proxyHost = txtSocksHost.Text.Trim();
        var proxyPort = int.Parse(txtSocksPort.Text.Trim());
        var targetHost = txtTargetHost.Text.Trim();
        var targetPort = int.Parse(txtTargetPort.Text.Trim());
        var msg = txtTestMessage.Text.Trim();

        Log($"UDP SOCKS5 テスト: proxy={proxyHost}:{proxyPort} target={targetHost}:{targetPort}");
        AppendTestResult($"UDP ASSOCIATE テスト開始: {DateTime.Now:HH:mm:ss}\n");
        AppendTestResult($"SOCKS5 プロキシ: {proxyHost}:{proxyPort}\n");
        AppendTestResult($"接続先 (UDP): {targetHost}:{targetPort}\n\n");

        var result = await _udp.TestUdpEchoAsync(proxyHost, proxyPort, targetHost, targetPort, msg);
        ShowUdpTestResult(result);

        btnTestUdpSocks5.Enabled = true;
        btnTestUdpDirect.Enabled = true;
    }

    private async void btnTestUdpDirect_Click(object sender, EventArgs e)
    {
        btnTestUdpSocks5.Enabled = false;
        btnTestUdpDirect.Enabled = false;
        ClearTestResult();

        var targetHost = txtTargetHost.Text.Trim();
        var targetPort = int.Parse(txtTargetPort.Text.Trim());
        var msg = txtTestMessage.Text.Trim();

        Log($"UDP ダイレクトテスト: {targetHost}:{targetPort}");
        AppendTestResult($"UDP ダイレクト送信テスト\n");

        var result = await _udp.TestDirectUdpAsync(targetHost, targetPort, msg);
        ShowUdpTestResult(result);

        btnTestUdpSocks5.Enabled = true;
        btnTestUdpDirect.Enabled = true;
    }

    private void ShowTestResult(Socks5TestResult result)
    {
        if (result.Success)
        {
            AppendTestResult($"✓ 接続成功 ({result.ConnectMs}ms)\n");
            AppendTestResult($"✓ {result.Message}\n");
            AppendTestResult($"  往復遅延: {result.RoundTripMs}ms\n");
            Log($"SOCKS5 テスト成功: RTT={result.RoundTripMs}ms");
        }
        else
        {
            AppendTestResult($"✗ テスト失敗\n");
            AppendTestResult($"  エラー: {result.Error}\n");
            Log($"SOCKS5 テスト失敗: {result.Error}");
        }
    }

    private void ShowUdpTestResult(UdpTestResult result)
    {
        if (result.Success)
        {
            AppendTestResult($"✓ UDP 成功\n");
            AppendTestResult($"  {result.Message}\n");
            AppendTestResult($"  往復遅延: {result.RoundTripMs}ms\n");
            Log($"UDP テスト成功: RTT={result.RoundTripMs}ms");
        }
        else
        {
            AppendTestResult($"✗ UDP テスト失敗\n");
            AppendTestResult($"  エラー: {result.Error}\n");
            Log($"UDP テスト失敗: {result.Error}");
        }
    }

    private void ClearTestResult() => txtTestResult.Clear();
    private void AppendTestResult(string text) => txtTestResult.AppendText(text);

    // ===================== ログ =====================

    private void Log(string msg)
    {
        var line = $"[{DateTime.Now:HH:mm:ss}] {msg}";
        if (txtLog.InvokeRequired)
            txtLog.Invoke(() => { txtLog.AppendText(line + Environment.NewLine); });
        else
            txtLog.AppendText(line + Environment.NewLine);
    }

    private void btnClearLog_Click(object sender, EventArgs e) => txtLog.Clear();

    private async void tabControl_SelectedIndexChanged(object sender, EventArgs e)
    {
        if (tabControl.SelectedTab == tabRoutes) await RefreshRoutesAsync();
        if (tabControl.SelectedTab == tabPeers) await RefreshPeersAsync();
    }
}
