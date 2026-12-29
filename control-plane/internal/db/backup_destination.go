package db

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/D2LE2/norix/control-plane/internal/gitssrf"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// ErrBackupDestination says what is wrong with the place of the backups. Its text is for the user.
var ErrBackupDestination = errors.New("")

func destinationError(format string, args ...any) error {
	return fmt.Errorf("%w"+format, append([]any{ErrBackupDestination}, args...)...)
}

// BackupDestination is the place outside of the nodes for the backups of the panel, the databases and the
// volumes (#484). The secret key only goes in.
type BackupDestination struct {
	Source      string `json:"source"`  // panel: chosen here; settings: NORIX_BACKUP_S3_; empty: none
	Service     string `json:"service"` // r2, s3, b2, other; empty for the settings
	Endpoint    string `json:"endpoint"`
	Bucket      string `json:"bucket"`
	AccessKeyID string `json:"access_key_id"`
	Problem     string `json:"problem"`
	SecretKey   string `json:"-"`
}

func describeStore(store *backupStore, problem error) (out BackupDestination) {
	if store == nil && problem == nil {
		return out
	}
	out.Source = "settings"
	if store != nil {
		out.Service, out.Endpoint, out.Bucket, out.AccessKeyID = store.service, store.endpoint, store.bucket, store.accessKey
		if store.id != "" {
			out.Source = "panel"
		}
	}
	if problem != nil {
		out.Problem = problem.Error()
	}
	return out
}

func GetBackupDestination(ctx context.Context, pool *pgxpool.Pool, tenantID string) (out BackupDestination, err error) {
	err = withTenantTx(ctx, pool, tenantID, func(tx pgx.Tx) error {
		store, problem := currentStore(ctx, tx)
		var database *pgconn.PgError
		if errors.As(problem, &database) || ctx.Err() != nil {
			return problem
		}
		out = describeStore(store, problem)
		return nil
	})
	return out, err
}

// CheckBackupDestination tries the current one again.
func CheckBackupDestination(ctx context.Context, pool *pgxpool.Pool, tenantID string) error {
	var store *backupStore
	if err := withTenantTx(ctx, pool, tenantID, func(tx pgx.Tx) (err error) {
		store, err = currentStore(ctx, tx)
		return err
	}); err != nil {
		return destinationError("%v", err)
	}
	if store == nil {
		return destinationError("%v", errNoBackupStore)
	}
	return store.check(ctx)
}

// SaveBackupDestination checks a place and starts to use it. Without a secret key it keeps the one that it has.
func SaveBackupDestination(ctx context.Context, pool *pgxpool.Pool, tenantID string, in BackupDestination, actor AuditActor) (out BackupDestination, err error) {
	store := &backupStore{
		service: in.Service, bucket: strings.TrimSpace(in.Bucket), accessKey: strings.TrimSpace(in.AccessKeyID), secretKey: strings.TrimSpace(in.SecretKey),
		prefixFolder: backupPrefix(), pathStyle: true,
	}
	if store.endpoint, err = cleanEndpoint(in.Endpoint); err != nil {
		return out, err
	}
	store.region = regionOf(store.service, store.endpoint)
	switch {
	case !slices.Contains([]string{"r2", "s3", "b2", "other"}, store.service):
		return out, destinationError("choose the service")
	case !bucketName.MatchString(store.bucket):
		return out, destinationError("the name of the bucket is not valid")
	case store.accessKey == "":
		return out, destinationError("write the id of the key")
	}
	if store.secretKey == "" {
		if err := withTenantTx(ctx, pool, tenantID, func(tx pgx.Tx) error {
			old, err := currentStore(ctx, tx)
			// Never the one of the settings of the server: only who has that server can use it.
			if err == nil && old != nil && old.id != "" && old.accessKey == store.accessKey {
				store.secretKey = old.secretKey
			}
			return err
		}); err != nil || store.secretKey == "" {
			return out, destinationError("write the secret key")
		}
	}
	if err := store.check(ctx); err != nil {
		return out, err
	}
	ciphertext, nonce, err := sealVariableValue(store.secretKey)
	if err != nil {
		return out, err
	}
	err = withTenantTx(ctx, pool, tenantID, func(tx pgx.Tx) error {
		// The first statement also makes two people who save at once wait for each other.
		if _, err := tx.Exec(ctx, `UPDATE backup_destinations SET current = FALSE WHERE current`); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `
			INSERT INTO backup_destinations (organization_id, service, endpoint, region, bucket, access_key_id, secret_ciphertext, secret_nonce)
			VALUES ($1::uuid, $2, $3, $4, $5, $6, $7, $8)
			ON CONFLICT (organization_id, endpoint, bucket) DO UPDATE SET service = $2, region = $4, access_key_id = $6,
				secret_ciphertext = $7, secret_nonce = $8, current = TRUE, updated_at = NOW()
			RETURNING id::text`, tenantID, store.service, store.endpoint, store.region, store.bucket, store.accessKey, ciphertext, nonce).Scan(&store.id); err != nil {
			return err
		}
		return writeAudit(ctx, tx, tenantID, "backup_destination.changed", "backup_destination", store.id, actor, map[string]string{
			"endpoint": store.endpoint, "bucket": store.bucket,
		})
	})
	return describeStore(store, nil), err
}

var (
	bucketName  = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{1,62}$`)
	knownRegion = regexp.MustCompile(`(?:^|\.)s3[.-]([a-z0-9-]+)\.[a-z0-9.-]+$`)
	s3Code      = regexp.MustCompile(`^[A-Za-z0-9]{1,60}$`)
	s3Region    = regexp.MustCompile(`^[a-z0-9-]{1,40}$`)
)

func cleanEndpoint(text string) (string, error) {
	text = strings.TrimRight(strings.TrimSpace(text), "/")
	if text != "" && !strings.Contains(text, "://") {
		text = "https://" + text
	}
	address, err := url.Parse(text)
	if err != nil || address.Hostname() == "" || address.Scheme != "https" && address.Scheme != "http" ||
		address.User != nil || address.RawQuery != "" || address.Fragment != "" || address.Path != "" {
		return "", destinationError("the address is not valid: it is like https://s3.eu-west-1.amazonaws.com, without the bucket")
	}
	if err := gitssrf.PolicyFromEnv().WithPrivateNetworks().ValidateWebhookURL(text); err != nil {
		return "", destinationError("the address %s does not answer, or it is not allowed", text)
	}
	return address.Scheme + "://" + strings.ToLower(address.Host), nil
}

// regionOf reads it from the address, because people do not have to know it. When it is another one, S3 says
// which, and check uses it.
func regionOf(service, endpoint string) string {
	if service == "r2" {
		return "auto"
	}
	_, host, _ := strings.Cut(endpoint, "://")
	if match := knownRegion.FindStringSubmatch(host); match != nil {
		return match[1]
	}
	return "us-east-1"
}

// check writes, reads and deletes a small file.
func (s *backupStore) check(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, 40*time.Second)
	defer cancel()
	key := s.panelKey("check-" + newVolumeOpID())
	content := []byte(rand.Text())
	_, err := s.call(ctx, http.MethodPut, key, nil, content)
	var answer *s3Error
	if errors.As(err, &answer) && s3Region.MatchString(answer.region) && answer.region != s.region {
		s.region = answer.region
		_, err = s.call(ctx, http.MethodPut, key, nil, content)
	}
	if err != nil {
		return s.explain("write", err)
	}
	read, readErr := s.call(ctx, http.MethodGet, key, nil, nil)
	deleteErr := s.delete(ctx, key)
	switch {
	case readErr != nil:
		return s.explain("read", readErr)
	case !bytes.Equal(read, content):
		return destinationError("it did not give back the same file that was written")
	case deleteErr != nil:
		return s.explain("delete", deleteErr)
	}
	return nil
}

func (s *backupStore) explain(action string, err error) error {
	var answer *s3Error
	if !errors.As(err, &answer) {
		return destinationError("the address %s does not answer, or it is not allowed", s.endpoint)
	}
	switch answer.code {
	case "InvalidAccessKeyId", "SignatureDoesNotMatch":
		return destinationError("the id of the key or the secret key is not right")
	case "NoSuchBucket":
		return destinationError("the bucket %q does not exist there", s.bucket)
	case "AccessDenied":
		return destinationError("the key cannot %s files in the bucket %q", action, s.bucket)
	}
	return destinationError("it could not %s a file: %s", action, answer.text)
}

const uploadPartSize = 16 << 20

// upload sends a file of this server.
func (s *backupStore) upload(ctx context.Context, path, key string) error {
	file, err := os.Open(path)
	if err != nil {
		return err
	}
	defer file.Close()
	uploadID, err := s.startUpload(ctx, key)
	if err != nil {
		return err
	}
	err = func() error {
		var etags []string
		buffer := make([]byte, uploadPartSize)
		for {
			count, readErr := io.ReadFull(file, buffer)
			if count > 0 {
				if len(etags) == maxUploadParts {
					return errors.New("the file is too large")
				}
				response, err := s.open(ctx, http.MethodPut, key, partQuery(uploadID, int32(len(etags)+1)), bytes.NewReader(buffer[:count]), int64(count))
				if err != nil {
					return err
				}
				response.Body.Close()
				etags = append(etags, response.Header.Get("ETag"))
			}
			if readErr == io.EOF || readErr == io.ErrUnexpectedEOF {
				return s.finishUpload(ctx, key, uploadID, etags)
			}
			if readErr != nil {
				return readErr
			}
		}
	}()
	if err != nil {
		_ = s.abortUpload(context.WithoutCancel(ctx), key, uploadID)
	}
	return err
}

// download writes the whole file, or nothing. psql runs what a backup says, so it must be the one that this panel
// made: others can write in the bucket.
func (s *backupStore) download(ctx context.Context, key, path, wanted string) error {
	response, err := s.open(ctx, http.MethodGet, key, nil, nil, 0)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	partial, err := os.CreateTemp(filepath.Dir(path), "download-*") // only the owner can read it
	if err != nil {
		return err
	}
	defer os.Remove(partial.Name())
	_, err = io.Copy(partial, response.Body)
	if closeErr := partial.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	if found, err := fileChecksum(partial.Name()); err != nil || found != wanted {
		return errors.Join(errors.New("the file outside is not the one that this panel saved, so it is not used"), err)
	}
	return os.Rename(partial.Name(), path)
}

// keepOutside copies a backup of the panel to the destination. The one of this server is good without it.
func keepOutside(ctx context.Context, pool *pgxpool.Pool, tenantID, path string) (remote bool, destination, problem string) {
	var store *backupStore
	err := withTenantTx(ctx, pool, tenantID, func(tx pgx.Tx) (err error) {
		store, err = currentStore(ctx, tx)
		return err
	})
	if err == nil && store == nil {
		return false, "", ""
	}
	if err == nil {
		err = store.upload(ctx, path, store.panelKey(filepath.Base(path)))
	}
	if err != nil {
		return false, "", "it is only on this server: " + err.Error()
	}
	return true, store.id, ""
}

func fileChecksum(path string) (string, error) {
	file, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer file.Close()
	sum := sha256.New()
	_, err = io.Copy(sum, file)
	return hex.EncodeToString(sum.Sum(nil)), err
}

// BackupFile returns the file of a backup of the panel, and brings it from the destination when this server
// does not have it.
func BackupFile(ctx context.Context, pool *pgxpool.Pool, tenantID string, backup Backup) (string, error) {
	path := filepath.Join(BackupDir(), filepath.Base(backup.Filename))
	if _, err := os.Stat(path); err == nil || !backup.Remote {
		return path, err
	}
	var store *backupStore
	if err := withTenantTx(ctx, pool, tenantID, func(tx pgx.Tx) (err error) {
		store, err = storeOf(ctx, tx, backup.destination)
		return err
	}); err != nil {
		return "", err
	}
	if err := os.MkdirAll(BackupDir(), 0o700); err != nil {
		return "", err
	}
	return path, store.download(ctx, store.panelKey(filepath.Base(backup.Filename)), path, backup.sha256)
}
