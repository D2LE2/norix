package api

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/D2LE2/norix/control-plane/internal/db"
	"github.com/jackc/pgx/v5/pgxpool"
)

// domainCheck is what the panel sees from outside: the proxy says "active" when it has the route, also
// when no DNS record takes the visits there (#302).
type domainCheck struct {
	db.DomainPage
	// Address is where the DNS has to point. Empty: the panel does not know the public address of the node.
	Address string `json:"address"`
	// DNS: local (needs no record), missing, other (it points to another place), ok, unknown.
	DNS   string   `json:"dns"`
	Found []string `json:"found"`
	// Certificate: internal, ok, waiting (no valid one yet), closed (port 443 does not answer), unknown.
	Certificate string `json:"certificate"`
	// Proof is the record that is missing. Until it is there, the domain does not open (#829).
	Proof *proofCheck `json:"proof"`
}

type hostResolver interface {
	LookupNetIP(ctx context.Context, network, host string) ([]netip.Addr, error)
}

const (
	domainCheckTimeout = 3 * time.Second
	domainChecksAtOnce = 8
)

// DomainsHandler lists the domains, or gives one.
func DomainsHandler(appPool, systemPool *pgxpool.Pool) http.HandlerFunc {
	return func(response http.ResponseWriter, request *http.Request) {
		identity, err := identityFromRequest(request, systemPool)
		if err != nil {
			refuse(response, err)
			return
		}
		id := request.PathValue("domainID")
		pages, err := db.ListDomainPages(request.Context(), appPool, identity.OrganizationID, id)
		if err != nil {
			http.Error(response, internalError("read for a page", err).Error(), http.StatusInternalServerError)
			return
		}
		proofs, proved, err := proveWaiting(request.Context(), appPool, identity.OrganizationID, pages)
		if err == nil && proved {
			pages, err = db.ListDomainPages(request.Context(), appPool, identity.OrganizationID, id)
		}
		if err != nil {
			http.Error(response, internalError("look for the codes of the domains", err).Error(), http.StatusInternalServerError)
			return
		}
		checks := checkDomains(request.Context(), net.DefaultResolver, pages, panelAddress(request.Context(), net.DefaultResolver), ownPrefixes())
		for i := range checks {
			if checks[i].DomainPage.Proof != nil {
				checks[i].Proof = proofs[checks[i].ID]
			}
		}
		if id == "" {
			writeJSON(response, map[string]any{"domains": checks})
			return
		}
		if len(checks) == 0 {
			http.Error(response, "domain not found", http.StatusNotFound)
			return
		}
		writeJSON(response, checks[0])
	}
}

func checkDomains(ctx context.Context, resolver hostResolver, pages []db.DomainPage, panel netip.Addr, own []netip.Prefix) []domainCheck {
	checks := make([]domainCheck, len(pages))
	slots := make(chan struct{}, domainChecksAtOnce)
	var wait sync.WaitGroup
	for index, page := range pages {
		wait.Add(1)
		go func() {
			defer wait.Done()
			slots <- struct{}{}
			defer func() { <-slots }()
			check := checkDNS(ctx, resolver, page, panel, own)
			switch {
			case check.TLSMode == "internal":
				check.Certificate = "internal"
			case check.Address == "" || check.DNS == "missing" || page.Proof != nil: // no certificate without DNS
				check.Certificate = "unknown"
			default:
				check.Certificate = certificateState(ctx, net.JoinHostPort(check.Address, db.EdgeHTTPSPort()), check.Hostname, nil)
			}
			checks[index] = check
		}()
	}
	wait.Wait()
	return checks
}

func checkDNS(ctx context.Context, resolver hostResolver, page db.DomainPage, panel netip.Addr, own []netip.Prefix) domainCheck {
	check := domainCheck{DomainPage: page, Found: []string{}}
	want := panel
	// The node of the panel has a loopback or a Docker address.
	if ip, ok := parseAddress(page.NodeAddress); ok && !ip.IsLoopback() && !isTrusted(ip, own) {
		want = ip
	}
	if page.Node != "" && want.IsValid() {
		check.Address = want.String()
	}
	if db.IsLocalName(page.Hostname) {
		check.DNS = "local"
		return check
	}
	ctx, cancel := context.WithTimeout(ctx, domainCheckTimeout)
	defer cancel()
	// The final dot: only this name, without the search domains of the server.
	addresses, err := resolver.LookupNetIP(ctx, "ip", strings.Replace(page.Hostname, "*", "norix-check", 1)+".")
	var notFound *net.DNSError
	if err != nil && !(errors.As(err, &notFound) && notFound.IsNotFound) {
		check.DNS = "unknown"
		return check
	}
	check.DNS = "missing"
	for _, address := range addresses {
		address = address.Unmap()
		if check.Address != "" && address == want {
			check.DNS = "ok"
		}
		// A private address would say how the network of the panel is.
		if address == want || !address.IsPrivate() && !address.IsLoopback() && !address.IsLinkLocalUnicast() {
			check.Found = append(check.Found, address.String())
		}
	}
	if len(addresses) > 0 && check.DNS != "ok" {
		check.DNS = "other"
		if check.Address == "" {
			check.DNS = "unknown"
		}
	}
	return check
}

// panelAddress is the public address of the server of the panel, or nothing when it is not known.
func panelAddress(ctx context.Context, resolver hostResolver) netip.Addr {
	public, err := url.Parse(strings.TrimSpace(os.Getenv("NORIX_PUBLIC_URL")))
	if err != nil || public.Hostname() == "" {
		return netip.Addr{}
	}
	ip, ok := parseAddress(public.Hostname())
	if !ok {
		if db.IsLocalName(public.Hostname()) {
			return netip.Addr{}
		}
		ctx, cancel := context.WithTimeout(ctx, domainCheckTimeout)
		defer cancel()
		found, err := resolver.LookupNetIP(ctx, "ip4", public.Hostname()+".")
		if err != nil || len(found) == 0 {
			return netip.Addr{}
		}
		ip = found[0].Unmap()
	}
	if ip.IsLoopback() || ip.IsUnspecified() {
		return netip.Addr{}
	}
	return ip
}

// certificateState opens the domain on its node, as a browser does. It only connects to a node.
func certificateState(ctx context.Context, address, hostname string, roots *x509.CertPool) string {
	ctx, cancel := context.WithTimeout(ctx, domainCheckTimeout)
	defer cancel()
	connection, err := (&net.Dialer{}).DialContext(ctx, "tcp", address)
	if err != nil {
		return "closed"
	}
	defer connection.Close()
	client := tls.Client(connection, &tls.Config{ServerName: strings.Replace(hostname, "*", "norix-check", 1), RootCAs: roots, MinVersion: tls.VersionTLS12})
	if err := client.HandshakeContext(ctx); err != nil {
		return "waiting"
	}
	return "ok"
}
