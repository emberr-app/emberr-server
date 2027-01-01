package jobs

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"testing"

	"filippo.io/age"
)

const (
	testRow           = "row\n"
	testDumpSizeBytes = 1 << 20
)

var errTestBackup = errors.New("the test made this step fail")

type fakeBackupStore struct {
	storedFiles   map[string][]byte
	refuseUploads bool
}

func (store *fakeBackupStore) AddBackup(ctx context.Context, name string, file io.ReadSeeker, sizeBytes int64) error {
	content, err := io.ReadAll(file)
	if err != nil {
		return err
	}
	if store.refuseUploads {
		return errTestBackup
	}
	if int64(len(content)) != sizeBytes {
		return errors.New("the file has another size than announced")
	}
	store.storedFiles[name] = content
	return nil
}

func TestBackupOpensOnlyWithItsSecretKey(t *testing.T) {
	secretKey := newTestSecretKey(t)
	store := &fakeBackupStore{storedFiles: make(map[string][]byte)}
	dump := bytes.Repeat([]byte(testRow), testDumpSizeBytes/len(testRow))
	backup := NewDatabaseBackup(func(ctx context.Context, output io.Writer) error {
		_, err := output.Write(dump)
		return err
	}, secretKey.Recipient(), store)

	storedBackup, err := backup.BackUp(t.Context())
	if err != nil {
		t.Fatal(err)
	}

	lockedDump := store.storedFiles[storedBackup.Name]
	opened, err := age.Decrypt(bytes.NewReader(lockedDump), secretKey)
	if err != nil {
		t.Fatalf("open with the right key: %v", err)
	}
	openedDump, err := io.ReadAll(opened)
	if err != nil {
		t.Fatalf("read the opened dump: %v", err)
	}
	if !bytes.Equal(openedDump, dump) {
		t.Error("the opened dump differs from the one that was locked")
	}
	if _, err := age.Decrypt(bytes.NewReader(lockedDump), newTestSecretKey(t)); err == nil {
		t.Error("another key opened the backup")
	}
}

func TestFailedBackupStoresNothingAndLeavesNoTemporaryFile(t *testing.T) {
	testCases := []struct {
		name          string
		dumpError     error
		refuseUploads bool
	}{
		{name: "the dump fails halfway", dumpError: errTestBackup},
		{name: "the upload fails", refuseUploads: true},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			temporaryFolder := t.TempDir()
			t.Setenv("TMPDIR", temporaryFolder)
			store := &fakeBackupStore{storedFiles: make(map[string][]byte), refuseUploads: testCase.refuseUploads}
			backup := NewDatabaseBackup(func(ctx context.Context, output io.Writer) error {
				if _, err := output.Write(make([]byte, testDumpSizeBytes)); err != nil {
					return err
				}
				return testCase.dumpError
			}, newTestSecretKey(t).Recipient(), store)

			_, err := backup.BackUp(t.Context())

			if !errors.Is(err, errTestBackup) {
				t.Fatalf("error = %v, want %v", err, errTestBackup)
			}
			if len(store.storedFiles) != 0 {
				t.Errorf("%d backups were stored, want none", len(store.storedFiles))
			}
			filesLeft, err := os.ReadDir(temporaryFolder)
			if err != nil {
				t.Fatal(err)
			}
			if len(filesLeft) != 0 {
				t.Errorf("%d temporary files were left, want none", len(filesLeft))
			}
		})
	}
}

func newTestSecretKey(t *testing.T) *age.HybridIdentity {
	t.Helper()

	secretKey, err := age.GenerateHybridIdentity()
	if err != nil {
		t.Fatal(err)
	}
	return secretKey
}
