package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"golang.org/x/term"

	"midr/backend/internal/domain"
	"midr/backend/internal/repository"
	"midr/backend/internal/service"
	"midr/backend/migrations"
)

func main() {
	fromStdin := flag.Bool("password-stdin", false, "read organization, email and password from standard input")
	flag.Parse()
	if flag.NArg() != 0 {
		fmt.Fprintln(os.Stderr, "usage: midr-bootstrap [-password-stdin]")
		os.Exit(1)
	}
	if err := run(*fromStdin); err != nil {
		fmt.Fprintln(os.Stderr, err)
		if errors.Is(err, domain.ErrConflict) {
			os.Exit(2)
		}
		os.Exit(1)
	}
	fmt.Println("Organization and initial owner created.")
}

func run(fromStdin bool) error {
	input := bufio.NewReader(os.Stdin)
	readLine := func(label string) (string, error) {
		if !fromStdin {
			fmt.Fprint(os.Stderr, label)
		}
		line, err := input.ReadString('\n')
		if err != nil && !(errors.Is(err, io.EOF) && line != "") {
			return "", errors.New("could not read bootstrap input")
		}
		return strings.TrimSuffix(strings.TrimSuffix(line, "\n"), "\r"), nil
	}
	descriptor := int(os.Stdin.Fd())
	if !fromStdin && !term.IsTerminal(descriptor) {
		return errors.New("bootstrap requires a terminal or -password-stdin")
	}
	organization, err := readLine("Organization: ")
	if err != nil {
		return err
	}
	email, err := readLine("Owner email: ")
	if err != nil {
		return err
	}
	var password string
	if fromStdin {
		password, err = readLine("")
	} else {
		password, err = readPassword(descriptor, "Owner password: ")
		if err == nil {
			confirmation, confirmationErr := readPassword(descriptor, "Confirm password: ")
			if confirmationErr != nil {
				return confirmationErr
			}
			if confirmation != password {
				return errors.New("password confirmation does not match")
			}
		}
	}
	if err != nil {
		return err
	}
	database, err := repository.OpenPostgres(os.Getenv("DATABASE_URL"))
	if err != nil {
		return err
	}
	defer database.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := migrations.Apply(ctx, database); err != nil {
		return errors.New("could not apply PostgreSQL migrations")
	}
	switch err := service.Bootstrap(ctx, repository.NewIdentity(database), organization, email, password); {
	case err == nil:
		return nil
	case errors.Is(err, domain.ErrConflict):
		return fmt.Errorf("organization already initialized: %w", err)
	case errors.Is(err, domain.ErrInvalidInput):
		return errors.New("enter an organization name, a valid email and a password of 15–128 characters")
	default:
		return errors.New("could not initialize the organization")
	}
}

func readPassword(descriptor int, prompt string) (string, error) {
	fmt.Fprint(os.Stderr, prompt)
	password, err := term.ReadPassword(descriptor)
	fmt.Fprintln(os.Stderr)
	if err != nil {
		return "", errors.New("could not read password")
	}
	return string(password), nil
}
