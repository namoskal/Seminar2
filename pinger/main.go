package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
)

type DBConfig struct {
	Host            string `json:"host"`
	Port            int    `json:"port"`
	DBName          string `json:"db_name"`
	SSLMode         string `json:"ssl_mode"`
	ApplicationName string `json:"application_name"`
}

func readConfig(path string) (DBConfig, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return DBConfig{}, err
	}
	var cfg DBConfig
	if err := json.Unmarshal(b, &cfg); err != nil {
		return DBConfig{}, err
	}
	if cfg.Host == "" || cfg.Port == 0 || cfg.DBName == "" {
		return DBConfig{}, errors.New("config must contain host, port, db_name")
	}
	if cfg.SSLMode == "" {
		cfg.SSLMode = "disable"
	}
	return cfg, nil
}

func buildSafeConnString(cfg DBConfig, user, pass string) (string, error) {
	u := &url.URL{
		Scheme: "postgres",
		Host:   net.JoinHostPort(cfg.Host, strconv.Itoa(cfg.Port)),
		Path:   cfg.DBName,
	}
	u.User = url.UserPassword(user, pass)

	q := u.Query()
	q.Set("sslmode", cfg.SSLMode)
	if cfg.ApplicationName != "" {
		q.Set("application_name", cfg.ApplicationName)
	}
	u.RawQuery = q.Encode()

	return u.String(), nil
}

func envDuration(name string, def time.Duration) time.Duration {
	v := os.Getenv(name)
	if v == "" {
		return def
	}
	d, err := time.ParseDuration(v)
	if err != nil {
		fmt.Fprintln(os.Stderr, ts(), "bad", name, "=", v, ":", err, "-> using default", def)
		return def
	}
	return d
}

func mustEnv(name string) string {
	v := os.Getenv(name)
	if v == "" {
		fmt.Fprintln(os.Stderr, ts(), "missing required env:", name)
		os.Exit(2)
	}
	return v
}

func ts() string { return time.Now().Format(time.RFC3339) }

func openLogFileIfSet() (io.Writer, func()) {
	p := os.Getenv("LOG_FILE")
	if p == "" {
		return nil, func() {}
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		fmt.Fprintln(os.Stderr, ts(), "cannot create log dir:", err)
		return nil, func() {}
	}
	f, err := os.OpenFile(p, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		fmt.Fprintln(os.Stderr, ts(), "cannot open LOG_FILE:", err)
		return nil, func() {}
	}
	return f, func() { _ = f.Close() }
}

var typicalVerRE = regexp.MustCompile(`^PostgreSQL\s+(16|17)\.\d+`)

func isTypicalVersion(s string) bool { return typicalVerRE.MatchString(s) }

func pingOnce(cfg DBConfig, user, pass string, timeout time.Duration, fileW io.Writer) {
	outW := io.Writer(os.Stdout)
	errW := io.Writer(os.Stderr)
	if fileW != nil {
		outW = io.MultiWriter(os.Stdout, fileW)
		errW = io.MultiWriter(os.Stderr, fileW)
	}

	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()

	dsn, err := buildSafeConnString(cfg, user, pass)
	if err != nil {
		fmt.Fprintln(errW, ts(), "build DSN error:", err)
		return
	}

	conn, err := pgx.Connect(ctx, dsn)
	if err != nil {
		fmt.Fprintln(errW, ts(), "DB ping FAILED:", err)
		return
	}
	defer conn.Close(context.Background())

	var ver string
	if err := conn.QueryRow(ctx, "SELECT VERSION();").Scan(&ver); err != nil {
		fmt.Fprintln(errW, ts(), "DB query FAILED:", err)
		return
	}

	fmt.Fprintln(outW, ts(), "DB ping OK")
	if !isTypicalVersion(ver) {
		fmt.Fprintln(outW, ts(), "UNUSUAL VERSION STRING:", ver)
	} else {
		fmt.Fprintln(outW, ts(), "VERSION:", ver)
	}
}

func main() {
	interval := envDuration("PING_INTERVAL", 5*time.Minute)
	timeout := envDuration("PING_TIMEOUT", 5*time.Second)

	user := mustEnv("DB_USER")
	pass := mustEnv("DB_PASSWORD")

	cfgPath := os.Getenv("CONFIG_PATH")
	if cfgPath == "" {
		exe, err := os.Executable()
		if err != nil {
			fmt.Fprintln(os.Stderr, ts(), "cannot get executable path:", err)
			os.Exit(1)
		}
		cfgPath = filepath.Join(filepath.Dir(exe), "dbconfig.json")
		if _, err := os.Stat(cfgPath); err != nil {
			cfgPath = "dbconfig.json"
		}
	}

	cfg, err := readConfig(cfgPath)
	if err != nil {
		fmt.Fprintln(os.Stderr, ts(), "config error:", err)
		os.Exit(1)
	}

	fileW, closeFn := openLogFileIfSet()
	defer closeFn()

	fmt.Fprintln(os.Stdout, ts(), "pinger started. interval=", interval, "timeout=", timeout)

	pingOnce(cfg, user, pass, timeout, fileW)

	t := time.NewTicker(interval)
	defer t.Stop()

	for range t.C {
		pingOnce(cfg, user, pass, timeout, fileW)
	}
}
