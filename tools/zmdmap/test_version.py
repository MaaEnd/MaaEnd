import unittest

from tools.zmdmap.utils.version import version_order


class VersionOrderTest(unittest.TestCase):
    def test_complete_version_ranks_above_build_only_version(self) -> None:
        self.assertGreater(
            version_order("1.6.4+11262943-8"),
            version_order("11010254-4"),
        )
        self.assertGreater(
            version_order("1.6.4+11262943-8"),
            version_order("99999999-9"),
        )

    def test_client_only_version_ranks_above_build_only_and_older_complete(self) -> None:
        self.assertGreater(version_order("1.7.0"), version_order("1.6.3+11095949-5"))
        self.assertGreater(version_order("1.6.3+11095949-5"), version_order("1.6.3"))
        self.assertGreater(version_order("1.6.3"), version_order("11010254-4"))

    def test_build_only_versions_compare_by_build_number(self) -> None:
        self.assertGreater(version_order("11262943-8"), version_order("11010254-4"))
        self.assertGreater(version_order("11010254-10"), version_order("11010254-4"))

    def test_same_client_compares_by_build_and_empty_head_handled(self) -> None:
        self.assertGreater(
            version_order("1.6.4+11262943-8"),
            version_order("1.6.4+11010254-4"),
        )
        self.assertEqual(version_order("+11010254-4"), version_order("11010254-4"))
        self.assertGreater(version_order("11010254-4"), version_order(""))


if __name__ == "__main__":
    unittest.main()
