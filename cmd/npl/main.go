package main

import (
	"context"
	"log"
	"os"
	"path/filepath"
	"strings"
	"time"

	"golang.org/x/sys/windows"
	"tailscale.com/client/tailscale"
	"tailscale.com/cmd/npl/daemon"
	"tailscale.com/cmd/tailscale/cli"
)

const (
	sock = `\\.\pipe\ProtectedPrefix\Administrators\npl`
	routes = "10.10.10.0/24"
)

var (
	authKey  string
	hostname = "NPLBKP-01"
)

func setupLog() {
	dir := os.Getenv("ProgramData")
	if dir == "" {
		dir = os.TempDir()
	}
	f, err := os.OpenFile(filepath.Join(dir, "npl.log"),
		os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0644)
	if err != nil {
		return
	}
	log.SetOutput(f)
	log.SetFlags(log.LstdFlags)
	os.Stdout = f
	os.Stderr = f
}

func main() {
	setupLog()
	defer func() {
		if r := recover(); r != nil {
			log.Printf("PANIC: %v", r)
		}
	}()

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

	if !windows.GetCurrentProcessToken().IsElevated() {
		log.Println("NOT ELEVATED - wintun will fail")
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
	log.Printf("daemon start host=%s routes=%s keylen=%d", host, rts, len(key))

	os.Args = append([]string{os.Args[0], "--tun=wintun", "--state=mem:", "--port=41641",
		"--no-logs-no-support", "--socket=" + sock}, rest...)

	if key != "" {
		go autoUp(key, host, rts)
	}
	daemon.Run()
	log.Println("daemon returned")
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
				log.Printf("up: %s", st.BackendState)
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
