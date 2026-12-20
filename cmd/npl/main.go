package main

import (
	"context"
	"os"
	"strings"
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
	if len(os.Args) > 1 {
		a := os.Args[1:]
		if a[0] == "cli" {
			cli.Run(append([]string{"--socket=" + sock}, a[1:]...))
			return
		}
		if !strings.HasPrefix(a[0], "-") {
			cli.Run(append([]string{"--socket=" + sock}, a...))
			return
		}
	}

	key, host, rts, rest := parseArgs(os.Args[1:])
	if key == "" {
		key = authKey
	}
	if host == "" {
		host = hostname
	}
	if rts == "" {
		rts = routes
	}

	os.Args = append([]string{os.Args[0], "--tun=wintun", "--state=mem:", "--port=41641",
		"--no-logs-no-support", "--socket=" + sock}, rest...)

	if key != "" {
		go autoUp(key, host, rts)
	}
	daemon.Run()
}

func parseArgs(args []string) (key, host, rts string, rest []string) {
	known := func(s string) bool {
		switch s {
		case "authkey", "hostname", "routes":
			return true
		}
		return false
	}
	for i := 0; i < len(args); i++ {
		name, val, hasVal := args[i], "", false
		if eq := strings.IndexByte(name, '='); eq >= 0 {
			name, val, hasVal = name[:eq], name[eq+1:], true
		}
		if !known(strings.TrimLeft(name, "-")) {
			rest = append(rest, args[i])
			continue
		}
		if !hasVal && i+1 < len(args) {
			val = args[i+1]
			i++
		}
		switch strings.TrimLeft(name, "-") {
		case "authkey":
			key = val
		case "hostname":
			host = val
		case "routes":
			rts = val
		}
	}
	return
}

func autoUp(key, host, rts string) {
	lc := &tailscale.LocalClient{Socket: sock}
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	for {
		if st, err := lc.Status(ctx); err == nil {
			if st.BackendState == "NeedsLogin" || st.BackendState == "Stopped" {
				cli.Run([]string{"--socket=" + sock, "up",
					"--authkey=" + key, "--hostname=" + host,
					"--advertise-routes=" + rts, "--accept-routes",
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
