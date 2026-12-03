# S3 Backup Uploader

CLI Go untuk mengunggah file backup ke object storage yang kompatibel dengan S3.

## Struktur kode

- `main.go`: entry point, parsing flag, pemuatan `.env`, dan inisialisasi storage.
- `cmd/uploader/`: alur upload, pemindaian file/direktori, skip object yang sudah ada, upload paralel, serta kebijakan cleanup backup lama.
- `cmd/storage/`: operasi dasar S3-compatible seperti upload, cek keberadaan object, list object, dan delete object.
- Cleanup menerima interface storage melalui parameter sehingga kebijakan umur backup dapat diuji dengan fake storage tanpa koneksi S3.
- `cmd/uploader/uploader_test.go`: tes alur upload dan cleanup dengan fake storage (tanpa koneksi S3).
- `cmd/storage/object_exists_test.go`: tes pengecekan keberadaan object.

## Fitur

- Upload satu atau beberapa file maupun direktori secara rekursif.
- Upload beberapa file secara paralel.
- Isi direktori yang dipilih disimpan di bawah `--prefix`; nama direktori pilihan tidak ditambahkan ke object key.
- Melewati file jika object dengan key yang sama sudah ada di bucket.
- Setelah semua upload berhasil, menghapus object di bawah prefix yang lebih lama dari 7 hari.

> **Perhatian:** cleanup otomatis dapat menghapus backup lama. Pastikan prefix dan bucket benar sebelum menjalankan upload.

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

Flag global harus ditulis sebelum command:

```powershell
go run . --env-file .env --prefix db_backup upload .\backup.sql.gz
go run . --env-file .env --prefix db_backup upload .\backup-folder
go run . --env-file .env --prefix db_backup upload .\first.sql.gz .\second.sql.gz
```

Pada Linux, ganti path file dengan path Linux, misalnya `/home/user/backups`.

Contoh struktur key:

```text
Input:  backup-folder/nested/dump.sql.gz
Prefix: db_backup
Key:    db_backup/nested/dump.sql.gz
```

Untuk menampilkan bantuan:

```powershell
go run . --help
```

## Build Linux x86_64

Dari PowerShell di Windows:

```powershell
$env:GOOS = "linux"
$env:GOARCH = "amd64"
$env:CGO_ENABLED = "0"
go build -o backup-uploader-linux-amd64 .
```

`amd64` adalah target Go untuk Linux x86_64. Setelah menyalin binary ke server:

```bash
chmod +x backup-uploader-linux-amd64
./backup-uploader-linux-amd64 --env-file /etc/backup-uploader.env --prefix db_backup upload /path/to/backup-folder
```

## Pengujian

Tes unit menggunakan mock dan tidak memerlukan koneksi ke object storage:

```powershell
go test ./...
go test -race ./...
```
