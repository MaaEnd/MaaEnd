import http.client
import unittest
import urllib.error
from unittest import mock

from tools import cleanup_caches


def _cache(
    cache_id: int,
    ref: str,
    key: str,
    *,
    size_gb: float = 0.1,
    last_accessed_at: str = "2026-01-01T00:00:00Z",
    created_at: str = "2026-01-01T00:00:00Z",
) -> dict:
    return {
        "id": cache_id,
        "ref": ref,
        "key": key,
        "size_in_bytes": int(size_gb * 1024**3),
        "last_accessed_at": last_accessed_at,
        "created_at": created_at,
    }


class CleanupCachesTest(unittest.TestCase):
    def test_ref_filter_preserves_rule0_v2_maadeps_dedup(self) -> None:
        caches = [
            _cache(1, "refs/heads/v2", "maadeps-win-x64-abc123", size_gb=1.0),
            _cache(2, "refs/pull/42/merge", "maadeps-win-x64-abc123", size_gb=1.0),
            _cache(3, "refs/pull/99/merge", "maadeps-win-x64-abc123", size_gb=1.0),
        ]
        with mock.patch.object(cleanup_caches, "pr_state", return_value="open"):
            to_delete, protected = cleanup_caches.plan(
                caches,
                keep=2,
                access_window_s=600,
                watermark_gb=8.0,
                target_gb=7.0,
                ref_filter="refs/pull/42/merge",
            )

        self.assertEqual([c["id"] for c in to_delete], [2])
        self.assertEqual(protected, [])

    def test_ref_filter_uses_global_size_for_watermark_and_only_deletes_filtered_ref(self) -> None:
        caches = [
            _cache(1, "refs/heads/v2", "maadeps-win-x64-abc123", size_gb=5.0),
            _cache(2, "refs/heads/other", "ccache-v4-win-x64-old", size_gb=3.5),
            _cache(3, "refs/pull/42/merge", "ccache-v4-win-x64-pr", size_gb=0.5),
        ]
        with mock.patch.object(cleanup_caches, "pr_state", return_value="open"):
            to_delete, _ = cleanup_caches.plan(
                caches,
                keep=2,
                access_window_s=600,
                watermark_gb=8.0,
                target_gb=7.0,
                ref_filter="refs/pull/42/merge",
            )

        self.assertEqual([c["id"] for c in to_delete], [3])
        self.assertIn("watermark", to_delete[0]["_reason"])

    def test_delete_cache_catches_transient_network_errors(self) -> None:
        for exc in (
            urllib.error.URLError("dns error"),
            TimeoutError("timed out"),
            http.client.IncompleteRead(b"partial"),
        ):
            with (
                self.subTest(exc=type(exc).__name__),
                mock.patch.object(cleanup_caches.urllib.request, "urlopen", side_effect=exc),
            ):
                self.assertFalse(cleanup_caches.delete_cache(123))


if __name__ == "__main__":
    unittest.main()
