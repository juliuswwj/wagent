package file

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/anthropics/wagent/internal/config"
	"github.com/anthropics/wagent/internal/store"
)

// Service handles file operations with permission and path security.
type Service struct {
	roots []config.FileRoot
	store *store.Store
}

// NewService creates a file service.
func NewService(roots []config.FileRoot, s *store.Store) *Service {
	return &Service{roots: roots, store: s}
}

// FileInfo describes a file or directory entry.
type FileInfo struct {
	Name    string `json:"name"`
	Path    string `json:"path"`
	IsDir   bool   `json:"is_dir"`
	Size    int64  `json:"size"`
	ModTime int64  `json:"mod_time"`
}

// Root describes a browsable root directory.
type Root struct {
	Name string `json:"name"`
	Path string `json:"path"`
}

// ListRoots returns the available root directories for a user.
func (s *Service) ListRoots(ctx context.Context, userID string) ([]Root, error) {
	perms, err := s.store.GetFilePermissions(ctx, userID)
	if err != nil {
		return nil, err
	}

	// If user has no explicit permissions, admin gets all roots
	if len(perms) == 0 {
		// Return all roots (admin fallback will be handled by caller)
		var roots []Root
		for _, r := range s.roots {
			roots = append(roots, Root{Name: r.Name, Path: r.Path})
		}
		return roots, nil
	}

	// Filter roots to only those the user has permission for
	var roots []Root
	for _, r := range s.roots {
		for _, p := range perms {
			if strings.HasPrefix(r.Path, p.PathPrefix) || strings.HasPrefix(p.PathPrefix, r.Path) {
				roots = append(roots, Root{Name: r.Name, Path: r.Path})
				break
			}
		}
	}
	return roots, nil
}

// Browse lists files in a directory.
func (s *Service) Browse(ctx context.Context, userID, dirPath string) ([]FileInfo, error) {
	absPath, err := s.resolvePath(dirPath)
	if err != nil {
		return nil, err
	}
	if err := s.checkPermission(ctx, userID, absPath, "read"); err != nil {
		return nil, err
	}

	entries, err := os.ReadDir(absPath)
	if err != nil {
		return nil, fmt.Errorf("read dir: %w", err)
	}

	var files []FileInfo
	for _, e := range entries {
		info, err := e.Info()
		if err != nil {
			continue
		}
		files = append(files, FileInfo{
			Name:    e.Name(),
			Path:    filepath.Join(dirPath, e.Name()),
			IsDir:   e.IsDir(),
			Size:    info.Size(),
			ModTime: info.ModTime().Unix(),
		})
	}
	return files, nil
}

// Rename renames a file or directory.
func (s *Service) Rename(ctx context.Context, userID, path, newName string) error {
	absPath, err := s.resolvePath(path)
	if err != nil {
		return err
	}
	if err := s.checkPermission(ctx, userID, absPath, "write"); err != nil {
		return err
	}

	// Validate new name (no slashes, no path traversal)
	if strings.ContainsAny(newName, "/\\") || newName == ".." || newName == "." || newName == "" {
		return fmt.Errorf("invalid file name: %q", newName)
	}

	newPath := filepath.Join(filepath.Dir(absPath), newName)
	return os.Rename(absPath, newPath)
}

// Move moves files to a destination directory.
func (s *Service) Move(ctx context.Context, userID string, paths []string, destDir string) error {
	absDest, err := s.resolvePath(destDir)
	if err != nil {
		return err
	}
	if err := s.checkPermission(ctx, userID, absDest, "write"); err != nil {
		return err
	}

	// Verify dest is a directory
	info, err := os.Stat(absDest)
	if err != nil || !info.IsDir() {
		return fmt.Errorf("destination is not a directory: %s", destDir)
	}

	for _, p := range paths {
		absSrc, err := s.resolvePath(p)
		if err != nil {
			return err
		}
		if err := s.checkPermission(ctx, userID, absSrc, "write"); err != nil {
			return err
		}
		newPath := filepath.Join(absDest, filepath.Base(absSrc))
		if err := os.Rename(absSrc, newPath); err != nil {
			return fmt.Errorf("move %s: %w", p, err)
		}
	}
	return nil
}

// Delete removes files or directories.
func (s *Service) Delete(ctx context.Context, userID string, paths []string) error {
	for _, p := range paths {
		absPath, err := s.resolvePath(p)
		if err != nil {
			return err
		}
		if err := s.checkPermission(ctx, userID, absPath, "delete"); err != nil {
			return err
		}
		if err := os.RemoveAll(absPath); err != nil {
			return fmt.Errorf("delete %s: %w", p, err)
		}
	}
	return nil
}

// ReadFile reads a file (or a chunk of it).
func (s *Service) ReadFile(ctx context.Context, userID, path string, offset, limit int64) ([]byte, int64, error) {
	absPath, err := s.resolvePath(path)
	if err != nil {
		return nil, 0, err
	}
	if err := s.checkPermission(ctx, userID, absPath, "read"); err != nil {
		return nil, 0, err
	}

	f, err := os.Open(absPath)
	if err != nil {
		return nil, 0, err
	}
	defer f.Close()

	info, err := f.Stat()
	if err != nil {
		return nil, 0, err
	}
	totalSize := info.Size()

	if offset > 0 {
		f.Seek(offset, io.SeekStart)
	}

	readSize := totalSize - offset
	if limit > 0 && limit < readSize {
		readSize = limit
	}
	// Cap chunk at 1MB
	const maxChunk = 1 << 20
	if readSize > maxChunk {
		readSize = maxChunk
	}

	data := make([]byte, readSize)
	n, err := io.ReadFull(f, data)
	if err != nil && err != io.ErrUnexpectedEOF && err != io.EOF {
		return nil, 0, err
	}
	return data[:n], totalSize, nil
}

// WriteFile writes data to a file (creates or appends).
func (s *Service) WriteFile(ctx context.Context, userID, path string, data []byte, append_ bool) error {
	absPath, err := s.resolvePath(path)
	if err != nil {
		return err
	}
	if err := s.checkPermission(ctx, userID, absPath, "write"); err != nil {
		return err
	}

	flag := os.O_CREATE | os.O_WRONLY
	if append_ {
		flag |= os.O_APPEND
	} else {
		flag |= os.O_TRUNC
	}

	// Ensure parent directory exists
	os.MkdirAll(filepath.Dir(absPath), 0755)

	f, err := os.OpenFile(absPath, flag, 0644)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = f.Write(data)
	return err
}

// resolvePath resolves a user-provided path to an absolute filesystem path,
// ensuring it falls within a configured root directory (prevents traversal).
func (s *Service) resolvePath(userPath string) (string, error) {
	// Clean the path
	cleaned := filepath.Clean(userPath)
	if !filepath.IsAbs(cleaned) {
		return "", fmt.Errorf("path must be absolute: %s", userPath)
	}

	// Check that it's under a configured root
	for _, root := range s.roots {
		rootAbs := filepath.Clean(root.Path)
		if strings.HasPrefix(cleaned, rootAbs+"/") || cleaned == rootAbs {
			// Resolve symlinks and verify it's still under root
			real, err := filepath.EvalSymlinks(cleaned)
			if err != nil {
				// File might not exist yet (for write), check parent
				parent := filepath.Dir(cleaned)
				realParent, err2 := filepath.EvalSymlinks(parent)
				if err2 != nil {
					return cleaned, nil // trust the clean path
				}
				if strings.HasPrefix(realParent, rootAbs) || realParent == rootAbs {
					return cleaned, nil
				}
				return "", fmt.Errorf("path escapes root via symlink: %s", userPath)
			}
			if strings.HasPrefix(real, rootAbs) || real == rootAbs {
				return real, nil
			}
			return "", fmt.Errorf("path escapes root via symlink: %s", userPath)
		}
	}
	return "", fmt.Errorf("path not under any configured root: %s", userPath)
}

// checkPermission verifies the user has the given action permission for the path.
func (s *Service) checkPermission(ctx context.Context, userID, absPath, action string) error {
	perms, err := s.store.GetFilePermissions(ctx, userID)
	if err != nil {
		return err
	}

	// If no permissions defined, allow (admin-mode / no restrictions configured)
	if len(perms) == 0 {
		return nil
	}

	for _, p := range perms {
		prefix := filepath.Clean(p.PathPrefix)
		if strings.HasPrefix(absPath, prefix+"/") || absPath == prefix {
			for _, a := range p.Actions {
				if a == action {
					return nil
				}
			}
		}
	}
	return fmt.Errorf("permission denied: %s on %s", action, absPath)
}

// Stat returns info about a file.
func (s *Service) Stat(ctx context.Context, userID, path string) (*FileInfo, error) {
	absPath, err := s.resolvePath(path)
	if err != nil {
		return nil, err
	}
	if err := s.checkPermission(ctx, userID, absPath, "read"); err != nil {
		return nil, err
	}

	info, err := os.Stat(absPath)
	if err != nil {
		return nil, err
	}
	return &FileInfo{
		Name:    info.Name(),
		Path:    path,
		IsDir:   info.IsDir(),
		Size:    info.Size(),
		ModTime: info.ModTime().Unix(),
	}, nil
}

// IsTextFile returns true if the file appears to be text based on extension.
func IsTextFile(name string) bool {
	textExts := map[string]bool{
		".txt": true, ".md": true, ".json": true, ".yaml": true, ".yml": true,
		".xml": true, ".html": true, ".css": true, ".js": true, ".ts": true,
		".go": true, ".py": true, ".rs": true, ".java": true, ".c": true,
		".h": true, ".cpp": true, ".sh": true, ".bash": true, ".toml": true,
		".ini": true, ".cfg": true, ".conf": true, ".log": true, ".csv": true,
		".dart": true, ".swift": true, ".kt": true, ".rb": true, ".php": true,
		".sql": true, ".env": true, ".gitignore": true, ".dockerfile": true,
	}
	ext := strings.ToLower(filepath.Ext(name))
	return textExts[ext]
}

// IsMediaFile returns true if the file is an audio/video file.
func IsMediaFile(name string) bool {
	mediaExts := map[string]bool{
		".mp4": true, ".mkv": true, ".avi": true, ".mov": true, ".wmv": true,
		".flv": true, ".webm": true, ".mp3": true, ".wav": true, ".flac": true,
		".aac": true, ".ogg": true, ".m4a": true, ".wma": true, ".m4v": true,
	}
	ext := strings.ToLower(filepath.Ext(name))
	return mediaExts[ext]
}

// MimeType returns a MIME type for common file extensions.
func MimeType(name string) string {
	mimes := map[string]string{
		".mp4": "video/mp4", ".mkv": "video/x-matroska", ".avi": "video/x-msvideo",
		".mov": "video/quicktime", ".webm": "video/webm", ".m4v": "video/mp4",
		".mp3": "audio/mpeg", ".wav": "audio/wav", ".flac": "audio/flac",
		".aac": "audio/aac", ".ogg": "audio/ogg", ".m4a": "audio/mp4",
		".png": "image/png", ".jpg": "image/jpeg", ".jpeg": "image/jpeg",
		".gif": "image/gif", ".webp": "image/webp", ".svg": "image/svg+xml",
		".pdf": "application/pdf", ".json": "application/json",
		".html": "text/html", ".css": "text/css", ".js": "text/javascript",
	}
	ext := strings.ToLower(filepath.Ext(name))
	if m, ok := mimes[ext]; ok {
		return m
	}
	return "application/octet-stream"
}

// ResolveForServe resolves a path and verifies read permission, returning
// the absolute filesystem path. Used by the media handler for HTTP serving.
func (s *Service) ResolveForServe(ctx context.Context, userID, path string) (string, error) {
	absPath, err := s.resolvePath(path)
	if err != nil {
		return "", err
	}
	if err := s.checkPermission(ctx, userID, absPath, "read"); err != nil {
		return "", err
	}
	return absPath, nil
}
