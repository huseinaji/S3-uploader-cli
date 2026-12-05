package uploader

import (
	"context"
	"errors"
	"fmt"
	"mime"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const DefaultConcurrency = 4

type ObjectInfo struct {
	Key          string
	LastModified *time.Time
}

type Storage interface {
	ObjectExists(context.Context, string) (bool, error)
	Upload(context.Context, string, string, string) error
	ListObjects(context.Context, string) ([]ObjectInfo, error)
	DeleteObject(context.Context, string) error
}

type Options struct {
	Prefix        string
	Concurrency   int
	Cleanup       bool
	RetentionDays int
}

type uploadFile struct {
	path     string
	relative string
}

type uploadJob struct {
	file      uploadFile
	objectKey string
	mimeType  string
}

func Upload(ctx context.Context, paths []string, store Storage, options Options) error {
	if len(paths) == 0 {
		return fmt.Errorf("at least one file or directory is required")
	}
	if options.Concurrency < 1 {
		return fmt.Errorf("concurrency must be at least 1")
	}

	prefix := strings.Trim(options.Prefix, "/")
	if options.Cleanup {
		if prefix == "" {
			return fmt.Errorf("a non-empty prefix is required when cleanup is enabled")
		}
		if options.RetentionDays < 1 {
			return fmt.Errorf("retention days must be at least 1")
		}
	}

	files, err := collectUploadFiles(paths)
	if err != nil {
		return err
	}

	jobs := make([]uploadJob, len(files))
	seenKeys := make(map[string]struct{}, len(files))
	for i, file := range files {
		objectKey := filepath.ToSlash(file.relative)
		if prefix != "" {
			objectKey = prefix + "/" + objectKey
		}
		if _, exists := seenKeys[objectKey]; exists {
			return fmt.Errorf("multiple input files map to the same S3 key %q", objectKey)
		}
		seenKeys[objectKey] = struct{}{}

		mimeType, err := fileMIMEType(file.path)
		if err != nil {
			return fmt.Errorf("inspect file %q: %w", file.path, err)
		}
		jobs[i] = uploadJob{file: file, objectKey: objectKey, mimeType: mimeType}
	}

	if err := uploadFiles(ctx, jobs, store, options.Concurrency); err != nil {
		return err
	}

	if options.Cleanup {
		if err := CleanupOldBackups(ctx, store, prefix, options.RetentionDays); err != nil {
			return fmt.Errorf("cleanup backups: %w", err)
		}
	}
	return nil
}

func uploadFiles(ctx context.Context, jobs []uploadJob, store Storage, concurrency int) error {
	workerCount := min(concurrency, len(jobs))
	jobQueue := make(chan uploadJob)
	errorQueue := make(chan error, len(jobs))

	var workers sync.WaitGroup
	workers.Add(workerCount)
	for range workerCount {
		go func() {
			defer workers.Done()
			for job := range jobQueue {
				if ctx.Err() != nil {
					continue
				}
				if err := uploadOne(ctx, job, store); err != nil {
					errorQueue <- err
				}
			}
		}()
	}

sendJobs:
	for _, job := range jobs {
		select {
		case jobQueue <- job:
		case <-ctx.Done():
			break sendJobs
		}
	}
	close(jobQueue)
	workers.Wait()
	close(errorQueue)

	var errs []error
	for err := range errorQueue {
		errs = append(errs, err)
	}
	if err := ctx.Err(); err != nil {
		errs = append(errs, err)
	}
	return errors.Join(errs...)
}

func uploadOne(ctx context.Context, job uploadJob, store Storage) error {
	exists, err := store.ObjectExists(ctx, job.objectKey)
	if err != nil {
		return fmt.Errorf("check remote object for %q: %w", job.file.path, err)
	}
	if exists {
		return nil
	}

	if err := store.Upload(ctx, job.objectKey, job.file.path, job.mimeType); err != nil {
		return fmt.Errorf("upload %q: %w", job.file.path, err)
	}
	fmt.Printf("%s Upload Complete\n", job.objectKey)
	return nil
}

func CleanupOldBackups(ctx context.Context, store Storage, prefix string, retentionDays int) error {
	prefix = strings.Trim(prefix, "/")
	if prefix == "" {
		return fmt.Errorf("a non-empty prefix is required for cleanup")
	}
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

func fileMIMEType(path string) (string, error) {
	info, err := os.Stat(path)
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() {
		return "", fmt.Errorf("not a regular file")
	}

	mimeType := mime.TypeByExtension(strings.ToLower(filepath.Ext(path)))
	if mimeType == "" {
		mimeType = "application/octet-stream"
	}
	return mimeType, nil
}
