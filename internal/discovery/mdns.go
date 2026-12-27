// Package discovery advertises and finds workstations on private IPv4 networks.
package discovery

import (
	"context"
	"errors"
	"net"
	"strconv"
	"strings"
	"time"

	"github.com/grandcat/zeroconf"

	"github.com/vishalshetagar/pact/internal/project"
)

const service = "_pact._tcp"

func Resolve(ctx context.Context, name string) (string, error) {
	resolver, e := zeroconf.NewResolver(zeroconf.SelectIPTraffic(zeroconf.IPv4))
	if e != nil {
		return "", e
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	ch := make(chan *zeroconf.ServiceEntry)
	if e = resolver.Browse(ctx, service, "local.", ch); e != nil {
		return "", e
	}
	found := map[string]bool{}
	for ent := range ch {
		if ent.Instance != name && !hasName(ent.Text, name) {
			continue
		}
		for _, ip := range ent.AddrIPv4 {
			if ip.IsPrivate() {
				found[net.JoinHostPort(ip.String(), strconv.Itoa(ent.Port))] = true
			}
		}
	}
	if len(found) > 1 {
		return "", errors.New("duplicate workstations, specify --address IP:PORT from the lead")
	}
	for a := range found {
		return a, nil
	}
	return "", errors.New("workstation not found, check Wi-Fi and firewall or use --address IP:PORT from the lead")
}

func hasName(txt []string, name string) bool {
	for _, entry := range txt {
		if entry == "name="+name {
			return true
		}
	}
	return false
}

func Interface(addr string) (net.Interface, error) {
	all, e := net.Interfaces()
	if e != nil {
		return net.Interface{}, e
	}
	for _, v := range all {
		addrs, _ := v.Addrs()
		for _, a := range addrs {
			ip, _, _ := net.ParseCIDR(a.String())
			if ip != nil && ip.IsPrivate() && ip.To4() != nil && ip.String() == addr {
				return v, nil
			}
		}
	}
	return net.Interface{}, errors.New("choose a private local IPv4 address from pact doctor")
}

func Names(ctx context.Context, timeout time.Duration) ([]string, error) {
	resolver, e := zeroconf.NewResolver(zeroconf.SelectIPTraffic(zeroconf.IPv4))
	if e != nil {
		return nil, e
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	ch := make(chan *zeroconf.ServiceEntry)
	if e = resolver.Browse(ctx, service, "local.", ch); e != nil {
		return nil, e
	}
	var names []string
	for entry := range ch {
		for _, txt := range entry.Text {
			if strings.HasPrefix(txt, "name=") {
				names = append(names, strings.TrimPrefix(txt, "name="))
			}
		}
	}
	return names, nil
}

func Advertise(name, ip string, port int, iface net.Interface) (*zeroconf.Server, error) {
	return zeroconf.RegisterProxy(name, service, "local.", port, "pact-"+project.NewID()[:8]+".local.", []string{ip}, []string{"v=2", "name=" + name}, []net.Interface{iface})
}
