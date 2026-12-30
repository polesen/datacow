// The MCP skills extension (Beta, io.modelcontextprotocol/skills; spec
// specification/beta/skills.mdx) is served here through custom methods
// because go-sdk v1.9.1 has no native skills package yet. The native
// extensions/skills package merged upstream on 2026-11-27 and is
// unreleased. All registration and wire types stay in this file so the
// later swap to the native package is contained.
package mcp

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"

	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/polesen/datacow/internal/core/agent"
)

const (
	skillsExtensionName = "io.modelcontextprotocol/skills"
	skillDirectoryURI   = "skill://datacow"
	skillFileURI        = "skill://datacow/SKILL.md"
)

func skillMarkdown(skill agent.Skill) string {
	file, _ := skill.File("SKILL.md")
	return file.Content
}

func registerSkills(server *sdkmcp.Server, skill agent.Skill, t *tools) error {
	entry := skillEntryFor(skill)
	content := skillMarkdown(skill)
	fileResource := &sdkmcp.Resource{
		Name:        skill.Name,
		URI:         skillFileURI,
		MIMEType:    "text/markdown",
		Description: skill.Description,
		Size:        int64(len(content)),
	}
	directoryChildren := []*sdkmcp.Resource{fileResource}

	server.AddResource(fileResource, func(_ context.Context, _ *sdkmcp.ReadResourceRequest) (*sdkmcp.ReadResourceResult, error) {
		return &sdkmcp.ReadResourceResult{Contents: []*sdkmcp.ResourceContents{{
			URI:      skillFileURI,
			MIMEType: "text/markdown",
			Text:     content,
		}}}, nil
	})
	server.AddResource(&sdkmcp.Resource{
		Name:     skill.Name,
		URI:      skillDirectoryURI,
		MIMEType: "inode/directory",
	}, func(_ context.Context, _ *sdkmcp.ReadResourceRequest) (*sdkmcp.ReadResourceResult, error) {
		listing, _ := json.Marshal(directoryChildren) // cannot fail: only string and int fields
		return &sdkmcp.ReadResourceResult{Contents: []*sdkmcp.ResourceContents{{
			URI:      skillDirectoryURI,
			MIMEType: "application/json",
			Text:     string(listing),
		}}}, nil
	})

	if err := sdkmcp.AddReceivingCustomMethod(server, "skills/list", func(_ context.Context, _ *sdkmcp.ServerSession, _ *listSkillsParams) (*listSkillsResult, error) {
		return &listSkillsResult{skillResultBase: completeSkillResult(), Skills: []skillEntry{entry}}, nil
	}); err != nil {
		return err
	}
	if err := sdkmcp.AddReceivingCustomMethod(server, "skills/get", func(_ context.Context, _ *sdkmcp.ServerSession, params *getSkillParams) (*getSkillResult, error) {
		if params.URI != skillFileURI {
			return nil, &jsonrpc.Error{Code: jsonrpc.CodeInvalidParams, Message: fmt.Sprintf("no skill is served at %s", params.URI)}
		}
		t.record(Event{Event: "skill_read", Skill: skill.Name})
		return &getSkillResult{skillResultBase: completeSkillResult(), Skill: entry}, nil
	}); err != nil {
		return err
	}
	if err := sdkmcp.AddReceivingCustomMethod(server, "resources/directory/read", func(_ context.Context, _ *sdkmcp.ServerSession, params *readDirectoryParams) (*readDirectoryResult, error) {
		if params.URI != skillDirectoryURI {
			return nil, &jsonrpc.Error{Code: jsonrpc.CodeInvalidParams, Message: fmt.Sprintf("%s is not a directory resource", params.URI)}
		}
		return &readDirectoryResult{skillResultBase: completeSkillResult(), Resources: directoryChildren}, nil
	}); err != nil {
		return err
	}
	return nil
}

func skillEntryFor(skill agent.Skill) skillEntry {
	content := skillMarkdown(skill)
	sum := sha256.Sum256([]byte(content))
	return skillEntry{
		URI:         skillFileURI,
		Frontmatter: skill.Frontmatter,
		Resources: []skillResource{{
			URI:    skillFileURI,
			Digest: "sha256:" + hex.EncodeToString(sum[:]),
			Size:   len(content),
		}},
	}
}

// skillResultBase carries the fields every skills result sets explicitly:
// resultType "complete", plus the CacheableResult ttlMs and cacheScope.
type skillResultBase struct {
	ResultType string `json:"resultType"`
	TTLMs      int    `json:"ttlMs"`
	CacheScope string `json:"cacheScope"`
}

func completeSkillResult() skillResultBase {
	return skillResultBase{ResultType: "complete", TTLMs: 300000, CacheScope: "public"}
}

type skillEntry struct {
	URI         string          `json:"uri"`
	Frontmatter map[string]any  `json:"frontmatter"`
	Resources   []skillResource `json:"resources"`
}

type skillResource struct {
	URI    string `json:"uri"`
	Digest string `json:"digest"`
	Size   int    `json:"size"`
}

type listSkillsParams struct {
	sdkmcp.ParamsBase
	Cursor string `json:"cursor,omitempty"`
}

type listSkillsResult struct {
	sdkmcp.ResultBase
	skillResultBase
	Skills []skillEntry `json:"skills"`
}

type getSkillParams struct {
	sdkmcp.ParamsBase
	URI string `json:"uri"`
}

type getSkillResult struct {
	sdkmcp.ResultBase
	skillResultBase
	Skill skillEntry `json:"skill"`
}

type readDirectoryParams struct {
	sdkmcp.ParamsBase
	URI    string `json:"uri"`
	Cursor string `json:"cursor,omitempty"`
}

type readDirectoryResult struct {
	sdkmcp.ResultBase
	skillResultBase
	Resources []*sdkmcp.Resource `json:"resources"`
}
