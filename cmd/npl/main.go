package main

import (
	"context"
	"log"
	"net"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"syscall"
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
	isChild  bool
)

const waitSec = 90

func main() {
	if len(os.Args) > 1 {
		switch os.Args[1] {
		case "status":
			os.Exit(printSelf())
		case "stop":
			exec.Command("taskkill", "/F", "/IM", "npl.exe").Run()
			return
		case "cli":
			cli.Run(os.Args[2:])
			return
		}
		if !strings.HasPrefix(os.Args[1], "-") {
			cli.Run(os.Args[1:])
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
	tunName = tunFlag
	if tunName == "" {
		tunName = pickName()
	}

	if isChild {
		if n, err := os.OpenFile(os.DevNull, os.O_RDWR, 0); err == nil {
			os.Stdout, os.Stderr = n, n
			log.SetOutput(n)
		}
		os.Args = append([]string{os.Args[0], "--tun=" + tunName, "--state=mem:",
			"--port=41641", "--no-logs-no-support"}, rest...)
		go keepAlive()
		go disableV6()
		if key != "" {
			go autoUp(key, host, rts)
		}
		daemon.Run()
		os.Exit(1)
	}

	if !windows.GetCurrentProcessToken().IsElevated() {
		log.Println("NOT ELEVATED - wintun will fail")
	}
	os.Exit(parent(key, host, rts, rest))
}

func parent(key, host, rts string, rest []string) int {
	lc := &tailscale.LocalClient{}
	if st, err := lc.Status(context.Background()); err == nil && st.BackendState == "Running" {
		log.Println("already running")
		return printSelf()
	}

	exe, err := os.Executable()
	if err != nil {
		log.Printf("exe path: %v", err)
		return 1
	}

	log.Printf("spawn host=%s tun=%q", host, tunName)

	args := []string{"--child", "--tun=" + tunName, "--hostname=" + host, "--routes=" + rts}
	if key != "" {
		args = append(args, "--authkey="+key)
	}
	args = append(args, rest...)

	cmd := exec.Command(exe, args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{
		CreationFlags: windows.DETACHED_PROCESS | windows.CREATE_NEW_PROCESS_GROUP,
	}
	if err := cmd.Start(); err != nil {
		log.Printf("spawn failed: %v", err)
		return 1
	}
	go func() {
		if err := cmd.Wait(); err != nil {
			log.Printf("child exited: %v", err)
			os.Exit(1)
		}
	}()

	deadline := time.Now().Add(waitSec * time.Second)
	last, stable := "", 0
	for time.Now().Before(deadline) {
		if st, err := lc.Status(context.Background()); err == nil {
			if st.BackendState != last {
				log.Printf("state=%s", st.BackendState)
				last = st.BackendState
			}
			if st.BackendState == "Running" {
				stable++
				if stable >= 3 {
					return printSelf()
				}
			} else {
				stable = 0
			}
		}
		time.Sleep(time.Second)
	}
	log.Println("timeout waiting for Running")
	return 1
}

func printSelf() int {
	lc := &tailscale.LocalClient{}
	st, err := lc.Status(context.Background())
	if err != nil {
		log.Printf("not running: %v", err)
		return 1
	}
	if st.Self == nil {
		log.Println("no self in status")
		return 1
	}
	ip := ""
	if len(st.Self.TailscaleIPs) > 0 {
		ip = st.Self.TailscaleIPs[0].String()
	}
	log.Printf("host=%s ip=%s state=%s", st.Self.HostName, ip, st.BackendState)
	return 0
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
		case "authkey", "hostname", "routes", "tun", "child":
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
		if k == "child" {
			isChild = true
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
			return
		}
	}
}

func autoUp(key, host, rts string) {
	lc := &tailscale.LocalClient{}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	for {
		if st, err := lc.Status(ctx); err == nil {
			if st.BackendState == "NeedsLogin" || st.BackendState == "Stopped" {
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
