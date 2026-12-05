package cli

import (
	"context"
	"fmt"
	"os"

	"github.com/huseinaji/S3-uploader-cli/internal/storage"
	"github.com/huseinaji/S3-uploader-cli/internal/uploader"
	"github.com/joho/godotenv"
	"github.com/spf13/cobra"
)

// Dependencies berisi fungsi dari layer lain yang dibutuhkan CLI.
// Fungsi-fungsi ini bisa diganti dengan fake saat command diuji.
type Dependencies struct {
	// NewStorage membuat implementasi uploader.Storage dari konfigurasi S3.
	NewStorage func(context.Context, storage.Config) (uploader.Storage, error)
	// Upload menjalankan use case upload dengan path, storage, dan pilihan CLI.
	Upload func(context.Context, []string, uploader.Storage, uploader.Options) error
}

// Execute menjalankan root command menggunakan context dari program utama.
func Execute(ctx context.Context) error {
	return NewRootCommand(Dependencies{}).ExecuteContext(ctx)
}

// NewRootCommand membuat command tree Cobra dan menghubungkan dependency-nya.
func NewRootCommand(dependencies Dependencies) *cobra.Command {
	// Jika pemanggil tidak memberi factory, gunakan adapter S3 sungguhan.
	if dependencies.NewStorage == nil {
		dependencies.NewStorage = func(ctx context.Context, config storage.Config) (uploader.Storage, error) {
			// Wrapper ini diperlukan karena NewS3Client mengembalikan *S3Storage,
			// sementara dependency menerima interface uploader.Storage.
			// Go tidak otomatis mengubah tipe hasil function ke interface.
			return storage.NewS3Client(ctx, config)
		}
	}
	// Default produksi adalah use case upload yang sebenarnya.
	// Tes dapat mengisi field ini dengan fungsi fake agar tidak mengakses S3.
	if dependencies.Upload == nil {
		dependencies.Upload = uploader.Upload
	}

	// Root command adalah induk untuk semua subcommand, seperti "upload".
	root := &cobra.Command{
		Use:   "backup-uploader",
		Short: "Upload files and directories to S3-compatible storage",
		// Error akan dikembalikan ke pemanggil, bukan dicetak Cobra sendiri.
		SilenceErrors: true,
		// Jangan cetak ulang usage setiap command gagal.
		SilenceUsage: true,
	}

	// Cobra akan mengisi envFile dari flag --env-file saat command dijalankan.
	var envFile string
	// PersistentFlags berarti flag ini tersedia di root dan semua subcommand.
	// StringVar mengikat flag ke alamat envFile agar nilainya tersimpan di variabel itu.
	root.PersistentFlags().StringVar(&envFile, "env-file", "/etc/backup-uploader.env", "Path to environment file")

	// Struct literal menginisialisasi beberapa field struct sekaligus.
	// Cobra kemudian memperbarui field yang sesuai ketika flag upload diberikan.
	options := uploader.Options{
		Prefix:        "db_backup",
		Concurrency:   uploader.DefaultConcurrency,
		RetentionDays: 7,
	}

	// Subcommand "upload" menerima satu atau lebih file/direktori.
	upload := &cobra.Command{
		Use:   "upload <file-or-directory>...",
		Short: "Upload files or directories",
		// Args memvalidasi argumen posisi sebelum RunE dipanggil.
		Args: cobra.MinimumNArgs(1),
		// RunE dipakai karena pekerjaan command dapat gagal dan mengembalikan error.
		RunE: func(command *cobra.Command, paths []string) error {
			// Muat variabel dari file ke environment proses.
			if err := godotenv.Load(envFile); err != nil {
				return fmt.Errorf("load env file %q: %w", envFile, err)
			}

			// Ambil konfigurasi yang diperlukan adapter dari environment.
			config := storage.Config{
				Bucket:   os.Getenv("AWS_BUCKET"),
				Endpoint: os.Getenv("AWS_ENDPOINT_URL_S3"),
			}
			// Buat adapter storage. Context memungkinkan inisialisasi dibatalkan.
			store, err := dependencies.NewStorage(command.Context(), config)
			if err != nil {
				return fmt.Errorf("create S3 client: %w", err)
			}

			// Jalankan use case dengan argumen, adapter storage, dan opsi CLI.
			if err := dependencies.Upload(command.Context(), paths, store, options); err != nil {
				return err
			}
			// nil menandakan command selesai tanpa error.
			return nil
		},
	}
	// Flags biasa hanya berlaku pada subcommand upload.
	// StringVar/IntVar/BoolVar mengikat tiap flag ke field di options.
	upload.Flags().StringVar(&options.Prefix, "prefix", options.Prefix, "S3 object key prefix")
	upload.Flags().IntVar(&options.Concurrency, "concurrency", options.Concurrency, "Maximum parallel uploads")
	upload.Flags().BoolVar(&options.Cleanup, "cleanup", false, "Delete objects older than the retention period")
	upload.Flags().IntVar(&options.RetentionDays, "retention-days", options.RetentionDays, "Object retention period when cleanup is enabled")
	// Daftarkan upload sebagai subcommand dari root.
	root.AddCommand(upload)

	// Kembalikan command agar pemanggil bisa menjalankan atau mengujinya.
	return root
}
