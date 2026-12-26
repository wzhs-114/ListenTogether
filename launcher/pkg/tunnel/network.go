package tunnel

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	_ "embed"
	"errors"
	"net"
	"net/http"
	"net/url"
	"time"
)

type Check struct {
	ID    string `json:"id"`
	MS    int64  `json:"ms"`
	Issue string `json:"issue"`
}
type NetworkReport struct {
	Checks []Check `json:"checks"`
}

func inviteCheck(ctx context.Context, transport http.RoundTripper) error {
	// Even a 404 proves the HTTPS path works. Only a real POST can assess
	// provisioning. Never follow redirects or send application credentials.
	req, _ := http.NewRequestWithContext(ctx, http.MethodHead, InviteService+"/", nil)
	resp, err := transport.RoundTrip(req)
	if err == nil {
		resp.Body.Close()
	}
	return err
}

// The bundled connector uses a private set of Cloudflare roots. Never add
// them to the Windows trust store or to the HTTPS invitation transport.
//
//go:embed cloudflare_roots.pem
var edgeRoots []byte

func edgeCheck(ctx context.Context, region string) error {
	// Match the SNI used by the actual HTTP/2 connector, not just a TCP ping.
	roots := x509.NewCertPool()
	roots.AppendCertsFromPEM(edgeRoots)
	d := tls.Dialer{Config: &tls.Config{ServerName: "h2.cftunnel.com", RootCAs: roots, MinVersion: tls.VersionTLS12}}
	conn, err := d.DialContext(ctx, "tcp", region+".v2.argotunnel.com:7844")
	if err == nil {
		conn.Close()
	}
	return err
}

type probe struct {
	id  string
	run func(context.Context) error
}

func CheckNetwork(proxy *url.URL) NetworkReport {
	checks := []probe{{"default", func(ctx context.Context) error { return inviteCheck(ctx, inviteTransport(nil)) }}}
	if proxy != nil {
		checks = append(checks, probe{"proxy", func(ctx context.Context) error { return inviteCheck(ctx, inviteTransport(proxy)) }})
	}
	for _, region := range []string{"region1", "region2"} {
		checks = append(checks, probe{region, func(ctx context.Context) error { return edgeCheck(ctx, region) }})
	}
	return runChecks(checks, 5*time.Second)
}

func runChecks(checks []probe, timeout time.Duration) NetworkReport {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	results := make([]Check, len(checks))
	done := make(chan Check, len(checks))
	for i, p := range checks {
		results[i] = Check{ID: p.id, MS: timeout.Milliseconds(), Issue: "超时"}
		go func() {
			start := time.Now()
			err := p.run(ctx)
			c := Check{ID: p.id, MS: time.Since(start).Milliseconds()}
			if err != nil {
				var dns *net.DNSError
				var cert *tls.CertificateVerificationError
				var n net.Error
				switch {
				case errors.As(err, &n) && n.Timeout():
					c.Issue = "超时"
				case errors.As(err, &dns):
					c.Issue = "域名解析失败"
				case errors.As(err, &cert):
					c.Issue = "证书异常"
				default:
					c.Issue = "连接失败"
				}
			}
			done <- c
		}()
	}
	for range checks {
		select {
		case c := <-done:
			for i, v := range results {
				if v.ID == c.ID {
					results[i] = c
				}
			}
		case <-ctx.Done():
			return NetworkReport{results}
		}
	}
	return NetworkReport{results}
}
