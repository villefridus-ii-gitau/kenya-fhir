"""Check the DHA publisher examples against their guide and declared example profile."""

import argparse
from collections import Counter
import json
import os
from pathlib import Path
import shlex
import subprocess
import tarfile

VALIDATOR_TIMEOUT_SECONDS = 600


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
        guide = next(
            (n for n in names if n.startswith("package/ImplementationGuide-") and n.endswith(".json")),
            None,
        )
        if guide is None:
            raise RuntimeError(f"no ImplementationGuide-*.json found in {path}")
        with archive.extractfile(guide) as f:
            resources = json.load(f)["definition"]["resource"]
        profiles = {r["reference"]["reference"]: r["exampleCanonical"] for r in resources if r.get("exampleCanonical")}
        for name in sorted(names):
            if not name.startswith("package/example/") or not name.endswith(".json") or name.endswith("/.index.json"):
                continue
            with archive.extractfile(name) as f:
                resource = json.load(f)
            if not resource.get("resourceType") or not resource.get("id"):
                raise RuntimeError(f"example {name} in {path} is missing resourceType or id")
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
        cli_argv = shlex.split(args.cli)
        if not cli_argv:
            raise RuntimeError("--cli must name a validator executable")
        try:
            run = subprocess.run(
                [*cli_argv, "validate-stream"],
                input=requests,
                capture_output=True,
                text=True,
                timeout=VALIDATOR_TIMEOUT_SECONDS,
            )
        except subprocess.TimeoutExpired as exc:
            raise RuntimeError(
                f"validator CLI timed out after {VALIDATOR_TIMEOUT_SECONDS}s for {guide}"
            ) from exc
        except OSError as exc:
            raise RuntimeError(f"could not run validator CLI {args.cli!r}: {exc}") from exc
        if run.returncode != 0:
            detail = (run.stderr or run.stdout or "").strip()[-2000:]
            raise RuntimeError(
                f"validator CLI exited {run.returncode} for {guide}: {detail or '(no output)'}"
            )
        counts = Counter()
        modes = set()
        replies = run.stdout.splitlines()
        if len(replies) != len(cases):
            raise RuntimeError(f"{path.stem} returned {len(replies)} results for {len(cases)} examples")
        for (name, _), reply in zip(cases, replies):
            result = json.loads(reply)
            if not isinstance(result, dict) or not isinstance(result.get("valid"), bool):
                raise RuntimeError(f"validator reply for {name} in {guide} has no boolean 'valid': {reply[:200]!r}")
            modes.add(result.get("dependency_mode", ""))
            invalid = "invalid" in name.lower()
            valid = result["valid"]
            counts[invalid, valid] += 1
            issues = result.get("issues") or []
            if not isinstance(issues, list):
                raise RuntimeError(f"validator reply for {name} in {guide} has non-list 'issues'")
            errors = sorted({
                str(i.get("code", ""))
                for i in issues
                if isinstance(i, dict) and str(i.get("severity", "")).lower() == "error"
            })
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
