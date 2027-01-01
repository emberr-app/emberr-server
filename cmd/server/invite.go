package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strconv"

	"github.com/emberr-app/emberr-server/internal/auth"
)

const inviteCommand = "invite"

func runInvite(arguments []string, input io.Reader, output io.Writer) error {
	switch len(arguments) {
	case 0:
		return inviteOneEmail(input, output)
	case 1:
		count, err := strconv.Atoi(arguments[0])
		if err != nil || count < 1 {
			return errors.New(inviteCommand + " takes a whole number of 1 or more, or nothing to invite one email")
		}
		return inviteLongestWaiting(count, output)
	default:
		return errors.New(inviteCommand + " takes at most one number after it")
	}
}

func inviteOneEmail(input io.Reader, output io.Writer) error {
	settings, err := loadSettings()
	if err != nil {
		return err
	}
	typedEmail, err := askEmail("Email to invite: ", input, output)
	if err != nil {
		return err
	}
	if !auth.IsValidEmail(auth.NormalizeEmail(typedEmail)) {
		return errors.New("that is not a valid email address, nothing was changed")
	}

	ctx := context.Background()
	pool, err := openDatabase(ctx, settings)
	if err != nil {
		return err
	}
	defer pool.Close()

	err = newWaitlist(pool, settings).Invite(ctx, typedEmail)
	if errors.Is(err, auth.ErrEmailHasAccount) {
		return fmt.Errorf("%w, no email was sent and nothing was changed: use %s instead", err, changePlanCommand)
	}
	if err != nil {
		return err
	}
	fmt.Fprintln(output, "Invited, the email was sent.")
	return nil
}

func inviteLongestWaiting(count int, output io.Writer) error {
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

	result, err := newWaitlist(pool, settings).InviteLongestWaiting(ctx, count)
	fmt.Fprintf(output, "Invited: %d\n", result.InvitedCount)
	if err != nil {
		return fmt.Errorf("stopped early, run it again to continue: %w", err)
	}
	fmt.Fprintf(output, "Still waiting: %d\n", result.StillWaitingCount)
	return nil
}
