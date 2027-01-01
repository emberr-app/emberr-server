package main

import (
	"context"
	"errors"
	"fmt"
	"io"
)

const backUpNowCommand = "back-up-now"

func backUpNow(output io.Writer) error {
	settings, err := loadSettings()
	if err != nil {
		return err
	}
	if !settings.backupsAreOn() {
		return errors.New("backups are off: set EMBERR_BACKUP_BUCKET and EMBERR_BACKUP_PUBLIC_KEY to turn them on")
	}

	ctx := context.Background()
	databaseBackup, err := newDatabaseBackup(ctx, settings)
	if err != nil {
		return err
	}
	storedBackup, err := databaseBackup.BackUp(ctx)
	if err != nil {
		return err
	}
	fmt.Fprintf(output, "Backup: %s\n", storedBackup.Name)
	fmt.Fprintf(output, "Size:   %d bytes\n", storedBackup.SizeBytes)
	return nil
}
