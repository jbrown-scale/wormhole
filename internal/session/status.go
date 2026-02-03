// Package session handles session status file management.
package session

import (
	"fmt"
	"os"
	"path/filepath"
	"time"
)

const sessionFileName = ".wormhole-session"

// SessionInfo contains information about a running transfer session.
type SessionInfo struct {
	ManifestPath string
	StartedAt    time.Time
	TmuxSession  string
	PID          int
}

// WriteSessionFile creates a session info file in the chunks directory.
func WriteSessionFile(chunksDir, manifestPath string) error {
	sessionPath := filepath.Join(chunksDir, sessionFileName)

	tmuxSession := GetSessionName()
	if tmuxSession == "" {
		tmuxSession = "(not in tmux)"
	}

	content := fmt.Sprintf(`# Wormhole Transfer Session
# Created: %s

Transfer started: %s
Manifest: %s
Tmux session: %s
PID: %d

To check status:
  wormhole status %s

To reattach to tmux:
  tmux attach -t wormhole-transfer

To kill the transfer (if needed):
  kill %d
  # or if in tmux: tmux kill-session -t wormhole-transfer
`,
		time.Now().Format(time.RFC3339),
		time.Now().Format("2006-01-02 15:04:05"),
		manifestPath,
		tmuxSession,
		os.Getpid(),
		manifestPath,
		os.Getpid(),
	)

	return os.WriteFile(sessionPath, []byte(content), 0644)
}

// RemoveSessionFile removes the session info file.
func RemoveSessionFile(chunksDir string) error {
	sessionPath := filepath.Join(chunksDir, sessionFileName)
	return os.Remove(sessionPath)
}

// ReadSessionFile reads the session info file if it exists.
func ReadSessionFile(chunksDir string) (string, error) {
	sessionPath := filepath.Join(chunksDir, sessionFileName)
	data, err := os.ReadFile(sessionPath)
	if err != nil {
		return "", err
	}
	return string(data), nil
}
