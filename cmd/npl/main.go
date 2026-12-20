package main

import (
	"os"

	"tailscale.com/cmd/npl/daemon"
	"tailscale.com/cmd/tailscale/cli"
)

const sock = `\\.\pipe\npl`

func main() {
	if len(os.Args) > 1 && os.Args[1] == "cli" {
		cli.Run(append([]string{"--socket=" + sock}, os.Args[2:]...))
		return
	}
	os.Args = []string{
		os.Args[0],
		"--tun=wintun",
		"--state=mem:",
		"--port=41641",
		"--no-logs-no-support",
		"--socket=" + sock,
	}
	daemon.Run()
}
