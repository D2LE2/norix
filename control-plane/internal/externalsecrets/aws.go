package externalsecrets

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	awscore "github.com/aws/aws-sdk-go-v2/aws"
	v4 "github.com/aws/aws-sdk-go-v2/aws/signer/v4"
)

// aws reads AWS Secrets Manager. One call does not need the whole SDK, only its signature.
// https://docs.aws.amazon.com/secretsmanager/latest/apireference/API_GetSecretValue.html
type aws struct {
	config Config
	client *http.Client
}

// errNoPolicy: AWS knows who asks, and its policy does not reach the secret.
var errNoPolicy = fmt.Errorf("%w", ErrDenied)

// Enter asks for a secret that nobody has: a good key usually has no permission for anything else.
func (a *aws) Enter(ctx context.Context) error {
	_, err := a.Get(ctx, "norix-check", "")
	if errors.Is(err, ErrNotFound) || err == errNoPolicy {
		return nil
	}
	return err
}

func (a *aws) Get(ctx context.Context, path, key string) (string, error) {
	address := a.config.Address
	if address == "" {
		address = "https://secretsmanager." + a.config.Region + ".amazonaws.com"
	}
	request, body, err := newRequest(ctx, http.MethodPost, address+"/", map[string]string{"SecretId": path})
	if err != nil {
		return "", err
	}
	request.Header.Set("Content-Type", "application/x-amz-json-1.1")
	request.Header.Set("X-Amz-Target", "secretsmanager.GetSecretValue")
	sum := sha256.Sum256(body)
	credentials := awscore.Credentials{AccessKeyID: a.config.AccessKeyID, SecretAccessKey: a.config.SecretAccessKey}
	if err := v4.NewSigner().SignHTTP(ctx, credentials, request, hex.EncodeToString(sum[:]), "secretsmanager", a.config.Region, time.Now()); err != nil {
		return "", err
	}
	status, answer, err := send(a.client, request)
	if err != nil {
		return "", err
	}
	var secret struct {
		Type         string  `json:"__type"`
		SecretString *string `json:"SecretString"`
	}
	if json.Unmarshal(answer, &secret) != nil {
		return "", ErrDown
	}
	switch {
	case status != http.StatusOK && strings.HasSuffix(secret.Type, "ResourceNotFoundException"): // the name of the service can go before
		return "", ErrNotFound
	case status == http.StatusTooManyRequests || strings.HasSuffix(secret.Type, "ThrottlingException"):
		return "", ErrDown
	case strings.HasSuffix(secret.Type, "AccessDeniedException"):
		return "", errNoPolicy
	case status != http.StatusOK:
		return "", ErrDenied
	case secret.SecretString == nil:
		return "", ErrNotFound // a binary one cannot be a variable
	case key == "":
		return *secret.SecretString, nil
	}
	var object map[string]json.RawMessage
	if json.Unmarshal([]byte(*secret.SecretString), &object) != nil {
		return "", ErrNotFound
	}
	return field(object, key)
}
