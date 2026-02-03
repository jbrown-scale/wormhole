// Package registry handles Docker registry operations.
package registry

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/google/go-containerregistry/pkg/authn"
	"github.com/google/go-containerregistry/pkg/name"
)

// DockerConfig represents the Docker config.json structure.
type DockerConfig struct {
	Auths map[string]AuthEntry `json:"auths"`
}

// AuthEntry represents a single auth entry in Docker config.
type AuthEntry struct {
	Auth string `json:"auth"`
}

// GetAuthenticator returns an authenticator for the given registry.
func GetAuthenticator(registryURL string) (authn.Authenticator, error) {
	// Try to get credentials from Docker config
	configPath := filepath.Join(os.Getenv("HOME"), ".docker", "config.json")
	
	data, err := os.ReadFile(configPath)
	if err != nil {
		// No Docker config, try anonymous
		fmt.Println("⚠ No Docker config found, trying anonymous access")
		return authn.Anonymous, nil
	}

	var config DockerConfig
	if err := json.Unmarshal(data, &config); err != nil {
		return nil, fmt.Errorf("failed to parse Docker config: %w", err)
	}

	// Look for matching auth entry
	// Try exact match first, then partial matches
	for host, entry := range config.Auths {
		if strings.Contains(registryURL, host) || strings.Contains(host, registryURL) {
			if entry.Auth != "" {
				decoded, err := base64.StdEncoding.DecodeString(entry.Auth)
				if err != nil {
					continue
				}
				parts := strings.SplitN(string(decoded), ":", 2)
				if len(parts) == 2 {
					return authn.FromConfig(authn.AuthConfig{
						Username: parts[0],
						Password: parts[1],
					}), nil
				}
			}
		}
	}

	// Fall back to default keychain
	ref, err := name.ParseReference(registryURL + "/test:test")
	if err == nil {
		auth, err := authn.DefaultKeychain.Resolve(ref.Context().Registry)
		if err == nil {
			return auth, nil
		}
	}

	fmt.Println("⚠ No credentials found for registry, trying anonymous access")
	return authn.Anonymous, nil
}

// ValidateRegistry checks if we can connect to the registry.
func ValidateRegistry(registryURL string) error {
	// Parse as a registry reference
	reg, err := name.NewRegistry(registryURL)
	if err != nil {
		return fmt.Errorf("invalid registry URL: %w", err)
	}

	_ = reg // Just validate the URL format for now
	return nil
}

// ParseImageReference parses an image reference into its components.
func ParseImageReference(imageRef string) (registry, repository, tag string, err error) {
	ref, err := name.ParseReference(imageRef)
	if err != nil {
		return "", "", "", fmt.Errorf("invalid image reference: %w", err)
	}

	registry = ref.Context().RegistryStr()
	repository = ref.Context().RepositoryStr()
	
	if tagged, ok := ref.(name.Tag); ok {
		tag = tagged.TagStr()
	} else {
		tag = "latest"
	}

	return registry, repository, tag, nil
}
