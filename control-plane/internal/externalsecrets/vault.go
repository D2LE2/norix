package externalsecrets

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

// vault reads the KV engine, version 2, of HashiCorp Vault and OpenBao.
// https://developer.hashicorp.com/vault/api-docs/secret/kv/kv-v2
type vault struct {
	config Config
	client *http.Client
	sign   func(ctx context.Context, audience string) (string, error)

	mu      sync.Mutex
	token   string
	expires time.Time
}

func (v *vault) call(ctx context.Context, method, path, token string, body, out any) (int, error) {
	request, _, err := newRequest(ctx, method, v.config.Address+"/v1/"+path, body)
	if err != nil {
		return 0, err
	}
	if token != "" {
		request.Header.Set("X-Vault-Token", token)
	}
	if v.config.Namespace != "" {
		request.Header.Set("X-Vault-Namespace", v.config.Namespace)
	}
	status, answer, err := send(v.client, request)
	if err != nil {
		return status, err
	}
	switch {
	case status == http.StatusOK:
		if json.Unmarshal(answer, out) != nil {
			return status, ErrDown
		}
		return status, nil
	case status == http.StatusNotFound:
		return status, ErrNotFound
	default:
		return status, ErrDenied
	}
}

// login keeps its token until a bit before it ends.
func (v *vault) login(ctx context.Context) (string, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.token != "" && time.Now().Before(v.expires) {
		return v.token, nil
	}
	var answer struct {
		Auth struct {
			ClientToken   string `json:"client_token"`
			LeaseDuration int64  `json:"lease_duration"`
		} `json:"auth"`
	}
	path, body := "auth/approle/login", map[string]string{"role_id": v.config.RoleID, "secret_id": v.config.SecretID}
	if v.config.JWTRole != "" {
		token, err := v.sign(ctx, v.config.JWTAudience)
		if err != nil {
			return "", err
		}
		path, body = "auth/jwt/login", map[string]string{"role": v.config.JWTRole, "jwt": token}
	}
	_, err := v.call(ctx, http.MethodPost, path, "", body, &answer)
	if err != nil || answer.Auth.ClientToken == "" {
		if errors.Is(err, ErrDown) {
			return "", err
		}
		return "", ErrDenied
	}
	v.token = answer.Auth.ClientToken
	v.expires = time.Now().Add(time.Duration(answer.Auth.LeaseDuration) * time.Second * 4 / 5)
	return v.token, nil
}

func (v *vault) Enter(ctx context.Context) error {
	_, err := v.login(ctx)
	return err
}

func (v *vault) Get(ctx context.Context, path, key string) (string, error) {
	engine, rest, ok := strings.Cut(strings.Trim(path, "/"), "/")
	if !ok || key == "" {
		return "", errors.New("a secret of Vault is ENGINE/PATH#KEY, for example kv/app#DB_PASSWORD")
	}
	parts := strings.Split(rest, "/")
	for i, part := range parts {
		if part == "" || part == "." || part == ".." {
			return "", ErrNotFound
		}
		parts[i] = url.PathEscape(part)
	}
	for again := true; ; again = false {
		token, err := v.login(ctx)
		if err != nil {
			return "", err
		}
		var answer struct {
			Data struct {
				Data map[string]json.RawMessage `json:"data"`
			} `json:"data"`
		}
		status, err := v.call(ctx, http.MethodGet, url.PathEscape(engine)+"/data/"+strings.Join(parts, "/"), token, nil, &answer)
		if status == http.StatusForbidden && again {
			// Somebody could have ended the token.
			v.mu.Lock()
			v.token = ""
			v.mu.Unlock()
			continue
		}
		if err != nil {
			return "", err
		}
		return field(answer.Data.Data, key)
	}
}
