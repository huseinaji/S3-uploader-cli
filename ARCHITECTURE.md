# Architecture

## Overview

The project is a Go CLI organized into three layers:

| Layer | Location | Responsibility |
| --- | --- | --- |
| CLI | `main.go` | Parse arguments, validate the command, and load the environment file. |
| Upload service | `cmd/uploader/uploader.go` | Discover files, map them to object keys, upload concurrently, and clean up expired objects. |
| S3 storage | `cmd/storage/s3.go` | Configure the S3 client and implement object operations. |

The upload service depends on a storage interface rather than directly on the
AWS SDK. This lets its behavior be tested with an in-memory fake storage.

## Current CLI execution

```mermaid
flowchart TD
    A["User runs backup-uploader"] --> B["main.main"]
    B --> C["execute parses --env-file"]
    C --> D{"Help requested?"}
    D -- Yes --> E["Print usage and exit"]
    D -- No --> F{"Command is upload and paths supplied?"}
    F -- No --> G["Return validation error"]
    F -- Yes --> H["godotenv.Load(env-file)"]
    H --> I{"Environment file loaded?"}
    I -- No --> J["Return error"]
    I -- Yes --> K["Return success"]
```

**Current implementation note:** `execute` currently returns after loading the
environment file. The calls to create the S3 client and invoke the upload
service are commented out in `main.go`. Therefore, running the CLI does not
currently upload files, even though the service and storage layers are
implemented. The `--prefix` flag is also shown in the usage text but is not
currently registered by the CLI.

## Upload service flow

The following describes the behavior implemented by `uploader.Upload` when it
is called with a storage implementation:

```mermaid
flowchart TD
    A["Input paths, storage, and prefix"] --> B["collectUploadFiles"]
    B --> C{"Regular files found?"}
    C -- No --> X["Return error"]
    C -- Yes --> D["Build object keys and file metadata"]
    D --> E{"Duplicate object keys?"}
    E -- Yes --> X
    E -- No --> F["Start one goroutine per file"]
    F --> G["Check ObjectExists"]
    G --> H{"Object already exists?"}
    H -- Yes --> I["Skip upload"]
    H -- No --> J["Upload file"]
    G --> K{"Storage error?"}
    J --> K
    I --> L["Wait for all workers"]
    K -- Yes --> L
    K -- No --> L
    L --> M{"Any upload/check errors?"}
    M -- Yes --> X
    M -- No --> N["List objects under prefix"]
    N --> Q{"Listing succeeded?"}
    Q -- No --> X
    Q -- Yes --> O["Delete objects older than 7 days"]
    O --> R{"Deletion succeeded?"}
    R -- No --> X
    R -- Yes --> P["Return success"]
```

### File and key mapping

- A file passed directly is stored using its base name.
- A directory is traversed recursively; its contents keep their relative paths,
  but the selected directory's own name is omitted.
- The optional prefix is prepended to each relative path.
- MIME type is detected from the file extension. Unknown extensions use
  `application/octet-stream`.
- If multiple inputs produce the same object key, the service returns an error
  before starting uploads.
- Cleanup runs only after every existence check and upload succeeds. Objects
  without a modification time are retained.
- Listing or deleting objects during cleanup can also return an error.

For example, uploading `backup-set/nested/dump.sql` with prefix `db_backup`
produces the key `db_backup/nested/dump.sql`.

## Storage and configuration

`S3Storage` implements the uploader's storage interface using AWS SDK for Go
v2:

| Interface operation | S3 operation |
| --- | --- |
| `ObjectExists` | `HeadObject` |
| `Upload` | `PutObject` |
| `ListObjects` | Paginated `ListObjectsV2` |
| `DeleteObject` | `DeleteObject` |

The client loads AWS configuration through the SDK's default configuration
chain. `AWS_BUCKET` is required. `AWS_ENDPOINT_URL_S3` can provide a custom
S3-compatible endpoint; path-style addressing is enabled for that compatibility.
The CLI loads the configured environment file with `godotenv` before any
potential S3 initialization.

## Tests

Uploader tests use a fake implementation of the storage interface to cover
key mapping, skipping existing objects, concurrency, error handling, and
retention cleanup without making network calls. Storage tests use a small fake
S3 API for object-existence behavior.
