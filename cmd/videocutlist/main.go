package main

import (
	"context"
	"errors"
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
	var err error
	switch {
	case len(os.Args) == 1:
		cfg, loadErr := config.Load()
		if loadErr != nil {
			log.Fatal(loadErr)
		}
		err = application.Run(ctx, cfg, nil)
	case len(os.Args) == 2 && (os.Args[1] == "export-backup-proof" || os.Args[1] == "export-restore-ownership"):
		err = runExportOwnershipCommand(ctx, os.Args[1])
	default:
		err = errors.New("usage: videocutlist [export-backup-proof|export-restore-ownership]")
	}
	if err != nil {
		log.Fatal(err)
	}
}
