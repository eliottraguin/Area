package api_test

import (
	"context"
	"fmt"
	"html"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/eliottraguin/area/server/internal/identity"
)

// TestOIDCBrowser runs the test-only client against Chi and a disposable DB.
// Run with AREA_TEST_OIDC_BROWSER=1 after installing web's Chromium.
func TestOIDCBrowser(t *testing.T) {
	if os.Getenv("AREA_TEST_OIDC_BROWSER") != "1" {
		t.Skip("opt in with AREA_TEST_OIDC_BROWSER=1")
	}
	mux := http.NewServeMux()
	srv := httptest.NewUnstartedServer(mux)
	defer srv.Close()
	base := "http://" + srv.Listener.Addr().String()
	a := newOIDCApp(t, base)
	const email = "person@yahoo.test"
	const password = "example-passphrase"
	var delivery identity.ConfirmationDelivery
	err := identity.RegisterAccount(t.Context(), a.pool, email, password, time.Now(), func(_ context.Context, _ pgx.Tx, d identity.ConfirmationDelivery, _ time.Time) error {
		delivery = d
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	err = identity.DeliverConfirmation(t.Context(), a.pool, delivery, "832941", time.Now, func(context.Context, string, string, time.Time) error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	if err := identity.ConfirmAccount(t.Context(), a.pool, email, "832941", password, time.Now); err != nil {
		t.Fatal(err)
	}

	mux.Handle("/", a.handler)
	mux.HandleFunc("/finish", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		fmt.Fprint(w, `<button>Sign in with Google</button>`)
	})
	// Use a different site so Chromium enforces SameSite and tests the
	// top-level return to AREA with a cookie the provider cannot see.
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if len(r.Cookies()) != 0 {
			t.Error("AREA cookie reached the provider")
		}
		state := html.EscapeString(r.URL.Query().Get("state"))
		w.Header().Set("Content-Type", "text/html")
		for _, subject := range []string{"alice", "bob", "invalid"} {
			code := state + "." + subject
			if subject == "invalid" {
				code = "invalid"
			}
			fmt.Fprintf(w, `<a href="%s/oidc/google/callback?state=%s&amp;code=%s">%s</a>`, base, state, code, subject)
		}
	}))
	defer provider.Close()
	a.provider.base = strings.Replace(provider.URL, "127.0.0.1", "localhost", 1)
	srv.Start()
	script, err := os.Open("testdata/oidc-browser.mjs")
	if err != nil {
		t.Fatal(err)
	}
	defer script.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 60*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "node", "--input-type=module", "-", srv.URL)
	cmd.Dir = filepath.Join("..", "..", "..", "web")
	cmd.Stdin = script
	if data, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("browser failed: %v %s", err, data)
	}
}
