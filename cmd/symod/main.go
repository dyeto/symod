// Command symod is a lightweight LLM and tool-call tracing server.
package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"text/tabwriter"
	"time"

	"golang.org/x/term"

	"github.com/dyeto/symod/internal/auth"
	"github.com/dyeto/symod/internal/pricing"
	"github.com/dyeto/symod/internal/server"
	"github.com/dyeto/symod/internal/store"
)

func main() {
	log := slog.New(slog.NewTextHandler(os.Stderr, nil))
	if len(os.Args) > 1 {
		if err := command(os.Args[1:]); err != nil {
			fmt.Fprintln(os.Stderr, "symod:", err)
			os.Exit(1)
		}
		return
	}
	if err := run(log); err != nil {
		log.Error("symod stopped", "err", err)
		os.Exit(1)
	}
}

func run(log *slog.Logger) error {
	port := env("SYMOD_PORT", "8338")
	if n, err := strconv.Atoi(port); err != nil || n < 1 || n > 65535 {
		return fmt.Errorf("invalid SYMOD_PORT %q", port)
	}
	// Listen on localhost by default. Docker sets SYMOD_HOST=0.0.0.0.
	host := env("SYMOD_HOST", "127.0.0.1")
	authCfg, err := auth.ConfigFromEnv(os.Getenv)
	if err != nil {
		return err
	}
	dbPath := env("SYMOD_DB", "./symod.db")
	retention, err := parseRetention(os.Getenv("SYMOD_RETENTION"))
	if err != nil {
		return err
	}
	if path := os.Getenv("SYMOD_PRICES"); path != "" {
		n, err := pricing.LoadFile(path)
		if err != nil {
			return fmt.Errorf("SYMOD_PRICES: %w", err)
		}
		log.Info("loaded prices", "file", path, "models", n)
	}

	st, err := store.Open(dbPath)
	if err != nil {
		return err
	}
	defer st.Close()
	if n, err := st.Reprice(context.Background(), func(m string, in, out, cr, cw int64) (float64, bool) {
		return pricing.Cost(m, pricing.Usage{Input: in, Output: out, CacheRead: cr, CacheWrite: cw})
	}); err != nil {
		return fmt.Errorf("reprice: %w", err)
	} else if n > 0 {
		log.Info("priced stored spans", "spans", n)
	}
	writer := store.NewWriter(st, log, 500*time.Millisecond, 1000)

	authSvc := auth.New(st, authCfg, log)
	if err := authSvc.Start(context.Background(), "http://localhost:"+port); err != nil {
		return fmt.Errorf("auth: %w", err)
	}
	if authCfg.Enabled {
		log.Info("authentication is on", "session_days", authCfg.SessionDays)
	} else if !isLoopback(host) {
		log.Warn("authentication is off and symod listens on " + host + ": anyone who can reach the port can read the traces. Set SYMOD_ENABLE_AUTH=true.")
	}

	srv := &http.Server{
		Addr:              net.JoinHostPort(host, port),
		Handler:           server.Handler(st, writer, authSvc, log),
		ReadHeaderTimeout: 10 * time.Second,
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if retention > 0 {
		log.Info("retention is on: traces outside experiments are deleted after " + retention.String())
		go prune(ctx, st, retention, log)
	}
	errc := make(chan error, 1)
	go func() {
		log.Info("symod listening", "url", "http://localhost:"+port, "db", dbPath)
		errc <- srv.ListenAndServe()
	}()

	select {
	case err := <-errc:
		writer.Close()
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	case <-ctx.Done():
	}
	log.Info("shutting down")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	err = srv.Shutdown(shutdownCtx)
	writer.Close() // after the server stops, so no Enqueue runs after Close
	return err
}

// parseRetention reads SYMOD_RETENTION: days ("30d") or a Go duration
// ("720h"), at least an hour. "" turns retention off (0).
func parseRetention(v string) (time.Duration, error) {
	v = strings.TrimSpace(v)
	if v == "" {
		return 0, nil
	}
	var d time.Duration
	if days, ok := strings.CutSuffix(v, "d"); ok {
		n, err := strconv.Atoi(days)
		if err != nil {
			return 0, fmt.Errorf("invalid SYMOD_RETENTION %q: use days (30d) or hours (720h)", v)
		}
		d = time.Duration(n) * 24 * time.Hour
	} else {
		var err error
		if d, err = time.ParseDuration(v); err != nil {
			return 0, fmt.Errorf("invalid SYMOD_RETENTION %q: use days (30d) or hours (720h)", v)
		}
	}
	if d < time.Hour {
		return 0, fmt.Errorf("SYMOD_RETENTION %q is shorter than 1 hour", v)
	}
	return d, nil
}

// pruneEvery is how often retention runs, after a first run at startup.
const pruneEvery = time.Hour

// prune deletes the traces older than retention, outside experiments, now
// and then every pruneEvery, until ctx is done.
func prune(ctx context.Context, st *store.Store, retention time.Duration, log *slog.Logger) {
	t := time.NewTicker(pruneEvery)
	defer t.Stop()
	for {
		res, err := st.DeleteOldTraces(ctx, time.Now().Add(-retention).UnixNano())
		switch {
		case err != nil && ctx.Err() == nil:
			log.Error("retention", "err", err)
		case res.Traces > 0:
			log.Info("retention deleted old traces", "traces", res.Traces, "session_scores", res.SessionScores)
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// isLoopback reports whether host only accepts local connections.
func isLoopback(host string) bool {
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

const usage = `usage:
  symod                                 run the server (configured with SYMOD_* environment variables)
  symod user add <username> --role <role> [-g]  create an account
  symod user set-password <username> [-g]       change a password and log the account out everywhere
  symod user list                               list the accounts
  symod user delete <username>                  delete an account (not the only active admin)

Roles: viewer (reads everything, changes nothing), member (also creates API
keys and revokes its own, changes settings), admin (also manages every key and
account).
The password is asked twice in a terminal (docker exec -it), or read from
standard input otherwise (echo "$PW" | docker exec -i <container> symod user add alice --role member).
With -g (--generate), a random password is generated and printed once.`

// command runs a subcommand.
func command(args []string) error {
	switch args[0] {
	case "user":
		return userCommand(args[1:])
	case "-h", "--help", "help":
		fmt.Println(usage)
		return nil
	default:
		return fmt.Errorf("unknown command %q (try: symod help)", args[0])
	}
}

func userCommand(args []string) error {
	// -g / --generate and --role, anywhere after the subcommand.
	generate, role, hasRole := false, "", false
	rest := args[:0:0]
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "-g" || a == "--generate":
			generate = true
		case a == "--role" || a == "-r":
			if i+1 >= len(args) {
				return errors.New("--role needs a value: viewer, member or admin")
			}
			role, hasRole = args[i+1], true
			i++
		case strings.HasPrefix(a, "--role="):
			role, hasRole = strings.TrimPrefix(a, "--role="), true
		default:
			rest = append(rest, a)
		}
	}
	args = rest
	if len(args) == 0 || generate && args[0] != "add" && args[0] != "set-password" || hasRole && args[0] != "add" {
		return errors.New(usage)
	}
	if args[0] == "add" && !store.ValidRole(role) {
		return errors.New("choose the role with --role viewer, --role member or --role admin")
	}
	need := 2
	if args[0] == "list" {
		need = 1
	}
	if len(args) != need {
		return errors.New(usage)
	}
	st, err := store.Open(env("SYMOD_DB", "./symod.db"))
	if err != nil {
		return err
	}
	defer st.Close()
	ctx := context.Background()

	switch args[0] {
	case "add":
		pw, err := password(generate)
		if err != nil {
			return err
		}
		if err := auth.AddUser(ctx, st, args[1], pw, role); err != nil {
			return err
		}
		fmt.Printf("Account %s created (%s). They can change the password in Settings → Profile.\n", args[1], role)
		printGenerated(generate, pw)
	case "set-password":
		pw, err := password(generate)
		if err != nil {
			return err
		}
		if err := auth.SetUserPassword(ctx, st, args[1], pw); err != nil {
			return err
		}
		fmt.Printf("Password of %s changed. They are logged out everywhere.\n", args[1])
		printGenerated(generate, pw)
	case "delete":
		if err := auth.DeleteUser(ctx, st, args[1]); err != nil {
			return err
		}
		fmt.Printf("Account %s deleted. The API keys it created keep working.\n", args[1])
	case "list":
		users, err := st.ListUsers(ctx)
		if err != nil {
			return err
		}
		if len(users) == 0 {
			fmt.Println("No accounts yet.")
			return nil
		}
		w := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
		fmt.Fprintln(w, "USERNAME\tNAME\tROLE\tCREATED\t")
		for _, u := range users {
			state := ""
			if u.Disabled {
				state = "disabled"
			}
			fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\n", u.Username, u.Name, u.Role,
				time.Unix(0, u.CreatedAt).UTC().Format("2006-01-02 15:04 UTC"), state)
		}
		return w.Flush()
	default:
		return fmt.Errorf("unknown user command %q (try: symod help)", args[0])
	}
	return nil
}

// password generates one (-g) or reads it.
func password(generate bool) (string, error) {
	if generate {
		return auth.GeneratePassword(), nil
	}
	return readPassword()
}

func printGenerated(generate bool, pw string) {
	if generate {
		fmt.Printf("Password: %s\nIt is not shown again.\n", pw)
	}
}

// readPassword asks for a password twice, hidden, in a terminal; otherwise it
// reads the first line of standard input.
func readPassword() (string, error) {
	fd := int(os.Stdin.Fd())
	if !term.IsTerminal(fd) {
		line, err := bufio.NewReader(io.LimitReader(os.Stdin, 4096)).ReadString('\n')
		if err != nil && !errors.Is(err, io.EOF) {
			return "", err
		}
		pw := strings.TrimRight(line, "\r\n")
		if pw == "" {
			return "", errors.New("no password: run in a terminal (docker exec -it) or pass it on standard input")
		}
		return pw, auth.ValidPassword(pw)
	}
	for {
		fmt.Fprint(os.Stderr, "New password: ")
		a, err := term.ReadPassword(fd)
		fmt.Fprintln(os.Stderr)
		if err != nil {
			return "", err
		}
		if err := auth.ValidPassword(string(a)); err != nil {
			fmt.Fprintln(os.Stderr, err)
			continue
		}
		fmt.Fprint(os.Stderr, "Confirm: ")
		b, err := term.ReadPassword(fd)
		fmt.Fprintln(os.Stderr)
		if err != nil {
			return "", err
		}
		if string(a) != string(b) {
			fmt.Fprintln(os.Stderr, "The passwords do not match. Try again.")
			continue
		}
		return string(a), nil
	}
}

func env(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}
