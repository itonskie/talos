package main

import (
	"fmt"
	"log"
	"net"
	"strings"

	"github.com/grandcat/zeroconf"
)

// announceMDNS shouts the service on the LAN over mDNS (multicast DNS) so
// devices can find us by name without any internet DNS. We announce from the
// Go binary itself (rather than leaning on the OS's avahi/Bonjour) so the whole
// cloud is one artifact to cross-compile and ship to the robot's network later.
//
// The robot connects to the literal hostname "escapepod.local:443", so Talos
// must ANSWER A-queries for that name with a routable IP. We use RegisterProxy
// (not Register): Register would publish the A-record under the machine's own
// hostname (e.g. Marks-MacBook-Pro.local), which the robot never asks for.
// RegisterProxy lets us claim the "escapepod" host name explicitly and advertise
// our LAN IP, so "who is escapepod.local?" resolves to this box.
func announceMDNS(instance string, port int) (func(), error) {
	ip, err := outboundIP()
	if err != nil {
		return nil, fmt.Errorf("detect LAN IP for mDNS: %w", err)
	}
	host := strings.TrimSuffix(instance, ".local") // "escapepod" -> escapepod.local

	// "_escapepod._tcp" is the service type the escape-pod ecosystem uses; the
	// "local." domain is mDNS's reserved LAN-only zone. The `host` + `ips` args
	// are what make escapepod.local resolve to us.
	server, err := zeroconf.RegisterProxy(
		host,                            // instance name, e.g. "escapepod"
		"_escapepod._tcp",               // service type
		"local.",                        // domain
		port,                            // port we listen on
		host,                            // host name -> publishes escapepod.local
		[]string{ip},                    // A-record: escapepod.local -> this IP
		[]string{"txtv=0", "app=talos"}, // TXT metadata records
		nil,                             // announce on all interfaces
	)
	if err != nil {
		return nil, fmt.Errorf("mDNS register: %w", err)
	}
	// zeroconf never answers A queries for the bare host name (see mdns_host.go),
	// so a second small responder does exactly that.
	stopHost, err := answerHostMDNS(host, ip)
	if err != nil {
		server.Shutdown()
		return nil, err
	}
	log.Printf("talos cloud: mDNS owns %s.local -> %s", host, ip)
	return func() { stopHost(); server.Shutdown() }, nil
}

// outboundIP returns this machine's primary LAN IPv4 address — the source
// address the OS would use to reach the internet. We "dial" a public address
// over UDP, which sends no packets but makes the kernel pick the outbound route
// and interface; its local address is our LAN IP. This is the address we want
// the robot to reach us on (not loopback, not a VPN/virtual interface).
func outboundIP() (string, error) {
	conn, err := net.Dial("udp", "8.8.8.8:80")
	if err != nil {
		return "", err
	}
	defer conn.Close()
	return conn.LocalAddr().(*net.UDPAddr).IP.String(), nil
}
