#!/usr/bin/env python3
"""Stdlib tests for opt-in pnpm/go cache recipes."""

import hashlib
import importlib.util
import io
import json
import os
import shutil
import sys
import tarfile
import tempfile
import threading
import time
import unittest
import urllib.parse
from http.server import BaseHTTPRequestHandler, HTTPServer
from pathlib import Path

SPEC = importlib.util.spec_from_file_location(
    "canter_ci_cache_recipes_under_test",
    Path(__file__).with_name("canter-ci-cache.py"),
)
cache = importlib.util.module_from_spec(SPEC)
SPEC.loader.exec_module(cache)

JWT = "test.id.token"
RUNNER = "recipe-runner"


def _deadline(offset=60):
    now = time.time() + offset
    return time.strftime("%Y-%m-%dT%H:%M:%S", time.gmtime(now)) + ".000Z"


class _App:
    def __init__(self):
        self.info = {
            "schemaVersion": 1,
            "enabled": True,
            "audience": "",
            "maxEntryBytes": 1 << 20,
        }
        self.objects = {}
        self.pending = {}

    def reset(self):
        self.objects.clear()
        self.pending.clear()
        self.info.update({"enabled": True, "maxEntryBytes": 1 << 20})


class _Handler(BaseHTTPRequestHandler):
    app = None
    protocol_version = "HTTP/1.1"

    def log_message(self, *args):
        pass

    def _json(self, status, obj):
        body = json.dumps(obj, separators=(",", ":")).encode()
        self.send_response(status)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(body)))
        self.end_headers()
        self.wfile.write(body)

    def do_GET(self):
        path = urllib.parse.urlsplit(self.path).path
        if path == "/v1/ci/cache/info":
            self._json(200, self.app.info)
            return
        if path.startswith("/v1/ci/cache/objects/"):
            oid = path.rsplit("/", 1)[-1]
            for meta in self.app.objects.values():
                if meta["id"] == oid:
                    data = meta["data"]
                    self.send_response(200)
                    self.send_header("Content-Type", "application/octet-stream")
                    self.send_header("Content-Length", str(len(data)))
                    self.send_header("ETag", '"%s"' % meta["sha"])
                    self.send_header("X-Canter-Cache-SHA256", meta["sha"])
                    self.end_headers()
                    self.wfile.write(data)
                    return
        self._json(404, {"error": "not_found"})

    def do_POST(self):
        path = urllib.parse.urlsplit(self.path).path
        length = int(self.headers.get("Content-Length") or 0)
        body = json.loads(self.rfile.read(length).decode())
        if path == "/v1/ci/cache/lookup":
            meta = self.app.objects.get((body["key"], body["cacheVersion"]))
            if meta is None:
                self._json(200, {"schemaVersion": 1, "found": False})
            else:
                self._json(200, {
                    "schemaVersion": 1,
                    "found": True,
                    "objectId": meta["id"],
                    "sizeBytes": meta["size"],
                    "sha256": meta["sha"],
                })
            return
        if path == "/v1/ci/cache/reservations":
            key = (body["key"], body["cacheVersion"])
            if key in self.app.objects:
                self._json(200, {"schemaVersion": 1, "created": False})
                return
            oid = hashlib.sha256(
                (body["key"] + str(time.time_ns())).encode()
            ).hexdigest()
            self.app.pending[oid] = {
                "id": oid,
                "key": body["key"],
                "version": body["cacheVersion"],
                "size": body["sizeBytes"],
                "sha": body["sha256"],
            }
            self._json(201, {
                "schemaVersion": 1,
                "created": True,
                "uploadId": oid,
                "deadline": _deadline(),
            })
            return
        self._json(404, {"error": "not_found"})

    def do_PUT(self):
        oid = urllib.parse.urlsplit(self.path).path.rsplit("/", 1)[-1]
        length = int(self.headers.get("Content-Length") or 0)
        data = self.rfile.read(length)
        meta = self.app.pending.get(oid)
        if meta is None:
            self._json(404, {"error": "not_found"})
            return
        sha = hashlib.sha256(data).hexdigest()
        if sha != meta["sha"] or len(data) != meta["size"]:
            self._json(409, {"error": "conflict"})
            return
        meta["data"] = data
        self.app.objects[(meta["key"], meta["version"])] = meta
        del self.app.pending[oid]
        self._json(200, {"schemaVersion": 1, "saved": True})


class RecipeTests(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        cls.app = _App()
        _Handler.app = cls.app
        cls.server = HTTPServer(("127.0.0.1", 0), _Handler)
        cls.origin = "http://127.0.0.1:%d" % cls.server.server_address[1]
        cls.thread = threading.Thread(target=cls.server.serve_forever, daemon=True)
        cls.thread.start()
        cls.app.info["audience"] = cache.cache_origin(
            cls.origin, allow_loopback_http=True
        )[1]

    @classmethod
    def tearDownClass(cls):
        cls.server.shutdown()
        cls.server.server_close()

    def setUp(self):
        self.app.reset()
        self.tmp = tempfile.mkdtemp(prefix="cci-recipe-test-")
        self.addCleanup(shutil.rmtree, self.tmp, True)
        self.home = os.path.join(self.tmp, "home")
        self.fakebin = os.path.join(self.tmp, "bin")
        os.makedirs(self.home)
        os.makedirs(self.fakebin)

    def tearDown(self):
        pass

    def _write_fake_tools(self):
        pnpm_store = os.path.join(self.tmp, "pnpm-store")
        gocache = os.path.join(self.tmp, "go-cache")
        with open(os.path.join(self.fakebin, "pnpm"), "w") as fh:
            fh.write("""#!/bin/sh
if [ \"$1\" = \"--version\" ]; then echo 9.15.0; exit 0; fi
if [ \"$1\" = \"store\" ] && [ \"$2\" = \"path\" ]; then echo \"$FAKE_PNPM_STORE\"; exit 0; fi
exit 1
""")
        with open(os.path.join(self.fakebin, "go"), "w") as fh:
            fh.write("""#!/bin/sh
if [ \"$1\" = \"version\" ]; then echo 'go version go1.23.4 darwin/arm64'; exit 0; fi
if [ \"$1\" = \"env\" ]; then
  shift
  for name in \"$@\"; do
    case \"$name\" in
      GOCACHE) echo \"$FAKE_GOCACHE\" ;;
      CGO_ENABLED) echo \"${CGO_ENABLED:-0}\" ;;
      GOFLAGS) echo \"${GOFLAGS:-}\" ;;
      CC) echo \"${CC:-clang}\" ;;
      *) exit 1 ;;
    esac
  done
  exit 0
fi
exit 1
""")
        for name in ("pnpm", "go"):
            os.chmod(os.path.join(self.fakebin, name), 0o755)
        return pnpm_store, gocache

    def env(self, **extra):
        env = {
            "RUNNER_NAME": RUNNER,
            "HOME": self.home,
            "PATH": self.fakebin + os.pathsep + os.environ.get("PATH", ""),
            "FAKE_PNPM_STORE": os.path.join(self.tmp, "pnpm-store"),
            "FAKE_GOCACHE": os.path.join(self.tmp, "go-cache"),
        }
        env.update(extra)
        return env

    def provider(self, env, audience, transport):
        return JWT

    def factory(self):
        return lambda seconds: cache._Transport(seconds)

    def run_cli(self, argv, env=None):
        out = io.StringIO()
        err = io.StringIO()
        oldout, olderr = sys.stdout, sys.stderr
        sys.stdout, sys.stderr = out, err
        try:
            rc = cache.main(
                argv,
                env or self.env(),
                transport_factory=self.factory(),
                token_provider=self.provider,
            )
        finally:
            sys.stdout, sys.stderr = oldout, olderr
        text = out.getvalue().strip()
        return rc, json.loads(text) if text else None, err.getvalue()

    def recipe_argv(self, recipe, op, workdir, cache_dir=None):
        argv = [
            "recipe", op,
            "--recipe", recipe,
            "--url", self.origin,
            "--workdir", workdir,
            "--allow-loopback-http",
        ]
        if cache_dir is not None:
            argv.extend(["--cache-dir", cache_dir])
        return argv

    def make_workdir(self, recipe):
        workdir = os.path.join(self.tmp, recipe + "-work")
        if os.path.exists(workdir):
            shutil.rmtree(workdir)
        os.makedirs(workdir)
        if recipe == "pnpm":
            with open(os.path.join(workdir, "pnpm-lock.yaml"), "w") as fh:
                fh.write("lockfileVersion: '9.0'\n")
        else:
            with open(os.path.join(workdir, "go.mod"), "w") as fh:
                fh.write("module example.com/x\n\ngo 1.23\n")
            with open(os.path.join(workdir, "go.sum"), "w") as fh:
                fh.write("example.com/dep v1.0.0 h1:abc=\n")
        return workdir

    def assert_telemetry(self, result, recipe, op, success):
        self.assertEqual(result["schemaVersion"], 1)
        self.assertEqual(result["operation"], op)
        self.assertEqual(result["recipe"], recipe)
        self.assertIsInstance(result["durationMs"], int)
        self.assertIn("key", result)
        self.assertEqual(result["cacheVersion"], "recipe-v1")
        field = "saved" if op == "save" else "hit"
        self.assertIs(result[field], success)
        if success:
            self.assertGreater(result["sizeBytes"], 0)

    def test_roundtrip_pnpm_and_go(self):
        self._write_fake_tools()
        for recipe in ("pnpm", "go"):
            with self.subTest(recipe=recipe):
                workdir = self.make_workdir(recipe)
                cache_dir = os.path.join(
                    self.tmp, "pnpm-store" if recipe == "pnpm" else "go-cache"
                )
                payload_dir = os.path.join(cache_dir, "nested")
                os.makedirs(payload_dir)
                payload = os.path.join(payload_dir, "payload.txt")
                with open(payload, "w") as fh:
                    fh.write(recipe + " payload")
                os.symlink("missing-target", os.path.join(cache_dir, "skipped-link"))

                rc, cold, err = self.run_cli(
                    self.recipe_argv(recipe, "restore", workdir)
                )
                self.assertEqual((rc, err), (0, ""))
                self.assert_telemetry(cold, recipe, "restore", False)
                self.assertEqual(cold["reason"], "miss")

                rc, saved, err = self.run_cli(
                    self.recipe_argv(recipe, "save", workdir)
                )
                self.assertEqual((rc, err), (0, ""))
                self.assert_telemetry(saved, recipe, "save", True)

                shutil.rmtree(cache_dir)
                rc, restored, err = self.run_cli(
                    self.recipe_argv(recipe, "restore", workdir)
                )
                self.assertEqual((rc, err), (0, ""))
                self.assert_telemetry(restored, recipe, "restore", True)
                with open(os.path.join(cache_dir, "nested", "payload.txt")) as fh:
                    self.assertEqual(fh.read(), recipe + " payload")
                self.assertFalse(os.path.lexists(os.path.join(cache_dir, "skipped-link")))

    def key_for(self, recipe, workdir, env=None):
        cache_dir = os.path.join(self.tmp, "key-cache")
        rc, result, _ = self.run_cli(
            self.recipe_argv(recipe, "restore", workdir, cache_dir), env=env
        )
        self.assertEqual(rc, 0)
        self.assertFalse(result["hit"])
        return result["key"]

    def test_key_determinism_and_invalidation(self):
        self._write_fake_tools()
        pnpm_dir = self.make_workdir("pnpm")
        first = self.key_for("pnpm", pnpm_dir)
        self.assertEqual(first, self.key_for("pnpm", pnpm_dir))
        with open(os.path.join(pnpm_dir, "pnpm-lock.yaml"), "a") as fh:
            fh.write("# changed\n")
        self.assertNotEqual(first, self.key_for("pnpm", pnpm_dir))

        go_dir = self.make_workdir("go")
        base = self.key_for("go", go_dir)
        self.assertEqual(base, self.key_for("go", go_dir))
        variants = []
        with open(os.path.join(go_dir, "go.mod"), "a") as fh:
            fh.write("\nrequire example.com/dep v1.0.0\n")
        variants.append(self.key_for("go", go_dir))
        with open(os.path.join(go_dir, "go.sum"), "a") as fh:
            fh.write("example.com/other v1.0.0 h1:def=\n")
        variants.append(self.key_for("go", go_dir))
        variants.append(self.key_for("go", go_dir, self.env(CGO_ENABLED="1")))
        variants.append(self.key_for("go", go_dir, self.env(GOFLAGS="-tags=prod")))
        self.assertEqual(len(set([base] + variants)), 5)

    def test_missing_or_empty_cache_save_fails_open(self):
        self._write_fake_tools()
        workdir = self.make_workdir("pnpm")
        cache_dir = os.path.join(self.tmp, "empty-cache")
        for name in ("missing", "empty"):
            with self.subTest(name=name):
                if name == "empty":
                    os.makedirs(cache_dir)
                rc, result, _ = self.run_cli(
                    self.recipe_argv("pnpm", "save", workdir, cache_dir)
                )
                self.assertEqual(rc, 0)
                self.assertFalse(result["saved"])
                self.assertEqual(result["reason"], "empty_cache")
                self.assertIn("key", result)

    def test_safety_bypasses_fail_open(self):
        self._write_fake_tools()
        workdir = self.make_workdir("pnpm")
        linked_cache = os.path.join(self.tmp, "linked-cache")
        os.symlink(os.path.join(self.tmp, "cache-target"), linked_cache)
        cases = [
            ("home", self.home, "unsafe_path"),
            ("workdir", workdir, "unsafe_path"),
            ("inside-workdir", os.path.join(workdir, "cache"), "unsafe_path"),
            ("symlink", linked_cache, "unsafe_path"),
        ]
        for name, cache_dir, reason in cases:
            with self.subTest(name=name):
                rc, result, _ = self.run_cli(
                    self.recipe_argv("pnpm", "save", workdir, cache_dir)
                )
                self.assertEqual(rc, 0)
                self.assertFalse(result["saved"])
                self.assertEqual(result["reason"], reason)
                self.assertIn("durationMs", result)

        os.unlink(os.path.join(workdir, "pnpm-lock.yaml"))
        rc, result, _ = self.run_cli(
            self.recipe_argv("pnpm", "save", workdir, os.path.join(self.tmp, "x-cache"))
        )
        self.assertEqual(rc, 0)
        self.assertFalse(result["saved"])
        self.assertEqual(result["reason"], "unkeyable_environment")

        go_dir = self.make_workdir("go")
        os.unlink(os.path.join(go_dir, "go.mod"))
        rc, result, _ = self.run_cli(
            self.recipe_argv("go", "save", go_dir, os.path.join(self.tmp, "x-cache"))
        )
        self.assertEqual(rc, 0)
        self.assertEqual(result["reason"], "unkeyable_environment")

        go_dir = self.make_workdir("go")
        rc, result, _ = self.run_cli(
            self.recipe_argv("go", "save", go_dir, os.path.join(self.tmp, "x-cache")),
            env=self.env(PATH=os.path.join(self.tmp, "no-tools")),
        )
        self.assertEqual(rc, 0)
        self.assertEqual(result["reason"], "unkeyable_environment")

    def test_corrupt_archive_fails_open_without_partial_files(self):
        self._write_fake_tools()
        workdir = self.make_workdir("go")
        cache_dir = os.path.join(self.tmp, "corrupt-cache")
        os.makedirs(cache_dir)
        keep = os.path.join(cache_dir, "keep.txt")
        with open(keep, "w") as fh:
            fh.write("keep")

        key = self.key_for("go", workdir)
        corrupt = b"this is not a gzip tar archive"
        sha = hashlib.sha256(corrupt).hexdigest()
        oid = "c" * 64
        self.app.objects[(key, "recipe-v1")] = {
            "id": oid,
            "data": corrupt,
            "size": len(corrupt),
            "sha": sha,
        }
        rc, result, _ = self.run_cli(
            self.recipe_argv("go", "restore", workdir, cache_dir)
        )
        self.assertEqual(rc, 0)
        self.assertFalse(result["hit"])
        self.assertEqual(result["reason"], "corrupt_archive")
        self.assertEqual(result["key"], key)
        with open(keep) as fh:
            self.assertEqual(fh.read(), "keep")
        self.assertEqual(os.listdir(cache_dir), ["keep.txt"])


if __name__ == "__main__":
    unittest.main()
