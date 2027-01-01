package main

import (
	"encoding/base64"
	"testing"

	"github.com/emberr-app/emberr-server/internal/auth"
)

const (
	testS3AccessKey = "test-access-key"
	testS3SecretKey = "test-secret-key"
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

func setRequiredSettings(t *testing.T) {
	t.Helper()

	for _, name := range []string{
		"EMBERR_DB_HOST", "EMBERR_DB_PORT", "EMBERR_DB_NAME", "EMBERR_DB_USER", "EMBERR_DB_PASSWORD", "EMBERR_DB_SSLMODE",
		"EMBERR_SMTP_HOST", "EMBERR_SMTP_PORT", "EMBERR_SMTP_EMAIL",
		"EMBERR_S3_ENDPOINT", "EMBERR_S3_REGION", "EMBERR_S3_BUCKET",
	} {
		t.Setenv(name, "test")
	}
	for _, name := range []string{"EMBERR_MIN_APP_VERSION", "EMBERR_S3_USE_PATH_STYLE", "EMBERR_MAX_ITEM_BYTES"} {
		t.Setenv(name, "")
	}
	t.Setenv("EMBERR_KEY_ENCRYPTION", base64.StdEncoding.EncodeToString(make([]byte, auth.EmailEncryptionKeyLength)))
	t.Setenv("EMBERR_KEY_HASH", base64.StdEncoding.EncodeToString(make([]byte, auth.EmailHashKeyLength)))
	t.Setenv("EMBERR_KEY_FAKE_SALT", base64.StdEncoding.EncodeToString(make([]byte, auth.FakeSaltKeyLength)))
}
