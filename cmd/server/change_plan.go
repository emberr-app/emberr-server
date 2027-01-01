package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/emberr-app/emberr-server/internal/auth"
	"github.com/emberr-app/emberr-server/internal/plans"
	"github.com/emberr-app/emberr-server/internal/store"
)

const (
	changePlanCommand  = "change-plan"
	changePlanTimeout  = 30 * time.Second
	planEndDateLayout  = "2 January 2006 15:04 UTC"
	bytesPerMebibyte   = 1 << 20
	validCommandsUsage = "valid commands: " + changePlanCommand + " <plan>"
)

func runCommand(arguments []string, input io.Reader, output io.Writer) error {
	if arguments[0] != changePlanCommand {
		return errors.New("unknown command, " + validCommandsUsage)
	}
	if len(arguments) != 2 {
		return errors.New(changePlanCommand + " needs exactly one plan, " + validPlansUsage())
	}
	plan, found := findPlan(arguments[1])
	if !found {
		return errors.New("unknown plan, " + validPlansUsage())
	}
	return changePlan(plan, input, output)
}

func findPlan(name string) (plans.Plan, bool) {
	for _, plan := range plans.All {
		if plan.Name == name {
			return plan, true
		}
	}
	return plans.Plan{}, false
}

func validPlansUsage() string {
	var names []string
	for _, plan := range plans.All {
		names = append(names, plan.Name)
	}
	return "valid plans: " + strings.Join(names, ", ")
}

func changePlan(plan plans.Plan, input io.Reader, output io.Writer) error {
	settings, err := loadSettings()
	if err != nil {
		return err
	}

	fmt.Fprint(output, "Account email: ")
	email, err := readEmail(input)
	fmt.Fprintln(output)
	if err != nil {
		return err
	}

	ctx, cancel := context.WithTimeout(context.Background(), changePlanTimeout)
	defer cancel()
	pool, err := openDatabase(ctx, settings)
	if err != nil {
		return err
	}
	defer pool.Close()

	emailHash := auth.NewEmailProtector(settings.emailEncryptionKey, settings.emailHashKey).Hash(email)
	subscription, err := store.NewSubscriptionTable(pool).ChangePlan(ctx, emailHash, plan)
	if err != nil {
		return err
	}
	printSubscription(output, subscription)
	return nil
}

func readEmail(input io.Reader) (string, error) {
	line, err := bufio.NewReader(input).ReadString('\n')
	if err != nil && !errors.Is(err, io.EOF) {
		return "", fmt.Errorf("read email: %w", err)
	}
	email := strings.TrimSpace(line)
	if email == "" {
		return "", errors.New("no email was given on standard input")
	}
	return email, nil
}

func printSubscription(output io.Writer, subscription store.Subscription) {
	storageMebibytes := float64(subscription.StorageLimitBytes) / bytesPerMebibyte
	fmt.Fprintf(output, "Plan:    %s\n", subscription.Plan)
	fmt.Fprintf(output, "Storage: %d bytes (%.1f MiB)\n", subscription.StorageLimitBytes, storageMebibytes)
	fmt.Fprintf(output, "Ends:    %s\n", time.UnixMicro(subscription.ExpiresAt).UTC().Format(planEndDateLayout))
}
