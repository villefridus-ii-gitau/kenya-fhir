package profiles

import (
	"context"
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
