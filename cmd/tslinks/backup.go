package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"time"

	"github.com/hardiksethi22/tslinks/internal/store"
)

func runBackup(args []string) int {
	fs := flag.NewFlagSet("backup", flag.ContinueOnError)
	dbPath := fs.String("db", "", "path to source tslinks.db (required)")
	outPath := fs.String("out", "", "destination backup file path (required)")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if *dbPath == "" || *outPath == "" {
		fmt.Fprintln(os.Stderr, "usage: tslinks backup --db /data/tslinks.db --out backup.db")
		return 2
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	st, err := store.Open(*dbPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "open database: %v\n", err)
		return 1
	}
	defer st.Close()

	if err := st.BackupTo(ctx, *outPath); err != nil {
		fmt.Fprintf(os.Stderr, "backup failed: %v\n", err)
		return 1
	}
	fmt.Printf("backup verified and written to %s\n", *outPath)
	return 0
}

func runRestore(args []string) int {
	fs := flag.NewFlagSet("restore", flag.ContinueOnError)
	fromPath := fs.String("from", "", "source backup file path (required)")
	dbPath := fs.String("db", "", "destination tslinks.db path (stop tslinks first; required)")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if *fromPath == "" || *dbPath == "" {
		fmt.Fprintln(os.Stderr, "usage: tslinks restore --from backup.db --db /data/tslinks.db")
		return 2
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	if err := store.RestoreDatabase(ctx, *fromPath, *dbPath); err != nil {
		fmt.Fprintf(os.Stderr, "restore failed: %v\n", err)
		return 1
	}
	fmt.Printf("restored %s -> %s (note: tsnet node identities under data/tsnet/ must be backed up separately)\n", *fromPath, *dbPath)
	return 0
}
