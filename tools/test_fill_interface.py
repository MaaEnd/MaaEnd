import sys
import tempfile
import types
import unittest
from pathlib import Path
from typing import Self
from unittest import mock

from tools import fill_interface


def _make_fake_maa(
    *,
    succeeded: bool = True,
    resource_hash: str | None = "deadbeef",
) -> dict[str, types.ModuleType]:
    class _Status:
        def __init__(self, ok: bool) -> None:
            self.succeeded = ok

    class _Job:
        def __init__(self, ok: bool) -> None:
            self.status = _Status(ok)

        def wait(self) -> Self:
            return self

    class _Resource:
        def __init__(self) -> None:
            self.loaded: list[str] = []
            self.hash = resource_hash

        def post_bundle(self, path: str) -> _Job:
            self.loaded.append(path)
            return _Job(succeeded)

    class _Library:
        @staticmethod
        def open(path: Path) -> None:
            return None

    maa_mod = types.ModuleType("maa")
    lib_mod = types.ModuleType("maa.library")
    res_mod = types.ModuleType("maa.resource")
    lib_mod.Library = _Library  # type: ignore[attr-defined]
    res_mod.Resource = _Resource  # type: ignore[attr-defined]
    return {"maa": maa_mod, "maa.library": lib_mod, "maa.resource": res_mod}


class FillInterfaceTest(unittest.TestCase):
    def test_exits_when_post_bundle_fails(self) -> None:
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            (root / "resource").mkdir()
            data = {"resource": [{"name": "CN", "path": ["./resource"]}]}
            with (
                mock.patch.dict(sys.modules, _make_fake_maa(succeeded=False)),
                self.assertRaises(SystemExit) as ctx,
            ):
                fill_interface.compute_resource_hashes(data, root, None)

        self.assertEqual(ctx.exception.code, 1)
        self.assertNotIn("hash", data["resource"][0])

    def test_exits_when_resource_hash_is_empty(self) -> None:
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            (root / "resource").mkdir()
            data = {"resource": [{"name": "CN", "path": ["./resource"]}]}
            with (
                mock.patch.dict(sys.modules, _make_fake_maa(succeeded=True, resource_hash="")),
                self.assertRaises(SystemExit) as ctx,
            ):
                fill_interface.compute_resource_hashes(data, root, None)

        self.assertEqual(ctx.exception.code, 1)
        self.assertNotIn("hash", data["resource"][0])

    def test_writes_hash_when_bundle_succeeds(self) -> None:
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            (root / "resource").mkdir()
            data = {"resource": [{"name": "CN", "path": ["./resource"]}]}
            with mock.patch.dict(sys.modules, _make_fake_maa(succeeded=True, resource_hash="abc123")):
                fill_interface.compute_resource_hashes(data, root, None)

        self.assertEqual(data["resource"][0]["hash"], "abc123")


if __name__ == "__main__":
    unittest.main()
