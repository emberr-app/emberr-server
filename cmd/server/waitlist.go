package main

import (
	"context"
	"fmt"
	"io"
	"strings"
	"text/tabwriter"
	"unicode"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/emberr-app/emberr-server/internal/auth"
	"github.com/emberr-app/emberr-server/internal/email"
)

const (
	waitlistCommand     = "waitlist"
	waitlistDateLayout  = "2 January 2006"
	waitlistColumnSpace = 3
)

func newWaitlist(pool *pgxpool.Pool, settings serverSettings) *auth.Waitlist {
	emailProtector := auth.NewEmailProtector(settings.emailEncryptionKey, settings.emailHashKey)
	return auth.NewWaitlist(pool, email.NewSMTPSender(settings.smtp), emailProtector)
}

func showWaitlist(output io.Writer) error {
	settings, err := loadSettings()
	if err != nil {
		return err
	}
	ctx := context.Background()
	pool, err := openDatabase(ctx, settings)
	if err != nil {
		return err
	}
	defer pool.Close()

	waitlist := newWaitlist(pool, settings)
	waitingPeople, err := waitlist.ListWaiting(ctx)
	if err != nil {
		return err
	}
	unusedInviteCount, err := waitlist.CountUnusedInvites(ctx)
	if err != nil {
		return err
	}
	printWaitingPeople(output, waitingPeople)
	fmt.Fprintf(output, "Waiting: %d\n", len(waitingPeople))
	fmt.Fprintf(output, "Invited, not signed up yet: %d\n", unusedInviteCount)
	return nil
}

func printWaitingPeople(output io.Writer, people []auth.WaitingPerson) {
	table := tabwriter.NewWriter(output, 0, 0, waitlistColumnSpace, ' ', 0)
	for _, person := range people {
		devices := strings.Join(person.Devices, ", ")
		joinedDate := person.JoinedAt.UTC().Format(waitlistDateLayout)
		fmt.Fprintf(table, "%s\t%s\t%s\n", replaceInvisibleCharacters(person.Email), devices, joinedDate)
	}
	table.Flush()
}

func replaceInvisibleCharacters(text string) string {
	return strings.Map(func(character rune) rune {
		if unicode.IsPrint(character) {
			return character
		}
		return '?'
	}, text)
}
