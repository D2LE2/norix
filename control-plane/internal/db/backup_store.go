package db

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/D2LE2/norix/control-plane/internal/gitssrf"
	"github.com/jackc/pgx/v5"
)

// backupStore is a bucket outside of the nodes: the one that a person chose in the panel, or the one of the
// NORIX_BACKUP_S3_ settings, which has no id.
type backupStore struct {
	id                                                                                  string
	service, accessKey, secretKey, sessionToken, region, endpoint, bucket, prefixFolder string
	pathStyle                                                                           bool
}

var errNoBackupStore = errors.New("there is no place outside of the nodes for the backups")

// settingsStore is the one of the settings, or nil. An incomplete one gives an error.
func settingsStore() (*backupStore, error) {
	store := &backupStore{
		bucket:       firstEnv("NORIX_BACKUP_S3_BUCKET", "AWS_S3_BUCKET"),
		accessKey:    firstEnv("NORIX_BACKUP_S3_ACCESS_KEY_ID", "NORIX_AWS_ACCESS_KEY_ID", "AWS_ACCESS_KEY_ID"),
		secretKey:    firstEnv("NORIX_BACKUP_S3_SECRET_ACCESS_KEY", "NORIX_AWS_SECRET_ACCESS_KEY", "AWS_SECRET_ACCESS_KEY"),
		sessionToken: firstEnv("NORIX_BACKUP_S3_SESSION_TOKEN", "AWS_SESSION_TOKEN"),
		region:       firstEnv("NORIX_BACKUP_S3_REGION", "AWS_REGION", "AWS_DEFAULT_REGION"),
		endpoint:     strings.TrimRight(firstEnv("NORIX_BACKUP_S3_ENDPOINT", "AWS_ENDPOINT_URL"), "/"),
		prefixFolder: backupPrefix(),
	}
	if store.bucket == "" {
		return nil, nil
	}
	if store.region == "" {
		store.region = "us-east-1"
	}
	store.pathStyle = store.endpoint != "" || strings.EqualFold(os.Getenv("NORIX_BACKUP_S3_PATH_STYLE"), "1")
	if store.accessKey == "" || store.secretKey == "" {
		return store, errors.New("S3 access key/secret required (AWS_ACCESS_KEY_ID / AWS_SECRET_ACCESS_KEY or NORIX_* equivalents)")
	}
	return store, nil
}

const backupStoreColumns = `id::text, service, endpoint, region, bucket, access_key_id, secret_ciphertext, secret_nonce`

func scanBackupStore(row pgx.Row) (*backupStore, error) {
	store := &backupStore{prefixFolder: backupPrefix(), pathStyle: true}
	var ciphertext, nonce []byte
	if err := row.Scan(&store.id, &store.service, &store.endpoint, &store.region, &store.bucket, &store.accessKey, &ciphertext, &nonce); err != nil {
		return nil, err
	}
	var err error
	if store.secretKey, err = openVariableValue(ciphertext, nonce); err != nil {
		return store, errors.New("the secret key of the destination was saved with another key of the panel: write it again")
	}
	return store, nil
}

// currentStore is where a new backup goes, or nil: it stays on its node. The tenant is set in tx.
func currentStore(ctx context.Context, tx pgx.Tx) (*backupStore, error) {
	store, err := scanBackupStore(tx.QueryRow(ctx, `SELECT `+backupStoreColumns+` FROM backup_destinations WHERE current`))
	if errors.Is(err, pgx.ErrNoRows) {
		return settingsStore()
	}
	return store, err
}

// storeOf is where a backup that already exists is.
func storeOf(ctx context.Context, tx pgx.Tx, id string) (*backupStore, error) {
	if id != "" {
		store, err := scanBackupStore(tx.QueryRow(ctx, `SELECT `+backupStoreColumns+` FROM backup_destinations WHERE id::text = $1`, id))
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, errNoBackupStore
		}
		return store, err
	}
	store, err := settingsStore()
	if store == nil && err == nil {
		err = errNoBackupStore
	}
	return store, err
}

// client checks each connection of an address that a person wrote: it can be of the local network, but not of
// this machine nor of the metadata of a cloud. NORIX_GIT_SSRF_ALLOWLIST opens the rest.
func (s *backupStore) client() *http.Client {
	if s.id == "" && s.service == "" {
		return http.DefaultClient
	}
	client := gitssrf.PolicyFromEnv().WithPrivateNetworks().HTTPClient(0)
	// S3 does not need them, and one could point to any page of the local network.
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return client
}

func (s *backupStore) databaseKey(databaseID, file string) string {
	return s.prefixFolder + "/" + databaseID + "/" + file
}

func (s *backupStore) volumeKey(workloadID, file string) string {
	return s.prefixFolder + "/volumes/" + workloadID + "/" + file
}

func (s *backupStore) panelKey(file string) string { return s.prefixFolder + "/panel/" + file }

func backupPrefix() string {
	prefix := strings.Trim(firstEnv("NORIX_BACKUP_S3_PREFIX", "NORIX_BACKUP_PREFIX"), "/")
	if prefix == "" {
		prefix = "norix/managed"
	}
	return prefix
}

func firstEnv(keys ...string) string {
	for _, key := range keys {
		if v := strings.TrimSpace(os.Getenv(key)); v != "" {
			return v
		}
	}
	return ""
}

func (s *backupStore) objectURL(key string) (string, string) {
	key = strings.TrimPrefix(key, "/")
	if s.endpoint == "" {
		host := s.bucket + ".s3.amazonaws.com"
		return "https://" + host + "/" + key, host
	}
	u, err := url.Parse(s.endpoint)
	if err != nil {
		host := strings.TrimPrefix(strings.TrimPrefix(s.endpoint, "https://"), "http://")
		return s.endpoint + "/" + s.bucket + "/" + key, host
	}
	host := u.Host
	if s.pathStyle {
		u.Path = strings.TrimRight(u.Path, "/") + "/" + s.bucket + "/" + key
	} else {
		host = s.bucket + "." + u.Host
		u.Host = host
		u.Path = "/" + key
	}
	return u.String(), host
}

// presign returns a URL that allows one request on one object for a time (SigV4 in the query).
func (s *backupStore) presign(method, key string, extra url.Values, now time.Time, valid time.Duration) (string, error) {
	rawURL, host := s.objectURL(key)
	target, err := url.Parse(rawURL)
	if err != nil {
		return "", err
	}
	stamp := now.UTC().Format("20060102T150405Z")
	scope := stamp[:8] + "/" + s.region + "/s3/aws4_request"
	query := url.Values{
		"X-Amz-Algorithm":     {"AWS4-HMAC-SHA256"},
		"X-Amz-Credential":    {s.accessKey + "/" + scope},
		"X-Amz-Date":          {stamp},
		"X-Amz-Expires":       {strconv.Itoa(int(valid.Seconds()))},
		"X-Amz-SignedHeaders": {"host"},
	}
	if s.sessionToken != "" {
		query.Set("X-Amz-Security-Token", s.sessionToken)
	}
	for name, values := range extra {
		query[name] = values
	}
	// Encode sorts the keys, as the signature needs; it writes spaces as "+", which S3 does not accept.
	canonicalQuery := strings.ReplaceAll(query.Encode(), "+", "%20")
	request := strings.Join([]string{method, target.EscapedPath(), canonicalQuery, "host:" + host + "\n", "host", "UNSIGNED-PAYLOAD"}, "\n")
	toSign := strings.Join([]string{"AWS4-HMAC-SHA256", stamp, scope, sha256Hex([]byte(request))}, "\n")
	signature := hex.EncodeToString(hmacSHA256(awsSigningKey(s.secretKey, stamp[:8], s.region, "s3"), []byte(toSign)))
	target.RawQuery = canonicalQuery + "&X-Amz-Signature=" + signature
	return target.String(), nil
}

// transfer is presign for an agent, which needs time for a large file.
func (s *backupStore) transfer(method, key string) (string, error) {
	return s.presign(method, key, nil, time.Now(), transferTime)
}

func awsSigningKey(secret, dateStamp, region, service string) []byte {
	kDate := hmacSHA256([]byte("AWS4"+secret), []byte(dateStamp))
	kRegion := hmacSHA256(kDate, []byte(region))
	kService := hmacSHA256(kRegion, []byte(service))
	return hmacSHA256(kService, []byte("aws4_request"))
}

func hmacSHA256(key, data []byte) []byte {
	m := hmac.New(sha256.New, key)
	_, _ = m.Write(data)
	return m.Sum(nil)
}

func sha256Hex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func storeProblem(err error) string { return fmt.Sprintf("S3 is not set up correctly: %v", err) }
