// Command womm turns "works on my machine" into "works on every machine".
package main

import (
	"context"
	"os"
	"os/signal"

	"github.com/RehmanaliMomin/womm/internal/cli"
)

var version = "dev"

func main() {
	cli.Version = version
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	code := cli.Run(ctx, os.Args[1:], cli.Env{})
	stop()
	os.Exit(code)
}
