package profiles

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func TestRequireSecureDownloadURL(t *testing.T) {
	valid := []string{
		"https://fhir.dha.go.ke/ig/core/package.tgz",
		"http://127.0.0.1:8080/package.tgz",
		"http://localhost/package.tgz",
	}
	for _, u := range valid {
		if err := requireSecureDownloadURL(u); err != nil {
			t.Errorf("expected %q to be accepted: %v", u, err)
		}
	}
	invalid := []string{
		"http://fhir.dha.go.ke/ig/core/package.tgz",
		"ftp://fhir.dha.go.ke/package.tgz",
		"https://user:pass@fhir.dha.go.ke/package.tgz",
		"",
	}
	for _, u := range invalid {
		if err := requireSecureDownloadURL(u); err == nil {
			t.Errorf("expected %q to be rejected", u)
		}
	}
}

func TestFetchOfficialPackageRejectsPlainHTTP(t *testing.T) {
	reg := NewRegistry()
	reg.RegisterGuide(&GuideDescriptor{
		ID:          "test-insecure-guide",
		Version:     "1.0.0",
		DownloadURL: "http://packages.example.test/package.tgz",
	})
	pm := NewPackageManager(reg, t.TempDir())
	if _, err := pm.FetchOfficialPackage(context.Background(), "test-insecure-guide"); err == nil {
		t.Fatal("expected plaintext HTTP download to be rejected")
	}
}

func TestFetchOfficialPackageRedirectPolicy(t *testing.T) {
	var requests atomic.Int32
	cleartext := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		w.WriteHeader(http.StatusNoContent)
	}))
	defer cleartext.Close()
	reg := NewRegistry()
	guide, err := reg.ResolveGuide(string(GuideCore))
	if err != nil {
		t.Fatal(err)
	}
	archive := reg.Archive(GuideCore).Bytes()
	secure := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/downgrade":
			http.Redirect(w, r, cleartext.URL, http.StatusFound)
		case "/package":
			_, _ = w.Write(archive)
		default:
			http.Redirect(w, r, "/package", http.StatusFound)
		}
	}))
	defer secure.Close()
	manager := NewPackageManager(reg, "")
	manager.HTTPClient = secure.Client()
	guide.DownloadURL = secure.URL + "/downgrade"
	reg.RegisterGuide(guide)
	if _, err := manager.FetchOfficialPackage(t.Context(), GuideCore); err == nil || !strings.Contains(err.Error(), "redirect must use HTTPS") {
		t.Fatalf("expected HTTPS redirect error, got %v", err)
	}
	if count := requests.Load(); count != 0 {
		t.Fatalf("sent %d cleartext request(s)", count)
	}
	guide.DownloadURL = secure.URL + "/redirect"
	reg.RegisterGuide(guide)
	result, err := manager.FetchOfficialPackage(t.Context(), GuideCore)
	if err != nil || !result.ChecksumMatched {
		t.Fatalf("verified HTTPS redirect: result=%+v, err=%v", result, err)
	}
}
