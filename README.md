# call_weather

A SIP IVR that answers calls, prompts for a US zip code via DTMF, and reads back the current conditions and 3-day forecast using text-to-speech. Registers as a SIP extension on a 3CX PBX.

## How it works

1. Caller dials the extension. If the caller's number is in the `callers` map, they're offered their default zip code; otherwise they enter one.
2. Conditions and forecast are fetched from the [NOAA NWS API](https://www.weather.gov/documentation/services-web-api) (no API key required). Geocoding (zip → lat/lon → grid point) uses [zippopotam.us](https://www.zippopotam.us/).
3. The forecast text is synthesized by [Kokoro TTS](https://github.com/thewh1teagle/kokoro-onnx) (espeak-ng fallback) and streamed as G.711 µ-law RTP.
4. Caller can check another zip, replay the forecast, or hang up via DTMF menu. Barge-in is supported — digits interrupt playing audio.

## Configuration

Copy `configs/config.example.yaml` to `configs/config.yaml` and fill in your PBX details.

```yaml
sip:
  server: pbx.example.com    # PBX IP or hostname
  domain: sip.example.com    # SIP URI domain
  port: 5060
  username: "1002"           # Extension number
  auth_id: "your-auth-id"    # 3CX auth ID (from extension settings)
  password: "your-password"
  display_name: "Weather Line"
  transport: udp
  register_interval: 60s     # Short interval keeps NAT pinholes alive
  local_port: 5070           # Local SIP port (must not conflict with other extensions)
  rtp_port_min: 10000
  rtp_port_max: 10100

callers:
  "1002": "10001"            # Extension 1002 → default zip (example)
  "2125550100": "90210"      # 10-digit E.164 (no +1) → default zip (example)
```

**`callers` map**: keys are the SIP user part from the `From` header — use the bare extension number for internal calls, or the 10-digit number (no `+1`) for external callers as presented by 3CX.

## Running

### Docker / Podman

```sh
podman run -d --name call_weather \
  --network host \
  -v /path/to/config.yaml:/etc/call_weather/config.yaml:ro \
  registry.starnix.net/library/call_weather:latest
```

`--network host` is required so RTP ports are reachable on the host's real IP.

### FreeBSD boot startup

Install the rc.d script from `deploy/freebsd/`:

```sh
cp deploy/freebsd/call_weather.rc /usr/local/etc/rc.d/call_weather
chmod +x /usr/local/etc/rc.d/call_weather
echo 'call_weather_enable="YES"' >> /etc/rc.conf
```

The Podman container must already exist (created via `podman run` above). The rc.d script starts and stops it across reboots.

### Local (dev)

```sh
go run ./cmd/call_weather -config configs/config.yaml
```

Requires `espeak-ng` and optionally `kokoro-onnx` (`pip install kokoro-onnx`) for higher-quality TTS.

## Building

```sh
# Linux binary
go build -o bin/call_weather ./cmd/call_weather

# FreeBSD binary (cross-compile)
GOOS=freebsd GOARCH=amd64 CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" \
  -o bin/call_weather_freebsd ./cmd/call_weather

# Docker image
docker build -t registry.starnix.net/library/call_weather:latest .
docker push registry.starnix.net/library/call_weather:latest
```

## NAT / SIP ALG notes

When running behind a consumer NAT, a SIP ALG rewrites the `Contact` header in `REGISTER` to the external IP:port and creates a NAT pinhole for inbound `INVITE`s. Consumer ALGs typically expire UDP mappings in 90–120 s. Set `register_interval` to `60s` (refresh at 48 s) to keep the pinhole alive continuously. Using `local_port: 5060` instead of a non-standard port may also improve ALG reliability.

## Dependencies

| Package | Use |
|---|---|
| `github.com/emiago/sipgo` | SIP stack (UA, transactions, dialog) |
| `github.com/pion/rtp` | RTP packet marshal/unmarshal |
| `gopkg.in/yaml.v3` | Config parsing |
| `kokoro-onnx` (Python) | Neural TTS (Kokoro v1.0) |
| `espeak-ng` | Fallback TTS |
| NOAA NWS API | Weather data (free, no key) |
| zippopotam.us | Zip code geocoding (free, no key) |
