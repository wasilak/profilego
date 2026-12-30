package profiler

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"io"
	"log"
	"math/big"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/wasilak/profilego/config"
)

func waitForHits(hits *atomic.Int32) bool {
	deadline := time.Now().Add(5 * time.Second)
	for hits.Load() == 0 && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	return hits.Load() > 0
}

func writePEM(t *testing.T, name, blockType string, der []byte) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, pem.EncodeToMemory(&pem.Block{Type: blockType, Bytes: der}), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// A server with a self-signed certificate is trusted when TLSCAPath points at that certificate.
func TestPyroscopeProfilerTLSCAPathTrustsServer(t *testing.T) {
	srv, hits := newTLSIngestServer(t)
	ca := writePEM(t, "ca.pem", "CERTIFICATE", srv.Certificate().Raw)

	if err := runTLSProfiler(t, config.Config{ServerAddress: srv.URL, EnableTLS: true, TLSCAPath: ca}); err != nil {
		t.Fatalf("run: %v", err)
	}
	if !waitForHits(hits) {
		t.Fatal("profiler did not reach /ingest although the server certificate is in TLSCAPath")
	}
}

func TestPyroscopeProfilerTLSCAPathErrors(t *testing.T) {
	srv := newIngestServer(t)
	empty := filepath.Join(t.TempDir(), "empty.pem")
	if err := os.WriteFile(empty, []byte("not a certificate"), 0o600); err != nil {
		t.Fatal(err)
	}
	for name, path := range map[string]string{"missing file": "/nope/ca.pem", "no certificates in file": empty} {
		t.Run(name, func(t *testing.T) {
			cfg := config.Config{ServerAddress: strings.Replace(srv.URL, "http://", "https://", 1), EnableTLS: true, TLSCAPath: path}
			if err := runTLSProfiler(t, cfg); err == nil {
				t.Fatal("expected error")
			}
		})
	}
}

// Mutual TLS: the server demands a client certificate, TLSCertPath and TLSKeyPath supply it.
func TestPyroscopeProfilerMutualTLS(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/ingest") {
			hits.Add(1)
		}
	}))
	srv.TLS = &tls.Config{ClientAuth: tls.RequireAnyClientCert, MinVersion: tls.VersionTLS12}
	srv.Config.ErrorLog = log.New(io.Discard, "", 0)
	srv.StartTLS()
	t.Cleanup(srv.Close)

	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: "profilego-test-client"},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(time.Hour),
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth},
	}
	certDER, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	keyDER, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	certPath := writePEM(t, "client.pem", "CERTIFICATE", certDER)
	keyPath := writePEM(t, "client-key.pem", "EC PRIVATE KEY", keyDER)
	ca := writePEM(t, "ca.pem", "CERTIFICATE", srv.Certificate().Raw)

	t.Run("without client certificate", func(t *testing.T) {
		_ = runTLSProfiler(t, config.Config{ServerAddress: srv.URL, EnableTLS: true, TLSCAPath: ca})
		time.Sleep(500 * time.Millisecond)
		if hits.Load() != 0 {
			t.Fatalf("server accepted a client without a certificate (%d hits)", hits.Load())
		}
	})
	t.Run("with client certificate", func(t *testing.T) {
		cfg := config.Config{ServerAddress: srv.URL, EnableTLS: true, TLSCAPath: ca, TLSCertPath: certPath, TLSKeyPath: keyPath}
		if err := runTLSProfiler(t, cfg); err != nil {
			t.Fatalf("run: %v", err)
		}
		if !waitForHits(&hits) {
			t.Fatal("profiler did not reach /ingest with a client certificate")
		}
	})
}
