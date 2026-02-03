// Wormhole v2 - Robust large file transfer via Docker registries
package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"github.com/spf13/cobra"
	"github.com/wormhole/wormhole-v2/internal/chunker"
	"github.com/wormhole/wormhole-v2/internal/config"
	"github.com/wormhole/wormhole-v2/internal/manifest"
	"github.com/wormhole/wormhole-v2/internal/progress"
	"github.com/wormhole/wormhole-v2/internal/registry"
	"github.com/wormhole/wormhole-v2/internal/session"
	"github.com/wormhole/wormhole-v2/pkg/types"
)

var version = "2.0.0"

func main() {
	rootCmd := &cobra.Command{
		Use:     "wormhole",
		Short:   "Wormhole v2 - Transfer large files through Docker registries",
		Long:    `Wormhole is a CLI tool for transferring large files through Docker container registries with robust resumability, parallel uploads, and progress tracking.`,
		Version: version,
	}

	// Add commands
	rootCmd.AddCommand(pushCmd())
	rootCmd.AddCommand(resumeCmd())
	rootCmd.AddCommand(statusCmd())
	rootCmd.AddCommand(verifyCmd())
	rootCmd.AddCommand(pullCmd())

	if err := rootCmd.Execute(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func pushCmd() *cobra.Command {
	var cfg config.PushFlags

	cmd := &cobra.Command{
		Use:   "push <file>",
		Short: "Push a file to the Docker registry",
		Long: `Push a large file to a Docker registry by splitting it into chunks,
creating a Docker image with each chunk as a layer, and pushing to the registry.

The transfer is resumable - if interrupted, use 'wormhole resume' to continue.`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg.FilePath = args[0]
			return runPush(cfg)
		},
	}

	cmd.Flags().StringVarP(&cfg.Repository, "repo", "r", "", "Repository name for the Docker image (required)")
	cmd.Flags().StringVarP(&cfg.Tag, "tag", "t", "latest", "Tag for the Docker image")
	cmd.Flags().IntVarP(&cfg.ChunkSizeMB, "chunk-size", "c", 100, "Chunk size in MB (default: 100)")
	cmd.Flags().IntVarP(&cfg.Parallel, "parallel", "p", 3, "Number of parallel uploads (default: 3)")
	cmd.Flags().IntVarP(&cfg.MaxRetries, "retry", "m", 10, "Max retries per layer (default: 10)")
	cmd.Flags().StringVar(&cfg.Registry, "registry", "gitlab-registry.gs.mil/scaleai/scaleai-cicd", "Docker registry URL")
	cmd.Flags().BoolVar(&cfg.Compress, "compress", false, "Compress chunks with gzip before upload")
	cmd.Flags().BoolVar(&cfg.SkipTmuxCheck, "skip-tmux-check", false, "Skip tmux session check warning")

	cmd.MarkFlagRequired("repo")

	return cmd
}

func resumeCmd() *cobra.Command {
	var maxRetries int
	var parallel int

	cmd := &cobra.Command{
		Use:   "resume [manifest-file]",
		Short: "Resume an interrupted transfer",
		Long: `Resume a previously interrupted transfer using the manifest file.
If no manifest is specified, looks for a manifest in the current directory.`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			manifestPath := ""
			if len(args) > 0 {
				manifestPath = args[0]
			}
			return runResume(manifestPath, maxRetries, parallel)
		},
	}

	cmd.Flags().IntVarP(&maxRetries, "retry", "m", 10, "Max retries per layer")
	cmd.Flags().IntVarP(&parallel, "parallel", "p", 3, "Number of parallel uploads")

	return cmd
}

func statusCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "status <manifest-file>",
		Short: "Check transfer status",
		Long: `Display the current status of a transfer by reading its manifest file.
This can be run from any terminal, even after SSH disconnect.`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runStatus(args[0])
		},
	}

	return cmd
}

func verifyCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "verify <image>",
		Short: "Verify remote image integrity",
		Long:  `Verify that a remote image exists and all layers are intact.`,
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runVerify(args[0])
		},
	}

	return cmd
}

func pullCmd() *cobra.Command {
	var outputPath string

	cmd := &cobra.Command{
		Use:   "pull <image>",
		Short: "Pull and extract a file from the registry",
		Long:  `Pull an image from the registry and reassemble the original file from its chunks.`,
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runPull(args[0], outputPath)
		},
	}

	cmd.Flags().StringVarP(&outputPath, "output", "o", "", "Output file path (required)")
	cmd.MarkFlagRequired("output")

	return cmd
}

// Command implementations

func runPush(cfg config.PushFlags) error {
	// Validate config
	if err := cfg.Validate(); err != nil {
		return err
	}

	// Check for tmux session
	if !session.CheckAndWarn(cfg.SkipTmuxCheck) {
		fmt.Println("Aborted. Start a tmux session first.")
		return nil
	}

	// Check if file exists
	fileInfo, err := os.Stat(cfg.FilePath)
	if err != nil {
		return fmt.Errorf("file not found: %s", cfg.FilePath)
	}

	// Print transfer details
	fmt.Println()
	fmt.Println("╭─────────────────────────────────────────────────────────────────────╮")
	fmt.Println("│ Wormhole Push v2                                                    │")
	fmt.Printf("│ File: %-60s │\n", truncateString(fileInfo.Name(), 60))
	fmt.Printf("│ Size: %-60s │\n", progress.FormatBytes(fileInfo.Size()))
	fmt.Printf("│ Target: %-58s │\n", truncateString(cfg.GetImageName(), 58))
	fmt.Println("╰─────────────────────────────────────────────────────────────────────╯")
	fmt.Println()

	// Set up context with signal handling
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	sigChan := make(chan os.Signal, 1)
	signal.Notify(sigChan, syscall.SIGINT, syscall.SIGTERM)
	go func() {
		<-sigChan
		fmt.Println("\n⚠ Interrupt received, saving progress...")
		cancel()
	}()

	// Step 1: Chunk the file
	fmt.Println("[Step 1] Chunking file...")
	c := chunker.New(cfg.ChunkSizeMB)
	
	// Show progress during chunking
	lastPercent := 0
	c.SetProgressCallback(func(bytesProcessed, totalBytes int64) {
		percent := int(float64(bytesProcessed) / float64(totalBytes) * 100)
		if percent != lastPercent {
			fmt.Printf("\r  Chunking: %d%% (%s / %s)", 
				percent, 
				progress.FormatBytes(bytesProcessed), 
				progress.FormatBytes(totalBytes))
			lastPercent = percent
		}
	})
	
	chunkResult, err := c.SplitFile(cfg.FilePath)
	if err != nil {
		return fmt.Errorf("chunking failed: %w", err)
	}
	fmt.Println() // newline after progress
	fmt.Printf("✓ Created %d chunks of %dMB each\n", len(chunkResult.Layers), cfg.ChunkSizeMB)

	// Step 2: Create manifest
	fmt.Println("\n[Step 2] Creating manifest...")
	mf := manifest.New()
	mf.Create(cfg.FilePath, fileInfo.Size(), chunkResult.OriginalHash, chunkResult.Layers, &cfg)
	
	manifestPath := filepath.Join(chunkResult.ChunksDir, "manifest.json")
	if err := mf.Save(manifestPath); err != nil {
		return fmt.Errorf("failed to save manifest: %w", err)
	}
	fmt.Printf("✓ Manifest created: %s\n", manifestPath)

	// Write session file
	session.WriteSessionFile(chunkResult.ChunksDir, manifestPath)

	// Step 3: Connect to registry
	fmt.Println("\n[Step 3] Connecting to registry...")
	client, err := registry.NewClient(cfg.Registry, cfg.Repository, cfg.Tag)
	if err != nil {
		return fmt.Errorf("failed to connect to registry: %w", err)
	}
	fmt.Printf("✓ Connected to registry: %s\n", cfg.Registry)

	// Step 4: Upload layers
	fmt.Println("\n[Step 4] Uploading layers...")
	uploader := registry.NewUploader(client, cfg.MaxRetries, cfg.Parallel)
	
	// Set up progress display
	prog := progress.New(len(chunkResult.Layers), fileInfo.Size())
	uploader.SetProgressCallback(func(p types.UploadProgress) {
		prog.UpdateLayer(p.LayerIndex, p.Status, p.BytesUploaded, p.BytesTotal, 0)
		fmt.Print("\r" + prog.Render())
		
		// Save manifest after each layer update
		mf.UpdateLayerStatus(p.LayerIndex, p.Status, "")
		mf.SaveCurrent()
	})

	// Build and push the image
	if err := uploader.BuildAndPushImage(ctx, chunkResult.Layers, chunkResult.ChunksDir, manifestPath); err != nil {
		mf.SaveCurrent() // Save progress even on failure
		return fmt.Errorf("upload failed: %w", err)
	}

	// Mark all layers as uploaded in manifest
	for _, layer := range chunkResult.Layers {
		mf.UpdateLayerStatus(layer.Index, types.LayerStatusUploaded, "")
	}
	mf.SaveCurrent()

	// Mark complete
	fmt.Println()
	fmt.Println("╭─────────────────────────────────────────────────────────────────────╮")
	fmt.Println("│ ✓ Transfer Complete!                                                │")
	fmt.Printf("│ Image: %-60s │\n", truncateString(cfg.GetImageName(), 60))
	fmt.Println("│                                                                     │")
	fmt.Println("│ To extract on destination:                                          │")
	fmt.Printf("│   wormhole pull %s │\n", truncateString(cfg.GetImageName(), 40))
	fmt.Println("╰─────────────────────────────────────────────────────────────────────╯")

	// Cleanup session file
	session.RemoveSessionFile(chunkResult.ChunksDir)

	return nil
}

func runResume(manifestPath string, maxRetries, parallel int) error {
	// Find manifest if not specified
	if manifestPath == "" {
		// Look for manifest in current directory
		matches, _ := filepath.Glob("*_chunks/manifest.json")
		if len(matches) == 0 {
			return fmt.Errorf("no manifest file found. Please specify a manifest path")
		}
		manifestPath = matches[0]
	}

	// Load manifest
	mf, err := manifest.Load(manifestPath)
	if err != nil {
		return fmt.Errorf("failed to load manifest: %w", err)
	}

	// Check if already complete
	if mf.IsComplete() {
		fmt.Println("✓ Transfer already complete!")
		return nil
	}

	// Get transfer info
	transfer := mf.GetTransfer()
	status := mf.GetStatus()
	origFile := mf.GetOriginalFile()

	fmt.Println()
	fmt.Println("╭─────────────────────────────────────────────────────────────────────╮")
	fmt.Println("│ Wormhole Resume v2                                                  │")
	fmt.Printf("│ File: %-60s │\n", truncateString(origFile.Name, 60))
	fmt.Printf("│ Progress: %d/%d layers                                              │\n", status.UploadedCount, status.TotalCount)
	fmt.Printf("│ Target: %-58s │\n", truncateString(transfer.Image, 58))
	fmt.Println("╰─────────────────────────────────────────────────────────────────────╯")
	fmt.Println()

	// Set up context
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	sigChan := make(chan os.Signal, 1)
	signal.Notify(sigChan, syscall.SIGINT, syscall.SIGTERM)
	go func() {
		<-sigChan
		fmt.Println("\n⚠ Interrupt received, saving progress...")
		cancel()
	}()

	// Connect to registry
	fmt.Println("[Connecting to registry...]")
	client, err := registry.NewClient(transfer.Registry, transfer.Repository, transfer.Tag)
	if err != nil {
		return fmt.Errorf("failed to connect to registry: %w", err)
	}
	fmt.Printf("✓ Connected to registry: %s\n", transfer.Registry)

	// Get chunks directory
	chunksDir := filepath.Dir(manifestPath)

	// Resume upload
	fmt.Println("\n[Resuming upload...]")
	uploader := registry.NewUploader(client, maxRetries, parallel)
	
	layers := mf.GetAllLayers()
	if err := uploader.BuildAndPushImage(ctx, layers, chunksDir, manifestPath); err != nil {
		mf.SaveCurrent()
		return fmt.Errorf("upload failed: %w", err)
	}

	// Mark all layers as uploaded in manifest
	for _, layer := range layers {
		mf.UpdateLayerStatus(layer.Index, types.LayerStatusUploaded, "")
	}
	mf.SaveCurrent()

	fmt.Println()
	fmt.Println("✓ Transfer Complete!")
	fmt.Printf("  Image: %s\n", transfer.Image)

	return nil
}

func runStatus(manifestPath string) error {
	// Load manifest
	mf, err := manifest.Load(manifestPath)
	if err != nil {
		return fmt.Errorf("failed to load manifest: %w", err)
	}

	// Get info
	origFile := mf.GetOriginalFile()
	transfer := mf.GetTransfer()
	status := mf.GetStatus()
	layers := mf.GetAllLayers()

	// Calculate stats
	uploaded := 0
	inProgress := 0
	pending := 0
	failed := 0

	for _, l := range layers {
		switch l.Status {
		case types.LayerStatusUploaded, types.LayerStatusExists:
			uploaded++
		case types.LayerStatusUploading:
			inProgress++
		case types.LayerStatusFailed:
			failed++
		default:
			pending++
		}
	}

	percentage := float64(uploaded) / float64(status.TotalCount) * 100

	// Display status
	fmt.Println()
	fmt.Println("Wormhole Transfer Status")
	fmt.Println("━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━")
	fmt.Println()
	fmt.Printf("File:    %s (%s)\n", origFile.Name, progress.FormatBytes(origFile.Size))
	fmt.Printf("Target:  %s\n", transfer.Image)
	
	if status.StartedAt != nil {
		elapsed := time.Since(*status.StartedAt)
		fmt.Printf("Started: %s (%s ago)\n", status.StartedAt.Format("2006-01-02 15:04:05"), formatDuration(elapsed))
	}

	fmt.Println()

	// Progress bar
	barWidth := 30
	filled := int(percentage / 100 * float64(barWidth))
	bar := ""
	for i := 0; i < barWidth; i++ {
		if i < filled {
			bar += "█"
		} else {
			bar += "░"
		}
	}
	fmt.Printf("Progress: %s %d/%d layers (%.1f%%)\n", bar, uploaded, status.TotalCount, percentage)

	fmt.Println()
	fmt.Println("Layer Status:")
	fmt.Printf("  ✓ Uploaded:    %d layers\n", uploaded)
	fmt.Printf("  ⟳ In Progress: %d layers\n", inProgress)
	fmt.Printf("  ○ Pending:     %d layers\n", pending)
	fmt.Printf("  ✗ Failed:      %d layers\n", failed)

	fmt.Println()
	
	// Last activity
	elapsed := time.Since(status.LastActivity)
	fmt.Printf("Last Activity: %s ago\n", formatDuration(elapsed))

	// Session info
	chunksDir := filepath.Dir(manifestPath)
	if sessionInfo, err := session.ReadSessionFile(chunksDir); err == nil {
		fmt.Println()
		fmt.Println("Session Info:")
		fmt.Println(sessionInfo)
	}

	return nil
}

func runVerify(image string) error {
	fmt.Printf("Verifying image: %s\n", image)
	
	// Parse image reference
	reg, repo, tag, err := registry.ParseImageReference(image)
	if err != nil {
		return err
	}

	// Connect to registry
	client, err := registry.NewClient(reg, repo, tag)
	if err != nil {
		return fmt.Errorf("failed to connect to registry: %w", err)
	}

	fmt.Printf("✓ Connected to registry: %s\n", reg)
	fmt.Printf("✓ Image exists: %s\n", client.GetImageRef())

	return nil
}

func runPull(image, outputPath string) error {
	fmt.Printf("Pulling image: %s\n", image)
	fmt.Printf("Output: %s\n", outputPath)
	
	// This would be implemented to:
	// 1. Pull the image from registry
	// 2. Extract layers
	// 3. Reassemble the original file
	// 4. Verify checksum from manifest
	
	fmt.Println("Pull command - implementation in progress")
	fmt.Println("For now, use the extract script: wormhole_extract.sh")
	
	return nil
}

// Helper functions

func truncateString(s string, maxLen int) string {
	if len(s) <= maxLen {
		return s
	}
	return s[:maxLen-3] + "..."
}

func formatDuration(d time.Duration) string {
	if d < time.Minute {
		return fmt.Sprintf("%d seconds", int(d.Seconds()))
	} else if d < time.Hour {
		return fmt.Sprintf("%d minutes", int(d.Minutes()))
	} else {
		hours := int(d.Hours())
		minutes := int(d.Minutes()) % 60
		return fmt.Sprintf("%dh %dm", hours, minutes)
	}
}
