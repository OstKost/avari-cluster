// avari-bot runs the minimal Avari Cluster Telegram bot. It reads the Bot
// Token from a private 0600 file, configures the Web App Menu Button and
// answers /start with the trusted TMA start URL. It requires only outbound
// HTTPS access to Telegram.
package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"os"
	"os/signal"
	"syscall"

	"github.com/OstKost/avari-cluster/backend/internal/telegrambot"
)

func main() {
	configPath := flag.String("config", "/etc/avari-bot/config.json", "path to avari-bot JSON configuration")
	flag.Parse()
	if flag.NArg() != 0 {
		fmt.Fprintln(os.Stderr, "avari-bot: unexpected positional arguments")
		os.Exit(2)
	}
	cfg, err := telegrambot.LoadConfig(*configPath)
	if err != nil {
		log.Fatal(err)
	}
	token, err := telegrambot.LoadToken(cfg.TokenFile)
	if err != nil {
		log.Fatal(err)
	}
	bot, err := telegrambot.New(cfg, token, log.Default())
	if err != nil {
		log.Fatal(err)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := bot.Run(ctx); err != nil {
		log.Fatalf("avari-bot stopped: %v", err)
	}
}
