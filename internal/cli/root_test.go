package cli

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/huseinaji/S3-uploader-cli/internal/storage"
	"github.com/huseinaji/S3-uploader-cli/internal/uploader"
)

type fakeStorage struct{}

func (fakeStorage) ObjectExists(context.Context, string) (bool, error) { return false, nil }
func (fakeStorage) Upload(context.Context, string, string, string) error {
	return nil
}
func (fakeStorage) ListObjects(context.Context, string) ([]uploader.ObjectInfo, error) {
	return nil, nil
}
func (fakeStorage) DeleteObject(context.Context, string) error { return nil }

func TestUploadCommandLoadsConfigAndPassesOptions(t *testing.T) {
	envFile := filepath.Join(t.TempDir(), "empty.env")
	if err := os.WriteFile(envFile, nil, 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("AWS_BUCKET", "test-bucket")
	t.Setenv("AWS_ENDPOINT_URL_S3", "https://s3.example.test")

	var gotConfig storage.Config
	var gotPaths []string
	var gotOptions uploader.Options
	store := fakeStorage{}
	root := NewRootCommand(Dependencies{
		NewStorage: func(_ context.Context, config storage.Config) (uploader.Storage, error) {
			gotConfig = config
			return store, nil
		},
		Upload: func(_ context.Context, paths []string, gotStore uploader.Storage, options uploader.Options) error {
			if gotStore != store {
				t.Fatal("Upload() received a different storage instance")
			}
			gotPaths = append([]string(nil), paths...)
			gotOptions = options
			return nil
		},
	})
	root.SetArgs([]string{
		"--env-file", envFile,
		"upload", "--prefix", "nightly",
		"--concurrency", "2",
		"--cleanup", "--retention-days", "14",
		"backup.sql",
	})

	if err := root.Execute(); err != nil {
		t.Fatalf("Execute() error = %v", err)
	}
	if gotConfig.Bucket != "test-bucket" || gotConfig.Endpoint != "https://s3.example.test" {
		t.Errorf("storage config = %+v", gotConfig)
	}
	if !reflect.DeepEqual(gotPaths, []string{"backup.sql"}) {
		t.Errorf("paths = %v, want [backup.sql]", gotPaths)
	}
	wantOptions := uploader.Options{
		Prefix:        "nightly",
		Concurrency:   2,
		Cleanup:       true,
		RetentionDays: 14,
	}
	if gotOptions != wantOptions {
		t.Errorf("options = %+v, want %+v", gotOptions, wantOptions)
	}
}

func TestUploadCommandRequiresAtLeastOnePath(t *testing.T) {
	root := NewRootCommand(Dependencies{})
	root.SetArgs([]string{"upload"})

	if err := root.Execute(); err == nil {
		t.Fatal("Execute() error = nil, want missing path error")
	}
}

func TestUploadCommandReturnsEnvironmentFileError(t *testing.T) {
	called := false
	root := NewRootCommand(Dependencies{
		NewStorage: func(context.Context, storage.Config) (uploader.Storage, error) {
			called = true
			return fakeStorage{}, nil
		},
	})
	root.SetArgs([]string{"--env-file", filepath.Join(t.TempDir(), "missing.env"), "upload", "backup.sql"})

	if err := root.Execute(); err == nil {
		t.Fatal("Execute() error = nil, want environment file error")
	}
	if called {
		t.Fatal("storage factory called after environment file error")
	}
}

func TestUploadCommandPropagatesUploadError(t *testing.T) {
	envFile := filepath.Join(t.TempDir(), "empty.env")
	if err := os.WriteFile(envFile, nil, 0600); err != nil {
		t.Fatal(err)
	}
	wantErr := errors.New("upload failed")
	root := NewRootCommand(Dependencies{
		NewStorage: func(context.Context, storage.Config) (uploader.Storage, error) {
			return fakeStorage{}, nil
		},
		Upload: func(context.Context, []string, uploader.Storage, uploader.Options) error {
			return wantErr
		},
	})
	root.SetArgs([]string{"--env-file", envFile, "upload", "backup.sql"})

	if err := root.Execute(); !errors.Is(err, wantErr) {
		t.Fatalf("Execute() error = %v, want %v", err, wantErr)
	}
}
