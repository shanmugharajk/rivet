package proxy

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestLimitBodyRefusesADeclaredOversizeBodyUnread(t *testing.T) {
	reached := false
	next := http.HandlerFunc(func(http.ResponseWriter, *http.Request) { reached = true })

	req := httptest.NewRequest(http.MethodPost, "/", strings.NewReader("0123456789x"))
	rec := httptest.NewRecorder()

	LimitBody(10, next).ServeHTTP(rec, req)

	if rec.Code != http.StatusRequestEntityTooLarge || reached {
		t.Errorf("got %d, upstream reached = %v; want 413 and not reached", rec.Code, reached)
	}
}
