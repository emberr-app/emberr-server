package main

import (
	"encoding/base64"
	"strings"
	"testing"

	"filippo.io/age"

	"github.com/emberr-app/emberr-server/internal/auth"
)

const (
	testSettingValue = "test"
	testS3AccessKey  = "test-access-key"
	testS3SecretKey  = "test-secret-key"
)

func TestS3KeysAreBothSetOrBothEmpty(t *testing.T) {
	testCases := []struct {
		name            string
		accessKey       string
		secretKey       string
		wantMissingName string
	}{
		{name: "both set", accessKey: testS3AccessKey, secretKey: testS3SecretKey},
		{name: "both empty"},
		{name: "only the access key", accessKey: testS3AccessKey, wantMissingName: "EMBERR_S3_SECRET_KEY"},
		{name: "only the secret key", secretKey: testS3SecretKey, wantMissingName: "EMBERR_S3_ACCESS_KEY"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			setRequiredSettings(t)
			t.Setenv("EMBERR_S3_ACCESS_KEY", testCase.accessKey)
			t.Setenv("EMBERR_S3_SECRET_KEY", testCase.secretKey)

			settings, err := loadSettings()

			if testCase.wantMissingName != "" {
				if err == nil || err.Error() != "missing settings: "+testCase.wantMissingName {
					t.Fatalf("error = %v, want only %s named as missing", err, testCase.wantMissingName)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if settings.s3.AccessKey != testCase.accessKey || settings.s3.SecretKey != testCase.secretKey {
				t.Error("the loaded S3 keys differ from the ones set")
			}
		})
	}
}

func TestBackupSettings(t *testing.T) {
	newKey, err := age.GenerateHybridIdentity()
	if err != nil {
		t.Fatal(err)
	}
	oldKey, err := age.GenerateX25519Identity()
	if err != nil {
		t.Fatal(err)
	}
	testCases := []struct {
		name          string
		bucket        string
		publicKey     string
		wantBackupsOn bool
		wantError     string
	}{
		{name: "both set", bucket: "backups", publicKey: newKey.Recipient().String(), wantBackupsOn: true},
		{name: "both empty"},
		{name: "only the bucket", bucket: "backups", wantError: "missing settings: EMBERR_BACKUP_PUBLIC_KEY"},
		{name: "only the public key", publicKey: newKey.Recipient().String(), wantError: "missing settings: EMBERR_BACKUP_BUCKET"},
		{name: "broken public key", bucket: "backups", publicKey: "age1pq1broken", wantError: "not a valid age public key"},
		{name: "old public key", bucket: "backups", publicKey: oldKey.Recipient().String(), wantError: "make a new key pair"},
		{name: "secret key", bucket: "backups", publicKey: newKey.String(), wantError: "holds a secret key"},
		{name: "old secret key", bucket: "backups", publicKey: oldKey.String(), wantError: "holds a secret key"},
		{name: "same bucket as the files", bucket: testSettingValue, publicKey: newKey.Recipient().String(), wantError: "must be another bucket"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			setRequiredSettings(t)
			t.Setenv("EMBERR_S3_ACCESS_KEY", "")
			t.Setenv("EMBERR_S3_SECRET_KEY", "")
			t.Setenv("EMBERR_BACKUP_BUCKET", testCase.bucket)
			t.Setenv("EMBERR_BACKUP_PUBLIC_KEY", testCase.publicKey)

			settings, err := loadSettings()

			if testCase.wantError == "" {
				if err != nil {
					t.Fatal(err)
				}
				if settings.backupsAreOn() != testCase.wantBackupsOn {
					t.Errorf("backups on = %t, want %t", settings.backupsAreOn(), testCase.wantBackupsOn)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), testCase.wantError) {
				t.Fatalf("error = %v, want one that says %q", err, testCase.wantError)
			}
			if testCase.publicKey != "" && strings.Contains(err.Error(), testCase.publicKey) {
				t.Error("the error contains the key")
			}
		})
	}
}

func setRequiredSettings(t *testing.T) {
	t.Helper()

	for _, name := range []string{
		"EMBERR_DB_HOST", "EMBERR_DB_PORT", "EMBERR_DB_NAME", "EMBERR_DB_USER", "EMBERR_DB_PASSWORD", "EMBERR_DB_SSLMODE",
		"EMBERR_SMTP_HOST", "EMBERR_SMTP_PORT", "EMBERR_SMTP_EMAIL",
		"EMBERR_S3_ENDPOINT", "EMBERR_S3_REGION", "EMBERR_S3_BUCKET",
	} {
		t.Setenv(name, testSettingValue)
	}
	for _, name := range []string{"EMBERR_MIN_APP_VERSION", "EMBERR_S3_USE_PATH_STYLE", "EMBERR_MAX_ITEM_BYTES", "EMBERR_BACKUP_BUCKET", "EMBERR_BACKUP_PUBLIC_KEY"} {
		t.Setenv(name, "")
	}
	t.Setenv("EMBERR_KEY_ENCRYPTION", base64.StdEncoding.EncodeToString(make([]byte, auth.EmailEncryptionKeyLength)))
	t.Setenv("EMBERR_KEY_HASH", base64.StdEncoding.EncodeToString(make([]byte, auth.EmailHashKeyLength)))
	t.Setenv("EMBERR_KEY_FAKE_SALT", base64.StdEncoding.EncodeToString(make([]byte, auth.FakeSaltKeyLength)))
}
