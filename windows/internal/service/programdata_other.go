//go:build !windows

package service

import (
	"errors"
	"os"
)

// programData is ProgramData where tests run on other systems.
func programData() (string, error) {
	if pd := os.Getenv("ProgramData"); pd != "" {
		return pd, nil
	}
	return "", errors.New("no ProgramData here")
}
