package api

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestMountRejectsNilAdapter(t *testing.T) {
	if _, err := Mount(http.NewServeMux(), nil, MountOptions{}); err == nil {
		t.Fatal("expected Mount to reject a nil adapter")
	}
}

func TestServerWithoutAdapterDoesNotPanic(t *testing.T) {
	s := NewServer(nil)
	for _, path := range []string{"/health", "/v1/guides", "/v1/transform/to-fhir"} {
		r := httptest.NewRequest(http.MethodGet, path, nil)
		w := httptest.NewRecorder()
		s.ServeHTTP(w, r)
		if w.Code == 0 {
			t.Fatalf("no response for %s", path)
		}
	}
}
