package model

import (
	"context"
	"github.com/stretchr/testify/require"
	"testing"
)

func TestChatOrganizationAndLiteralSearch(t *testing.T) {
	previous := DB
	DB = openAgentRunTestDB(t)
	t.Cleanup(func() { DB = previous })
	require.NoError(t, DB.AutoMigrate(&ChatSession{}, &ChatMessage{}))
	first := ChatSession{UserId: 1, Title: "Session", Model: "test"}
	other := ChatSession{UserId: 2, Title: "Session", Model: "test"}
	deleted := ChatSession{UserId: 1, Title: "Deleted 50%", Model: "test"}
	for _, session := range []*ChatSession{&first, &other, &deleted} {
		require.NoError(t, CreateChatSession(session))
		require.NoError(t, InsertChatMessage(&ChatMessage{SessionId: session.Id, Role: ChatRoleUser, Content: "50% discount"}))
	}
	require.NoError(t, DeleteChatSession(deleted.Id, 1))
	pinned, archived, project := true, true, "Research"
	require.NoError(t, UpdateChatOrganization(&first, &pinned, &archived, &project))
	stored, err := GetChatSessionById(first.Id, 1)
	require.NoError(t, err)
	require.True(t, stored.Pinned)
	require.True(t, stored.Archived)
	require.Equal(t, "Research", stored.Project)
	for _, term := range []string{"50%", "research", "SESSION"} {
		rows, err := SearchUserChatSessions(1, term)
		require.NoError(t, err)
		require.Len(t, rows, 1)
		require.Equal(t, first.Id, rows[0].Id)
	}
	rows, err := SearchUserChatSessions(1, "_")
	require.NoError(t, err)
	require.Empty(t, rows)
}

func TestEditBranchPreservesOriginal(t *testing.T) {
	previous := DB
	DB = openAgentRunTestDB(t)
	t.Cleanup(func() { DB = previous })
	require.NoError(t, DB.AutoMigrate(&ChatSession{}, &ChatMessage{}))
	session := ChatSession{UserId: 1, Title: "original", Model: "test", Pinned: true, Project: "test"}
	require.NoError(t, CreateChatSession(&session))
	prompt := ChatMessage{SessionId: session.Id, Role: ChatRoleUser, Content: "old prompt"}
	require.NoError(t, InsertChatMessage(&prompt))
	require.NoError(t, InsertChatMessage(&ChatMessage{SessionId: session.Id, Role: ChatRoleAssistant, Content: "old answer"}))
	require.NoError(t, InsertChatMessage(&ChatMessage{SessionId: session.Id, Role: ChatRoleUser, Content: "another question"}))
	branch, id, err := BranchChatSessionEdited(context.Background(), &session, prompt.Id, "edited", "new prompt")
	require.NoError(t, err)
	rows, err := GetSessionMessages(branch.Id)
	require.NoError(t, err)
	require.Len(t, rows, 1)
	require.Equal(t, id, rows[0].Id)
	require.Equal(t, "new prompt", rows[0].Content)
	require.False(t, branch.Pinned)
	require.Equal(t, "test", branch.Project)
	original, err := GetSessionMessages(session.Id)
	require.NoError(t, err)
	require.Len(t, original, 3)
	require.Equal(t, "old prompt", original[0].Content)
}
