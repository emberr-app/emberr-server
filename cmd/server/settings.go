package main

import (
	"encoding/base64"
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"strconv"
	"strings"

	"filippo.io/age"

	"github.com/emberr-app/emberr-server/internal/api"
	"github.com/emberr-app/emberr-server/internal/auth"
	"github.com/emberr-app/emberr-server/internal/blob"
	"github.com/emberr-app/emberr-server/internal/email"
)

const (
	defaultHTTPPort       = "8080"
	defaultSMTPSenderName = "Emberr"
	defaultMaxItemBytes   = 50 << 20

	backupSecretKeyPrefix    = "AGE-SECRET-KEY-"
	backupPublicKeyPrefix    = "age1pq1"
	oldBackupPublicKeyPrefix = "age1"
)

type serverSettings struct {
	httpPort         string
	clientIPHeader   string
	databaseHost     string
	databasePort     string
	databaseName     string
	databaseUser     string
	databasePassword string
	databaseSSLMode  string

	emailEncryptionKey [auth.EmailEncryptionKeyLength]byte
	emailHashKey       [auth.EmailHashKeyLength]byte
	fakeSaltKey        [auth.FakeSaltKeyLength]byte

	minimumAppVersion api.AppVersion

	smtp email.SMTPSettings

	s3           blob.S3Settings
	maxItemBytes int64

	backupBucket    string
	backupPublicKey *age.HybridRecipient
}

func (settings serverSettings) backupsAreOn() bool {
	return settings.backupPublicKey != nil
}

func loadSettings() (serverSettings, error) {
	var missingNames []string
	readRequired := func(name string) string {
		value := os.Getenv(name)
		if value == "" {
			missingNames = append(missingNames, name)
		}
		return value
	}

	settings := serverSettings{
		httpPort:         os.Getenv("EMBERR_HTTP_PORT"),
		clientIPHeader:   os.Getenv("EMBERR_CLIENT_IP_HEADER"),
		databaseHost:     readRequired("EMBERR_DB_HOST"),
		databasePort:     readRequired("EMBERR_DB_PORT"),
		databaseName:     readRequired("EMBERR_DB_NAME"),
		databaseUser:     readRequired("EMBERR_DB_USER"),
		databasePassword: readRequired("EMBERR_DB_PASSWORD"),
		databaseSSLMode:  readRequired("EMBERR_DB_SSLMODE"),
		smtp: email.SMTPSettings{
			Host:       readRequired("EMBERR_SMTP_HOST"),
			Port:       readRequired("EMBERR_SMTP_PORT"),
			Username:   os.Getenv("EMBERR_SMTP_USERNAME"),
			Password:   os.Getenv("EMBERR_SMTP_PASSWORD"),
			FromEmail:  readRequired("EMBERR_SMTP_EMAIL"),
			SenderName: os.Getenv("EMBERR_SMTP_SENDER_NAME"),
			Encryption: os.Getenv("EMBERR_SMTP_ENCRYPTION"),
		},
		s3: blob.S3Settings{
			Endpoint:       readRequired("EMBERR_S3_ENDPOINT"),
			PublicEndpoint: os.Getenv("EMBERR_S3_PUBLIC_ENDPOINT"),
			Region:         readRequired("EMBERR_S3_REGION"),
			Bucket:         readRequired("EMBERR_S3_BUCKET"),
			AccessKey:      os.Getenv("EMBERR_S3_ACCESS_KEY"),
			SecretKey:      os.Getenv("EMBERR_S3_SECRET_KEY"),
			UsePathStyle:   true,
		},
		maxItemBytes: defaultMaxItemBytes,
		backupBucket: os.Getenv("EMBERR_BACKUP_BUCKET"),
	}
	encodedEmailEncryptionKey := readRequired("EMBERR_KEY_ENCRYPTION")
	encodedEmailHashKey := readRequired("EMBERR_KEY_HASH")
	encodedFakeSaltKey := readRequired("EMBERR_KEY_FAKE_SALT")
	encodedBackupPublicKey := os.Getenv("EMBERR_BACKUP_PUBLIC_KEY")
	missingNames = append(missingNames, missingHalfOfPair("EMBERR_S3_ACCESS_KEY", settings.s3.AccessKey, "EMBERR_S3_SECRET_KEY", settings.s3.SecretKey)...)
	missingNames = append(missingNames, missingHalfOfPair("EMBERR_BACKUP_BUCKET", settings.backupBucket, "EMBERR_BACKUP_PUBLIC_KEY", encodedBackupPublicKey)...)
	if len(missingNames) > 0 {
		return serverSettings{}, fmt.Errorf("missing settings: %s", strings.Join(missingNames, ", "))
	}

	emailEncryptionKey, err := decodeBase64Key("EMBERR_KEY_ENCRYPTION", encodedEmailEncryptionKey, auth.EmailEncryptionKeyLength)
	if err != nil {
		return serverSettings{}, err
	}
	emailHashKey, err := decodeBase64Key("EMBERR_KEY_HASH", encodedEmailHashKey, auth.EmailHashKeyLength)
	if err != nil {
		return serverSettings{}, err
	}
	fakeSaltKey, err := decodeBase64Key("EMBERR_KEY_FAKE_SALT", encodedFakeSaltKey, auth.FakeSaltKeyLength)
	if err != nil {
		return serverSettings{}, err
	}
	settings.emailEncryptionKey = [auth.EmailEncryptionKeyLength]byte(emailEncryptionKey)
	settings.emailHashKey = [auth.EmailHashKeyLength]byte(emailHashKey)
	settings.fakeSaltKey = [auth.FakeSaltKeyLength]byte(fakeSaltKey)

	if minimumAppVersion := os.Getenv("EMBERR_MIN_APP_VERSION"); minimumAppVersion != "" {
		parsedVersion, valid := api.ParseAppVersion(minimumAppVersion)
		if !valid {
			return serverSettings{}, fmt.Errorf("EMBERR_MIN_APP_VERSION must look like 1.2.1, got %q", minimumAppVersion)
		}
		settings.minimumAppVersion = parsedVersion
	}

	if usePathStyle := os.Getenv("EMBERR_S3_USE_PATH_STYLE"); usePathStyle != "" {
		parsedUsePathStyle, err := strconv.ParseBool(usePathStyle)
		if err != nil {
			return serverSettings{}, fmt.Errorf("EMBERR_S3_USE_PATH_STYLE must be true or false, got %q", usePathStyle)
		}
		settings.s3.UsePathStyle = parsedUsePathStyle
	}

	if maxItemBytes := os.Getenv("EMBERR_MAX_ITEM_BYTES"); maxItemBytes != "" {
		parsedMaxItemBytes, err := strconv.ParseInt(maxItemBytes, 10, 64)
		if err != nil || parsedMaxItemBytes < 1 {
			return serverSettings{}, fmt.Errorf("EMBERR_MAX_ITEM_BYTES must be a whole number of 1 or more, got %q", maxItemBytes)
		}
		settings.maxItemBytes = parsedMaxItemBytes
	}

	settings.backupPublicKey, err = readBackupPublicKey(encodedBackupPublicKey, settings.backupBucket, settings.s3.Bucket)
	if err != nil {
		return serverSettings{}, err
	}

	if settings.httpPort == "" {
		settings.httpPort = defaultHTTPPort
	}
	if settings.smtp.SenderName == "" {
		settings.smtp.SenderName = defaultSMTPSenderName
	}
	return settings, nil
}

func missingHalfOfPair(firstName string, firstValue string, secondName string, secondValue string) []string {
	if firstValue == "" && secondValue != "" {
		return []string{firstName}
	}
	if secondValue == "" && firstValue != "" {
		return []string{secondName}
	}
	return nil
}

func readBackupPublicKey(encodedPublicKey string, backupBucket string, filesBucket string) (*age.HybridRecipient, error) {
	if encodedPublicKey == "" {
		return nil, nil
	}
	if backupBucket == filesBucket {
		return nil, errors.New("EMBERR_BACKUP_BUCKET must be another bucket than EMBERR_S3_BUCKET")
	}
	return parseBackupPublicKey(encodedPublicKey)
}

func parseBackupPublicKey(encodedPublicKey string) (*age.HybridRecipient, error) {
	if strings.Contains(strings.ToUpper(encodedPublicKey), backupSecretKeyPrefix) {
		return nil, errors.New("EMBERR_BACKUP_PUBLIC_KEY holds a secret key, which must never be on the server: remove it, make a new key pair with age-keygen -pq, and set only its public key, which starts with " + backupPublicKeyPrefix)
	}
	isOldKey := strings.HasPrefix(encodedPublicKey, oldBackupPublicKeyPrefix) && !strings.HasPrefix(encodedPublicKey, backupPublicKeyPrefix)
	if isOldKey {
		return nil, errors.New("EMBERR_BACKUP_PUBLIC_KEY is an old type of age key: make a new key pair with age-keygen -pq, and set its public key, which starts with " + backupPublicKeyPrefix)
	}
	publicKey, err := age.ParseHybridRecipient(encodedPublicKey)
	if err != nil {
		return nil, errors.New("EMBERR_BACKUP_PUBLIC_KEY is not a valid age public key, which starts with " + backupPublicKeyPrefix)
	}
	return publicKey, nil
}

func decodeBase64Key(settingName string, encodedKey string, wantLength int) ([]byte, error) {
	key, err := base64.StdEncoding.DecodeString(encodedKey)
	if err != nil {
		return nil, fmt.Errorf("%s is not valid base64: %w", settingName, err)
	}
	if len(key) != wantLength {
		return nil, fmt.Errorf("%s must be %d bytes, got %d", settingName, wantLength, len(key))
	}
	return key, nil
}

func (settings serverSettings) databaseURL() string {
	address := url.URL{
		Scheme:   "postgres",
		User:     url.UserPassword(settings.databaseUser, settings.databasePassword),
		Host:     net.JoinHostPort(settings.databaseHost, settings.databasePort),
		Path:     settings.databaseName,
		RawQuery: url.Values{"sslmode": {settings.databaseSSLMode}}.Encode(),
	}
	return address.String()
}
