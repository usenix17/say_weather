package audio

import (
	"bufio"
	"bytes"
	_ "embed"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"os/exec"
	"strings"
	"sync/atomic"
	"time"
)

//go:embed kokoro_server.py
var kokoroServerScript []byte

type kokoroClient struct {
	url string
	hc  *http.Client
}

func (c *kokoroClient) synthesize(text string) ([]byte, error) {
	resp, err := c.hc.Post(c.url+"/synthesize", "text/plain", strings.NewReader(text))
	if err != nil {
		return nil, fmt.Errorf("kokoro request: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		return nil, fmt.Errorf("kokoro: HTTP %d: %s", resp.StatusCode, bytes.TrimSpace(body))
	}
	return io.ReadAll(resp.Body)
}

func startKokoroServer(ready chan<- *kokoroClient) {
	probe := exec.Command("python3", "-c", "import kokoro_onnx")
	if err := probe.Run(); err != nil {
		slog.Info("kokoro_onnx not found, using espeak-ng for TTS")
		ready <- nil
		return
	}

	tmp, err := os.CreateTemp("", "kokoro_server_*.py")
	if err != nil {
		slog.Error("kokoro: cannot create temp script", "err", err)
		ready <- nil
		return
	}
	scriptPath := tmp.Name()
	if _, err := tmp.Write(kokoroServerScript); err != nil {
		tmp.Close()
		os.Remove(scriptPath)
		slog.Error("kokoro: cannot write temp script", "err", err)
		ready <- nil
		return
	}
	tmp.Close()

	cmd := exec.Command("python3", "-u", scriptPath)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		os.Remove(scriptPath)
		slog.Error("kokoro: stdout pipe failed", "err", err)
		ready <- nil
		return
	}
	cmd.Stderr = os.Stderr

	if err := cmd.Start(); err != nil {
		os.Remove(scriptPath)
		slog.Error("kokoro: process start failed", "err", err)
		ready <- nil
		return
	}

	slog.Info("kokoro TTS server starting (loading model…)")

	portCh := make(chan string, 1)
	go func() {
		sc := bufio.NewScanner(stdout)
		for sc.Scan() {
			line := sc.Text()
			if strings.HasPrefix(line, "READY ") {
				portCh <- strings.TrimPrefix(line, "READY ")
			}
		}
		close(portCh)
	}()

	const startupTimeout = 120 * time.Second
	select {
	case port, ok := <-portCh:
		if !ok {
			cmd.Wait()
			os.Remove(scriptPath)
			slog.Error("kokoro server exited before signalling READY")
			ready <- nil
			return
		}
		url := "http://127.0.0.1:" + port
		slog.Info("kokoro TTS server ready", "url", url)

		go func() {
			cmd.Wait()
			os.Remove(scriptPath)
		}()

		ready <- &kokoroClient{
			url: url,
			hc:  &http.Client{Timeout: 30 * time.Second},
		}

	case <-time.After(startupTimeout):
		cmd.Process.Kill()
		os.Remove(scriptPath)
		slog.Error("kokoro server startup timed out")
		ready <- nil
	}
}

var kokoroPtr atomic.Pointer[kokoroClient]

func launchKokoro() {
	ch := make(chan *kokoroClient, 1)
	go startKokoroServer(ch)
	go func() {
		if c := <-ch; c != nil {
			kokoroPtr.Store(c)
		}
	}()
}
