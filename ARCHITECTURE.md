# Architecture

## Package layout

| Layer | Location | Responsibility |
| --- | --- | --- |
| Executable | `cmd/backup-uploader/main.go` | Handle process signals and exit status. |
| CLI | `internal/cli/` | Define Cobra commands, flags, configuration loading, and dependency wiring. |
| Use case | `internal/uploader/` | Discover files, build object keys, coordinate bounded uploads, and optionally clean up old objects. |
| Storage adapter | `internal/storage/` | Translate the storage interface to AWS SDK for Go v2 operations. |

The uploader owns the `Storage` interface it needs. The S3 adapter implements
that interface, and CLI wiring connects the concrete adapter to the use case.
Tests can inject a fake adapter without an S3 connection.

## Runtime flow

```mermaid
flowchart TD
    A["User runs backup-uploader"] --> B["main: create interrupt-aware context"]
    B --> C["Cobra root command"]
    C --> D{"upload command and paths valid?"}
    D -- No --> E["Show help or return argument error"]
    D -- Yes --> F["Load --env-file"]
    F --> G["Build storage config from environment"]
    G --> H["Create S3Storage"]
    H --> I["Call uploader.Upload"]
    I --> J["Discover files and validate object keys"]
    J --> K["Run bounded upload workers"]
    K --> L{"All uploads successful?"}
    L -- No --> M["Return error to CLI"]
    L -- Yes --> N{"--cleanup enabled?"}
    N -- No --> O["Return success"]
    N -- Yes --> P["List and delete expired objects in prefix"]
    P --> O
```

`main` owns process concerns only. Cobra validates command arguments and flags;
the CLI then loads configuration, constructs the adapter, and invokes the
upload use case. Errors propagate back to `main`, which prints them to stderr
and exits with a non-zero status.

## Upload flow

1. `collectUploadFiles` accepts regular files and recursively walks directories.
   The selected directory name is omitted from object keys.
2. The uploader adds the normalized prefix, detects duplicate keys, and
   determines MIME types.
3. A bounded worker pool checks each key with `ObjectExists` and uploads only
   missing objects. The default concurrency is four and can be changed with
   `--concurrency`.
4. Cleanup runs only when explicitly requested with `--cleanup`. It requires
   a non-empty prefix and deletes objects older than `--retention-days`
   (default seven days).

Example: `backup-set/nested/dump.sql` with prefix `db_backup` maps to
`db_backup/nested/dump.sql`.

## S3 adapter and configuration

| Storage interface method | S3 operation |
| --- | --- |
| `ObjectExists` | `HeadObject` |
| `Upload` | `PutObject` |
| `ListObjects` | Paginated `ListObjectsV2` |
| `DeleteObject` | `DeleteObject` |

The CLI loads credentials and settings from the configured environment file.
`AWS_BUCKET` is required; `AWS_ENDPOINT_URL_S3` is optional for S3-compatible
providers. The AWS SDK loads region and credentials through its default
configuration chain.

## Tests and current limits

CLI tests inject storage and upload dependencies. Uploader tests use fake
storage to cover key mapping, duplicate inputs, skip behavior, errors,
concurrency, and cleanup. Storage tests exercise API request behavior through a
fake S3 client.

Uploads currently use a single `PutObject`; multipart upload is not yet
implemented for very large files. File discovery and cleanup listing also
materialize results in memory, so extremely large datasets may need streaming
in a future iteration.
