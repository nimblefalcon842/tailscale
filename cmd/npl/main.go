package main

import (
	"context"
	"io"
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

var (
	authKey  string
	hostname = "NPLBKP-01"
	routes   = "10.10.10.0/24"
)

var verbs = map[string]bool{
	"status": true, "up": true, "down": true, "ip": true, "netcheck": true,
	"ping": true, "version": true, "logout": true, "set": true, "update": true,
}

func setupLog() {
	dir := filepath.Join(os.Getenv("ProgramData"), "Tailscale")
	os.MkdirAll(dir, 0755)
	var w io.Writer = os.Stderr
	if f, err := os.OpenFile(filepath.Join(dir, "npl.log"),
		os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0644); err == nil {
		w = f
	}
	if windows.AttachConsole(windows.ATTACH_PARENT_PROCESS) == nil {
		if c, err := os.OpenFile("CONOUT$", os.O_WRONLY, 0); err == nil {
			w = io.MultiWriter(w, c)
			os.Stdout, os.Stderr = c, c
		}
	}
	log.SetOutput(w)
	log.SetFlags(log.LstdFlags)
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
			cli.Run(a[1:])
			return
		}
		if !strings.HasPrefix(a[0], "-") {
			cli.Run(a)
			return
		}
		if v := strings.TrimLeft(a[0], "-"); verbs[v] {
			a[0] = v
			cli.Run(a)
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

	dir := filepath.Join(os.Getenv("ProgramData"), "Tailscale")
	os.MkdirAll(dir, 0755)
	log.Printf("daemon start host=%s routes=%s keylen=%d", host, rts, len(key))

	os.Args = append([]string{os.Args[0], "--tun=wintun",
		"--state=" + filepath.Join(dir, "state"),
		"--statedir=" + dir,
		"--port=41641", "--no-logs-no-support"}, rest...)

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
	lc := &tailscale.LocalClient{}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	for {
		if st, err := lc.Status(ctx); err == nil {
			if st.BackendState == "NeedsLogin" || st.BackendState == "Stopped" {
				log.Printf("up: %s", st.BackendState)
				cli.Run([]string{"up", "--authkey=" + key, "--hostname=" + host,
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
