"""校验 PR 预合并结果或一次 push 实际引入的子模块指针变更。"""

import os
import re
import subprocess
import sys
import tempfile
from pathlib import Path


def git(*args: str, cwd: str | None = None) -> str:
    return subprocess.check_output(["git", *args], cwd=cwd).decode("utf-8", errors="replace")


def gitlinks(ref: str) -> dict[str, str]:
    # 只读提交树，既不依赖工作区中是否检出了子模块，也不受 .gitmodules 的 ignore 设置影响。
    links = {}
    for entry in git("ls-tree", "-rz", ref).split("\0"):
        if entry.startswith("160000 "):
            meta, path = entry.split("\t", 1)
            links[path] = meta.split()[2]
    return links


def modules(ref: str) -> dict[str, dict[str, str]]:
    # 删除最后一个子模块时，.gitmodules 可能已一并删除，也可能仍有残留配置。
    if not git("ls-tree", ref, "--", ".gitmodules"):
        return {}

    # 子模块名称不一定是路径。用 Git 自己的解析器处理引号、空格和包含点号的名称。
    sections = {}
    for entry in git("config", "--null", "--blob", f"{ref}:.gitmodules", "--list").split("\0"):
        key, _, value = entry.partition("\n")
        section, _, field = key.rpartition(".")
        if section.startswith("submodule.") and field in {"path", "url", "branch"}:
            config = sections.setdefault(section, {})
            if field in config:
                raise ValueError(f".gitmodules 中的 {key} 重复")
            config[field] = value
    result = {}
    for section, config in sections.items():
        path = config.get("path")
        if not path or path in result or not config.get("url"):
            raise ValueError(f".gitmodules 的 {section} 缺少路径或 URL，或路径重复")
        result[path] = config
    return result


def default_branch(url: str) -> str:
    for line in git("ls-remote", "--symref", url, "HEAD").splitlines():
        if line.startswith("ref: refs/heads/") and line.endswith("\tHEAD"):
            return line.removeprefix("ref: refs/heads/").removesuffix("\tHEAD")
    raise ValueError("无法确定上游默认分支，请在 .gitmodules 中指定 branch")


def check_pointer(old: str | None, new: str, before: dict[str, str], after: dict[str, str]) -> str:
    if not after or (old and not before):
        raise ValueError("缺少对应的 .gitmodules 配置")
    url = after["url"]
    if old and before["url"] != url:
        raise ValueError("请将上游 URL 迁移与指针更新分开审核")
    if not re.fullmatch(r"https://github\.com/[\w.-]+/[\w.-]+", url, re.ASCII):
        raise ValueError("仅允许 GitHub HTTPS 仓库地址")

    # 首次把默认分支显式写入配置不算切换分支，仍需检查是否回退。
    branch = after.get("branch") or default_branch(url)
    if branch == ".":
        raise ValueError("暂不支持 branch = .，请在 .gitmodules 中明确指定上游分支名")
    previous = branch
    if old and before.get("branch") != after.get("branch"):
        previous = before.get("branch") or default_branch(url)
    ref = f"refs/heads/{branch}"
    git("check-ref-format", ref)
    with tempfile.TemporaryDirectory() as repo:
        # 完整提交图用于判断祖先关系；不下载测试截图、模型等文件，也不检出上游代码。
        git("init", "--bare", "--quiet", cwd=repo)
        try:
            git("fetch", "--quiet", "--no-tags", "--filter=tree:0", url, ref, cwd=repo)
        except subprocess.CalledProcessError as exc:
            raise ValueError(f"无法获取 {url} 的 {branch} 分支，请核对 .gitmodules 或重试") from exc
        history = set(git("rev-list", "FETCH_HEAD", cwd=repo).splitlines())
        if new not in history:
            raise ValueError(f"新指针不属于 {branch}，请先合入上游跟踪分支并更新指针")
        if previous != branch:
            return f"跟踪分支由 {previous} 切换至 {branch}，仅检查新指针归属"
        if old and old not in history:
            # 兼容上游切换默认分支及修复原本就指向开发分支的指针。
            return f"旧指针不在 {branch} 历史中，已确认新指针归属"
        if old:
            ancestor = subprocess.run(["git", "merge-base", "--is-ancestor", old, new], cwd=repo)
            if ancestor.returncode == 1:
                raise ValueError(f"{branch} 上发生回退或分叉，请使用当前指针的后代提交")
            ancestor.check_returncode()
    return f"已通过 {branch} 分支检查"


def report(message: str, *, error: bool = False) -> None:
    message = " ".join(message.splitlines())
    print(("::error::" if error else "") + message.replace("%", "%25"))
    if summary := os.getenv("GITHUB_STEP_SUMMARY"):
        with Path(summary).open("a", encoding="utf-8") as output:
            print(f"- {'失败' if error else '通过'}：{message}", file=output)


def check(base: str, head: str, title: str | None) -> bool:
    old, new = gitlinks(base), gitlinks(head)
    changed = sorted(path for path in old.keys() | new.keys() if old.get(path) != new.get(path))
    if not changed:
        report("没有子模块指针变更")
        return True

    # push 保持原有语义：一批提交中至少有一个标题注明子模块变更。
    titles = title if title is not None else git("log", "--format=%s", f"{base}..{head}")
    if not re.search("submodule|子模块", titles, re.IGNORECASE):
        report("PR 标题或推送的提交标题须包含 submodule 或 子模块", error=True)
        return False

    before, after = modules(base), modules(head)
    passed = True
    for path in changed:
        config = after.get(path, {})
        label = f"`{path}`：{old.get(path, '-')[:12]} → {new.get(path, '-')[:12]}"
        try:
            if path not in new:
                if path in after:
                    raise ValueError("删除子模块时请同步删除 .gitmodules 中的配置")
                report(f"{label}，已删除子模块")
                continue
            result = check_pointer(old.get(path), new[path], before.get(path, {}), config)
            report(f"{label}，{result}")
        except (ValueError, subprocess.CalledProcessError) as exc:
            # 配置校验可能早于分支解析失败，不为生成错误提示额外查询上游。
            target = config.get("branch") or ("上游默认分支" if config else "未配置")
            report(f"{label}，目标分支：{target}，{exc}", error=True)
            passed = False
    return passed


if __name__ == "__main__":
    title = os.environ["PR_TITLE"] if os.environ["GITHUB_EVENT_NAME"] == "pull_request" else None
    try:
        sys.exit(0 if check(os.environ["BASE_SHA"], "HEAD", title) else 1)
    except (ValueError, subprocess.CalledProcessError) as exc:
        report(str(exc), error=True)
        sys.exit(1)
