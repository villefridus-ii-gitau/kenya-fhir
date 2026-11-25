"""Quickstart example for the Kenya FHIR Python SDK.

Run from repository root:
    PYTHONPATH=sdk/python python3 examples/python/quickstart.py
"""

from __future__ import annotations

import json
from pathlib import Path
from kenya_fhir import FHIRAdapter


def main() -> None:
    repo_root = Path(__file__).resolve().parents[2]
    mappings_dir = str(repo_root / "examples" / "mappings")

    # 1. Mode A: Transform & validate a Kenya Core Patient (zero DB coupling)
    core_adapter = FHIRAdapter(
        guide="core",
        version="1.0.0",
        mappings=mappings_dir,
        strict=True,
    )
    patient = json.loads((repo_root / "examples" / "sample_patient.json").read_text(encoding="utf-8"))
    patient["phone"] = "0712345678"
    patient["national_id"] = "32109876"

    fhir_patient = core_adapter.to_fhir("patient_mapping", patient)
    print("1. Kenya Core Patient gender:", fhir_patient["gender"])
    print("   SHA identifier:", fhir_patient["identifier"][0])

    # 2. Reverse-map incoming FHIR Patient back into application fields
    fhir_patient["maritalStatus"] = {
        "coding": [{"system": "http://terminology.hl7.org/CodeSystem/v3-MaritalStatus", "code": "M"}],
        "text": "Married",
    }
    app_data = core_adapter.from_fhir("patient_mapping", fhir_patient)
    print("2. Reverse-mapped patient:", app_data["full_name"], "unmapped keys:", list(app_data.get("_unmapped_fhir", {}).keys()))

    # 3. Validate an invalid Patient fixture and inspect errors
    invalid_patient = json.loads((repo_root / "examples" / "data" / "invalid_patient_fhir.json").read_text(encoding="utf-8"))
    vr = core_adapter.validate(invalid_patient, profile="kenya-core-patient")
    print("3. Invalid Patient valid=", vr.valid, "errors=", vr.errors)

    # 4. Transform eClaims Claim (draft v0.1.0)
    eclaims_adapter = FHIRAdapter(guide="eclaims", version="0.1.0", mappings=mappings_dir)
    claim_data = json.loads((repo_root / "examples" / "data" / "eclaims_claim.json").read_text(encoding="utf-8"))
    fhir_claim = eclaims_adapter.to_fhir("eclaims_claim", claim_data)
    claim_vr = eclaims_adapter.validate(fhir_claim)
    print("4. eClaims Claim status=", claim_vr.status, "warnings=", claim_vr.warnings)


if __name__ == "__main__":
    main()
