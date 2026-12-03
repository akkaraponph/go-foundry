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
	app.Get("/page", func(c fiber.Ctx) error { return Page[string](c, nil, "listed", 2, 10) })
	app.Get("/err", func(c fiber.Ctx) error { return Error(c, http.StatusNotFound, "not found") })

	tests := []struct {
		path       string
		wantStatus int
		wantBody   string
	}{
		{"/ok", http.StatusOK, `{"status_code":200,"data":{"id":"1"},"message":"done","metadata":null}`},
		{"/page", http.StatusOK, `{"status_code":200,"data":[],"message":"listed","metadata":{"pagination":{"page":2,"page_size":10,"count":0}}}`},
		{"/err", http.StatusNotFound, `{"status_code":404,"data":null,"message":"not found","metadata":null}`},
	}
	for _, tt := range tests {
		t.Run(tt.path, func(t *testing.T) {
			res, err := app.Test(httptest.NewRequest(http.MethodGet, tt.path, nil))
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
