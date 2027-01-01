package controller

import (
	"errors"
	"io"
	"net/http"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/InfinRatio/norma-e/skill"
	"github.com/gin-gonic/gin"
)

const maxSkillMarkdownBytes = 64 << 10

var skillMarkdownName = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)

type skillMarkdownDraft struct {
	Name         string `json:"name"`
	Description  string `json:"description"`
	Instructions string `json:"instructions"`
}

func parseSkillMarkdown(markdown string) (skillMarkdownDraft, bool) {
	parsed, err := skill.ParseMarkdown(markdown)
	var draft skillMarkdownDraft
	if err != nil {
		return draft, false
	}
	// Only import editable name/description/instructions. Optional skill
	// metadata must not grant tools, connect MCP, or install dependencies.
	draft.Name = parsed.Name
	draft.Description = strings.TrimSpace(parsed.Description)
	draft.Instructions = parsed.Instructions
	return draft, len(draft.Name) <= 64 && skillMarkdownName.MatchString(draft.Name) &&
		draft.Description != "" && utf8.RuneCountInString(draft.Description) <= 1024 && draft.Instructions != ""
}

// PreviewSkillMarkdown parses a single SKILL.md into an editable draft.
func PreviewSkillMarkdown(c *gin.Context) {
	raw, err := io.ReadAll(http.MaxBytesReader(c.Writer, c.Request.Body, maxSkillMarkdownBytes))
	var oversized *http.MaxBytesError
	if errors.As(err, &oversized) {
		c.JSON(http.StatusRequestEntityTooLarge, gin.H{"success": false, "code": "skill_markdown_too_large", "message": "SKILL.md exceeds 64 KiB"})
		return
	}
	draft, valid := parseSkillMarkdown(string(raw))
	if err != nil || !valid {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "code": "skill_markdown_invalid", "message": "SKILL.md requires valid YAML frontmatter with name and description, followed by instructions"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": draft})
}
