// Command gatewatch sends SSH login and intrusion alerts from a Linux server to Slack.
package main

import (
	"context"
	"os"
)

var (
	version = "dev"
	commit  = ""
	date    = ""
)

func main() {
	os.Exit(execute(context.Background(), newEnv(), os.Args[1:]))
}
