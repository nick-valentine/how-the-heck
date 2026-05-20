package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/nick-valentine/how-the-heck/internal/agent"
	"github.com/nick-valentine/how-the-heck/internal/config"
	"github.com/nick-valentine/how-the-heck/internal/db"
	"github.com/nick-valentine/how-the-heck/internal/executor"
)

const version = "1.0.0"

func main() {
	initFlag := flag.Bool("init", false, "Initialize local database storage and agents")
	versionFlag := flag.Bool("version", false, "Display how-the-heck version information")
	interactiveFlag := flag.Bool("interactive", true, "Prompt for verification before executing commands")
	flag.Usage = displayUsage

	flag.Parse()

	if *versionFlag {
		fmt.Printf("hth version %s\n", version)
		return
	}

	cfg, err := config.Load()
	if err != nil {
		fmt.Printf("\033[31;1mError loading configuration:\033[0m %v\n", err)
		os.Exit(1)
	}

	database := db.NewDB(cfg.DBPath)

	if *initFlag {
		fmt.Println("\033[34;1m⌛ Initializing database and agents...\033[0m")
		if err := database.Init(); err != nil {
			fmt.Printf("\033[31;1m❌ Initialization failed:\033[0m %v\n", err)
			os.Exit(1)
		}
		fmt.Printf("\033[32;1m✓ System successfully initialized!\033[0m DB path: %s\n", cfg.DBPath)
		return
	}

	// Lazy initialize DB if not initialized
	if err := database.Init(); err != nil {
		fmt.Printf("\033[31;1m❌ Database initialization verify failed:\033[0m %v. Make sure you run 'hth --init'\n", err)
		os.Exit(1)
	}

	args := flag.Args()
	if len(args) == 0 {
		displayUsage()
		os.Exit(0)
	}

	query := strings.Join(args, " ")

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	orchestrator := agent.NewOrchestrator(cfg)
	fmt.Printf("\033[34;1m🔍 Querying virtual agents:\033[0m \"%s\"...\n", query)

	suggestion, err := orchestrator.Suggest(ctx, query)
	if err != nil {
		fmt.Printf("\033[31;1m❌ Analysis failed:\033[0m %v\n", err)
		os.Exit(1)
	}

	fmt.Printf("\n\033[32;1m🤖 Agent Feedback:\033[0m %s\n", suggestion.Description)
	if !suggestion.Safe {
		fmt.Println("\033[31;1m⚠️ WARNING: The safety auditor flagged this suggestion as potentially destructive!\033[0m")
	}

	runCommand := executor.NewExecutor(*interactiveFlag)
	result, err := runCommand.Execute(ctx, suggestion.Command)

	var success = false
	if err != nil {
		fmt.Printf("\033[31;1m❌ Execution error:\033[0m %v\n", err)
	} else {
		success = result.ExitCode == 0
		fmt.Printf("\n\033[34;1m⚙ Output:\033[0m\n%s", result.Stdout)
		if result.Stderr != "" {
			fmt.Printf("\033[31;1mStderr:\033[0m\n%s", result.Stderr)
		}
		fmt.Printf("\n\033[32;1m✓ Exit code: %d\033[0m (Duration: %v)\n", result.ExitCode, result.Duration.Round(time.Millisecond))
	}

	if logErr := database.SaveLog(query, suggestion.Command, success); logErr != nil {
		fmt.Printf("\033[33m⚠ Warning saving execution history:\033[0m %v\n", logErr)
	}
}

func displayUsage() {
	fmt.Println(`How the Heck (hth) - AI Command Runner

Usage:
  hth [options] "your query here"

Options:
  --init         Initialize local database structures and agents
  --version      Print utility version details
  --interactive  Request confirmation prompt before running commands (default: true)
  -h, --help     Show this usage description

Global Environment Variables:
  HTH_PROVIDER   Selected AI provider (choices: openai, anthropic, ollama) [default: openai]
  HTH_MODEL      Target model name (e.g. gpt-4o, claude-3-5-sonnet-20241022, llama3)
  HTH_DB_PATH    Path to the local log database [default: ~/.hth/hth.db]

Provider-Specific Environment Variables:

  [OpenAI] (HTH_PROVIDER="openai")
    OPENAI_API_KEY     Your OpenAI API key (required for official endpoints)
    OPENAI_API_BASE    Custom base URL for local/alternative models (optional)
                       Example: http://localhost:1234/v1 (makes API key optional)
    HTH_MODEL          defaults to "gpt-4o"

  [Anthropic] (HTH_PROVIDER="anthropic")
    ANTHROPIC_API_KEY  Your Anthropic API key (or OPENAI_API_KEY fallback)
    HTH_MODEL          defaults to "claude-3-5-sonnet-20241022"

  [Ollama] (HTH_PROVIDER="ollama")
    No API keys are required. Ensure Ollama daemon is running at http://localhost:11434.
    HTH_MODEL          defaults to "llama3"

Example:
  hth "get disk space"
  hth "get the docker system df in mb and without colors"`)
}
