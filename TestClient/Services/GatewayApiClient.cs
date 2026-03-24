using System.Text;
using System.Text.Json;
using TestClient.Models;

namespace TestClient.Services;

public class GatewayApiClient
{
    private readonly HttpClient _http;
    private string _baseUrl = "http://127.0.0.1:8080";

    public GatewayApiClient()
    {
        _http = new HttpClient { Timeout = TimeSpan.FromSeconds(5) };
    }

    public void SetBaseUrl(string url) => _baseUrl = url.TrimEnd('/');

    public async Task<GatewayStatus?> GetStatusAsync()
    {
        var json = await _http.GetStringAsync($"{_baseUrl}/api/status");
        return JsonSerializer.Deserialize<GatewayStatus>(json);
    }

    public async Task<List<RouteEntry>> GetRoutesAsync()
    {
        var json = await _http.GetStringAsync($"{_baseUrl}/api/routes");
        return JsonSerializer.Deserialize<List<RouteEntry>>(json) ?? new();
    }

    public async Task<List<PeerEntry>> GetPeersAsync()
    {
        var json = await _http.GetStringAsync($"{_baseUrl}/api/peers");
        return JsonSerializer.Deserialize<List<PeerEntry>>(json) ?? new();
    }

    public async Task<EchoResponse?> EchoAsync(string message)
    {
        var body = JsonSerializer.Serialize(new { message });
        var content = new StringContent(body, Encoding.UTF8, "application/json");
        var resp = await _http.PostAsync($"{_baseUrl}/api/echo", content);
        var json = await resp.Content.ReadAsStringAsync();
        return JsonSerializer.Deserialize<EchoResponse>(json);
    }

    public async Task<bool> PingAsync()
    {
        try
        {
            await _http.GetStringAsync($"{_baseUrl}/api/ping");
            return true;
        }
        catch { return false; }
    }
}
