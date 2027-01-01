package jobs

import (
	"context"
	"crypto/rand"
	"fmt"
	"io"
	"log/slog"
	"os"
	"time"

	"filippo.io/age"
)

const (
	backupTimeout        = time.Hour
	backupNameTimeLayout = "20060102T150405Z"
)

// BackupStore adds a finished backup and offers no way to list, read or delete one.
type BackupStore interface {
	AddBackup(ctx context.Context, name string, file io.ReadSeeker, sizeBytes int64) error
}

// DumpDatabase writes a whole database dump to output, and returns an error when the dump is not complete.
type DumpDatabase func(ctx context.Context, output io.Writer) error

// DatabaseBackup stores database dumps that only the holder of the secret key can open.
type DatabaseBackup struct {
	dumpDatabase DumpDatabase
	publicKey    age.Recipient
	store        BackupStore
}

// StoredBackup names a backup that reached the store.
type StoredBackup struct {
	Name      string
	SizeBytes int64
}

// NewDatabaseBackup returns a backup that locks the dump with publicKey before it leaves the server.
func NewDatabaseBackup(dumpDatabase DumpDatabase, publicKey age.Recipient, store BackupStore) *DatabaseBackup {
	return &DatabaseBackup{dumpDatabase: dumpDatabase, publicKey: publicKey, store: store}
}

// BackUp dumps, locks and stores the database, and stores nothing when any of these fails.
func (backup *DatabaseBackup) BackUp(ctx context.Context) (StoredBackup, error) {
	ctx, cancel := context.WithTimeout(ctx, backupTimeout)
	defer cancel()

	name := newBackupName(time.Now())
	lockedFile, err := createSelfDeletingTemporaryFile()
	if err != nil {
		return StoredBackup{}, err
	}
	defer lockedFile.Close()

	if err := backup.writeLockedDump(ctx, lockedFile); err != nil {
		return StoredBackup{}, err
	}
	fileInfo, err := lockedFile.Stat()
	if err != nil {
		return StoredBackup{}, fmt.Errorf("read size of locked dump: %w", err)
	}
	if _, err := lockedFile.Seek(0, io.SeekStart); err != nil {
		return StoredBackup{}, fmt.Errorf("rewind locked dump: %w", err)
	}
	sizeBytes := fileInfo.Size()
	if err := backup.store.AddBackup(ctx, name, lockedFile, sizeBytes); err != nil {
		return StoredBackup{}, err
	}
	return StoredBackup{Name: name, SizeBytes: sizeBytes}, nil
}

// RunNightlyBackup makes a backup and logs its name, its size and how long it took.
func (backup *DatabaseBackup) RunNightlyBackup(ctx context.Context) error {
	startedAt := time.Now()
	storedBackup, err := backup.BackUp(ctx)
	if err != nil {
		return err
	}
	slog.Info("database backup stored", "name", storedBackup.Name, "sizeBytes", storedBackup.SizeBytes, "seconds", time.Since(startedAt).Seconds())
	return nil
}

func (backup *DatabaseBackup) writeLockedDump(ctx context.Context, lockedFile io.Writer) error {
	lockingWriter, err := age.Encrypt(lockedFile, backup.publicKey)
	if err != nil {
		return fmt.Errorf("start locking the dump: %w", err)
	}
	if err := backup.dumpDatabase(ctx, lockingWriter); err != nil {
		return fmt.Errorf("dump database: %w", err)
	}
	if err := lockingWriter.Close(); err != nil {
		return fmt.Errorf("finish locking the dump: %w", err)
	}
	return nil
}

func newBackupName(madeAt time.Time) string {
	return "emberr-" + madeAt.UTC().Format(backupNameTimeLayout) + "-" + rand.Text() + ".dump.age"
}

func createSelfDeletingTemporaryFile() (*os.File, error) {
	file, err := os.CreateTemp("", "emberr-backup-*")
	if err != nil {
		return nil, fmt.Errorf("create temporary file: %w", err)
	}
	if err := os.Remove(file.Name()); err != nil {
		file.Close()
		return nil, fmt.Errorf("remove temporary file name: %w", err)
	}
	return file, nil
}
