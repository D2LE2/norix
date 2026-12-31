// Package externalsecrets reads secrets from the manager where a team keeps them (#483): HashiCorp Vault or
// OpenBao, and AWS Secrets Manager. Norix saves how to find a secret, and never its value.
package externalsecrets

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/D2LE2/norix/control-plane/internal/gitssrf"
)

// Config is saved encrypted.
type Config struct {
	Kind string `json:"kind"` // vault | aws
	// Vault: its address. AWS: empty, or another server that speaks the same.
	Address string `json:"address,omitempty"`
	// Vault, with AppRole.
	Namespace string `json:"namespace,omitempty"`
	RoleID    string `json:"role_id,omitempty"`
	SecretID  string `json:"secret_id,omitempty"`
	// Vault, with a token that Norix signs (#491): there is no key to save.
	JWTRole     string `json:"jwt_role,omitempty"`
	JWTAudience string `json:"jwt_audience,omitempty"`
	// AWS.
	Region          string `json:"region,omitempty"`
	AccessKeyID     string `json:"access_key_id,omitempty"`
	SecretAccessKey string `json:"secret_access_key,omitempty"`
}

// These are the errors that a person can solve. None of them has the path or the value of a secret.
var (
	ErrNotFound = errors.New("the secret does not exist there (SECRET_NOT_FOUND)")
	ErrDenied   = errors.New("the credentials of the store cannot read it (SECRET_DENIED)")
	ErrDown     = errors.New("the store does not answer (SECRET_STORE_DOWN)")
	ErrTooLarge = errors.New("the secret is larger than 64 KB (SECRET_TOO_LARGE)")
)

const requestTime = 8 * time.Second

var (
	reference = regexp.MustCompile(`\$\{secret:([a-z0-9][a-z0-9-]{0,39}):([^#{}]{1,900})(?:#([^{}]{1,256}))?\}`)
	awsRegion = regexp.MustCompile(`^[a-z]{2}(-[a-z]+)+-\d$`)
)

// Ref is where a secret is: ${secret:STORE:PATH#KEY}.
type Ref struct{ Store, Path, Key string }

// Refs returns the references of a text.
func Refs(text string) (refs []Ref) {
	if !strings.Contains(text, "${secret:") {
		return nil
	}
	for _, match := range reference.FindAllStringSubmatch(text, -1) {
		refs = append(refs, Ref{match[1], match[2], match[3]})
	}
	return refs
}

// Malformed says if something that looks like a reference is not one: the app would receive the text.
func Malformed(text string) bool {
	return strings.Count(text, "${secret:") != len(Refs(text))
}

// ExactRef builds one reference from its parts, which a person wrote apart. It is false when they are not
// the parts of only one.
func ExactRef(store, path, key string) (string, bool) {
	text := "${secret:" + store + ":" + path
	if key != "" {
		text += "#" + key
	}
	text += "}"
	refs := Refs(text)
	return text, len(refs) == 1 && refs[0] == Ref{store, path, key} && reference.FindString(text) == text
}

// Fill puts the values in the place of the references.
func Fill(text string, value func(Ref) string) string {
	return reference.ReplaceAllStringFunc(text, func(found string) string {
		match := reference.FindStringSubmatch(found)
		return value(Ref{match[1], match[2], match[3]})
	})
}

// Check says what is wrong with the settings, and returns what a person can see of them.
func (c *Config) Check(policy gitssrf.Policy) (hint string, err error) {
	c.Address = strings.TrimRight(strings.TrimSpace(c.Address), "/")
	switch c.Kind {
	case "vault":
		if c.JWTRole != "" {
			if c.JWTAudience == "" || c.RoleID != "" || c.SecretID != "" {
				return "", errors.New("with the identity of Norix, write the role and the audience, and no AppRole")
			}
		} else if c.RoleID == "" || c.SecretID == "" {
			return "", errors.New("write the role id and the secret id of an AppRole")
		}
		if c.Address == "" {
			return "", errors.New("write the address of Vault")
		}
	case "aws":
		if !awsRegion.MatchString(c.Region) {
			return "", errors.New("the region is like eu-west-1")
		}
		if c.AccessKeyID == "" || c.SecretAccessKey == "" {
			return "", errors.New("write the id of the access key and the secret access key")
		}
		if c.Address == "" {
			return "aws " + c.Region, nil
		}
	default:
		return "", errors.New("the kind is vault or aws")
	}
	address, err := url.Parse(c.Address)
	if err != nil || address.Host == "" || address.RawQuery != "" || address.Fragment != "" {
		return "", errors.New("the address is not valid")
	}
	if err := policy.ValidateWebhookURL(c.Address); err != nil {
		return "", fmt.Errorf("the address cannot be used: %w", err)
	}
	// The credentials travel there. Without TLS, only where the owner of the panel allowed it.
	if address.Scheme != "https" && !policy.Allows(address.Hostname()) {
		return "", errors.New("the address needs https")
	}
	return address.Scheme + "://" + address.Host, nil
}

// Provider reads secrets from one store.
type Provider interface {
	Get(ctx context.Context, path, key string) (string, error)
	// Enter says if the store answers and accepts the credentials, without reading anything.
	Enter(ctx context.Context) error
}

// New opens a store. `sign` gives the token of Norix for an audience.
func New(config Config, policy gitssrf.Policy, sign func(ctx context.Context, audience string) (string, error)) Provider {
	client := policy.HTTPClient(requestTime)
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	if config.Kind == "aws" {
		return &aws{config: config, client: client}
	}
	return &vault{config: config, client: client, sign: sign}
}

// send returns the answer and its status. Nothing of what the store says goes to the errors.
func send(client *http.Client, request *http.Request) (int, []byte, error) {
	response, err := client.Do(request)
	if err != nil {
		return 0, nil, ErrDown
	}
	defer response.Body.Close()
	body, err := io.ReadAll(io.LimitReader(response.Body, 1<<20))
	if err != nil || response.StatusCode >= 500 {
		return response.StatusCode, nil, ErrDown
	}
	return response.StatusCode, body, nil
}

func newRequest(ctx context.Context, method, address string, body any) (*http.Request, []byte, error) {
	var content []byte
	if body != nil {
		var err error
		if content, err = json.Marshal(body); err != nil {
			return nil, nil, err
		}
	}
	request, err := http.NewRequestWithContext(ctx, method, address, bytes.NewReader(content))
	return request, content, err
}

// field reads one value of a JSON object. A number or an object comes back as it is written.
func field(object map[string]json.RawMessage, key string) (string, error) {
	raw, ok := object[key]
	if !ok || string(raw) == "null" {
		return "", ErrNotFound
	}
	var text string
	if json.Unmarshal(raw, &text) == nil {
		return text, nil
	}
	return string(raw), nil
}
