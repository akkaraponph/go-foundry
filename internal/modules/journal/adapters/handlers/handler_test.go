package handlers_test

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gofiber/fiber/v3"
	"golang-hexagonal-base/internal/modules/journal/adapters/handlers"
	"golang-hexagonal-base/internal/modules/journal/adapters/repositories"
	"golang-hexagonal-base/internal/modules/journal/services"
	"golang-hexagonal-base/internal/platform/database/store"
	"golang-hexagonal-base/internal/platform/httpresponse"
)

func newApp() *fiber.App {
	app := fiber.New(fiber.Config{ErrorHandler: func(c fiber.Ctx, err error) error {
		status, message, _ := httpresponse.ErrorStatus(err)
		return httpresponse.Error(c, status, message)
	}})
	service := services.NewService(repositories.NewJournalRepository(store.NewStore()))
	handlers.RegisterRoutes(app, handlers.NewHandler(service))
	return app
}

func TestJournalEntryHTTPFlow(t *testing.T) {
	app := newApp()
	do := func(method, path, body, contentType string, want int) []byte {
		t.Helper()
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		if contentType != "" {
			req.Header.Set("Content-Type", contentType)
		}
		res, err := app.Test(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		got, _ := io.ReadAll(res.Body)
		if res.StatusCode != want {
			t.Fatalf("%s %s = %d %s, want %d", method, path, res.StatusCode, got, want)
		}
		return got
	}
	const jsonType = "application/json"

	do(http.MethodPost, "/journal-entries", `{}`, "text/plain", http.StatusUnsupportedMediaType)
	do(http.MethodPost, "/journal-entries", `{`, jsonType, http.StatusBadRequest)
	do(http.MethodPost, "/journal-entries", `{"title":"Monday"}`, jsonType, http.StatusUnprocessableEntity)
	do(http.MethodPost, "/journal-entries", `{"title":"`+strings.Repeat("a", 201)+`","body":"x"}`, jsonType, http.StatusUnprocessableEntity)

	created := do(http.MethodPost, "/journal-entries", `{"title":" Monday ","body":" Wrote a draft. "}`, jsonType, http.StatusOK)
	var body struct {
		Data struct {
			ID    string `json:"id"`
			Title string `json:"title"`
			Body  string `json:"body"`
		} `json:"data"`
	}
	if err := json.Unmarshal(created, &body); err != nil || body.Data.ID == "" || body.Data.Title != "Monday" || body.Data.Body != "Wrote a draft." {
		t.Fatalf("created = %s, err = %v", created, err)
	}
	path := "/journal-entries/" + body.Data.ID

	if got := do(http.MethodGet, path, "", "", http.StatusOK); !strings.Contains(string(got), "Wrote a draft.") {
		t.Fatalf("get = %s", got)
	}
	do(http.MethodPut, path, `{"title":"Monday","body":"Finished."}`, jsonType, http.StatusOK)
	do(http.MethodPut, path, `{"title":"","body":"x"}`, jsonType, http.StatusUnprocessableEntity)
	do(http.MethodPut, "/journal-entries/unknown", `{"title":"a","body":"b"}`, jsonType, http.StatusNotFound)
	if got := do(http.MethodGet, "/journal-entries/unknown", "", "", http.StatusNotFound); string(got) != `{"status_code":404,"data":null,"message":"journal entry not found","metadata":null}` {
		t.Fatalf("not found = %s", got)
	}

	if got := do(http.MethodGet, "/journal-entries?page=1&page_size=10", "", "", http.StatusOK); !strings.Contains(string(got), `"count":1`) {
		t.Fatalf("list = %s", got)
	}
	do(http.MethodGet, "/journal-entries?page=0", "", "", http.StatusBadRequest)
	do(http.MethodGet, "/journal-entries?page_size=101", "", "", http.StatusBadRequest)

	do(http.MethodDelete, path, "", "", http.StatusOK)
	do(http.MethodDelete, path, "", "", http.StatusNotFound)
	do(http.MethodGet, path, "", "", http.StatusNotFound)
}
