package id

import (
	"crypto/rand"
	"encoding/hex"
)

func New() string {
	return hexID(4)
}

func NewLong() string {
	return hexID(8)
}

func hexID(n int) string {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return hex.EncodeToString(b)
}
