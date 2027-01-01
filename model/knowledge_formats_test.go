package model

import (
	"archive/zip"
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func officeDocument(t *testing.T, part string, xml string) []byte {
	t.Helper()
	var body bytes.Buffer
	archive := zip.NewWriter(&body)
	entry, err := archive.Create(part)
	require.NoError(t, err)
	_, err = entry.Write([]byte(xml))
	require.NoError(t, err)
	require.NoError(t, archive.Close())
	return body.Bytes()
}

func TestExtractKnowledgeTextPreservesHostLimits(t *testing.T) {
	ctx := context.Background()
	body := officeDocument(t, "word/document.xml", "<document><p><t>"+strings.Repeat("x", knowledgeIndexBytes+100)+"</t></p></document>")
	text, err := ExtractKnowledgeText(ctx, ".DOCX", body)
	require.NoError(t, err)
	require.Len(t, text, knowledgeIndexBytes)

	body = officeDocument(t, "word/document.xml", "<document><p><t>"+strings.Repeat("x", knowledgeOfficeXMLBytes+1)+"</t></p></document>")
	_, err = ExtractKnowledgeText(ctx, ".docx", body)
	require.ErrorIs(t, err, ErrKnowledgeInvalidDocument)

	body = officeDocument(t, "word/document.xml", "<document><p><t>truncated</t></document>")
	_, err = ExtractKnowledgeText(ctx, ".docx", body)
	require.ErrorIs(t, err, ErrKnowledgeInvalidDocument)

	_, err = ExtractKnowledgeText(ctx, ".zip", body)
	require.ErrorIs(t, err, ErrKnowledgeInvalidDocument)

	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	_, err = ExtractKnowledgeText(cancelled, ".docx", body)
	require.ErrorIs(t, err, context.Canceled)
}
