package sqlite

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"idios/internal/domain"
)

const (
	maxAIAgentMemories = 500
	maxAIAgentMemoryRunes = 4000
	maxAIConversationsPerAgent = 50
	maxAIMessagesPerConversation = 80
	maxAIMessageRunes = 12000
	maxAIConversationRunes = 120000
	maxAIConversationTitleRunes = 72
)

type AIAgentMemory struct {
	ID string `json:"id"`
	AgentID string `json:"agent_id"`
	Content string `json:"content"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

type AIConversationMessage struct {
	ID string `json:"id"`
	Role string `json:"role"`
	Content string `json:"content"`
	CreatedAt time.Time `json:"created_at"`
}

type AIConversation struct {
	ID string `json:"id"`
	AgentID string `json:"agent_id"`
	Title string `json:"title"`
	Scope string `json:"scope"`
	Messages []AIConversationMessage `json:"messages"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

func aiAgentMemoryFrom(row Row) AIAgentMemory {
	return AIAgentMemory{
		ID: str(row, "id"),
		AgentID: str(row, "agent_id"),
		Content: str(row, "content"),
		CreatedAt: parseTime(row["created_at"]),
		UpdatedAt: parseTime(row["updated_at"]),
	}
}

func (s *Store) ListAIAgentMemories(ctx context.Context, agentID string) ([]AIAgentMemory, error) {
	query := `SELECT id,agent_id,content,created_at,updated_at FROM ai_agent_memories`
	args := []any{}
	if strings.TrimSpace(agentID) != "" {
		query += ` WHERE agent_id=?`
		args = append(args, strings.TrimSpace(agentID))
	}
	query += ` ORDER BY created_at ASC,id ASC`
	rows, err := s.p().all(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("list AI agent memories: %w", err)
	}
	return collect(rows, aiAgentMemoryFrom), nil
}

func (s *Store) CreateAIAgentMemory(ctx context.Context, item AIAgentMemory) (AIAgentMemory, error) {
	item.ID = strings.TrimSpace(item.ID)
	item.AgentID = strings.TrimSpace(item.AgentID)
	item.Content = strings.TrimSpace(item.Content)
	if item.ID == "" || item.AgentID == "" || item.Content == "" {
		return AIAgentMemory{}, fmt.Errorf("%w: agent, ID and non-empty memory content are required", domain.ErrInvalid)
	}
	if utf8.RuneCountInString(item.Content) > maxAIAgentMemoryRunes {
		return AIAgentMemory{}, fmt.Errorf("%w: memory note exceeds %d characters", domain.ErrInvalid, maxAIAgentMemoryRunes)
	}
	if item.CreatedAt.IsZero() {
		item.CreatedAt = domain.Now()
	}
	if item.UpdatedAt.IsZero() {
		item.UpdatedAt = item.CreatedAt
	}
	err := s.run(ctx, func(p provider) error {
		var count int
		row, err := p.must(ctx, "count AI agent memories", `SELECT COUNT(*) AS count FROM ai_agent_memories`)
		if err != nil {
			return err
		}
		count = int(i64(row["count"]))
		if count >= maxAIAgentMemories {
			return fmt.Errorf("%w: IDIOS supports at most %d agent memory notes", domain.ErrInvalid, maxAIAgentMemories)
		}
		_, err = p.changes(ctx, `INSERT INTO ai_agent_memories(id,agent_id,content,created_at,updated_at) VALUES(?,?,?,?,?)`,
			item.ID, item.AgentID, item.Content, timeText(item.CreatedAt), timeText(item.UpdatedAt))
		return err
	})
	if err != nil {
		return AIAgentMemory{}, err
	}
	return item, nil
}

// ImportAIAgentMemories migrates legacy AI runtime JSON notes idempotently.
func (s *Store) ImportAIAgentMemories(ctx context.Context, items []AIAgentMemory) error {
	return s.run(ctx, func(p provider) error {
		for _, item := range items {
			item.ID = strings.TrimSpace(item.ID)
			item.AgentID = strings.TrimSpace(item.AgentID)
			item.Content = strings.TrimSpace(item.Content)
			if item.ID == "" || item.AgentID == "" || item.Content == "" || utf8.RuneCountInString(item.Content) > maxAIAgentMemoryRunes {
				continue
			}
			if item.CreatedAt.IsZero() {
				item.CreatedAt = domain.Now()
			}
			if item.UpdatedAt.IsZero() {
				item.UpdatedAt = item.CreatedAt
			}
			if _, err := p.changes(ctx, `INSERT OR IGNORE INTO ai_agent_memories(id,agent_id,content,created_at,updated_at) VALUES(?,?,?,?,?)`,
				item.ID, item.AgentID, item.Content, timeText(item.CreatedAt), timeText(item.UpdatedAt)); err != nil {
				return err
			}
		}
		row, err := p.must(ctx, "count AI agent memories", `SELECT COUNT(*) AS count FROM ai_agent_memories`)
		if err != nil {
			return err
		}
		if i64(row["count"]) > maxAIAgentMemories {
			_, err = p.changes(ctx, `DELETE FROM ai_agent_memories WHERE id NOT IN (SELECT id FROM ai_agent_memories ORDER BY updated_at DESC,id DESC LIMIT ?)`, maxAIAgentMemories)
		}
		return err
	})
}

func (s *Store) UpdateAIAgentMemory(ctx context.Context, id, content string) (AIAgentMemory, error) {
	id = strings.TrimSpace(id)
	content = strings.TrimSpace(content)
	if id == "" || content == "" || utf8.RuneCountInString(content) > maxAIAgentMemoryRunes {
		return AIAgentMemory{}, fmt.Errorf("%w: memory ID and content are required; content is limited to %d characters", domain.ErrInvalid, maxAIAgentMemoryRunes)
	}
	now := domain.Now()
	err := s.run(ctx, func(p provider) error {
		changed, err := p.changes(ctx, `UPDATE ai_agent_memories SET content=?,updated_at=? WHERE id=?`, content, timeText(now), id)
		if err != nil {
			return err
		}
		if changed == 0 {
			return fmt.Errorf("%w: AI agent memory %q", domain.ErrNotFound, id)
		}
		return nil
	})
	if err != nil {
		return AIAgentMemory{}, err
	}
	row, err := s.p().must(ctx, "AI agent memory "+id, `SELECT id,agent_id,content,created_at,updated_at FROM ai_agent_memories WHERE id=?`, id)
	if err != nil {
		return AIAgentMemory{}, err
	}
	return aiAgentMemoryFrom(row), nil
}

func (s *Store) DeleteAIAgentMemory(ctx context.Context, id string) error {
	changed, err := s.p().changes(ctx, `DELETE FROM ai_agent_memories WHERE id=?`, strings.TrimSpace(id))
	if err != nil {
		return err
	}
	if changed == 0 {
		return fmt.Errorf("%w: AI agent memory %q", domain.ErrNotFound, id)
	}
	return nil
}

func (s *Store) DeleteAIAgentMemories(ctx context.Context, agentID string) error {
	_, err := s.p().changes(ctx, `DELETE FROM ai_agent_memories WHERE agent_id=?`, strings.TrimSpace(agentID))
	return err
}

func normalizeAIConversation(item AIConversation) (AIConversation, string, error) {
	item.ID = strings.TrimSpace(item.ID)
	item.AgentID = strings.TrimSpace(item.AgentID)
	item.Title = strings.TrimSpace(item.Title)
	item.Scope = strings.TrimSpace(item.Scope)
	if item.ID == "" || item.AgentID == "" || item.Title == "" {
		return AIConversation{}, "", fmt.Errorf("%w: conversation ID, agent ID and title are required", domain.ErrInvalid)
	}
	if utf8.RuneCountInString(item.ID) > 100 || utf8.RuneCountInString(item.AgentID) > 100 || utf8.RuneCountInString(item.Title) > maxAIConversationTitleRunes {
		return AIConversation{}, "", fmt.Errorf("%w: conversation and agent IDs are limited to 100 characters; title is limited to %d", domain.ErrInvalid, maxAIConversationTitleRunes)
	}
	switch item.Scope {
	case "workspace", "books", "repositories", "notes", "knowledge-graph", "projects":
	default:
		return AIConversation{}, "", fmt.Errorf("%w: unsupported conversation scope %q", domain.ErrInvalid, item.Scope)
	}
	if len(item.Messages) > maxAIMessagesPerConversation {
		item.Messages = item.Messages[len(item.Messages)-maxAIMessagesPerConversation:]
	}
	totalRunes := 0
	for i := range item.Messages {
		message := &item.Messages[i]
		if message.Role != "user" && message.Role != "assistant" {
			return AIConversation{}, "", fmt.Errorf("%w: conversation message role must be user or assistant", domain.ErrInvalid)
		}
		message.Content = strings.TrimSpace(message.Content)
		if utf8.RuneCountInString(message.Content) > maxAIMessageRunes {
			message.Content = string([]rune(message.Content)[:maxAIMessageRunes])
		}
		if message.ID == "" {
			message.ID = domain.NewID()
		}
		if utf8.RuneCountInString(message.ID) > 100 {
			return AIConversation{}, "", fmt.Errorf("%w: conversation message ID exceeds 100 characters", domain.ErrInvalid)
		}
		if message.CreatedAt.IsZero() {
			message.CreatedAt = domain.Now()
		}
		totalRunes += utf8.RuneCountInString(message.Content)
	}
	for totalRunes > maxAIConversationRunes && len(item.Messages) > 1 {
		totalRunes -= utf8.RuneCountInString(item.Messages[0].Content)
		item.Messages = item.Messages[1:]
	}
	if item.CreatedAt.IsZero() {
		item.CreatedAt = domain.Now()
	}
	item.UpdatedAt = domain.Now()
	encoded, err := json.Marshal(item.Messages)
	if err != nil {
		return AIConversation{}, "", fmt.Errorf("encode AI conversation messages: %w", err)
	}
	return item, string(encoded), nil
}

func aiConversationFrom(row Row) (AIConversation, error) {
	item := AIConversation{
		ID: str(row, "id"), AgentID: str(row, "agent_id"), Title: str(row, "title"),
		Scope: str(row, "scope"), CreatedAt: parseTime(row["created_at"]), UpdatedAt: parseTime(row["updated_at"]),
	}
	if err := json.Unmarshal([]byte(str(row, "messages_json")), &item.Messages); err != nil {
		return AIConversation{}, fmt.Errorf("decode AI conversation %q: %w", item.ID, err)
	}
	return item, nil
}

func (s *Store) ListAIConversations(ctx context.Context, agentID string) ([]AIConversation, error) {
	rows, err := s.p().all(ctx, `SELECT id,agent_id,title,scope,messages_json,created_at,updated_at FROM ai_agent_conversations WHERE agent_id=? ORDER BY updated_at DESC,id DESC LIMIT ?`, strings.TrimSpace(agentID), maxAIConversationsPerAgent)
	if err != nil {
		return nil, fmt.Errorf("list AI conversations: %w", err)
	}
	items := make([]AIConversation, 0, len(rows))
	for _, row := range rows {
		item, err := aiConversationFrom(row)
		if err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, nil
}

func (s *Store) SaveAIConversation(ctx context.Context, item AIConversation) (AIConversation, error) {
	item, messagesJSON, err := normalizeAIConversation(item)
	if err != nil {
		return AIConversation{}, err
	}
	err = s.run(ctx, func(p provider) error {
		changed, err := p.changes(ctx, `INSERT INTO ai_agent_conversations(id,agent_id,title,scope,messages_json,created_at,updated_at)
			VALUES(?,?,?,?,?,?,?)
			ON CONFLICT(id) DO UPDATE SET title=excluded.title,scope=excluded.scope,messages_json=excluded.messages_json,updated_at=excluded.updated_at
			WHERE ai_agent_conversations.agent_id=excluded.agent_id`,
			item.ID, item.AgentID, item.Title, item.Scope, messagesJSON, timeText(item.CreatedAt), timeText(item.UpdatedAt))
		if err != nil {
			return err
		}
		if changed == 0 {
			return fmt.Errorf("%w: conversation ID %q belongs to another agent", domain.ErrConflict, item.ID)
		}
		_, err = p.changes(ctx, `DELETE FROM ai_agent_conversations WHERE agent_id=? AND id NOT IN (SELECT id FROM ai_agent_conversations WHERE agent_id=? ORDER BY updated_at DESC,id DESC LIMIT ?)`,
			item.AgentID, item.AgentID, maxAIConversationsPerAgent)
		return err
	})
	if err != nil {
		return AIConversation{}, err
	}
	return item, nil
}

func (s *Store) DeleteAIConversation(ctx context.Context, id, agentID string) error {
	changed, err := s.p().changes(ctx, `DELETE FROM ai_agent_conversations WHERE id=? AND agent_id=?`, strings.TrimSpace(id), strings.TrimSpace(agentID))
	if err != nil {
		return err
	}
	if changed == 0 {
		return fmt.Errorf("%w: AI conversation %q", domain.ErrNotFound, id)
	}
	return nil
}

func (s *Store) DeleteAIAgentConversations(ctx context.Context, agentID string) error {
	_, err := s.p().changes(ctx, `DELETE FROM ai_agent_conversations WHERE agent_id=?`, strings.TrimSpace(agentID))
	return err
}
