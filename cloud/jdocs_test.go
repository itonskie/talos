package main

import (
	"context"
	"path/filepath"
	"testing"

	jdocspb "github.com/digital-dream-labs/api/go/jdocspb"
)

// writeSettings is a tiny helper: it writes one doc and returns the response, so
// each test doesn't repeat the request-building boilerplate.
func writeSettings(t *testing.T, s *jdocsServer, json string, basedOn uint64) *jdocspb.WriteDocResp {
	t.Helper()
	resp, err := s.WriteDoc(context.Background(), &jdocspb.WriteDocReq{
		UserId:  "wirepod",
		Thing:   "vic:00601b50",
		DocName: "vic.RobotSettings",
		Doc: &jdocspb.Jdoc{
			DocVersion: basedOn,
			FmtVersion: 1,
			JsonDoc:    json,
		},
	})
	if err != nil {
		t.Fatalf("WriteDoc: %v", err)
	}
	return resp
}

// readSettings reads the one settings doc back.
func readSettings(t *testing.T, s *jdocsServer) *jdocspb.ReadDocsResp_Item {
	t.Helper()
	resp, err := s.ReadDocs(context.Background(), &jdocspb.ReadDocsReq{
		UserId: "wirepod",
		Thing:  "vic:00601b50",
		Items:  []*jdocspb.ReadDocsReq_Item{{DocName: "vic.RobotSettings"}},
	})
	if err != nil {
		t.Fatalf("ReadDocs: %v", err)
	}
	if len(resp.GetItems()) != 1 {
		t.Fatalf("ReadDocs returned %d items, want 1", len(resp.GetItems()))
	}
	return resp.GetItems()[0]
}

// TestWriteThenRead is the core round trip: a fresh write must be ACCEPTED and
// come back with a real version (>= 1; version 0 means "doesn't exist"), and a
// read must return that exact JSON.
func TestWriteThenRead(t *testing.T) {
	s := newJdocsServer("") // "" = in-memory only, no file

	resp := writeSettings(t, s, `{"tz":"Europe/London"}`, 0)
	if resp.GetStatus() != jdocspb.WriteDocResp_ACCEPTED {
		t.Fatalf("first write status = %v, want ACCEPTED", resp.GetStatus())
	}
	if resp.GetLatestDocVersion() < 1 {
		t.Fatalf("first write version = %d, want >= 1 (0 means the doc doesn't exist)", resp.GetLatestDocVersion())
	}

	item := readSettings(t, s)
	if item.GetStatus() != jdocspb.ReadDocsResp_CHANGED {
		t.Errorf("read status = %v, want CHANGED", item.GetStatus())
	}
	if got := item.GetDoc().GetJsonDoc(); got != `{"tz":"Europe/London"}` {
		t.Errorf("read json = %q, want the JSON we wrote", got)
	}
}

// TestReadMissingIsNotFound: a doc we've never written comes back NOT_FOUND with
// an empty (version-0) doc, not an error — that's what the protocol expects.
func TestReadMissingIsNotFound(t *testing.T) {
	s := newJdocsServer("")

	item := readSettings(t, s)
	if item.GetStatus() != jdocspb.ReadDocsResp_NOT_FOUND {
		t.Errorf("missing doc status = %v, want NOT_FOUND", item.GetStatus())
	}
	if item.GetDoc().GetDocVersion() != 0 {
		t.Errorf("missing doc version = %d, want 0", item.GetDoc().GetDocVersion())
	}
}

// TestPersistsAcrossRestart is the ticket's headline "Done when": write settings,
// throw away the server, build a new one pointed at the same file, and the doc
// must still be there. This is what makes "SAVE SETTINGS" survive a reconnect.
func TestPersistsAcrossRestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "jdocs.json")

	s1 := newJdocsServer(path)
	writeSettings(t, s1, `{"units":"metric"}`, 0)

	// Simulate a restart: a brand-new server loading the same file.
	s2 := newJdocsServer(path)
	item := readSettings(t, s2)
	if item.GetStatus() != jdocspb.ReadDocsResp_CHANGED {
		t.Fatalf("after restart, status = %v, want CHANGED (doc should have survived)", item.GetStatus())
	}
	if got := item.GetDoc().GetJsonDoc(); got != `{"units":"metric"}` {
		t.Errorf("after restart, json = %q, want the JSON we wrote before", got)
	}
}
