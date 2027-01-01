package main

import (
	"context"

	"github.com/emberr-app/emberr-server/internal/blob"
	"github.com/emberr-app/emberr-server/internal/jobs"
	"github.com/emberr-app/emberr-server/internal/store"
)

func newDatabaseBackup(ctx context.Context, settings serverSettings) (*jobs.DatabaseBackup, error) {
	backupStoreSettings := settings.s3
	backupStoreSettings.Bucket = settings.backupBucket
	backupStore, err := blob.NewS3BackupStore(ctx, backupStoreSettings)
	if err != nil {
		return nil, err
	}
	dumper := store.DatabaseDumper{
		Host:     settings.databaseHost,
		Port:     settings.databasePort,
		Database: settings.databaseName,
		User:     settings.databaseUser,
		Password: settings.databasePassword,
		SSLMode:  settings.databaseSSLMode,
	}
	return jobs.NewDatabaseBackup(dumper.Dump, settings.backupPublicKey, backupStore), nil
}
