package controller

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"
	"sync"

	"github.com/gin-gonic/gin"

	"github.com/InfinRatio/a1o-platform/agent"
	"github.com/InfinRatio/a1o-platform/common/config"
	"github.com/InfinRatio/a1o-platform/common/ctxkey"
	"github.com/InfinRatio/a1o-platform/common/logger"
	"github.com/InfinRatio/a1o-platform/model"
	"github.com/InfinRatio/a1o-platform/relay/billing"
)

// maxChatTextFileBytes caps inline text attachments; anything larger would
// blow the context budget on every turn.
const maxChatTextFileBytes = 256 << 10

// chatRunningSessions guards one in-flight turn per session per process.
var chatRunningSessions sync.Map

// chatError responds with the dashboard's success/message envelope.
func chatError(c *gin.Context, err error) {
	c.JSON(http.StatusOK, gin.H{"success": false, "message": err.Error()})
}

type chatSessionPayload struct {
	Title          string   `json:"title"`
	Model          string   `json:"model"`
	SystemPrompt   string   `json:"system_prompt"`
	Temperature    *float64 `json:"temperature"`
	TopP           *float64 `json:"top_p"`
	MaxTokens      int      `json:"max_tokens"`
	SandboxEnabled bool     `json:"sandbox_enabled"`
	ContextBudget  int      `json:"context_budget"`
	SkillIds       []int    `json:"skill_ids"`
	// AgentVersionId binds the session to an immutable agent version at
	// creation; 0 keeps a plain session. The binding never changes after.
	AgentVersionId int `json:"agent_version_id"`
	Organization   *struct {
		Pinned   *bool   `json:"pinned"`
		Archived *bool   `json:"archived"`
		Project  *string `json:"project"`
	} `json:"organization"`
}

// validateChatSession clamps session fields into safe ranges.
func validateChatSession(payload *chatSessionPayload) error {
	if strings.TrimSpace(payload.Model) == "" {
		return errors.New("模型不能为空")
	}
	if payload.MaxTokens < 0 || payload.MaxTokens > 16384 {
		// Assistant rows are TEXT columns; the cap keeps one leg inside it.
		return errors.New("max_tokens 须在 0-16384 之间")
	}
	if payload.Temperature != nil && (*payload.Temperature < 0 || *payload.Temperature > 2) {
		return errors.New("temperature 须在 0-2 之间")
	}
	if payload.TopP != nil && (*payload.TopP < 0 || *payload.TopP > 1) {
		return errors.New("top_p 须在 0-1 之间")
	}
	if payload.ContextBudget != 0 && (payload.ContextBudget < 1024 || payload.ContextBudget > 200000) {
		return errors.New("上下文预算须为 0 或 1024-200000")
	}
	if len(payload.Title) > 255 {
		payload.Title = payload.Title[:255]
	}
	return nil
}

func applyChatSessionPayload(session *model.ChatSession, payload *chatSessionPayload) error {
	if err := validateChatSession(payload); err != nil {
		return err
	}
	session.Title = payload.Title
	session.Model = payload.Model
	session.SystemPrompt = payload.SystemPrompt
	session.Temperature = payload.Temperature
	session.TopP = payload.TopP
	session.MaxTokens = payload.MaxTokens
	session.SandboxEnabled = payload.SandboxEnabled
	session.ContextBudget = payload.ContextBudget
	session.SkillIds = payload.SkillIds
	return nil
}

// GetChatSessions lists the caller's sessions, newest activity first.
func GetChatSessions(c *gin.Context) {
	query := strings.TrimSpace(c.Query("q"))
	if len(query) > 400 {
		chatError(c, errors.New("搜索词太长"))
		return
	}
	sessions, err := model.SearchUserChatSessions(c.GetInt(ctxkey.Id), query)
	if err != nil {
		chatError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": sessions})
}

// CreateChatSession starts a new conversation. When the payload pins an
// agent version, the server — never the client — resolves it, seeds the
// session with the frozen configuration, and stores the binding.
func CreateChatSession(c *gin.Context) {
	userId := c.GetInt(ctxkey.Id)
	var payload chatSessionPayload
	if err := c.ShouldBindJSON(&payload); err != nil {
		chatError(c, err)
		return
	}
	if payload.AgentVersionId > 0 {
		_, _, spec, err := model.ResolveAgentVersionForRun(userId, payload.AgentVersionId, model.AgentModeChat)
		if err != nil {
			chatError(c, err)
			return
		}
		// The agent's frozen values are defaults: the payload may still
		// override the model and sampling, while skills and sandbox come
		// from the version (the run re-checks their scope anyway).
		if strings.TrimSpace(payload.Model) == "" {
			payload.Model = spec.Model
		}
		if payload.Temperature == nil {
			payload.Temperature = spec.Temperature
		}
		if payload.TopP == nil {
			payload.TopP = spec.TopP
		}
		if payload.MaxTokens == 0 {
			payload.MaxTokens = spec.MaxTokens
		}
		payload.SkillIds = spec.SkillIds
		payload.SandboxEnabled = spec.SandboxEnabled
	}
	session := &model.ChatSession{UserId: userId}
	if err := applyChatSessionPayload(session, &payload); err != nil {
		chatError(c, err)
		return
	}
	session.AgentVersionId = payload.AgentVersionId
	if session.Title == "" {
		session.Title = "新会话"
	}
	if err := model.CreateChatSession(session); err != nil {
		chatError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": session})
}

// GetChatSession loads one owned session.
func GetChatSession(c *gin.Context) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil {
		chatError(c, errors.New("无效的会话 ID"))
		return
	}
	userID := c.GetInt(ctxkey.Id)
	session, err := model.GetChatSessionById(id, userID)
	if err != nil {
		chatError(c, err)
		return
	}
	view := struct {
		*model.ChatSession
		AgentSkillIds *[]int `json:"agent_skill_ids,omitempty"`
	}{ChatSession: session}
	if session.AgentVersionId > 0 {
		if _, _, spec, err := model.ResolveAgentVersionForRun(userID, session.AgentVersionId, model.AgentModeChat); err == nil {
			view.AgentSkillIds = &spec.SkillIds
		}
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": view})
}

// UpdateChatSession rewrites the session configuration.
func UpdateChatSession(c *gin.Context) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil {
		chatError(c, errors.New("无效的会话 ID"))
		return
	}
	session, err := model.GetChatSessionById(id, c.GetInt(ctxkey.Id))
	if err != nil {
		chatError(c, err)
		return
	}
	var payload chatSessionPayload
	if err := c.ShouldBindJSON(&payload); err != nil {
		chatError(c, err)
		return
	}
	if payload.Organization != nil {
		o := payload.Organization
		if o.Project != nil {
			project := strings.TrimSpace(*o.Project)
			if len(project) > 255 {
				chatError(c, errors.New("项目名称太长"))
				return
			}
			o.Project = &project
		}
		if err := model.UpdateChatOrganization(session, o.Pinned, o.Archived, o.Project); err != nil {
			chatError(c, err)
			return
		}
		session, err = model.GetChatSessionById(id, c.GetInt(ctxkey.Id))
		if err != nil {
			chatError(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"success": true, "data": session})
		return
	}
	if err := applyChatSessionPayload(session, &payload); err != nil {
		chatError(c, err)
		return
	}
	if err := model.UpdateChatSession(session); err != nil {
		chatError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": session})
}

// DeleteChatSession removes the session and its messages.
func DeleteChatSession(c *gin.Context) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil {
		chatError(c, errors.New("无效的会话 ID"))
		return
	}
	if err := model.DeleteChatSession(id, c.GetInt(ctxkey.Id)); err != nil {
		chatError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true})
}

// GetChatSessionMessages returns the stored history, oldest first.
func GetChatSessionMessages(c *gin.Context) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil {
		chatError(c, errors.New("无效的会话 ID"))
		return
	}
	session, err := model.GetChatSessionById(id, c.GetInt(ctxkey.Id))
	if err != nil {
		chatError(c, err)
		return
	}
	messages, err := model.GetSessionMessages(session.Id)
	if err != nil {
		chatError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": messages})
}

// BranchChatTurn starts a new conversation at the last user message.
func BranchChatTurn(c *gin.Context) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "code": "retry_unavailable"})
		return
	}
	if _, busy := chatRunningSessions.LoadOrStore(id, true); busy {
		c.JSON(http.StatusConflict, gin.H{"success": false, "code": "chat_busy"})
		return
	}
	defer chatRunningSessions.Delete(id)
	var input struct {
		MessageID int     `json:"message_id"`
		Title     string  `json:"title"`
		Content   *string `json:"content"`
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 256<<10)
	if c.ShouldBindJSON(&input) != nil || input.MessageID <= 0 || input.Title == "" || len(input.Title) > 255 {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "code": "retry_unavailable"})
		return
	}
	session, err := model.GetChatSessionById(id, c.GetInt(ctxkey.Id))
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"success": false, "code": "retry_unavailable"})
		return
	}
	var branch *model.ChatSession
	var copiedMessageID int
	if input.Content != nil {
		content := strings.TrimSpace(*input.Content)
		if content == "" || len(content) > 128<<10 {
			c.JSON(http.StatusBadRequest, gin.H{"success": false, "code": "retry_unavailable"})
			return
		}
		branch, copiedMessageID, err = model.BranchChatSessionEdited(c.Request.Context(), session, input.MessageID, input.Title, content)
	} else {
		branch, copiedMessageID, err = model.BranchChatSession(c.Request.Context(), session, input.MessageID, input.Title)
	}
	if err != nil {
		if errors.Is(err, model.ErrChatBranchUnavailable) {
			c.JSON(http.StatusConflict, gin.H{"success": false, "code": "retry_unavailable"})
		} else {
			c.JSON(http.StatusInternalServerError, gin.H{"success": false})
		}
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": gin.H{"session": branch, "message_id": copiedMessageID}})
}

// RunChatTurn persists the user message, records the run, then streams the
// turn as versioned agent run events over SSE.
func RunChatTurn(c *gin.Context) {
	userId := c.GetInt(ctxkey.Id)
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil {
		chatError(c, errors.New("无效的会话 ID"))
		return
	}
	session, err := model.GetChatSessionById(id, userId)
	if err != nil {
		chatError(c, err)
		return
	}
	if _, busy := chatRunningSessions.LoadOrStore(session.Id, true); busy {
		c.JSON(http.StatusConflict, gin.H{"success": false, "code": "chat_busy", "message": "该会话正在回复中"})
		return
	}
	defer chatRunningSessions.Delete(session.Id)

	var request struct {
		Content        string `json:"content"`
		FileIds        []int  `json:"file_ids"`
		RetryMessageID int    `json:"retry_message_id"`
		SkillIds       []int  `json:"skill_ids"`
	}
	if err := c.ShouldBindJSON(&request); err != nil {
		chatError(c, err)
		return
	}
	if request.RetryMessageID > 0 {
		last, err := model.GetLatestChatMessage(session.Id)
		if err != nil || last.Id != request.RetryMessageID || last.Role != model.ChatRoleUser ||
			request.Content != "" || len(request.FileIds) > 0 {
			c.JSON(http.StatusConflict, gin.H{"success": false, "code": "retry_unavailable", "message": "无法重新生成此消息"})
			return
		}
		request.Content = last.Content
	} else if strings.TrimSpace(request.Content) == "" && len(request.FileIds) == 0 {
		chatError(c, errors.New("消息内容不能为空"))
		return
	}

	var knowledge []model.KnowledgeMatch
	if session.KnowledgeLibraryId != 0 {
		knowledge, err = model.SearchKnowledge(c.Request.Context(), userId, session.KnowledgeLibraryId, request.Content)
		if err != nil {
			chatError(c, fmt.Errorf("检索资料库失败: %w", err))
			return
		}
	}

	if request.RetryMessageID <= 0 {
		var parts []model.ChatMessagePart
		for _, fileID := range request.FileIds {
			file, err := model.GetChatFileById(fileID, userId)
			if err != nil {
				chatError(c, err)
				return
			}
			kind := "text"
			if file.Kind == model.ChatFileKindImage {
				kind = "image_url"
			}
			parts = append(parts, model.ChatMessagePart{Type: kind, FileID: file.Id})
		}
		userMessage := &model.ChatMessage{
			SessionId: session.Id,
			Role:      model.ChatRoleUser,
			Content:   request.Content,
		}
		if len(parts) > 0 {
			raw, _ := json.Marshal(parts)
			encoded := string(raw)
			userMessage.Parts = &encoded
		}
		if err := model.InsertChatMessage(userMessage); err != nil {
			chatError(c, err)
			return
		}
		if session.Title == "" || session.Title == "新会话" {
			session.Title = truncateChatTitle(request.Content)
			_ = model.UpdateChatSession(session)
		}
	}

	skills, err := sessionSkills(session, userId, request.SkillIds)
	if err != nil {
		chatError(c, err)
		return
	}
	// A turn is a new run, so it re-resolves the pinned agent version:
	// archived definitions block it, other users' private ones never resolve,
	// and the skill/sandbox scope re-checks current grants.
	var agentSpec *model.AgentVersionSpec
	var referenceFiles []*model.ChatFile
	if session.AgentVersionId > 0 {
		_, _, agentSpec, err = model.ResolveAgentVersionForRun(userId, session.AgentVersionId, model.AgentModeChat)
		if err != nil {
			chatError(c, err)
			return
		}
		skills = filterSkillsInAgentScope(skills, agentSpec)
		if !agentSpec.SandboxEnabled {
			session.SandboxEnabled = false
		}
		if len(agentSpec.FileIds) > 0 {
			filesById, err := model.GetChatFilesByIds(agentSpec.FileIds)
			if err != nil {
				chatError(c, fmt.Errorf("加载参考文件失败: %w", err))
				return
			}
			for _, id := range agentSpec.FileIds {
				if file := filesById[id]; file != nil {
					referenceFiles = append(referenceFiles, file)
				}
			}
		}
	}
	token, err := model.EnsureChatToken(userId)
	if err != nil {
		chatError(c, fmt.Errorf("计费令牌不可用: %w", err))
		return
	}
	history, err := model.GetSessionMessagesAfter(session.Id, session.CompactedThrough)
	if err != nil {
		chatError(c, err)
		return
	}
	run := &model.AgentRun{UserId: userId, SessionId: session.Id, Kind: "chat",
		Status: model.RunStatusQueued, Model: session.Model,
		AgentVersionId: session.AgentVersionId}
	if err := model.CreateAgentRun(run); err != nil {
		chatError(c, fmt.Errorf("记录运行失败: %w", err))
		return
	}

	flusher, ok := c.Writer.(http.Flusher)
	if !ok {
		chatError(c, errors.New("当前连接不支持流式响应"))
		return
	}
	c.Header("Content-Type", "text/event-stream")
	c.Header("Cache-Control", "no-cache")
	c.Header("Connection", "keep-alive")
	c.Header("X-Accel-Buffering", "no")
	c.Header("X-A1O-Run-Id", strconv.Itoa(run.Id))
	c.Status(http.StatusOK)
	flusher.Flush()

	ctx, cancel := context.WithCancel(c.Request.Context())
	defer cancel()
	emit := func(event agent.EventEnvelope) error {
		if _, err := c.Writer.Write(agent.EncodeEvent(event)); err != nil {
			cancel()
			return err
		}
		flusher.Flush()
		return nil
	}
	turn := agent.ChatTurnRequest{
		Run:            run,
		Session:        session,
		History:        history,
		Skills:         skills,
		AgentSpec:      agentSpec,
		ReferenceFiles: referenceFiles,
		Knowledge:      knowledge,
		Executor:       &agent.ModelExecutor{UserID: userId, TokenID: token.Id, TokenName: token.Name},
		ContextBudget:  session.ContextBudget,
	}
	runErr := agent.Default().RunChat(ctx, emit, turn)
	if errors.Is(runErr, context.Canceled) || errors.Is(runErr, context.DeadlineExceeded) {
		if err := model.UpdateAgentRunStatus(run.Id, model.RunStatusCancelled, ""); err != nil {
			logger.SysError("failed to mark chat run cancelled: " + err.Error())
		}
	}
}

func GetChatTurnSettlement(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	userID := c.GetInt(ctxkey.Id)
	sessionID, sessionErr := strconv.Atoi(c.Param("id"))
	runID, runErr := strconv.Atoi(c.Param("runId"))
	if sessionErr != nil || runErr != nil || sessionID <= 0 || runID <= 0 {
		c.Status(http.StatusNotFound)
		return
	}
	run, err := model.GetAgentRun(runID, userID)
	if err != nil || run.Kind != "chat" || run.SessionId != sessionID {
		c.Status(http.StatusNotFound)
		return
	}
	if !studioRunTerminal(run.Status) {
		c.Status(http.StatusAccepted)
		return
	}
	invocations, err := model.GetRunInvocations(runID)
	if err != nil {
		c.Status(http.StatusInternalServerError)
		return
	}
	var summary struct {
		Quota            int64  `json:"quota"`
		PromptTokens     int64  `json:"prompt_tokens"`
		CompletionTokens int64  `json:"completion_tokens"`
		UsageState       string `json:"usage_state"`
		ChargeBasis      string `json:"charge_basis"`
		Interrupted      bool   `json:"interrupted"`
	}
	var settled, reported, partial int
	for _, invocation := range invocations {
		if invocation.Status == model.InvocationStatusPending {
			c.Status(http.StatusServiceUnavailable)
			return
		}
		if invocation.Usage == nil {
			continue
		}
		var charge billing.Settlement
		if err := json.Unmarshal([]byte(*invocation.Usage), &charge); err != nil {
			c.Status(http.StatusInternalServerError)
			return
		}
		if charge.ChargeBasis == "" {
			continue
		}
		settled++
		summary.Quota += charge.Quota
		summary.PromptTokens += charge.Input
		summary.CompletionTokens += charge.Output
		summary.Interrupted = summary.Interrupted || charge.Interrupted
		switch charge.UsageState {
		case "reported":
			reported++
		case "partial":
			partial++
		}
		if charge.ChargeBasis == "reservation" {
			summary.ChargeBasis = "reservation"
		}
	}
	if settled == 0 {
		c.Status(http.StatusNoContent)
		return
	}
	switch {
	case reported == settled:
		summary.UsageState = "reported"
	case reported+partial > 0:
		summary.UsageState = "partial"
	default:
		summary.UsageState = "missing"
	}
	if summary.ChargeBasis == "" {
		summary.ChargeBasis = "usage"
	}
	c.JSON(http.StatusOK, summary)
}

// filterSkillsInAgentScope narrows the session's selected skills to the
// intersection with the pinned agent version's declared set: the agent may
// only ever grant skills it binds, and revoking a skill takes effect on the
// next run.
func filterSkillsInAgentScope(skills []*model.ChatSkill, spec *model.AgentVersionSpec) []*model.ChatSkill {
	if spec == nil {
		return skills
	}
	if len(spec.SkillIds) == 0 {
		return nil
	}
	allowed := make(map[int]bool, len(spec.SkillIds))
	for _, id := range spec.SkillIds {
		allowed[id] = true
	}
	scoped := make([]*model.ChatSkill, 0, len(skills))
	for _, skill := range skills {
		if allowed[skill.Id] {
			scoped = append(scoped, skill)
		}
	}
	return scoped
}

// truncateChatTitle derives a session title from the first user message.
func truncateChatTitle(content string) string {
	content = strings.TrimSpace(strings.ReplaceAll(content, "\n", " "))
	runes := []rune(content)
	if len(runes) > 50 {
		return string(runes[:50])
	}
	if content == "" {
		return "新会话"
	}
	return content
}

func sessionSkills(session *model.ChatSession, userId int, ids []int) ([]*model.ChatSkill, error) {
	if ids == nil {
		ids = session.SkillIds
	}
	if len(ids) == 0 {
		return nil, nil
	}
	skills, err := model.ListEnabledSkills(userId)
	if err != nil {
		return nil, err
	}
	selected := map[int]bool{}
	for _, id := range ids {
		selected[id] = true
	}
	var matched []*model.ChatSkill
	for _, skill := range skills {
		if selected[skill.Id] {
			matched = append(matched, skill)
		}
	}
	return matched, nil
}

// GetChatFiles lists the caller's uploaded files.
func GetChatFiles(c *gin.Context) {
	files, err := model.GetUserChatFilesPage(c.GetInt(ctxkey.Id), studioListPage(c, "offset"))
	if err != nil {
		chatError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": files})
}

func chatUploadError(c *gin.Context, code string, bytes int64) {
	message := map[string]string{
		"file_required":           "请选择要上传的文件",
		"upload_read_failed":      "无法读取上传的文件，请重新选择",
		"upload_save_failed":      "文件保存失败，请稍后重试",
		"document_extract_failed": "无法提取可读文档文字（扫描件需要先 OCR）",
	}[code]
	result := gin.H{"success": false, "code": code, "message": message}
	if bytes > 0 {
		limit := fmt.Sprintf("%.4g KiB", float64(bytes)/1024)
		if bytes >= 1<<20 {
			limit = fmt.Sprintf("%.4g MiB", float64(bytes)/(1<<20))
		}
		if bytes < 1024 {
			limit = fmt.Sprintf("%d B", bytes)
		}
		result["limit"] = limit
		result["message"] = "文件大小不能超过 " + limit
	}
	c.JSON(http.StatusOK, result)
}

// UploadChatFile accepts one multipart attachment under "file".
func UploadChatFile(c *gin.Context) {
	userId := c.GetInt(ctxkey.Id)
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, config.ChatMaxFileBytes+(64<<10))
	fileHeader, err := c.FormFile("file")
	if err != nil {
		var limit *http.MaxBytesError
		if errors.As(err, &limit) {
			chatUploadError(c, "file_too_large", config.ChatMaxFileBytes)
		} else if errors.Is(err, http.ErrMissingFile) {
			chatUploadError(c, "file_required", 0)
		} else {
			chatUploadError(c, "upload_read_failed", 0)
		}
		return
	}
	if fileHeader.Size > config.ChatMaxFileBytes {
		chatUploadError(c, "file_too_large", config.ChatMaxFileBytes)
		return
	}
	file, err := fileHeader.Open()
	if err != nil {
		chatUploadError(c, "upload_read_failed", 0)
		return
	}
	defer file.Close()
	payload, err := io.ReadAll(file)
	if err != nil {
		chatUploadError(c, "upload_read_failed", 0)
		return
	}
	kind := model.ChatFileKindText
	name := fileHeader.Filename
	contentType := http.DetectContentType(payload)
	extension := strings.ToLower(filepath.Ext(name))
	if strings.HasPrefix(contentType, "image/") {
		kind = model.ChatFileKindImage
	} else if extension == ".pdf" || extension == ".docx" || extension == ".xlsx" || extension == ".pptx" {
		// Chat's text attachments are inlined on every model leg. Store a
		// clearly named extracted-text file rather than accidentally sending
		// raw binary or misleading users about native document support.
		extracted, extractErr := model.ExtractKnowledgeText(c.Request.Context(), extension, payload)
		if extractErr != nil || strings.TrimSpace(extracted) == "" {
			chatUploadError(c, "document_extract_failed", 0)
			return
		}
		payload = []byte(extracted)
		name = filepath.Base(name) + ".txt"
	}
	if kind == model.ChatFileKindText && int64(len(payload)) > maxChatTextFileBytes {
		chatUploadError(c, "text_file_too_large", maxChatTextFileBytes)
		return
	}
	stored, err := model.SaveChatFilePayload(userId, kind, name, payload)
	if err != nil {
		chatUploadError(c, "upload_save_failed", 0)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": stored})
}

// DeleteChatFile removes one owned file.
func DeleteChatFile(c *gin.Context) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil {
		chatError(c, errors.New("无效的文件 ID"))
		return
	}
	if err := model.DeleteChatFile(id, c.GetInt(ctxkey.Id)); err != nil {
		chatError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true})
}

// GetChatBootstrap exposes runtime limits for the chat UI.
func GetChatBootstrap(c *gin.Context) {
	engine := agent.Default()
	c.JSON(http.StatusOK, gin.H{"success": true, "data": gin.H{
		"sandbox_available":   engine.Sandbox.Available(),
		"sandbox_enabled":     config.ChatSandboxEnabled,
		"budget":              config.ChatContextBudgetTokens,
		"max_tool_iterations": config.ChatMaxToolIterations,
		"max_file_bytes":      config.ChatMaxFileBytes,
		"max_text_file_bytes": maxChatTextFileBytes,
	}})
}

// ---- Skills ----

type chatSkillPayload struct {
	Name         string   `json:"name"`
	Description  string   `json:"description"`
	Instructions string   `json:"instructions"`
	Tools        []string `json:"tools"`
	Enabled      *bool    `json:"enabled"`
}

func applyChatSkillPayload(skill *model.ChatSkill, payload *chatSkillPayload) error {
	name := strings.TrimSpace(payload.Name)
	if name == "" {
		return errors.New("Skill 名称不能为空")
	}
	if len(name) > 255 {
		name = name[:255]
	}
	skill.Name = name
	skill.Description = payload.Description
	skill.Instructions = payload.Instructions
	if payload.Enabled != nil {
		skill.Enabled = *payload.Enabled
	}
	return skill.SetToolList(payload.Tools)
}

// chatSkillViews projects skills for the API with their stored JSON columns
// decoded; the result is never nil so empty lists serialize as [].
func chatSkillViews(skills []*model.ChatSkill) []model.ChatSkillView {
	views := make([]model.ChatSkillView, 0, len(skills))
	for _, skill := range skills {
		views = append(views, skill.View())
	}
	return views
}

// chatMCPServerViews projects MCP servers for the API with their stored JSON
// columns decoded; the result is never nil so empty lists serialize as [].
func chatMCPServerViews(servers []*model.ChatMCPServer) []model.ChatMCPServerView {
	views := make([]model.ChatMCPServerView, 0, len(servers))
	for _, server := range servers {
		views = append(views, server.View())
	}
	return views
}

// GetChatSkills lists global and personal skills for the caller.
func GetChatSkills(c *gin.Context) {
	skills, err := model.ListAvailableSkills(c.GetInt(ctxkey.Id))
	if err != nil {
		chatError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": chatSkillViews(skills)})
}

// CreateChatSkill creates a personal skill.
func CreateChatSkill(c *gin.Context) {
	var payload chatSkillPayload
	if err := c.ShouldBindJSON(&payload); err != nil {
		chatError(c, err)
		return
	}
	skill := &model.ChatSkill{OwnerId: c.GetInt(ctxkey.Id), Enabled: true}
	if err := applyChatSkillPayload(skill, &payload); err != nil {
		chatError(c, err)
		return
	}
	if err := model.UpsertChatSkill(skill); err != nil {
		chatError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": skill.View()})
}

// UpdateChatSkill rewrites one personal skill.
func UpdateChatSkill(c *gin.Context) {
	userId := c.GetInt(ctxkey.Id)
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil {
		chatError(c, errors.New("无效的 Skill ID"))
		return
	}
	skill, err := model.GetSkillForOwner(id, userId)
	if err != nil {
		chatError(c, err)
		return
	}
	var payload chatSkillPayload
	if err := c.ShouldBindJSON(&payload); err != nil {
		chatError(c, err)
		return
	}
	if err := applyChatSkillPayload(skill, &payload); err != nil {
		chatError(c, err)
		return
	}
	if err := model.UpsertChatSkill(skill); err != nil {
		chatError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": skill.View()})
}

// DeleteChatSkill removes one personal skill.
func DeleteChatSkill(c *gin.Context) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil {
		chatError(c, errors.New("无效的 Skill ID"))
		return
	}
	if err := model.DeleteChatSkill(id, c.GetInt(ctxkey.Id)); err != nil {
		chatError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true})
}

// GetGlobalChatSkills lists administrator-managed skills.
func GetGlobalChatSkills(c *gin.Context) {
	skills, err := model.ListAvailableSkills(model.ChatSkillOwnerGlobal)
	if err != nil {
		chatError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": chatSkillViews(skills)})
}

// CreateGlobalChatSkill creates a global skill.
func CreateGlobalChatSkill(c *gin.Context) {
	var payload chatSkillPayload
	if err := c.ShouldBindJSON(&payload); err != nil {
		chatError(c, err)
		return
	}
	skill := &model.ChatSkill{OwnerId: model.ChatSkillOwnerGlobal, Enabled: true}
	if err := applyChatSkillPayload(skill, &payload); err != nil {
		chatError(c, err)
		return
	}
	if err := model.UpsertChatSkill(skill); err != nil {
		chatError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": skill.View()})
}

// UpdateGlobalChatSkill rewrites one global skill.
func UpdateGlobalChatSkill(c *gin.Context) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil {
		chatError(c, errors.New("无效的 Skill ID"))
		return
	}
	skill, err := model.GetSkillForOwner(id, model.ChatSkillOwnerGlobal)
	if err != nil {
		chatError(c, err)
		return
	}
	var payload chatSkillPayload
	if err := c.ShouldBindJSON(&payload); err != nil {
		chatError(c, err)
		return
	}
	if err := applyChatSkillPayload(skill, &payload); err != nil {
		chatError(c, err)
		return
	}
	if err := model.UpsertChatSkill(skill); err != nil {
		chatError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": skill.View()})
}

// DeleteGlobalChatSkill removes one global skill.
func DeleteGlobalChatSkill(c *gin.Context) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil {
		chatError(c, errors.New("无效的 Skill ID"))
		return
	}
	if err := model.DeleteChatSkill(id, model.ChatSkillOwnerGlobal); err != nil {
		chatError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true})
}

// ---- MCP servers ----

type chatMCPPayload struct {
	Name      string            `json:"name"`
	Transport string            `json:"transport"`
	Command   string            `json:"command"`
	Args      []string          `json:"args"`
	Env       map[string]string `json:"env"`
	URL       string            `json:"url"`
	Headers   map[string]string `json:"headers"`
	Enabled   bool              `json:"enabled"`
}

// encodeChatJSON marshals optional JSON columns; nil maps to a nil pointer.
func encodeChatJSON(value any) (*string, error) {
	if value == nil {
		return nil, nil
	}
	raw, err := json.Marshal(value)
	if err != nil {
		return nil, err
	}
	encoded := string(raw)
	return &encoded, nil
}

func applyChatMCPPayload(server *model.ChatMCPServer, payload *chatMCPPayload, allowStdio bool) error {
	name := strings.TrimSpace(payload.Name)
	if name == "" {
		return errors.New("MCP 服务器名称不能为空")
	}
	server.Name = name
	server.Transport = payload.Transport
	server.Enabled = payload.Enabled
	switch payload.Transport {
	case model.ChatMCPServerHTTP:
		if strings.TrimSpace(payload.URL) == "" {
			return errors.New("HTTP MCP 服务器必须填写 URL")
		}
		server.URL = strings.TrimSpace(payload.URL)
		server.Command = ""
		server.Args, server.Env = nil, nil
	case model.ChatMCPServerStdio:
		if !allowStdio {
			return errors.New("个人配置仅支持 HTTP 传输")
		}
		if strings.TrimSpace(payload.Command) == "" {
			return errors.New("stdio MCP 服务器必须填写命令")
		}
		server.Command = strings.TrimSpace(payload.Command)
		server.URL = ""
		args, err := encodeChatJSON(payload.Args)
		if err != nil {
			return err
		}
		env, err := encodeChatJSON(payload.Env)
		if err != nil {
			return err
		}
		server.Args, server.Env = args, env
	default:
		return fmt.Errorf("未知传输类型 %q", payload.Transport)
	}
	headers, err := encodeChatJSON(payload.Headers)
	if err != nil {
		return err
	}
	server.Headers = headers
	return nil
}

// GetChatMCPServers lists the global MCP servers (administrator view).
func GetChatMCPServers(c *gin.Context) {
	servers, err := model.ListMCPServers(model.ChatSkillOwnerGlobal)
	if err != nil {
		chatError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": chatMCPServerViews(servers)})
}

// CreateChatMCPServer creates a global MCP server.
func CreateChatMCPServer(c *gin.Context) {
	var payload chatMCPPayload
	if err := c.ShouldBindJSON(&payload); err != nil {
		chatError(c, err)
		return
	}
	server := &model.ChatMCPServer{OwnerId: model.ChatSkillOwnerGlobal, Enabled: true}
	if err := applyChatMCPPayload(server, &payload, true); err != nil {
		chatError(c, err)
		return
	}
	if err := model.UpsertChatMCPServer(server); err != nil {
		chatError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": server.View()})
}

// UpdateChatMCPServer rewrites one global MCP server.
func UpdateChatMCPServer(c *gin.Context) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil {
		chatError(c, errors.New("无效的 MCP 服务器 ID"))
		return
	}
	server, err := model.GetMCPServerForOwner(id, model.ChatSkillOwnerGlobal)
	if err != nil {
		chatError(c, err)
		return
	}
	var payload chatMCPPayload
	if err := c.ShouldBindJSON(&payload); err != nil {
		chatError(c, err)
		return
	}
	if err := applyChatMCPPayload(server, &payload, true); err != nil {
		chatError(c, err)
		return
	}
	if err := model.UpsertChatMCPServer(server); err != nil {
		chatError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": server.View()})
}

// DeleteChatMCPServer removes one global MCP server.
func DeleteChatMCPServer(c *gin.Context) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil {
		chatError(c, errors.New("无效的 MCP 服务器 ID"))
		return
	}
	if err := model.DeleteChatMCPServer(id, model.ChatSkillOwnerGlobal); err != nil {
		chatError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true})
}

// GetChatUserMCPServers lists the caller's own HTTP MCP servers.
func GetChatUserMCPServers(c *gin.Context) {
	userId := c.GetInt(ctxkey.Id)
	servers, err := model.ListMCPServers(userId)
	if err != nil {
		chatError(c, err)
		return
	}
	var owned []*model.ChatMCPServer
	for _, server := range servers {
		if server.OwnerId == userId {
			owned = append(owned, server)
		}
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": chatMCPServerViews(owned)})
}

// CreateChatUserMCPServer creates a personal HTTP MCP server.
func CreateChatUserMCPServer(c *gin.Context) {
	var payload chatMCPPayload
	if err := c.ShouldBindJSON(&payload); err != nil {
		chatError(c, err)
		return
	}
	server := &model.ChatMCPServer{OwnerId: c.GetInt(ctxkey.Id), Enabled: true}
	if err := applyChatMCPPayload(server, &payload, false); err != nil {
		chatError(c, err)
		return
	}
	if err := model.UpsertChatMCPServer(server); err != nil {
		chatError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": server.View()})
}

// UpdateChatUserMCPServer rewrites one personal HTTP MCP server.
func UpdateChatUserMCPServer(c *gin.Context) {
	userId := c.GetInt(ctxkey.Id)
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil {
		chatError(c, errors.New("无效的 MCP 服务器 ID"))
		return
	}
	server, err := model.GetMCPServerForOwner(id, userId)
	if err != nil {
		chatError(c, err)
		return
	}
	var payload chatMCPPayload
	if err := c.ShouldBindJSON(&payload); err != nil {
		chatError(c, err)
		return
	}
	if err := applyChatMCPPayload(server, &payload, false); err != nil {
		chatError(c, err)
		return
	}
	if err := model.UpsertChatMCPServer(server); err != nil {
		chatError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": server.View()})
}

// DeleteChatUserMCPServer removes one personal MCP server.
func DeleteChatUserMCPServer(c *gin.Context) {
	userId := c.GetInt(ctxkey.Id)
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil {
		chatError(c, errors.New("无效的 MCP 服务器 ID"))
		return
	}
	if err := model.DeleteChatMCPServer(id, userId); err != nil {
		chatError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true})
}
