package db

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// CommandLog records details about a prompt query and its resolved execution.
type CommandLog struct {
	ID         string    `json:"id"`
	Query      string    `json:"query"`
	Command    string    `json:"command"`
	Success    bool      `json:"success"`
	ExecutedAt time.Time `json:"executed_at"`
}

// DB represents a lightweight metadata storage manager for caching and command history.
type DB struct {
	mu   sync.RWMutex
	path string
	Logs []CommandLog `json:"logs"`
}

// NewDB returns an uninitialized DB storage wrapper.
func NewDB(path string) *DB {
	return &DB{
		path: path,
		Logs: make([]CommandLog, 0),
	}
}

// Init verifies standard storage directories exist and prepares the local database file.
func (d *DB) Init() error {
	dir := filepath.Dir(d.path)
	if err := os.MkdirAll(dir, 0755); err != nil {
		return fmt.Errorf("failed to create storage directories: %w", err)
	}

	d.mu.Lock()
	defer d.mu.Unlock()

	if _, err := os.Stat(d.path); os.IsNotExist(err) {
		emptyData, _ := json.MarshalIndent(d, "", "  ")
		if err := os.WriteFile(d.path, emptyData, 0644); err != nil {
			return fmt.Errorf("failed to write database file: %w", err)
		}
	} else {
		data, err := os.ReadFile(d.path)
		if err != nil {
			return fmt.Errorf("failed to load database file: %w", err)
		}
		if err := json.Unmarshal(data, d); err != nil {
			// Overwrite if corrupt
			emptyData, _ := json.MarshalIndent(d, "", "  ")
			_ = os.WriteFile(d.path, emptyData, 0644)
		}
	}

	return nil
}

// SaveLog logs a resolved query suggestion and execution result to disk.
func (d *DB) SaveLog(query, command string, success bool) error {
	d.mu.Lock()
	defer d.mu.Unlock()

	// Reload state to merge concurrent updates
	if data, err := os.ReadFile(d.path); err == nil {
		_ = json.Unmarshal(data, d)
	}

	log := CommandLog{
		ID:         fmt.Sprintf("log_%d", time.Now().UnixNano()),
		Query:      query,
		Command:    command,
		Success:    success,
		ExecutedAt: time.Now(),
	}

	d.Logs = append(d.Logs, log)

	updatedData, err := json.MarshalIndent(d, "", "  ")
	if err != nil {
		return fmt.Errorf("failed to encode metadata: %w", err)
	}

	if err := os.WriteFile(d.path, updatedData, 0644); err != nil {
		return fmt.Errorf("failed to save metadata log: %w", err)
	}

	return nil
}
