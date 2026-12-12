package httpresponse

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"

	"github.com/gofiber/fiber/v3"
)

func TestMapSliceNeverReturnsNil(t *testing.T) {
	got := MapSlice([]int(nil), strconv.Itoa)
	if got == nil || len(got) != 0 {
		t.Fatalf("MapSlice(nil) = %#v, want empty non-nil slice", got)
	}
	if got := MapSlice([]int{1, 2}, strconv.Itoa); len(got) != 2 || got[0] != "1" || got[1] != "2" {
		t.Fatalf("MapSlice = %v, want [1 2]", got)
	}
}

func TestMapSlicePreservesOrderDuplicatesAndInput(t *testing.T) {
	input := []int{2, 1, 2}
	got := MapSlice(input, func(value int) int { return value * 10 })
	if len(got) != 3 || got[0] != 20 || got[1] != 10 || got[2] != 20 {
		t.Fatalf("MapSlice = %v, want [20 10 20]", got)
	}
	if input[0] != 2 || input[1] != 1 || input[2] != 2 {
		t.Fatalf("MapSlice mutated input: %v", input)
	}
	if got := MapSlice([]int{}, func(value int) int { return value }); got == nil || len(got) != 0 {
		t.Fatalf("MapSlice(empty) = %#v, want non-nil empty slice", got)
	}
}

func TestPageMappedEnvelopes(t *testing.T) {
	app := fiber.New()
	app.Get("/mapped", func(c fiber.Ctx) error {
		return PageMapped(c, []int{1, 2}, strconv.Itoa, "listed", 1, 10)
	})
	app.Get("/mapped-empty", func(c fiber.Ctx) error {
		return PageMapped[int](c, nil, strconv.Itoa, "listed", 1, 10)
	})
	app.Get("/mapped-count", func(c fiber.Ctx) error {
		return PageMappedWithCount(c, []int{7}, strconv.Itoa, "listed", 2, 1, 9)
	})

	tests := []struct{ path, wantBody string }{
		{"/mapped", `{"status_code":200,"data":["1","2"],"message":"listed","metadata":{"pagination":{"page":1,"page_size":10,"count":2}}}`},
		{"/mapped-empty", `{"status_code":200,"data":[],"message":"listed","metadata":{"pagination":{"page":1,"page_size":10,"count":0}}}`},
		{"/mapped-count", `{"status_code":200,"data":["7"],"message":"listed","metadata":{"pagination":{"page":2,"page_size":1,"count":9}}}`},
	}
	for _, tt := range tests {
		t.Run(tt.path, func(t *testing.T) {
			res, err := app.Test(httptest.NewRequest(http.MethodGet, tt.path, nil))
			if err != nil {
				t.Fatal(err)
			}
			defer res.Body.Close()
			body, _ := io.ReadAll(res.Body)
			if res.StatusCode != http.StatusOK || string(body) != tt.wantBody {
				t.Fatalf("%s = %d %s, want 200 %s", tt.path, res.StatusCode, body, tt.wantBody)
			}
		})
	}
}
