package config

import (
	"errors"
	"os"
	"strconv"
	"time"

	"github.com/joho/godotenv"
)

type Config struct {
	DBUrl             string
	Port              int
	DBMaxOpenConns    int
	DBMaxIdleConns    int
	DBConnMaxLifetime time.Duration
}

var (
	ErrEmptyDBUrl = errors.New("empty DATABSE_URL env")
)

func Load() (Config, error) {
	_ = godotenv.Load()

	dbUrl := getEnv("DATABASE_URL", "")
	if dbUrl == "" {
		return Config{}, ErrEmptyDBUrl
	}

	port := getEnvInt("PORT", 3000)
	dbMaxOpenConns := getEnvInt("DB_MAX_OPEN_CONNS", 25)
	dbMaxIdleConns := getEnvInt("DB_MAX_IDLE_CONNS", 25)
	dbConnMaxLifetime := getEnvDuration("DB_CONN_MAX_LIFETIME", 5*time.Minute)

	return Config{
		DBUrl:             dbUrl,
		Port:              port,
		DBMaxOpenConns:    dbMaxOpenConns,
		DBMaxIdleConns:    dbMaxIdleConns,
		DBConnMaxLifetime: dbConnMaxLifetime,
	}, nil
}

func getEnv(key string, fallback string) string {
	env := os.Getenv(key)
	if env == "" {
		return fallback
	}

	return env
}

func getEnvInt(key string, fallback int) int {
	env := os.Getenv(key)
	val, err := strconv.Atoi(env)
	if err != nil || env == "" {
		return fallback
	}

	return val
}

func getEnvDuration(key string, fallback time.Duration) time.Duration {
	env := os.Getenv(key)
	val, err := time.ParseDuration(env)
	if err != nil || env == "" {
		return fallback
	}

	return val
}
