package oidcproviders

import (
	"fmt"
	"net/url"
	"testing"
	"testing/fstest"
)

func TestLoadProviderFolders(t *testing.T) {
	files := fstest.MapFS{}
	env := map[string]string{}
	get := func(key string) string { return env[key] }
	for _, id := range []string{"first", "second"} {
		files[id+"/provider.json"] = &fstest.MapFile{Data: []byte(fmt.Sprintf(`{
 "issuer":"https://%[1]s.example",
 "authorization_endpoint":"https://%[1]s.example/auth",
 "token_endpoint":"https://%[1]s.example/token",
 "jwks_uri":"https://%[1]s.example/keys"}`, id))}
	}
	for i, id := range []string{"first", "second"} {
		prefix := []string{"AREA_OIDC_FIRST_", "AREA_OIDC_SECOND_"}[i]
		env[prefix+"CLIENT_ID"] = id
		env[prefix+"CLIENT_SECRET"] = "test-secret"
		env[prefix+"REDIRECT_URL"] = "https://area.example/oidc/" + id + "/callback"
		registrations, err := load(files, get, false)
		if err != nil || len(registrations) != i+1 {
			t.Fatalf("load %s: %v", id, err)
		}
		for _, r := range registrations {
			u, err := url.Parse(r.Provider.AuthorizationURL("state", "nonce", "challenge"))
			if err != nil || u.Host != r.ID+".example" || u.Query().Get("client_id") != r.ID || u.Query().Get("redirect_uri") != r.Callback || u.Query().Has("prompt") {
				t.Fatalf("incorrect authorization for %s", r.ID)
			}
		}
	}
	env["AREA_OIDC_SECOND_REDIRECT_URL"] = env["AREA_OIDC_FIRST_REDIRECT_URL"]
	if _, err := load(files, get, false); err == nil {
		t.Fatal("accepted another provider's callback")
	}
}
