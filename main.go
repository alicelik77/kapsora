package main

import (
	"log/slog"
	"os"

	"github.com/celikbros/kapsora/internal/app/server"
)

func main() {
	if err := server.RunPanel(); err != nil {
		slog.Error("panel exited", "error", err)
		os.Exit(1)
	}
}
