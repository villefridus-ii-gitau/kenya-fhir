"""Check the DHA publisher examples against their guide and declared example profile."""

import argparse
from collections import Counter
import json
import os
from pathlib import Path
import subprocess
import tarfile


# These unmodified publisher examples have documented terminology issues in the pinned releases.
KNOWN_REJECTIONS = {
    "core": ("BINDING_UNRESOLVED", {
        "Condition-example-condition-amina-anaemia",
        "DocumentReference-example-documentreference-amina-fhg-report",
    }),
    "eclaims": ("TERMINOLOGY_BINDING_ERROR", {
        "Claim-CR-00001", "Claim-ECLM-CB-001", "Claim-ECLM-IMG-001", "Claim-ECLM-ONC-001",
        "Claim-ECLM-OPT-001", "Claim-ECLM-REN-001", "Claim-ECLM-SUB-001", "Claim-ECLM-SUR-001",
    }),
    "erx": ("BINDING_DISPLAY_MISMATCH", {
        "MedicationRequest-example-medicationrequest-amina-azithromycin",
        "MedicationRequest-example-medicationrequest-with-extensions",
    }),
}


def examples(path):
    with tarfile.open(path) as archive:
        names = archive.getnames()
        guide = next(n for n in names if n.startswith("package/ImplementationGuide-") and n.endswith(".json"))
        with archive.extractfile(guide) as f:
            resources = json.load(f)["definition"]["resource"]
        profiles = {r["reference"]["reference"]: r["exampleCanonical"] for r in resources if r.get("exampleCanonical")}
        for name in sorted(names):
            if not name.startswith("package/example/") or not name.endswith(".json") or name.endswith("/.index.json"):
                continue
            with archive.extractfile(name) as f:
                resource = json.load(f)
            key = resource["resourceType"] + "/" + resource["id"]
            profile = profiles.get(key, "")
            if not profile and not resource.get("meta", {}).get("profile"):
                # Supporting resources can use base R4 without claiming a national profile.
                profile = "http://hl7.org/fhir/StructureDefinition/" + resource["resourceType"]
            yield Path(name).stem, {"guide": path.stem, "profile": profile, "resource": resource}


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--cli", default=os.environ.get("KENYA_FHIR_CLI", "kenya-fhir"))
    parser.add_argument("--details", action="store_true", help="Show issue codes for each rejected example")
    args = parser.parse_args()
    failed = False
    root = Path(__file__).resolve().parents[1] / "profiles/packages"
    for guide in ("core", "eclaims", "ems", "erx", "kps", "nccp"):
        path = root / (guide + ".tgz")
        expected_code, known_examples = KNOWN_REJECTIONS.get(guide, ("", set()))
        cases = list(examples(path))
        requests = "".join(json.dumps(request) + "\n" for _, request in cases)
        run = subprocess.run([args.cli, "validate-stream"], input=requests, capture_output=True, text=True, check=True)
        counts = Counter()
        modes = set()
        replies = run.stdout.splitlines()
        if len(replies) != len(cases):
            raise RuntimeError(f"{path.stem} returned {len(replies)} results for {len(cases)} examples")
        for (name, _), reply in zip(cases, replies):
            result = json.loads(reply)
            modes.add(result["dependency_mode"])
            invalid = "invalid" in name.lower()
            valid = result["valid"]
            counts[invalid, valid] += 1
            errors = sorted({i["code"] for i in result["issues"] if i["severity"] == "error"})
            if invalid:
                matches = not valid and bool(errors)
            elif name in known_examples:
                matches = not valid and errors == [expected_code]
            else:
                matches = valid
            if not matches or {"PACKAGE_UNAVAILABLE", "VALIDATION_FAILED"}.intersection(errors):
                failed = True
                print(f"Unexpected result for {name}: valid={valid}, errors={errors}")
            if args.details and errors:
                print(f"  {name}: {', '.join(errors)}")
        if modes != {"pinned-cache"}:
            failed = True
            print(f"{guide} requires the verified dependencies. Set KENYA_FHIR_PACKAGE_CACHE to their directory.")
        print(f"{path.stem} ({', '.join(sorted(modes))}): "
              f"{counts[False, True]} accepted, {counts[False, False]} other examples rejected, "
              f"{counts[True, False]} labeled invalid rejected, {counts[True, True]} labeled invalid accepted",
              flush=True)
    return int(failed)


if __name__ == "__main__":
    raise SystemExit(main())
