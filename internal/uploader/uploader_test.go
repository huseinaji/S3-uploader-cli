package uploader

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"sync"
	"testing"
	"time"
)

type fakeStorage struct {
	mu           sync.Mutex
	uploadedKeys []string
	existingKeys map[string]bool
	listCalls    int
	listPrefix   string
	objects      []ObjectInfo
	existsErr    error
	uploadErr    error
	listErr      error
	deleteErr    error
	deletedKeys  []string
	started      chan struct{}
	release      chan struct{}
	active       int
	maxActive    int
	uploadDelay  time.Duration
}

func (f *fakeStorage) ObjectExists(_ context.Context, key string) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.existingKeys[key], f.existsErr
}

func (f *fakeStorage) Upload(_ context.Context, key, _ string, _ string) error {
	f.mu.Lock()
	f.active++
	if f.active > f.maxActive {
		f.maxActive = f.active
	}
	f.mu.Unlock()
	defer func() {
		f.mu.Lock()
		f.active--
		f.mu.Unlock()
	}()

	if f.started != nil {
		f.started <- struct{}{}
		<-f.release
	}
	if f.uploadErr != nil {
		return f.uploadErr
	}
	if f.uploadDelay > 0 {
		time.Sleep(f.uploadDelay)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.uploadedKeys = append(f.uploadedKeys, key)
	return nil
}

func (f *fakeStorage) ListObjects(_ context.Context, prefix string) ([]ObjectInfo, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.listCalls++
	f.listPrefix = prefix
	return f.objects, f.listErr
}

func (f *fakeStorage) DeleteObject(_ context.Context, key string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.deleteErr != nil {
		return f.deleteErr
	}
	f.deletedKeys = append(f.deletedKeys, key)
	return nil
}

func testOptions(prefix string) Options {
	return Options{
		Prefix:        prefix,
		Concurrency:   4,
		Cleanup:       true,
		RetentionDays: 7,
	}
}

func TestUploadUploadsDirectoryContentsUnderPrefix(t *testing.T) {
	root := filepath.Join(t.TempDir(), "backup-set")
	if err := os.MkdirAll(filepath.Join(root, "nested"), 0700); err != nil {
		t.Fatal(err)
	}
	for path, content := range map[string]string{
		filepath.Join(root, "first.sql"):        "first",
		filepath.Join(root, "nested", "second"): "second",
	} {
		if err := os.WriteFile(path, []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
	}

	store := &fakeStorage{}
	options := testOptions("/db_backup/")
	if err := Upload(context.Background(), []string{root}, store, options); err != nil {
		t.Fatalf("Upload() error = %v", err)
	}
	got := append([]string(nil), store.uploadedKeys...)
	sort.Strings(got)
	want := []string{"db_backup/first.sql", "db_backup/nested/second"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("uploaded keys = %v, want %v", got, want)
	}
	if store.listCalls != 1 || store.listPrefix != "db_backup" {
		t.Errorf("list calls=%d prefix=%q", store.listCalls, store.listPrefix)
	}
}

func TestUploadSkipsExistingObjects(t *testing.T) {
	dir := t.TempDir()
	files := []string{filepath.Join(dir, "present.sql"), filepath.Join(dir, "new.sql")}
	for _, file := range files {
		if err := os.WriteFile(file, []byte("data"), 0600); err != nil {
			t.Fatal(err)
		}
	}

	store := &fakeStorage{existingKeys: map[string]bool{"backups/present.sql": true}}
	if err := Upload(context.Background(), files, store, testOptions("backups")); err != nil {
		t.Fatalf("Upload() error = %v", err)
	}
	if !reflect.DeepEqual(store.uploadedKeys, []string{"backups/new.sql"}) {
		t.Errorf("uploaded keys = %v, want only new object", store.uploadedKeys)
	}
}

func TestUploadRejectsInvalidInputsAndDuplicateKeys(t *testing.T) {
	t.Run("no paths", func(t *testing.T) {
		if err := Upload(context.Background(), nil, &fakeStorage{}, testOptions("prefix")); err == nil {
			t.Fatal("expected usage error")
		}
	})

	t.Run("missing path", func(t *testing.T) {
		missing := filepath.Join(t.TempDir(), "missing")
		if err := Upload(context.Background(), []string{missing}, &fakeStorage{}, testOptions("prefix")); err == nil {
			t.Fatal("expected missing path error")
		}
	})

	t.Run("empty directory", func(t *testing.T) {
		if err := Upload(context.Background(), []string{t.TempDir()}, &fakeStorage{}, testOptions("prefix")); err == nil {
			t.Fatal("expected empty directory error")
		}
	})

	t.Run("duplicate keys", func(t *testing.T) {
		dir := t.TempDir()
		files := []string{filepath.Join(dir, "one", "same.sql"), filepath.Join(dir, "two", "same.sql")}
		for _, file := range files {
			if err := os.MkdirAll(filepath.Dir(file), 0700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(file, []byte("data"), 0600); err != nil {
				t.Fatal(err)
			}
		}
		store := &fakeStorage{}
		if err := Upload(context.Background(), files, store, testOptions("prefix")); err == nil {
			t.Fatal("expected duplicate key error")
		}
		if len(store.uploadedKeys) != 0 {
			t.Errorf("uploads started before duplicate check: %v", store.uploadedKeys)
		}
	})
}

func TestUploadCleanupRequiresExplicitNonEmptyPrefix(t *testing.T) {
	file := filepath.Join(t.TempDir(), "backup.sql")
	if err := os.WriteFile(file, []byte("data"), 0600); err != nil {
		t.Fatal(err)
	}

	store := &fakeStorage{}
	options := Options{Prefix: "", Concurrency: 1, Cleanup: true, RetentionDays: 7}
	if err := Upload(context.Background(), []string{file}, store, options); err == nil {
		t.Fatal("Upload() error = nil, want empty cleanup prefix error")
	}
	if len(store.uploadedKeys) != 0 || store.listCalls != 0 {
		t.Fatal("upload or cleanup started with an empty cleanup prefix")
	}
}

func TestUploadStopsOnErrorsBeforeCleanup(t *testing.T) {
	file := filepath.Join(t.TempDir(), "backup.sql")
	if err := os.WriteFile(file, []byte("data"), 0600); err != nil {
		t.Fatal(err)
	}

	t.Run("existence check", func(t *testing.T) {
		store := &fakeStorage{existsErr: errors.New("S3 unavailable")}
		if err := Upload(context.Background(), []string{file}, store, testOptions("prefix")); err == nil {
			t.Fatal("expected object check error")
		}
		if store.listCalls != 0 || len(store.uploadedKeys) != 0 {
			t.Fatal("upload or cleanup ran after existence-check error")
		}
	})

	t.Run("upload", func(t *testing.T) {
		store := &fakeStorage{uploadErr: errors.New("upload failed")}
		if err := Upload(context.Background(), []string{file}, store, testOptions("prefix")); err == nil {
			t.Fatal("expected upload error")
		}
		if store.listCalls != 0 {
			t.Fatal("cleanup ran after upload error")
		}
	})

	t.Run("cleanup", func(t *testing.T) {
		store := &fakeStorage{listErr: errors.New("list failed")}
		if err := Upload(context.Background(), []string{file}, store, testOptions("prefix")); err == nil {
			t.Fatal("expected cleanup/list error")
		}
	})
}

func TestCleanupOldBackupsDeletesOnlyExpiredObjects(t *testing.T) {
	old := time.Now().AddDate(0, 0, -8)
	recent := time.Now().AddDate(0, 0, -2)
	store := &fakeStorage{
		objects: []ObjectInfo{
			{Key: "backups/old.sql", LastModified: &old},
			{Key: "backups/recent.sql", LastModified: &recent},
			{Key: "backups/unknown-date.sql"},
		},
	}

	if err := CleanupOldBackups(context.Background(), store, "backups", 7); err != nil {
		t.Fatalf("CleanupOldBackups() error = %v", err)
	}
	if store.listCalls != 1 || store.listPrefix != "backups" {
		t.Errorf("list calls=%d prefix=%q", store.listCalls, store.listPrefix)
	}
	if !reflect.DeepEqual(store.deletedKeys, []string{"backups/old.sql"}) {
		t.Errorf("deleted keys = %v, want only expired object", store.deletedKeys)
	}
}

func TestCleanupOldBackupsValidatesAndPropagatesErrors(t *testing.T) {
	t.Run("invalid retention", func(t *testing.T) {
		store := &fakeStorage{}
		if err := CleanupOldBackups(context.Background(), store, "backups", 0); err == nil {
			t.Fatal("expected retention validation error")
		}
		if store.listCalls != 0 {
			t.Fatal("listed objects with invalid retention")
		}
	})

	t.Run("list failure", func(t *testing.T) {
		store := &fakeStorage{listErr: errors.New("list failed")}
		if err := CleanupOldBackups(context.Background(), store, "backups", 7); err == nil {
			t.Fatal("expected list error")
		}
	})

	t.Run("delete failure", func(t *testing.T) {
		old := time.Now().AddDate(0, 0, -8)
		store := &fakeStorage{
			objects:   []ObjectInfo{{Key: "backups/old.sql", LastModified: &old}},
			deleteErr: errors.New("delete failed"),
		}
		if err := CleanupOldBackups(context.Background(), store, "backups", 7); err == nil {
			t.Fatal("expected delete error")
		}
	})
}

func TestUploadRunsUploadsConcurrently(t *testing.T) {
	dir := t.TempDir()
	files := []string{filepath.Join(dir, "one"), filepath.Join(dir, "two")}
	for _, file := range files {
		if err := os.WriteFile(file, []byte("data"), 0600); err != nil {
			t.Fatal(err)
		}
	}

	store := &fakeStorage{started: make(chan struct{}, len(files)), release: make(chan struct{})}
	result := make(chan error, 1)
	options := Options{Prefix: "prefix", Concurrency: 2}
	go func() { result <- Upload(context.Background(), files, store, options) }()

	for range files {
		select {
		case <-store.started:
		case <-time.After(2 * time.Second):
			close(store.release)
			t.Fatal("uploads did not start concurrently")
		}
	}
	close(store.release)
	select {
	case err := <-result:
		if err != nil {
			t.Fatalf("Upload() error = %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Upload() did not finish")
	}
}

func TestUploadHonorsConcurrencyLimit(t *testing.T) {
	dir := t.TempDir()
	files := make([]string, 6)
	for i := range files {
		files[i] = filepath.Join(dir, fmt.Sprintf("file-%d", i))
		if err := os.WriteFile(files[i], []byte("data"), 0600); err != nil {
			t.Fatal(err)
		}
	}

	store := &fakeStorage{uploadDelay: 10 * time.Millisecond}
	options := Options{Prefix: "prefix", Concurrency: 2}
	if err := Upload(context.Background(), files, store, options); err != nil {
		t.Fatalf("Upload() error = %v", err)
	}
	if store.maxActive != options.Concurrency {
		t.Errorf("maximum concurrent uploads = %d, want %d", store.maxActive, options.Concurrency)
	}
}
