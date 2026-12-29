package app

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os/exec"

	"github.com/vishalshetagar/pact/internal/agent/codex"
)

func doctor(ctx context.Context) error {
	var errs []error
	fmt.Printf("Detected worker tools: %q\n", detectedTools())
	if _, err := codex.ResolveTool("go"); err != nil {
		fmt.Println("Go unavailable here. Only devices running Go checks need it. After installing, run pact refresh.")
	}
	git, e := exec.CommandContext(ctx, "git", "--version").Output()
	if e != nil {
		errs = append(errs, e)
	} else {
		fmt.Print(string(git))
	}
	cmd, e := codex.Command(ctx, "--version")
	if e == nil {
		var b []byte
		b, e = cmd.Output()
		fmt.Print(string(b))
	}
	if e == nil {
		cmd, e = codex.Command(ctx, "login", "status")
		if e == nil {
			e = cmd.Run()
		}
		if e == nil {
			fmt.Println("Codex login detected")
			e = codex.Probe(ctx)
			if e == nil {
				fmt.Println("App Server · isolated thread and sandbox ready")
			}
		}
	}
	if e != nil {
		errs = append(errs, fmt.Errorf("check Codex installation and login: %w", e))
	}
	ifaces, _ := net.Interfaces()
	for _, iface := range ifaces {
		aa, _ := iface.Addrs()
		for _, a := range aa {
			ip, _, _ := net.ParseCIDR(a.String())
			if ip.IsPrivate() && ip.To4() != nil {
				fmt.Printf("LAN  %s  --lan %s\n", iface.Name, ip)
			}
		}
	}
	return errors.Join(errs...)
}
