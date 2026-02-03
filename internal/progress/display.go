// Package progress handles progress display for transfers.
package progress

import (
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/wormhole/wormhole-v2/pkg/types"
)

// Display manages the progress display for transfers.
type Display struct {
	totalLayers    int
	startTime      time.Time
	mu             sync.RWMutex
	layerProgress  map[int]*LayerProgress
	uploadedCount  int
	activeCount    int
	failedCount    int
	totalBytes     int64
	uploadedBytes  int64
}

// LayerProgress tracks progress for a single layer.
type LayerProgress struct {
	Index         int
	Status        types.LayerStatus
	BytesUploaded int64
	BytesTotal    int64
	Retries       int
	StartTime     time.Time
}

// New creates a new progress display.
func New(totalLayers int, totalBytes int64) *Display {
	return &Display{
		totalLayers:   totalLayers,
		totalBytes:    totalBytes,
		startTime:     time.Now(),
		layerProgress: make(map[int]*LayerProgress),
	}
}

// UpdateLayer updates the progress for a specific layer.
func (d *Display) UpdateLayer(index int, status types.LayerStatus, bytesUploaded, bytesTotal int64, retries int) {
	d.mu.Lock()
	defer d.mu.Unlock()

	lp, exists := d.layerProgress[index]
	if !exists {
		lp = &LayerProgress{
			Index:     index,
			StartTime: time.Now(),
		}
		d.layerProgress[index] = lp
	}

	lp.Status = status
	lp.BytesUploaded = bytesUploaded
	lp.BytesTotal = bytesTotal
	lp.Retries = retries

	// Recalculate counts
	d.uploadedCount = 0
	d.activeCount = 0
	d.failedCount = 0
	d.uploadedBytes = 0

	for _, p := range d.layerProgress {
		switch p.Status {
		case types.LayerStatusUploaded, types.LayerStatusExists:
			d.uploadedCount++
			d.uploadedBytes += p.BytesTotal
		case types.LayerStatusUploading:
			d.activeCount++
			d.uploadedBytes += p.BytesUploaded
		case types.LayerStatusFailed:
			d.failedCount++
		}
	}
}

// MarkLayerComplete marks a layer as uploaded.
func (d *Display) MarkLayerComplete(index int, bytesTotal int64) {
	d.UpdateLayer(index, types.LayerStatusUploaded, bytesTotal, bytesTotal, 0)
}

// MarkLayerExists marks a layer as already existing on registry.
func (d *Display) MarkLayerExists(index int, bytesTotal int64) {
	d.UpdateLayer(index, types.LayerStatusExists, bytesTotal, bytesTotal, 0)
}

// Render returns a string representation of the current progress.
func (d *Display) Render() string {
	d.mu.RLock()
	defer d.mu.RUnlock()

	var sb strings.Builder

	// Calculate overall percentage
	percentage := float64(0)
	if d.totalBytes > 0 {
		percentage = float64(d.uploadedBytes) / float64(d.totalBytes) * 100
	}

	// Calculate speed and ETA
	elapsed := time.Since(d.startTime)
	speed := float64(0)
	if elapsed.Seconds() > 0 {
		speed = float64(d.uploadedBytes) / elapsed.Seconds()
	}

	remaining := int64(0)
	if speed > 0 {
		remaining = int64(float64(d.totalBytes-d.uploadedBytes) / speed)
	}
	eta := time.Duration(remaining) * time.Second

	// Header line
	sb.WriteString(fmt.Sprintf("\r[Uploading] Layer %d/%d | %s | ETA: %s\n",
		d.uploadedCount+d.activeCount,
		d.totalLayers,
		formatSpeed(speed),
		formatDuration(eta),
	))

	// Progress bar
	barWidth := 40
	filled := int(percentage / 100 * float64(barWidth))
	bar := strings.Repeat("█", filled) + strings.Repeat("░", barWidth-filled)
	sb.WriteString(fmt.Sprintf("  %s %.1f%%\n", bar, percentage))

	// Active layers (show up to 5)
	activeShown := 0
	for i := 1; i <= d.totalLayers && activeShown < 5; i++ {
		if lp, exists := d.layerProgress[i]; exists && lp.Status == types.LayerStatusUploading {
			layerPct := float64(0)
			if lp.BytesTotal > 0 {
				layerPct = float64(lp.BytesUploaded) / float64(lp.BytesTotal) * 100
			}
			retryStr := ""
			if lp.Retries > 0 {
				retryStr = fmt.Sprintf(" (retry %d)", lp.Retries)
			}
			sb.WriteString(fmt.Sprintf("  ├─ Layer %d: %s %.1f%%%s\n",
				i,
				miniProgressBar(layerPct, 10),
				layerPct,
				retryStr,
			))
			activeShown++
		}
	}

	// Status summary
	sb.WriteString(fmt.Sprintf("\n[Status] %d/%d layers uploaded | %d active | %d failed\n",
		d.uploadedCount,
		d.totalLayers,
		d.activeCount,
		d.failedCount,
	))

	return sb.String()
}

// GetSummary returns a summary string for status command.
func (d *Display) GetSummary() string {
	d.mu.RLock()
	defer d.mu.RUnlock()

	percentage := float64(0)
	if d.totalLayers > 0 {
		percentage = float64(d.uploadedCount) / float64(d.totalLayers) * 100
	}

	return fmt.Sprintf("Progress: %d/%d layers (%.1f%%)", d.uploadedCount, d.totalLayers, percentage)
}

// Helper functions

func miniProgressBar(percentage float64, width int) string {
	filled := int(percentage / 100 * float64(width))
	if filled > width {
		filled = width
	}
	return strings.Repeat("█", filled) + strings.Repeat("░", width-filled)
}

func formatSpeed(bytesPerSecond float64) string {
	if bytesPerSecond < 1024 {
		return fmt.Sprintf("%.1f B/s", bytesPerSecond)
	} else if bytesPerSecond < 1024*1024 {
		return fmt.Sprintf("%.1f KB/s", bytesPerSecond/1024)
	} else {
		return fmt.Sprintf("%.1f MB/s", bytesPerSecond/1024/1024)
	}
}

func formatDuration(d time.Duration) string {
	if d < time.Minute {
		return fmt.Sprintf("%ds", int(d.Seconds()))
	} else if d < time.Hour {
		return fmt.Sprintf("%dm %ds", int(d.Minutes()), int(d.Seconds())%60)
	} else {
		return fmt.Sprintf("%dh %dm", int(d.Hours()), int(d.Minutes())%60)
	}
}

// FormatBytes formats bytes into human readable string.
func FormatBytes(bytes int64) string {
	const unit = 1024
	if bytes < unit {
		return fmt.Sprintf("%d B", bytes)
	}
	div, exp := int64(unit), 0
	for n := bytes / unit; n >= unit; n /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.2f %cB", float64(bytes)/float64(div), "KMGTPE"[exp])
}
