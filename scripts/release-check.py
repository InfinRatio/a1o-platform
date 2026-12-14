"""Run only against disposable databases. No provider credentials are used."""
from contextlib import contextmanager, ExitStack
from pathlib import Path
from http.cookies import SimpleCookie
import json
from concurrent.futures import ThreadPoolExecutor
import os
import secrets
import socket
import sqlite3
import subprocess as sp
import sys
import tempfile
import time
import urllib.request as http
from urllib.parse import quote

binary = Path(sys.argv[1]).resolve()
driver = sys.argv[2]
password = secrets.token_hex(9)
code = secrets.token_hex(20)
login = dict(username="owner", password=password)
env = dict(PATH=os.environ["PATH"], LISTEN_HOST="127.0.0.1",
           SESSION_SECRET=secrets.token_hex(32), SETUP_CODE=code,
           MODEL_CONTEXT_LIMITS='{"gpt-4o":8192}')


def databases(stack, work):
    if driver == "sqlite":
        def restore():
            with sqlite3.connect(work / "original.db") as src, sqlite3.connect(work / "copy.db") as dst:
                src.backup(dst)
                assert dst.execute("pragma integrity_check").fetchone()[0] == "ok"
        return lambda name: dict(SQLITE_PATH=str(work / (name + ".db"))), restore
    if driver == "postgres":
        # No TCP listener and no connection to the user's existing cluster.
        data = str(work / "cluster")
        pg = dict(PATH=env["PATH"], PGHOST=str(work), PGUSER="fixture")
        sp.check_call(["initdb", "-D", data, "-U", "fixture", "-A", "trust", "--no-locale", "-E", "UTF8"], env=pg)
        sp.check_call(["pg_ctl", "-D", data, "-l", str(work / "pg.log"), "-o",
                       f"-k {work} -c listen_addresses=''", "-w", "start"], env=pg)
        stack.callback(sp.check_call, ["pg_ctl", "-D", data, "-m", "fast", "-w", "stop"], env=pg)
        for name in ("original", "copy"):
            sp.check_call(["createdb", name], env=pg)

        def restore():
            dump = sp.check_output(["pg_dump", "--format=custom", "original"], env=pg)
            sp.run(["pg_restore", "--exit-on-error", "-d", "copy"], input=dump, env=pg, check=True)
        return lambda name: dict(SQL_DSN=f"postgres://fixture@localhost/{name}?host={quote(str(work), safe='')}&sslmode=disable"), restore
    if driver != "mysql" or os.getenv("GITHUB_ACTIONS") != "true":
        raise ValueError("MySQL checks require the dedicated CI service")
    args = ["-h127.0.0.1", "-P13306", "-uroot"]
    for name in ("original", "copy"):
        sp.check_call(["mysql", *args, "-e", "CREATE DATABASE " + name])

    def restore():
        dump = sp.check_output(["mysqldump", *args, "--single-transaction", "--no-tablespaces", "original"])
        sp.run(["mysql", *args, "copy"], input=dump, check=True)
    return lambda name: dict(SQL_DSN=f"root:{os.environ['MYSQL_PWD']}@tcp(127.0.0.1:13306)/{name}"), restore


@contextmanager
def serve(work, settings, exe=binary):
    with socket.socket() as sock:
        sock.bind(("127.0.0.1", 0))
        port = sock.getsockname()[1]
    url = f"http://127.0.0.1:{port}"
    client = http.build_opener(http.ProxyHandler({}))
    headers = {"Content-Type": "application/json"}

    def api(path, body=None):
        data = None if body is None else json.dumps(body).encode()
        with client.open(http.Request(url + "/api/" + path, data, headers), timeout=10) as r:
            if path == "user/login":
                # urllib does not treat HTTP loopback as a secure cookie origin.
                cookie = SimpleCookie(r.headers["Set-Cookie"])
                headers["Cookie"] = "session=" + cookie["session"].value
            response = json.load(r)
        assert response["success"], (path, response.get("message"))
        return response.get("data")

    proc = sp.Popen([exe], cwd=work, env=dict(env, HOME=str(work), PORT=str(port), **settings))
    try:
        for _ in range(300):
            if proc.poll() is not None:
                raise RuntimeError("binary stopped during startup")
            try:
                status = api("status")
                break
            except OSError:
                time.sleep(.1)
        else:
            raise TimeoutError("startup")
        yield url, api, status
    finally:
        if proc.poll() is None:
            proc.terminate()
        proc.wait(timeout=10)


if not __debug__:
    raise RuntimeError("Run acceptance checks with Python assertions enabled")
with tempfile.TemporaryDirectory() as tmp, ExitStack() as stack:
    work = Path(tmp)
    if driver == "browser":
        with serve(work, {}) as (url, _, status):
            assert not status["initialized"]
            sp.check_call(["node", str(Path(__file__).with_name("desktop.cjs")), url],
                          env=dict(os.environ, SETUP_CODE=code, TEST_PASSWORD=password))
        sys.exit(0)
    settings, restore = databases(stack, work)
    first = Path(sys.argv[3]).resolve() if len(sys.argv) > 3 else binary
    with serve(work, settings("original"), first) as (origin, api, status):
        assert not status["initialized"]
        if first == binary:
            def claim(index):
                data = json.dumps(dict(login, code=code, username=f"owner{index}")).encode()
                req = http.Request(origin + "/api/setup", data, {"Content-Type": "application/json"})
                with http.build_opener(http.ProxyHandler({})).open(req, timeout=15) as result:
                    return json.load(result)["success"]

            with ThreadPoolExecutor(max_workers=3) as pool:
                results = list(pool.map(claim, range(3)))
            assert results.count(True) == 1, results
            login["username"] = "owner" + str(results.index(True))
        else:
            api("setup", dict(login, code=code))
        api("user/login", login)
        api("channel/", dict(type=1, key="fixture", name="fixture", models="gpt-4o",
                            base_url="http://127.0.0.1:1", group="default", config="{}"))
        key = api("token/", dict(name="fixture", expired_time=-1, remain_quota=100000))["id"]
    for name in ("original", "copy"):
        if name == "copy":
            restore()
        with serve(work, settings(name)) as (_, api, status):
            assert status["initialized"] and status["version"]
            api("user/login", login)
            assert api("token/" + str(key))["remain_quota"] == 100000
            assert api("studio/models")["models"][0]["context_tokens"] == 8192
            checks = api("diagnostics")["checks"]
            assert checks["database"] and checks["channels"]
    print(driver, "bootstrap, migration, backup and restore passed")
