// Package registry provides a client for OCI registry operations.
package registry

import (
	"fmt"

	"github.com/google/go-containerregistry/pkg/authn"
	"github.com/google/go-containerregistry/pkg/name"
	"github.com/google/go-containerregistry/pkg/v1/remote"
)

// Client handles registry operations.
type Client struct {
	registry   string
	repository string
	tag        string
	auth       authn.Authenticator
	repoRef    name.Repository
}

// NewClient creates a new registry client.
func NewClient(registry, repository, tag string) (*Client, error) {
	// Get authenticator
	auth, err := GetAuthenticator(registry)
	if err != nil {
		return nil, fmt.Errorf("failed to get authenticator: %w", err)
	}

	// Parse repository reference
	repoStr := fmt.Sprintf("%s/%s", registry, repository)
	repoRef, err := name.NewRepository(repoStr)
	if err != nil {
		return nil, fmt.Errorf("invalid repository: %w", err)
	}

	return &Client{
		registry:   registry,
		repository: repository,
		tag:        tag,
		auth:       auth,
		repoRef:    repoRef,
	}, nil
}

// GetImageRef returns the full image reference.
func (c *Client) GetImageRef() string {
	return fmt.Sprintf("%s/%s:%s", c.registry, c.repository, c.tag)
}

// CheckLayerExists checks if a layer with the given digest already exists.
func (c *Client) CheckLayerExists(digest string) (bool, error) {
	// Use the go-containerregistry library to check blob existence
	ref, err := name.NewDigest(fmt.Sprintf("%s/%s@%s", c.registry, c.repository, digest))
	if err != nil {
		return false, nil // Invalid digest format, assume doesn't exist
	}

	_, err = remote.Layer(ref, remote.WithAuth(c.auth))
	if err != nil {
		// Layer doesn't exist or error accessing
		return false, nil
	}

	return true, nil
}

// CheckExistingLayers checks which layers already exist on the registry.
// Returns a map of digest -> exists.
func (c *Client) CheckExistingLayers(digests []string) (map[string]bool, error) {
	result := make(map[string]bool)
	
	for _, digest := range digests {
		if digest == "" {
			continue
		}
		exists, err := c.CheckLayerExists(digest)
		if err != nil {
			// Log but continue
			fmt.Printf("⚠ Error checking layer %s: %v\n", digest[:12], err)
			result[digest] = false
			continue
		}
		result[digest] = exists
	}

	return result, nil
}

// GetRemoteOptions returns the remote options for registry operations.
func (c *Client) GetRemoteOptions() []remote.Option {
	return []remote.Option{
		remote.WithAuth(c.auth),
	}
}

// GetAuth returns the authenticator.
func (c *Client) GetAuth() authn.Authenticator {
	return c.auth
}

// GetRepoRef returns the repository reference.
func (c *Client) GetRepoRef() name.Repository {
	return c.repoRef
}

// GetTag returns the tag.
func (c *Client) GetTag() string {
	return c.tag
}
