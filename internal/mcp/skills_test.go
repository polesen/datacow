package mcp_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/polesen/datacow/internal/core/agent"
	"github.com/polesen/datacow/internal/core/config"
	datacowmcp "github.com/polesen/datacow/internal/mcp"
)

// The types below mirror the skills extension wire shape from the spec.
// Tests decode through them so a change to the server's JSON fields or
// values fails the test, not merely a change in internal Go types.

type listSkillsParams struct {
	sdkmcp.ParamsBase
	Cursor string `json:"cursor,omitempty"`
}

type skillResourceJSON struct {
	URI    string `json:"uri"`
	Digest string `json:"digest"`
	Size   int    `json:"size"`
}

type skillEntryJSON struct {
	URI         string              `json:"uri"`
	Frontmatter map[string]any      `json:"frontmatter"`
	Resources   []skillResourceJSON `json:"resources"`
}

type listSkillsResult struct {
	sdkmcp.ResultBase
	ResultType string           `json:"resultType"`
	Skills     []skillEntryJSON `json:"skills"`
	TTLMs      int              `json:"ttlMs"`
	CacheScope string           `json:"cacheScope"`
}

type getSkillParams struct {
	sdkmcp.ParamsBase
	URI string `json:"uri"`
}

type getSkillResult struct {
	sdkmcp.ResultBase
	ResultType string         `json:"resultType"`
	Skill      skillEntryJSON `json:"skill"`
	TTLMs      int            `json:"ttlMs"`
	CacheScope string         `json:"cacheScope"`
}

type readDirectoryParams struct {
	sdkmcp.ParamsBase
	URI    string `json:"uri"`
	Cursor string `json:"cursor,omitempty"`
}

type directoryResourceJSON struct {
	URI      string `json:"uri"`
	Name     string `json:"name"`
	MIMEType string `json:"mimeType"`
	Size     int64  `json:"size,omitempty"`
}

type readDirectoryResult struct {
	sdkmcp.ResultBase
	ResultType string                  `json:"resultType"`
	Resources  []directoryResourceJSON `json:"resources"`
	TTLMs      int                     `json:"ttlMs"`
	CacheScope string                  `json:"cacheScope"`
}

type recordingSink struct {
	mu     sync.Mutex
	events []datacowmcp.Event
}

func (s *recordingSink) Record(e datacowmcp.Event) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.events = append(s.events, e)
}

func (s *recordingSink) skillReads() []datacowmcp.Event {
	s.mu.Lock()
	defer s.mu.Unlock()
	var reads []datacowmcp.Event
	for _, e := range s.events {
		if e.Event == "skill_read" {
			reads = append(reads, e)
		}
	}
	return reads
}

// newSkillsClient connects a client that registered the three skills
// methods for sending, on the 2026-07-28 protocol the extension targets.
// The skill handlers do not touch the database, so the server gets a nil
// client and these tests stay independent of the dataset fixtures.
func newSkillsClient(t *testing.T, audit datacowmcp.AuditSink) *sdkmcp.ClientSession {
	t.Helper()
	ctx := context.Background()

	server, err := datacowmcp.New(nil, nil, "", "", "test", false, audit, "")
	if err != nil {
		t.Fatalf("new mcp server: %v", err)
	}
	serverTransport, clientTransport := sdkmcp.NewInMemoryTransports()
	serverSession, err := server.Connect(ctx, serverTransport, nil)
	if err != nil {
		t.Fatalf("connect server: %v", err)
	}
	t.Cleanup(func() { _ = serverSession.Close() })

	client := sdkmcp.NewClient(&sdkmcp.Implementation{Name: "mcp-test", Version: "test"}, nil)
	if err := sdkmcp.AddSendingCustomMethod[*listSkillsParams, *listSkillsResult](client, "skills/list"); err != nil {
		t.Fatalf("register skills/list: %v", err)
	}
	if err := sdkmcp.AddSendingCustomMethod[*getSkillParams, *getSkillResult](client, "skills/get"); err != nil {
		t.Fatalf("register skills/get: %v", err)
	}
	if err := sdkmcp.AddSendingCustomMethod[*readDirectoryParams, *readDirectoryResult](client, "resources/directory/read"); err != nil {
		t.Fatalf("register resources/directory/read: %v", err)
	}

	session, err := client.Connect(ctx, clientTransport, &sdkmcp.ClientSessionOptions{ProtocolVersion: "2026-07-28"})
	if err != nil {
		t.Fatalf("connect client: %v", err)
	}
	t.Cleanup(func() { _ = session.Close() })
	return session
}

func expectedSkill(t *testing.T) agent.Skill {
	t.Helper()
	skill, err := agent.Load("test")
	if err != nil {
		t.Fatalf("load expected skill: %v", err)
	}
	return skill
}

func skillMarkdownForTest(t *testing.T, skill agent.Skill) string {
	t.Helper()
	file, ok := skill.File("SKILL.md")
	if !ok {
		t.Fatal("skill bundle has no SKILL.md")
	}
	return file.Content
}

func assertSkillEntry(t *testing.T, entry skillEntryJSON, want agent.Skill) {
	t.Helper()
	if entry.URI != "skill://datacow/SKILL.md" {
		t.Errorf("skill uri = %q, want skill://datacow/SKILL.md", entry.URI)
	}
	if got := entry.Frontmatter["name"]; got != "datacow" {
		t.Errorf("frontmatter name = %v, want datacow", got)
	}
	if got, _ := entry.Frontmatter["description"].(string); got == "" {
		t.Error("frontmatter description is empty")
	}
	if len(entry.Resources) != len(want.Files) {
		t.Fatalf("skill resources = %+v, want one entry per bundle file (%d)", entry.Resources, len(want.Files))
	}
	for i, file := range want.Files {
		resource := entry.Resources[i]
		sum := sha256.Sum256([]byte(file.Content))
		wantDigest := "sha256:" + hex.EncodeToString(sum[:])
		wantURI := "skill://datacow/" + file.Name
		if resource.URI != wantURI {
			t.Errorf("resource[%d] uri = %q, want %q", i, resource.URI, wantURI)
		}
		if resource.Digest != wantDigest {
			t.Errorf("resource[%d] digest = %q, want %q", i, resource.Digest, wantDigest)
		}
		if resource.Size != len(file.Content) {
			t.Errorf("resource[%d] size = %d, want %d", i, resource.Size, len(file.Content))
		}
	}
	// The schema entry alone must match the embedded schema bytes.
	schema := entry.Resources[1]
	schemaSum := sha256.Sum256(config.SchemaJSON())
	if schema.URI != "skill://datacow/config.schema.json" {
		t.Errorf("schema resource uri = %q, want skill://datacow/config.schema.json", schema.URI)
	}
	if schema.Digest != "sha256:"+hex.EncodeToString(schemaSum[:]) {
		t.Errorf("schema resource digest = %q, want the SchemaJSON digest", schema.Digest)
	}
	if schema.Size != len(config.SchemaJSON()) {
		t.Errorf("schema resource size = %d, want %d", schema.Size, len(config.SchemaJSON()))
	}
}

func assertCacheable(t *testing.T, resultType string, ttlMs int, cacheScope string) {
	t.Helper()
	if resultType != "complete" {
		t.Errorf("resultType = %q, want complete", resultType)
	}
	if ttlMs <= 0 {
		t.Errorf("ttlMs = %d, want a positive TTL", ttlMs)
	}
	if cacheScope != "public" && cacheScope != "private" {
		t.Errorf("cacheScope = %q, want public or private", cacheScope)
	}
}

func TestSkillsExtensionDeclared(t *testing.T) {
	session := newSkillsClient(t, nil)
	init := session.InitializeResult()
	if init == nil {
		t.Fatal("client session has no initialize result")
	}
	raw, ok := init.Capabilities.Extensions["io.modelcontextprotocol/skills"]
	if !ok {
		t.Fatalf("initialize capabilities have no skills extension: %+v", init.Capabilities)
	}
	settings, ok := raw.(map[string]any)
	if !ok {
		t.Fatalf("skills extension settings = %T %v, want an object", raw, raw)
	}
	if got := settings["directoryRead"]; got != true {
		t.Errorf("directoryRead = %v, want true", got)
	}
	if init.Capabilities.Resources == nil {
		t.Error("initialize capabilities have no resources capability")
	}
}

func TestSkillsListReturnsTheOneSkill(t *testing.T) {
	session := newSkillsClient(t, nil)
	result, err := sdkmcp.CallCustomMethod[*listSkillsParams, *listSkillsResult](context.Background(), session, "skills/list", &listSkillsParams{})
	if err != nil {
		t.Fatalf("skills/list: %v", err)
	}
	assertCacheable(t, result.ResultType, result.TTLMs, result.CacheScope)
	if len(result.Skills) != 1 {
		t.Fatalf("skills/list returned %d skills, want 1: %+v", len(result.Skills), result.Skills)
	}
	assertSkillEntry(t, result.Skills[0], expectedSkill(t))
}

func TestSkillsGetReturnsEntryAndAudits(t *testing.T) {
	sink := &recordingSink{}
	session := newSkillsClient(t, sink)

	result, err := sdkmcp.CallCustomMethod[*getSkillParams, *getSkillResult](context.Background(), session, "skills/get", &getSkillParams{URI: "skill://datacow/SKILL.md"})
	if err != nil {
		t.Fatalf("skills/get: %v", err)
	}
	assertCacheable(t, result.ResultType, result.TTLMs, result.CacheScope)
	assertSkillEntry(t, result.Skill, expectedSkill(t))

	reads := sink.skillReads()
	if len(reads) != 1 {
		t.Fatalf("skill_read events = %d, want 1 (%+v)", len(reads), reads)
	}
	if reads[0].Skill != "datacow" {
		t.Errorf("skill_read skill = %q, want datacow", reads[0].Skill)
	}
}

func TestSkillsGetUnknownURIIsInvalidParams(t *testing.T) {
	session := newSkillsClient(t, nil)
	_, err := sdkmcp.CallCustomMethod[*getSkillParams, *getSkillResult](context.Background(), session, "skills/get", &getSkillParams{URI: "skill://nope/SKILL.md"})
	if err == nil {
		t.Fatal("skills/get with an unknown URI should fail")
	}
	var rpcErr *jsonrpc.Error
	if !errors.As(err, &rpcErr) {
		t.Fatalf("skills/get error = %T %v, want a jsonrpc error with code -32602", err, err)
	}
	if rpcErr.Code != jsonrpc.CodeInvalidParams {
		t.Errorf("skills/get error code = %d, want %d (invalid params): %v", rpcErr.Code, jsonrpc.CodeInvalidParams, err)
	}
	if !strings.Contains(rpcErr.Message, "skill://nope/SKILL.md") {
		t.Errorf("skills/get error message %q does not name the URI", rpcErr.Message)
	}

	// Only the entry URI is accepted; the schema child is a plain resource.
	if _, err := sdkmcp.CallCustomMethod[*getSkillParams, *getSkillResult](context.Background(), session, "skills/get", &getSkillParams{URI: "skill://datacow/config.schema.json"}); err == nil {
		t.Fatal("skills/get with the schema URI should fail")
	}
}

func TestSkillResourcesRead(t *testing.T) {
	session := newSkillsClient(t, nil)
	want := expectedSkill(t)
	ctx := context.Background()

	result, err := session.ReadResource(ctx, &sdkmcp.ReadResourceParams{URI: "skill://datacow/SKILL.md"})
	if err != nil {
		t.Fatalf("resources/read SKILL.md: %v", err)
	}
	if len(result.Contents) != 1 {
		t.Fatalf("resources/read returned %d contents, want 1", len(result.Contents))
	}
	if result.Contents[0].Text != skillMarkdownForTest(t, want) {
		t.Error("resources/read SKILL.md text differs from the rendered skill bytes")
	}
	if result.Contents[0].MIMEType != "text/markdown" {
		t.Errorf("resources/read mimeType = %q, want text/markdown", result.Contents[0].MIMEType)
	}

	schemaResult, err := session.ReadResource(ctx, &sdkmcp.ReadResourceParams{URI: "skill://datacow/config.schema.json"})
	if err != nil {
		t.Fatalf("resources/read config.schema.json: %v", err)
	}
	if len(schemaResult.Contents) != 1 {
		t.Fatalf("resources/read schema returned %d contents, want 1", len(schemaResult.Contents))
	}
	if schemaResult.Contents[0].Text != string(config.SchemaJSON()) {
		t.Error("resources/read config.schema.json text differs from config.SchemaJSON()")
	}
	if schemaResult.Contents[0].MIMEType != "application/json" {
		t.Errorf("resources/read schema mimeType = %q, want application/json", schemaResult.Contents[0].MIMEType)
	}

	listed, err := session.ListResources(ctx, nil)
	if err != nil {
		t.Fatalf("resources/list: %v", err)
	}
	listedURIs := make(map[string]bool)
	for _, resource := range listed.Resources {
		listedURIs[resource.URI] = true
	}
	for _, wantURI := range []string{"skill://datacow/SKILL.md", "skill://datacow/config.schema.json"} {
		if !listedURIs[wantURI] {
			t.Errorf("resources/list does not name %s: %v", wantURI, listedURIs)
		}
	}

	directory, err := session.ReadResource(ctx, &sdkmcp.ReadResourceParams{URI: "skill://datacow"})
	if err != nil {
		t.Fatalf("resources/read directory: %v", err)
	}
	if len(directory.Contents) != 1 {
		t.Fatalf("directory read returned %d contents, want 1", len(directory.Contents))
	}
	var children []directoryResourceJSON
	if err := json.Unmarshal([]byte(directory.Contents[0].Text), &children); err != nil {
		t.Fatalf("directory read text is not a JSON listing: %v\n%s", err, directory.Contents[0].Text)
	}
	if len(children) != 2 {
		t.Fatalf("directory listing = %+v, want SKILL.md and config.schema.json", children)
	}
	byURI := make(map[string]directoryResourceJSON)
	for _, child := range children {
		byURI[child.URI] = child
	}
	if _, ok := byURI["skill://datacow/SKILL.md"]; !ok {
		t.Errorf("directory listing does not name SKILL.md: %+v", children)
	}
	schemaChild, ok := byURI["skill://datacow/config.schema.json"]
	if !ok {
		t.Errorf("directory listing does not name config.schema.json: %+v", children)
	} else if schemaChild.MIMEType != "application/json" || schemaChild.Size != int64(len(config.SchemaJSON())) {
		t.Errorf("directory schema child = %+v, want application/json with the schema size", schemaChild)
	}
}

func TestSkillsDirectoryRead(t *testing.T) {
	session := newSkillsClient(t, nil)

	result, err := sdkmcp.CallCustomMethod[*readDirectoryParams, *readDirectoryResult](context.Background(), session, "resources/directory/read", &readDirectoryParams{URI: "skill://datacow"})
	if err != nil {
		t.Fatalf("resources/directory/read: %v", err)
	}
	assertCacheable(t, result.ResultType, result.TTLMs, result.CacheScope)
	if len(result.Resources) != 2 {
		t.Fatalf("directory read returned %d resources, want SKILL.md and config.schema.json: %+v", len(result.Resources), result.Resources)
	}
	child := result.Resources[0]
	if child.URI != "skill://datacow/SKILL.md" || child.Name != "datacow" || child.MIMEType != "text/markdown" {
		t.Errorf("directory child = %+v, want the SKILL.md file resource", child)
	}
	schemaChild := result.Resources[1]
	if schemaChild.URI != "skill://datacow/config.schema.json" || schemaChild.MIMEType != "application/json" || schemaChild.Size != int64(len(config.SchemaJSON())) {
		t.Errorf("directory schema child = %+v, want the config.schema.json file resource", schemaChild)
	}

	_, err = sdkmcp.CallCustomMethod[*readDirectoryParams, *readDirectoryResult](context.Background(), session, "resources/directory/read", &readDirectoryParams{URI: "skill://nope"})
	if err == nil {
		t.Fatal("resources/directory/read with an unknown URI should fail")
	}
	var rpcErr *jsonrpc.Error
	if errors.As(err, &rpcErr) && rpcErr.Code == jsonrpc.CodeInvalidParams {
		return
	}
	if !strings.Contains(err.Error(), "32602") {
		t.Fatalf("directory read error = %T %v, want invalid params (-32602)", err, err)
	}
}

func TestSkillsToolsListStillFourTools(t *testing.T) {
	session := newSkillsClient(t, nil)
	result, err := session.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatalf("tools/list: %v", err)
	}
	if len(result.Tools) != 4 {
		t.Fatalf("tools/list returned %d tools, want the same 4 dataset tools", len(result.Tools))
	}
}
