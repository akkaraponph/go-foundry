package handlers_test

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gofiber/fiber/v3"
	"golang-hexagonal-base/internal/modules/reading_list/adapters/handlers"
	"golang-hexagonal-base/internal/modules/reading_list/adapters/repositories"
	"golang-hexagonal-base/internal/modules/reading_list/services"
	"golang-hexagonal-base/internal/platform/database/store"
	"golang-hexagonal-base/internal/platform/httpresponse"
)

func newApp() *fiber.App {
	app := fiber.New(fiber.Config{ErrorHandler: func(c fiber.Ctx, err error) error {
		status, message, _ := httpresponse.ErrorStatus(err)
		return httpresponse.Error(c, status, message)
	}})
	service := services.NewService(repositories.NewReadingListRepository(store.NewStore()))
	handlers.RegisterRoutes(app, handlers.NewHandler(service))
	return app
}

func TestReadingListItemHTTPFlow(t *testing.T) {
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

	do(http.MethodPost, "/reading-list-items", `{}`, "text/plain", http.StatusUnsupportedMediaType)
	do(http.MethodPost, "/reading-list-items", `{`, jsonType, http.StatusBadRequest)
	do(http.MethodPost, "/reading-list-items", `{"title":"Article"}`, jsonType, http.StatusUnprocessableEntity)
	for _, link := range []string{"ftp://example.com/a", "https://user:pass@example.com/a", "/relative", "https:///nohost"} {
		do(http.MethodPost, "/reading-list-items", `{"title":"Article","url":"`+link+`"}`, jsonType, http.StatusUnprocessableEntity)
	}

	created := do(http.MethodPost, "/reading-list-items", `{"title":" Article ","url":" https://example.com/a "}`, jsonType, http.StatusOK)
	var body struct {
		Data struct {
			ID    string `json:"id"`
			Title string `json:"title"`
			URL   string `json:"url"`
			Read  bool   `json:"read"`
		} `json:"data"`
	}
	if err := json.Unmarshal(created, &body); err != nil || body.Data.ID == "" || body.Data.Title != "Article" || body.Data.URL != "https://example.com/a" || body.Data.Read {
		t.Fatalf("created = %s, err = %v", created, err)
	}
	path := "/reading-list-items/" + body.Data.ID

	if got := do(http.MethodGet, path, "", "", http.StatusOK); !strings.Contains(string(got), "https://example.com/a") {
		t.Fatalf("get = %s", got)
	}
	if got := do(http.MethodPut, path, `{"title":"Article","url":"https://example.com/a","read":true}`, jsonType, http.StatusOK); !strings.Contains(string(got), `"read":true`) {
		t.Fatalf("update = %s", got)
	}
	do(http.MethodPut, path, `{"title":"","url":"https://example.com/a"}`, jsonType, http.StatusUnprocessableEntity)
	do(http.MethodPut, "/reading-list-items/unknown", `{"title":"a","url":"https://example.com"}`, jsonType, http.StatusNotFound)
	if got := do(http.MethodGet, "/reading-list-items/unknown", "", "", http.StatusNotFound); string(got) != `{"status_code":404,"data":null,"message":"reading list item not found","metadata":null}` {
		t.Fatalf("not found = %s", got)
	}

	if got := do(http.MethodGet, "/reading-list-items?page=1&page_size=10", "", "", http.StatusOK); !strings.Contains(string(got), `"count":1`) {
		t.Fatalf("list = %s", got)
	}
	do(http.MethodGet, "/reading-list-items?page=0", "", "", http.StatusBadRequest)
	do(http.MethodGet, "/reading-list-items?page_size=101", "", "", http.StatusBadRequest)

	do(http.MethodDelete, path, "", "", http.StatusOK)
	do(http.MethodDelete, path, "", "", http.StatusNotFound)
	do(http.MethodGet, path, "", "", http.StatusNotFound)
}
