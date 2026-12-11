package main

import (
	"net"
	"testing"

	"github.com/miekg/dns"
)

// TestHostReplyAnswersOwnName drives hostReply: the robot asks "who is
// escapepod.local?" (an A query) and must get our IP back. A query from a port
// other than 5353 is a "legacy unicast" query (a plain resolver, like a quick
// `dig` or the robot's own lookup): the reply must echo its ID and question and
// go straight back to the sender.
func TestHostReplyAnswersOwnName(t *testing.T) {
	ip := net.ParseIP("192.168.1.103")
	q := new(dns.Msg)
	q.SetQuestion("escapepod.local.", dns.TypeA)
	q.Id = 4242
	pkt, _ := q.Pack()

	out, unicast := hostReply(pkt, "escapepod.local.", ip, true)
	if out == nil {
		t.Fatal("no reply to an A query for our own name")
	}
	if !unicast {
		t.Error("legacy query must be answered by unicast")
	}
	var r dns.Msg
	if err := r.Unpack(out); err != nil {
		t.Fatalf("reply does not parse: %v", err)
	}
	if r.Id != 4242 || len(r.Question) != 1 {
		t.Errorf("legacy reply must echo id and question, got id=%d questions=%d", r.Id, len(r.Question))
	}
	if len(r.Answer) != 1 {
		t.Fatalf("want 1 answer, got %d", len(r.Answer))
	}
	a, ok := r.Answer[0].(*dns.A)
	if !ok || !a.A.Equal(ip) {
		t.Errorf("answer = %v, want A %s", r.Answer[0], ip)
	}
}

// TestHostReplyIgnoresOthers: other names, and other responders' answers, get
// no reply — an mDNS responder must stay silent about names it does not own.
func TestHostReplyIgnoresOthers(t *testing.T) {
	ip := net.ParseIP("192.168.1.103")

	other := new(dns.Msg)
	other.SetQuestion("Marks-MacBook-Pro.local.", dns.TypeA)
	pkt, _ := other.Pack()
	if out, _ := hostReply(pkt, "escapepod.local.", ip, false); out != nil {
		t.Error("answered a query for a name we do not own")
	}

	resp := new(dns.Msg)
	resp.SetQuestion("escapepod.local.", dns.TypeA)
	resp.Response = true
	pkt, _ = resp.Pack()
	if out, _ := hostReply(pkt, "escapepod.local.", ip, false); out != nil {
		t.Error("answered a response packet")
	}
}
