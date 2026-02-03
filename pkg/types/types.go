// Package types contains shared types used across the wormhole application.
package types

import "time"

// LayerStatus represents the upload status of a single layer.
type LayerStatus string

const (
	LayerStatusPending    LayerStatus = "pending"
	LayerStatusUploading  LayerStatus = "uploading"
	LayerStatusUploaded   LayerStatus = "uploaded"
	LayerStatusFailed     LayerStatus = "failed"
	LayerStatusExists     LayerStatus = "exists" // Already on registry
)

// Layer represents a single chunk/layer in the transfer.
type Layer struct {
	Index      int         `json:"index"`
	Filename   string      `json:"filename"`
	Size       int64       `json:"size"`
	SHA256     string      `json:"sha256"`
	Digest     string      `json:"digest,omitempty"`     // Registry digest after upload
	Status     LayerStatus `json:"status"`
	UploadedAt *time.Time  `json:"uploaded_at,omitempty"`
	Retries    int         `json:"retries,omitempty"`
}

// OriginalFile contains metadata about the source file.
type OriginalFile struct {
	Name    string    `json:"name"`
	Path    string    `json:"path"`
	Size    int64     `json:"size"`
	SHA256  string    `json:"sha256"`
	Created time.Time `json:"created"`
}

// TransferConfig contains transfer configuration.
type TransferConfig struct {
	Image       string    `json:"image"`
	Registry    string    `json:"registry"`
	Repository  string    `json:"repository"`
	Tag         string    `json:"tag"`
	ChunkSizeMB int       `json:"chunk_size_mb"`
	ChunkSize   int64     `json:"chunk_size"`
	TotalChunks int       `json:"total_chunks"`
	Created     time.Time `json:"created"`
}

// TransferStatus contains the current transfer state.
type TransferStatus struct {
	State         string    `json:"state"` // pending, in_progress, completed, failed
	UploadedCount int       `json:"uploaded_count"`
	TotalCount    int       `json:"total_count"`
	LastUpdated   time.Time `json:"last_updated"`
	LastActivity  time.Time `json:"last_activity"`
	StartedAt     *time.Time `json:"started_at,omitempty"`
	CompletedAt   *time.Time `json:"completed_at,omitempty"`
}

// Manifest is the v2 manifest format with layer-level tracking.
type Manifest struct {
	Version      string         `json:"version"`
	OriginalFile OriginalFile   `json:"original_file"`
	Transfer     TransferConfig `json:"transfer"`
	Layers       []Layer        `json:"layers"`
	Status       TransferStatus `json:"status"`
}

// PushConfig contains configuration for a push operation.
type PushConfig struct {
	FilePath    string
	Registry    string
	Repository  string
	Tag         string
	ChunkSizeMB int
	Parallel    int
	MaxRetries  int
	Compress    bool
	SkipTmux    bool
}

// UploadProgress represents the progress of an upload operation.
type UploadProgress struct {
	LayerIndex    int
	LayerTotal    int
	BytesUploaded int64
	BytesTotal    int64
	Status        LayerStatus
	Error         error
}
