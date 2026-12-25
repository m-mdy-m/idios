package ai

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"
)

func TestNewManagerMarksInFlightTasksInterruptedAndPersistsEvents(t *testing.T) {
	now := time.Date(2026, 12, 25, 10, 0, 0, 0, time.UTC)
	agent := builtinAgents()[0]
	state := persistedState{
		Config: RuntimeConfig{Mode: ModeLocalFirst, MaxConcurrent: 2, MaxQueued: 16, WorkflowTimeoutSeconds: 600, MaxAgents: 6, MaxDiscussionRounds: 5},
		Agents: []AgentDefinition{agent},
		Tasks: []Task{
			{ID: "running-task", Kind: "agent_run", AgentID: agent.ID, Status: TaskRunning, CreatedAt: now, UpdatedAt: now},
			{ID: "queued-task", Kind: "agent_run", AgentID: agent.ID, Status: TaskPending, CreatedAt: now, UpdatedAt: now},
			{ID: "completed-task", Kind: "agent_run", AgentID: agent.ID, Status: TaskCompleted, CreatedAt: now, UpdatedAt: now},
		},
	}
	raw, err := json.Marshal(state)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "ai-runtime.json")
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}

	manager, err := NewManager(path)
	if err != nil {
		t.Fatal(err)
	}
	defer manager.Close()

	statuses := make(map[string]TaskStatus)
	for _, task := range manager.Tasks() {
		statuses[task.ID] = task.Status
	}
	if statuses["running-task"] != TaskInterrupted || statuses["queued-task"] != TaskInterrupted {
		t.Fatalf("recovered statuses = %#v; running and pending tasks must be interrupted", statuses)
	}
	if statuses["completed-task"] != TaskCompleted {
		t.Fatalf("completed task changed on restart: %s", statuses["completed-task"])
	}

	events, ok := manager.TaskEvents("running-task")
	if !ok || len(events) != 1 || events[0].Type != "task.interrupted" || events[0].Status != TaskInterrupted {
		t.Fatalf("running task interruption events = %#v, ok=%v", events, ok)
	}
	agentEvents := manager.AgentEvents(agent.ID)
	if len(agentEvents) != 2 {
		t.Fatalf("agent lifecycle events = %#v, want one event per interrupted run", agentEvents)
	}

	persisted, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var saved persistedState
	if err := json.Unmarshal(persisted, &saved); err != nil {
		t.Fatal(err)
	}
	if len(saved.TaskEvents) != 2 {
		t.Fatalf("persisted event count = %d, want 2", len(saved.TaskEvents))
	}
}

func TestAgentControlStopsQueuedRunsAndRequestsActiveCancellation(t *testing.T) {
	manager, err := NewManager("")
	if err != nil {
		t.Fatal(err)
	}
	defer manager.Close()

	agents := manager.Agents()
	if len(agents) == 0 {
		t.Fatal("expected built-in agent profiles")
	}
	agent := agents[0]
	now := time.Now().UTC()
	var cancelled atomic.Bool

	manager.mu.Lock()
	manager.tasks["queued-run"] = Task{ID: "queued-run", Kind: "agent_run", AgentID: agent.ID, Status: TaskPending, CreatedAt: now, UpdatedAt: now}
	manager.tasks["active-run"] = Task{ID: "active-run", Kind: "agent_run", AgentID: agent.ID, Status: TaskRunning, CreatedAt: now, UpdatedAt: now}
	manager.pending = append(manager.pending, taskJob{id: "queued-run", agentID: agent.ID})
	manager.running["active-run"] = func() { cancelled.Store(true) }
	manager.mu.Unlock()

	stopped, err := manager.ControlAgent(agent.ID, "stop")
	if err != nil {
		t.Fatal(err)
	}
	if stopped.Agent.Enabled || stopped.State != "stopping" {
		t.Fatalf("stop state = %+v, want disabled/stopping while active run winds down", stopped)
	}
	if !cancelled.Load() {
		t.Fatal("active task cancellation was not requested")
	}
	if len(manager.pending) != 0 {
		t.Fatalf("queued run remains in pending queue: %+v", manager.pending)
	}
	if task, ok := manager.Task("queued-run"); !ok || task.Status != TaskCancelled {
		t.Fatalf("queued task after stop = %+v, exists=%v", task, ok)
	}

	started, err := manager.ControlAgent(agent.ID, "start")
	if err != nil {
		t.Fatal(err)
	}
	if !started.Agent.Enabled {
		t.Fatal("start did not enable the profile")
	}

	if _, err := manager.ControlAgent(agent.ID, "restart"); err != nil {
		t.Fatal(err)
	}
	foundStop, foundStart, foundRestart := false, false, false
	for _, event := range manager.AgentEvents(agent.ID) {
		switch event.Type {
		case "agent.stopped":
			foundStop = true
		case "agent.started":
			foundStart = true
		case "agent.restarted":
			foundRestart = true
		}
	}
	if !foundStop || !foundStart || !foundRestart {
		t.Fatalf("missing lifecycle events: stop=%v start=%v restart=%v", foundStop, foundStart, foundRestart)
	}
}

func TestUpsertAgentDisableStopsExistingRuns(t *testing.T) {
	manager, err := NewManager("")
	if err != nil {
		t.Fatal(err)
	}
	defer manager.Close()

	agent := manager.Agents()[0]
	now := time.Now().UTC()
	var cancelled atomic.Bool
	manager.mu.Lock()
	manager.tasks["active-profile-run"] = Task{ID: "active-profile-run", Kind: "agent_run", AgentID: agent.ID, Status: TaskRunning, CreatedAt: now, UpdatedAt: now}
	manager.running["active-profile-run"] = func() { cancelled.Store(true) }
	manager.mu.Unlock()

	agent.Enabled = false
	updated, err := manager.UpsertAgent(agent)
	if err != nil {
		t.Fatal(err)
	}
	if updated.Enabled {
		t.Fatal("profile remained enabled")
	}
	if !cancelled.Load() {
		t.Fatal("profile edit did not request active-run cancellation")
	}
	events := manager.AgentEvents(agent.ID)
	found := false
	for _, event := range events {
		if event.Type == "agent.stopped" {
			found = true
		}
	}
	if !found {
		t.Fatal("profile disable did not append an agent.stopped event")
	}
}

func TestTaskEventsRejectUnknownTask(t *testing.T) {
	manager, err := NewManager("")
	if err != nil {
		t.Fatal(err)
	}
	defer manager.Close()
	if events, ok := manager.TaskEvents("missing"); ok || len(events) != 0 {
		t.Fatalf("unknown task events = %#v, ok=%v", events, ok)
	}
}
