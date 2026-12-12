package db_test

import (
	"strings"
	"testing"

	"github.com/polesen/datacow/internal/core/db"
)

func TestConnect_ErrorsDoNotLeakPassword(t *testing.T) {
	const secret = "sup3rsecret"

	dsns := []string{
		"mysql://datacow:" + secret + "@127.0.0.1:notaport/app",
		"bogus " + secret + " string",
	}

	for _, dsn := range dsns {
		_, err := db.Connect(dsn)
		if err == nil {
			t.Fatalf("expected an error for %q", dsn)
		}
		if strings.Contains(err.Error(), secret) {
			t.Fatalf("error leaks the secret: %v", err)
		}
	}
}
