package httpresponse

import (
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gofiber/fiber/v3"
)

func TestEnvelopes(t *testing.T) {
	app := fiber.New()
	app.Get("/ok", func(c fiber.Ctx) error { return OK(c, fiber.Map{"id": "1"}, "done") })
	app.Post("/created", func(c fiber.Ctx) error { return Created(c, fiber.Map{"id": "2"}, "created") })
	app.Get("/page", func(c fiber.Ctx) error { return Page[string](c, nil, "listed", 2, 10) })
	app.Get("/page-count", func(c fiber.Ctx) error { return PageWithCount(c, []string{"a"}, "listed", 1, 20, 5) })
	app.Delete("/nocontent", func(c fiber.Ctx) error { return NoContent(c) })
	app.Get("/err", func(c fiber.Ctx) error { return Error(c, http.StatusNotFound, "not found") })

	tests := []struct {
		method     string
		path       string
		wantStatus int
		wantBody   string
	}{
		{http.MethodGet, "/ok", http.StatusOK, `{"status_code":200,"data":{"id":"1"},"message":"done","metadata":null}`},
		{http.MethodPost, "/created", http.StatusCreated, `{"status_code":201,"data":{"id":"2"},"message":"created","metadata":null}`},
		{http.MethodGet, "/page", http.StatusOK, `{"status_code":200,"data":[],"message":"listed","metadata":{"pagination":{"page":2,"page_size":10,"count":0}}}`},
		{http.MethodGet, "/page-count", http.StatusOK, `{"status_code":200,"data":["a"],"message":"listed","metadata":{"pagination":{"page":1,"page_size":20,"count":5}}}`},
		{http.MethodDelete, "/nocontent", http.StatusNoContent, ``},
		{http.MethodGet, "/err", http.StatusNotFound, `{"status_code":404,"data":null,"message":"not found","metadata":null}`},
	}
	for _, tt := range tests {
		t.Run(tt.path, func(t *testing.T) {
			res, err := app.Test(httptest.NewRequest(tt.method, tt.path, nil))
			if err != nil {
				t.Fatal(err)
			}
			defer res.Body.Close()
			body, err := io.ReadAll(res.Body)
			if err != nil {
				t.Fatal(err)
			}
			if res.StatusCode != tt.wantStatus || string(body) != tt.wantBody {
				t.Fatalf("got %d %s, want %d %s", res.StatusCode, body, tt.wantStatus, tt.wantBody)
			}
		})
	}
}
