package file

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/anthropics/wagent/internal/config"
	"github.com/anthropics/wagent/internal/model"
	"github.com/anthropics/wagent/internal/store"
)

func newTestService(t *testing.T) (*Service, string) {
	t.Helper()
	root := t.TempDir()
	dbPath := filepath.Join(t.TempDir(), "test.db")
	s, err := store.New(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })

	s.UpsertUser(context.Background(), &model.User{ID: "u1", Email: "a@x.com", Name: "A", Role: "user"})

	roots := []config.FileRoot{{Name: "TestRoot", Path: root}}
	return NewService(roots, s), root
}

// --- Browse ---

func TestBrowse(t *testing.T) {
	svc, root := newTestService(t)
	ctx := context.Background()

	// Create test files
	os.WriteFile(filepath.Join(root, "hello.txt"), []byte("hello"), 0644)
	os.Mkdir(filepath.Join(root, "subdir"), 0755)
	os.WriteFile(filepath.Join(root, "subdir", "nested.md"), []byte("# Hi"), 0644)

	entries, err := svc.Browse(ctx, "u1", root)
	if err != nil {
		t.Fatalf("Browse: %v", err)
	}
	if len(entries) != 2 {
		t.Fatalf("entries = %d, want 2", len(entries))
	}

	// Find each entry
	var foundFile, foundDir bool
	for _, e := range entries {
		if e.Name == "hello.txt" && !e.IsDir {
			foundFile = true
		}
		if e.Name == "subdir" && e.IsDir {
			foundDir = true
		}
	}
	if !foundFile {
		t.Error("missing hello.txt")
	}
	if !foundDir {
		t.Error("missing subdir")
	}
}

func TestBrowse_SubDir(t *testing.T) {
	svc, root := newTestService(t)
	ctx := context.Background()

	os.MkdirAll(filepath.Join(root, "subdir"), 0755)
	os.WriteFile(filepath.Join(root, "subdir", "a.txt"), []byte("a"), 0644)

	entries, err := svc.Browse(ctx, "u1", filepath.Join(root, "subdir"))
	if err != nil {
		t.Fatalf("Browse: %v", err)
	}
	if len(entries) != 1 || entries[0].Name != "a.txt" {
		t.Errorf("entries = %+v", entries)
	}
}

func TestBrowse_NotExist(t *testing.T) {
	svc, root := newTestService(t)
	_, err := svc.Browse(context.Background(), "u1", filepath.Join(root, "nonexistent"))
	if err == nil {
		t.Fatal("expected error")
	}
}

// --- Rename ---

func TestRename(t *testing.T) {
	svc, root := newTestService(t)
	ctx := context.Background()

	fpath := filepath.Join(root, "old.txt")
	os.WriteFile(fpath, []byte("data"), 0644)

	err := svc.Rename(ctx, "u1", fpath, "new.txt")
	if err != nil {
		t.Fatalf("Rename: %v", err)
	}

	if _, err := os.Stat(filepath.Join(root, "new.txt")); err != nil {
		t.Error("new.txt should exist")
	}
	if _, err := os.Stat(fpath); !os.IsNotExist(err) {
		t.Error("old.txt should not exist")
	}
}

func TestRename_InvalidName(t *testing.T) {
	svc, root := newTestService(t)
	ctx := context.Background()

	fpath := filepath.Join(root, "test.txt")
	os.WriteFile(fpath, []byte("data"), 0644)

	for _, bad := range []string{"", "..", ".", "foo/bar", "foo\\bar"} {
		if err := svc.Rename(ctx, "u1", fpath, bad); err == nil {
			t.Errorf("expected error for name %q", bad)
		}
	}
}

// --- Move ---

func TestMove(t *testing.T) {
	svc, root := newTestService(t)
	ctx := context.Background()

	os.WriteFile(filepath.Join(root, "a.txt"), []byte("a"), 0644)
	os.WriteFile(filepath.Join(root, "b.txt"), []byte("b"), 0644)
	os.MkdirAll(filepath.Join(root, "dest"), 0755)

	err := svc.Move(ctx, "u1", []string{
		filepath.Join(root, "a.txt"),
		filepath.Join(root, "b.txt"),
	}, filepath.Join(root, "dest"))
	if err != nil {
		t.Fatalf("Move: %v", err)
	}

	if _, err := os.Stat(filepath.Join(root, "dest", "a.txt")); err != nil {
		t.Error("a.txt should be in dest")
	}
	if _, err := os.Stat(filepath.Join(root, "dest", "b.txt")); err != nil {
		t.Error("b.txt should be in dest")
	}
}

func TestMove_DestNotDir(t *testing.T) {
	svc, root := newTestService(t)
	ctx := context.Background()

	os.WriteFile(filepath.Join(root, "a.txt"), []byte("a"), 0644)
	os.WriteFile(filepath.Join(root, "b.txt"), []byte("b"), 0644)

	err := svc.Move(ctx, "u1", []string{filepath.Join(root, "a.txt")}, filepath.Join(root, "b.txt"))
	if err == nil {
		t.Fatal("expected error when dest is not dir")
	}
}

// --- Delete ---

func TestDelete(t *testing.T) {
	svc, root := newTestService(t)
	ctx := context.Background()

	os.WriteFile(filepath.Join(root, "del.txt"), []byte("bye"), 0644)
	os.MkdirAll(filepath.Join(root, "deldir", "sub"), 0755)
	os.WriteFile(filepath.Join(root, "deldir", "sub", "file.txt"), []byte("x"), 0644)

	err := svc.Delete(ctx, "u1", []string{
		filepath.Join(root, "del.txt"),
		filepath.Join(root, "deldir"),
	})
	if err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, "del.txt")); !os.IsNotExist(err) {
		t.Error("del.txt should be deleted")
	}
	if _, err := os.Stat(filepath.Join(root, "deldir")); !os.IsNotExist(err) {
		t.Error("deldir should be deleted recursively")
	}
}

// --- ReadFile ---

func TestReadFile(t *testing.T) {
	svc, root := newTestService(t)
	ctx := context.Background()

	content := "Hello, World! This is test content."
	fpath := filepath.Join(root, "test.txt")
	os.WriteFile(fpath, []byte(content), 0644)

	data, total, err := svc.ReadFile(ctx, "u1", fpath, 0, 0)
	if err != nil {
		t.Fatalf("ReadFile: %v", err)
	}
	if string(data) != content {
		t.Errorf("data = %q", string(data))
	}
	if total != int64(len(content)) {
		t.Errorf("total = %d", total)
	}
}

func TestReadFile_Offset(t *testing.T) {
	svc, root := newTestService(t)
	ctx := context.Background()

	fpath := filepath.Join(root, "test.txt")
	os.WriteFile(fpath, []byte("0123456789"), 0644)

	data, total, err := svc.ReadFile(ctx, "u1", fpath, 5, 3)
	if err != nil {
		t.Fatalf("ReadFile: %v", err)
	}
	if string(data) != "567" {
		t.Errorf("data = %q, want 567", string(data))
	}
	if total != 10 {
		t.Errorf("total = %d", total)
	}
}

// --- WriteFile ---

func TestWriteFile(t *testing.T) {
	svc, root := newTestService(t)
	ctx := context.Background()

	fpath := filepath.Join(root, "write.txt")
	err := svc.WriteFile(ctx, "u1", fpath, []byte("hello"), false)
	if err != nil {
		t.Fatalf("WriteFile: %v", err)
	}

	data, _ := os.ReadFile(fpath)
	if string(data) != "hello" {
		t.Errorf("content = %q", string(data))
	}
}

func TestWriteFile_Append(t *testing.T) {
	svc, root := newTestService(t)
	ctx := context.Background()

	fpath := filepath.Join(root, "append.txt")
	svc.WriteFile(ctx, "u1", fpath, []byte("hello"), false)
	svc.WriteFile(ctx, "u1", fpath, []byte(" world"), true)

	data, _ := os.ReadFile(fpath)
	if string(data) != "hello world" {
		t.Errorf("content = %q", string(data))
	}
}

func TestWriteFile_CreatesDirs(t *testing.T) {
	svc, root := newTestService(t)
	ctx := context.Background()

	fpath := filepath.Join(root, "new", "nested", "file.txt")
	err := svc.WriteFile(ctx, "u1", fpath, []byte("nested"), false)
	if err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	data, _ := os.ReadFile(fpath)
	if string(data) != "nested" {
		t.Errorf("content = %q", string(data))
	}
}

// --- Path Security ---

func TestResolvePath_Traversal(t *testing.T) {
	svc, root := newTestService(t)
	_ = root

	// Path outside root should fail
	_, err := svc.resolvePath("/etc/passwd")
	if err == nil {
		t.Fatal("expected error for path outside root")
	}
}

func TestResolvePath_Relative(t *testing.T) {
	svc, _ := newTestService(t)
	_, err := svc.resolvePath("relative/path")
	if err == nil {
		t.Fatal("expected error for relative path")
	}
}

func TestResolvePath_ValidRoot(t *testing.T) {
	svc, root := newTestService(t)
	absPath, err := svc.resolvePath(filepath.Join(root, "somefile.txt"))
	if err != nil {
		t.Fatalf("resolvePath: %v", err)
	}
	if absPath == "" {
		t.Error("absPath should not be empty")
	}
}

// --- Permission checks ---

func TestCheckPermission_NoPerm(t *testing.T) {
	// With no permissions defined, access is allowed (admin mode)
	svc, root := newTestService(t)
	err := svc.checkPermission(context.Background(), "u1", filepath.Join(root, "test.txt"), "read")
	if err != nil {
		t.Errorf("expected no error with empty permissions, got: %v", err)
	}
}

func TestCheckPermission_WithPerms(t *testing.T) {
	root := t.TempDir()
	dbPath := filepath.Join(t.TempDir(), "test.db")
	s, _ := store.New(dbPath)
	defer s.Close()

	s.UpsertUser(context.Background(), &model.User{ID: "u1", Email: "a@x.com", Name: "A", Role: "user"})

	// Add permission for read only on root
	s.DB().ExecContext(context.Background(),
		`INSERT INTO file_permissions (user_id, path_prefix, actions) VALUES (?, ?, ?)`,
		"u1", root, `["read"]`,
	)

	svc := NewService([]config.FileRoot{{Name: "T", Path: root}}, s)

	// Read should work
	err := svc.checkPermission(context.Background(), "u1", filepath.Join(root, "x.txt"), "read")
	if err != nil {
		t.Errorf("read should be allowed: %v", err)
	}

	// Write should be denied
	err = svc.checkPermission(context.Background(), "u1", filepath.Join(root, "x.txt"), "write")
	if err == nil {
		t.Error("write should be denied")
	}
}

// --- Stat ---

func TestStat(t *testing.T) {
	svc, root := newTestService(t)
	ctx := context.Background()

	fpath := filepath.Join(root, "stat.txt")
	os.WriteFile(fpath, []byte("hello"), 0644)

	info, err := svc.Stat(ctx, "u1", fpath)
	if err != nil {
		t.Fatalf("Stat: %v", err)
	}
	if info.Name != "stat.txt" {
		t.Errorf("Name = %q", info.Name)
	}
	if info.Size != 5 {
		t.Errorf("Size = %d", info.Size)
	}
	if info.IsDir {
		t.Error("should not be dir")
	}
}

// --- Utility functions ---

func TestIsTextFile(t *testing.T) {
	tests := map[string]bool{
		"readme.md": true, "main.go": true, "data.json": true,
		"photo.jpg": false, "video.mp4": false, "binary": false,
	}
	for name, want := range tests {
		if got := IsTextFile(name); got != want {
			t.Errorf("IsTextFile(%q) = %v, want %v", name, got, want)
		}
	}
}

func TestIsMediaFile(t *testing.T) {
	tests := map[string]bool{
		"video.mp4": true, "song.mp3": true, "audio.flac": true,
		"readme.md": false, "photo.jpg": false,
	}
	for name, want := range tests {
		if got := IsMediaFile(name); got != want {
			t.Errorf("IsMediaFile(%q) = %v, want %v", name, got, want)
		}
	}
}

func TestMimeType(t *testing.T) {
	tests := map[string]string{
		"video.mp4":    "video/mp4",
		"song.mp3":     "audio/mpeg",
		"photo.jpg":    "image/jpeg",
		"data.json":    "application/json",
		"unknown.xyz":  "application/octet-stream",
	}
	for name, want := range tests {
		if got := MimeType(name); got != want {
			t.Errorf("MimeType(%q) = %q, want %q", name, got, want)
		}
	}
}
