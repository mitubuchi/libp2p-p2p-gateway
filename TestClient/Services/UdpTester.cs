using System.Diagnostics;
using System.Net;
using System.Net.Sockets;
using System.Text;

namespace TestClient.Services;

public class UdpTestResult
{
    public bool Success { get; set; }
    public long ConnectMs { get; set; }
    public long RoundTripMs { get; set; }
    public string Message { get; set; } = "";
    public string Error { get; set; } = "";
}

/// <summary>
/// SOCKS5 UDP ASSOCIATE 経由でのUDPテストを行います。
/// </summary>
public class UdpTester
{
    /// <summary>
    /// SOCKS5 UDP ASSOCIATE を確立し、UDP エコーテストを実行します。
    /// </summary>
    public async Task<UdpTestResult> TestUdpEchoAsync(
        string proxyHost, int proxyPort,
        string targetHost, int targetPort,
        string message = "UDP_PING",
        int timeoutMs = 10000)
    {
        var result = new UdpTestResult();
        var sw = Stopwatch.StartNew();
        TcpClient? control = null;

        try
        {
            // 1. TCP コントロール接続
            control = new TcpClient();
            await control.ConnectAsync(proxyHost, proxyPort);
            var stream = control.GetStream();

            // 2. SOCKS5 ハンドシェイク
            await stream.WriteAsync(new byte[] { 0x05, 0x01, 0x00 });
            var resp = new byte[2];
            await ReadExactAsync(stream, resp, timeoutMs);
            if (resp[1] != 0x00) throw new Exception("SOCKS5 auth failed");

            // 3. UDP ASSOCIATE (CMD=0x03, 送信元アドレスは 0.0.0.0:0)
            var assocReq = new byte[] {
                0x05, 0x03, 0x00,       // VER CMD RSV
                0x01,                    // ATYP: IPv4
                0x00, 0x00, 0x00, 0x00, // 0.0.0.0
                0x00, 0x00              // port 0
            };
            await stream.WriteAsync(assocReq);
            var assocResp = new byte[10];
            await ReadExactAsync(stream, assocResp, timeoutMs);
            if (assocResp[1] != 0x00)
                throw new Exception($"UDP ASSOCIATE failed: {assocResp[1]}");

            // リレーアドレスを取得
            var relayIp = new IPAddress(assocResp[4..8]);
            var relayPort = (assocResp[8] << 8) | assocResp[9];
            if (relayPort == 0) relayPort = proxyPort; // フォールバック
            var relayEndpoint = new IPEndPoint(
                relayIp.Equals(IPAddress.Any) ? IPAddress.Loopback : relayIp,
                relayPort);

            result.ConnectMs = sw.ElapsedMilliseconds;

            // 4. UDP ソケット作成
            using var udpSocket = new UdpClient();
            udpSocket.Client.ReceiveTimeout = timeoutMs;

            // 5. SOCKS5 UDP ヘッダ付きでメッセージ送信
            var targetIp = IPAddress.TryParse(targetHost, out var ip)
                ? ip : (await Dns.GetHostAddressesAsync(targetHost))[0];
            var payload = Encoding.UTF8.GetBytes(message);
            var udpPacket = BuildSocks5UdpPacket(targetIp, targetPort, payload);

            sw.Restart();
            await udpSocket.SendAsync(udpPacket, relayEndpoint);

            // 6. 応答受信
            var recvResult = await udpSocket.ReceiveAsync(
                new CancellationTokenSource(timeoutMs).Token);
            result.RoundTripMs = sw.ElapsedMilliseconds;

            // SOCKS5 UDP ヘッダを除去してペイロードを確認
            var recvPayload = ParseSocks5UdpReply(recvResult.Buffer);
            var recvMsg = Encoding.UTF8.GetString(recvPayload);

            result.Success = recvMsg == message;
            result.Message = result.Success
                ? $"UDP エコー成功: \"{recvMsg}\""
                : $"メッセージ不一致: sent={message} recv={recvMsg}";
        }
        catch (Exception ex)
        {
            result.Success = false;
            result.Error = ex.Message;
        }
        finally
        {
            control?.Close();
        }

        return result;
    }

    /// <summary>
    /// UDP ダイレクト送信テスト (SOCKS5 なし、ローカルエコーサーバー向け)
    /// </summary>
    public async Task<UdpTestResult> TestDirectUdpAsync(
        string host, int port,
        string message = "UDP_DIRECT",
        int timeoutMs = 5000)
    {
        var result = new UdpTestResult();
        var sw = Stopwatch.StartNew();

        try
        {
            using var udp = new UdpClient();
            udp.Client.ReceiveTimeout = timeoutMs;

            var ep = new IPEndPoint(IPAddress.Parse(host), port);
            var data = Encoding.UTF8.GetBytes(message);

            sw.Restart();
            await udp.SendAsync(data, ep);
            var recv = await udp.ReceiveAsync(new CancellationTokenSource(timeoutMs).Token);
            result.RoundTripMs = sw.ElapsedMilliseconds;

            var msg = Encoding.UTF8.GetString(recv.Buffer);
            result.Success = msg == message;
            result.Message = $"UDP エコー: \"{msg}\"";
        }
        catch (Exception ex)
        {
            result.Success = false;
            result.Error = ex.Message;
        }

        return result;
    }

    private static byte[] BuildSocks5UdpPacket(IPAddress destIp, int destPort, byte[] payload)
    {
        var packet = new List<byte>();
        packet.AddRange(new byte[] { 0x00, 0x00, 0x00 }); // RSV(2) + FRAG(1)

        var ipBytes = destIp.GetAddressBytes();
        if (ipBytes.Length == 4)
        {
            packet.Add(0x01); // IPv4
            packet.AddRange(ipBytes);
        }
        else
        {
            packet.Add(0x04); // IPv6
            packet.AddRange(ipBytes);
        }

        packet.Add((byte)(destPort >> 8));
        packet.Add((byte)(destPort & 0xFF));
        packet.AddRange(payload);
        return packet.ToArray();
    }

    private static byte[] ParseSocks5UdpReply(byte[] data)
    {
        // RSV(2) + FRAG(1) + ATYP(1) + addr + port + payload
        if (data.Length < 10) return data;
        var atyp = data[3];
        int offset = 4;
        offset += atyp switch
        {
            0x01 => 4 + 2,   // IPv4 + port
            0x04 => 16 + 2,  // IPv6 + port
            0x03 => 1 + data[4] + 2, // len + domain + port
            _ => 6
        };
        return offset < data.Length ? data[offset..] : Array.Empty<byte>();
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
