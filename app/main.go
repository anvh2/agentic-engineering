package main

import (
	"log/slog"
	"os"

	"github.com/anvh2/agentic-engineering/app/cmd"
)

func main() {
	if err := cmd.Run(); err != nil {
		slog.Error("run desktop application", "error", err)
		os.Exit(1)
	}
}
