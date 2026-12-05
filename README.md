# S3 Backup Uploader

CLI Go untuk mengunggah file backup ke object storage yang kompatibel dengan S3.

## Struktur kode

- `cmd/backup-uploader/main.go`: entry point, penanganan interrupt, dan exit code.
- `internal/cli/`: definisi command Cobra, flag, pemuatan `.env`, dan wiring dependency.
- `internal/uploader/`: use case upload, pemindaian file/direktori, concurrency terbatas, serta cleanup.
- `internal/storage/`: adapter AWS SDK untuk operasi S3-compatible.
- Tes use case memakai fake storage; tes CLI dapat menyuntikkan factory storage dan fungsi upload.

## Fitur

- Upload satu atau beberapa file maupun direktori secara rekursif.
- Upload beberapa file secara paralel.
- Isi direktori yang dipilih disimpan di bawah `--prefix`; nama direktori pilihan tidak ditambahkan ke object key.
- Melewati file jika object dengan key yang sama sudah ada di bucket.
- Cleanup bersifat opt-in melalui `--cleanup`; retensi default-nya 7 hari.

> **Perhatian:** cleanup dapat menghapus object lama dalam prefix yang dipilih. Gunakan prefix khusus untuk backup aplikasi ini.

## Konfigurasi

Buat file environment, misalnya `.env`:

```env
AWS_ENDPOINT_URL_S3=https://your-s3-compatible-endpoint
AWS_ACCESS_KEY_ID=your-access-key
AWS_SECRET_ACCESS_KEY=your-secret-key
AWS_REGION=your-region
AWS_BUCKET=your-bucket
```

Jangan commit file `.env` atau membagikan kredensialnya. Di server, simpan kredensial dengan izin akses terbatas atau gunakan secret manager.

## Penggunaan

Contoh penggunaan Cobra:

```powershell
go run ./cmd/backup-uploader --env-file .env upload --prefix db_backup .\backup.sql.gz
go run ./cmd/backup-uploader --env-file .env upload --prefix db_backup .\backup-folder
go run ./cmd/backup-uploader --env-file .env upload --prefix db_backup .\first.sql.gz .\second.sql.gz
```

Cleanup lama harus diminta secara eksplisit:

```powershell
go run ./cmd/backup-uploader --env-file .env upload --prefix db_backup --cleanup --retention-days 7 .\backup-folder
```

Flag upload lainnya: `--concurrency` membatasi jumlah upload paralel (default 4).
Pada Linux, ganti path file dengan path Linux, misalnya `/home/user/backups`.

Contoh struktur key:

```text
Input:  backup-folder/nested/dump.sql.gz
Prefix: db_backup
Key:    db_backup/nested/dump.sql.gz
```

Untuk menampilkan bantuan:

```powershell
go run ./cmd/backup-uploader --help
```

## Build Windows dan Linux

GitHub Actions berjalan hanya pada push ke branch `main`. Setelah tes lulus,
workflow membuat tag versi otomatis (awalan `v`, versi awal `v1.0.0`, default
bump `patch`), lalu membangun executable Windows x86_64 dan Linux x86_64.
Unduh file dari bagian **Artifacts** pada halaman run GitHub Actions:

- `backup-uploader-windows-amd64`: `backup-uploader-windows-amd64.exe`
- `backup-uploader-linux-amd64`: `backup-uploader-linux-amd64`

Untuk build lokal di Windows dengan PowerShell:

```powershell
New-Item -ItemType Directory -Force build | Out-Null
$env:GOOS = "windows"
$env:GOARCH = "amd64"
$env:CGO_ENABLED = "0"
go build -o build/backup-uploader-windows-amd64.exe ./cmd/backup-uploader
```

Untuk build Linux x86_64 dari PowerShell:

```powershell
New-Item -ItemType Directory -Force build | Out-Null
$env:GOOS = "linux"
$env:GOARCH = "amd64"
$env:CGO_ENABLED = "0"
go build -o build/backup-uploader-linux-amd64 ./cmd/backup-uploader
```

Setelah menyalin binary Linux ke server:

```bash
chmod +x backup-uploader-linux-amd64
./backup-uploader-linux-amd64 --env-file /etc/backup-uploader.env upload --prefix db_backup /path/to/backup-folder
```

## Pengujian

Tes unit menggunakan mock dan tidak memerlukan koneksi ke object storage:

```powershell
go test ./...
go test -race ./...
```
