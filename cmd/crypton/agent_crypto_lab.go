package main

import (
	"crypto/ecdsa"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/sha512"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"net/url"
	"strings"
	"time"
	"unicode/utf8"
)

// runCryptoInspect provides an offline, read-only cryptographic & encoding inspector
// for AppSec, Auth review, DFIR, and CTI Static Triage (JWT, X.509 PEM, Base64, Hex, URL, SHA hashes).
func runCryptoInspect(mode, input string) (string, string, error) {
	cleanMode := strings.ToLower(strings.TrimSpace(mode))
	raw := strings.TrimSpace(input)
	if raw == "" {
		return "", "Empty input", fmt.Errorf("crypto_inspect requires non-empty input")
	}
	if len(raw) > 128*1024 {
		return "", "Input too large", fmt.Errorf("crypto_inspect input exceeds 128 KiB limit")
	}

	if cleanMode == "" || cleanMode == "auto" {
		switch {
		case strings.Contains(raw, "-----BEGIN CERTIFICATE-----"):
			cleanMode = "x509"
		case strings.Count(raw, ".") == 2 && !strings.ContainsAny(raw, " \n\r\t"):
			cleanMode = "jwt"
		default:
			cleanMode = "decode"
		}
	}

	switch cleanMode {
	case "jwt":
		return inspectJWT(raw)
	case "x509", "cert":
		return inspectX509PEM(raw)
	case "hash":
		s256 := sha256.Sum256([]byte(raw))
		s512 := sha512.Sum512([]byte(raw))
		out := fmt.Sprintf("Hashes (%d bytes):\n- SHA-256: %s\n- SHA-512: %s",
			len(raw), hex.EncodeToString(s256[:]), hex.EncodeToString(s512[:]))
		return out, "SHA-256/512 computed", nil
	case "decode", "base64", "hex", "url":
		return inspectEncodedBlob(cleanMode, raw)
	default:
		return "", "Unknown mode", fmt.Errorf("unknown crypto_inspect mode %q (valid: auto, jwt, x509, decode, base64, hex, url, hash)", mode)
	}
}

func decodeBase64Flexible(s string) ([]byte, error) {
	s = strings.TrimSpace(s)
	if b, err := base64.RawURLEncoding.DecodeString(s); err == nil {
		return b, nil
	}
	if b, err := base64.URLEncoding.DecodeString(s); err == nil {
		return b, nil
	}
	if b, err := base64.StdEncoding.DecodeString(s); err == nil {
		return b, nil
	}
	return base64.RawStdEncoding.DecodeString(s)
}

func inspectJWT(token string) (string, string, error) {
	token = strings.TrimPrefix(token, "Bearer ")
	token = strings.TrimPrefix(token, "bearer ")
	parts := strings.Split(strings.TrimSpace(token), ".")
	if len(parts) != 3 {
		return "", "Invalid JWT", fmt.Errorf("invalid JWT format: expected 3 dot-separated segments, got %d", len(parts))
	}
	hdrBytes, err := decodeBase64Flexible(parts[0])
	if err != nil {
		return "", "Invalid JWT header", fmt.Errorf("cannot decode JWT header: %w", err)
	}
	payBytes, err := decodeBase64Flexible(parts[1])
	if err != nil {
		return "", "Invalid JWT payload", fmt.Errorf("cannot decode JWT payload: %w", err)
	}

	var hdr map[string]any
	var pay map[string]any
	_ = json.Unmarshal(hdrBytes, &hdr)
	_ = json.Unmarshal(payBytes, &pay)

	var warnings []string
	alg := strings.TrimSpace(fmt.Sprint(hdr["alg"]))
	if strings.EqualFold(alg, "none") || alg == "" || alg == "<nil>" {
		warnings = append(warnings, "CRITICAL: alg is 'none' or missing (signature bypass risk, CWE-347).")
	}
	if _, hasJWK := hdr["jwk"]; hasJWK {
		warnings = append(warnings, "HIGH: embedded 'jwk' header present (verify server rejects untrusted inline keys).")
	}
	if _, hasJKU := hdr["jku"]; hasJKU {
		warnings = append(warnings, "HIGH: 'jku' URL header present (SSRF / key-injection risk if not allowlisted).")
	}
	if strings.TrimSpace(parts[2]) == "" {
		warnings = append(warnings, "CRITICAL: JWT signature segment is empty.")
	}
	if expRaw, ok := pay["exp"].(float64); ok {
		expTime := time.Unix(int64(expRaw), 0).UTC()
		if time.Now().UTC().After(expTime) {
			warnings = append(warnings, fmt.Sprintf("INFO: token expired at %s.", expTime.Format(time.RFC3339)))
		} else {
			days := time.Until(expTime).Hours() / 24
			if days > 30 {
				warnings = append(warnings, fmt.Sprintf("MEDIUM: long-lived token (expires in %.0f days at %s).", days, expTime.Format(time.RFC3339)))
			}
		}
	} else {
		warnings = append(warnings, "MEDIUM: missing 'exp' expiration claim (token never expires).")
	}

	hdrPretty, _ := json.MarshalIndent(hdr, "", "  ")
	payPretty, _ := json.MarshalIndent(pay, "", "  ")
	var sb strings.Builder
	sb.WriteString("JWT Offline Inspection (signature NOT cryptographically verified without signing key):\n")
	fmt.Fprintf(&sb, "Header:\n%s\n\nPayload:\n%s\n", string(hdrPretty), string(payPretty))
	if len(warnings) > 0 {
		sb.WriteString("\nSecurity Observations:\n")
		for _, w := range warnings {
			sb.WriteString("- " + w + "\n")
		}
	} else {
		sb.WriteString("\nSecurity Observations: No obvious structural JWT issues found.\n")
	}
	return strings.TrimRight(sb.String(), "\n"), fmt.Sprintf("JWT alg=%s (%d warning(s))", alg, len(warnings)), nil
}

func inspectX509PEM(raw string) (string, string, error) {
	block, _ := pem.Decode([]byte(raw))
	if block == nil {
		return "", "Invalid PEM", fmt.Errorf("no PEM block found in input")
	}
	cert, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		return "", "Invalid X.509", fmt.Errorf("failed to parse X.509 certificate: %w", err)
	}
	keyInfo := cert.PublicKeyAlgorithm.String()
	var warnings []string
	switch pub := cert.PublicKey.(type) {
	case *rsa.PublicKey:
		bits := pub.N.BitLen()
		keyInfo = fmt.Sprintf("RSA-%d", bits)
		if bits < 2048 {
			warnings = append(warnings, fmt.Sprintf("HIGH: weak RSA key size (%d bits < 2048).", bits))
		}
	case *ecdsa.PublicKey:
		keyInfo = fmt.Sprintf("ECDSA-%s", pub.Curve.Params().Name)
	}
	now := time.Now().UTC()
	daysLeft := int(cert.NotAfter.Sub(now).Hours() / 24)
	if now.After(cert.NotAfter) {
		warnings = append(warnings, "HIGH: certificate is EXPIRED.")
	} else if daysLeft < 14 {
		warnings = append(warnings, fmt.Sprintf("MEDIUM: certificate expires in %d day(s).", daysLeft))
	}
	if strings.Contains(strings.ToUpper(cert.SignatureAlgorithm.String()), "SHA1") || strings.Contains(strings.ToUpper(cert.SignatureAlgorithm.String()), "MD5") {
		warnings = append(warnings, "HIGH: weak certificate signature algorithm: "+cert.SignatureAlgorithm.String())
	}

	fp := sha256.Sum256(cert.Raw)
	var sb strings.Builder
	sb.WriteString("X.509 Certificate Inspection:\n")
	fmt.Fprintf(&sb, "- Subject: %s\n", cert.Subject.String())
	fmt.Fprintf(&sb, "- Issuer: %s\n", cert.Issuer.String())
	fmt.Fprintf(&sb, "- Valid: %s -> %s (%d days remaining)\n", cert.NotBefore.UTC().Format(time.RFC3339), cert.NotAfter.UTC().Format(time.RFC3339), daysLeft)
	fmt.Fprintf(&sb, "- Public Key: %s | Signature Alg: %s | CA: %v\n", keyInfo, cert.SignatureAlgorithm.String(), cert.IsCA)
	if len(cert.DNSNames) > 0 {
		fmt.Fprintf(&sb, "- SAN DNS: %s\n", strings.Join(cert.DNSNames, ", "))
	}
	fmt.Fprintf(&sb, "- SHA-256 Fingerprint: %s\n", hex.EncodeToString(fp[:]))
	if len(warnings) > 0 {
		sb.WriteString("Warnings:\n")
		for _, w := range warnings {
			sb.WriteString("- " + w + "\n")
		}
	}
	return strings.TrimRight(sb.String(), "\n"), fmt.Sprintf("X.509 %s (%dd left)", keyInfo, daysLeft), nil
}

func inspectEncodedBlob(mode, raw string) (string, string, error) {
	var sb strings.Builder
	sb.WriteString("Safe Static Decoding (no code executed; IOCs defanged):\n")
	decodedAny := false

	tryAdd := func(label string, b []byte) {
		if len(b) == 0 {
			return
		}
		decodedAny = true
		if utf8.Valid(b) {
			txt := string(b)
			if len(txt) > 4000 {
				txt = txt[:4000] + "\n... [truncated]"
			}
			fmt.Fprintf(&sb, "\n[%s -> UTF-8 (%d bytes)]:\n%s\n", label, len(b), defangIOC(txt))
		} else {
			preview := hex.EncodeToString(b[:min(len(b), 64)])
			fmt.Fprintf(&sb, "\n[%s -> binary (%d bytes)]: hex=%s...\n", label, len(b), preview)
		}
	}

	if mode == "decode" || mode == "url" {
		if u, err := url.QueryUnescape(raw); err == nil && u != raw {
			tryAdd("URL-decoded", []byte(u))
		}
	}
	if mode == "decode" || mode == "hex" {
		cleanHex := strings.NewReplacer(" ", "", ":", "", "0x", "", "\\x", "").Replace(raw)
		if len(cleanHex) >= 4 && len(cleanHex)%2 == 0 {
			if b, err := hex.DecodeString(cleanHex); err == nil {
				tryAdd("Hex-decoded", b)
			}
		}
	}
	if mode == "decode" || mode == "base64" {
		if b, err := decodeBase64Flexible(raw); err == nil && len(b) > 0 {
			tryAdd("Base64-decoded", b)
		}
	}

	s256 := sha256.Sum256([]byte(raw))
	fmt.Fprintf(&sb, "\nInput SHA-256: %s", hex.EncodeToString(s256[:]))
	if !decodedAny {
		return sb.String() + "\nNo Base64, Hex, or URL encoding layers detected.", "Hashed (plain)", nil
	}
	return strings.TrimRight(sb.String(), "\n"), "Decoded safely", nil
}
