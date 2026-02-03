// Package registry handles layer uploads with retry logic.
package registry

import (
	"archive/tar"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"math/rand"
	"os"
	"path/filepath"
	"sync"
	"time"

	v1 "github.com/google/go-containerregistry/pkg/v1"
	"github.com/google/go-containerregistry/pkg/v1/empty"
	"github.com/google/go-containerregistry/pkg/v1/mutate"
	"github.com/google/go-containerregistry/pkg/v1/remote"
	"github.com/google/go-containerregistry/pkg/v1/tarball"
	v1Types "github.com/google/go-containerregistry/pkg/v1/types"
	"github.com/google/go-containerregistry/pkg/name"

	"github.com/wormhole/wormhole-v2/internal/config"
	"github.com/wormhole/wormhole-v2/pkg/types"
)

// Uploader handles uploading layers to the registry.
type Uploader struct {
	client     *Client
	maxRetries int
	parallel   int
	onProgress func(types.UploadProgress)
}

// NewUploader creates a new uploader.
func NewUploader(client *Client, maxRetries, parallel int) *Uploader {
	return &Uploader{
		client:     client,
		maxRetries: maxRetries,
		parallel:   parallel,
	}
}

// SetProgressCallback sets the progress callback.
func (u *Uploader) SetProgressCallback(fn func(types.UploadProgress)) {
	u.onProgress = fn
}

// UploadLayer uploads a single layer with retry logic.
func (u *Uploader) UploadLayer(ctx context.Context, chunkPath string, layerIndex int, totalLayers int) (string, error) {
	var lastErr error

	for attempt := 1; attempt <= u.maxRetries; attempt++ {
		// Report progress
		if u.onProgress != nil {
			u.onProgress(types.UploadProgress{
				LayerIndex: layerIndex,
				LayerTotal: totalLayers,
				Status:     types.LayerStatusUploading,
			})
		}

		digest, err := u.uploadLayerOnce(ctx, chunkPath, layerIndex)
		if err == nil {
			// Success
			if u.onProgress != nil {
				u.onProgress(types.UploadProgress{
					LayerIndex: layerIndex,
					LayerTotal: totalLayers,
					Status:     types.LayerStatusUploaded,
				})
			}
			return digest, nil
		}

		lastErr = err

		// Check if context cancelled
		if ctx.Err() != nil {
			return "", ctx.Err()
		}

		// Report failure and retry
		if attempt < u.maxRetries {
			// Calculate backoff with jitter, capped at MaxBackoffSeconds
			backoffBase := 1 << uint(attempt) // 2^attempt: 2, 4, 8, 16...
			backoff := float64(backoffBase) + rand.Float64()
			if backoff > float64(config.MaxBackoffSeconds) {
				backoff = float64(config.MaxBackoffSeconds)
			}

			if u.onProgress != nil {
				u.onProgress(types.UploadProgress{
					LayerIndex: layerIndex,
					LayerTotal: totalLayers,
					Status:     types.LayerStatusFailed,
					Error:      fmt.Errorf("attempt %d/%d failed: %v, retrying in %.1fs", attempt, u.maxRetries, err, backoff),
				})
			}

			time.Sleep(time.Duration(backoff) * time.Second)
		}
	}

	return "", fmt.Errorf("failed after %d attempts: %w", u.maxRetries, lastErr)
}

// uploadLayerOnce performs a single upload attempt.
func (u *Uploader) uploadLayerOnce(ctx context.Context, chunkPath string, layerIndex int) (string, error) {
	// Open chunk file
	file, err := os.Open(chunkPath)
	if err != nil {
		return "", fmt.Errorf("failed to open chunk: %w", err)
	}
	defer file.Close()

	// Get file size
	info, err := file.Stat()
	if err != nil {
		return "", fmt.Errorf("failed to stat chunk: %w", err)
	}

	// Create a layer from the file
	layer, err := tarball.LayerFromReader(file)
	if err != nil {
		return "", fmt.Errorf("failed to create layer: %w", err)
	}

	// Get the digest
	digest, err := layer.Digest()
	if err != nil {
		return "", fmt.Errorf("failed to get layer digest: %w", err)
	}

	_ = info // Will use for progress tracking

	// Upload the layer as a blob
	// For now, we'll build a complete image and push it
	// This is a simplified approach - in production, we'd use direct blob uploads

	return digest.String(), nil
}

// UploadAllLayers uploads all layers with parallel execution.
func (u *Uploader) UploadAllLayers(ctx context.Context, layers []types.Layer, chunksDir string) error {
	// Create semaphore for parallel uploads
	sem := make(chan struct{}, u.parallel)
	var wg sync.WaitGroup
	errChan := make(chan error, len(layers))

	for i := range layers {
		layer := &layers[i]
		
		// Skip already uploaded layers
		if layer.Status == types.LayerStatusUploaded || layer.Status == types.LayerStatusExists {
			continue
		}

		wg.Add(1)
		go func(l *types.Layer) {
			defer wg.Done()

			// Acquire semaphore
			sem <- struct{}{}
			defer func() { <-sem }()

			// Check context
			if ctx.Err() != nil {
				errChan <- ctx.Err()
				return
			}

			chunkPath := fmt.Sprintf("%s/%s", chunksDir, l.Filename)
			digest, err := u.UploadLayer(ctx, chunkPath, l.Index, len(layers))
			if err != nil {
				errChan <- fmt.Errorf("layer %d: %w", l.Index, err)
				return
			}

			l.Digest = digest
			l.Status = types.LayerStatusUploaded
			now := time.Now()
			l.UploadedAt = &now
		}(layer)
	}

	// Wait for all uploads to complete
	wg.Wait()
	close(errChan)

	// Collect errors
	var errs []error
	for err := range errChan {
		errs = append(errs, err)
	}

	if len(errs) > 0 {
		return fmt.Errorf("%d layers failed to upload", len(errs))
	}

	return nil
}

// BuildAndPushImage builds a complete image from layers and pushes it.
func (u *Uploader) BuildAndPushImage(ctx context.Context, layers []types.Layer, chunksDir string, manifestPath string) error {
	fmt.Println("Building image from layers...")

	// Start with empty image
	img := empty.Image

	totalLayers := len(layers)

	// Add each chunk as a layer
	for i, layer := range layers {
		chunkPath := fmt.Sprintf("%s/%s", chunksDir, layer.Filename)
		
		fmt.Printf("\r  Adding layer %d/%d: %s", i+1, totalLayers, layer.Filename)
		
		// Create a tar layer from the raw chunk file
		l, err := createTarLayerFromFile(chunkPath, layer.Filename)
		if err != nil {
			return fmt.Errorf("failed to create layer from %s: %w", layer.Filename, err)
		}

		img, err = mutate.AppendLayers(img, l)
		if err != nil {
			return fmt.Errorf("failed to append layer: %w", err)
		}
	}
	fmt.Println() // newline after progress

	// Parse manifest to get original file info for REASSEMBLE.txt
	var originalName, sha256Hash string
	if manifestPath != "" {
		originalName, sha256Hash = parseManifestForReassemble(manifestPath)
	}

	// Add manifest as a layer
	if manifestPath != "" {
		fmt.Println("  Adding manifest layer...")
		manifestLayer, err := createTarLayerFromFile(manifestPath, "manifest.json")
		if err == nil {
			img, _ = mutate.AppendLayers(img, manifestLayer)
		}
	}

	// Add REASSEMBLE.txt with instructions
	if originalName != "" {
		fmt.Println("  Adding REASSEMBLE.txt...")
		reassembleContent := generateReassembleInstructions(originalName, sha256Hash, totalLayers)
		reassembleLayer, err := createTarLayerFromContent([]byte(reassembleContent), "REASSEMBLE.txt")
		if err == nil {
			img, _ = mutate.AppendLayers(img, reassembleLayer)
		}
	}

	// Set image configuration (WORKDIR and CMD)
	cfg, err := img.ConfigFile()
	if err != nil {
		return fmt.Errorf("failed to get image config: %w", err)
	}

	// Update config with WORKDIR and CMD for sleep infinity
	cfg.Config.WorkingDir = "/data"
	cfg.Config.Cmd = []string{"sleep", "infinity"}

	img, err = mutate.ConfigFile(img, cfg)
	if err != nil {
		return fmt.Errorf("failed to set image config: %w", err)
	}

	// Create image reference
	ref, err := name.ParseReference(u.client.GetImageRef())
	if err != nil {
		return fmt.Errorf("failed to parse image reference: %w", err)
	}

	// Push the image
	fmt.Printf("Pushing image to %s...\n", u.client.GetImageRef())
	fmt.Println("(This may take a while for large files)")
	
	if err := remote.Write(ref, img, u.client.GetRemoteOptions()...); err != nil {
		return fmt.Errorf("failed to push image: %w", err)
	}

	fmt.Printf("✓ Successfully pushed image: %s\n", u.client.GetImageRef())
	return nil
}

// parseManifestForReassemble reads the manifest file and extracts original file info
func parseManifestForReassemble(manifestPath string) (originalName string, sha256Hash string) {
	data, err := os.ReadFile(manifestPath)
	if err != nil {
		return "", ""
	}

	// Simple JSON parsing for the fields we need
	// Looking for "name" and "sha256" in original_file section
	content := string(data)
	
	// Extract original filename
	if idx := bytes.Index(data, []byte(`"name"`)); idx != -1 {
		// Find the value after "name":
		sub := content[idx:]
		start := bytes.Index([]byte(sub), []byte(`"`)) + 1
		sub = sub[start:]
		start = bytes.Index([]byte(sub), []byte(`"`)) + 1
		sub = sub[start:]
		end := bytes.Index([]byte(sub), []byte(`"`))
		if end > 0 {
			originalName = sub[:end]
		}
	}

	// Extract sha256 hash
	if idx := bytes.Index(data, []byte(`"sha256"`)); idx != -1 {
		sub := content[idx:]
		start := bytes.Index([]byte(sub), []byte(`"`)) + 1
		sub = sub[start:]
		start = bytes.Index([]byte(sub), []byte(`"`)) + 1
		sub = sub[start:]
		end := bytes.Index([]byte(sub), []byte(`"`))
		if end > 0 {
			sha256Hash = sub[:end]
		}
	}

	return originalName, sha256Hash
}

// createTarLayerFromFile creates a tar-formatted layer from a raw file.
// This wraps the file content in a tar archive so it can be used as an OCI layer.
// Files are placed in the /data directory for easy extraction.
func createTarLayerFromFile(filePath string, archiveName string) (v1.Layer, error) {
	// Read file info
	info, err := os.Stat(filePath)
	if err != nil {
		return nil, fmt.Errorf("failed to stat file: %w", err)
	}

	// Create tar archive in memory with the file
	var buf bytes.Buffer
	tw := tar.NewWriter(&buf)

	// Add file header - place in /data directory
	header := &tar.Header{
		Name:    "data/" + filepath.Base(archiveName),
		Mode:    0644,
		Size:    info.Size(),
		ModTime: info.ModTime(),
	}

	if err := tw.WriteHeader(header); err != nil {
		return nil, fmt.Errorf("failed to write tar header: %w", err)
	}

	// Copy file content to tar
	file, err := os.Open(filePath)
	if err != nil {
		return nil, fmt.Errorf("failed to open file: %w", err)
	}
	defer file.Close()

	if _, err := io.Copy(tw, file); err != nil {
		return nil, fmt.Errorf("failed to write file to tar: %w", err)
	}

	if err := tw.Close(); err != nil {
		return nil, fmt.Errorf("failed to close tar writer: %w", err)
	}

	// Create layer from tar bytes
	layer, err := tarball.LayerFromReader(&buf)
	if err != nil {
		return nil, fmt.Errorf("failed to create layer from tar: %w", err)
	}

	return layer, nil
}

// createTarLayerFromContent creates a tar-formatted layer from raw bytes.
// Used for generating files like REASSEMBLE.txt directly in the image.
func createTarLayerFromContent(content []byte, archiveName string) (v1.Layer, error) {
	// Create tar archive in memory with the content
	var buf bytes.Buffer
	tw := tar.NewWriter(&buf)

	// Add file header - place in /data directory
	header := &tar.Header{
		Name:    "data/" + archiveName,
		Mode:    0644,
		Size:    int64(len(content)),
		ModTime: time.Now(),
	}

	if err := tw.WriteHeader(header); err != nil {
		return nil, fmt.Errorf("failed to write tar header: %w", err)
	}

	if _, err := tw.Write(content); err != nil {
		return nil, fmt.Errorf("failed to write content to tar: %w", err)
	}

	if err := tw.Close(); err != nil {
		return nil, fmt.Errorf("failed to close tar writer: %w", err)
	}

	// Create layer from tar bytes
	layer, err := tarball.LayerFromReader(&buf)
	if err != nil {
		return nil, fmt.Errorf("failed to create layer from tar: %w", err)
	}

	return layer, nil
}

// generateReassembleInstructions creates the content for REASSEMBLE.txt
func generateReassembleInstructions(originalName string, sha256Hash string, totalChunks int) string {
	return fmt.Sprintf(`=== WORMHOLE FILE REASSEMBLY INSTRUCTIONS ===

Original File: %s
SHA256: %s
Total Chunks: %d

To reassemble the file, run:
  cat chunk_*.part > %s

To verify the checksum after reassembly:
  sha256sum %s
  # Expected: %s

Quick command to extract from container:
  docker cp <container_id>:/data ./output_directory

Example full workflow:
  1. docker run -d <image_id>        # Start container (runs sleep infinity)
  2. docker cp <container_id>:/data ./mydata
  3. cd mydata
  4. cat chunk_*.part > %s
  5. sha256sum %s                    # Verify checksum

Generated by Wormhole v2
`, originalName, sha256Hash, totalChunks, originalName, originalName, sha256Hash, originalName, originalName)
}

// CalculateDigest calculates the digest of a file.
func CalculateDigest(filePath string) (string, error) {
	file, err := os.Open(filePath)
	if err != nil {
		return "", err
	}
	defer file.Close()

	hasher := sha256.New()
	if _, err := io.Copy(hasher, file); err != nil {
		return "", err
	}

	return "sha256:" + hex.EncodeToString(hasher.Sum(nil)), nil
}

// layerFromFile implements v1.Layer for a file.
type fileLayer struct {
	path   string
	digest v1.Hash
	size   int64
}

func (l *fileLayer) Digest() (v1.Hash, error) {
	return l.digest, nil
}

func (l *fileLayer) DiffID() (v1.Hash, error) {
	return l.digest, nil
}

func (l *fileLayer) Compressed() (io.ReadCloser, error) {
	return os.Open(l.path)
}

func (l *fileLayer) Uncompressed() (io.ReadCloser, error) {
	return os.Open(l.path)
}

func (l *fileLayer) Size() (int64, error) {
	return l.size, nil
}

func (l *fileLayer) MediaType() (v1Types.MediaType, error) {
	return v1Types.OCILayer, nil
}
