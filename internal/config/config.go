// Package config contains configuration types and defaults.
package config

const (
	// DefaultRegistry is the default Docker registry URL.
	DefaultRegistry = "gitlab-registry.gs.mil/scaleai/scaleai-cicd"

	// DefaultChunkSizeMB is the default chunk size in megabytes.
	DefaultChunkSizeMB = 100

	// MinChunkSizeMB is the minimum allowed chunk size.
	MinChunkSizeMB = 50

	// MaxChunkSizeMB is the maximum recommended chunk size.
	MaxChunkSizeMB = 250

	// DefaultParallel is the default number of parallel uploads.
	DefaultParallel = 3

	// DefaultMaxRetries is the default max retries per layer.
	DefaultMaxRetries = 10

	// MaxBackoffSeconds is the maximum backoff time between retries.
	MaxBackoffSeconds = 120

	// ManifestVersion is the current manifest format version.
	ManifestVersion = "2.0"
)

// PushFlags contains CLI flags for the push command.
type PushFlags struct {
	FilePath      string
	Registry      string
	Repository    string
	Tag           string
	ChunkSizeMB   int
	Parallel      int
	MaxRetries    int
	Compress      bool
	SkipTmuxCheck bool
}

// Validate validates the push configuration.
func (p *PushFlags) Validate() error {
	if p.FilePath == "" {
		return ErrNoFilePath
	}
	if p.Repository == "" {
		return ErrNoRepository
	}
	if p.ChunkSizeMB < MinChunkSizeMB {
		return ErrChunkTooSmall
	}
	if p.ChunkSizeMB > MaxChunkSizeMB {
		// Warning but not error - allow larger chunks
	}
	if p.Parallel < 1 {
		p.Parallel = 1
	}
	if p.Parallel > 10 {
		p.Parallel = 10
	}
	if p.MaxRetries < 1 {
		p.MaxRetries = 1
	}
	return nil
}

// GetImageName returns the full image name.
func (p *PushFlags) GetImageName() string {
	return p.Registry + "/" + p.Repository + ":" + p.Tag
}

// Errors
type ConfigError string

func (e ConfigError) Error() string { return string(e) }

const (
	ErrNoFilePath    = ConfigError("file path is required")
	ErrNoRepository  = ConfigError("repository name is required")
	ErrChunkTooSmall = ConfigError("chunk size must be at least 50MB")
)
