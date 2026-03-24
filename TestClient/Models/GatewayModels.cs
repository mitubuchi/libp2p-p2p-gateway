using System.Text.Json.Serialization;

namespace TestClient.Models;

public class GatewayStatus
{
    [JsonPropertyName("peer_id")]
    public string PeerId { get; set; } = "";

    [JsonPropertyName("listen_addrs")]
    public List<string> ListenAddrs { get; set; } = new();

    [JsonPropertyName("connected_peers")]
    public int ConnectedPeers { get; set; }

    [JsonPropertyName("local_subnets")]
    public List<string> LocalSubnets { get; set; } = new();

    [JsonPropertyName("ipns_published")]
    public bool IpnsPublished { get; set; }

    [JsonPropertyName("uptime_sec")]
    public long UptimeSec { get; set; }
}

public class RouteEntry
{
    [JsonPropertyName("subnet")]
    public string Subnet { get; set; } = "";

    [JsonPropertyName("gateway_id")]
    public string GatewayId { get; set; } = "";

    [JsonPropertyName("connected")]
    public bool Connected { get; set; }

    [JsonPropertyName("latency_ms")]
    public long LatencyMs { get; set; }
}

public class PeerEntry
{
    [JsonPropertyName("id")]
    public string Id { get; set; } = "";

    [JsonPropertyName("addrs")]
    public List<string> Addrs { get; set; } = new();

    [JsonPropertyName("latency_ms")]
    public long LatencyMs { get; set; }
}

public class EchoResponse
{
    [JsonPropertyName("echo")]
    public string Echo { get; set; } = "";

    [JsonPropertyName("latency_ms")]
    public long LatencyMs { get; set; }
}
