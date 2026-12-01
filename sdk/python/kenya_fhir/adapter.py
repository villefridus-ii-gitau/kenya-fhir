"""Python SDK for the Kenya DHA FHIR R4 Integration Engine.

Supports both:
1. Local Python mapping with the native Kenya FHIR CLI for profile validation.
2. Remote engine mode when ``engine_url`` points to a running ``kenya-fhir serve`` instance.
"""

from __future__ import annotations

import copy
import difflib
import ipaddress
import json
import os
import re
import subprocess
import threading
import urllib.parse
import urllib.request
import weakref
from dataclasses import dataclass, field
from datetime import date, datetime, timezone
from pathlib import Path
from typing import Any, Dict, List, Optional, Tuple


KENYA_GUIDE_METADATA: Dict[str, Dict[str, Any]] = {
    "core": {
        "package": "ke.fhir.core",
        "version": "1.0.0",
        "status": "active",
        "canonical": "https://fhir.dha.go.ke/core",
        "not_for_publication": True,
    },
    "eclaims": {
        "package": "ke.fhir.eclaims",
        "version": "0.1.0",
        "status": "draft",
        "canonical": "https://fhir.dha.go.ke/claims",
        "not_for_publication": True,
    },
    "kps": {
        "package": "ke.fhir.patient-summary",
        "version": "0.1.0",
        "status": "draft",
        "canonical": "https://fhir.dha.go.ke/kps",
        "not_for_publication": True,
    },
    "erx": {
        "package": "ke.fhir.eprescription",
        "version": "0.1.0",
        "status": "draft",
        "canonical": "https://fhir.dha.go.ke/erx",
        "not_for_publication": True,
    },
    "ems": {
        "package": "fhir.kenyaEmergencyIG",
        "version": "1.0.0",
        "status": "active",
        "canonical": "https://fhir.dha.go.ke/ems",
        "not_for_publication": True,
    },
    "nccp": {
        "package": "ke.fhir.nccp",
        "version": "1.0.0",
        "status": "active",
        "canonical": "https://fhir.dha.go.ke/nccp",
        "not_for_publication": True,
    },
}

IDENTIFIER_SYSTEMS: Dict[str, str] = {
    "shaNumber": "https://fhir.dha.go.ke/fhir/identifier/shanumber",
    "nationalId": "https://fhir.dha.go.ke/fhir/identifier/nationalid",
    "phoneNumber": "https://fhir.dha.go.ke/fhir/identifier/phonenumber",
    "householdNumber": "https://fhir.dha.go.ke/fhir/identifier/householdnumber",
    "mflCode": "https://fhir.dha.go.ke/fhir/identifier/mflcode",
    "kmpdc": "https://fhir.dha.go.ke/fhir/identifier/kmpdc",
}

EXTENSION_URLS: Dict[str, str] = {
    "citizenship": "https://fhir.dha.go.ke/core/StructureDefinition/patient-ethnicity-extension",
    "personWithDisability": "https://fhir.dha.go.ke/core/StructureDefinition/person-with-disability-extension",
}

PREDEFINED_ROUTES: Dict[str, str] = {
    "core.patient.to_fhir": "/v1/core/patients",
    "core.patient.from_fhir": "/v1/core/patients/reverse",
    "core.patient.validate": "/v1/core/patients/validate",
    "eclaims.claim.to_fhir": "/v1/eclaims/claims",
    "eclaims.claim.validate": "/v1/eclaims/claims/validate",
    "kps.condition.to_fhir": "/v1/kps/conditions",
    "kps.condition.validate": "/v1/kps/conditions/validate",
    "erx.medication_request.to_fhir": "/v1/erx/medication-requests",
    "erx.medication_request.validate": "/v1/erx/medication-requests/validate",
    "ems.incident.to_fhir": "/v1/ems/incidents",
    "ems.incident.validate": "/v1/ems/incidents/validate",
    "nccp.oncology_claim.to_fhir": "/v1/nccp/oncology-claims",
    "nccp.oncology_claim.validate": "/v1/nccp/oncology-claims/validate",
}

PREDEFINED_ROUTE_SPECS: Dict[str, Dict[str, str]] = {
    "core.patient.to_fhir": {"method": "POST", "path": "/v1/core/patients", "guide": "core", "mapping": "patient_mapping", "mode": "to-fhir", "profile": "kenya-core-patient"},
    "core.patient.from_fhir": {"method": "POST", "path": "/v1/core/patients/reverse", "guide": "core", "mapping": "patient_mapping", "mode": "from-fhir", "profile": "kenya-core-patient"},
    "core.patient.validate": {"method": "POST", "path": "/v1/core/patients/validate", "guide": "core", "mode": "validate", "profile": "kenya-core-patient"},
    "eclaims.claim.to_fhir": {"method": "POST", "path": "/v1/eclaims/claims", "guide": "eclaims", "mapping": "eclaims_claim", "mode": "to-fhir", "profile": "ke-eclaims-claim"},
    "eclaims.claim.validate": {"method": "POST", "path": "/v1/eclaims/claims/validate", "guide": "eclaims", "mode": "validate", "profile": "ke-eclaims-claim"},
    "kps.condition.to_fhir": {"method": "POST", "path": "/v1/kps/conditions", "guide": "kps", "mapping": "kps_condition", "mode": "to-fhir", "profile": "ke-kps-condition"},
    "kps.condition.validate": {"method": "POST", "path": "/v1/kps/conditions/validate", "guide": "kps", "mode": "validate", "profile": "ke-kps-condition"},
    "erx.medication_request.to_fhir": {"method": "POST", "path": "/v1/erx/medication-requests", "guide": "erx", "mapping": "erx_medication_request", "mode": "to-fhir", "profile": "ke-medication-request"},
    "erx.medication_request.validate": {"method": "POST", "path": "/v1/erx/medication-requests/validate", "guide": "erx", "mode": "validate", "profile": "ke-medication-request"},
    "ems.incident.to_fhir": {"method": "POST", "path": "/v1/ems/incidents", "guide": "ems", "mapping": "ems_incident_encounter", "mode": "to-fhir", "profile": "em-incident-encounter"},
    "ems.incident.validate": {"method": "POST", "path": "/v1/ems/incidents/validate", "guide": "ems", "mode": "validate", "profile": "em-incident-encounter"},
    "nccp.oncology_claim.to_fhir": {"method": "POST", "path": "/v1/nccp/oncology-claims", "guide": "nccp", "mapping": "nccp_oncology_claim", "mode": "to-fhir", "profile": "nccp-oncology-claim"},
    "nccp.oncology_claim.validate": {"method": "POST", "path": "/v1/nccp/oncology-claims/validate", "guide": "nccp", "mode": "validate", "profile": "nccp-oncology-claim"},
}

DEFAULT_CONCEPT_MAPS: Dict[str, Dict[str, Dict[str, str]]] = {
    "kenya-gender": {
        "M": {"system": "http://hl7.org/fhir/administrative-gender", "code": "male", "display": "Male"},
        "F": {"system": "http://hl7.org/fhir/administrative-gender", "code": "female", "display": "Female"},
        "MALE": {"system": "http://hl7.org/fhir/administrative-gender", "code": "male", "display": "Male"},
        "FEMALE": {"system": "http://hl7.org/fhir/administrative-gender", "code": "female", "display": "Female"},
        "male": {"system": "http://hl7.org/fhir/administrative-gender", "code": "male", "display": "Male"},
        "female": {"system": "http://hl7.org/fhir/administrative-gender", "code": "female", "display": "Female"},
        "other": {"system": "http://hl7.org/fhir/administrative-gender", "code": "other", "display": "Other"},
        "unknown": {"system": "http://hl7.org/fhir/administrative-gender", "code": "unknown", "display": "Unknown"},
    },
    "sha-claim-type": {
        "inpatient": {"system": "http://terminology.hl7.org/CodeSystem/claim-type", "code": "institutional", "display": "Institutional"},
        "outpatient": {"system": "http://terminology.hl7.org/CodeSystem/claim-type", "code": "professional", "display": "Professional"},
        "institutional": {"system": "http://terminology.hl7.org/CodeSystem/claim-type", "code": "institutional", "display": "Institutional"},
        "professional": {"system": "http://terminology.hl7.org/CodeSystem/claim-type", "code": "professional", "display": "Professional"},
        "pharmacy": {"system": "http://terminology.hl7.org/CodeSystem/claim-type", "code": "pharmacy", "display": "Pharmacy"},
        "vision": {"system": "http://terminology.hl7.org/CodeSystem/claim-type", "code": "vision", "display": "Vision"},
        "oral": {"system": "http://terminology.hl7.org/CodeSystem/claim-type", "code": "oral", "display": "Oral"},
    },
}


DEFAULT_CONCEPT_MAPS["eclaims-claim-type"] = {
    key: {**coding, "system": "https://fhir.dha.go.ke/terminology/CodeSystem/claim-type-cs"}
    for key, coding in DEFAULT_CONCEPT_MAPS["sha-claim-type"].items()
}


def _suggest(value: Any, candidates: Any) -> str:
    """Return a 'did you mean' suffix for a mistyped identifier, or ''."""
    if not isinstance(value, str) or not value.strip():
        return ""
    names = list(candidates)
    lowered = {name.lower(): name for name in names if isinstance(name, str)}
    matches = difflib.get_close_matches(value.strip().lower(), list(lowered), n=1, cutoff=0.6)
    if not matches:
        return ""
    return f" (did you mean {lowered[matches[0]]!r}?)"


class _NoRedirect(urllib.request.HTTPRedirectHandler):
    def redirect_request(self, req, fp, code, msg, headers, newurl):
        return None


def _stop_validator(process):
    if process.poll() is None:
        process.terminate()
    try:
        process.stdin.close()
    except BrokenPipeError:
        pass
    process.stdout.close()
    try:
        process.wait(5)
    except subprocess.TimeoutExpired:
        process.kill()
        process.wait()


@dataclass
class ValidationResult:
    """Outcome of validating a FHIR R4 resource or Bundle against a Kenya DHA guide.

    Attributes:
        valid: ``True`` if zero error-level issues were found.
        guide: Target DHA guide module ID (e.g. ``"core"``, ``"eclaims"``).
        version: Resolved guide version string.
        status: Guide publication status (``"active"`` or ``"draft"``).
        errors: List of blocking conformance or terminology errors.
        warnings: List of non-blocking notices (such as draft IG or CI build flags).
    """

    valid: bool
    guide: str
    version: str
    status: str
    errors: List[str] = field(default_factory=list)
    warnings: List[str] = field(default_factory=list)
    dependency_mode: str = ""


def _parse_simple_yaml(text: str) -> Dict[str, Any]:
    """Parse a mapping specification from JSON or YAML without requiring PyYAML.

    Uses ``yaml.safe_load`` when PyYAML is installed and falls back to a
    deterministic indentation-aware parser for mapping YAML files.
    """
    stripped = text.strip()
    if stripped.startswith("{"):
        return json.loads(stripped)

    try:
        import yaml  # type: ignore

        return yaml.safe_load(text) or {}
    except ImportError:
        pass

    root: Dict[str, Any] = {}
    lines = [ln.rstrip() for ln in text.splitlines() if ln.strip() and not ln.strip().startswith("#")]
    stack: List[Tuple[int, Any]] = [(-1, root)]

    for i, raw in enumerate(lines):
        indent = len(raw) - len(raw.lstrip(" "))
        line = raw.strip()
        is_seq_item = line.startswith("- ")

        while len(stack) > 1:
            top_indent, top_container = stack[-1]
            if indent < top_indent:
                stack.pop()
            elif indent == top_indent and not (is_seq_item and isinstance(top_container, list)):
                stack.pop()
            else:
                break

        parent = stack[-1][1]

        if is_seq_item:
            item_body = line[2:].strip()
            if not isinstance(parent, list):
                continue
            if ":" in item_body:
                k, v = [p.strip() for p in item_body.split(":", 1)]
                obj: Dict[str, Any] = {k: _coerce_scalar(v) if v else {}}
                parent.append(obj)
                # Child keys of a list item object appear at indent + 2 (e.g. "- target: x" -> "  transform: y")
                stack.append((indent + 1, obj))
            else:
                parent.append(_coerce_scalar(item_body))
            continue

        if ":" in line and isinstance(parent, dict):
            k, v = line.split(":", 1)
            k = k.strip()
            v = v.strip()
            if v == "":
                next_is_list = False
                if i + 1 < len(lines):
                    nxt_raw = lines[i + 1]
                    nxt_indent = len(nxt_raw) - len(nxt_raw.lstrip(" "))
                    next_is_list = nxt_indent >= indent and nxt_raw.strip().startswith("- ")
                container: Any = [] if next_is_list else {}
                parent[k] = container
                stack.append((indent, container))
            else:
                parent[k] = _coerce_scalar(v)
    return root


def _coerce_scalar(v: str) -> Any:
    if (v.startswith('"') and v.endswith('"')) or (v.startswith("'") and v.endswith("'")):
        return v[1:-1]
    if v.lower() == "true":
        return True
    if v.lower() == "false":
        return False
    return v


def _parse_path(path: str) -> List[Dict[str, Any]]:
    if len(path) > 1024 or path.count(".") >= 64:
        raise ValueError("Mapping path exceeds size limit")
    segs = []
    for part in path.split("."):
        m = re.match(r"^([^\[]+)\[([^\]]+)\]$", part)
        if m:
            name, inner = m.group(1), m.group(2)
            if inner.isdigit():
                if int(inner) > 1023:
                    raise ValueError("Mapping array index exceeds 1023")
                segs.append({"name": name, "index": int(inner), "slice": None})
            else:
                if not re.fullmatch(r"[A-Za-z][A-Za-z0-9_-]*", inner):
                    raise ValueError("Invalid mapping slice name")
                segs.append({"name": name, "index": None, "slice": inner})
        else:
            segs.append({"name": part, "index": None, "slice": None})
    return segs


def _resolve_slice_discriminator(field_name: str, slice_name: str, system: Optional[str]) -> Tuple[str, Optional[str]]:
    if system:
        return ("url" if field_name == "extension" else "system"), system
    if field_name == "extension":
        return "url", EXTENSION_URLS.get(slice_name)
    return "system", IDENTIFIER_SYSTEMS.get(slice_name)


def _set_path(root: Dict[str, Any], path: str, value: Any, system: Optional[str] = None) -> None:
    segs = _parse_path(path)
    cur: Any = root
    for idx, seg in enumerate(segs):
        is_last = idx == len(segs) - 1
        name = seg["name"]
        if seg["index"] is None and seg["slice"] is None:
            if is_last:
                cur[name] = value
                return
            if name not in cur or not isinstance(cur[name], dict):
                cur[name] = {}
            cur = cur[name]
            continue

        arr = cur.setdefault(name, [])
        if seg["index"] is not None:
            pos = seg["index"]
            while len(arr) <= pos:
                arr.append({})
            if system and name == "identifier":
                arr[pos]["system"] = system
        else:
            slice_name = seg["slice"]
            disc_field, disc_val = _resolve_slice_discriminator(name, slice_name, system)
            pos = -1
            for j, item in enumerate(arr):
                if isinstance(item, dict) and disc_val and item.get(disc_field) == disc_val:
                    pos = j
                    break
            if pos == -1:
                new_item: Dict[str, Any] = {}
                if disc_val:
                    new_item[disc_field] = disc_val
                arr.append(new_item)
                pos = len(arr) - 1
        if is_last:
            arr[pos] = value
            return
        if not isinstance(arr[pos], dict):
            arr[pos] = {}
        cur = arr[pos]


def _get_path(root: Dict[str, Any], path: str, system: Optional[str] = None) -> Any:
    cur: Any = root
    for seg in _parse_path(path):
        if not isinstance(cur, dict) or seg["name"] not in cur:
            return None
        nxt = cur[seg["name"]]
        if seg["index"] is None and seg["slice"] is None:
            cur = nxt
            continue
        if not isinstance(nxt, list):
            return None
        if seg["index"] is not None:
            if seg["index"] >= len(nxt):
                return None
            cur = nxt[seg["index"]]
        else:
            disc_field, disc_val = _resolve_slice_discriminator(seg["name"], seg["slice"], system)
            match = None
            for item in nxt:
                if isinstance(item, dict) and disc_val and item.get(disc_field) == disc_val:
                    match = item
                    break
            if match is None:
                return None
            cur = match
    return cur


def _lookup_source(data: Dict[str, Any], field_path: str) -> Any:
    if field_path in data:
        return data[field_path]
    cur: Any = data
    for part in field_path.split("."):
        if not isinstance(cur, dict) or part not in cur:
            return None
        cur = cur[part]
    return cur


def _set_nested_field(out: Dict[str, Any], field_path: str, value: Any) -> None:
    parts = field_path.split(".")
    cur = out
    for part in parts[:-1]:
        if part not in cur or not isinstance(cur[part], dict):
            cur[part] = {}
        cur = cur[part]
    cur[parts[-1]] = value


def _extract_code(val: Any) -> str:
    if isinstance(val, str):
        return val
    if isinstance(val, dict):
        if isinstance(val.get("code"), str):
            return val["code"]
        codings = val.get("coding")
        if isinstance(codings, list) and codings and isinstance(codings[0], dict):
            if isinstance(codings[0].get("code"), str):
                return codings[0]["code"]
        if isinstance(val.get("text"), str):
            return val["text"]
    return str(val)


def _normalize_date(raw: str) -> str:
    s = raw.strip()
    if re.match(r"^\d{4}$", s):
        return s
    if re.match(r"^\d{4}-\d{2}$", s):
        datetime.strptime(s, "%Y-%m")
        return s
    if re.match(r"^\d{4}-\d{2}-\d{2}$", s):
        date.fromisoformat(s)
        return s
    for fmt in ("%d/%m/%Y", "%Y/%m/%d"):
        try:
            return datetime.strptime(s, fmt).strftime("%Y-%m-%d")
        except ValueError:
            pass
    try:
        dt = datetime.fromisoformat(s.replace("Z", "+00:00"))
        return dt.strftime("%Y-%m-%d")
    except ValueError as exc:
        raise ValueError(f"Invalid FHIR date: {raw!r}") from exc


def _normalize_datetime(raw: str) -> str:
    s = raw.strip()
    if re.match(r"^\d{4}-\d{2}-\d{2}$", s):
        date.fromisoformat(s)
        return f"{s}T00:00:00Z"
    try:
        dt = datetime.fromisoformat(s.replace("Z", "+00:00"))
        if dt.tzinfo is None:
            dt = dt.replace(tzinfo=timezone.utc)
        return dt.astimezone(timezone.utc).strftime("%Y-%m-%dT%H:%M:%SZ")
    except ValueError as exc:
        raise ValueError(f"Invalid FHIR dateTime: {raw!r}") from exc


def _normalize_kenya_phone(raw: str) -> str:
    s = raw.strip().replace(" ", "").replace("-", "")
    if s.startswith("07") or s.startswith("01"):
        return "+254" + s[1:]
    if s.startswith("254"):
        return "+" + s
    return s


class FHIRAdapter:
    """Reusable Python SDK interface matching the Kenya FHIR Integration SDK specification.

    Example:
        >>> adapter = FHIRAdapter(guide="core", version="1.0.0", mappings="./examples/mappings")
        >>> fhir_patient = adapter.to_fhir("patient_mapping", {
        ...     "patient_id": "P10023",
        ...     "sha_number": "SHA-900123",
        ...     "full_name": "Jane Wanjiku",
        ...     "birth_date": "1995-06-10",
        ...     "gender": "female",
        ... })
        >>> app_patient = adapter.from_fhir("patient_mapping", fhir_patient)
    """

    def __init__(
        self,
        guide: str = "core",
        version: Optional[str] = None,
        mappings: Optional[str] = None,
        strict: bool = False,
        engine_url: Optional[str] = None,
        api_token: Optional[str] = None,
        validation_timeout: float = 75.0,
    ) -> None:
        """Initialize a Kenya FHIR adapter.

        Args:
            guide: One of ``core``, ``eclaims``, ``kps``, ``erx``, ``ems``, or ``nccp``.
            version: Target Implementation Guide version string.
            mappings: Optional directory containing ``.yaml``, ``.yml``, or ``.json`` mapping files.
            strict: Validate inbound and outbound resources before returning mapped data.
            engine_url: Optional base URL of a running ``kenya-fhir serve`` REST server.
            api_token: Bearer token for an authenticated remote engine.
            validation_timeout: Seconds to wait for a response from the local validator.
        """
        if not isinstance(guide, str) or guide not in KENYA_GUIDE_METADATA:
            raise ValueError(
                f"Unsupported Kenya DHA guide: {guide!r}"
                f"{_suggest(guide, KENYA_GUIDE_METADATA)}"
            )
        if mappings is not None and not os.path.isdir(mappings):
            raise ValueError(f"Mappings directory does not exist or is not a directory: {mappings!r}")
        if not 0 < validation_timeout <= threading.TIMEOUT_MAX:
            raise ValueError("validation_timeout must be a positive, finite timeout")
        self.guide = guide
        self.version = version or KENYA_GUIDE_METADATA[guide]["version"]
        self.strict = strict
        self.engine_url = engine_url.rstrip("/") if engine_url else None
        parsed = urllib.parse.urlsplit(self.engine_url or "")
        if self.engine_url:
            host = parsed.hostname
            try:
                local = ipaddress.ip_address(host or "").is_loopback
            except ValueError:
                local = host == "localhost"
            if not host or parsed.username is not None or "?" in self.engine_url or "#" in self.engine_url or not (
                parsed.scheme == "https" or (local and parsed.scheme == "http")
            ):
                raise ValueError("The engine URL requires HTTPS outside loopback")
        handlers: List[urllib.request.BaseHandler] = [_NoRedirect()]
        if parsed.scheme == "http":
            handlers.append(urllib.request.ProxyHandler({}))
        self._http = urllib.request.build_opener(*handlers)
        self._api_token = api_token
        self._validation_timeout = validation_timeout
        self._validator = None
        self._cleanup = None
        self._lock = threading.Lock()
        self.specs: Dict[str, Dict[str, Any]] = {}
        self.concept_maps: Dict[str, Dict[str, Dict[str, str]]] = {
            k: copy.deepcopy(v) for k, v in DEFAULT_CONCEPT_MAPS.items()
        }
        if mappings and os.path.isdir(mappings):
            self.load_mappings(mappings)

    def load_mappings(self, directory: str) -> None:
        """Load all ``.yaml``, ``.yml``, and ``.json`` mapping specs from ``directory``."""
        for path in sorted(Path(directory).iterdir()):
            if path.suffix.lower() in {".yaml", ".yml", ".json"}:
                spec = _parse_simple_yaml(path.read_text(encoding="utf-8"))
                if "name" in spec:
                    self.specs[spec["name"]] = spec

    def register_mapping(self, spec: Dict[str, Any]) -> None:
        """Register an in-memory mapping specification dictionary by its ``name``."""
        if not isinstance(spec, dict) or not spec.get("name"):
            raise ValueError("Mapping spec must be a dictionary including a non-empty 'name'")
        self.specs[spec["name"]] = copy.deepcopy(spec)

    def register_concept_map(self, name: str, entries: Dict[str, Dict[str, str]]) -> None:
        """Register an approved local-to-FHIR ConceptMap table.

        Args:
            name: ConceptMap identifier referenced by ``concept_map`` in mapping rules.
            entries: Mapping from local code string to ``{"system": ..., "code": ..., "display": ...}``.
        """
        self.concept_maps[name] = copy.deepcopy(entries)

    def to_fhir(self, mapping_name: str, data: Dict[str, Any]) -> Dict[str, Any]:
        """Transform an application dictionary into a Kenya-profiled FHIR R4 resource."""
        if self.engine_url:
            result = self._post_json(
                f"{self.engine_url}/v1/transform/to-fhir",
                {"mapping": mapping_name, "record": data},
            )
            if self.strict and result.get("validation", {}).get("valid") is not True:
                raise ValueError("Resource failed Kenya FHIR profile validation")
            return result["resource"]

        if mapping_name not in self.specs:
            raise KeyError(
                f"Mapping {mapping_name!r} is not registered{_suggest(mapping_name, self.specs)}"
            )

        spec = self.specs[mapping_name]
        guide = spec.get("guide") or self.guide
        if guide not in KENYA_GUIDE_METADATA:
            raise ValueError(
                f"Unknown guide {guide!r} in mapping {mapping_name!r}"
                f"{_suggest(guide, KENYA_GUIDE_METADATA)}"
            )
        guide_meta = KENYA_GUIDE_METADATA[guide]
        resource_type = spec.get("resource", "Patient")
        profile_id = spec.get("profile")

        out: Dict[str, Any] = {"resourceType": resource_type}
        if profile_id:
            profile_url = (
                profile_id
                if profile_id.startswith("http")
                else f"{guide_meta['canonical']}/StructureDefinition/{profile_id}"
            )
            out["meta"] = {"profile": [profile_url]}

        for path, val in (spec.get("defaults") or {}).items():
            _set_path(out, path, copy.deepcopy(val))

        for field_name, cfg in (spec.get("fields") or {}).items():
            raw_val = _lookup_source(data, field_name)
            rules = cfg.get("targets") if isinstance(cfg, dict) and "targets" in cfg else [cfg]
            for rule in rules:
                val = raw_val
                has_val = val is not None and val != ""
                if not has_val:
                    if "default" in rule and rule["default"] is not None:
                        val = rule["default"]
                    elif rule.get("required"):
                        raise ValueError(
                            f"Required source field {field_name!r} is missing for target {rule['target']!r}"
                        )
                    else:
                        continue
                target = rule["target"]
                transform = rule.get("transform", "")
                transformed = self._forward_transform(val, transform, rule)
                _set_path(out, target, copy.deepcopy(transformed), system=rule.get("system"))

        id_field = spec.get("id_field")
        if "id" not in out and id_field:
            id_val = _lookup_source(data, id_field)
            if id_val is not None and str(id_val) != "":
                out["id"] = re.sub(r"[^A-Za-z0-9\-\.]", "-", str(id_val))[:64]

        if self.strict:
            vr = self.validate(out, profile_id, guide=guide, version=spec.get("version"))
            if not vr.valid:
                raise ValueError(f"Kenya FHIR validation failed: {'; '.join(vr.errors)}")
        return out

    def from_fhir(self, mapping_name: str, resource: Dict[str, Any]) -> Dict[str, Any]:
        """Reverse-map an incoming FHIR R4 resource into an application dictionary."""
        if self.engine_url:
            return self._post_json(
                f"{self.engine_url}/v1/transform/from-fhir",
                {"mapping": mapping_name, "resource": resource, "strict": self.strict},
            )["data"]

        if mapping_name not in self.specs:
            raise KeyError(
                f"Mapping {mapping_name!r} is not registered{_suggest(mapping_name, self.specs)}"
            )

        spec = self.specs[mapping_name]
        if self.strict:
            vr = self.validate(resource, spec.get("profile"), guide=spec.get("guide"), version=spec.get("version"))
            if not vr.valid:
                raise ValueError(f"Kenya FHIR validation failed: {vr.errors}")
        out: Dict[str, Any] = {}
        mapped_roots = {"resourceType", "meta"}

        for field_name, cfg in (spec.get("fields") or {}).items():
            rules = cfg.get("targets") if isinstance(cfg, dict) and "targets" in cfg else [cfg]
            split_parts: List[str] = []
            is_split = len(rules) > 1 and all(
                r.get("transform") in {"split_name_given", "split_name_family"} for r in rules
            )
            got_value: Any = None
            for rule in rules:
                target = rule["target"]
                mapped_roots.add(target.split(".")[0].split("[")[0])
                val = _get_path(resource, target, system=rule.get("system"))
                if val is None:
                    continue
                rev = self._reverse_transform(val, rule.get("transform", ""), rule)
                if is_split:
                    s = str(rev).strip()
                    if s:
                        split_parts.append(s)
                elif got_value is None:
                    got_value = rev
            if is_split and split_parts:
                _set_nested_field(out, field_name, " ".join(split_parts))
            elif got_value is not None:
                _set_nested_field(out, field_name, got_value)

        if spec.get("preserve_unmapped"):
            extra = {k: v for k, v in resource.items() if k not in mapped_roots}
            if extra:
                out["_unmapped_fhir"] = extra
        return out

    def validate(
        self,
        resource: Dict[str, Any],
        profile: Optional[str] = None,
        guide: Optional[str] = None,
        version: Optional[str] = None,
    ) -> ValidationResult:
        """Validate a FHIR R4 resource or Bundle against the configured Kenya DHA guide."""
        target = guide or self.guide
        if not isinstance(target, str) or target not in KENYA_GUIDE_METADATA:
            raise ValueError(
                f"Unknown guide {target!r}{_suggest(target, KENYA_GUIDE_METADATA)}"
            )
        version = version or (self.version if target == self.guide else KENYA_GUIDE_METADATA[target]["version"])
        payload = {"guide": target, "version": version, "profile": profile or "", "resource": resource}
        raw = self._post_json(f"{self.engine_url}/v1/validate", payload) if self.engine_url else self._validate_local(payload)
        issues = raw.get("issues") or []
        return ValidationResult(
            valid=raw.get("valid") is True, guide=raw.get("guide", target),
            version=raw.get("guide_version", version), status=raw.get("guide_status", ""),
            dependency_mode=raw.get("dependency_mode", ""),
            errors=[i["message"] for i in issues if i["severity"] in {"error", "fatal"}],
            warnings=[i["message"] for i in issues if i["severity"] in {"warning", "information"}],
        )

    def _validate_local(self, payload: Dict[str, Any]) -> Dict[str, Any]:
        line = json.dumps(payload, allow_nan=False).encode() + b"\n"
        if len(line) > 4 << 20:
            raise ValueError("Validation request exceeds 4 MiB")
        with self._lock:
            if self._validator is None or self._validator.poll() is not None:
                self._reset_validator()
                binary = os.environ.get("KENYA_FHIR_CLI") or "kenya-fhir"
                try:
                    self._validator = subprocess.Popen([binary, "validate-stream"], stdin=subprocess.PIPE, stdout=subprocess.PIPE)
                except FileNotFoundError as exc:
                    raise RuntimeError("Install the kenya-fhir CLI or configure engine_url for local profile validation") from exc
                self._cleanup = weakref.finalize(self, _stop_validator, self._validator)

            process = self._validator
            expired = threading.Event()

            def expire():
                expired.set()
                process.kill()

            timer = threading.Timer(self._validation_timeout, expire)
            timer.daemon = True
            timer.start()
            try:
                try:
                    process.stdin.write(line)
                    process.stdin.flush()
                    reply = process.stdout.readline((8 << 20) + 1)
                finally:
                    timer.cancel()
                    timer.join()
                if expired.is_set() or not reply.endswith(b"\n") or len(reply) > 8 << 20:
                    raise RuntimeError("Incomplete or oversized validator response")
                report = json.loads(reply)
                if not isinstance(report, dict) or not isinstance(report.get("valid"), bool):
                    raise RuntimeError("Invalid local validator response")
                return report
            except BaseException as exc:
                # An interrupted request can leave a response unread on the pipe.
                self._reset_validator()
                if expired.is_set():
                    raise TimeoutError("Local validator exceeded validation_timeout") from None
                if isinstance(exc, OSError):
                    raise RuntimeError("Local validator process stopped while validating") from exc
                raise

    def _reset_validator(self) -> None:
        if self._cleanup:
            self._cleanup()
        self._cleanup = None
        self._validator = None

    def close(self) -> None:
        """Release the local validator process and its compiled profiles."""
        with self._lock:
            self._reset_validator()

    def _forward_transform(self, val: Any, transform: str, rule: Dict[str, Any]) -> Any:
        cmap_name = rule.get("concept_map")
        if cmap_name:
            cmap = self.concept_maps.get(cmap_name)
            if cmap is None:
                raise ValueError(f"Unmapped local clinical code: ConceptMap {cmap_name!r} is not registered")
            key = str(val)
            if key not in cmap:
                raise ValueError(f"Unmapped local clinical code {key!r} in ConceptMap {cmap_name!r}")
            coding = cmap[key]
            if transform == "codeable_concept":
                return {"coding": [dict(coding)], "text": coding.get("display", coding["code"])}
            if transform == "coding":
                return dict(coding)
            return coding["code"]

        if transform in {"", "identity"}:
            ref_res = rule.get("reference_resource")
            if ref_res:
                s = str(val).strip()
                return {"reference": s if ("/" in s or s.startswith("urn:uuid:")) else f"{ref_res}/{s}"}
            return val
        if transform == "date":
            return _normalize_date(str(val))
        if transform == "datetime":
            return _normalize_datetime(str(val))
        if transform == "lower":
            return str(val).strip().lower()
        if transform == "upper":
            return str(val).strip().upper()
        if transform == "trim":
            return str(val).strip()
        if transform == "kenya_phone":
            return _normalize_kenya_phone(str(val))
        if transform == "split_name_given":
            parts = str(val).split()
            return parts[:-1] if len(parts) > 1 else parts
        if transform == "split_name_family":
            parts = str(val).split()
            return parts[-1] if parts else ""
        if transform == "reference":
            res = rule.get("reference_resource", "")
            s = str(val).strip()
            return {"reference": s if ("/" in s or s.startswith("urn:uuid:") or not res) else f"{res}/{s}"}
        if transform == "codeable_concept":
            s = str(val)
            coding: Dict[str, Any] = {"code": s}
            if rule.get("system"):
                coding["system"] = rule["system"]
            return {"coding": [coding], "text": s}
        if transform == "coding":
            s = str(val)
            coding = {"code": s}
            if rule.get("system"):
                coding["system"] = rule["system"]
            return coding
        if transform == "money_kes":
            return {"value": float(val), "currency": "KES"}
        raise ValueError(f"Unknown transform {transform!r}")

    def _reverse_transform(self, val: Any, transform: str, rule: Dict[str, Any]) -> Any:
        cmap_name = rule.get("concept_map")
        if cmap_name:
            code = _extract_code(val)
            cmap = self.concept_maps.get(cmap_name) or {}
            # Deterministic preference: exact code match first, then sorted local keys
            if code in cmap and cmap[code].get("code") == code:
                return code
            for local_code in sorted(cmap.keys()):
                if cmap[local_code].get("code") == code:
                    return local_code
            return code

        if transform == "split_name_given" and isinstance(val, list):
            return " ".join(str(x) for x in val)
        if (transform == "reference" or rule.get("reference_resource")) and isinstance(val, dict):
            ref = str(val.get("reference", ""))
            return ref.split("/")[-1] if "/" in ref else ref
        if transform in {"codeable_concept", "coding"}:
            return _extract_code(val)
        if transform == "money_kes" and isinstance(val, dict):
            return val.get("value")
        return val

    def _post_json(self, url: str, payload: Dict[str, Any]) -> Dict[str, Any]:
        return self._request_json(url, json.dumps(payload, allow_nan=False).encode())

    def _get_json(self, url: str) -> Dict[str, Any]:
        return self._request_json(url, None)

    def _request_json(self, url: str, data: Optional[bytes]) -> Dict[str, Any]:
        if data is not None and len(data) > 4 << 20:
            raise ValueError("Engine request exceeds 4 MiB")
        headers = {"Content-Type": "application/json"}
        if self._api_token:
            headers["Authorization"] = "Bearer " + self._api_token
        req = urllib.request.Request(url, data=data, headers=headers)
        with self._http.open(req, timeout=30) as resp:
            body = resp.read((8 << 20) + 1)
        if len(body) > 8 << 20:
            raise ValueError("Engine response exceeds 8 MiB")
        return json.loads(body)

    def list_routes(self) -> Dict[str, Any]:
        """Return built-in and predefined routes (from remote engine or local catalog)."""
        if self.engine_url:
            return self._get_json(f"{self.engine_url}/v1/routes")
        return {
            "predefined": PREDEFINED_ROUTES,
            "routes": [
                {"id": rid, **meta} for rid, meta in sorted(PREDEFINED_ROUTE_SPECS.items())
            ],
        }

    def import_routes(self, pack: str = "all") -> Dict[str, Any]:
        """Import a predefined route pack on the remote Go engine (no-op in standalone mode)."""
        valid_packs = set(KENYA_GUIDE_METADATA) | {"all"}
        if not isinstance(pack, str) or pack not in valid_packs:
            raise ValueError(f"Unknown predefined route pack {pack!r}{_suggest(pack, valid_packs)}")
        if not self.engine_url:
            return {"imported": list(PREDEFINED_ROUTE_SPECS.values())}
        return self._post_json(f"{self.engine_url}/v1/routes/import", {"pack": pack})

    def call_route(self, route_id_or_path: str, payload: Dict[str, Any]) -> Dict[str, Any]:
        """Invoke a predefined route by ID (e.g. 'core.patient.to_fhir') or path."""
        if self.engine_url:
            path = PREDEFINED_ROUTES.get(route_id_or_path, route_id_or_path)
            if not path.startswith("/"):
                path = "/" + path
            decoded_path = urllib.parse.unquote(urllib.parse.urlsplit(path).path)
            if path.startswith("//") or "#" in path or "\\" in decoded_path or any(
                part in {".", ".."} for part in decoded_path.split("/")
            ):
                raise ValueError("Expected a route path relative to the engine URL")
            return self._post_json(f"{self.engine_url}{path}", payload)

        spec = PREDEFINED_ROUTE_SPECS.get(route_id_or_path)
        if spec is None:
            for item in PREDEFINED_ROUTE_SPECS.values():
                if item["path"] == route_id_or_path:
                    spec = item
                    break
        if spec is None:
            known = list(PREDEFINED_ROUTE_SPECS) + list(PREDEFINED_ROUTES.values())
            raise KeyError(f"Unknown predefined route {route_id_or_path!r}{_suggest(route_id_or_path, known)}")

        mode = spec["mode"]
        if mode == "to-fhir":
            res = self.to_fhir(spec["mapping"], payload)
            vr = self.validate(res, profile=spec.get("profile"), guide=spec.get("guide"))
            return {"resource": res, "validation": {"valid": vr.valid, "errors": vr.errors, "warnings": vr.warnings}}
        if mode == "from-fhir":
            return {"data": self.from_fhir(spec["mapping"], payload)}
        vr = self.validate(payload, profile=spec.get("profile"), guide=spec.get("guide"))
        return {"valid": vr.valid, "errors": vr.errors, "warnings": vr.warnings}

    def run_verification(self, suite: Dict[str, Any]) -> Dict[str, Any]:
        """Run a verification suite against the remote engine or standalone inline records."""
        if self.engine_url:
            return self._post_json(f"{self.engine_url}/v1/verify/run", suite)

        cases_out: List[Dict[str, Any]] = []
        total_records = 0
        passed_records = 0
        failed_records = 0
        all_passed = True

        for tc in suite.get("cases") or []:
            route_id = tc.get("route_id", "")
            records = tc.get("records") or []
            expect = tc.get("expect") or {}
            rec_results: List[Dict[str, Any]] = []
            case_passed = 0
            case_failed = 0
            for idx, rec in enumerate(records):
                total_records += 1
                failures: List[str] = []
                resp = self.call_route(route_id, rec)
                val_obj = resp.get("validation") or resp
                actual_valid = bool(val_obj.get("valid", False))
                if "fhir_valid" in expect and actual_valid != bool(expect["fhir_valid"]):
                    failures.append(f"expected fhir_valid={expect['fhir_valid']}, got {actual_valid}: {val_obj.get('errors')}")
                if expect.get("resource_type"):
                    actual_rt = (resp.get("resource") or resp).get("resourceType")
                    if actual_rt != expect["resource_type"]:
                        failures.append(f"expected resourceType={expect['resource_type']!r}, got {actual_rt!r}")
                ok = len(failures) == 0
                if ok:
                    case_passed += 1
                    passed_records += 1
                else:
                    case_failed += 1
                    failed_records += 1
                    all_passed = False
                rec_results.append({"index": idx, "passed": ok, "failures": failures, "response": resp})
            cases_out.append({
                "name": tc.get("name", route_id),
                "route_id": route_id,
                "total_records": len(records),
                "passed_records": case_passed,
                "failed_records": case_failed,
                "records": rec_results,
            })

        return {
            "suite_name": suite.get("name", "python-verify"),
            "passed": all_passed,
            "total_cases": len(cases_out),
            "total_records": total_records,
            "passed_records": passed_records,
            "failed_records": failed_records,
            "cases": cases_out,
        }
