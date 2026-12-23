//go:build windows && latchtest

package main

import (
	"errors"
	"os"
)

// Test builds never touch the real installation.
func locate() (place, error) {
	root := os.Getenv("LATCH_SETUP_ROOT")
	if root == "" {
		return place{}, errors.New("LATCH_SETUP_ROOT is not set")
	}
	return testPlace(root), nil
}
