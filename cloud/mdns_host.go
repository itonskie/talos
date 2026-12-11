package main

import (
	"fmt"
	"log"
	"net"
	"strings"

	"github.com/miekg/dns"
)

var mdnsGroup = &net.UDPAddr{IP: net.IPv4(224, 0, 0, 251), Port: 5353}

// answerHostMDNS answers mDNS "who is <host>.local?" (A) queries with ip.
//
// grandcat/zeroconf, which publishes the _escapepod._tcp service, only answers
// questions about the *service* names — its query switch has no case for the bare
// host name. So a robot that asks for escapepod.local got silence. On the Mac this
// was hidden by macOS's own Bonjour, because the Mac's LocalHostName was
// "escapepod"; on the Linux server nothing else answers, so we do it here.
//
// The socket shares port 5353 with zeroconf's: Go sets SO_REUSEADDR on sockets
// bound to a multicast group, and the kernel delivers each query to both.
func answerHostMDNS(host, ip string) (func(), error) {
	addr := net.ParseIP(ip).To4()
	if addr == nil {
		return nil, fmt.Errorf("mDNS host responder: %q is not an IPv4 address", ip)
	}
	ifi, err := interfaceFor(addr)
	if err != nil {
		return nil, err
	}
	conn, err := net.ListenMulticastUDP("udp4", ifi, mdnsGroup)
	if err != nil {
		return nil, fmt.Errorf("mDNS host responder: listen: %w", err)
	}
	fqdn := dns.Fqdn(host + ".local")

	go func() {
		buf := make([]byte, 9000)
		for {
			n, src, err := conn.ReadFromUDP(buf)
			if err != nil {
				return // socket closed on shutdown
			}
			// A query from a port other than 5353 is a "legacy unicast" query
			// from a plain resolver: it only listens for a direct reply.
			legacy := src.Port != mdnsGroup.Port
			out, unicast := hostReply(buf[:n], fqdn, addr, legacy)
			if out == nil {
				continue
			}
			dst := mdnsGroup
			if unicast {
				dst = src
			}
			if _, err := conn.WriteToUDP(out, dst); err != nil {
				log.Printf("talos cloud: mDNS host reply to %s: %v", dst, err)
			}
		}
	}()
	return func() { conn.Close() }, nil
}

// hostReply builds the answer to one mDNS packet, or returns nil when the packet
// is not a query for fqdn's A record. unicast reports whether the reply must go
// straight back to the sender (legacy query, or the "unicast response" bit set)
// rather than to the multicast group.
func hostReply(pkt []byte, fqdn string, ip net.IP, legacy bool) (out []byte, unicast bool) {
	var q dns.Msg
	if err := q.Unpack(pkt); err != nil || q.Response {
		return nil, false
	}
	var asked *dns.Question
	for i := range q.Question {
		qq := q.Question[i]
		if strings.EqualFold(qq.Name, fqdn) && (qq.Qtype == dns.TypeA || qq.Qtype == dns.TypeANY) {
			asked = &qq
			break
		}
	}
	if asked == nil {
		return nil, false
	}

	r := new(dns.Msg)
	r.Response = true
	r.Authoritative = true
	rr := &dns.A{
		Hdr: dns.RR_Header{Name: fqdn, Rrtype: dns.TypeA, Class: dns.ClassINET, Ttl: 120},
		A:   ip,
	}
	if legacy {
		// RFC 6762 §6.7: echo the ID and question, short TTL, no cache-flush bit.
		r.Id = q.Id
		r.Question = []dns.Question{*asked}
		rr.Hdr.Ttl = 10
	} else {
		rr.Hdr.Class |= 1 << 15 // cache-flush: we are the only owner of this name
	}
	r.Answer = []dns.RR{rr}
	out, err := r.Pack()
	if err != nil {
		return nil, false
	}
	return out, legacy || asked.Qclass&(1<<15) != 0
}

// interfaceFor returns the network interface that holds ip, so we join the
// multicast group on the LAN card and not on a Docker bridge or VPN.
func interfaceFor(ip net.IP) (*net.Interface, error) {
	ifaces, err := net.Interfaces()
	if err != nil {
		return nil, err
	}
	for i := range ifaces {
		addrs, _ := ifaces[i].Addrs()
		for _, a := range addrs {
			if n, ok := a.(*net.IPNet); ok && n.IP.Equal(ip) {
				return &ifaces[i], nil
			}
		}
	}
	return nil, fmt.Errorf("mDNS host responder: no interface has %s", ip)
}
