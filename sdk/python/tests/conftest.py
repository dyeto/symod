"""Starts real Symod servers for the tests: built from this repository, or
the binary in SYMOD_BIN."""

from __future__ import annotations

import http.cookiejar
import json
import os
import socket
import subprocess
import time
import urllib.error
import urllib.request
from pathlib import Path
from typing import Any

import pytest

ROOT = Path(__file__).resolve().parents[3]


@pytest.fixture(scope="session")
def symod_bin(tmp_path_factory: pytest.TempPathFactory) -> str:
    if os.environ.get("SYMOD_BIN"):
        return os.environ["SYMOD_BIN"]
    out = tmp_path_factory.mktemp("bin") / "symod"
    subprocess.run(["go", "build", "-o", str(out), "./cmd/symod"], cwd=ROOT, check=True)
    return str(out)


def free_port() -> int:
    with socket.socket() as s:
        s.bind(("127.0.0.1", 0))
        return s.getsockname()[1]


class Server:
    """A running Symod, and a client for its API (logged in when auth is on)."""

    def __init__(self, binary: str, db: Path, auth: bool):
        self.binary, self.db = binary, db
        self.port = free_port()
        self.url = f"http://127.0.0.1:{self.port}"
        self.env = {**os.environ, "SYMOD_PORT": str(self.port), "SYMOD_DB": str(db)}
        if auth:
            self.env["SYMOD_ENABLE_AUTH"] = "true"
        self.opener = urllib.request.build_opener(urllib.request.HTTPCookieProcessor(http.cookiejar.CookieJar()))
        self.proc = subprocess.Popen([binary], env=self.env, stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
        for _ in range(100):
            try:
                urllib.request.urlopen(f"{self.url}/api/health", timeout=1).read()
                return
            except OSError:
                time.sleep(0.05)
        raise RuntimeError("symod did not start")

    def stop(self) -> None:
        self.proc.terminate()
        self.proc.wait(5)

    def request(self, method: str, path: str, body: Any = None) -> Any:
        data = json.dumps(body).encode() if body is not None else None
        req = urllib.request.Request(self.url + path, data=data, method=method, headers={"Content-Type": "application/json"})
        with self.opener.open(req, timeout=10) as resp:
            return json.loads(resp.read() or b"null")

    def get(self, path: str) -> Any:
        return self.request("GET", path)

    def wait(self, path: str, ok: Any, timeout: float = 10) -> Any:
        """GETs path until ok(response) is true (traces are written in batches)."""
        end = time.time() + timeout
        last: Any = None
        while time.time() < end:
            try:
                last = self.get(path)
                if ok(last):
                    return last
            except urllib.error.HTTPError as e:
                last = e
            time.sleep(0.1)
        raise AssertionError(f"timed out on {path}: {last}")


@pytest.fixture(scope="session")
def server(symod_bin: str, tmp_path_factory: pytest.TempPathFactory):
    s = Server(symod_bin, tmp_path_factory.mktemp("db") / "symod.db", auth=False)
    yield s
    s.stop()


@pytest.fixture(scope="session")
def auth_server(symod_bin: str, tmp_path_factory: pytest.TempPathFactory):
    """A Symod with auth on, an account logged in, and an API key in .api_key."""
    db = tmp_path_factory.mktemp("authdb") / "symod.db"
    password = "a-long-test-password-1"
    subprocess.run([symod_bin, "user", "add", "tester", "--role", "admin"], input=password + "\n", text=True, env={**os.environ, "SYMOD_DB": str(db)}, check=True, capture_output=True)
    s = Server(symod_bin, db, auth=True)
    s.request("POST", "/api/auth/login", {"username": "tester", "password": password})
    s.api_key = s.request("POST", "/api/keys", {"name": "sdk tests"})["key"]
    yield s
    s.stop()
