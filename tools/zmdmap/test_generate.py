import tempfile
import unittest
from pathlib import Path
from unittest import mock

from click.testing import CliRunner

from tools.zmdmap import generate
from tools.zmdmap.utils.workspace import RepoOutcome


class GenerateSyncOrderTest(unittest.TestCase):
    def test_sync_runs_before_version_detection(self) -> None:
        events: list[str] = []
        state = {"synced": False}

        def fake_sync(workspace: Path, *, dry_run: bool = False) -> tuple[list[RepoOutcome], bool]:
            events.append("sync")
            state["synced"] = True
            return [RepoOutcome("BeyondTableCfg", "updated", "abc -> def")], False

        def fake_data_version(workspace: Path) -> str | None:
            events.append("version")
            return "1.6.5+11300000-1" if state["synced"] else "1.6.4+11262943-8"

        recorded_versions: list[str] = []

        def fake_generate_datasets(
            datasets: object,
            services: object,
            out_dir: Path,
            *,
            version: str,
            force: bool = False,
        ) -> int:
            recorded_versions.append(version)
            return 0

        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            table_cfg = root / "TableCfg"
            table_cfg.mkdir()
            out_dir = root / "out"
            data_dir = root / "data"

            with (
                mock.patch.object(generate, "sync_workspace", side_effect=fake_sync),
                mock.patch.object(generate, "data_version", side_effect=fake_data_version),
                mock.patch.object(generate, "preflight", return_value=[]),
                mock.patch.object(generate, "generate_datasets", side_effect=fake_generate_datasets),
                mock.patch.object(generate, "write_manifest", return_value=None) as mock_manifest,
            ):
                runner = CliRunner()
                result = runner.invoke(
                    generate.generate_command,
                    [
                        "--workspace",
                        str(root),
                        "--table-cfg-dir",
                        str(table_cfg),
                        "--out-dir",
                        str(out_dir),
                        "--data-dir",
                        str(data_dir),
                        "--only",
                        "stock_staple",
                        "--raw-only",
                        "--sync",
                    ],
                )

        self.assertEqual(result.exit_code, 0, msg=result.output)
        self.assertEqual(events, ["sync", "version"])
        self.assertEqual(recorded_versions, ["1.6.5+11300000-1"])
        mock_manifest.assert_called_once()
        self.assertEqual(mock_manifest.call_args.args[2], "1.6.5+11300000-1")

    def test_sync_allows_recovering_from_missing_pre_sync_version(self) -> None:
        state = {"synced": False}

        def fake_sync(workspace: Path, *, dry_run: bool = False) -> tuple[list[RepoOutcome], bool]:
            state["synced"] = True
            return [RepoOutcome("BeyondTableCfg", "updated", "init")], False

        def fake_data_version(workspace: Path) -> str | None:
            return "1.6.5+11300000-1" if state["synced"] else None

        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            table_cfg = root / "TableCfg"
            table_cfg.mkdir()

            with (
                mock.patch.object(generate, "sync_workspace", side_effect=fake_sync),
                mock.patch.object(generate, "data_version", side_effect=fake_data_version),
                mock.patch.object(generate, "repo_data_version", return_value=None),
                mock.patch.object(generate, "data_version_from_path", return_value=None),
                mock.patch.object(generate, "preflight", return_value=[]),
            ):
                runner = CliRunner()
                result = runner.invoke(
                    generate.generate_command,
                    [
                        "--workspace",
                        str(root),
                        "--table-cfg-dir",
                        str(table_cfg),
                        "--only",
                        "stock_staple",
                        "--raw-only",
                        "--sync",
                        "--dry-run",
                    ],
                )

        self.assertEqual(result.exit_code, 0, msg=result.output)
        self.assertIn("1.6.5+11300000-1", result.output)


if __name__ == "__main__":
    unittest.main()
