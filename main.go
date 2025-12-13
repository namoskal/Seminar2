package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/term"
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

func prompt(reader *bufio.Reader, label string) (string, error) {
	fmt.Print(label)
	s, err := reader.ReadString('\n')
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(s), nil
}

func promptPassword(label string) (string, error) {
	fmt.Print(label)
	pwBytes, err := term.ReadPassword(int(os.Stdin.Fd()))
	fmt.Println()
	if err != nil {
		return "", err
	}
	return string(pwBytes), nil
}

// Безопасная сборка DSN через net/url:
// логин/пароль кодируются и не могут "дописать" параметры подключения.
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

func main() {
	// Ищем конфиг рядом с бинарником; для go run — в текущей папке
	exe, err := os.Executable()
	if err != nil {
		fmt.Fprintln(os.Stderr, "cannot get executable path:", err)
		os.Exit(1)
	}
	cfgPath := filepath.Join(filepath.Dir(exe), "dbconfig.json")
	if _, err := os.Stat(cfgPath); err != nil {
		cfgPath = "dbconfig.json"
	}

	cfg, err := readConfig(cfgPath)
	if err != nil {
		fmt.Fprintln(os.Stderr, "config error:", err)
		os.Exit(1)
	}

	reader := bufio.NewReader(os.Stdin)

	user, err := prompt(reader, "DB login: ")
	if err != nil {
		fmt.Fprintln(os.Stderr, "read login error:", err)
		os.Exit(1)
	}
	pass, err := promptPassword("DB password: ")
	if err != nil {
		fmt.Fprintln(os.Stderr, "read password error:", err)
		os.Exit(1)
	}

	connStr, err := buildSafeConnString(cfg, user, pass)
	if err != nil {
		fmt.Fprintln(os.Stderr, "conn string error:", err)
		os.Exit(1)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	pool, err := pgxpool.New(ctx, connStr)
	if err != nil {
		fmt.Fprintln(os.Stderr, "connect error:", err)
		os.Exit(1)
	}
	defer pool.Close()

	var ver string
	if err := pool.QueryRow(ctx, "SELECT VERSION();").Scan(&ver); err != nil {
		fmt.Fprintln(os.Stderr, "query error:", err)
		os.Exit(1)
	}

	fmt.Println("OK. PostgreSQL:", ver)
}
