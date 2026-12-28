package redact

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
)

func TestURLDropsCredentials(t *testing.T) {
	_, err := http.Get("http://127.0.0.1:1/games?apikey=hunter2")
	if err == nil {
		t.Fatal("expected a connection error")
	}
	got := URL(fmt.Errorf("lookup: %w", err)).Error()
	if strings.Contains(got, "hunter2") || got == "" {
		t.Fatalf("%q", got)
	}
}
