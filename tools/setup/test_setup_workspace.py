import gzip
import hashlib
import http.server
import io
import json
import tempfile
import threading
import unittest
import zipfile
from pathlib import Path
from unittest import mock
from urllib.parse import parse_qs, urlparse

import requests

from tools.setup import dep_3rdparty, setup_workspace


class _StubServer:
    def __init__(self, handler_cls: type[http.server.BaseHTTPRequestHandler]) -> None:
        self._server = http.server.ThreadingHTTPServer(("127.0.0.1", 0), handler_cls)
        self._server.daemon_threads = True
        self.port = self._server.server_address[1]
        self.base_url = f"http://127.0.0.1:{self.port}"
        self._thread = threading.Thread(target=self._server.serve_forever, daemon=True)

    def start(self) -> _StubServer:
        self._thread.start()
        return self

    def stop(self) -> None:
        self._server.shutdown()
        self._server.server_close()
        self._thread.join(timeout=2)


def _sha256_hex(data: bytes) -> str:
    return hashlib.sha256(data).hexdigest()


class SetupWorkspaceNetworkTest(unittest.TestCase):
    def setUp(self) -> None:
        self._prev_session = setup_workspace._http_session
        setup_workspace._http_session = None

    def tearDown(self) -> None:
        if setup_workspace._http_session is not None:
            setup_workspace._http_session.close()
        setup_workspace._http_session = self._prev_session

    def _start_server(self, handler_cls: type[http.server.BaseHTTPRequestHandler]) -> _StubServer:
        srv = _StubServer(handler_cls).start()
        self.addCleanup(srv.stop)
        return srv

    def _patch_github_base(self, srv: _StubServer):
        orig_get = requests.Session.get

        def _redirect_get(session: requests.Session, url: str, *args, **kwargs):
            if url.startswith("https://api.github.com"):
                url = srv.base_url + url[len("https://api.github.com") :]
            return orig_get(session, url, *args, **kwargs)

        return mock.patch.object(requests.Session, "get", new=_redirect_get)

    def test_get_latest_release_asset_headers_and_pagination(self) -> None:
        recorded: list[dict[str, object]] = []
        payload_data = b"mxu-release-payload"
        payload_sha = _sha256_hex(payload_data)

        page1 = [
            {
                "tag_name": "v2.14.0-beta.2",
                "prerelease": True,
                "draft": False,
                "assets": [
                    {
                        "name": "MXU-win-x86_64-v2.14.0-beta.2.zip",
                        "browser_download_url": "https://example.invalid/beta.zip",
                        "size": 123,
                        "digest": f"sha256:{payload_sha}",
                    }
                ],
            }
            for _ in range(10)
        ]
        page2 = [
            {
                "tag_name": "v2.13.1",
                "prerelease": False,
                "draft": False,
                "assets": [
                    {
                        "name": "MXU-win-x86_64-v2.13.1.zip",
                        "browser_download_url": "https://example.invalid/stable.zip",
                        "size": len(payload_data),
                        "digest": f"sha256:{payload_sha}",
                    }
                ],
            }
        ]

        class Handler(http.server.BaseHTTPRequestHandler):
            def do_GET(self):
                parsed = urlparse(self.path)
                qs = parse_qs(parsed.query)
                recorded.append(
                    {
                        "path": parsed.path,
                        "query": qs,
                        "connection": self.headers.get("Connection", ""),
                        "accept_encoding": self.headers.get("Accept-Encoding", ""),
                        "accept": self.headers.get("Accept", ""),
                        "api_version": self.headers.get("X-GitHub-Api-Version", ""),
                    }
                )
                page = int(qs.get("page", ["1"])[0])
                body = json.dumps(page1 if page == 1 else page2).encode("utf-8")
                compressed = gzip.compress(body)
                self.send_response(200)
                self.send_header("Content-Type", "application/json")
                self.send_header("Content-Encoding", "gzip")
                self.send_header("Content-Length", str(len(compressed)))
                self.end_headers()
                self.wfile.write(compressed)

            def log_message(self, format, *args):
                pass

        srv = self._start_server(Handler)
        with (
            self._patch_github_base(srv),
            mock.patch.object(setup_workspace, "get_github_token", return_value=""),
            mock.patch.object(setup_workspace.time, "sleep"),
        ):
            asset = setup_workspace.get_latest_release_asset(
                "MistEO/MXU",
                ["mxu", "win", "x86_64"],
                prerelease=False,
            )

        self.assertIsNotNone(asset)
        assert asset is not None
        self.assertEqual(asset.url, "https://example.invalid/stable.zip")
        self.assertEqual(asset.name, "MXU-win-x86_64-v2.13.1.zip")
        self.assertEqual(asset.tag_name, "v2.13.1")
        self.assertEqual(asset.size, len(payload_data))
        self.assertEqual(asset.sha256, payload_sha)

        self.assertEqual(len(recorded), 2)
        first = recorded[0]
        self.assertEqual(first["query"], {"per_page": ["10"], "page": ["1"]})
        self.assertEqual(str(first["connection"]).lower(), "keep-alive")
        self.assertIn("gzip", str(first["accept_encoding"]).lower())
        self.assertEqual(first["accept"], "application/vnd.github+json")
        self.assertEqual(first["api_version"], "2022-11-28")
        self.assertEqual(recorded[1]["query"], {"per_page": ["10"], "page": ["2"]})

    def test_release_and_api_retry_on_truncation_and_no_retry_on_403_404(self) -> None:
        state = {"mode": "recover", "count": 0}
        body = json.dumps(
            [
                {
                    "tag_name": "v6.1.0-rc.1",
                    "prerelease": True,
                    "draft": False,
                    "assets": [
                        {
                            "name": "MAA-win-x86_64-v6.1.0-rc.1.zip",
                            "browser_download_url": "https://example.invalid/maa.zip",
                            "size": 42,
                        }
                    ],
                }
            ]
        ).encode("utf-8")

        class Handler(http.server.BaseHTTPRequestHandler):
            def do_GET(self):
                state["count"] += 1
                mode = state["mode"]
                if mode == "recover" and state["count"] <= 2:
                    self.send_response(200)
                    self.send_header("Content-Type", "application/json")
                    self.send_header("Content-Length", str(len(body)))
                    self.end_headers()
                    self.wfile.write(body[: len(body) // 2])
                    self.wfile.flush()
                    self.close_connection = True
                    return
                if mode == "always_trunc":
                    self.send_response(200)
                    self.send_header("Content-Type", "application/json")
                    self.send_header("Content-Length", str(len(body)))
                    self.end_headers()
                    self.wfile.write(body[:10])
                    self.wfile.flush()
                    self.close_connection = True
                    return
                if mode in (403, 404):
                    self.send_response(mode)
                    self.send_header("Content-Length", "2")
                    self.end_headers()
                    self.wfile.write(b"{}")
                    return
                self.send_response(200)
                self.send_header("Content-Type", "application/json")
                self.send_header("Content-Length", str(len(body)))
                self.end_headers()
                self.wfile.write(body)

            def log_message(self, format, *args):
                pass

        srv = self._start_server(Handler)
        with (
            self._patch_github_base(srv),
            mock.patch.object(setup_workspace, "get_github_token", return_value=""),
            mock.patch.object(setup_workspace.time, "sleep"),
        ):
            # 1) 前 2 次截断，第 3 次成功
            state.update(mode="recover", count=0)
            asset = setup_workspace.get_latest_release_asset("MaaXYZ/MaaFramework", ["maa", "win", "x86_64"])
            self.assertIsNotNone(asset)
            self.assertEqual(state["count"], 3)

            # 2) _github_api_get 同样前 2 次截断，第 3 次成功
            state.update(mode="recover", count=0)
            data = setup_workspace._github_api_get(f"{srv.base_url}/repos/test", {})
            self.assertIsInstance(data, list)
            self.assertEqual(state["count"], 3)

            # 3) 全部截断 -> 返回 None / 抛异常
            state.update(mode="always_trunc", count=0)
            self.assertIsNone(
                setup_workspace.get_latest_release_asset("MaaXYZ/MaaFramework", ["maa", "win", "x86_64"])
            )
            self.assertEqual(state["count"], setup_workspace.HTTP_MAX_ATTEMPTS)

            state.update(mode="always_trunc", count=0)
            with self.assertRaises(requests.RequestException):
                setup_workspace._github_api_get(f"{srv.base_url}/repos/test", {})
            self.assertEqual(state["count"], setup_workspace.HTTP_MAX_ATTEMPTS)

            # 4) 403/404 不重试
            for code in (403, 404):
                state.update(mode=code, count=0)
                self.assertIsNone(
                    setup_workspace.get_latest_release_asset("MaaXYZ/MaaFramework", ["maa", "win", "x86_64"])
                )
                self.assertEqual(state["count"], 1)

                state.update(mode=code, count=0)
                with self.assertRaises(requests.HTTPError):
                    setup_workspace._github_api_get(f"{srv.base_url}/repos/test", {})
                self.assertEqual(state["count"], 1)

    def test_download_file_non_resume_truncation_cleans_up(self) -> None:
        payload = b"X" * 10000

        class Handler(http.server.BaseHTTPRequestHandler):
            def do_GET(self):
                self.send_response(200)
                self.send_header("Content-Length", str(len(payload)))
                self.end_headers()
                self.wfile.write(payload[:4000])
                self.wfile.flush()
                self.close_connection = True

            def log_message(self, format, *args):
                pass

        srv = self._start_server(Handler)
        with tempfile.TemporaryDirectory() as tmp:
            dest = Path(tmp) / "file.zip"
            url_meta = Path(str(dest) + ".url")
            ok = setup_workspace.download_file(
                f"{srv.base_url}/file.zip",
                dest,
                resume=False,
                expected_size=len(payload),
                expected_sha256=_sha256_hex(payload),
                max_attempts=2,
                backoff_base=0.0,
            )
            self.assertFalse(ok)
            self.assertFalse(dest.exists())
            self.assertFalse(url_meta.exists())

    def test_download_file_resume_recovers_after_truncation(self) -> None:
        payload = bytes(range(256)) * 40  # 10240 bytes
        payload = payload[:10000]
        payload_sha = _sha256_hex(payload)
        state = {"count": 0, "ranges": []}

        class Handler(http.server.BaseHTTPRequestHandler):
            def do_GET(self):
                state["count"] += 1
                rng = self.headers.get("Range")
                state["ranges"].append(rng)
                if state["count"] == 1:
                    self.send_response(200)
                    self.send_header("Content-Length", str(len(payload)))
                    self.end_headers()
                    self.wfile.write(payload[:4000])
                    self.wfile.flush()
                    self.close_connection = True
                    return
                assert rng and rng.startswith("bytes=")
                start = int(rng.split("=", 1)[1].split("-", 1)[0])
                rest = payload[start:]
                self.send_response(206)
                self.send_header("Content-Range", f"bytes {start}-{len(payload) - 1}/{len(payload)}")
                self.send_header("Content-Length", str(len(rest)))
                self.end_headers()
                self.wfile.write(rest)

            def log_message(self, format, *args):
                pass

        srv = self._start_server(Handler)
        with tempfile.TemporaryDirectory() as tmp:
            dest = Path(tmp) / "mxu.zip"
            ok = setup_workspace.download_file(
                f"{srv.base_url}/mxu.zip",
                dest,
                resume=True,
                expected_size=len(payload),
                expected_sha256=payload_sha,
                backoff_base=0.0,
            )
            self.assertTrue(ok)
            self.assertEqual(dest.read_bytes(), payload)
            self.assertEqual(state["count"], 2)
            self.assertEqual(state["ranges"], [None, "bytes=4000-"])

    def test_download_file_416_hit_and_oversized_recovery(self) -> None:
        payload = b"0123456789" * 1000  # 10000 bytes
        payload_sha = _sha256_hex(payload)
        state = {"requests": 0}

        class Handler(http.server.BaseHTTPRequestHandler):
            def do_GET(self):
                state["requests"] += 1
                rng = self.headers.get("Range")
                if rng:
                    start = int(rng.split("=", 1)[1].split("-", 1)[0])
                    if start >= len(payload):
                        self.send_response(416)
                        self.send_header("Content-Range", f"bytes */{len(payload)}")
                        self.send_header("Content-Length", "0")
                        self.end_headers()
                        return
                self.send_response(200)
                self.send_header("Content-Length", str(len(payload)))
                self.end_headers()
                self.wfile.write(payload)

            def log_message(self, format, *args):
                pass

        srv = self._start_server(Handler)
        url = f"{srv.base_url}/pkg.zip"
        with tempfile.TemporaryDirectory() as tmp:
            # 1) 完整缓存直接命中（expected_size + sha256 匹配，零网络请求也直接成功）
            dest_good = Path(tmp) / "good.zip"
            dest_good.write_bytes(payload)
            Path(str(dest_good) + ".url").write_text(url, encoding="utf-8")
            state["requests"] = 0
            ok_hit = setup_workspace.download_file(
                url,
                dest_good,
                resume=True,
                expected_size=len(payload),
                expected_sha256=payload_sha,
                backoff_base=0.0,
            )
            self.assertTrue(ok_hit)
            self.assertEqual(state["requests"], 0)

            # 2) 不传 expected_size，走服务端 416 + Content-Range 校验命中
            state["requests"] = 0
            ok_416 = setup_workspace.download_file(
                url,
                dest_good,
                resume=True,
                expected_sha256=payload_sha,
                backoff_base=0.0,
            )
            self.assertTrue(ok_416)
            self.assertEqual(state["requests"], 1)

            # 3) 超长损坏缓存（12000 vs bytes */10000）自动清理并从头下载
            dest_over = Path(tmp) / "over.zip"
            dest_over.write_bytes(payload + b"Z" * 2000)
            Path(str(dest_over) + ".url").write_text(url, encoding="utf-8")
            state["requests"] = 0
            ok_over = setup_workspace.download_file(
                url,
                dest_over,
                resume=True,
                backoff_base=0.0,
            )
            self.assertTrue(ok_over)
            self.assertEqual(dest_over.read_bytes(), payload)
            self.assertEqual(state["requests"], 2)

    def test_download_file_corrupt_prefix_self_heals_via_sha256(self) -> None:
        payload = b"A" * 4000 + b"B" * 6000
        payload_sha = _sha256_hex(payload)
        state = {"ranges": []}

        class Handler(http.server.BaseHTTPRequestHandler):
            def do_GET(self):
                rng = self.headers.get("Range")
                state["ranges"].append(rng)
                if rng:
                    start = int(rng.split("=", 1)[1].split("-", 1)[0])
                    rest = payload[start:]
                    self.send_response(206)
                    self.send_header("Content-Range", f"bytes {start}-{len(payload) - 1}/{len(payload)}")
                    self.send_header("Content-Length", str(len(rest)))
                    self.end_headers()
                    self.wfile.write(rest)
                else:
                    self.send_response(200)
                    self.send_header("Content-Length", str(len(payload)))
                    self.end_headers()
                    self.wfile.write(payload)

            def log_message(self, format, *args):
                pass

        srv = self._start_server(Handler)
        url = f"{srv.base_url}/corrupt.zip"
        with tempfile.TemporaryDirectory() as tmp:
            dest = Path(tmp) / "corrupt.zip"
            dest.write_bytes(b"X" * 4000)
            Path(str(dest) + ".url").write_text(url, encoding="utf-8")
            ok = setup_workspace.download_file(
                url,
                dest,
                resume=True,
                expected_size=len(payload),
                expected_sha256=payload_sha,
                backoff_base=0.0,
            )
            self.assertTrue(ok)
            self.assertEqual(dest.read_bytes(), payload)
            self.assertEqual(state["ranges"], ["bytes=4000-", None])

    def test_download_file_strips_extra_headers_on_redirect(self) -> None:
        captured: list[tuple[str, str | None]] = []
        payload = b"redirected-data"

        class Handler(http.server.BaseHTTPRequestHandler):
            def do_GET(self):
                captured.append((self.path, self.headers.get("Authorization")))
                if self.path == "/start":
                    self.send_response(302)
                    self.send_header("Location", "/target")
                    self.end_headers()
                    return
                self.send_response(200)
                self.send_header("Content-Length", str(len(payload)))
                self.end_headers()
                self.wfile.write(payload)

            def log_message(self, format, *args):
                pass

        srv = self._start_server(Handler)
        with tempfile.TemporaryDirectory() as tmp:
            dest = Path(tmp) / "redir.bin"
            ok = setup_workspace.download_file(
                f"{srv.base_url}/start",
                dest,
                resume=False,
                extra_headers={"Authorization": "Bearer secret"},
                backoff_base=0.0,
            )
            self.assertTrue(ok)
            self.assertEqual(dest.read_bytes(), payload)
            self.assertEqual(captured, [("/start", "Bearer secret"), ("/target", None)])

    def test_install_mxu_preserves_existing_binary_when_archive_corrupt(self) -> None:
        with tempfile.TemporaryDirectory() as tmp:
            tmp_root = Path(tmp)
            install_root = tmp_root / "install"
            cache_dir = tmp_root / "cache"
            install_root.mkdir()
            cache_dir.mkdir()
            existing_mxu = install_root / setup_workspace.MXU_DIST_NAME
            existing_mxu.write_bytes(b"old-working-mxu")

            bad_zip = cache_dir / "MXU-test.zip"
            bad_zip.write_bytes(b"not-a-valid-zip")
            bad_meta = Path(str(bad_zip) + ".url")
            bad_meta.write_text("https://example.invalid/MXU-test.zip", encoding="utf-8")

            fake_asset = setup_workspace.ReleaseAsset(
                url="https://example.invalid/MXU-test.zip",
                name="MXU-test.zip",
                tag_name="v2.14.0-beta.2",
                size=bad_zip.stat().st_size,
                sha256=_sha256_hex(b"not-a-valid-zip"),
            )

            with (
                mock.patch.object(setup_workspace, "CACHE_DIR", cache_dir),
                mock.patch.object(setup_workspace, "get_latest_release_asset", return_value=fake_asset),
                mock.patch.object(setup_workspace, "download_file", return_value=True),
            ):
                ok, version, updated = setup_workspace.install_mxu(
                    install_root,
                    skip_if_exist=False,
                    update_mode=True,
                    local_version="v2.14.0-beta.1",
                )

            self.assertFalse(ok)
            self.assertEqual(version, "v2.14.0-beta.1")
            self.assertFalse(updated)
            self.assertTrue(existing_mxu.exists())
            self.assertEqual(existing_mxu.read_bytes(), b"old-working-mxu")
            self.assertFalse(bad_zip.exists())
            self.assertFalse(bad_meta.exists())

    def test_dep_3rdparty_download_retries_and_cleans_on_failure(self) -> None:
        buf = io.BytesIO()
        with zipfile.ZipFile(buf, "w") as zf:
            zf.writestr("hello.txt", "world")
        payload = buf.getvalue()
        state = {"count": 0, "mode": "recover"}

        class Handler(http.server.BaseHTTPRequestHandler):
            def do_GET(self):
                state["count"] += 1
                if state["mode"] == "always_trunc" or (state["mode"] == "recover" and state["count"] == 1):
                    self.send_response(200)
                    self.send_header("Content-Length", str(len(payload)))
                    self.end_headers()
                    self.wfile.write(payload[: max(1, len(payload) // 3)])
                    self.wfile.flush()
                    self.close_connection = True
                    return
                self.send_response(200)
                self.send_header("Content-Length", str(len(payload)))
                self.end_headers()
                self.wfile.write(payload)

            def log_message(self, format, *args):
                pass

        srv = self._start_server(Handler)
        with tempfile.TemporaryDirectory() as tmp:
            dest = Path(tmp) / "sdk.nupkg"

            state.update(count=0, mode="recover")
            self.assertTrue(
                dep_3rdparty._download_to_file(
                    f"{srv.base_url}/sdk.nupkg",
                    dest,
                    max_attempts=3,
                    backoff_base=0.0,
                )
            )
            self.assertEqual(dest.read_bytes(), payload)
            self.assertEqual(state["count"], 2)

            state.update(count=0, mode="always_trunc")
            self.assertFalse(
                dep_3rdparty._download_to_file(
                    f"{srv.base_url}/sdk.nupkg",
                    dest,
                    max_attempts=2,
                    backoff_base=0.0,
                )
            )
            self.assertFalse(dest.exists())
            self.assertEqual(state["count"], 2)


if __name__ == "__main__":
    unittest.main()
