package bootstrap

import (
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestUserHTTPFlow(t *testing.T) {
	app := NewAPI(nil)
	request := func(method, path, body, contentType string, wantStatus int) []byte {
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
		got, err := io.ReadAll(res.Body)
		if err != nil {
			t.Fatal(err)
		}
		if res.StatusCode != wantStatus {
			t.Fatalf("%s %s = %d %s, want %d", method, path, res.StatusCode, got, wantStatus)
		}
		return got
	}

	if got := request(http.MethodGet, "/healthz", "", "", http.StatusOK); string(got) != `{"status_code":200,"data":{"status":"ok"},"message":"ok","metadata":null}` {
		t.Fatalf("health response = %s", got)
	}
	if got := request(http.MethodPost, "/users", `{`, "application/json", http.StatusBadRequest); string(got) != `{"status_code":400,"data":null,"message":"invalid JSON body","metadata":null}` {
		t.Fatalf("error response = %s", got)
	}
	request(http.MethodGet, "/no-such-route", "", "", http.StatusNotFound)
	request(http.MethodPost, "/users", `{}`, "text/plain", http.StatusUnsupportedMediaType)
	request(http.MethodPost, "/users", `{"name":"","email":"bad"}`, "application/json", http.StatusUnprocessableEntity)

	created := request(http.MethodPost, "/users", `{"name":"Ada","email":"ada@example.com"}`, "application/json", http.StatusOK)
	var createdBody struct {
		StatusCode int `json:"status_code"`
		Data       struct {
			ID    string `json:"id"`
			Email string `json:"email"`
		} `json:"data"`
		Message string `json:"message"`
	}
	if err := json.Unmarshal(created, &createdBody); err != nil || createdBody.StatusCode != http.StatusOK ||
		createdBody.Message != "user created" || createdBody.Data.ID == "" || createdBody.Data.Email != "ada@example.com" {
		t.Fatalf("created user = %s, decode error = %v", created, err)
	}
	user := createdBody.Data
	if got := request(http.MethodPost, "/users", `{"name":"Other","email":"ADA@example.com"}`, "application/json", http.StatusConflict); string(got) != `{"status_code":409,"data":null,"message":"email already exists","metadata":null}` {
		t.Fatalf("conflict response = %s", got)
	}
	if got := request(http.MethodGet, "/users/unknown", "", "", http.StatusNotFound); string(got) != `{"status_code":404,"data":null,"message":"user not found","metadata":null}` {
		t.Fatalf("not found response = %s", got)
	}
	request(http.MethodGet, "/users?page=0", "", "", http.StatusBadRequest)
	request(http.MethodGet, "/users?page_size=101", "", "", http.StatusBadRequest)
	got := request(http.MethodGet, "/users/"+user.ID, "", "", http.StatusOK)
	if !strings.Contains(string(got), user.Email) {
		t.Fatalf("fetched user = %s", got)
	}
	listed := request(http.MethodGet, "/users?page=1&page_size=10", "", "", http.StatusOK)
	var listBody struct {
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
		Metadata struct {
			Pagination struct {
				Page     int `json:"page"`
				PageSize int `json:"page_size"`
				Count    int `json:"count"`
			} `json:"pagination"`
		} `json:"metadata"`
	}
	if err := json.Unmarshal(listed, &listBody); err != nil || len(listBody.Data) != 1 || listBody.Data[0].ID != user.ID ||
		listBody.Metadata.Pagination.Page != 1 || listBody.Metadata.Pagination.PageSize != 10 || listBody.Metadata.Pagination.Count != 1 {
		t.Fatalf("listed users = %s, decode error = %v", listed, err)
	}
	path := fmt.Sprintf("/users?page=%d&page_size=100", math.MaxInt)
	if got := request(http.MethodGet, path, "", "", http.StatusOK); !strings.Contains(string(got), `"data":[]`) {
		t.Fatalf("out-of-range page = %s, want empty data", got)
	}
}

func TestJournalAndReadingListRoutesAreMounted(t *testing.T) {
	app := NewAPI(nil)
	for path, want := range map[string]int{"/journal-entries": http.StatusOK, "/reading-list-items": http.StatusOK} {
		res, err := app.Test(httptest.NewRequest(http.MethodGet, path, nil))
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if res.StatusCode != want {
			t.Fatalf("GET %s = %d, want %d", path, res.StatusCode, want)
		}
	}
}
