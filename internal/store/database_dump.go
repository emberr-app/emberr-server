package store

import (
	"context"
	"fmt"
	"io"
	"os/exec"
)

var tablesDumpedWithoutRows = []string{"rate_limits", "email_codes", "sessions"}

// DatabaseDumper runs pg_dump on one database; its fields say where that database is and how to sign in.
type DatabaseDumper struct {
	Host     string
	Port     string
	Database string
	User     string
	Password string
	SSLMode  string
}

// Dump writes a dump for pg_restore to output, and returns an error when the dump is not complete.
func (dumper DatabaseDumper) Dump(ctx context.Context, output io.Writer) error {
	arguments := []string{"--format=custom", "--no-password"}
	for _, table := range tablesDumpedWithoutRows {
		arguments = append(arguments, "--exclude-table-data=public."+table)
	}

	command := exec.CommandContext(ctx, "pg_dump", arguments...)
	command.Env = []string{
		"PGHOST=" + dumper.Host,
		"PGPORT=" + dumper.Port,
		"PGDATABASE=" + dumper.Database,
		"PGUSER=" + dumper.User,
		"PGPASSWORD=" + dumper.Password,
		"PGSSLMODE=" + dumper.SSLMode,
	}
	command.Stdout = output
	if err := command.Run(); err != nil {
		return fmt.Errorf("run pg_dump: %w", err)
	}
	return nil
}
