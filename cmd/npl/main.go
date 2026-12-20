package main

import (
	"context"
	"os"
	"time"

	"tailscale.com/client/tailscale"
	"tailscale.com/cmd/npl/daemon"
	"tailscale.com/cmd/tailscale/cli"
)

const (
	sock   = `\\.\pipe\npl`
	routes = "10.10.10.0/24"
)

var (
	authKey  string
	hostname = "NPLBKP-01"
)

func main() {
	if len(os.Args) > 1 && os.Args[1] == "cli" {
		cli.Run(append([]string{"--socket=" + sock}, os.Args[2:]...))
		return
	}
	os.Args = []string{os.Args[0], "--tun=wintun", "--state=mem:", "--port=41641",
		"--no-logs-no-support", "--socket=" + sock}
	go daemon.Run()
	if authKey != "" {
		go autoUp()
	}
	select {}
}

func autoUp() {
	lc := &tailscale.LocalClient{Socket: sock}
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	for {
		if st, err := lc.Status(ctx); err == nil {
			if st.BackendState == "NeedsLogin" || st.BackendState == "Stopped" {
				cli.Run([]string{"--socket=" + sock, "up",
					"--authkey=" + authKey, "--hostname=" + hostname,
					"--advertise-routes=" + routes, "--accept-routes",
					"--accept-dns=false", "--reset"})
			}
			return
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(2 * time.Second):
		}
	}
}
