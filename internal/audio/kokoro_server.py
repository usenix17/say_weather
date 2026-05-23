#!/usr/bin/env python3
"""
Kokoro TTS subprocess server.
Prints "READY <port>" to stdout when the model is loaded and the HTTP server
is accepting requests. Accepts POST /synthesize with a plain-text body and
returns a WAV (16-bit mono PCM) response.
"""
import io
import sys
import wave
from http.server import BaseHTTPRequestHandler, HTTPServer
from threading import Thread

import numpy as np

# ── Load model ────────────────────────────────────────────────────────────────

def load_kokoro():
    from kokoro_onnx import Kokoro  # type: ignore

    # Try the newer from_pretrained() API (auto-downloads from HuggingFace).
    try:
        return Kokoro.from_pretrained()
    except AttributeError:
        pass

    # Older API: locate model files manually.
    import os
    search = [
        os.environ.get("KOKORO_DATA_DIR", ""),
        os.path.expanduser("~/.local/share/kokoro"),
        "/usr/local/share/kokoro",
        "/opt/kokoro",
        os.getcwd(),
    ]
    for d in search:
        if not d:
            continue
        for model_name in ("kokoro-v1.0.onnx", "kokoro-v0_19.onnx"):
            for voices_name in ("voices.bin", "voices.json"):
                mp = os.path.join(d, model_name)
                vp = os.path.join(d, voices_name)
                if os.path.exists(mp) and os.path.exists(vp):
                    return Kokoro(mp, vp)

    raise RuntimeError(
        "kokoro model files not found. Set KOKORO_DATA_DIR or place "
        "kokoro-v1.0.onnx + voices.bin in ~/.local/share/kokoro/"
    )


kokoro = load_kokoro()

# ── HTTP handler ──────────────────────────────────────────────────────────────

def _samples_to_wav(samples, rate: int) -> bytes:
    arr = np.asarray(samples)
    if arr.dtype != np.int16:
        arr = np.clip(arr, -1.0, 1.0)
        arr = (arr * 32767).astype(np.int16)
    buf = io.BytesIO()
    with wave.open(buf, "wb") as wf:
        wf.setnchannels(1)
        wf.setsampwidth(2)
        wf.setframerate(int(rate))
        wf.writeframes(arr.tobytes())
    return buf.getvalue()


class Handler(BaseHTTPRequestHandler):
    def do_POST(self):
        length = int(self.headers.get("Content-Length", 0))
        text = self.rfile.read(length).decode("utf-8").strip()
        if not text:
            self.send_response(400)
            self.end_headers()
            return
        try:
            samples, rate = kokoro.create(text, voice="af_heart", speed=1.0, lang="en-us")
        except TypeError:
            samples, rate = kokoro.create(text, voice="af_heart", speed=1.0)
        wav = _samples_to_wav(samples, rate)
        self.send_response(200)
        self.send_header("Content-Type", "audio/wav")
        self.send_header("Content-Length", str(len(wav)))
        self.end_headers()
        self.wfile.write(wav)

    def log_message(self, *_):
        pass  # silence access logs


# ── Start server ──────────────────────────────────────────────────────────────

server = HTTPServer(("127.0.0.1", 0), Handler)
port = server.server_address[1]
print(f"READY {port}", flush=True)  # signals Go that we are up
server.serve_forever()
