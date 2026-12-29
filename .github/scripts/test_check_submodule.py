"""在临时 Git 仓库中验证子模块检查，不修改当前仓库，也不访问网络。"""

import os
import subprocess
import tempfile
import unittest
from contextlib import chdir
from pathlib import Path
from unittest.mock import patch

import check_submodule as checker

URL = "https://github.com/example/models.git"


def git(*args: str, data: str = "") -> str:
    return subprocess.check_output(["git", *args], input=data.encode()).decode().strip()


class SubmoduleTest(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        repo = cls.enterClassContext(tempfile.TemporaryDirectory())
        cls.enterClassContext(chdir(repo))
        # 把测试用的 HTTPS 地址映射到临时裸仓库；即使映射失效也禁止联网。
        cls.enterClassContext(
            patch.dict(
                os.environ,
                GIT_ALLOW_PROTOCOL="file",
                GIT_CONFIG_COUNT="1",
                GIT_CONFIG_KEY_0=f"url.{Path(repo).as_uri()}.insteadOf",
                GIT_CONFIG_VALUE_0=URL,
                GIT_AUTHOR_NAME="Test",
                GIT_AUTHOR_EMAIL="test@example.org",
                GIT_COMMITTER_NAME="Test",
                GIT_COMMITTER_EMAIL="test@example.org",
            )
        )
        git("init", "--bare", "-q", "-b", "main")
        git("config", "--file", str(Path(repo) / "config"), "uploadpack.allowFilter", "true")
        tree = git("mktree")
        cls.a = git("commit-tree", tree, "-m", "A")
        cls.b = git("commit-tree", tree, "-p", cls.a, "-m", "B")
        cls.c = git("commit-tree", tree, "-p", cls.b, "-m", "C")
        cls.side = git("commit-tree", tree, "-p", cls.b, "-m", "side")
        git("update-ref", "refs/heads/main", cls.c)
        git("update-ref", "refs/heads/stable", cls.side)

    def snapshot(self, sha, branch="main", *, other=None, url=URL):
        config = f'[submodule "test.models"]\npath = model files\nurl = {url}\n'
        links = f"160000 commit {sha}\tmodel files\n" if sha else ""
        if branch:
            config += f"branch = {branch}\n"
        if other:
            config += f'[submodule "testset"]\npath = testset\nurl = {URL}\nbranch = main\n'
            links += f"160000 commit {other}\ttestset\n"
        blob = git("hash-object", "-w", "--stdin", data=config)
        return git("mktree", data=f"100644 blob {blob}\t.gitmodules\n{links}")

    def validate(self, base, head, title="chore: 更新子模块"):
        with patch.object(checker, "report"):
            return checker.check(base, head, title)

    def test_no_change_needs_no_keyword_or_upstream(self):
        tree = self.snapshot(self.a)
        with patch.object(checker, "check_pointer") as check:
            self.assertTrue(self.validate(tree, tree, "docs: update"))
            check.assert_not_called()

    def test_title_required(self):
        self.assertFalse(self.validate(self.snapshot(self.a), self.snapshot(self.b), "chore: update"))

    def test_delete_last_submodule_requires_config_cleanup(self):
        base = self.snapshot(self.a)
        self.assertTrue(self.validate(base, git("mktree")))
        self.assertFalse(self.validate(base, self.snapshot(None)))

    def test_url_error_reports_target_without_querying_upstream(self):
        base = self.snapshot(self.a)
        for branch, target in [("stable", "stable"), (None, "上游默认分支")]:
            head = self.snapshot(self.b, branch, url="https://github.com/example/fork")
            with (
                self.subTest(branch=branch),
                patch.object(checker, "report") as report,
                patch.object(checker, "default_branch") as resolve,
            ):
                self.assertFalse(checker.check(base, head, "chore: 更新子模块"))
                resolve.assert_not_called()
                for detail in ("model files", target, self.a[:12], self.b[:12], "URL"):
                    self.assertIn(detail, report.call_args.args[0])

    def test_missing_config_reports_unknown_branch(self):
        head = git("mktree", data=f"160000 commit {self.b}\tmodel files\n")
        with patch.object(checker, "report") as report:
            self.assertFalse(checker.check(self.snapshot(self.a), head, "chore: 更新子模块"))
            self.assertIn("未配置", report.call_args.args[0])
            self.assertIn("缺少对应的 .gitmodules 配置", report.call_args.args[0])

    def test_dot_branch_requires_explicit_name(self):
        with self.assertRaisesRegex(ValueError, r"不支持 branch = \."):
            checker.check_pointer(self.a, self.b, {"url": URL, "branch": "main"}, {"url": URL, "branch": "."})

    def test_historical_forward_update(self):
        self.assertTrue(self.validate(self.snapshot(self.a), self.snapshot(self.b), "chore: bump Submodule"))

    def test_rollback(self):
        self.assertFalse(self.validate(self.snapshot(self.c), self.snapshot(self.b)))

    def test_pinning_the_same_default_is_not_a_switch(self):
        self.assertFalse(self.validate(self.snapshot(self.c, None), self.snapshot(self.a)))

    def test_reject_side_branch_and_allow_repair(self):
        self.assertFalse(self.validate(self.snapshot(self.b), self.snapshot(self.side)))
        self.assertTrue(self.validate(self.snapshot(self.side), self.snapshot(self.b)))

    def test_switch_only_checks_new_branch_membership(self):
        self.assertTrue(self.validate(self.snapshot(self.b), self.snapshot(self.side, "stable")))
        # A、B 同时属于两条分支，切换至 stable 时允许选择它的历史提交 A。
        self.assertTrue(self.validate(self.snapshot(self.b), self.snapshot(self.a, "stable")))
        self.assertFalse(self.validate(self.snapshot(self.b), self.snapshot(self.c, "stable")))

    def test_default_branch_fallback(self):
        self.assertTrue(self.validate(self.snapshot(self.side, None), self.snapshot(self.b, None)))

    def test_unavailable_branch_fails_closed(self):
        base, head = self.snapshot(self.a), self.snapshot(self.b, "missing")
        with patch.object(checker, "report") as report:
            self.assertFalse(checker.check(base, head, "chore: 更新子模块"))
            self.assertIn("无法获取", report.call_args.args[0])

    def test_one_invalid_pointer_fails_the_entire_check(self):
        base = self.snapshot(self.b, other=self.a)
        self.assertFalse(self.validate(base, self.snapshot(self.a, other=self.c)))

    def test_push_uses_all_commit_titles(self):
        base = git("commit-tree", self.snapshot(self.a), "-m", "base")
        first = git("commit-tree", self.snapshot(self.b), "-p", base, "-m", "chore: update submodule")
        last = git("commit-tree", self.snapshot(self.c), "-p", first, "-m", "chore: update")
        self.assertTrue(self.validate(base, last, None))
        self.assertFalse(self.validate(first, last, None))

    def test_url_change_cannot_redefine_upstream(self):
        with self.assertRaisesRegex(ValueError, "URL"):
            checker.check_pointer(self.a, self.b, {"url": URL}, {"url": "https://github.com/example/fork"})
