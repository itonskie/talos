package main

import (
	"fmt"
	"strings"

	"github.com/grandcat/zeroconf"
)

// announceMDNS shouts the service on the LAN over mDNS (multicast DNS) so
// devices can find us by name without any internet DNS. We announce from the
// Go binary itself (rather than leaning on the OS's avahi/Bonjour) so the whole
// cloud is one artifact to cross-compile and ship to the robot's network later.
//
// NOTE: grandcat/zeroconf publishes the host A-record under the *machine's*
// hostname. Truly owning the "escapepod.local" name for the robot — answering A
// queries for it directly — is the deferred half of this ticket: WirePod still
// holds that name and :443, so we cut over (and verify with the robot) once
// WirePod is stopped. For now this makes Talos discoverable as a service.
func announceMDNS(instance string, port int) (func(), error) {
	// "_escapepod._tcp" is the service type the escape-pod ecosystem uses; the
	// "local." domain is mDNS's reserved LAN-only zone.
	server, err := zeroconf.Register(
		strings.TrimSuffix(instance, ".local"), // instance name, e.g. "escapepod"
		"_escapepod._tcp",                       // service type
		"local.",                                // domain
		port,                                    // port we listen on
		[]string{"txtv=0", "app=talos"},         // TXT metadata records
		nil,                                     // announce on all interfaces
	)
	if err != nil {
		return nil, fmt.Errorf("mDNS register: %w", err)
	}
	return server.Shutdown, nil
}
