package main

import (
	"context"
	"log"
	"os"
	"os/signal"
	"strings"
	"syscall"

	"videocutlist/internal/application"
	"videocutlist/internal/mediatools"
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
		tools, toolErr := mediatools.Configured(ctx, mediatools.Pair{FFmpeg: cfg.FFmpegPath, FFprobe: cfg.FFprobePath})
		if toolErr != nil {
			log.Fatalf("Media tools: %v. Install FFmpeg with FFprobe (Debian/Ubuntu: apt install ffmpeg) or set VIDEOCUTLIST_FFMPEG_PATH and VIDEOCUTLIST_FFPROBE_PATH.", toolErr)
		}
		if len(tools.Missing) > 0 {
			log.Printf("Some media features are unavailable. Missing FFmpeg components: %s", strings.Join(tools.Missing, ", "))
		}
		cfg.FFmpegPath, cfg.FFprobePath = tools.Paths.FFmpeg, tools.Paths.FFprobe
		err = application.Run(ctx, cfg, nil)
	} else {
		err = application.ExportOwnership(ctx, cfg, os.Args[1] == "export-restore-ownership")
	}
	if err != nil {
		log.Fatal(err)
	}
}
