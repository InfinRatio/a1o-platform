package model

import (
	"bytes"
	"context"
	"net/http"
	"os/exec"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/InfinRatio/norma-e/tool"
)

const knowledgeIndexBytes = 1 << 20
const knowledgeOfficeXMLBytes = 16 << 20

var knowledgeFormats = map[string]string{
	".txt":  "text/plain; charset=utf-8",
	".md":   "text/markdown; charset=utf-8",
	".csv":  "text/csv; charset=utf-8",
	".tsv":  "text/tab-separated-values; charset=utf-8",
	".pdf":  "application/pdf",
	".docx": "application/vnd.openxmlformats-officedocument.wordprocessingml.document",
	".xlsx": "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet",
	".pptx": "application/vnd.openxmlformats-officedocument.presentationml.presentation",
	".jpg":  "image/jpeg",
	".jpeg": "image/jpeg",
	".png":  "image/png",
	".gif":  "image/gif",
	".webp": "image/webp",
}

func KnowledgeExtensions() []string {
	extensions := make([]string, 0, len(knowledgeFormats))
	for extension := range knowledgeFormats {
		extensions = append(extensions, extension)
	}
	slices.Sort(extensions)
	return extensions
}

// ExtractKnowledgeText validates a supported document and extracts a bounded
// text projection. It does not store the file; callers must enforce upload and
// ownership limits first. Image and textless PDFs intentionally return empty
// text, letting the knowledge library retain their original bytes.
func ExtractKnowledgeText(ctx context.Context, extension string, body []byte) (string, error) {
	return knowledgeText(ctx, strings.ToLower(extension), body)
}

func knowledgeText(ctx context.Context, extension string, body []byte) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if len(body) == 0 {
		return "", ErrKnowledgeInvalidDocument
	}
	contentType, ok := knowledgeFormats[extension]
	if !ok {
		return "", ErrKnowledgeInvalidDocument
	}
	switch {
	case strings.HasPrefix(contentType, "image/"):
		if http.DetectContentType(body) != contentType {
			return "", ErrKnowledgeInvalidDocument
		}
		return "", nil
	case strings.HasPrefix(contentType, "text/"):
		if !utf8.Valid(body) || bytes.IndexByte(body, 0) >= 0 || len(bytes.TrimSpace(body)) == 0 {
			return "", ErrKnowledgeInvalidDocument
		}
		text := &knowledgeTextBuffer{}
		_, _ = text.Write(body)
		return text.String(), nil
	case extension == ".pdf":
		if !bytes.HasPrefix(body, []byte("%PDF-")) {
			return "", ErrKnowledgeInvalidDocument
		}
		return extractKnowledgePDF(ctx, body)
	default:
		return extractKnowledgeOffice(ctx, extension, body)
	}
}

type knowledgeTextBuffer struct{ bytes.Buffer }

func (text *knowledgeTextBuffer) Write(p []byte) (int, error) {
	n := min(max(0, knowledgeIndexBytes-text.Len()), len(p))
	_, _ = text.Buffer.Write(p[:n])
	return len(p), nil
}

func (text *knowledgeTextBuffer) String() string {
	return strings.ToValidUTF8(text.Buffer.String(), "")
}

func extractKnowledgePDF(ctx context.Context, body []byte) (string, error) {
	binary, err := exec.LookPath("pdftotext")
	if err != nil {
		return "", nil
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	command := exec.CommandContext(ctx, binary, "-enc", "UTF-8", "-", "-")
	command.Stdin = bytes.NewReader(body)
	text := &knowledgeTextBuffer{}
	command.Stdout = text
	if err := command.Run(); err != nil {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		return "", ErrKnowledgeInvalidDocument
	}
	return text.String(), nil
}

func extractKnowledgeOffice(ctx context.Context, extension string, body []byte) (string, error) {
	text, err := tool.ExtractOfficeText(ctx, extension, body, tool.OfficeTextOptions{
		MaxPartBytes: knowledgeOfficeXMLBytes,
		MaxXMLBytes:  knowledgeOfficeXMLBytes,
		MaxTextBytes: knowledgeIndexBytes,
	})
	if err != nil {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		return "", ErrKnowledgeInvalidDocument
	}
	return text, nil
}
