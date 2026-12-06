package main

import (
	"math/rand/v2"
	"os"
	"path/filepath"

	"uuid"
)

var adjectives = []string{
	"silent",
	"curious",
	"sleepy",
	"rapid",
	"lonely",
	"wandering",
	"brave",
	"hidden",
}

var nouns = []string{
	"pulsar",
	"quark",
	"neutron",
	"photon",
	"nebula",
	"comet",
	"proton",
	"galaxy",
}

func GenerateName() string {
	return adjectives[rand.IntN(len(adjectives))] +
		"-" +
		nouns[rand.IntN(len(nouns))]
}

func GenerateID() string {
	return uuid.NewV4().String()
}

func capsuleDir() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", failf("resolve home directory for Capsule: %w", err)
	}
	return filepath.Join(home, ".local/share/capsule"), nil
}
