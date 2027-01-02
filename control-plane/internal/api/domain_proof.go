package api

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"

	"github.com/D2LE2/norix/control-plane/internal/auth"
	"github.com/D2LE2/norix/control-plane/internal/db"
	paasv1 "github.com/D2LE2/norix/control-plane/internal/gen/v1"
	"github.com/jackc/pgx/v5/pgxpool"
)

type textResolver interface {
	LookupTXT(ctx context.Context, name string) ([]string, error)
}

// proofResolver looks for the codes of the domains (#829).
var proofResolver textResolver = net.DefaultResolver

// proofCheck is the record that a domain waits for. State: missing, or unknown when the DNS did not answer.
type proofCheck struct {
	db.DomainProof
	State string `json:"state"`
}

// proveDomain looks for the code in the DNS of a domain. nil: it is there.
func proveDomain(ctx context.Context, pool *pgxpool.Pool, org, hostname string, proof db.DomainProof) (*proofCheck, error) {
	lookup, cancel := context.WithTimeout(ctx, domainCheckTimeout)
	defer cancel()
	found, err := proofResolver.LookupTXT(lookup, proof.Name+".")
	var notFound *net.DNSError
	if err != nil && !(errors.As(err, &notFound) && notFound.IsNotFound) {
		return &proofCheck{proof, "unknown"}, nil
	}
	proved, err := db.ProveDomain(ctx, pool, org, hostname, found)
	if err != nil {
		return nil, err
	}
	if !proved {
		return &proofCheck{proof, "missing"}, nil
	}
	NotifyDesiredChanged("")
	return nil, nil
}

// proveWaiting looks at the DNS only for the domains that wait.
func proveWaiting(ctx context.Context, pool *pgxpool.Pool, org string, pages []db.DomainPage) (checks map[string]*proofCheck, proved bool, err error) {
	checks = map[string]*proofCheck{}
	slots := make(chan struct{}, domainChecksAtOnce)
	var lock sync.Mutex
	var wait sync.WaitGroup
	for _, page := range pages {
		if page.Proof == nil {
			continue
		}
		wait.Go(func() {
			slots <- struct{}{}
			defer func() { <-slots }()
			check, problem := proveDomain(ctx, pool, org, page.Hostname, *page.Proof)
			lock.Lock()
			defer lock.Unlock()
			checks[page.ID] = check
			proved = proved || check == nil
			err = errors.Join(err, problem)
		})
	}
	wait.Wait()
	return checks, proved, err
}

// DomainProofHandler says if the new domains need a code, and the owner changes it.
func DomainProofHandler(appPool, systemPool *pgxpool.Pool) http.HandlerFunc {
	return func(response http.ResponseWriter, request *http.Request) {
		identity, err := identityFromRequest(request, systemPool)
		if err != nil {
			refuse(response, err)
			return
		}
		if request.Method == http.MethodPut {
			if requireOwner(identity) != nil {
				http.Error(response, "owner role required", http.StatusForbidden)
				return
			}
			var body struct {
				Enabled *bool `json:"enabled"`
			}
			if json.NewDecoder(http.MaxBytesReader(response, request.Body, 1<<10)).Decode(&body) != nil || body.Enabled == nil {
				http.Error(response, "enabled is required", http.StatusBadRequest)
				return
			}
			if err := db.SetDomainProof(request.Context(), appPool, identity.OrganizationID, *body.Enabled, db.AuditActor{UserID: identity.UserID, Email: identity.Email}); err != nil {
				http.Error(response, internalError("change the code of the domains", err).Error(), http.StatusInternalServerError)
				return
			}
			NotifyDesiredChanged("")
		}
		enabled, err := db.DomainProofWanted(request.Context(), appPool, identity.OrganizationID)
		if err != nil {
			http.Error(response, internalError("read for a page", err).Error(), http.StatusInternalServerError)
			return
		}
		writeJSON(response, map[string]bool{"enabled": enabled})
	}
}

// proveStackDomains looks for the code of each name before a Compose app is saved: db refuses the ones without it.
func proveStackDomains(ctx context.Context, pool *pgxpool.Pool, org string, domains map[string]string) error {
	for _, hostname := range domains {
		proof, err := db.GetDomainProof(ctx, pool, org, db.NormalizeHostname(hostname))
		if err == nil && proof != nil {
			_, err = proveDomain(ctx, pool, org, hostname, *proof)
		}
		if err != nil {
			return internalError("look for the code of a domain", err)
		}
	}
	return nil
}

// withProofs adds the record that each port waits for.
func (service SandboxService) withProofs(ctx context.Context, org string, item db.Sandbox, ports []*paasv1.SandboxPort) error {
	named := false
	for _, port := range ports {
		named = named || port.Domain != ""
	}
	if !named {
		return nil
	}
	waiting, err := db.WaitingPorts(ctx, service.pool, org, item.ID)
	if err != nil {
		return internalError("look for the code of a port", err)
	}
	for _, port := range ports {
		if proof, waits := waiting[port.Domain]; waits && port.Domain != "" {
			port.ProofName, port.ProofValue = proof.Name, proof.Value
		}
	}
	return nil
}

// CheckSandboxPort looks for the code of a port. When it is there, the port opens and its token is a new one: nobody
// has seen the other.
func (service SandboxService) CheckSandboxPort(ctx context.Context, request *paasv1.CheckSandboxPortRequest) (*paasv1.CheckSandboxPortResponse, error) {
	identity, err := service.mutator(ctx)
	if err != nil {
		return nil, err
	}
	org := identity.OrganizationID
	item, err := db.GetSandbox(ctx, service.pool, org, request.GetId())
	if err != nil {
		return nil, sandboxError("check a port", err)
	}
	var out *paasv1.SandboxPort
	for _, port := range sandboxToProto(item).GetPorts() {
		if port.Port == request.GetPort() {
			out = port
		}
	}
	if out == nil {
		return nil, sandboxError("check a port", db.SandboxProblemf(db.SandboxInvalid, "the port %d is not open", request.GetPort()))
	}
	if err := service.withProofs(ctx, org, item, []*paasv1.SandboxPort{out}); err != nil {
		return nil, err
	}
	if out.ProofName == "" {
		return &paasv1.CheckSandboxPortResponse{Port: out}, nil
	}
	check, err := proveDomain(ctx, service.pool, org, out.Domain, db.DomainProof{Name: out.ProofName, Value: out.ProofValue})
	if err != nil {
		return nil, internalError("look for the code of a port", err)
	}
	if check != nil {
		return &paasv1.CheckSandboxPortResponse{Port: out, DnsFailed: check.State == "unknown"}, nil
	}
	out.ProofName, out.ProofValue = "", ""
	if out.Access == sandboxToken {
		token, hash, err := auth.NewSessionToken()
		if err != nil {
			return nil, internalError("make a token", err)
		}
		if _, err := db.ChangeSandboxPorts(ctx, service.pool, org, item.ID, func(ports []db.SandboxPort) ([]db.SandboxPort, error) {
			for i := range ports {
				if ports[i].Port == out.Port && ports[i].Access == sandboxToken {
					ports[i].TokenHash = hex.EncodeToString(hash)
				}
			}
			return ports, nil
		}); err != nil {
			return nil, sandboxError("open a port", err)
		}
		out.Token = token
	}
	service.audit(ctx, identity, "port_opened", item, map[string]string{"port": strconv.Itoa(int(out.Port)), "access": out.Access, "domain": strings.ToLower(out.Domain)})
	return &paasv1.CheckSandboxPortResponse{Port: out}, nil
}
