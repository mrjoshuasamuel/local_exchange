package files

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func setupTestDir(t *testing.T) *Service {
	t.Helper()
	dir := t.TempDir()

	// Create test files and dirs
	os.WriteFile(filepath.Join(dir, "hello.txt"), []byte("hello world"), 0o644)
	os.WriteFile(filepath.Join(dir, "data.csv"), []byte("a,b,c\n1,2,3"), 0o644)
	os.MkdirAll(filepath.Join(dir, "subdir"), 0o755)
	os.WriteFile(filepath.Join(dir, "subdir", "nested.txt"), []byte("nested"), 0o644)

	svc, err := NewService(dir)
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	return svc
}

func TestList(t *testing.T) {
	svc := setupTestDir(t)

	files, err := svc.List("")
	if err != nil {
		t.Fatalf("List root: %v", err)
	}

	if len(files) != 3 {
		t.Errorf("expected 3 entries, got %d", len(files))
	}

	// Test subdirectory listing
	files, err = svc.List("subdir")
	if err != nil {
		t.Fatalf("List subdir: %v", err)
	}
	if len(files) != 1 {
		t.Errorf("expected 1 entry in subdir, got %d", len(files))
	}
}

func TestReadWrite(t *testing.T) {
	svc := setupTestDir(t)

	// Write a file
	err := svc.Write("newfile.txt", strings.NewReader("test content"), 1<<20)
	if err != nil {
		t.Fatalf("Write: %v", err)
	}

	// Read it back
	reader, info, err := svc.Read("newfile.txt")
	if err != nil {
		t.Fatalf("Read: %v", err)
	}
	defer reader.Close()

	if info.Name != "newfile.txt" {
		t.Errorf("expected name newfile.txt, got %s", info.Name)
	}

	buf := make([]byte, 100)
	n, _ := reader.Read(buf)
	if string(buf[:n]) != "test content" {
		t.Errorf("expected 'test content', got %q", string(buf[:n]))
	}
}

func TestWriteMaxSize(t *testing.T) {
	svc := setupTestDir(t)

	err := svc.Write("big.txt", strings.NewReader("12345"), 3)
	if err == nil {
		t.Fatal("expected error for file exceeding max size")
	}
}

func TestDelete(t *testing.T) {
	svc := setupTestDir(t)

	err := svc.Delete("hello.txt")
	if err != nil {
		t.Fatalf("Delete: %v", err)
	}

	_, _, err = svc.Read("hello.txt")
	if err == nil {
		t.Fatal("expected error after delete")
	}
}

func TestDeleteRoot(t *testing.T) {
	svc := setupTestDir(t)

	err := svc.Delete("")
	if err == nil {
		t.Fatal("expected error when deleting root")
	}
}

func TestMkdir(t *testing.T) {
	svc := setupTestDir(t)

	err := svc.Mkdir("newdir/deep")
	if err != nil {
		t.Fatalf("Mkdir: %v", err)
	}

	info, err := svc.Stat("newdir/deep")
	if err != nil {
		t.Fatalf("Stat: %v", err)
	}
	if !info.IsDir {
		t.Error("expected directory")
	}
}

// Path traversal attack vectors
func TestPathTraversal(t *testing.T) {
	svc := setupTestDir(t)

	attacks := []string{
		"../../../etc/passwd",
		"..\\..\\..\\etc\\passwd",
		"....//....//etc/passwd",
		"subdir/../../etc/passwd",
		"..",
		"../",
		"..\\",
	}

	for _, path := range attacks {
		t.Run(path, func(t *testing.T) {
			_, err := svc.List(path)
			if err == nil {
				t.Errorf("List(%q) should have been blocked", path)
			}

			_, _, err = svc.Read(path)
			if err == nil {
				t.Errorf("Read(%q) should have been blocked", path)
			}

			err = svc.Write(path, strings.NewReader("hack"), 1<<20)
			if err == nil {
				t.Errorf("Write(%q) should have been blocked", path)
			}

			err = svc.Delete(path)
			if err == nil {
				t.Errorf("Delete(%q) should have been blocked", path)
			}
		})
	}
}

func TestWriteToSubdir(t *testing.T) {
	svc := setupTestDir(t)

	err := svc.Write("subdir/new.txt", strings.NewReader("content"), 1<<20)
	if err != nil {
		t.Fatalf("Write to subdir: %v", err)
	}

	reader, _, err := svc.Read("subdir/new.txt")
	if err != nil {
		t.Fatalf("Read from subdir: %v", err)
	}
	reader.Close()
}
