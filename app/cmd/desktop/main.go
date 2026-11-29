package main

import (
	"log/slog"
	"os"
)

func main() {
	if err := run(); err != nil {
		slog.Error("run desktop application", "error", err)
		os.Exit(1)
	}
}
