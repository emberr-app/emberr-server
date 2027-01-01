package main

import (
	"errors"
	"io"
)

const validCommandsUsage = "valid commands: " + changePlanCommand + " <plan>, " + backUpNowCommand + ", " + waitlistCommand + ", " + inviteCommand + " [number]"

func runCommand(arguments []string, input io.Reader, output io.Writer) error {
	switch arguments[0] {
	case changePlanCommand:
		return runChangePlan(arguments[1:], input, output)
	case backUpNowCommand:
		if len(arguments) != 1 {
			return errors.New(backUpNowCommand + " takes nothing after it")
		}
		return backUpNow(output)
	case waitlistCommand:
		if len(arguments) != 1 {
			return errors.New(waitlistCommand + " takes nothing after it")
		}
		return showWaitlist(output)
	case inviteCommand:
		return runInvite(arguments[1:], input, output)
	default:
		return errors.New("unknown command, " + validCommandsUsage)
	}
}
