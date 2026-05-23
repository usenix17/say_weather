# syntax=docker/dockerfile:1

# ── Stage 1: Build Go binary ─────────────────────────────────────────────────
FROM golang:1.24-alpine AS go-builder

WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download

COPY . .
RUN CGO_ENABLED=0 GOOS=linux GOARCH=amd64 \
    go build -trimpath -ldflags="-s -w" \
    -o /out/call_weather ./cmd/call_weather

# ── Stage 2: Python venv + Kokoro model files ────────────────────────────────
FROM python:3.12-slim-bookworm AS python-builder

RUN apt-get update && apt-get install -y --no-install-recommends wget \
    && rm -rf /var/lib/apt/lists/*

RUN python3 -m venv /opt/venv
ENV PATH="/opt/venv/bin:$PATH"

RUN pip install --no-cache-dir kokoro-onnx

RUN mkdir -p /opt/kokoro \
    && wget -q -O /opt/kokoro/kokoro-v1.0.onnx \
        https://github.com/thewh1teagle/kokoro-onnx/releases/download/model-files-v1.0/kokoro-v1.0.onnx \
    && wget -q -O /opt/kokoro/voices.bin \
        https://github.com/thewh1teagle/kokoro-onnx/releases/download/model-files-v1.0/voices-v1.0.bin

# ── Stage 3: Runtime ─────────────────────────────────────────────────────────
FROM python:3.12-slim-bookworm

RUN apt-get update && apt-get install -y --no-install-recommends \
        espeak-ng \
        tzdata \
        wget \
    && rm -rf /var/lib/apt/lists/* \
    && groupadd -r callweather \
    && useradd -r -g callweather -d /home/callweather -m callweather

COPY --from=go-builder    /out/call_weather  /usr/local/bin/call_weather
COPY --from=python-builder /opt/venv         /opt/venv
COPY --from=python-builder /opt/kokoro       /opt/kokoro

ENV PATH="/opt/venv/bin:$PATH"
ENV KOKORO_DATA_DIR="/opt/kokoro"

# SIP signalling (must match local_port in config)
EXPOSE 5070/udp
EXPOSE 10000-10100/udp
EXPOSE 9090/tcp

HEALTHCHECK --interval=30s --timeout=5s --start-period=45s --retries=3 \
    CMD wget -qO- http://127.0.0.1:9090/health || exit 1

USER callweather

ENTRYPOINT ["/usr/local/bin/call_weather"]
CMD ["-config", "/etc/call_weather/config.yaml"]
