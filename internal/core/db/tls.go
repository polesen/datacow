package db

import (
	"crypto/tls"
	"crypto/x509"
	"fmt"
	"os"
)

// TLSMode is the vendor-neutral encryption policy for a datasource.
type TLSMode string

const (
	TLSDisable    TLSMode = "disable"
	TLSRequire    TLSMode = "require"
	TLSVerifyFull TLSMode = "verify-full"
)

// TLSConfig is the parsed tls block. It wins over any sslmode or tls parameter
// in the connection string.
type TLSConfig struct {
	Mode       TLSMode
	RootCert   string
	ClientCert string
	ClientKey  string
	ServerName string
}

// build returns the crypto/tls config for a host, or nil for mode disable.
func (c *TLSConfig) build(host string) (*tls.Config, error) {
	if c.Mode == TLSDisable {
		return nil, nil
	}
	serverName := c.ServerName
	if serverName == "" {
		serverName = host
	}
	out := &tls.Config{
		MinVersion: tls.VersionTLS12,
		ServerName: serverName,
	}
	switch c.Mode {
	case TLSRequire:
		// Encrypted, but the certificate is not verified. This matches libpq's
		// require and is the only reason the mode exists.
		out.InsecureSkipVerify = true
	case TLSVerifyFull:
		if c.RootCert != "" {
			pool, err := loadCertPool(c.RootCert)
			if err != nil {
				return nil, err
			}
			out.RootCAs = pool
		}
	default:
		return nil, fmt.Errorf("unknown tls mode %q", c.Mode)
	}
	if c.ClientCert != "" || c.ClientKey != "" {
		cert, err := tls.LoadX509KeyPair(expandPath(c.ClientCert), expandPath(c.ClientKey))
		if err != nil {
			return nil, fmt.Errorf("load client certificate: %w", err)
		}
		out.Certificates = []tls.Certificate{cert}
	}
	return out, nil
}

func loadCertPool(path string) (*x509.CertPool, error) {
	pem, err := os.ReadFile(expandPath(path))
	if err != nil {
		return nil, fmt.Errorf("read root_cert: %w", err)
	}
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(pem) {
		return nil, fmt.Errorf("root_cert %s contains no PEM certificates", path)
	}
	return pool, nil
}

func expandPath(path string) string {
	expanded, err := expandHome(path)
	if err != nil {
		return path
	}
	return expanded
}
