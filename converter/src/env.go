package main

import (
	"errors"
	"os"

	"github.com/joho/godotenv"
)

// loadEnvFile reads KEY=VALUE lines from path into the process environment.
// Variables that are already set in the real environment win over the file
// (godotenv.Load never overrides). A missing file is not an error.
func loadEnvFile(path string) error {
	err := godotenv.Load(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}

func envOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
