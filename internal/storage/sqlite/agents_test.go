package sqlite

import (
	"context"
	"testing"
	"time"
)

func TestAIAgentMemoryCRUDAndIdempotentLegacyImport(t *testing.T) {
	store, err := OpenStore(memoryPath)
	if err != nil { t.Fatal(err) }
	defer store.Close()
	ctx := context.Background()
	createdAt := time.Date(2026, 12, 25, 8, 0, 0, 0, time.UTC)
	items := []AIAgentMemory{
		{ID:"memory-reader-1", AgentID:"reader", Content:"Keep evidence separate from inference.", CreatedAt:createdAt, UpdatedAt:createdAt},
		{ID:"memory-tutor-1", AgentID:"tutor", Content:"Use one concise example.", CreatedAt:createdAt, UpdatedAt:createdAt},
	}
	if err := store.ImportAIAgentMemories(ctx, items); err != nil { t.Fatal(err) }
	if err := store.ImportAIAgentMemories(ctx, items); err != nil { t.Fatal(err) }
	reader, err := store.ListAIAgentMemories(ctx, "reader")
	if err != nil { t.Fatal(err) }
	if len(reader) != 1 || reader[0].ID != items[0].ID { t.Fatalf("reader memories = %#v", reader) }
	updated, err := store.UpdateAIAgentMemory(ctx, items[0].ID, "Updated evidence note.")
	if err != nil { t.Fatal(err) }
	if updated.Content != "Updated evidence note." || updated.UpdatedAt.Before(updated.CreatedAt) { t.Fatalf("updated memory = %#v", updated) }
	if err := store.DeleteAIAgentMemory(ctx, items[0].ID); err != nil { t.Fatal(err) }
	if got, err := store.ListAIAgentMemories(ctx, "reader"); err != nil || len(got) != 0 { t.Fatalf("reader memories after delete = %#v, %v", got, err) }
	if err := store.DeleteAIAgentMemories(ctx, "tutor"); err != nil { t.Fatal(err) }
	if got, err := store.ListAIAgentMemories(ctx, ""); err != nil || len(got) != 0 { t.Fatalf("all memories after agent delete = %#v, %v", got, err) }
}

func TestAIConversationSaveListUpdateAndDelete(t *testing.T) {
	store, err := OpenStore(memoryPath)
	if err != nil { t.Fatal(err) }
	defer store.Close()
	ctx := context.Background()
	created := time.Date(2026, 12, 25, 8, 0, 0, 0, time.UTC)
	item := AIConversation{
		ID:"conversation-1", AgentID:"reader", Title:"Evidence and inference", Scope:"books",
		Messages: []AIConversationMessage{
			{ID:"message-1", Role:"user", Content:"Explain this passage.", CreatedAt:created},
			{ID:"message-2", Role:"assistant", Content:"The passage distinguishes evidence from inference.", CreatedAt:created},
		},
		CreatedAt:created,
	}
	saved, err := store.SaveAIConversation(ctx, item)
	if err != nil { t.Fatal(err) }
	if saved.UpdatedAt.IsZero() { t.Fatal("conversation update timestamp was not set") }
	items, err := store.ListAIConversations(ctx, "reader")
	if err != nil || len(items) != 1 || len(items[0].Messages) != 2 { t.Fatalf("listed conversations = %#v, %v", items, err) }
	item.Title = "Updated title"
	item.Messages = append(item.Messages, AIConversationMessage{ID:"message-3", Role:"user", Content:"What about the qualification?", CreatedAt:created})
	if _, err := store.SaveAIConversation(ctx, item); err != nil { t.Fatal(err) }
	items, err = store.ListAIConversations(ctx, "reader")
	if err != nil || len(items) != 1 || items[0].Title != "Updated title" || len(items[0].Messages) != 3 { t.Fatalf("updated conversations = %#v, %v", items, err) }
	if err := store.DeleteAIConversation(ctx, item.ID, "reader"); err != nil { t.Fatal(err) }
	items, err = store.ListAIConversations(ctx, "reader")
	if err != nil || len(items) != 0 { t.Fatalf("conversations after delete = %#v, %v", items, err) }
}

func TestAIConversationRejectsInvalidScopeAndCrossAgentIDReuse(t *testing.T) {
	store, err := OpenStore(memoryPath)
	if err != nil { t.Fatal(err) }
	defer store.Close()
	ctx := context.Background()
	item := AIConversation{ID:"conversation-1", AgentID:"reader", Title:"Thread", Scope:"workspace"}
	if _, err := store.SaveAIConversation(ctx, item); err != nil { t.Fatal(err) }
	item.AgentID = "tutor"
	if _, err := store.SaveAIConversation(ctx, item); err == nil { t.Fatal("conversation ID should not be transferable to another agent") }
	item.ID = "conversation-2"
	item.Scope = "admin"
	if _, err := store.SaveAIConversation(ctx, item); err == nil { t.Fatal("unsupported scope should be rejected") }
}
