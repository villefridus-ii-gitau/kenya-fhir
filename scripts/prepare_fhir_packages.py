"""Prepare a read-only HL7 package cache for the six pinned Kenya R4 guides."""

import argparse
import hashlib
import io
import json
import os
from pathlib import Path, PurePosixPath
import tarfile
import tempfile
import urllib.parse
import urllib.request

# Mirror the Go loader's bounds: a hostile or corrupt archive must not be
# able to fill the package-cache disk during extraction.
MAX_ENTRY_BYTES = 8 << 20
MAX_EXPANDED_BYTES = 96 << 20


def prepare(cache, archives, coordinate, digest):
    destination = cache / coordinate
    marker = ".kenya-fhir-sha256"

    def ready():
        return (destination / "package/package.json").is_file() and (
            destination / marker
        ).is_file() and (destination / marker).read_text().strip() == digest

    if ready():
        return
    name, version = coordinate.split("#")
    if archives:
        source = (archives / (coordinate + ".tgz")).open("rb")
    else:
        url = (
            "https://packages.fhir.org/"
            + urllib.parse.quote(name, safe="")
            + "/"
            + urllib.parse.quote(version, safe="")
        )
        source = urllib.request.urlopen(url, timeout=60)
    with source:
        archive = source.read((16 << 20) + 1)
    if len(archive) > 16 << 20:
        raise ValueError(f"Archive for {coordinate} exceeds 16 MiB")
    if hashlib.sha256(archive).hexdigest() != digest:
        raise ValueError(f"Checksum mismatch for {coordinate}")

    with tempfile.TemporaryDirectory(dir=cache) as tmp:
        stage = Path(tmp) / "staged"
        stage.mkdir()
        seen: set[str] = set()
        expanded = 0
        try:
            with tarfile.open(fileobj=io.BytesIO(archive), mode="r:gz") as tar:
                for entry in tar:
                    path = PurePosixPath(entry.name)
                    if not entry.isfile() or path.parts[:1] != ("package",):
                        continue
                    if ".." in path.parts or "\\" in entry.name:
                        raise ValueError(f"Invalid path in {coordinate}")
                    if entry.size > MAX_ENTRY_BYTES:
                        raise ValueError(f"Entry {entry.name} in {coordinate} exceeds {MAX_ENTRY_BYTES} bytes")
                    if str(path) in seen:
                        raise ValueError(f"Duplicate entry {entry.name} in {coordinate}")
                    seen.add(str(path))
                    target = stage.joinpath(*path.parts)
                    target.parent.mkdir(parents=True, exist_ok=True)
                    with tar.extractfile(entry) as src:
                        data = src.read(MAX_ENTRY_BYTES + 1)
                    if len(data) > MAX_ENTRY_BYTES:
                        raise ValueError(f"Entry {entry.name} in {coordinate} exceeds {MAX_ENTRY_BYTES} bytes")
                    expanded += len(data)
                    if expanded > MAX_EXPANDED_BYTES:
                        raise ValueError(f"Expanded archive for {coordinate} exceeds {MAX_EXPANDED_BYTES} bytes")
                    with target.open("xb") as dst:
                        dst.write(data)
        except ValueError:
            raise
        except (tarfile.TarError, OSError, EOFError) as exc:
            raise ValueError(f"Invalid archive for {coordinate}: {exc}") from exc
        manifest_path = stage / "package/package.json"
        if not manifest_path.is_file():
            raise ValueError(f"Archive for {coordinate} is missing package/package.json")
        manifest = json.loads(manifest_path.read_bytes())
        if (manifest.get("name"), manifest.get("version")) != (name, version):
            raise ValueError(f"Unexpected manifest in {coordinate}")
        (stage / marker).write_text(digest + "\n")
        try:
            os.rename(stage, destination)
        except OSError:
            if not ready():
                raise


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("cache", type=Path)
    parser.add_argument("--archives", type=Path, help="Local directory of name#version.tgz files for offline installation")
    args = parser.parse_args()
    args.cache.mkdir(mode=0o700, parents=True, exist_ok=True)
    lock = Path(__file__).resolve().parents[1] / "profiles/dependency-lock.json"
    for coordinate, package in json.loads(lock.read_text()).items():
        try:
            prepare(args.cache, args.archives, coordinate, package["sha256"])
        except (ValueError, OSError, tarfile.TarError) as exc:
            raise SystemExit(f"prepare_fhir_packages: {coordinate}: {exc}") from exc
        print(coordinate, flush=True)


if __name__ == "__main__":
    main()
