package main

import (
	"context"
	"log"
	"os"
	"os/signal"
	"syscall"

	"videocutlist/internal/application"
	"videocutlist/internal/settings"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if len(os.Args) > 2 || len(os.Args) == 2 && os.Args[1] != "export-backup-proof" && os.Args[1] != "export-restore-ownership" {
		log.Fatal("usage: videocutlist [export-backup-proof|export-restore-ownership]")
	}
	cfg, err := config.Load()
	if err != nil {
		log.Fatal(err)
	}
	if len(os.Args) == 1 {
		err = application.Run(ctx, cfg, nil)
	} else {
		err = application.ExportOwnership(ctx, cfg, os.Args[1] == "export-restore-ownership")
	}
	if err != nil {
		log.Fatal(err)
	}
}
