package main

import (
	"context"
	"log"
	"net"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"golang.org/x/sys/windows"
	"tailscale.com/client/tailscale"
	"tailscale.com/cmd/npl/daemon"
	"tailscale.com/cmd/tailscale/cli"
	"tailscale.com/ipn"
)

var (
	authKey  string
	hostname = "NPLBKP-01"
	routes   = "10.10.10.0/24"
	tunFlag  string
	tunName  string
)

const waitSec = 90

var verbs = map[string]bool{
	"status": true, "up": true, "down": true, "ip": true, "netcheck": true,
	"ping": true, "version": true, "logout": true, "set": true, "update": true,
}

func main() {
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
	tunName = tunFlag
	if tunName == "" {
		tunName = pickName()
	}
	log.Printf("start host=%s routes=%s tun=%q keylen=%d", host, rts, tunName, len(key))

	os.Args = append([]string{os.Args[0], "--tun=" + tunName, "--state=mem:",
		"--port=41641", "--no-logs-no-support"}, rest...)

	go keepAlive()
	go disableV6()
	go waitReady()
	if key != "" {
		go autoUp(key, host, rts)
	}

	daemon.Run()
	log.Println("daemon returned")
	os.Exit(1)
}

func pickName() string {
	ifs, _ := net.Interfaces()
	used := make(map[string]bool, len(ifs))
	for _, i := range ifs {
		used[strings.ToLower(i.Name)] = true
	}
	for n := 2; n < 40; n++ {
		c := "Ethernet " + strconv.Itoa(n)
		if !used[strings.ToLower(c)] {
			return c
		}
	}
	return "Ethernet"
}

func parseArgs(args []string) (key, host, rts string, rest []string) {
	known := func(s string) bool {
		switch s {
		case "authkey", "hostname", "routes", "tun":
			return true
		}
		return false
	}
	for i := 0; i < len(args); i++ {
		name, val, hasVal := args[i], "", false
		if eq := strings.IndexByte(name, '='); eq >= 0 {
			name, val, hasVal = name[:eq], name[eq+1:], true
		}
		k := strings.TrimLeft(name, "-")
		if !known(k) {
			rest = append(rest, args[i])
			continue
		}
		if !hasVal && i+1 < len(args) {
			val = args[i+1]
			i++
		}
		switch k {
		case "authkey":
			key = val
		case "hostname":
			host = val
		case "routes":
			rts = val
		case "tun":
			tunFlag = val
		}
	}
	return
}

func keepAlive() {
	for {
		lc := &tailscale.LocalClient{}
		w, err := lc.WatchIPNBus(context.Background(), ipn.NotifyInitialState)
		if err != nil {
			time.Sleep(2 * time.Second)
			continue
		}
		for {
			if _, err := w.Next(); err != nil {
				break
			}
		}
		time.Sleep(time.Second)
	}
}

func disableV6() {
	for i := 0; i < 30; i++ {
		time.Sleep(time.Second)
		if err := exec.Command("netsh", "interface", "ipv6", "set",
			"interface", tunName, "disable").Run(); err == nil {
			log.Printf("ipv6 disabled on %q", tunName)
			return
		}
	}
	log.Println("ipv6 disable gave up")
}

func waitReady() {
	deadline := time.Now().Add(waitSec * time.Second)
	lc := &tailscale.LocalClient{}
	for time.Now().Before(deadline) {
		if st, err := lc.Status(context.Background()); err == nil && st.BackendState == "Running" {
			log.Println("running")
			cli.Run([]string{"status"})
			os.Exit(0)
		}
		time.Sleep(time.Second)
	}
	log.Println("gave up waiting for Running")
	os.Exit(1)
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
