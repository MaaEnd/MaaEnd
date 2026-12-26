import gzip
import http.server
import json
import os
import socket
import tempfile
import threading
import unittest
from pathlib import Path
from typing import Self
from unittest import mock

import requests

from tools.setup import dep_3rdparty, setup_workspace


class _RawTCPStubServer:
    """Minimal TCP server that returns scripted raw HTTP responses per request."""

    def __init__(self, responders: list[bytes]) -> None:
        self._responders = list(responders)
        self.received_requests: list[bytes] = []
        self._sock = socket.socket(socket.AF_INET, socket.SOCK_STREAM)
        self._sock.setsockopt(socket.SOL_SOCKET, socket.SO_REUSEADDR, 1)
        self._sock.bind(("127.0.0.1", 0))
        self.port = self._sock.getsockname()[1]
        self._sock.listen(8)
        self._sock.settimeout(0.2)
        self._stop = threading.Event()
        self._thread = threading.Thread(target=self._serve, daemon=True)

    @property
    def base_url(self) -> str:
        return f"http://127.0.0.1:{self.port}"

    def __enter__(self) -> Self:
        self._thread.start()
        return self

    def __exit__(self, *_: object) -> None:
        self._stop.set()
        self._thread.join(timeout=2)
        self._sock.close()

    def _serve(self) -> None:
        idx = 0
        while not self._stop.is_set():
            try:
                conn, _ = self._sock.accept()
            except TimeoutError:
                continue
            except OSError:
                break
            with conn:
                conn.settimeout(1.0)
                data = b""
                while b"\r\n\r\n" not in data:
                    chunk = conn.recv(4096)
                    if not chunk:
                        break
                    data += chunk
                self.received_requests.append(data)
                if idx < len(self._responders):
                    payload = self._responders[idx]
                    idx += 1
                    conn.sendall(payload)


class SetupWorkspaceHttpTest(unittest.TestCase):
    def setUp(self) -> None:
        self._orig_session = setup_workspace._HTTP_SESSION
        session = setup_workspace._SetupHttpSession()
        session.trust_env = False
        setup_workspace._HTTP_SESSION = session
        self._sleep_patch = mock.patch("time.sleep", return_value=None)
        self._sleep_patch.start()

    def tearDown(self) -> None:
        self._sleep_patch.stop()
        if setup_workspace._HTTP_SESSION is not None:
            setup_workspace._HTTP_SESSION.close()
        setup_workspace._HTTP_SESSION = self._orig_session

    def test_github_api_get_retries_truncated_response_and_uses_keep_alive(self) -> None:
        body = json.dumps({"ok": True}).encode("utf-8")
        truncated = (
            f"HTTP/1.1 200 OK\r\nContent-Type: application/json\r\n"
            f"Content-Length: {len(body) + 50}\r\nConnection: close\r\n\r\n"
        ).encode() + body[:5]
        complete = (
            f"HTTP/1.1 200 OK\r\nContent-Type: application/json\r\n"
            f"Content-Length: {len(body)}\r\nConnection: close\r\n\r\n"
        ).encode() + body

        with _RawTCPStubServer([truncated, complete]) as srv:
            data = setup_workspace._github_api_get(f"{srv.base_url}/releases", {})

        self.assertEqual(data, {"ok": True})
        self.assertEqual(len(srv.received_requests), 2)
        first_headers = srv.received_requests[0].decode("latin-1").lower()
        self.assertIn("connection: keep-alive", first_headers)
        self.assertIn("accept-encoding:", first_headers)

    def test_download_file_detects_truncation_and_fails_when_retries_exhausted(self) -> None:
        truncated = (
            b"HTTP/1.1 200 OK\r\nContent-Length: 1000\r\nConnection: close\r\n\r\n"
            + b"A" * 200
        )
        with (
            _RawTCPStubServer([truncated] * setup_workspace.HTTP_RETRY_ATTEMPTS) as srv,
            tempfile.TemporaryDirectory() as tmp,
        ):
            dest = Path(tmp) / "pkg.zip"
            ok = setup_workspace.download_file(f"{srv.base_url}/pkg.zip", dest, resume=False)
            self.assertFalse(ok)
            self.assertFalse(dest.exists())
            self.assertFalse(Path(f"{dest}.url").exists())

    def test_download_file_recovers_truncated_download_via_resume(self) -> None:
        part1 = b"A" * 16384
        part2 = b"B" * 4096
        total = len(part1) + len(part2)
        resp1 = (
            f"HTTP/1.1 200 OK\r\nContent-Length: {total}\r\nConnection: close\r\n\r\n".encode()
            + part1
        )
        resp2 = (
            f"HTTP/1.1 206 Partial Content\r\n"
            f"Content-Range: bytes {len(part1)}-{total - 1}/{total}\r\n"
            f"Content-Length: {len(part2)}\r\nConnection: close\r\n\r\n".encode()
            + part2
        )
        with _RawTCPStubServer([resp1, resp2]) as srv, tempfile.TemporaryDirectory() as tmp:
            dest = Path(tmp) / "pkg.zip"
            ok = setup_workspace.download_file(f"{srv.base_url}/pkg.zip", dest, resume=True)
            self.assertTrue(ok)
            self.assertEqual(dest.read_bytes(), part1 + part2)
            self.assertEqual(Path(f"{dest}.url").read_text(encoding="utf-8"), f"{srv.base_url}/pkg.zip")
            second_headers = srv.received_requests[1].decode("latin-1").lower()
            self.assertIn(f"range: bytes={len(part1)}-", second_headers)

    def test_download_file_rejects_silent_eof_shorter_than_content_length(self) -> None:
        class _SilentTruncatedResponse:
            status_code = 200
            reason = "OK"

            def __init__(self) -> None:
                self.headers = {"Content-Length": "500"}

            def raise_for_status(self) -> None:
                return

            def iter_content(self, chunk_size: int = 8192):
                yield b"X" * 100

            def __enter__(self) -> Self:
                return self

            def __exit__(self, *_: object) -> None:
                return

        with (
            mock.patch.object(
                setup_workspace._HTTP_SESSION,
                "get",
                side_effect=lambda *a, **kw: _SilentTruncatedResponse(),
            ),
            tempfile.TemporaryDirectory() as tmp,
        ):
            dest = Path(tmp) / "pkg.zip"
            ok = setup_workspace.download_file("https://example.invalid/pkg.zip", dest, resume=False)
            self.assertFalse(ok)
            self.assertFalse(dest.exists())
            self.assertFalse(Path(f"{dest}.url").exists())

    def test_download_file_rejects_unverified_partial_without_url_meta(self) -> None:
        payload = b"fresh-content"
        resp = (
            f"HTTP/1.1 200 OK\r\nContent-Length: {len(payload)}\r\nConnection: close\r\n\r\n".encode()
            + payload
        )
        with _RawTCPStubServer([resp]) as srv, tempfile.TemporaryDirectory() as tmp:
            dest = Path(tmp) / "pkg.zip"
            dest.write_bytes(b"stale-orphan-bytes")
            ok = setup_workspace.download_file(f"{srv.base_url}/new.zip", dest, resume=True)
            self.assertTrue(ok)
            self.assertEqual(dest.read_bytes(), payload)
            req_text = srv.received_requests[0].decode("latin-1").lower()
            self.assertNotIn("range:", req_text)

    def test_download_file_416_checks_content_range_before_accepting_cache(self) -> None:
        fresh = b"0123456789"
        # Mismatched 416 (local has 20 bytes, remote total is 10) must wipe cache and re-download
        resp_416_mismatch = (
            f"HTTP/1.1 416 Range Not Satisfiable\r\n"
            f"Content-Range: bytes */{len(fresh)}\r\nContent-Length: 0\r\nConnection: close\r\n\r\n"
        ).encode()
        resp_200 = (
            f"HTTP/1.1 200 OK\r\nContent-Length: {len(fresh)}\r\nConnection: close\r\n\r\n".encode()
            + fresh
        )
        with _RawTCPStubServer([resp_416_mismatch, resp_200]) as srv, tempfile.TemporaryDirectory() as tmp:
            url = f"{srv.base_url}/pkg.zip"
            dest = Path(tmp) / "pkg.zip"
            dest.write_bytes(b"X" * 20)
            Path(f"{dest}.url").write_text(url, encoding="utf-8")
            ok = setup_workspace.download_file(url, dest, resume=True)
            self.assertTrue(ok)
            self.assertEqual(dest.read_bytes(), fresh)

        # Exact-match 416 (local 10 bytes == remote */10) accepts cached file
        resp_416_exact = (
            f"HTTP/1.1 416 Range Not Satisfiable\r\n"
            f"Content-Range: bytes */{len(fresh)}\r\nContent-Length: 0\r\nConnection: close\r\n\r\n"
        ).encode()
        with _RawTCPStubServer([resp_416_exact]) as srv, tempfile.TemporaryDirectory() as tmp:
            url = f"{srv.base_url}/pkg.zip"
            dest = Path(tmp) / "pkg.zip"
            dest.write_bytes(fresh)
            Path(f"{dest}.url").write_text(url, encoding="utf-8")
            ok = setup_workspace.download_file(url, dest, resume=True)
            self.assertTrue(ok)
            self.assertEqual(len(srv.received_requests), 1)

    def test_download_ci_artifact_uses_session_and_strips_auth_on_redirect(self) -> None:
        artifact_bytes = b"PK\x03\x04artifact"
        seen_headers: dict[str, dict[str, str]] = {}

        class _Handler(http.server.BaseHTTPRequestHandler):
            def do_GET(self) -> None:
                seen_headers[self.path] = {k.lower(): v for k, v in self.headers.items()}
                if self.path == "/api/artifact":
                    self.send_response(302)
                    self.send_header("Location", "/blob/signed")
                    self.send_header("Content-Length", "0")
                    self.end_headers()
                elif self.path == "/blob/signed":
                    self.send_response(200)
                    self.send_header("Content-Length", str(len(artifact_bytes)))
                    self.end_headers()
                    self.wfile.write(artifact_bytes)
                else:
                    self.send_response(404)
                    self.end_headers()

            def log_message(self, format: str, *args: object) -> None:
                return

        server = http.server.ThreadingHTTPServer(("127.0.0.1", 0), _Handler)
        thread = threading.Thread(target=server.serve_forever, daemon=True)
        thread.start()
        try:
            base = f"http://127.0.0.1:{server.server_address[1]}"
            with tempfile.TemporaryDirectory() as tmp:
                dest = Path(tmp) / "artifact.zip"
                ok = setup_workspace._download_ci_artifact(
                    f"{base}/api/artifact",
                    {"Authorization": "Bearer secret-token"},
                    dest,
                )
                self.assertTrue(ok)
                self.assertEqual(dest.read_bytes(), artifact_bytes)
        finally:
            server.shutdown()
            server.server_close()

        self.assertEqual(seen_headers["/api/artifact"].get("authorization"), "Bearer secret-token")
        self.assertNotIn("authorization", seen_headers["/blob/signed"])

    def test_remote_branch_tip_forwards_auth_headers(self) -> None:
        captured: dict[str, object] = {}

        def _fake_api_get(url: str, headers: dict[str, str]) -> dict[str, object]:
            captured["url"] = url
            captured["headers"] = headers
            return {"object": {"sha": "abc1234567890"}}

        with mock.patch.object(setup_workspace, "_github_api_get", side_effect=_fake_api_get):
            sha = setup_workspace._remote_branch_tip("v2", {"Authorization": "Bearer tok"})

        self.assertEqual(sha, "abc1234567890")
        self.assertEqual(captured["headers"], {"Authorization": "Bearer tok"})

    def test_find_ci_artifact_pr_handles_null_user_and_head(self) -> None:
        with mock.patch.object(
            setup_workspace,
            "_github_api_get",
            return_value={"title": "ghost PR", "user": None, "head": None},
        ):
            result = setup_workspace._find_ci_artifact({"Authorization": "Bearer tok"}, pr_number=9999)
        self.assertEqual(result, (None, None, None))

    def test_dep_3rdparty_rejects_truncated_download_and_cleans_file(self) -> None:
        truncated = (
            b"HTTP/1.1 200 OK\r\nContent-Length: 500\r\nConnection: close\r\n\r\n"
            + b"Z" * 100
        )
        orig_session_cls = dep_3rdparty._AnonymousSession

        def _no_env_session() -> requests.Session:
            s = orig_session_cls()
            s.trust_env = False
            return s

        with (
            mock.patch.object(dep_3rdparty, "_AnonymousSession", side_effect=_no_env_session),
            _RawTCPStubServer([truncated] * dep_3rdparty.HTTP_RETRY_ATTEMPTS) as srv,
            tempfile.TemporaryDirectory() as tmp,
        ):
            dest = Path(tmp) / "webview2.nupkg"
            ok = dep_3rdparty._download_to_file(f"{srv.base_url}/webview2.nupkg", dest)
            self.assertFalse(ok)
            self.assertFalse(dest.exists())

    def test_dep_3rdparty_handles_invalid_content_length_header(self) -> None:
        payload = b"valid-bytes"
        resp = (
            b"HTTP/1.1 200 OK\r\nContent-Length: not-a-number\r\nConnection: close\r\n\r\n"
            + payload
        )
        orig_session_cls = dep_3rdparty._AnonymousSession

        def _no_env_session() -> requests.Session:
            s = orig_session_cls()
            s.trust_env = False
            return s

        with (
            mock.patch.object(dep_3rdparty, "_AnonymousSession", side_effect=_no_env_session),
            _RawTCPStubServer([resp]) as srv,
            tempfile.TemporaryDirectory() as tmp,
        ):
            dest = Path(tmp) / "webview2.nupkg"
            ok = dep_3rdparty._download_to_file(f"{srv.base_url}/webview2.nupkg", dest)
            self.assertTrue(ok)
            self.assertEqual(dest.read_bytes(), payload)

    def test_explicit_token_not_overridden_by_netrc_and_stripped_on_cross_host_redirect(self) -> None:
        seen_auth: list[tuple[str, str | None]] = []

        class _Handler(http.server.BaseHTTPRequestHandler):
            def do_GET(self) -> None:
                seen_auth.append((self.path, self.headers.get("Authorization")))
                if self.path == "/same-host":
                    self.send_response(302)
                    self.send_header("Location", "/same-host-target")
                    self.send_header("Content-Length", "0")
                    self.end_headers()
                elif self.path == "/same-host-target":
                    body = b'{"ok": true}'
                    self.send_response(200)
                    self.send_header("Content-Type", "application/json")
                    self.send_header("Content-Length", str(len(body)))
                    self.end_headers()
                    self.wfile.write(body)
                elif self.path == "/cross-host":
                    self.send_response(302)
                    self.send_header(
                        "Location",
                        f"http://localhost:{self.server.server_address[1]}/cross-target",
                    )
                    self.send_header("Content-Length", "0")
                    self.end_headers()
                else:
                    body = b'{"redirected": true}'
                    self.send_response(200)
                    self.send_header("Content-Type", "application/json")
                    self.send_header("Content-Length", str(len(body)))
                    self.end_headers()
                    self.wfile.write(body)

            def log_message(self, format: str, *args: object) -> None:
                return

        server = http.server.ThreadingHTTPServer(("127.0.0.1", 0), _Handler)
        thread = threading.Thread(target=server.serve_forever, daemon=True)
        thread.start()
        try:
            port = server.server_address[1]
            with tempfile.TemporaryDirectory() as tmp:
                netrc_file = Path(tmp) / "netrc"
                netrc_file.write_text(
                    "machine 127.0.0.1\nlogin stale\npassword wrong\n",
                    encoding="utf-8",
                )
                env_session = setup_workspace._SetupHttpSession()
                env_session.trust_env = True
                old_session = setup_workspace._HTTP_SESSION
                setup_workspace._HTTP_SESSION = env_session
                try:
                    with mock.patch.dict(
                        os.environ,
                        {
                            "NETRC": str(netrc_file),
                            "NO_PROXY": "127.0.0.1,localhost",
                            "no_proxy": "127.0.0.1,localhost",
                        },
                    ):
                        data1 = setup_workspace._github_api_get(
                            f"http://127.0.0.1:{port}/same-host",
                            {"Authorization": "Bearer explicit-token"},
                        )
                        data2 = setup_workspace._github_api_get(
                            f"http://127.0.0.1:{port}/cross-host",
                            {"Authorization": "Bearer explicit-token"},
                        )
                finally:
                    env_session.close()
                    setup_workspace._HTTP_SESSION = old_session
        finally:
            server.shutdown()
            server.server_close()

        self.assertEqual(data1, {"ok": True})
        self.assertEqual(data2, {"redirected": True})
        self.assertEqual(
            seen_auth,
            [
                ("/same-host", "Bearer explicit-token"),
                ("/same-host-target", "Bearer explicit-token"),
                ("/cross-host", "Bearer explicit-token"),
                ("/cross-target", None),
            ],
        )

    def test_download_file_and_dep_3rdparty_reject_unfollowed_3xx_without_location(self) -> None:
        bad_302 = b"HTTP/1.1 302 Found\r\nContent-Length: 0\r\nConnection: close\r\n\r\n"
        with _RawTCPStubServer([bad_302]) as srv, tempfile.TemporaryDirectory() as tmp:
            dest = Path(tmp) / "pkg.zip"
            dest.write_bytes(b"keep-existing")
            url_meta = Path(f"{dest}.url")
            url_meta.write_text(f"{srv.base_url}/pkg.zip", encoding="utf-8")
            ok = setup_workspace.download_file(f"{srv.base_url}/pkg.zip", dest, resume=True)
            self.assertFalse(ok)
            self.assertEqual(dest.read_bytes(), b"keep-existing")

        orig_session_cls = dep_3rdparty._AnonymousSession

        def _no_env_session() -> requests.Session:
            s = orig_session_cls()
            s.trust_env = False
            return s

        with (
            mock.patch.object(dep_3rdparty, "_AnonymousSession", side_effect=_no_env_session),
            _RawTCPStubServer([bad_302]) as srv,
            tempfile.TemporaryDirectory() as tmp,
        ):
            dest = Path(tmp) / "webview2.nupkg"
            ok = dep_3rdparty._download_to_file(f"{srv.base_url}/webview2.nupkg", dest)
            self.assertFalse(ok)
            self.assertFalse(dest.exists())

    def test_download_file_rejects_misaligned_206_content_range_and_restarts(self) -> None:
        fresh = b"0123456789"
        bad_206 = (
            f"HTTP/1.1 206 Partial Content\r\n"
            f"Content-Range: bytes 0-9/{len(fresh)}\r\n"
            f"Content-Length: {len(fresh)}\r\nConnection: close\r\n\r\n".encode()
            + fresh
        )
        good_200 = (
            f"HTTP/1.1 200 OK\r\nContent-Length: {len(fresh)}\r\nConnection: close\r\n\r\n".encode()
            + fresh
        )
        with _RawTCPStubServer([bad_206, good_200]) as srv, tempfile.TemporaryDirectory() as tmp:
            url = f"{srv.base_url}/pkg.zip"
            dest = Path(tmp) / "pkg.zip"
            dest.write_bytes(b"01234")
            Path(f"{dest}.url").write_text(url, encoding="utf-8")
            ok = setup_workspace.download_file(url, dest, resume=True)
            self.assertTrue(ok)
            self.assertEqual(dest.read_bytes(), fresh)
            self.assertEqual(len(srv.received_requests), 2)
            self.assertNotIn("range:", srv.received_requests[1].decode("latin-1").lower())

    def test_download_file_does_not_overwrite_url_meta_when_open_fails(self) -> None:
        payload = b"new-payload"
        resp = (
            f"HTTP/1.1 200 OK\r\nContent-Length: {len(payload)}\r\nConnection: close\r\n\r\n".encode()
            + payload
        )
        with _RawTCPStubServer([resp]) as srv, tempfile.TemporaryDirectory() as tmp:
            dest = Path(tmp) / "pkg.zip"
            dest.write_bytes(b"locked-old-bytes")
            url_meta = Path(f"{dest}.url")
            url_meta.write_text("https://example.invalid/old.zip", encoding="utf-8")

            def _locked_cleanup(path: Path) -> None:
                # 模拟旧文件被锁定导致清理失败，旧文件和 .url 都未被删除
                _ = path

            with (
                mock.patch.object(setup_workspace, "cleanup_cache_file", side_effect=_locked_cleanup),
                mock.patch("builtins.open", side_effect=PermissionError("file locked")),
            ):
                ok = setup_workspace.download_file(f"{srv.base_url}/new.zip", dest, resume=True)

            self.assertFalse(ok)
            self.assertEqual(dest.read_bytes(), b"locked-old-bytes")
            self.assertEqual(url_meta.read_text(encoding="utf-8"), "https://example.invalid/old.zip")

    def test_ci_artifact_storage_download_never_sends_netrc_credentials(self) -> None:
        artifact_bytes = b"PK\x03\x04anonymous-blob"
        seen_auth: dict[str, str | None] = {}

        class _Handler(http.server.BaseHTTPRequestHandler):
            def do_GET(self) -> None:
                seen_auth[self.path] = self.headers.get("Authorization")
                if self.path == "/api/artifact":
                    self.send_response(302)
                    self.send_header("Location", "/blob/signed")
                    self.send_header("Content-Length", "0")
                    self.end_headers()
                elif self.path == "/blob/signed":
                    self.send_response(302)
                    self.send_header("Location", "/blob/final")
                    self.send_header("Content-Length", "0")
                    self.end_headers()
                else:
                    self.send_response(200)
                    self.send_header("Content-Length", str(len(artifact_bytes)))
                    self.end_headers()
                    self.wfile.write(artifact_bytes)

            def log_message(self, format: str, *args: object) -> None:
                return

        server = http.server.ThreadingHTTPServer(("127.0.0.1", 0), _Handler)
        thread = threading.Thread(target=server.serve_forever, daemon=True)
        thread.start()
        try:
            port = server.server_address[1]
            with tempfile.TemporaryDirectory() as tmp:
                netrc_file = Path(tmp) / "netrc"
                netrc_file.write_text(
                    "default login leaked password secret\n",
                    encoding="utf-8",
                )
                env_session = setup_workspace._SetupHttpSession()
                env_session.trust_env = True
                old_session = setup_workspace._HTTP_SESSION
                setup_workspace._HTTP_SESSION = env_session
                try:
                    with mock.patch.dict(
                        os.environ,
                        {
                            "NETRC": str(netrc_file),
                            "NO_PROXY": "127.0.0.1,localhost",
                            "no_proxy": "127.0.0.1,localhost",
                        },
                    ):
                        dest = Path(tmp) / "artifact.zip"
                        ok = setup_workspace._download_ci_artifact(
                            f"http://127.0.0.1:{port}/api/artifact",
                            {"Authorization": "Bearer gh-token"},
                            dest,
                        )
                        self.assertTrue(ok)
                        self.assertEqual(dest.read_bytes(), artifact_bytes)
                finally:
                    env_session.close()
                    setup_workspace._HTTP_SESSION = old_session
        finally:
            server.shutdown()
            server.server_close()

        self.assertEqual(seen_auth["/api/artifact"], "Bearer gh-token")
        self.assertIsNone(seen_auth["/blob/signed"])
        self.assertIsNone(seen_auth["/blob/final"])

    def test_download_file_drops_partial_and_restarts_when_content_encoded_stream_breaks(self) -> None:
        raw_payload = b"hello-compressed-world!" * 1200
        gz_payload = gzip.compress(raw_payload)
        # 截取 80 字节前缀使其解压输出超过 8192 字节，确保断流前目标文件已实际写入非空解码数据；
        # 随后中断触发清理，第二次请求不得携带 Range 头。
        resp1 = (
            f"HTTP/1.1 200 OK\r\nContent-Encoding: gzip\r\n"
            f"Content-Length: {len(gz_payload) + 500}\r\nConnection: close\r\n\r\n".encode()
            + gz_payload[:80]
        )
        resp2 = (
            f"HTTP/1.1 200 OK\r\nContent-Length: {len(raw_payload)}\r\nConnection: close\r\n\r\n".encode()
            + raw_payload
        )
        observed_sizes_before_cleanup: list[int] = []
        orig_cleanup = setup_workspace.cleanup_cache_file

        def _spy_cleanup(path: Path) -> None:
            if path.exists():
                observed_sizes_before_cleanup.append(path.stat().st_size)
            orig_cleanup(path)

        with (
            mock.patch.object(setup_workspace, "cleanup_cache_file", side_effect=_spy_cleanup),
            _RawTCPStubServer([resp1, resp2]) as srv,
            tempfile.TemporaryDirectory() as tmp,
        ):
            dest = Path(tmp) / "pkg.zip"
            ok = setup_workspace.download_file(f"{srv.base_url}/pkg.zip", dest, resume=True)
            self.assertTrue(ok)
            self.assertEqual(dest.read_bytes(), raw_payload)
            self.assertEqual(len(srv.received_requests), 2)
            self.assertNotIn("range:", srv.received_requests[1].decode("latin-1").lower())
            self.assertTrue(any(size > 0 for size in observed_sizes_before_cleanup))

    def test_download_file_invalidates_old_url_meta_before_writing_content_encoded_stream(self) -> None:
        raw_payload = b"encoded-resource-B!" * 1200
        gz_payload = gzip.compress(raw_payload)
        resp_broken = (
            f"HTTP/1.1 200 OK\r\nContent-Encoding: gzip\r\n"
            f"Content-Length: {len(gz_payload) + 500}\r\nConnection: close\r\n\r\n".encode()
            + gz_payload[:80]
        )
        with _RawTCPStubServer([resp_broken] * setup_workspace.HTTP_RETRY_ATTEMPTS) as srv, tempfile.TemporaryDirectory() as tmp:
            dest = Path(tmp) / "pkg.zip"
            dest.write_bytes(b"old-resource-A")
            url_meta = Path(f"{dest}.url")
            url_meta.write_text("https://example.invalid/resource-A.zip", encoding="utf-8")

            # 模拟目录只读（无法 unlink，但可覆盖写文件与 .url）
            with mock.patch.object(setup_workspace, "cleanup_cache_file", return_value=None):
                ok = setup_workspace.download_file(f"{srv.base_url}/resource-B.zip", dest, resume=True)

            self.assertFalse(ok)
            self.assertEqual(url_meta.read_text(encoding="utf-8"), "")

    def test_download_file_handles_corrupt_non_utf8_url_meta_without_crashing(self) -> None:
        payload = b"clean-payload"
        resp = (
            f"HTTP/1.1 200 OK\r\nContent-Length: {len(payload)}\r\nConnection: close\r\n\r\n".encode()
            + payload
        )
        with _RawTCPStubServer([resp]) as srv, tempfile.TemporaryDirectory() as tmp:
            dest = Path(tmp) / "pkg.zip"
            dest.write_bytes(b"stale")
            url_meta = Path(f"{dest}.url")
            url_meta.write_bytes(b"\xff\xfe\x00invalid-utf8")
            ok = setup_workspace.download_file(f"{srv.base_url}/pkg.zip", dest, resume=True)
            self.assertTrue(ok)
            self.assertEqual(dest.read_bytes(), payload)
            self.assertEqual(url_meta.read_text(encoding="utf-8"), f"{srv.base_url}/pkg.zip")

    def test_download_file_preserves_existing_file_on_pre_open_retryable_error(self) -> None:
        with (
            mock.patch.object(
                setup_workspace._HTTP_SESSION,
                "get",
                side_effect=requests.exceptions.ConnectionError("connect refused"),
            ),
            tempfile.TemporaryDirectory() as tmp,
        ):
            dest = Path(tmp) / "artifact.zip"
            dest.write_bytes(b"already-downloaded")
            ok = setup_workspace.download_file("https://example.invalid/artifact.zip", dest, resume=False)
            self.assertFalse(ok)
            self.assertEqual(dest.read_bytes(), b"already-downloaded")

    def test_download_file_forces_full_download_when_cleanup_fails_after_416_206_or_encoded_break(
        self,
    ) -> None:
        raw_payload = b"hello-compressed-world!" * 1200
        gz_payload = gzip.compress(raw_payload)
        resp_encoded_broken = (
            f"HTTP/1.1 200 OK\r\nContent-Encoding: gzip\r\n"
            f"Content-Length: {len(gz_payload) + 500}\r\nConnection: close\r\n\r\n".encode()
            + gz_payload[:80]
        )
        resp_full = (
            f"HTTP/1.1 200 OK\r\nContent-Length: {len(raw_payload)}\r\nConnection: close\r\n\r\n".encode()
            + raw_payload
        )
        with (
            mock.patch.object(setup_workspace, "cleanup_cache_file", return_value=None),
            _RawTCPStubServer([resp_encoded_broken, resp_full]) as srv,
            tempfile.TemporaryDirectory() as tmp,
        ):
            dest = Path(tmp) / "pkg.zip"
            ok = setup_workspace.download_file(f"{srv.base_url}/pkg.zip", dest, resume=True)
            self.assertTrue(ok)
            self.assertEqual(dest.read_bytes(), raw_payload)
            self.assertEqual(len(srv.received_requests), 2)
            # 即使 cleanup_cache_file 无法删除残留文件，重试也必须发不带 Range 的完整请求
            self.assertNotIn("range:", srv.received_requests[1].decode("latin-1").lower())

        # 同理，416 长度不符且删除失败时也必须发不带 Range 的完整请求
        fresh = b"0123456789"
        resp_416 = (
            f"HTTP/1.1 416 Range Not Satisfiable\r\n"
            f"Content-Range: bytes */{len(fresh)}\r\nContent-Length: 0\r\nConnection: close\r\n\r\n"
        ).encode()
        resp_200 = (
            f"HTTP/1.1 200 OK\r\nContent-Length: {len(fresh)}\r\nConnection: close\r\n\r\n".encode()
            + fresh
        )
        with (
            mock.patch.object(setup_workspace, "cleanup_cache_file", return_value=None),
            _RawTCPStubServer([resp_416, resp_200]) as srv,
            tempfile.TemporaryDirectory() as tmp,
        ):
            url = f"{srv.base_url}/pkg.zip"
            dest = Path(tmp) / "pkg.zip"
            dest.write_bytes(b"X" * 20)
            Path(f"{dest}.url").write_text(url, encoding="utf-8")
            ok = setup_workspace.download_file(url, dest, resume=True)
            self.assertTrue(ok)
            self.assertEqual(dest.read_bytes(), fresh)
            self.assertNotIn("range:", srv.received_requests[1].decode("latin-1").lower())

    def test_dep_3rdparty_returns_false_even_if_cleanup_unlink_raises_oserror(self) -> None:
        truncated = (
            b"HTTP/1.1 200 OK\r\nContent-Length: 500\r\nConnection: close\r\n\r\n"
            + b"Z" * 100
        )
        orig_session_cls = dep_3rdparty._AnonymousSession

        def _no_env_session() -> requests.Session:
            s = orig_session_cls()
            s.trust_env = False
            return s

        with (
            mock.patch.object(dep_3rdparty, "_AnonymousSession", side_effect=_no_env_session),
            mock.patch.object(Path, "unlink", side_effect=PermissionError("locked")),
            _RawTCPStubServer([truncated] * dep_3rdparty.HTTP_RETRY_ATTEMPTS) as srv,
            tempfile.TemporaryDirectory() as tmp,
        ):
            dest = Path(tmp) / "webview2.nupkg"
            ok = dep_3rdparty._download_to_file(f"{srv.base_url}/webview2.nupkg", dest)
            self.assertFalse(ok)

    def test_install_cpp_algo_downloads_ci_artifact_to_exclusive_temp_path(self) -> None:
        download_paths: list[Path] = []

        def _fake_download(_url: str, _headers: dict[str, str], dest: Path) -> bool:
            download_paths.append(dest)
            return False

        with (
            tempfile.TemporaryDirectory() as tmp,
            mock.patch.object(setup_workspace, "_github_auth_headers", return_value={"Authorization": "Bearer t"}),
            mock.patch.object(
                setup_workspace,
                "_find_ci_artifact",
                return_value=("https://api.github.com/artifact/1", "abc1234", "sha256:deadbeef"),
            ),
            mock.patch.object(setup_workspace, "_download_ci_artifact", side_effect=_fake_download),
            mock.patch.object(setup_workspace, "get_latest_release_url", return_value=(None, None, None)),
        ):
            install_root = Path(tmp) / "install"
            setup_workspace.install_cpp_algo(install_root, skip_if_exist=False)
            setup_workspace.install_cpp_algo(install_root, skip_if_exist=False)

        self.assertEqual(len(download_paths), 2)
        self.assertNotEqual(download_paths[0], download_paths[1])
        self.assertNotEqual(download_paths[0].parent, setup_workspace.CACHE_DIR)
        self.assertNotEqual(download_paths[1].parent, setup_workspace.CACHE_DIR)

    def test_download_file_rejects_content_encoded_206_and_restarts_cleanly(self) -> None:
        raw_payload = b"0123456789"
        gz_chunk = gzip.compress(b"56789")
        bad_206 = (
            f"HTTP/1.1 206 Partial Content\r\nContent-Encoding: gzip\r\n"
            f"Content-Range: bytes 5-9/{len(raw_payload)}\r\n"
            f"Content-Length: {len(gz_chunk)}\r\nConnection: close\r\n\r\n".encode()
            + gz_chunk
        )
        good_200 = (
            f"HTTP/1.1 200 OK\r\nContent-Length: {len(raw_payload)}\r\nConnection: close\r\n\r\n".encode()
            + raw_payload
        )
        with _RawTCPStubServer([bad_206, good_200]) as srv, tempfile.TemporaryDirectory() as tmp:
            url = f"{srv.base_url}/pkg.zip"
            dest = Path(tmp) / "pkg.zip"
            dest.write_bytes(b"01234")
            Path(f"{dest}.url").write_text(url, encoding="utf-8")
            ok = setup_workspace.download_file(url, dest, resume=True)
            self.assertTrue(ok)
            self.assertEqual(dest.read_bytes(), raw_payload)
            self.assertEqual(len(srv.received_requests), 2)
            self.assertNotIn("range:", srv.received_requests[1].decode("latin-1").lower())

    def test_download_file_aborts_before_writing_body_when_url_meta_write_fails(self) -> None:
        payload = b"resource-B-bytes"
        resp = (
            f"HTTP/1.1 200 OK\r\nContent-Length: {len(payload)}\r\nConnection: close\r\n\r\n".encode()
            + payload
        )
        orig_write_text = Path.write_text

        def _fail_url_meta_write(self_path: Path, data: str, *args: object, **kwargs: object) -> int:
            if self_path.name.endswith(".url"):
                raise PermissionError("url meta is read-only")
            return orig_write_text(self_path, data, *args, **kwargs)  # type: ignore[arg-type]

        with _RawTCPStubServer([resp]) as srv, tempfile.TemporaryDirectory() as tmp:
            dest = Path(tmp) / "pkg.zip"
            dest.write_bytes(b"resource-A-bytes")
            url_meta = Path(f"{dest}.url")
            url_meta.write_text("https://example.invalid/resource-A.zip", encoding="utf-8")

            with (
                mock.patch.object(setup_workspace, "cleanup_cache_file", return_value=None),
                mock.patch.object(Path, "write_text", _fail_url_meta_write),
            ):
                ok = setup_workspace.download_file(f"{srv.base_url}/resource-B.zip", dest, resume=True)

            self.assertFalse(ok)
            self.assertEqual(dest.read_bytes(), b"")
            self.assertEqual(url_meta.read_text(encoding="utf-8"), "https://example.invalid/resource-A.zip")

    def test_install_cpp_algo_and_cloud_shell_ignore_temp_cleanup_errors(self) -> None:
        real_tmpdir = tempfile.TemporaryDirectory
        seen_ignore_flags: list[bool] = []

        def _spy_tmpdir(*args: object, **kwargs: object) -> tempfile.TemporaryDirectory[str]:
            seen_ignore_flags.append(bool(kwargs.get("ignore_cleanup_errors", False)))
            return real_tmpdir(*args, **kwargs)  # type: ignore[arg-type]

        with (
            tempfile.TemporaryDirectory() as tmp,
            mock.patch.object(setup_workspace.tempfile, "TemporaryDirectory", side_effect=_spy_tmpdir),
            mock.patch.object(setup_workspace, "_github_auth_headers", return_value={"Authorization": "Bearer t"}),
            mock.patch.object(
                setup_workspace,
                "_find_ci_artifact",
                return_value=("https://api.github.com/artifact/1", "abc1234", "sha256:deadbeef"),
            ),
            mock.patch.object(setup_workspace, "_download_ci_artifact", return_value=False),
            mock.patch.object(setup_workspace, "get_latest_release_url", return_value=(None, None, None)) as mock_release,
            mock.patch.object(setup_workspace, "OS_KEYWORD", "win"),
        ):
            install_root = Path(tmp) / "install"
            ok_cpp, _, _ = setup_workspace.install_cpp_algo(install_root, skip_if_exist=False)
            ok_shell, _, _ = setup_workspace.install_cloud_shell(install_root, skip_if_exist=False)

        self.assertFalse(ok_cpp)
        self.assertTrue(ok_shell)
        mock_release.assert_called_once()
        self.assertEqual(seen_ignore_flags, [True, True])

    def test_download_release_archive_claims_exclusive_copy_and_serializes_calls(self) -> None:
        payload = b"release-archive-bytes"
        active = 0
        max_active = 0
        state_lock = threading.Lock()
        first_entered = threading.Event()
        errors: list[Exception] = []
        claimed_paths: list[Path] = []

        def _fake_download(_url: str, dest: Path, resume: bool = False) -> bool:
            nonlocal active, max_active
            with state_lock:
                active += 1
                max_active = max(max_active, active)
            first_entered.set()
            try:
                threading.Event().wait(0.08)
                dest.write_bytes(payload)
                Path(str(dest) + ".url").write_text("https://example.invalid/rel.zip", encoding="utf-8")
                return True
            finally:
                with state_lock:
                    active -= 1

        with (
            tempfile.TemporaryDirectory() as tmp,
            mock.patch.object(setup_workspace, "CACHE_DIR", Path(tmp) / "cache"),
            mock.patch.object(setup_workspace, "download_file", side_effect=_fake_download),
        ):
            dest1 = Path(tmp) / "run1"
            dest2 = Path(tmp) / "run2"
            dest1.mkdir()
            dest2.mkdir()

            def _worker(dest_dir: Path) -> None:
                try:
                    path = setup_workspace._download_release_archive(
                        "https://example.invalid/rel.zip", "pkg.zip", dest_dir
                    )
                    if path is None:
                        errors.append(RuntimeError("expected claimed path"))
                        return
                    with state_lock:
                        claimed_paths.append(path)
                except Exception as exc:
                    errors.append(exc)

            t1 = threading.Thread(target=_worker, args=(dest1,))
            t2 = threading.Thread(target=_worker, args=(dest2,))
            t1.start()
            first_entered.wait(timeout=2)
            t2.start()
            t1.join(timeout=5)
            t2.join(timeout=5)

            self.assertEqual(errors, [])
            self.assertEqual(max_active, 1)
            self.assertEqual(len(claimed_paths), 2)
            self.assertNotEqual(claimed_paths[0], claimed_paths[1])
            for p in claimed_paths:
                self.assertEqual(p.read_bytes(), payload)
            self.assertFalse((Path(tmp) / "cache" / "pkg.zip").exists())
            self.assertFalse((Path(tmp) / "cache" / "pkg.zip.url").exists())

    def test_dep_3rdparty_download_webview2_uses_exclusive_temp_dir(self) -> None:
        seen_paths: list[Path] = []

        def _fake_download(_url: str, dest: Path) -> bool:
            seen_paths.append(dest)
            return False

        with (
            tempfile.TemporaryDirectory() as tmp,
            mock.patch.object(dep_3rdparty.platform, "system", return_value="Windows"),
            mock.patch.object(dep_3rdparty, "THIRDPARTY_DIR", Path(tmp) / "3rdparty"),
            mock.patch.object(dep_3rdparty, "WEBVIEW2_INSTALL_DIR", Path(tmp) / "3rdparty" / "webview2"),
            mock.patch.object(dep_3rdparty, "WEBVIEW2_HEADER_SENTINEL", Path(tmp) / "3rdparty" / "webview2" / "WebView2.h"),
            mock.patch.object(dep_3rdparty, "WEBVIEW2_VERSION_SENTINEL", Path(tmp) / "3rdparty" / "webview2" / ".ver"),
            mock.patch.object(dep_3rdparty, "_download_to_file", side_effect=_fake_download),
        ):
            self.assertFalse(dep_3rdparty.download_webview2(skip_if_exist=False))
            self.assertFalse(dep_3rdparty.download_webview2(skip_if_exist=False))

        self.assertEqual(len(seen_paths), 2)
        self.assertNotEqual(seen_paths[0], seen_paths[1])
        self.assertNotEqual(seen_paths[0].parent, Path(tmp) / "3rdparty")
        self.assertNotEqual(seen_paths[1].parent, Path(tmp) / "3rdparty")


if __name__ == "__main__":
    unittest.main()
