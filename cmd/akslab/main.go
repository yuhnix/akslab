// Command akslab is a set of hands-on labs on real Azure Kubernetes Service
// clusters in your own subscription.
package main

import (
	"context"
	"os"
	"os/signal"
	"syscall"

	"github.com/yuhnix/akslab/internal/cli"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	// After the first interrupt, restore the default so that a second one exits
	// immediately. The cloud-side expiry service covers what is left behind.
	context.AfterFunc(ctx, stop)
	os.Exit(cli.Run(ctx, os.Args[1:], os.Stdin, os.Stdout, os.Stderr))
}
