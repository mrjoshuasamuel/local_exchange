package files

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// FileInfo holds metadata about a file or directory.
type FileInfo struct {
	Name    string    `json:"name"`
	Path    string    `json:"path"`
	Size    int64     `json:"size"`
	IsDir   bool      `json:"is_dir"`
	ModTime time.Time `json:"mod_time"`
}

// Service provides safe file operations rooted in a base directory.
type Service struct {
	root string
}

func NewService(root string) (*Service, error) {
	absRoot, err := filepath.Abs(root)
	if err != nil {
		return nil, fmt.Errorf("resolve root path: %w", err)
	}
	absRoot = filepath.Clean(absRoot)

	info, err := os.Stat(absRoot)
	if err != nil {
		return nil, fmt.Errorf("stat root: %w", err)
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("root is not a directory: %s", absRoot)
	}

	return &Service{root: absRoot}, nil
}

// resolve validates and resolves a relative path to an absolute path within root.
// Returns an error if the path escapes the root directory.
func (s *Service) resolve(subpath string) (string, error) {
	// Normalize separators and clean
	subpath = filepath.FromSlash(subpath)
	joined := filepath.Join(s.root, subpath)
	abs, err := filepath.Abs(joined)
	if err != nil {
		return "", fmt.Errorf("resolve path: %w", err)
	}
	abs = filepath.Clean(abs)

	// Ensure the resolved path is within root
	// Must either be the root itself or start with root + separator
	if abs != s.root && !strings.HasPrefix(abs, s.root+string(filepath.Separator)) {
		return "", fmt.Errorf("path traversal blocked: %s", subpath)
	}

	// Reject symlinks that point outside root
	real, err := filepath.EvalSymlinks(abs)
	if err != nil {
		// File might not exist yet (for writes/mkdir), walk up to find an existing ancestor
		if !os.IsNotExist(err) {
			return "", fmt.Errorf("eval symlinks: %w", err)
		}
		ancestor := filepath.Dir(abs)
		for ancestor != s.root {
			if _, statErr := os.Stat(ancestor); statErr == nil {
				break
			}
			ancestor = filepath.Dir(ancestor)
		}
		ancestorReal, err := filepath.EvalSymlinks(ancestor)
		if err != nil {
			return "", fmt.Errorf("eval ancestor symlinks: %w", err)
		}
		if ancestorReal != s.root && !strings.HasPrefix(ancestorReal, s.root+string(filepath.Separator)) {
			return "", fmt.Errorf("path traversal via symlink blocked: %s", subpath)
		}
		return abs, nil
	}
	if real != s.root && !strings.HasPrefix(real, s.root+string(filepath.Separator)) {
		return "", fmt.Errorf("path traversal via symlink blocked: %s", subpath)
	}

	return abs, nil
}

// List returns the contents of a directory.
func (s *Service) List(subpath string) ([]FileInfo, error) {
	absPath, err := s.resolve(subpath)
	if err != nil {
		return nil, err
	}

	entries, err := os.ReadDir(absPath)
	if err != nil {
		return nil, fmt.Errorf("read directory: %w", err)
	}

	relBase, err := filepath.Rel(s.root, absPath)
	if err != nil {
		relBase = subpath
	}

	var files []FileInfo
	for _, entry := range entries {
		info, err := entry.Info()
		if err != nil {
			continue
		}
		relPath := filepath.Join(relBase, entry.Name())
		files = append(files, FileInfo{
			Name:    entry.Name(),
			Path:    filepath.ToSlash(relPath),
			Size:    info.Size(),
			IsDir:   entry.IsDir(),
			ModTime: info.ModTime(),
		})
	}

	return files, nil
}

// Stat returns info about a single file or directory.
func (s *Service) Stat(subpath string) (FileInfo, error) {
	absPath, err := s.resolve(subpath)
	if err != nil {
		return FileInfo{}, err
	}

	info, err := os.Stat(absPath)
	if err != nil {
		return FileInfo{}, fmt.Errorf("stat: %w", err)
	}

	relPath, err := filepath.Rel(s.root, absPath)
	if err != nil {
		relPath = subpath
	}

	return FileInfo{
		Name:    info.Name(),
		Path:    filepath.ToSlash(relPath),
		Size:    info.Size(),
		IsDir:   info.IsDir(),
		ModTime: info.ModTime(),
	}, nil
}

// Read opens a file for reading.
func (s *Service) Read(subpath string) (io.ReadCloser, FileInfo, error) {
	absPath, err := s.resolve(subpath)
	if err != nil {
		return nil, FileInfo{}, err
	}

	info, err := os.Stat(absPath)
	if err != nil {
		return nil, FileInfo{}, fmt.Errorf("stat: %w", err)
	}
	if info.IsDir() {
		return nil, FileInfo{}, fmt.Errorf("cannot read a directory")
	}

	f, err := os.Open(absPath)
	if err != nil {
		return nil, FileInfo{}, fmt.Errorf("open file: %w", err)
	}

	relPath, _ := filepath.Rel(s.root, absPath)
	fi := FileInfo{
		Name:    info.Name(),
		Path:    filepath.ToSlash(relPath),
		Size:    info.Size(),
		IsDir:   false,
		ModTime: info.ModTime(),
	}

	return f, fi, nil
}

// Write creates or overwrites a file, streaming from the reader.
func (s *Service) Write(subpath string, r io.Reader, maxSize int64) error {
	absPath, err := s.resolve(subpath)
	if err != nil {
		return err
	}

	// Ensure parent directory exists
	dir := filepath.Dir(absPath)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("create parent directory: %w", err)
	}

	// Write to temp file then rename for atomicity
	tmp, err := os.CreateTemp(dir, ".lx-upload-*")
	if err != nil {
		return fmt.Errorf("create temp file: %w", err)
	}
	tmpName := tmp.Name()
	defer func() {
		tmp.Close()
		os.Remove(tmpName) // clean up on error
	}()

	limited := io.LimitReader(r, maxSize+1) // +1 to detect overflow
	n, err := io.Copy(tmp, limited)
	if err != nil {
		return fmt.Errorf("write file: %w", err)
	}
	if n > maxSize {
		return fmt.Errorf("file exceeds maximum size of %d bytes", maxSize)
	}

	if err := tmp.Close(); err != nil {
		return fmt.Errorf("close temp file: %w", err)
	}

	if err := os.Rename(tmpName, absPath); err != nil {
		return fmt.Errorf("rename temp file: %w", err)
	}

	return nil
}

// Delete removes a file or empty directory.
func (s *Service) Delete(subpath string) error {
	absPath, err := s.resolve(subpath)
	if err != nil {
		return err
	}

	// Prevent deleting the root
	if absPath == s.root {
		return fmt.Errorf("cannot delete root directory")
	}

	return os.Remove(absPath)
}

// Mkdir creates a directory.
func (s *Service) Mkdir(subpath string) error {
	absPath, err := s.resolve(subpath)
	if err != nil {
		return err
	}

	return os.MkdirAll(absPath, 0o755)
}
