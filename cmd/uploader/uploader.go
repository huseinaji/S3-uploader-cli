package uploader

import (
	"context"
	"errors"
	"fmt"
	"myapp/cmd/storage"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

type Storage interface {
	ObjectExists(context.Context, string) (bool, error)
	Upload(context.Context, string, string, string) error
	ListObjects(context.Context, string) ([]storage.ObjectInfo, error)
	DeleteObject(context.Context, string) error
}

type cleanupStorage interface {
	ListObjects(context.Context, string) ([]storage.ObjectInfo, error)
	DeleteObject(context.Context, string) error
}

type uploadFile struct {
	path     string
	relative string
}

func Upload(ctx context.Context, args []string, store Storage, prefix string) error {
	if len(args) == 0 {
		return fmt.Errorf("usage: backup-uploader [--prefix PREFIX] upload <file-or-directory>...")
	}

	files, err := collectUploadFiles(args)
	if err != nil {
		return err
	}

	cleanPrefix := strings.Trim(prefix, "/")
	uploadedKeys := make(map[string]struct{}, len(files))

	type uploadJob struct {
		file     uploadFile
		metadata *storage.FileMetadata
	}

	jobs := make([]uploadJob, len(files))
	for i, file := range files {
		objectKey := filepath.ToSlash(file.relative)
		if cleanPrefix != "" {
			objectKey = cleanPrefix + "/" + objectKey
		}
		if _, exists := uploadedKeys[objectKey]; exists {
			return fmt.Errorf("multiple input files map to the same S3 key %q", objectKey)
		}
		uploadedKeys[objectKey] = struct{}{}
		metadata, err := storage.GetFileMetadata(file.path, objectKey)
		if err != nil {
			return fmt.Errorf("inspect file %q: %w", file.path, err)
		}
		jobs[i] = uploadJob{file: file, metadata: metadata}
	}

	var wg sync.WaitGroup
	uploadErrors := make([]error, len(jobs))
	fmt.Println("=========Starting Upload=========")
	for i, job := range jobs {
		wg.Add(1)
		go func(i int, job uploadJob) {
			defer wg.Done()
			exists, err := store.ObjectExists(ctx, job.metadata.ObjectKey)
			if err != nil {
				uploadErrors[i] = fmt.Errorf("check remote object for %q: %w", job.file.path, err)
				return
			}

			if exists {
				return
			}

			if err := store.Upload(ctx, job.metadata.ObjectKey, job.file.path, job.metadata.MimeType); err != nil {
				uploadErrors[i] = fmt.Errorf("upload %q: %w", job.file.path, err)
				return
			}
			fmt.Printf("%s Upload Complete\n", job.metadata.ObjectKey)

		}(i, job)
	}
	wg.Wait()

	var errs []error
	for _, err := range uploadErrors {
		if err != nil {
			errs = append(errs, err)
		}
	}
	if len(errs) > 0 {
		return errors.Join(errs...)
	}
	fmt.Println("=========Complete=========")

	if err := CleanupOldBackups(ctx, store, cleanPrefix, 7); err != nil {
		return fmt.Errorf("cleanup backups: %w", err)
	}
	fmt.Println("=======CleanUp Old Backups Complete=========")

	return nil
}

func CleanupOldBackups(ctx context.Context, store cleanupStorage, prefix string, retentionDays int) error {
	if retentionDays < 1 {
		return fmt.Errorf("retention days must be at least 1")
	}

	objects, err := store.ListObjects(ctx, prefix)
	if err != nil {
		return fmt.Errorf("list objects under prefix %q: %w", prefix, err)
	}

	cutoff := time.Now().UTC().AddDate(0, 0, -retentionDays)
	for _, object := range objects {
		if object.LastModified == nil || !object.LastModified.Before(cutoff) {
			continue
		}
		if err := store.DeleteObject(ctx, object.Key); err != nil {
			return fmt.Errorf("delete expired object %q: %w", object.Key, err)
		}
		fmt.Printf("Deleted old backup %s\n", object.Key)
	}
	return nil
}

func collectUploadFiles(paths []string) ([]uploadFile, error) {
	var files []uploadFile

	for _, path := range paths {
		info, err := os.Stat(path)

		if err != nil {
			return nil, fmt.Errorf("inspect path %q: %w", path, err)
		}

		if !info.IsDir() {
			if !info.Mode().IsRegular() {
				return nil, fmt.Errorf("path %q is not a regular file or directory", path)
			}
			files = append(files, uploadFile{path: path, relative: filepath.Base(path)})
			continue
		}

		root, err := filepath.Abs(filepath.Clean(path))

		if err != nil {
			return nil, fmt.Errorf("resolve directory %q: %w", path, err)
		}
		err = filepath.WalkDir(root, func(filePath string, entry os.DirEntry, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			if entry.IsDir() {
				return nil
			}

			fileInfo, err := entry.Info()
			if err != nil {
				return err
			}
			if !fileInfo.Mode().IsRegular() {
				return nil
			}

			relative, err := filepath.Rel(root, filePath)
			if err != nil {
				return err
			}
			files = append(files, uploadFile{path: filePath, relative: relative})
			return nil
		})
		if err != nil {
			return nil, fmt.Errorf("walk directory %q: %w", path, err)
		}
	}

	if len(files) == 0 {
		return nil, fmt.Errorf("no regular files found to upload")
	}
	return files, nil
}
