package main

import (
	"errors"
	"flag"
	"fmt"
	"log"
	"os"

	"github.com/joho/godotenv"
)

func main() {
	if err := execute(os.Args[1:]); err != nil {
		log.Printf("Error: %v", err)
		os.Exit(1)
	}
}

func execute(args []string) error {
	flags := flag.NewFlagSet("backup-uploader", flag.ContinueOnError)
	flags.Usage = printUsage
	envFile := flags.String("env-file", "/etc/backup-uploader.env", "Path to environment file")
	// prefix := flags.String("prefix", "db_backup", "S3 object key prefix")

	for i, data := range args {
		fmt.Printf("%d, %v\n", i, data)
	}

	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}

	args = flags.Args()
	if len(args) == 1 && (args[0] == "help" || args[0] == "-h" || args[0] == "--help") {
		printUsage()
		return nil
	}
	if len(args) == 0 {
		printUsage()
		return fmt.Errorf("command is required")
	}

	if args[0] != "upload" {
		return fmt.Errorf("unknown command: %s", args[0])
	}
	if len(args) < 2 {
		return fmt.Errorf("usage: backup-uploader [--env-file FILE] [--prefix PREFIX] upload <path>...")
	}

	if err := godotenv.Load(*envFile); err != nil {
		return fmt.Errorf("load env file %q: %w", *envFile, err)
	}
	return nil
	// ctx := context.Background()
	// store, err := storage.NewS3Client(ctx)
	// if err != nil {
	// 	return fmt.Errorf("create S3 client: %w", err)
	// }

	// return uploader.Upload(ctx, args[1:], store, *prefix)
}

func printUsage() {
	fmt.Println(`Usage:
  backup-uploader [--env-file FILE] [--prefix PREFIX] upload <path> [<path>...]

Commands:
  upload    Upload files or directories recursively to S3

Flags:
  --env-file FILE       Path to environment file (default "/etc/backup-uploader.env")
  --prefix PREFIX       S3 object key prefix (default "db_backup")

Global flags must appear before the command.
Multiple paths may be provided. Directories are traversed recursively, and their
contents are stored under the prefix without adding the selected directory name.
Existing objects are skipped. After all uploads succeed, objects older than 7 days
under the prefix are removed.`)
}
