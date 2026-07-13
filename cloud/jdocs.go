package main

import (
	"context"
	"encoding/json"
	"log"
	"os"
	"sync"

	jdocspb "github.com/digital-dream-labs/api/go/jdocspb"
)

// jdocsServer implements jdocspb.JdocsServer — the per-robot document store the
// robot reads on connect (its account/token doc) and writes to when you hit
// "SAVE SETTINGS" on /setup. Embedding UnimplementedJdocsServer gives every RPC
// we don't need (DeleteDoc, PurgeAccountDocs, ViewAccountDocs...) a default
// "unimplemented" response, so we only fill in the two the robot actually uses:
// ReadDocs and WriteDoc.
//
// A "jdoc" is a named JSON blob with a version number. The robot keeps its own
// copy + version; we keep the master copy + master version. On read the robot
// asks "is your version newer than mine?"; on write it says "here's my new
// value, based on version N" — and we decide whether to accept it.
type jdocsServer struct {
	jdocspb.UnimplementedJdocsServer

	mu   sync.Mutex               // RPCs can arrive concurrently; guard the map
	docs map[string]*jdocspb.Jdoc // key = user|thing|doc_name
	path string                   // file we persist to ("" = in-memory only)
}

// newJdocsServer builds the store and loads any previously-saved docs from path.
// An empty path means "don't persist" (used by tests).
func newJdocsServer(path string) *jdocsServer {
	s := &jdocsServer{
		docs: map[string]*jdocspb.Jdoc{},
		path: path,
	}
	s.load()
	return s
}

// docKey namespaces a doc by user + robot + doc name, so two robots (or two
// doc types) never collide in the same map. Like a composite dict key in Python.
func docKey(userID, thing, docName string) string {
	return userID + "|" + thing + "|" + docName
}

// load reads the persisted docs file into memory. A missing file is normal on
// first boot and is not an error.
func (s *jdocsServer) load() {
	if s.path == "" {
		return
	}
	b, err := os.ReadFile(s.path)
	if err != nil {
		if !os.IsNotExist(err) {
			log.Printf("jdocs: could not read %s: %v", s.path, err)
		}
		return
	}
	if err := json.Unmarshal(b, &s.docs); err != nil {
		log.Printf("jdocs: could not parse %s: %v", s.path, err)
	}
}

// save writes the in-memory docs back to disk. Callers hold s.mu.
func (s *jdocsServer) save() {
	if s.path == "" {
		return
	}
	b, err := json.MarshalIndent(s.docs, "", "  ")
	if err != nil {
		log.Printf("jdocs: could not encode docs: %v", err)
		return
	}
	if err := os.WriteFile(s.path, b, 0o644); err != nil {
		log.Printf("jdocs: could not write %s: %v", s.path, err)
	}
}

// ReadDocs returns the latest version of each requested doc. For each item the
// robot names we either hand back the stored doc (status CHANGED) or, if we've
// never seen it, an empty version-0 doc with status NOT_FOUND. We skip the
// UNCHANGED optimization (returning nothing when the robot is already current) —
// handing back the full doc every time is simpler and the robot copes fine.
func (s *jdocsServer) ReadDocs(ctx context.Context, req *jdocspb.ReadDocsReq) (*jdocspb.ReadDocsResp, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	items := make([]*jdocspb.ReadDocsResp_Item, 0, len(req.GetItems()))
	for _, want := range req.GetItems() {
		key := docKey(req.GetUserId(), req.GetThing(), want.GetDocName())
		if doc, ok := s.docs[key]; ok {
			items = append(items, &jdocspb.ReadDocsResp_Item{
				Status: jdocspb.ReadDocsResp_CHANGED,
				Doc:    doc,
			})
		} else {
			items = append(items, &jdocspb.ReadDocsResp_Item{
				Status: jdocspb.ReadDocsResp_NOT_FOUND,
				Doc:    &jdocspb.Jdoc{}, // doc_version 0 => "doesn't exist"
			})
		}
	}
	log.Printf("jdocs: ReadDocs user=%q thing=%q -> %d docs", req.GetUserId(), req.GetThing(), len(items))
	return &jdocspb.ReadDocsResp{Items: items}, nil
}

// WriteDoc creates or updates one doc. The robot sends the doc it wants stored,
// tagged with the doc_version it based its edit on. Our job is to decide the
// outcome: accept or reject the write, and what version the accepted doc gets.
func (s *jdocsServer) WriteDoc(ctx context.Context, req *jdocspb.WriteDocReq) (*jdocspb.WriteDocResp, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	key := docKey(req.GetUserId(), req.GetThing(), req.GetDocName())
	incoming := req.GetDoc()

	// currentVersion is what we have stored today (0 if we've never seen this doc).
	var currentVersion uint64
	if existing, ok := s.docs[key]; ok {
		currentVersion = existing.GetDocVersion()
	}

	// Last-write-wins: the robot is the only writer, so we always accept and
	// bump the version. (The protocol also allows optimistic-concurrency — reject
	// when incoming.GetDocVersion() != currentVersion — but we don't need that
	// defense until there's a second concurrent writer.)
	status := jdocspb.WriteDocResp_ACCEPTED
	newVersion := currentVersion + 1

	// latest is what we tell the robot our master version is now. On accept we
	// store the doc at newVersion; on reject we keep what we had.
	latest := currentVersion
	if status == jdocspb.WriteDocResp_ACCEPTED {
		s.docs[key] = &jdocspb.Jdoc{
			DocVersion:     newVersion,
			FmtVersion:     incoming.GetFmtVersion(),
			ClientMetadata: incoming.GetClientMetadata(),
			JsonDoc:        incoming.GetJsonDoc(),
		}
		s.save()
		latest = newVersion
	}

	log.Printf("jdocs: WriteDoc user=%q thing=%q doc=%q -> status=%v version=%d",
		req.GetUserId(), req.GetThing(), req.GetDocName(), status, latest)
	return &jdocspb.WriteDocResp{
		Status:           status,
		LatestDocVersion: latest,
	}, nil
}
