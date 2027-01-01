#!/usr/bin/env python3
"""Offline SQLite/data backup, integrity verification and safe staging restore.

Uses only the Python standard library. Never starts/stops a running service,
restores over an existing directory, modifies configuration or copies .env.
Backups contain private application data and must be treated as secrets.
"""
import argparse
from contextlib import closing
import hashlib
import json
import os
from pathlib import Path, PurePosixPath
import shutil
import sqlite3
import stat
import sys
import time
import urllib.request

FORMAT = 1
BLOCK = 1024 * 1024


def digest(path):
    hash_ = hashlib.sha256()
    with path.open("rb") as stream:
        while chunk := stream.read(BLOCK):
            hash_.update(chunk)
    return {"size": path.stat().st_size, "sha256": hash_.hexdigest()}


def checked_relative(text):
    p = PurePosixPath(text)
    if not text or p.is_absolute() or any(part in ("", ".", "..") for part in p.parts):
        raise ValueError("invalid relative file path")
    path = Path(*p.parts)
    if str(path) != text:
        raise ValueError("non-canonical relative file path")
    return path


def file_tree(root):
    root = Path(root)
    if not root.is_dir() or root.is_symlink():
        raise ValueError("regular data directory required")
    result = {}
    for here, directories, filenames in os.walk(root, followlinks=False):
        for name in sorted(directories + filenames):
            path = Path(here) / name
            mode = path.lstat().st_mode
            if stat.S_ISLNK(mode) or not (stat.S_ISDIR(mode) or stat.S_ISREG(mode)):
                raise ValueError("symlinks and special files are not supported")
            if stat.S_ISREG(mode):
                result[path.relative_to(root).as_posix()] = path
    return result


def sqlite_connect_read_only(path):
    return sqlite3.connect(path.resolve().as_uri() + "?mode=ro", uri=True)


def sqlite_check(path):
    with closing(sqlite_connect_read_only(path)) as db:
        rows = [row[0] for row in db.execute("PRAGMA integrity_check")]
        if rows != ["ok"]:
            raise ValueError("SQLite integrity check failed")


def private_copy(src, dst):
    dst.parent.mkdir(mode=0o700, parents=True, exist_ok=True)
    with src.open("rb") as inp, dst.open("xb") as out:
        shutil.copyfileobj(inp, out, BLOCK)
    dst.chmod(0o600)


def private_create_dir(path):
    # mkdir without exist_ok is exclusive; no overwrite of a previous backup.
    path.mkdir(mode=0o700, parents=False, exist_ok=False)
    path.chmod(0o700)


def backup(args):
    if not args.offline:
        raise ValueError("stop all writers, then supply --offline")
    root, destination = Path(args.data_dir).absolute(), Path(args.output).absolute()
    if destination.resolve().is_relative_to(root.resolve()) or root.resolve().is_relative_to(destination.resolve()):
        raise ValueError("backup destination must be separate from the source directory")
    files = file_tree(root)
    db_paths = [checked_relative(args.sqlite)]
    if args.log_db:
        db_paths.append(checked_relative(args.log_db))
    if len(set(db_paths)) != len(db_paths):
        raise ValueError("SQLite paths must be distinct")
    for db in db_paths:
        if db.as_posix() not in files:
            raise ValueError("SQLite file missing from data directory")
    ignored = {db.as_posix()+suffix for db in db_paths for suffix in ("", "-wal", "-shm", "-journal")}
    private_create_dir(destination)
    try:
        bundle = destination / "files"
        bundle.mkdir(mode=0o700)
        for db in db_paths:
            target = bundle / db
            target.parent.mkdir(mode=0o700, parents=True, exist_ok=True)
            with closing(sqlite_connect_read_only(root / db)) as source, closing(sqlite3.connect(target)) as copy:
                source.backup(copy)
            target.chmod(0o600)
            sqlite_check(target)
        for relative, source in files.items():
            if relative in ignored:
                continue
            # Configuration must be backed up separately, encrypted. The
            # normal A1O data directory contains DB/media only.
            if source.name == ".env" or source.name.startswith(".env."):
                continue
            private_copy(source,bundle / checked_relative(relative))
        manifest = {"format": FORMAT,"sqlite": [p.as_posix() for p in db_paths],
                    "files": {name:digest(path) for name,path in sorted(file_tree(bundle).items())}}
        with (destination/"manifest.json").open("x", encoding="utf-8") as file:
            json.dump(manifest,file,indent=2,sort_keys=True)
            file.write("\n")
        (destination/"manifest.json").chmod(0o600)
        verify(destination)
    except BaseException:
        shutil.rmtree(destination)
        raise
    print(f"Backup verified ({len(manifest['files'])} files). Protect this directory and the separate deployment secrets.")


def verify(bundle):
    bundle = Path(bundle)
    manifest_path = bundle/"manifest.json"
    if not manifest_path.is_file() or manifest_path.is_symlink():
        raise ValueError("backup manifest missing")
    with manifest_path.open(encoding="utf-8") as file:
        doc = json.load(file)
    if not isinstance(doc,dict) or doc.get("format") != FORMAT or not isinstance(doc.get("files"),dict) or not isinstance(doc.get("sqlite"),list) or not doc["sqlite"]:
        raise ValueError("unsupported backup manifest")
    files = file_tree(bundle/"files")
    if set(doc["files"]) != set(files):
        raise ValueError("backup file inventory mismatch")
    for name, expected in doc["files"].items():
        checked_relative(name)
        if expected != digest(files[name]):
            raise ValueError("backup checksum mismatch")
    for name in doc["sqlite"]:
        if name not in files:
            raise ValueError("SQLite snapshot missing")
        sqlite_check(files[name])
    return doc,files


def check(args):
    doc,_ = verify(args.backup)
    print(f"Backup integrity OK ({len(doc['files'])} files).")


def restore(args):
    if not args.confirm_restore:
        raise ValueError("restore stages an isolated directory; pass --confirm-restore")
    source, destination = Path(args.backup).absolute(), Path(args.output).absolute()
    if destination.resolve().is_relative_to(source.resolve()) or source.resolve().is_relative_to(destination.resolve()):
        raise ValueError("restore destination must be separate from the backup")
    doc,files = verify(source)
    private_create_dir(destination)
    try:
        for name,path in files.items():
            private_copy(path, destination / checked_relative(name))
            if digest(destination / name) != doc["files"][name]:
                raise ValueError("restored file checksum mismatch")
        for db in doc["sqlite"]:
            sqlite_check(destination/db)
    except BaseException:
        shutil.rmtree(destination)
        raise
    print("Verified restore staged. Keep the service stopped and verify deployment configuration and secrets before switching to it.")


def health(args):
    base = args.url.rstrip("/")
    def get(path):
        with urllib.request.urlopen(base+path,timeout=5) as response:
            return json.load(response)
    deadline=time.monotonic()+max(1,args.wait)
    while True:
        try:
            if get("/healthz").get("ready") is not True:
                raise ValueError("not ready")
            status=get("/api/status")
            data=status.get("data") or {}
            if not status.get("success") or (args.require_initialized and not data.get("initialized")):
                raise ValueError("initialization check failed")
            if args.expect_version and data.get("version")!=args.expect_version:
                raise ValueError("version mismatch")
            if args.expect_revision and data.get("revision")!=args.expect_revision:
                raise ValueError("revision mismatch")
            print("Readiness and version checks passed.")
            return
        except (OSError,ValueError):
            if time.monotonic()>=deadline:
                raise ValueError("readiness/version check failed") from None
            time.sleep(1)


def main(argv=None):
    os.umask(0o077)
    parser=argparse.ArgumentParser(description=__doc__)
    commands=parser.add_subparsers(dest="command",required=True)
    p=commands.add_parser("backup",help="snapshot SQLite + files while all writers are stopped")
    p.add_argument("--data-dir",required=True)
    p.add_argument("--sqlite",default="a1o-platform.db",help="database path relative to data directory")
    p.add_argument("--log-db",help="optional separate SQLite log file relative to data directory")
    p.add_argument("--output",required=True,help="new backup directory outside the data directory")
    p.add_argument("--offline",action="store_true",help="assert all application/database writers have been stopped")
    q=commands.add_parser("check",help="verify a backup without restoring")
    q.add_argument("backup")
    r=commands.add_parser("restore",help="restore to an entirely new staging directory")
    r.add_argument("backup")
    r.add_argument("--output",required=True)
    r.add_argument("--confirm-restore",action="store_true")
    h=commands.add_parser("health",help="check readiness and candidate version")
    h.add_argument("--url",default="http://127.0.0.1:3000")
    h.add_argument("--expect-version")
    h.add_argument("--expect-revision")
    h.add_argument("--require-initialized",action="store_true")
    h.add_argument("--wait",type=int,default=10)
    args=parser.parse_args(argv)
    try:
        {"backup":backup,"check":check,"restore":restore,"health":health}[args.command](args)
    except (OSError, ValueError, sqlite3.Error) as err:
        print(f"Failed: {err}",file=sys.stderr)
        return 1
    return 0


if __name__ == "__main__":
    sys.exit(main())
