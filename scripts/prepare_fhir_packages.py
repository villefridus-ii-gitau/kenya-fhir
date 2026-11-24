"""Prepare a read-only HL7 package cache for the six pinned Kenya R4 guides."""

import argparse
import hashlib
import io
import json
import os
from pathlib import Path, PurePosixPath
import shutil
import tarfile
import tempfile
import urllib.request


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
        source = urllib.request.urlopen(f"https://packages.fhir.org/{name}/{version}", timeout=60)
    with source:
        archive = source.read((16 << 20) + 1)
    if hashlib.sha256(archive).hexdigest() != digest:
        raise ValueError(f"Checksum mismatch for {coordinate}")

    with tempfile.TemporaryDirectory(dir=cache) as tmp:
        stage = Path(tmp) / "staged"
        stage.mkdir()
        with tarfile.open(fileobj=io.BytesIO(archive), mode="r:gz") as tar:
            for entry in tar:
                path = PurePosixPath(entry.name)
                if not entry.isfile() or path.parts[:1] != ("package",):
                    continue
                if ".." in path.parts or "\\" in entry.name:
                    raise ValueError(f"Invalid path in {coordinate}")
                target = stage.joinpath(*path.parts)
                target.parent.mkdir(parents=True, exist_ok=True)
                with tar.extractfile(entry) as src, target.open("xb") as dst:
                    shutil.copyfileobj(src, dst)
        manifest = json.loads((stage / "package/package.json").read_bytes())
        if (manifest["name"], manifest["version"]) != (name, version):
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
        prepare(args.cache, args.archives, coordinate, package["sha256"])
        print(coordinate, flush=True)


if __name__ == "__main__":
    main()
