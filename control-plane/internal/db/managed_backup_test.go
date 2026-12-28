package db

import (
	"net/url"
	"strings"
	"testing"
	"time"
)

func TestBackupS3PrefixDefault(t *testing.T) {
	t.Setenv("NORIX_BACKUP_S3_PREFIX", "")
	t.Setenv("NORIX_BACKUP_PREFIX", "")
	if got := backupPrefix(); got != "norix/managed" {
		t.Fatalf("prefix = %q", got)
	}
	t.Setenv("NORIX_BACKUP_S3_PREFIX", "backups/prod")
	if got := backupPrefix(); got != "backups/prod" {
		t.Fatalf("prefix = %q", got)
	}
}

// The example of the AWS documentation, "Authenticating Requests: Using Query Parameters".
func TestPresignS3MatchesTheAWSExample(t *testing.T) {
	for _, key := range []string{"NORIX_BACKUP_S3_REGION", "NORIX_BACKUP_S3_ENDPOINT", "AWS_ENDPOINT_URL", "NORIX_BACKUP_S3_PATH_STYLE",
		"NORIX_BACKUP_S3_SESSION_TOKEN", "AWS_SESSION_TOKEN"} {
		t.Setenv(key, "")
	}
	t.Setenv("NORIX_BACKUP_S3_BUCKET", "examplebucket")
	t.Setenv("NORIX_BACKUP_S3_ACCESS_KEY_ID", "AKIAIOSFODNN7EXAMPLE")
	t.Setenv("NORIX_BACKUP_S3_SECRET_ACCESS_KEY", "wJalrXUtnFEMI/K7MDENG/bPxRfiCYEXAMPLEKEY")
	t.Setenv("AWS_REGION", "us-east-1")
	store, err := settingsStore()
	if err != nil {
		t.Fatal(err)
	}
	got, err := store.presign("GET", "test.txt", nil, time.Date(2013, 5, 24, 0, 0, 0, 0, time.UTC), 24*time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := url.Parse(got)
	if err != nil {
		t.Fatal(err)
	}
	if signature := parsed.Query().Get("X-Amz-Signature"); signature != "aeeed9bbccd4d02ee5c0109b86d86835f995330da4c265957d157751f604d404" {
		t.Fatalf("signature = %s", signature)
	}
	if strings.Contains(got, "wJalr") {
		t.Fatal("the URL has the secret key")
	}
}
