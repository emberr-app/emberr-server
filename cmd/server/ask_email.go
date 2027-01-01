package main

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"strings"
)

func askEmail(question string, input io.Reader, output io.Writer) (string, error) {
	fmt.Fprint(output, question)
	email, err := readEmail(input)
	fmt.Fprintln(output)
	return email, err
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
