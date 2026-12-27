package api_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"github.com/getkin/kin-openapi/openapi3"

	"github.com/eliottraguin/area/server/internal/api"
)

// The web and Android clients develop against the responses in api/fixtures,
// named <operationId>/<status>[-<label>].json. These tests keep them true to
// the contract.
//
// The files are outside the Go module, so the test cache does not see them
// change: run with -count=1.
const fixturesDir = "../../../api/fixtures"

func TestFixturesMatchTheContract(t *testing.T) {
	doc, _ := loadRouter(t)
	files, err := fs.Glob(os.DirFS(fixturesDir), "*/*.json")
	if err != nil {
		t.Fatal(err)
	}
	if len(files) == 0 {
		t.Fatalf("no fixture found in %s", fixturesDir)
	}
	for _, file := range files {
		t.Run(file, func(t *testing.T) {
			operation, name := path.Split(file)
			code, _, _ := strings.Cut(strings.TrimSuffix(name, ".json"), "-")
			status, err := strconv.Atoi(code)
			if err != nil {
				t.Fatalf("the file name must start with a status: %v", err)
			}
			if err := checkFixture(doc, path.Clean(operation), status, readFixture(t, file)); err != nil {
				t.Fatal(err)
			}
		})
	}
}

// The check above is only worth something if a wrong fixture fails it.
func TestFixtureCheckRejectsMismatches(t *testing.T) {
	doc, _ := loadRouter(t)
	valid := readFixture(t, "getAccount/200.json")
	if err := checkFixture(doc, "getAccount", http.StatusOK, valid); err != nil {
		t.Fatalf("the unchanged fixture is rejected: %v", err)
	}
	renamed := []byte(strings.Replace(string(valid), `"email"`, `"mail"`, 1))
	retyped := []byte(strings.Replace(string(valid), `"ada@example.com"`, `42`, 1))
	for _, tc := range []struct {
		name      string
		operation string
		status    int
		body      []byte
	}{
		{"renamed field", "getAccount", http.StatusOK, renamed},
		{"wrong type", "getAccount", http.StatusOK, retyped},
		{"status of another response", "getAccount", http.StatusUnauthorized, valid},
		{"undeclared status", "getAccount", http.StatusCreated, valid},
		{"unknown operation", "getNothing", http.StatusOK, valid},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if checkFixture(doc, tc.operation, tc.status, tc.body) == nil {
				t.Fatal("the mismatch is accepted")
			}
		})
	}
}

// Where the server already gives the real answer, the fixture must be it.
func TestServerAnswersLikeTheFixtures(t *testing.T) {
	srv := newServer(t)
	for _, tc := range []struct {
		file   string
		path   string
		status int
	}{
		{"getHealth/200.json", "/health", http.StatusOK},
		{"getAccount/401.json", "/account", http.StatusUnauthorized},
		{"listServices/200.json", "/services", http.StatusOK},
	} {
		t.Run(tc.file, func(t *testing.T) {
			rec := httptest.NewRecorder()
			srv.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, tc.path, nil))
			if rec.Code != tc.status {
				t.Fatalf("status = %d, want %d", rec.Code, tc.status)
			}
			var got, want any
			if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
				t.Fatal(err)
			}
			if err := json.Unmarshal(readFixture(t, tc.file), &want); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("server answers %s, the fixture says %v", rec.Body, want)
			}
		})
	}
}

// The partial OpenAPI example and the complete client fixture must agree
// on the message triggers and reactions.
func TestMessageCatalogueExamples(t *testing.T) {
	doc, _ := loadRouter(t)
	response := declaredResponse(doc, "listServices", http.StatusOK)
	example, err := json.Marshal(response.Content.Get("application/json").Example)
	if err != nil {
		t.Fatal(err)
	}
	lookup := func(data []byte, id string) api.Service {
		t.Helper()
		var catalogue api.ServiceCatalogue
		if err := json.Unmarshal(data, &catalogue); err != nil {
			t.Fatal(err)
		}
		for _, service := range catalogue.Services {
			if service.Id == id {
				return service
			}
		}
		t.Fatalf("missing %s service", id)
		return api.Service{}
	}
	fixture := readFixture(t, "listServices/200.json")
	for _, id := range []string{"gmail", "slack"} {
		if !reflect.DeepEqual(lookup(example, id), lookup(fixture, id)) {
			t.Errorf("the documented %s catalogue differs from the client fixture", id)
		}
	}
}

func readFixture(t *testing.T, file string) []byte {
	t.Helper()
	body, err := fs.ReadFile(os.DirFS(fixturesDir), file)
	if err != nil {
		t.Fatal(err)
	}
	return body
}

// checkFixture validates a body against the response that the operation
// declares for this status. The default response does not count.
func checkFixture(doc *openapi3.T, operationID string, status int, body []byte) error {
	response := declaredResponse(doc, operationID, status)
	if response == nil {
		return fmt.Errorf("%s declares no %d response", operationID, status)
	}
	var value any
	if err := json.Unmarshal(body, &value); err != nil {
		return err
	}
	for _, media := range response.Content {
		if err := media.Schema.Value.VisitJSON(value, openapi3.VisitAsResponse()); err != nil {
			return err
		}
		if object, ok := value.(map[string]any); ok && status >= 400 && object["status"] != float64(status) {
			return errors.New("the problem status differs from the response status")
		}
		return nil
	}
	return fmt.Errorf("the %d response of %s has no body", status, operationID)
}

func declaredResponse(doc *openapi3.T, operationID string, status int) *openapi3.Response {
	for _, item := range doc.Paths.Map() {
		for _, operation := range item.Operations() {
			// The embedded contract capitalizes the ids of the source file.
			if !strings.EqualFold(operation.OperationID, operationID) {
				continue
			}
			if ref := operation.Responses.Value(strconv.Itoa(status)); ref != nil {
				return ref.Value
			}
		}
	}
	return nil
}
