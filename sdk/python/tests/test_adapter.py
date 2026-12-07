import builtins
import json
import subprocess
import sys
import threading
import unittest
from http.server import BaseHTTPRequestHandler, HTTPServer
from pathlib import Path
from unittest.mock import patch

from kenya_fhir import FHIRAdapter, PREDEFINED_ROUTES
from kenya_fhir.adapter import _parse_simple_yaml


REPO_ROOT = Path(__file__).resolve().parents[3]
MAPPINGS_DIR = REPO_ROOT / "examples" / "mappings"
DATA_DIR = REPO_ROOT / "examples" / "data"


class TestPythonFHIRAdapter(unittest.TestCase):
    def test_local_validator_timeout_restarts_process(self):
        adapter = FHIRAdapter(validation_timeout=1)
        self.addCleanup(adapter.close)
        popen = subprocess.Popen
        programs = iter((
            "import time; time.sleep(60)",
            'import sys; sys.stdin.readline(); print(\'{"valid": true}\', flush=True)',
        ))
        children = []

        def start(_command, **kwargs):
            child = popen([sys.executable, "-c", next(programs)], **kwargs)
            children.append(child)
            return child

        with patch("kenya_fhir.adapter.subprocess.Popen", side_effect=start):
            with self.assertRaises(TimeoutError):
                adapter.validate({"resourceType": "Patient"})
            self.assertIsNotNone(children[0].poll())
            self.assertTrue(adapter.validate({"resourceType": "Patient"}).valid)

    def test_round_trip_patient_mapping(self):
        adapter = FHIRAdapter(
            guide="core",
            version="1.0.0",
            mappings=str(MAPPINGS_DIR),
            strict=True,
        )

        patient = {
            "patient_id": "P10023",
            "sha_number": "SHA-900123",
            "phone": "0712345678",
            "full_name": "Jane Wanjiku",
            "birth_date": "1995-06-10",
            "gender": "F",
        }

        fhir_res = adapter.to_fhir("patient_mapping", patient)
        self.assertEqual(fhir_res["resourceType"], "Patient")
        self.assertEqual(fhir_res["id"], "P10023")
        self.assertEqual(fhir_res["gender"], "female")
        self.assertEqual(fhir_res["name"][0]["family"], "Wanjiku")
        self.assertEqual(fhir_res["name"][0]["given"], ["Jane"])
        self.assertEqual(fhir_res["identifier"][1]["value"], "+254712345678")

        vr = adapter.validate(fhir_res)
        self.assertTrue(vr.valid, vr.errors)

        back = adapter.from_fhir("patient_mapping", fhir_res)
        self.assertEqual(back["patient_id"], "P10023")
        self.assertEqual(back["sha_number"], "SHA-900123")
        self.assertEqual(back["full_name"], "Jane Wanjiku")
        self.assertEqual(back["birth_date"], "1995-06-10")
        self.assertEqual(back["gender"], "female")

    def test_all_six_guides_and_validation_fixtures(self):
        cases = [
            ("eclaims", "0.1.0", "eclaims_claim", "eclaims_claim.json", "Claim"),
            ("kps", "0.1.0", "kps_condition", "kps_condition.json", "Condition"),
            ("erx", "0.1.0", "erx_medication_request", "erx_medication_request.json", "MedicationRequest"),
            ("ems", "1.0.0", "ems_incident_encounter", "ems_incident_encounter.json", "Encounter"),
            ("nccp", "1.0.0", "nccp_oncology_claim", "nccp_oncology_claim.json", "Claim"),
        ]
        for guide, ver, mapping_name, data_file, expected_rt in cases:
            adapter = FHIRAdapter(guide=guide, version=ver, mappings=str(MAPPINGS_DIR), strict=True)
            rec = json.loads((DATA_DIR / data_file).read_text(encoding="utf-8"))
            res = adapter.to_fhir(mapping_name, rec)
            self.assertEqual(res["resourceType"], expected_rt)
            vr = adapter.validate(res)
            self.assertTrue(vr.valid, f"{guide}/{mapping_name} failed: {vr.errors}")
            back = adapter.from_fhir(mapping_name, res)
            self.assertTrue(back)

        # Verify valid/invalid Patient fixtures and Transaction Bundle fixture
        core = FHIRAdapter(guide="core", version="1.0.0")
        valid_pt = json.loads((DATA_DIR / "valid_patient_fhir.json").read_text(encoding="utf-8"))
        invalid_pt = json.loads((DATA_DIR / "invalid_patient_fhir.json").read_text(encoding="utf-8"))
        bundle = json.loads((DATA_DIR / "valid_transaction_bundle.json").read_text(encoding="utf-8"))

        self.assertTrue(core.validate(valid_pt, profile="kenya-core-patient").valid)
        self.assertFalse(core.validate(invalid_pt, profile="kenya-core-patient").valid)
        self.assertTrue(core.validate(bundle).valid)

    def test_strict_validation_and_unmapped_concept_map_raise(self):
        adapter = FHIRAdapter(guide="core", version="1.0.0", mappings=str(MAPPINGS_DIR), strict=True)
        with self.assertRaises(ValueError):
            adapter.to_fhir("patient_illustrate", {
                "patient_id": "P10023",
                "sha_number": "SHA-900123",
                "full_name": "Jane Wanjiku",
                "birth_date": "1995-06-10",
                "gender": "female",
            })

        adapter.register_concept_map("clinic-dx", {"MAL01": {"system": "http://hl7.org/fhir/sid/icd-10", "code": "B50.9"}})
        adapter.register_mapping({
            "name": "dx_map",
            "guide": "kps",
            "resource": "Condition",
            "fields": {
                "patient_id": {"target": "subject", "transform": "reference", "reference_resource": "Patient"},
                "dx": {"target": "code", "transform": "codeable_concept", "concept_map": "clinic-dx"},
            },
        })
        with self.assertRaises(ValueError):
            adapter.to_fhir("dx_map", {"patient_id": "P1", "dx": "UNDOCUMENTED"})

    def test_fallback_yaml_parser_matches_pyyaml(self):
        try:
            import yaml  # type: ignore
        except ImportError:
            self.skipTest("PyYAML not installed for cross-check")

        real_import = builtins.__import__

        def block_yaml(name, *args, **kwargs):
            if name == "yaml":
                raise ImportError("blocked for fallback parser test")
            return real_import(name, *args, **kwargs)

        for path in sorted(MAPPINGS_DIR.glob("*.yaml")):
            text = path.read_text(encoding="utf-8")
            expected = yaml.safe_load(text)
            builtins.__import__ = block_yaml
            try:
                actual = _parse_simple_yaml(text)
            finally:
                builtins.__import__ = real_import
            self.assertEqual(actual, expected, f"Fallback YAML mismatch on {path.name}")

    def test_remote_engine_url_mode(self):
        class Handler(BaseHTTPRequestHandler):
            def do_POST(self):
                length = int(self.headers.get("Content-Length", "0"))
                _ = self.rfile.read(length)
                if self.path == "/v1/transform/to-fhir":
                    payload = {"resource": {"resourceType": "Patient", "id": "REMOTE-1"}}
                elif self.path == "/v1/transform/from-fhir":
                    payload = {"data": {"patient_id": "REMOTE-1"}}
                elif self.path == "/v1/validate":
                    payload = {"valid": True, "guide": "core", "guide_version": "1.0.0", "guide_status": "active", "issues": []}
                else:
                    self.send_response(404)
                    self.end_headers()
                    return
                body = json.dumps(payload).encode("utf-8")
                self.send_response(200)
                self.send_header("Content-Type", "application/json")
                self.send_header("Content-Length", str(len(body)))
                self.end_headers()
                self.wfile.write(body)

            def log_message(self, format, *args):
                return

        srv = HTTPServer(("127.0.0.1", 0), Handler)
        t = threading.Thread(target=srv.serve_forever, daemon=True)
        t.start()
        try:
            remote = FHIRAdapter(guide="core", engine_url=f"http://127.0.0.1:{srv.server_port}")
            res = remote.to_fhir("patient_mapping", {"patient_id": "REMOTE-1"})
            self.assertEqual(res["id"], "REMOTE-1")
            back = remote.from_fhir("patient_mapping", res)
            self.assertEqual(back["patient_id"], "REMOTE-1")
            vr = remote.validate(res)
            self.assertTrue(vr.valid)
        finally:
            srv.shutdown()
            srv.server_close()

    def test_predefined_routes_and_verification(self):
        self.assertEqual(PREDEFINED_ROUTES["core.patient.to_fhir"], "/v1/core/patients")
        adapter = FHIRAdapter(guide="core", version="1.0.0", mappings=str(MAPPINGS_DIR))

        routes_info = adapter.list_routes()
        self.assertIn("core.patient.to_fhir", routes_info["predefined"])

        resp = adapter.call_route("core.patient.to_fhir", {
            "patient_id": "P10023",
            "sha_number": "SHA-900123",
            "full_name": "Jane Wanjiku",
            "birth_date": "1995-06-10",
            "gender": "female",
        })
        self.assertTrue(resp["validation"]["valid"])
        self.assertEqual(resp["resource"]["resourceType"], "Patient")

        report = adapter.run_verification({
            "name": "python-inline-verify",
            "cases": [{
                "name": "valid patient",
                "route_id": "core.patient.to_fhir",
                "records": [{"patient_id": "P10023", "sha_number": "SHA-900123", "full_name": "Jane Wanjiku", "birth_date": "1995-06-10", "gender": "female"}],
                "expect": {"fhir_valid": True, "resource_type": "Patient"},
            }],
        })
        self.assertTrue(report["passed"])
        self.assertEqual(report["passed_records"], 1)


class TestPythonSDKMisuse(unittest.TestCase):
    def test_mistyped_guide_gets_suggestion(self):
        with self.assertRaises(ValueError) as ctx:
            FHIRAdapter(guide="coree")
        message = str(ctx.exception)
        self.assertIn("did you mean", message)
        self.assertIn("core", message)

    def test_missing_mappings_directory_is_rejected(self):
        with self.assertRaises(ValueError):
            FHIRAdapter(guide="core", mappings="/definitely/not/a/mapping/directory")

    def test_mistyped_mapping_and_route_get_suggestions(self):
        adapter = FHIRAdapter(guide="core", mappings=str(MAPPINGS_DIR))
        with self.assertRaises(KeyError) as ctx:
            adapter.to_fhir("patient_mappng", {"patient_id": "P1"})
        self.assertIn("did you mean", str(ctx.exception))
        self.assertIn("patient_mapping", str(ctx.exception))

        with self.assertRaises(KeyError) as ctx:
            adapter.call_route("core.patient.to_fhirr", {"patient_id": "P1"})
        self.assertIn("did you mean", str(ctx.exception))

    def test_mistyped_guide_in_mapping_and_validation(self):
        adapter = FHIRAdapter(guide="core")
        adapter.register_mapping({"name": "bad", "guide": "coree", "resource": "Patient", "fields": {}})
        with self.assertRaises(ValueError) as ctx:
            adapter.to_fhir("bad", {})
        self.assertIn("did you mean", str(ctx.exception))

        with self.assertRaises(ValueError) as ctx:
            adapter.validate({"resourceType": "Patient"}, guide="erxx")
        self.assertIn("did you mean", str(ctx.exception))

    def test_invalid_registration_and_pack(self):
        adapter = FHIRAdapter(guide="core")
        with self.assertRaises(ValueError):
            adapter.register_mapping(None)
        with self.assertRaises(ValueError) as ctx:
            adapter.import_routes("cor")
        self.assertIn("did you mean", str(ctx.exception))


class TestPythonHardening(unittest.TestCase):
    def test_misspelled_spec_keys_rejected_at_registration(self):
        adapter = FHIRAdapter(guide="core")
        with self.assertRaises(ValueError) as ctx:
            adapter.register_mapping({"name": "t", "fields": {"x": {"target": "gender", "tranform": "lower"}}})
        self.assertIn("did you mean", str(ctx.exception))
        self.assertIn("transform", str(ctx.exception))

        with self.assertRaises(ValueError) as ctx:
            adapter.register_mapping({"name": "t", "fieldz": {"x": {"target": "id"}}})
        self.assertIn("fields", str(ctx.exception))

        with self.assertRaises(ValueError):
            adapter.register_mapping({"name": "t", "fields": {"x": {"target": "code", "transform": "codeable_concept", "conceptMap": "kenya-gender"}}})

        with self.assertRaises(ValueError):
            adapter.register_mapping({"name": "t", "fields": {"x": {"target": "gender", "transform": "bogus"}}})

        with self.assertRaises(ValueError):
            adapter.register_mapping({"name": "t", "fields": {"x": {"transform": "identity"}}})

    def test_wrong_types_rejected(self):
        adapter = FHIRAdapter(guide="core", mappings=str(MAPPINGS_DIR))
        with self.assertRaises(TypeError):
            adapter.to_fhir("patient_mapping", "P10023")
        with self.assertRaises(TypeError):
            adapter.from_fhir("patient_mapping", None)
        with self.assertRaises(TypeError):
            adapter.validate("not-a-dict")

    def test_constructor_type_and_version_checks(self):
        with self.assertRaises(TypeError):
            FHIRAdapter(version=123)
        with self.assertRaises(TypeError):
            FHIRAdapter(strict="false")
        with self.assertRaises(ValueError):
            FHIRAdapter(version="9.9.9")
        # Case/whitespace/v-prefix spellings canonicalize.
        adapter = FHIRAdapter(guide=" CORE ", version="v1.0.0")
        self.assertEqual(adapter.guide, "core")
        self.assertEqual(adapter.version, "1.0.0")
        adapter.close()
        with self.assertRaises(RuntimeError):
            adapter.validate({"resourceType": "Patient"})

    def test_transform_scalar_and_money_guards(self):
        adapter = FHIRAdapter(guide="core")
        adapter.register_mapping({
            "name": "m1", "resource": "Patient",
            "fields": {"x": {"target": "gender", "transform": "lower"}},
        })
        with self.assertRaises(ValueError):
            adapter.to_fhir("m1", {"x": {"a": 1}})
        adapter.register_mapping({
            "name": "m2", "resource": "Patient",
            "fields": {"x": {"target": "extension[0].valueMoney", "transform": "money_kes"}},
        })
        with self.assertRaises(ValueError):
            adapter.to_fhir("m2", {"x": "NaN"})
        out = adapter.to_fhir("m2", {"x": 2500})
        self.assertEqual(out["extension"][0]["valueMoney"]["value"], 2500)

    def test_verification_fails_closed_on_typos_and_bad_records(self):
        adapter = FHIRAdapter(mappings=str(MAPPINGS_DIR))
        with self.assertRaises(ValueError) as ctx:
            adapter.run_verification({"cases": [{
                "route_id": "core.patient.validate",
                "records": [{"resourceType": "Patient"}],
                "expect": {"fhirValid": True},
            }]})
        self.assertIn("fhir_valid", str(ctx.exception))

        with self.assertRaises(ValueError):
            adapter.run_verification({})

        report = adapter.run_verification({"cases": [{
            "route_id": "core.patient.to_fhir",
            "records": [{"patient_id": "P1", "gender": "ALIEN"}],
            "expect": {"fhir_valid": True},
        }]})
        self.assertFalse(report["passed"])
        self.assertEqual(report["failed_records"], 1)

        report = adapter.run_verification({"cases": [{
            "route_id": "core.patient.to_fhir",
            "records": [],
            "expect": {"fhir_valid": True},
        }]})
        self.assertFalse(report["passed"])

    def test_route_listings_are_copies_and_scoped(self):
        adapter = FHIRAdapter(guide="core")
        routes_info = adapter.list_routes()
        routes_info["predefined"]["core.patient.to_fhir"] = "/PWNED"
        self.assertEqual(PREDEFINED_ROUTES["core.patient.to_fhir"], "/v1/core/patients")

        core_only = adapter.import_routes("core")
        self.assertTrue(core_only["imported"])
        self.assertTrue(all(r["guide"] == "core" for r in core_only["imported"]))
        self.assertEqual(adapter.import_routes("none"), {"imported": []})
        with self.assertRaises(TypeError):
            adapter.import_routes(123)

    def test_target_path_validation(self):
        adapter = FHIRAdapter(guide="core")

        def spec_with(target, **rule_extra):
            rule = {"target": target}
            rule.update(rule_extra)
            return {"name": "t", "resource": "Patient", "fields": {"x": rule}}

        for bad in ["", ".", "name..family", "name[abc", "name[]", "name[0][1]",
                    "Gender", "birth date", "name[1024]", " identifier[shaNumber].value"]:
            with self.assertRaises(ValueError, msg=f"target {bad!r} should be rejected"):
                adapter.register_mapping(spec_with(bad))

        # Unknown named slices are rejected with the known names listed.
        with self.assertRaises(ValueError) as ctx:
            adapter.register_mapping(spec_with("identifier[emai].value"))
        self.assertIn("emai", str(ctx.exception))
        self.assertIn("shaNumber", str(ctx.exception))

        with self.assertRaises(ValueError):
            adapter.register_mapping(spec_with("extension[unknownExtension].valueString"))

        # Known slices and explicit-system slices are accepted.
        adapter.register_mapping(spec_with("identifier[shaNumber].value"))
        adapter.register_mapping(spec_with("extension[personWithDisability].valueBoolean"))
        adapter.register_mapping(spec_with("identifier[customSlice].value", system="https://example.org/cs"))

        # Specs smuggled straight into the registry (bypassing
        # registration) still cannot create phantom slice entries.
        adapter.specs["smuggled"] = {
            "name": "smuggled", "resource": "Patient",
            "fields": {"x": {"target": "identifier[emai].value"}},
        }
        with self.assertRaises(ValueError):
            adapter.to_fhir("smuggled", {"x": "S1"})
        with self.assertRaises(ValueError):
            adapter.from_fhir("smuggled", {"resourceType": "Patient", "identifier": [{"value": "S1"}]})

    def test_remote_call_route_bare_token_rejected(self):
        seen_paths = []

        class Handler(BaseHTTPRequestHandler):
            def do_POST(self):
                length = int(self.headers.get("Content-Length", "0"))
                _ = self.rfile.read(length)
                seen_paths.append(self.path)
                body = b"{}"
                self.send_response(200)
                self.send_header("Content-Type", "application/json")
                self.send_header("Content-Length", str(len(body)))
                self.end_headers()
                self.wfile.write(body)

            def log_message(self, format, *args):
                return

        srv = HTTPServer(("127.0.0.1", 0), Handler)
        t = threading.Thread(target=srv.serve_forever, daemon=True)
        t.start()
        try:
            remote = FHIRAdapter(guide="core", engine_url=f"http://127.0.0.1:{srv.server_port}")
            with self.assertRaises(KeyError) as ctx:
                remote.call_route("totally-bogus-route", {})
            self.assertIn("custom paths must start with '/'", str(ctx.exception))
            # Explicit paths (relative or absolute) are still sent.
            self.assertEqual(remote.call_route("v1/custom/route", {"x": 1}), {})
            self.assertEqual(remote.call_route("/v1/custom/route", {"x": 1}), {})
            self.assertEqual(remote.call_route("core.patient.to_fhir", {"x": 1}), {})
            self.assertEqual(seen_paths[0], "/v1/custom/route")
            self.assertEqual(seen_paths[2], "/v1/core/patients")
        finally:
            srv.shutdown()
            srv.server_close()

    def test_load_mappings_reports_bad_files(self):
        import tempfile

        with tempfile.TemporaryDirectory() as tmp:
            Path(tmp, "noname.yaml").write_text("resource: Patient\nfields:\n  x:\n    target: id\n", encoding="utf-8")
            with self.assertRaises(ValueError):
                FHIRAdapter(mappings=tmp)
        with tempfile.TemporaryDirectory() as tmp:
            body = "name: dup\nresource: Patient\nfields:\n  x:\n    target: id\n"
            Path(tmp, "a.yaml").write_text(body, encoding="utf-8")
            Path(tmp, "b.yaml").write_text(body, encoding="utf-8")
            with self.assertRaises(ValueError) as ctx:
                FHIRAdapter(mappings=tmp)
            self.assertIn("duplicate", str(ctx.exception))


if __name__ == "__main__":
    unittest.main()
