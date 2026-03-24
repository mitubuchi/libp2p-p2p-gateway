namespace TestClient;

partial class MainForm
{
    private System.ComponentModel.IContainer components = null;

    // 接続バー
    private Label label1, label2;
    private TextBox txtApiHost, txtApiPort;
    private Button btnConnect;
    private Label lblStatus;

    // タブコントロール
    private TabControl tabControl;
    private TabPage tabStatus, tabRoutes, tabPeers, tabTest, tabLog;

    // ステータスタブ
    private Label lblPeerIdLbl, lblPeerId, lblCPLbl, lblConnectedPeers;
    private Label lblIpnsLbl, lblIpnsStatus, lblUptimeLbl, lblUptime;
    private Label lblAddrsLbl, lblSubnetsLbl;
    private ListBox lstAddrs, lstSubnets;
    private Button btnRefreshStatus, btnCopyPeerId;

    // ルートタブ
    private DataGridView dgvRoutes;
    private Button btnRefreshRoutes;
    private Label lblRouteCount;

    // ピアタブ
    private DataGridView dgvPeers;
    private ListBox lstPeerAddrs;
    private Button btnRefreshPeers;
    private Label lblPeerCount;

    // テストタブ
    private GroupBox grpProxy, grpTarget, grpResult;
    private Label lblSocksHost, lblSocksPort, lblTargetHost, lblTargetPort, lblMsg;
    private TextBox txtSocksHost, txtSocksPort, txtTargetHost, txtTargetPort, txtTestMessage;
    private Button btnTestEcho, btnTestHttp, btnApiEcho, btnTestUdpSocks5, btnTestUdpDirect;
    private TextBox txtTestResult;

    // ログタブ
    private TextBox txtLog;
    private Button btnClearLog;

    protected override void Dispose(bool disposing)
    {
        if (disposing && components != null) components.Dispose();
        base.Dispose(disposing);
    }

    private void InitializeComponent()
    {
        this.SuspendLayout();

        // フォーム
        this.Text = "P2P Gateway テストクライアント";
        this.Size = new Size(900, 680);
        this.MinimumSize = new Size(800, 600);
        this.Font = new Font("Yu Gothic UI", 9F);

        // === 接続バー ===
        var pnlTop = new Panel { Dock = DockStyle.Top, Height = 44, Padding = new Padding(8, 8, 8, 4) };

        label1 = new Label { Text = "API アドレス:", AutoSize = true, Left = 10, Top = 14 };
        txtApiHost = new TextBox { Text = "127.0.0.1", Width = 130, Left = 90, Top = 11 };
        label2 = new Label { Text = ":", AutoSize = true, Left = 224, Top = 14 };
        txtApiPort = new TextBox { Text = "8080", Width = 55, Left = 232, Top = 11 };
        btnConnect = new Button { Text = "接続", Width = 70, Left = 296, Top = 10, Height = 26 };
        lblStatus = new Label { Text = "● 未接続", AutoSize = true, Left = 380, Top = 14, ForeColor = Color.Red };

        btnConnect.Click += btnConnect_Click;

        pnlTop.Controls.AddRange(new Control[] { label1, txtApiHost, label2, txtApiPort, btnConnect, lblStatus });

        // === タブコントロール ===
        tabControl = new TabControl { Dock = DockStyle.Fill };
        tabControl.SelectedIndexChanged += tabControl_SelectedIndexChanged;

        tabStatus = new TabPage("ステータス");
        tabRoutes = new TabPage("ルートテーブル");
        tabPeers = new TabPage("接続ピア");
        tabTest = new TabPage("SOCKS5 テスト");
        tabLog = new TabPage("ログ");

        tabControl.TabPages.AddRange(new[] { tabStatus, tabRoutes, tabPeers, tabTest, tabLog });

        BuildStatusTab();
        BuildRoutesTab();
        BuildPeersTab();
        BuildTestTab();
        BuildLogTab();

        var pnlMain = new Panel { Dock = DockStyle.Fill };
        pnlMain.Controls.Add(tabControl);

        this.Controls.Add(pnlMain);
        this.Controls.Add(pnlTop);

        this.ResumeLayout();
    }

    private void BuildStatusTab()
    {
        var p = tabStatus;
        p.Padding = new Padding(8);

        // Peer ID
        lblPeerIdLbl = new Label { Text = "Peer ID:", Left = 10, Top = 16, AutoSize = true };
        lblPeerId = new Label { Text = "(未接続)", Left = 90, Top = 16, Width = 680, ForeColor = Color.DarkBlue, Font = new Font("Consolas", 8.5F) };
        btnCopyPeerId = new Button { Text = "コピー", Left = 770, Top = 12, Width = 60, Height = 24 };
        btnCopyPeerId.Click += btnCopyPeerId_Click;

        lblCPLbl = new Label { Text = "接続ピア数:", Left = 10, Top = 50, AutoSize = true };
        lblConnectedPeers = new Label { Text = "0", Left = 90, Top = 50, AutoSize = true, Font = new Font("Yu Gothic UI", 12F, FontStyle.Bold), ForeColor = Color.DarkGreen };

        lblIpnsLbl = new Label { Text = "IPNS:", Left = 200, Top = 50, AutoSize = true };
        lblIpnsStatus = new Label { Text = "未公開", Left = 250, Top = 50, AutoSize = true };

        lblUptimeLbl = new Label { Text = "稼働時間:", Left = 400, Top = 50, AutoSize = true };
        lblUptime = new Label { Text = "00:00:00", Left = 470, Top = 50, AutoSize = true };

        lblAddrsLbl = new Label { Text = "Listen アドレス:", Left = 10, Top = 90, AutoSize = true };
        lstAddrs = new ListBox { Left = 10, Top = 110, Width = 560, Height = 130, Font = new Font("Consolas", 8F) };

        lblSubnetsLbl = new Label { Text = "担当サブネット:", Left = 590, Top = 90, AutoSize = true };
        lstSubnets = new ListBox { Left = 590, Top = 110, Width = 250, Height = 130 };

        btnRefreshStatus = new Button { Text = "更新", Left = 10, Top = 255, Width = 80, Height = 28 };
        btnRefreshStatus.Click += btnRefreshStatus_Click;

        p.Controls.AddRange(new Control[] {
            lblPeerIdLbl, lblPeerId, btnCopyPeerId,
            lblCPLbl, lblConnectedPeers,
            lblIpnsLbl, lblIpnsStatus,
            lblUptimeLbl, lblUptime,
            lblAddrsLbl, lstAddrs,
            lblSubnetsLbl, lstSubnets,
            btnRefreshStatus
        });
    }

    private void BuildRoutesTab()
    {
        var p = tabRoutes;

        dgvRoutes = new DataGridView
        {
            Dock = DockStyle.Fill,
            AllowUserToAddRows = false,
            ReadOnly = true,
            SelectionMode = DataGridViewSelectionMode.FullRowSelect,
            AutoSizeColumnsMode = DataGridViewAutoSizeColumnsMode.Fill,
            RowHeadersVisible = false,
            BackgroundColor = Color.White
        };
        dgvRoutes.Columns.Add(new DataGridViewTextBoxColumn { HeaderText = "サブネット", FillWeight = 25 });
        dgvRoutes.Columns.Add(new DataGridViewTextBoxColumn { HeaderText = "ゲートウェイ PeerID", FillWeight = 45 });
        dgvRoutes.Columns.Add(new DataGridViewTextBoxColumn { HeaderText = "状態", FillWeight = 15 });
        dgvRoutes.Columns.Add(new DataGridViewTextBoxColumn { HeaderText = "レイテンシ", FillWeight = 15 });

        var pnlBottom = new Panel { Dock = DockStyle.Bottom, Height = 40 };
        btnRefreshRoutes = new Button { Text = "更新", Left = 8, Top = 8, Width = 80, Height = 26 };
        btnRefreshRoutes.Click += btnRefreshRoutes_Click;
        lblRouteCount = new Label { Text = "0 ルート", Left = 100, Top = 12, AutoSize = true };
        pnlBottom.Controls.AddRange(new Control[] { btnRefreshRoutes, lblRouteCount });

        p.Controls.Add(dgvRoutes);
        p.Controls.Add(pnlBottom);
    }

    private void BuildPeersTab()
    {
        var p = tabPeers;

        var split = new SplitContainer { Dock = DockStyle.Fill, Orientation = Orientation.Horizontal, SplitterDistance = 220 };

        dgvPeers = new DataGridView
        {
            Dock = DockStyle.Fill,
            AllowUserToAddRows = false,
            ReadOnly = true,
            SelectionMode = DataGridViewSelectionMode.FullRowSelect,
            AutoSizeColumnsMode = DataGridViewAutoSizeColumnsMode.Fill,
            RowHeadersVisible = false,
            BackgroundColor = Color.White
        };
        dgvPeers.Columns.Add(new DataGridViewTextBoxColumn { HeaderText = "Peer ID", FillWeight = 60 });
        dgvPeers.Columns.Add(new DataGridViewTextBoxColumn { HeaderText = "アドレス数", FillWeight = 20 });
        dgvPeers.Columns.Add(new DataGridViewTextBoxColumn { HeaderText = "レイテンシ", FillWeight = 20 });
        dgvPeers.SelectionChanged += dgvPeers_SelectionChanged;

        lstPeerAddrs = new ListBox { Dock = DockStyle.Fill, Font = new Font("Consolas", 8F) };

        var pnlBtm = new Panel { Dock = DockStyle.Bottom, Height = 38 };
        btnRefreshPeers = new Button { Text = "更新", Left = 8, Top = 7, Width = 80, Height = 26 };
        btnRefreshPeers.Click += btnRefreshPeers_Click;
        lblPeerCount = new Label { Text = "0 ピア", Left = 100, Top = 12, AutoSize = true };
        pnlBtm.Controls.AddRange(new Control[] { btnRefreshPeers, lblPeerCount });

        split.Panel1.Controls.Add(dgvPeers);
        split.Panel1.Controls.Add(pnlBtm);
        split.Panel2.Controls.Add(lstPeerAddrs);

        p.Controls.Add(split);
    }

    private void BuildTestTab()
    {
        var p = tabTest;
        p.Padding = new Padding(8);

        // プロキシ設定
        grpProxy = new GroupBox { Text = "SOCKS5 プロキシ", Left = 8, Top = 8, Width = 340, Height = 80 };
        lblSocksHost = new Label { Text = "ホスト:", Left = 10, Top = 28, AutoSize = true };
        txtSocksHost = new TextBox { Text = "127.0.0.1", Left = 60, Top = 25, Width = 160 };
        lblSocksPort = new Label { Text = "ポート:", Left = 230, Top = 28, AutoSize = true };
        txtSocksPort = new TextBox { Text = "1080", Left = 272, Top = 25, Width = 55 };
        grpProxy.Controls.AddRange(new Control[] { lblSocksHost, txtSocksHost, lblSocksPort, txtSocksPort });

        // 接続先設定
        grpTarget = new GroupBox { Text = "接続先 (リモートLAN)", Left = 360, Top = 8, Width = 380, Height = 80 };
        lblTargetHost = new Label { Text = "ホスト:", Left = 10, Top = 28, AutoSize = true };
        txtTargetHost = new TextBox { Text = "127.0.0.1", Left = 60, Top = 25, Width = 180 };
        lblTargetPort = new Label { Text = "ポート:", Left = 250, Top = 28, AutoSize = true };
        txtTargetPort = new TextBox { Text = "9999", Left = 292, Top = 25, Width = 70 };
        grpTarget.Controls.AddRange(new Control[] { lblTargetHost, txtTargetHost, lblTargetPort, txtTargetPort });

        // テストメッセージ
        lblMsg = new Label { Text = "テストメッセージ:", Left = 10, Top = 102, AutoSize = true };
        txtTestMessage = new TextBox { Text = "HELLO_P2P_GATEWAY", Left = 120, Top = 99, Width = 260 };

        // ボタン
        btnTestEcho = new Button { Text = "TCP Echo テスト", Left = 10, Top = 135, Width = 130, Height = 32 };
        btnTestHttp = new Button { Text = "HTTP GET テスト", Left = 150, Top = 135, Width = 130, Height = 32 };
        btnApiEcho = new Button { Text = "API Echo テスト", Left = 290, Top = 135, Width = 120, Height = 32 };
        btnTestUdpSocks5 = new Button { Text = "UDP SOCKS5 テスト", Left = 10, Top = 175, Width = 150, Height = 32, BackColor = Color.FromArgb(70, 130, 180), ForeColor = Color.White };
        btnTestUdpDirect = new Button { Text = "UDP ダイレクト", Left = 170, Top = 175, Width = 120, Height = 32 };
        btnTestEcho.Click += btnTestEcho_Click;
        btnTestHttp.Click += btnTestHttp_Click;
        btnApiEcho.Click += btnApiEcho_Click;
        btnTestUdpSocks5.Click += btnTestUdpSocks5_Click;
        btnTestUdpDirect.Click += btnTestUdpDirect_Click;

        // 結果
        grpResult = new GroupBox { Text = "テスト結果", Left = 8, Top = 218, Width = 840, Height = 300 };
        txtTestResult = new TextBox
        {
            Multiline = true, ReadOnly = true, ScrollBars = ScrollBars.Both,
            Dock = DockStyle.Fill, Font = new Font("Consolas", 9F),
            BackColor = Color.FromArgb(30, 30, 30), ForeColor = Color.LightGreen
        };
        grpResult.Controls.Add(txtTestResult);

        p.Controls.AddRange(new Control[] {
            grpProxy, grpTarget,
            lblMsg, txtTestMessage,
            btnTestEcho, btnTestHttp, btnApiEcho,
            btnTestUdpSocks5, btnTestUdpDirect,
            grpResult
        });
    }

    private void BuildLogTab()
    {
        var p = tabLog;

        txtLog = new TextBox
        {
            Multiline = true, ReadOnly = true, ScrollBars = ScrollBars.Both,
            Dock = DockStyle.Fill, Font = new Font("Consolas", 8.5F),
            BackColor = Color.FromArgb(20, 20, 40), ForeColor = Color.Cyan
        };

        var pnlBtm = new Panel { Dock = DockStyle.Bottom, Height = 38 };
        btnClearLog = new Button { Text = "クリア", Left = 8, Top = 7, Width = 70, Height = 26 };
        btnClearLog.Click += btnClearLog_Click;
        pnlBtm.Controls.Add(btnClearLog);

        p.Controls.Add(txtLog);
        p.Controls.Add(pnlBtm);
    }
}
