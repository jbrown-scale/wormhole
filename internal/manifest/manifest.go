// Package manifest handles creation and management of transfer manifests.
package manifest

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/wormhole/wormhole-v2/internal/config"
	"github.com/wormhole/wormhole-v2/pkg/types"
)

// Manager handles manifest operations with thread-safe updates.
type Manager struct {
	manifest *types.Manifest
	filePath string
	mu       sync.RWMutex
}

// New creates a new manifest manager.
func New() *Manager {
	return &Manager{
		manifest: &types.Manifest{
			Version: config.ManifestVersion,
		},
	}
}

// Load loads a manifest from a file.
func Load(filePath string) (*Manager, error) {
	data, err := os.ReadFile(filePath)
	if err != nil {
		return nil, fmt.Errorf("failed to read manifest: %w", err)
	}

	var manifest types.Manifest
	if err := json.Unmarshal(data, &manifest); err != nil {
		return nil, fmt.Errorf("failed to parse manifest: %w", err)
	}

	return &Manager{
		manifest: &manifest,
		filePath: filePath,
	}, nil
}

// Create initializes a new manifest for a file transfer.
func (m *Manager) Create(
	originalFile string,
	fileSize int64,
	fileHash string,
	layers []types.Layer,
	cfg *config.PushFlags,
) {
	m.mu.Lock()
	defer m.mu.Unlock()

	now := time.Now().UTC()

	m.manifest = &types.Manifest{
		Version: config.ManifestVersion,
		OriginalFile: types.OriginalFile{
			Name:    filepath.Base(originalFile),
			Path:    originalFile,
			Size:    fileSize,
			SHA256:  fileHash,
			Created: now,
		},
		Transfer: types.TransferConfig{
			Image:       cfg.GetImageName(),
			Registry:    cfg.Registry,
			Repository:  cfg.Repository,
			Tag:         cfg.Tag,
			ChunkSizeMB: cfg.ChunkSizeMB,
			ChunkSize:   int64(cfg.ChunkSizeMB) * 1024 * 1024,
			TotalChunks: len(layers),
			Created:     now,
		},
		Layers: layers,
		Status: types.TransferStatus{
			State:         "pending",
			UploadedCount: 0,
			TotalCount:    len(layers),
			LastUpdated:   now,
			LastActivity:  now,
			StartedAt:     &now,
		},
	}
}

// Save saves the manifest to a file.
func (m *Manager) Save(filePath string) error {
	m.mu.RLock()
	defer m.mu.RUnlock()

	m.filePath = filePath

	data, err := json.MarshalIndent(m.manifest, "", "  ")
	if err != nil {
		return fmt.Errorf("failed to marshal manifest: %w", err)
	}

	// Write to temp file first, then rename for atomic update
	tempPath := filePath + ".tmp"
	if err := os.WriteFile(tempPath, data, 0644); err != nil {
		return fmt.Errorf("failed to write manifest: %w", err)
	}

	if err := os.Rename(tempPath, filePath); err != nil {
		os.Remove(tempPath)
		return fmt.Errorf("failed to save manifest: %w", err)
	}

	return nil
}

// SaveCurrent saves the manifest to its current file path.
func (m *Manager) SaveCurrent() error {
	if m.filePath == "" {
		return fmt.Errorf("no file path set")
	}
	return m.Save(m.filePath)
}

// UpdateLayerStatus updates the status of a specific layer.
func (m *Manager) UpdateLayerStatus(index int, status types.LayerStatus, digest string) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	// Find the layer by index
	for i := range m.manifest.Layers {
		if m.manifest.Layers[i].Index == index {
			m.manifest.Layers[i].Status = status
			if digest != "" {
				m.manifest.Layers[i].Digest = digest
			}
			if status == types.LayerStatusUploaded || status == types.LayerStatusExists {
				now := time.Now().UTC()
				m.manifest.Layers[i].UploadedAt = &now
			}
			break
		}
	}

	// Update counts
	m.updateCounts()

	return nil
}

// IncrementLayerRetry increments the retry count for a layer.
func (m *Manager) IncrementLayerRetry(index int) {
	m.mu.Lock()
	defer m.mu.Unlock()

	for i := range m.manifest.Layers {
		if m.manifest.Layers[i].Index == index {
			m.manifest.Layers[i].Retries++
			break
		}
	}
}

// updateCounts updates the uploaded count and state (must be called with lock held).
func (m *Manager) updateCounts() {
	uploaded := 0
	for _, layer := range m.manifest.Layers {
		if layer.Status == types.LayerStatusUploaded || layer.Status == types.LayerStatusExists {
			uploaded++
		}
	}

	m.manifest.Status.UploadedCount = uploaded
	m.manifest.Status.LastUpdated = time.Now().UTC()
	m.manifest.Status.LastActivity = time.Now().UTC()

	if uploaded == m.manifest.Status.TotalCount {
		m.manifest.Status.State = "completed"
		now := time.Now().UTC()
		m.manifest.Status.CompletedAt = &now
	} else if uploaded > 0 {
		m.manifest.Status.State = "in_progress"
	}
}

// GetPendingLayers returns layers that haven't been uploaded yet.
func (m *Manager) GetPendingLayers() []types.Layer {
	m.mu.RLock()
	defer m.mu.RUnlock()

	var pending []types.Layer
	for _, layer := range m.manifest.Layers {
		if layer.Status == types.LayerStatusPending || layer.Status == types.LayerStatusFailed {
			pending = append(pending, layer)
		}
	}
	return pending
}

// GetAllLayers returns all layers.
func (m *Manager) GetAllLayers() []types.Layer {
	m.mu.RLock()
	defer m.mu.RUnlock()

	layers := make([]types.Layer, len(m.manifest.Layers))
	copy(layers, m.manifest.Layers)
	return layers
}

// IsComplete returns true if all layers have been uploaded.
func (m *Manager) IsComplete() bool {
	m.mu.RLock()
	defer m.mu.RUnlock()

	return m.manifest.Status.State == "completed"
}

// GetStatus returns a copy of the current status.
func (m *Manager) GetStatus() types.TransferStatus {
	m.mu.RLock()
	defer m.mu.RUnlock()

	return m.manifest.Status
}

// GetImageName returns the full image name.
func (m *Manager) GetImageName() string {
	m.mu.RLock()
	defer m.mu.RUnlock()

	return m.manifest.Transfer.Image
}

// GetOriginalFile returns original file info.
func (m *Manager) GetOriginalFile() types.OriginalFile {
	m.mu.RLock()
	defer m.mu.RUnlock()

	return m.manifest.OriginalFile
}

// GetTransfer returns transfer config.
func (m *Manager) GetTransfer() types.TransferConfig {
	m.mu.RLock()
	defer m.mu.RUnlock()

	return m.manifest.Transfer
}

// GetManifest returns a copy of the full manifest.
func (m *Manager) GetManifest() types.Manifest {
	m.mu.RLock()
	defer m.mu.RUnlock()

	return *m.manifest
}

// TouchActivity updates the last activity timestamp.
func (m *Manager) TouchActivity() {
	m.mu.Lock()
	defer m.mu.Unlock()

	m.manifest.Status.LastActivity = time.Now().UTC()
}
