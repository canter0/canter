package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"strings"
	"time"

	"github.com/canter0/canter/sdk"
)

const hostUsage = "usage: canter host <bootstrap|expose|status|destroy>"
const releaseUsage = "usage: canter release <publish|status|wait|rollback|restart>"

func hostCommand(client *sdk.Client, args []string) error {
	if len(args) == 0 {
		return errors.New(hostUsage)
	}
	switch args[0] {
	case "bootstrap":
		fs := flag.NewFlagSet("host bootstrap", flag.ContinueOnError)
		fs.String("file", "system.yaml", "system contract path")
		fs.String("node", "bin/canter-node-linux-amd64", "Linux node runtime binary")
		fs.Duration("timeout", 5*time.Minute, "host bootstrap deadline")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		return errors.New("node gateway enrollment is required; account-wide m1 credentials cannot be installed on a tenant host")
	case "expose":
		return systemFileCommand("host expose", args[1:], 30*time.Second, client.ExposeSystemHost)
	case "status":
		return systemFileCommand("host status", args[1:], 20*time.Second, client.SystemHostStatus)
	case "destroy":
		fs := flag.NewFlagSet("host destroy", flag.ContinueOnError)
		file := fs.String("file", "system.yaml", "system contract path")
		yes := fs.Bool("yes", false, "confirm host destruction")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		if !*yes {
			return errors.New("host destroy requires --yes")
		}
		system, err := sdk.LoadSystem(*file)
		if err != nil {
			return err
		}
		ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
		defer cancel()
		return printResult(client.DestroySystemHost(ctx, system))
	default:
		return fmt.Errorf("unknown host command %q", args[0])
	}
}

func releaseCommand(client *sdk.Client, args []string) error {
	if len(args) == 0 {
		return errors.New(releaseUsage)
	}
	switch args[0] {
	case "publish":
		fs := flag.NewFlagSet("release publish", flag.ContinueOnError)
		file := fs.String("file", "system.yaml", "system contract path")
		artifact := fs.String("artifact", "", "release .tar.gz path")
		command := fs.String("command", "./app", "release command")
		health := fs.String("health", "/health", "HTTP health path")
		port := fs.Int("port", 8080, "public HTTP port")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		if *artifact == "" {
			return errors.New("release publish requires --artifact")
		}
		system, err := sdk.LoadSystem(*file)
		if err != nil {
			return err
		}
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		return printResult(client.PublishRelease(ctx, system, sdk.PublishReleaseInput{ArtifactPath: *artifact, Command: strings.Fields(*command), HealthPath: *health, PublicPort: *port}))
	case "status":
		return systemFileCommand("release status", args[1:], 20*time.Second, client.InspectRelease)
	case "wait":
		fs := flag.NewFlagSet("release wait", flag.ContinueOnError)
		file := fs.String("file", "system.yaml", "system contract path")
		timeout := fs.Duration("timeout", 2*time.Minute, "external readiness deadline")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		system, err := sdk.LoadSystem(*file)
		if err != nil {
			return err
		}
		ctx, cancel := context.WithTimeout(context.Background(), *timeout)
		defer cancel()
		status, waitErr := client.WaitPublicEndpoint(ctx, system)
		if printErr := printJSON(status); printErr != nil {
			return printErr
		}
		return waitErr
	case "rollback":
		fs := flag.NewFlagSet("release rollback", flag.ContinueOnError)
		file := fs.String("file", "system.yaml", "system contract path")
		to := fs.String("to", "", "release version")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		system, err := sdk.LoadSystem(*file)
		if err != nil {
			return err
		}
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		return printResult(client.RollbackRelease(ctx, system, *to))
	case "restart":
		return systemFileCommand("release restart", args[1:], 20*time.Second, client.RestartRelease)
	default:
		return fmt.Errorf("unknown release command %q", args[0])
	}
}
