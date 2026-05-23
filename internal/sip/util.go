package sip

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"net"
	"strconv"
	"sync/atomic"
)

var callIDCounter atomic.Uint64

func newCallID(localIP string) string {
	return fmt.Sprintf("%d-%s@%s", callIDCounter.Add(1), randomHex(4), localIP)
}

func newTag() string  { return randomHex(8) }
func newBranch() string { return "z9hG4bK" + randomHex(8) } //nolint:unused

func randomHex(n int) string {
	b := make([]byte, (n+1)/2)
	rand.Read(b) //nolint:errcheck
	return hex.EncodeToString(b)[:n]
}

func localIPFor(remoteHost string) (string, error) {
	conn, err := net.Dial("udp", remoteHost+":80")
	if err != nil {
		return "", fmt.Errorf("detecting local IP: %w", err)
	}
	defer conn.Close()
	return conn.LocalAddr().(*net.UDPAddr).IP.String(), nil
}

func parseHostPort(addr string) (host string, port int) { //nolint:unused
	h, p, err := net.SplitHostPort(addr)
	if err != nil {
		return addr, 0
	}
	port, _ = strconv.Atoi(p)
	return h, port
}
