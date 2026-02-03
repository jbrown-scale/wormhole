// Package chunker handles splitting large files into smaller chunks.
package chunker

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/wormhole/wormhole-v2/pkg/types"
)

// Chunker handles file splitting operations.
type Chunker struct {
	chunkSize int64
	onProgress func(bytesProcessed, totalBytes int64)
}

// New creates a new Chunker with the specified chunk size in MB.
func New(chunkSizeMB int) *Chunker {
	return &Chunker{
		chunkSize: int64(chunkSizeMB) * 1024 * 1024,
	}
}

// SetProgressCallback sets a callback for progress updates.
func (c *Chunker) SetProgressCallback(fn func(bytesProcessed, totalBytes int64)) {
	c.onProgress = fn
}

// ChunkResult contains the results of a chunking operation.
type ChunkResult struct {
	Layers       []types.Layer
	OriginalHash string
	TotalSize    int64
	ChunksDir    string
}

// SplitFile splits a file into chunks and returns layer information.
func (c *Chunker) SplitFile(filePath string) (*ChunkResult, error) {
	// Open the source file
	file, err := os.Open(filePath)
	if err != nil {
		return nil, fmt.Errorf("failed to open file: %w", err)
	}
	defer file.Close()

	// Get file info
	info, err := file.Stat()
	if err != nil {
		return nil, fmt.Errorf("failed to stat file: %w", err)
	}

	totalSize := info.Size()
	fileName := filepath.Base(filePath)

	// Create chunks directory
	chunksDir := filePath + "_chunks"
	if err := os.MkdirAll(chunksDir, 0755); err != nil {
		return nil, fmt.Errorf("failed to create chunks directory: %w", err)
	}

	// Initialize result
	result := &ChunkResult{
		Layers:    make([]types.Layer, 0),
		TotalSize: totalSize,
		ChunksDir: chunksDir,
	}

	// Hash the entire file while chunking
	fileHasher := sha256.New()

	// Process file in chunks
	chunkIndex := 1
	var bytesProcessed int64

	for {
		// Create chunk file
		chunkFilename := fmt.Sprintf("chunk_%03d.part", chunkIndex)
		chunkPath := filepath.Join(chunksDir, chunkFilename)

		chunkFile, err := os.Create(chunkPath)
		if err != nil {
			return nil, fmt.Errorf("failed to create chunk file: %w", err)
		}

		// Create a hasher for this chunk
		chunkHasher := sha256.New()
		multiWriter := io.MultiWriter(chunkFile, chunkHasher, fileHasher)

		// Copy up to chunkSize bytes
		written, err := io.CopyN(multiWriter, file, c.chunkSize)
		chunkFile.Close()

		if err != nil && err != io.EOF {
			return nil, fmt.Errorf("failed to write chunk: %w", err)
		}

		if written == 0 {
			// No more data, remove empty chunk file
			os.Remove(chunkPath)
			break
		}

		// Calculate chunk hash
		chunkHash := hex.EncodeToString(chunkHasher.Sum(nil))

		// Add layer info
		layer := types.Layer{
			Index:    chunkIndex,
			Filename: chunkFilename,
			Size:     written,
			SHA256:   chunkHash,
			Status:   types.LayerStatusPending,
		}
		result.Layers = append(result.Layers, layer)

		bytesProcessed += written
		if c.onProgress != nil {
			c.onProgress(bytesProcessed, totalSize)
		}

		chunkIndex++

		if written < c.chunkSize {
			// Last chunk was partial, we're done
			break
		}
	}

	// Calculate final file hash
	result.OriginalHash = hex.EncodeToString(fileHasher.Sum(nil))

	fmt.Printf("✓ Split %s into %d chunks\n", fileName, len(result.Layers))

	return result, nil
}

// CalculateFileHash calculates the SHA256 hash of a file.
func CalculateFileHash(filePath string) (string, error) {
	file, err := os.Open(filePath)
	if err != nil {
		return "", err
	}
	defer file.Close()

	hasher := sha256.New()
	if _, err := io.Copy(hasher, file); err != nil {
		return "", err
	}

	return hex.EncodeToString(hasher.Sum(nil)), nil
}

// VerifyChunk verifies that a chunk file matches its expected hash.
func VerifyChunk(chunkPath string, expectedHash string) (bool, error) {
	hash, err := CalculateFileHash(chunkPath)
	if err != nil {
		return false, err
	}
	return hash == expectedHash, nil
}

// Cleanup removes chunk files after successful transfer.
func Cleanup(chunksDir string) error {
	return os.RemoveAll(chunksDir)
}
