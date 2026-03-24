using System.Diagnostics;
using System.Net;
using System.Net.Sockets;
using System.Text;

namespace TestClient.Services;

public class Socks5TestResult
{
    public bool Success { get; set; }
    public long ConnectMs { get; set; }
    public long RoundTripMs { get; set; }
    public string Message { get; set; } = "";
    public string Error { get; set; } = "";
}

public class Socks5Tester
{
    /// <summary>
    /// SOCKS5 プロキシ経由でターゲットに TCP 接続し、エコーテストを行います。
    /// </summary>
    public async Task<Socks5TestResult> TestEchoAsync(
        string proxyHost, int proxyPort,
        string targetHost, int targetPort,
        string testMessage = "PING",
        int timeoutMs = 10000)
    {
        var result = new Socks5TestResult();
        var sw = Stopwatch.StartNew();

        try
        {
            using var tcp = new TcpClient();
            tcp.ReceiveTimeout = timeoutMs;
            tcp.SendTimeout = timeoutMs;

            // SOCKS5 プロキシに接続
            await tcp.ConnectAsync(proxyHost, proxyPort);
            result.ConnectMs = sw.ElapsedMilliseconds;

            var stream = tcp.GetStream();

            // --- SOCKS5 ハンドシェイク ---
            // VER=5, NMETHODS=1, METHOD=0(NO AUTH)
            await stream.WriteAsync(new byte[] { 0x05, 0x01, 0x00 });
            var resp = new byte[2];
            await ReadExactAsync(stream, resp, timeoutMs);
            if (resp[0] != 0x05 || resp[1] != 0x00)
                throw new Exception($"SOCKS5 auth failed: {resp[0]:X2} {resp[1]:X2}");

            // --- CONNECT リクエスト ---
            var connectReq = BuildConnectRequest(targetHost, targetPort);
            await stream.WriteAsync(connectReq);

            var connResp = new byte[10];
            await ReadExactAsync(stream, connResp, timeoutMs);
            if (connResp[1] != 0x00)
                throw new Exception($"SOCKS5 connect failed: status={connResp[1]:X2}");

            result.ConnectMs = sw.ElapsedMilliseconds;

            // --- エコーテスト ---
            var sendData = Encoding.UTF8.GetBytes(testMessage);
            sw.Restart();
            await stream.WriteAsync(sendData);

            var recvBuf = new byte[sendData.Length];
            await ReadExactAsync(stream, recvBuf, timeoutMs);
            result.RoundTripMs = sw.ElapsedMilliseconds;

            var received = Encoding.UTF8.GetString(recvBuf);
            if (received != testMessage)
                throw new Exception($"Echo mismatch: sent={testMessage} recv={received}");

            result.Success = true;
            result.Message = $"エコー成功: \"{received}\"";
        }
        catch (Exception ex)
        {
            result.Success = false;
            result.Error = ex.Message;
        }

        return result;
    }

    /// <summary>
    /// SOCKS5 経由での HTTP GET テストです。
    /// </summary>
    public async Task<Socks5TestResult> TestHttpAsync(
        string proxyHost, int proxyPort,
        string targetHost, int targetPort,
        int timeoutMs = 10000)
    {
        var result = new Socks5TestResult();
        var sw = Stopwatch.StartNew();

        try
        {
            using var tcp = new TcpClient();
            await tcp.ConnectAsync(proxyHost, proxyPort);
            var stream = tcp.GetStream();

            // SOCKS5 ハンドシェイク
            await stream.WriteAsync(new byte[] { 0x05, 0x01, 0x00 });
            var resp = new byte[2];
            await ReadExactAsync(stream, resp, timeoutMs);
            if (resp[1] != 0x00) throw new Exception("SOCKS5 auth failed");

            // CONNECT
            var connectReq = BuildConnectRequest(targetHost, targetPort);
            await stream.WriteAsync(connectReq);
            var connResp = new byte[10];
            await ReadExactAsync(stream, connResp, timeoutMs);
            if (connResp[1] != 0x00) throw new Exception($"CONNECT failed: {connResp[1]}");

            result.ConnectMs = sw.ElapsedMilliseconds;

            // HTTP GET リクエスト
            var httpReq = $"GET / HTTP/1.0\r\nHost: {targetHost}\r\nConnection: close\r\n\r\n";
            var reqBytes = Encoding.ASCII.GetBytes(httpReq);
            sw.Restart();
            await stream.WriteAsync(reqBytes);

            // レスポンス受信 (最初の行だけ)
            var buf = new byte[1024];
            var n = await stream.ReadAsync(buf, 0, buf.Length);
            result.RoundTripMs = sw.ElapsedMilliseconds;

            var firstLine = Encoding.ASCII.GetString(buf, 0, Math.Min(n, 80)).Split('\r')[0];
            result.Success = firstLine.StartsWith("HTTP/");
            result.Message = firstLine;
        }
        catch (Exception ex)
        {
            result.Success = false;
            result.Error = ex.Message;
        }

        return result;
    }

    private static byte[] BuildConnectRequest(string host, int port)
    {
        // VER=5, CMD=CONNECT, RSV=0
        var req = new List<byte> { 0x05, 0x01, 0x00 };

        if (IPAddress.TryParse(host, out var ip))
        {
            var ipBytes = ip.GetAddressBytes();
            req.Add(ipBytes.Length == 4 ? (byte)0x01 : (byte)0x04); // ATYP
            req.AddRange(ipBytes);
        }
        else
        {
            req.Add(0x03); // ATYP: domain
            var hostBytes = Encoding.ASCII.GetBytes(host);
            req.Add((byte)hostBytes.Length);
            req.AddRange(hostBytes);
        }

        req.Add((byte)(port >> 8));
        req.Add((byte)(port & 0xFF));
        return req.ToArray();
    }

    private static async Task ReadExactAsync(NetworkStream stream, byte[] buf, int timeoutMs)
    {
        using var cts = new CancellationTokenSource(timeoutMs);
        int total = 0;
        while (total < buf.Length)
        {
            var n = await stream.ReadAsync(buf.AsMemory(total), cts.Token);
            if (n == 0) throw new Exception("Connection closed");
            total += n;
        }
    }
}
