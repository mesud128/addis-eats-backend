package storage

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// Sentinel storage errors for standard error handling across packages.
var (
	ErrUnsafePath = errors.New("unsafe storage path detected")
	ErrNotFound   = errors.New("file not found")
)

// Store abstracts persistent object storage across local disk and cloud storage (e.g., AWS S3).
// By relying on io.Reader and io.ReadCloser, callers remain completely decoupled from underlying file mechanisms.
type Store interface {
	// Save writes byte content from reader r into storage under key.
	Save(ctx context.Context, key string, r io.Reader) error
	// Open retrieves a readable binary stream for the given key.
	Open(ctx context.Context, key string) (io.ReadCloser, error)
	// Delete removes an object identified by key from persistent storage.
	Delete(ctx context.Context, key string) error
}

// LocalStore implements the Store interface using local filesystem storage.
type LocalStore struct {
	dir string // Base root directory for all uploads
}

// NewLocalStore initializes LocalStore with a cleaned absolute base path.
func NewLocalStore(dir string) *LocalStore {
	return &LocalStore{dir: filepath.Clean(dir)}
}

// keyToPath transforms a storage key into a sharded local file path.
// Path Traversal Defense: Verifies that the computed destination strictly stays within the base directory.
func (s *LocalStore) keyToPath(key string) (string, error) {
	// Require at least two characters for folder sharding.
	if len(key) < 2 {
		return "", ErrUnsafePath
	}

	// Two-character Directory Sharding: Distributes files across subdirectories (e.g., uploads/dishes/7f/7f3a9c...)
	// Prevents filesystem performance degradation caused by tens of thousands of files in a single folder.
	shard := key[:2]
	targetDir := filepath.Join(s.dir, "dishes", shard)
	dst := filepath.Join(targetDir, key)

	// Strict Boundary Verification: Defends against directory traversal attacks (e.g., "../../etc/cron.d").
	cleanDir := s.dir + string(os.PathSeparator)
	if !strings.HasPrefix(dst, cleanDir) {
		return "", ErrUnsafePath
	}

	return dst, nil
}

// Save performs an atomic write using temporary files and os.Rename.
// Prevents corrupted/partially written image files from ever being served if a server crashes mid-upload.
func (s *LocalStore) Save(ctx context.Context, key string, r io.Reader) error {
	dst, err := s.keyToPath(key)
	if err != nil {
		return err
	}

	targetDir := filepath.Dir(dst)
	if err := os.MkdirAll(targetDir, 0755); err != nil {
		return fmt.Errorf("failed to create storage directory: %w", err)
	}

	// Create a temporary file within the target folder to guarantee atomic rename capability on POSIX filesystems.
	tmpFile, err := os.CreateTemp(targetDir, ".upload-*.tmp")
	if err != nil {
		return fmt.Errorf("failed to create temporary file: %w", err)
	}
	tmpName := tmpFile.Name()

	// Stream upload bytes to the temporary file.
	_, copyErr := io.Copy(tmpFile, r)
	closeErr := tmpFile.Close()

	// Clean up temporary file if write or close fails.
	if copyErr != nil {
		_ = os.Remove(tmpName)
		return fmt.Errorf("failed to write upload bytes: %w", copyErr)
	}
	if closeErr != nil {
		_ = os.Remove(tmpName)
		return fmt.Errorf("failed to close temporary file: %w", closeErr)
	}

	// Atomically rename temporary file into the final destination.
	if err := os.Rename(tmpName, dst); err != nil {
		_ = os.Remove(tmpName)
		return fmt.Errorf("failed to move temporary file into place: %w", err)
	}

	return nil
}

// Open locates and opens a file key for reading.
func (s *LocalStore) Open(ctx context.Context, key string) (io.ReadCloser, error) {
	dst, err := s.keyToPath(key)
	if err != nil {
		return nil, err
	}

	f, err := os.Open(dst)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, ErrNotFound
		}
		return nil, err
	}

	return f, nil
}

// Delete removes a file key from disk.
func (s *LocalStore) Delete(ctx context.Context, key string) error {
	dst, err := s.keyToPath(key)
	if err != nil {
		return err
	}

	err = os.Remove(dst)
	if err != nil && !os.IsNotExist(err) {
		return err
	}

	return nil
}

