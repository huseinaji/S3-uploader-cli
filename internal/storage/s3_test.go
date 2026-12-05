package storage

import (
	"context"
	"errors"
	"testing"

	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/smithy-go"
)

type headObjectTestAPI struct {
	err        error
	bucket     string
	key        string
	listPrefix string
}

func (a *headObjectTestAPI) PutObject(context.Context, *s3.PutObjectInput, ...func(*s3.Options)) (*s3.PutObjectOutput, error) {
	panic("unexpected PutObject call")
}

func (a *headObjectTestAPI) HeadObject(_ context.Context, input *s3.HeadObjectInput, _ ...func(*s3.Options)) (*s3.HeadObjectOutput, error) {
	if input.Bucket != nil {
		a.bucket = *input.Bucket
	}
	if input.Key != nil {
		a.key = *input.Key
	}
	if a.err != nil {
		return nil, a.err
	}
	return &s3.HeadObjectOutput{}, nil
}

func (a *headObjectTestAPI) ListObjectsV2(_ context.Context, input *s3.ListObjectsV2Input, _ ...func(*s3.Options)) (*s3.ListObjectsV2Output, error) {
	if input.Prefix != nil {
		a.listPrefix = *input.Prefix
	}
	return &s3.ListObjectsV2Output{}, nil
}

func (a *headObjectTestAPI) DeleteObject(context.Context, *s3.DeleteObjectInput, ...func(*s3.Options)) (*s3.DeleteObjectOutput, error) {
	panic("unexpected DeleteObject call")
}

func TestObjectExists(t *testing.T) {
	api := &headObjectTestAPI{}
	store := &S3Storage{api: api, bucket: "backups"}

	exists, err := store.ObjectExists(context.Background(), "prefix/backup.sql")
	if err != nil {
		t.Fatalf("ObjectExists() error = %v", err)
	}
	if !exists {
		t.Fatal("ObjectExists() = false, want true")
	}
	if api.bucket != "backups" || api.key != "prefix/backup.sql" {
		t.Errorf("HeadObject bucket=%q key=%q", api.bucket, api.key)
	}
}

func TestObjectExistsReturnsFalseForNotFound(t *testing.T) {
	api := &headObjectTestAPI{
		err: &smithy.GenericAPIError{Code: "NotFound", Message: "object not found"},
	}
	store := &S3Storage{api: api, bucket: "backups"}

	exists, err := store.ObjectExists(context.Background(), "prefix/missing.sql")
	if err != nil {
		t.Fatalf("ObjectExists() error = %v, want nil for missing object", err)
	}
	if exists {
		t.Fatal("ObjectExists() = true, want false for missing object")
	}
}

func TestObjectExistsPropagatesUnexpectedErrors(t *testing.T) {
	api := &headObjectTestAPI{err: errors.New("S3 unavailable")}
	store := &S3Storage{api: api, bucket: "backups"}

	exists, err := store.ObjectExists(context.Background(), "prefix/backup.sql")
	if err == nil {
		t.Fatal("ObjectExists() error = nil, want error")
	}
	if exists {
		t.Fatal("ObjectExists() = true, want false on unexpected error")
	}
}

func TestListObjectsWithEmptyPrefixListsRootKeys(t *testing.T) {
	api := &headObjectTestAPI{}
	store := &S3Storage{api: api, bucket: "backups"}

	if _, err := store.ListObjects(context.Background(), ""); err != nil {
		t.Fatalf("ListObjects() error = %v", err)
	}
	if api.listPrefix != "" {
		t.Errorf("ListObjects() prefix = %q, want empty prefix", api.listPrefix)
	}
}
