package sip

import (
	"crypto/md5"
	"fmt"
	"strings"
)

// DigestParams holds the parsed fields from a WWW-Authenticate or
// Proxy-Authenticate header.
type DigestParams struct {
	Realm     string
	Nonce     string
	Algorithm string
	Opaque    string
	QoP       string // "auth" if present
}

// ParseDigestChallenge parses a Digest challenge header value, e.g.:
//
//	Digest realm="pbx.example.com", nonce="abc123", algorithm=MD5
func ParseDigestChallenge(header string) DigestParams {
	header = strings.TrimPrefix(header, "Digest ")
	header = strings.TrimPrefix(header, "digest ")

	dp := DigestParams{Algorithm: "MD5"}
	for _, part := range strings.Split(header, ",") {
		part = strings.TrimSpace(part)
		idx := strings.IndexByte(part, '=')
		if idx < 0 {
			continue
		}
		key := strings.TrimSpace(part[:idx])
		val := strings.Trim(strings.TrimSpace(part[idx+1:]), `"`)
		switch strings.ToLower(key) {
		case "realm":
			dp.Realm = val
		case "nonce":
			dp.Nonce = val
		case "algorithm":
			dp.Algorithm = val
		case "opaque":
			dp.Opaque = val
		case "qop":
			dp.QoP = val
		}
	}
	return dp
}

func md5hex(s string) string {
	sum := md5.Sum([]byte(s))
	return fmt.Sprintf("%x", sum)
}

// BuildAuthorization returns the value for an Authorization header that
// responds to the given digest challenge. Supports qop=auth and no-qop.
//
// cnonce and nc are used only when qop=auth; pass empty strings otherwise.
func BuildAuthorization(dp DigestParams, username, password, method, uri, cnonce, nc string) string {
	ha1 := md5hex(username + ":" + dp.Realm + ":" + password)
	ha2 := md5hex(method + ":" + uri)

	var response string
	if strings.EqualFold(dp.QoP, "auth") {
		if nc == "" {
			nc = "00000001"
		}
		if cnonce == "" {
			cnonce = randomHex(8)
		}
		response = md5hex(ha1 + ":" + dp.Nonce + ":" + nc + ":" + cnonce + ":auth:" + ha2)
	} else {
		response = md5hex(ha1 + ":" + dp.Nonce + ":" + ha2)
	}

	var sb strings.Builder
	fmt.Fprintf(&sb, `Digest username="%s", realm="%s", nonce="%s", uri="%s", response="%s", algorithm=%s`,
		username, dp.Realm, dp.Nonce, uri, response, dp.Algorithm)
	if dp.Opaque != "" {
		fmt.Fprintf(&sb, `, opaque="%s"`, dp.Opaque)
	}
	if strings.EqualFold(dp.QoP, "auth") {
		fmt.Fprintf(&sb, `, qop=auth, nc=%s, cnonce="%s"`, nc, cnonce)
	}
	return sb.String()
}
