package kenyafhir_test

import (
	"testing"

	kenyafhir "github.com/villefridus-ii-gitau/kenya-fhir"
)

func BenchmarkOneShotTransform(b *testing.B) {
	mapping := []byte(patientMapping)
	record := patientRecord()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := kenyafhir.Transform(mapping, record); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkAdapterTransform(b *testing.B) {
	adapter, err := kenyafhir.NewAdapter(kenyafhir.Config{Guide: kenyafhir.GuideCore})
	if err != nil {
		b.Fatal(err)
	}
	if _, err := adapter.RegisterMapping([]byte(patientMapping)); err != nil {
		b.Fatal(err)
	}
	record := patientRecord()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := adapter.ToFHIR("patient_mapping", record); err != nil {
			b.Fatal(err)
		}
	}
}
