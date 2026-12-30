import argparse
import contextlib
import hashlib
import http.client
import json
import os
import platform
import shutil
import subprocess
import sys
import tempfile
import time
import traceback
import zipfile
import zlib
from dataclasses import dataclass
from functools import cache
from pathlib import Path
from typing import Any
from urllib.parse import quote, urlencode, urljoin

import requests
import urllib3.exceptions

from . import dep_3rdparty
from .cli_support import Console, init_localization
from .path_utils import is_directory_link, remove_directory_or_link

PROJECT_BASE: Path = Path(__file__).resolve().parents[2]
MFW_REPO: str = "MaaXYZ/MaaFramework"
MXU_REPO: str = "MistEO/MXU"
MAAEND_REPO: str = "MaaEnd/MaaEnd"
MAIN_BRANCH: str = "v2"


def create_directory_link(src: Path, dst: Path) -> bool:
    """
    在指定位置创建一个指定目录的链接
    - Windows：Junction
    - Unix/macOS：symlink
    """
    if dst.exists() or dst.is_symlink():
        remove_directory_or_link(dst)

    dst.parent.mkdir(parents=True, exist_ok=True)

    if platform.system() == "Windows":
        # cmd /u 固定以 UTF-16LE 输出，避免依赖控制台代码页或 Python 的默认编码。
        result = subprocess.run(
            ["cmd", "/u", "/c", "mklink", "/J", str(dst), str(src)],
            capture_output=True,
            text=True,
            encoding="utf-16-le",
        )
        if result.returncode != 0:
            print(Console.err(t("err_create_junction_failed", stderr=result.stderr)))
            return False
    else:
        dst.symlink_to(src)

    return True

def ensure_directory_link(
    src: Path,
    dst: Path,
    *,
    skip_if_src_missing: bool = False,
    skip_if_dst_not_link: bool = False,
) -> bool:
    """确保 dst 是指向 src 的目录链接，已正确指向时不重复创建。

    参数：
        src: 链接指向的源目录。
        dst: 要创建或检查的链接路径。
        skip_if_src_missing: src 不存在或不是目录时，是否提示并跳过。
            默认 False,此时返回失败。
        skip_if_dst_not_link: dst 已存在且不是目录链接时，是否保留原路径并跳过。
            默认 False,此时删除原路径后创建链接；普通目录会连同内容一起删除。
            dst 不存在时仍会创建链接。此跳过判断优先于源目录检查。
    """
    try:
        if skip_if_dst_not_link and dst.exists() and not is_directory_link(dst):
            print(Console.warn(t("wrn_directory_link_skip_existing_path", path=dst)))
            return True
        if not src.is_dir():
            print(Console.warn(t("wrn_directory_link_source_missing", link=dst, target=src)))
            return skip_if_src_missing
        if is_directory_link(dst) and dst.resolve() == src.resolve():
            print(Console.ok(t("inf_directory_link_exists", link=dst, target=src)))
            return True
        if dst.exists() or is_directory_link(dst):
            def _delete_dst():
                print(Console.info(t("inf_delete_old_dir", path=dst)))
                remove_directory_or_link(dst)

            if not _retry_on_permission(_delete_dst, error_key="err_directory_link_delete_failed", path=dst):
                return False
        print(Console.info(t("inf_creating_link", link=dst, target=src)))
        if create_directory_link(src, dst):
            print(Console.ok(t("inf_directory_link_created", link=dst, target=src)))
            return True
    except OSError as e:
        print(Console.err(t("err_directory_link_os_error", link=dst, target=src, error=e)))
    print(Console.err(t("err_directory_link_failed", link=dst, target=src)))
    return False


LOCALS_DIR = Path(__file__).parent / "locals" / "setup_workspace"


def _local_t(key, **kwargs):
    return key.format(**kwargs) if kwargs else key


def init_local() -> None:
    global _local_t
    t_func, load_error_path = init_localization(LOCALS_DIR)
    _local_t = t_func
    if load_error_path:
        print(Console.err(t("error_load_locale", path=load_error_path)))


def t(key: str, **kwargs) -> str:
    return _local_t(key, **kwargs)


try:
    OS_KEYWORD: str = {
        "windows": "win",
        "linux": "linux",
        "darwin": "macos",
    }[platform.system().lower()]
except KeyError as e:
    raise RuntimeError(
        f"Unrecognized operating system: {platform.system().lower()}"
    ) from e

try:
    ARCH_KEYWORD: str = {
        "amd64": "x86_64",
        "x86_64": "x86_64",
        "aarch64": "aarch64",
        "arm64": "aarch64",
    }[platform.machine().lower()]
except KeyError as e:
    raise RuntimeError(
        f"Unrecognized architecture: {platform.machine().lower()}"
    ) from e

try:
    MFW_DIST_NAME: str = {
        "win": "MaaFramework.dll",
        "linux": "libMaaFramework.so",
        "macos": "libMaaFramework.dylib",
    }[OS_KEYWORD]
except KeyError as e:
    raise RuntimeError(f"Unsupported OS for MaaFramework: {OS_KEYWORD}") from e

MXU_DIST_NAME: str = "mxu.exe" if OS_KEYWORD == "win" else "mxu"
CPP_ALGO_DIST_NAME: str = "cpp-algo.exe" if OS_KEYWORD == "win" else "cpp-algo"
CPP_ALGO_COMPANION_FILES: tuple[str, ...] = (
    ("WebView2Loader.dll",) if OS_KEYWORD == "win" else ()
)
# 云游戏外壳只支持 Windows，产物是 install/cloud-shell/ 下的单个 exe
CLOUD_SHELL_DIR_NAME: str = "cloud-shell"
CLOUD_SHELL_DIST_NAME: str = "maaend-cloud.exe"
ARCH_VARIANT_HINTS: dict[str, tuple[str, ...]] = {
    "x86_64": ("x86_64", "amd64", "x64"),
    "aarch64": ("aarch64", "arm64"),
}
TIMEOUT: int = 30
HTTP_MAX_ATTEMPTS: int = 3
DOWNLOAD_MAX_ATTEMPTS: int = 4
DOWNLOAD_CHUNK_SIZE: int = 65536
RELEASE_PER_PAGE: int = 10
RELEASE_MAX_PAGES: int = 3
RETRYABLE_STATUS_CODES: frozenset[int] = frozenset({500, 502, 503, 504})
_TRANSIENT_REQUEST_EXCEPTIONS: tuple[type[BaseException], ...] = (
    requests.exceptions.ChunkedEncodingError,
    requests.exceptions.ConnectionError,
    requests.exceptions.Timeout,
    requests.exceptions.ContentDecodingError,
    urllib3.exceptions.ProtocolError,
    urllib3.exceptions.ReadTimeoutError,
    urllib3.exceptions.DecodeError,
    http.client.IncompleteRead,
)
_ARCHIVE_CORRUPT_EXCEPTIONS: tuple[type[BaseException], ...] = (
    shutil.ReadError,
    zipfile.BadZipFile,
    EOFError,
    zlib.error,
)
CACHE_DIR: Path = PROJECT_BASE / ".cache"
VERSION_FILE_NAME: str = "version.json"

_http_session: requests.Session | None = None


def _get_http_session() -> requests.Session:
    """返回复用的 requests.Session（keep-alive + gzip + 自动系统代理）。"""
    global _http_session
    if _http_session is None:
        session = requests.Session()
        session.headers.update({"User-Agent": "MaaEnd-setup"})
        _http_session = session
    return _http_session


def _request_with_retry(
    url: str,
    *,
    headers: dict[str, str] | None = None,
    params: dict[str, str | int] | None = None,
    allow_redirects: bool = True,
    timeout: int = TIMEOUT,
    max_attempts: int = HTTP_MAX_ATTEMPTS,
    backoff_base: float = 1.0,
    session: requests.Session | None = None,
) -> requests.Response:
    """使用 requests.Session 发起 GET 请求，仅对瞬时网络错误与 5xx 做指数退避重试。"""
    client = session or _get_http_session()
    attempts = max(1, max_attempts)
    for attempt in range(1, attempts + 1):
        try:
            resp = client.get(
                url,
                headers=headers,
                params=params,
                allow_redirects=allow_redirects,
                timeout=timeout,
            )
        except _TRANSIENT_REQUEST_EXCEPTIONS as exc:
            if attempt >= attempts:
                raise
            delay = backoff_base * (2 ** (attempt - 1))
            print(
                Console.warn(
                    t(
                        "wrn_http_retry_error",
                        attempt=attempt,
                        max_attempts=attempts,
                        error=exc,
                        delay=f"{delay:.1f}",
                    )
                )
            )
            if delay > 0:
                time.sleep(delay)
            continue

        if resp.status_code in RETRYABLE_STATUS_CODES and attempt < attempts:
            status = resp.status_code
            resp.close()
            delay = backoff_base * (2 ** (attempt - 1))
            print(
                Console.warn(
                    t(
                        "wrn_http_retry_status",
                        status=status,
                        attempt=attempt,
                        max_attempts=attempts,
                        delay=f"{delay:.1f}",
                    )
                )
            )
            if delay > 0:
                time.sleep(delay)
            continue

        return resp

    raise RuntimeError("unreachable retry loop exit")


@cache
def get_github_token() -> str:
    """Return a GitHub token from the environment or GitHub CLI."""
    for variable in ("GITHUB_TOKEN", "GH_TOKEN"):
        token = os.environ.get(variable, "").strip()
        if token:
            return token

    gh_path = shutil.which("gh")
    if not gh_path:
        return ""

    try:
        result = subprocess.run(
            [gh_path, "auth", "token"],
            capture_output=True,
            text=True,
            check=False,
            timeout=5,
        )
    except (OSError, subprocess.TimeoutExpired):
        return ""

    if result.returncode != 0:
        return ""
    return result.stdout.strip()


def configure_token() -> None:
    """配置 GitHub Token，输出检测结果"""
    token = get_github_token()
    if token:
        os.environ["GH_TOKEN"] = token
        print(Console.ok(t("inf_github_token_configured")))
    else:
        print(Console.warn(t("wrn_github_token_not_configured")))
        print(Console.info(t("inf_github_token_hint")))
    print("-" * 40)


def run_command(
    cmd: list[str] | str, cwd: Path | str | None = None, shell: bool = False
) -> bool:
    """执行命令并输出日志，返回是否成功"""
    cmd_str = " ".join(cmd) if isinstance(cmd, list) else str(cmd)
    print(f"{Console.info(t('cmd_prefix'))} {cmd_str}")
    try:
        subprocess.check_call(cmd, cwd=cwd or PROJECT_BASE, shell=shell)
        print(Console.ok(t("inf_command_success", cmd=cmd_str)))
        return True
    except subprocess.CalledProcessError as e:
        print(Console.err(t("err_command_failed", cmd=cmd_str, error=e)))
        return False


def update_submodules(skip_if_exist: bool = True) -> bool:
    print(Console.hdr(t("inf_check_submodules")))

    # 兼容旧版本：model 可能是普通文件夹而非子模块，需要删除以确保子模块正常 clone
    model_path = PROJECT_BASE / "assets" / "resource" / "model"
    if model_path.is_dir() and not (model_path / "LICENSE").exists():
        print(Console.warn(t("wrn_model_not_submodule", path=model_path)))
        shutil.rmtree(model_path)
        print(Console.ok(t("inf_model_dir_removed", path=model_path)))

    if (
        not skip_if_exist
        or not (model_path / "LICENSE").exists()
        or not (PROJECT_BASE / "agent" / "cpp-algo" / "MaaUtils" / "MaaUtils.cmake").exists()
    ):
        print(Console.info(t("inf_updating_submodules")))
        return run_command(["git", "submodule", "update", "--init", "--recursive"])
    print(Console.ok(t("inf_submodules_exist")))
    return True


def bootstrap_maadeps(skip_if_exist: bool = True) -> bool:
    """下载 MaaDeps 预编译依赖"""
    maadeps_dir = (
        PROJECT_BASE / "agent" / "cpp-algo" / "MaaUtils" / "MaaDeps" / "vcpkg" / "installed"
    )
    if skip_if_exist and maadeps_dir.exists() and any(maadeps_dir.iterdir()):
        print(Console.ok(t("inf_maadeps_exist")))
        return True

    print(Console.info(t("inf_bootstrap_maadeps")))
    script_path = PROJECT_BASE / "tools" / "maadeps-download.py"
    return run_command([sys.executable, str(script_path)])


_dep_3rdparty_inited = False


def bootstrap_3rdparty(update: bool = False) -> bool:
    """委托给 tools.setup.dep_3rdparty，统一拉取 3rdparty 二进制 SDK（目前仅 WebView2）。

    直接 in-process 调用，跳过情形下不再启动 Python 子进程；当依赖已经齐备时只产出
    一行日志，体感上对齐 maafw/mxu 那条路径。具体下载逻辑、缓存策略、平台判断仍在
    dep_3rdparty 模块内部，本函数只做编排。
    """
    global _dep_3rdparty_inited
    try:
        if not _dep_3rdparty_inited:
            # 常规 import 不会触发 dep_3rdparty 自身的 `if __name__ == '__main__'` 引导，
            # 需要手动给它初始化一次 locale，否则 t() 拿到的还是 raw key。
            dep_3rdparty.init_local()
            _dep_3rdparty_inited = True
        return dep_3rdparty.download_all(skip_if_exist=not update)
    except Exception as exc:
        traceback.print_exc()
        print(
            Console.err(
                t(
                    "err_bootstrap_3rdparty_failed",
                    exc_type=type(exc).__name__,
                    error=exc,
                )
            )
        )
        return False


def run_build_script() -> bool:
    print(Console.hdr(t("inf_run_build_script")))
    return run_command([sys.executable, "-m", "tools.setup.build_and_install"])


@dataclass(frozen=True)
class ReleaseAsset:
    url: str
    name: str
    tag_name: str | None
    size: int | None = None
    sha256: str | None = None


def get_latest_release_asset(
    repo: str,
    keywords: list[str],
    prerelease: bool = True,
    *,
    per_page: int = RELEASE_PER_PAGE,
    max_pages: int = RELEASE_MAX_PAGES,
) -> ReleaseAsset | None:
    """
    获取指定 GitHub 仓库 Release 中首个符合是否预发布要求，且匹配所有关键字的资源元数据。

    https://docs.github.com/en/rest/releases/releases?apiVersion=2022-11-28#list-releases
    """
    api_url = f"https://api.github.com/repos/{repo}/releases"
    token = get_github_token()
    headers = {
        "Accept": "application/vnd.github+json",
        "X-GitHub-Api-Version": "2022-11-28",
    }
    if token:
        headers["Authorization"] = f"Bearer {token}"

    try:
        print(Console.info(t("inf_get_latest_release", repo=repo)))

        for page in range(1, max(1, max_pages) + 1):
            resp = _request_with_retry(
                api_url,
                headers=headers,
                params={"per_page": per_page, "page": page},
            )
            try:
                resp.raise_for_status()
                tags = resp.json()
            finally:
                resp.close()

            assert isinstance(tags, list)
            if not tags:
                if page == 1:
                    raise ValueError("No releases found (GitHub API)")
                break

            for tag in tags:
                assert isinstance(tag, dict)
                if (not prerelease and tag.get("prerelease", False)) or tag.get("draft", False):
                    continue
                assets = tag.get("assets", [])
                assert isinstance(assets, list)

                for asset in assets:
                    assert isinstance(asset, dict)
                    name = asset["name"].lower()
                    if all(k.lower() in name for k in keywords):
                        print(Console.ok(t("inf_matched_asset", name=asset["name"])))
                        tag_name = tag.get("tag_name") or tag.get("name")
                        raw_size = asset.get("size")
                        size = raw_size if isinstance(raw_size, int) and raw_size > 0 else None
                        sha256 = parse_artifact_digest(asset.get("digest"))
                        return ReleaseAsset(
                            url=asset["browser_download_url"],
                            name=asset["name"],
                            tag_name=tag_name,
                            size=size,
                            sha256=sha256,
                        )

            if len(tags) < per_page:
                break

        raise ValueError("No matching asset found in the latest release (GitHub API)")
    except requests.HTTPError as e:
        status_code = e.response.status_code if e.response is not None else 0
        reason = e.response.reason if e.response is not None else str(e)
        print(Console.err(t("err_get_release_http_error", code=status_code, reason=reason)))
    except _TRANSIENT_REQUEST_EXCEPTIONS as e:
        print(
            Console.err(
                t(
                    "err_get_release_network_retry_hint",
                    error_type=type(e).__name__,
                    error=e,
                )
            )
        )
    except Exception as e:
        print(Console.err(t("err_get_release_failed", error_type=type(e).__name__, error=e)))

    return None


def get_latest_release_url(
    repo: str, keywords: list[str], prerelease: bool = True
) -> tuple[str | None, str | None, str | None]:
    """兼容旧签名的包装函数，返回 (url, name, tag_name)。"""
    asset = get_latest_release_asset(repo, keywords, prerelease=prerelease)
    if asset is None:
        return None, None, None
    return asset.url, asset.name, asset.tag_name


def read_versions_file(path: Path) -> dict[str, str]:
    if not path.exists():
        return {}
    try:
        with open(path, encoding="utf-8") as f:
            data = json.load(f)
        versions = data.get("versions", {})
        if isinstance(versions, dict):
            return {str(k): str(v) for k, v in versions.items()}
    except Exception as e:
        print(Console.warn(t("wrn_read_version_failed", error=e)))
    return {}


def write_versions_file(path: Path, versions: dict[str, str]) -> None:
    try:
        path.parent.mkdir(parents=True, exist_ok=True)
        with open(path, "w", encoding="utf-8") as f:
            json.dump({"versions": versions}, f, ensure_ascii=False, indent=4)
        print(Console.ok(t("inf_write_version_file", path=path)))
        print(Console.info(t("inf_current_versions", versions=versions)))
    except Exception as e:
        print(Console.warn(t("wrn_write_version_failed", error=e)))


def _retry_on_permission(operation, *, error_key: str = "", **fmt_args) -> bool:
    """执行 operation()，遇 PermissionError 提示重试/退出。

    Returns True 表示成功，False 表示用户选择退出。
    非 PermissionError 异常直接上抛。
    """
    while True:
        try:
            operation()
            return True
        except PermissionError as e:
            print(Console.err(t("err_permission_denied", error=e)))
            if error_key:
                print(Console.err(t(error_key, **fmt_args)))
            cmd = input(t("prompt_retry_or_quit")).strip().lower()
            if cmd == "q":
                return False


def _update_versions(install_root: Path, values: dict[str, str | None]) -> None:
    """更新 version.json 中多个组件的版本号（单次读-改-写）。

    值为非空字符串时写入；值为 None 时删除对应键（用于清除过期记录，如
    release 回退安装后移除旧的 CI artifact digest）。
    """
    if not values:
        return
    version_file = install_root / VERSION_FILE_NAME
    versions = read_versions_file(version_file)
    for key, value in values.items():
        if value is None:
            versions.pop(key, None)
        elif value:
            versions[key] = value
    write_versions_file(version_file, versions)


def _update_component_version(
    install_root: Path,
    component_key: str,
    version: str,
) -> None:
    """更新 version.json 中单个组件的版本号"""
    if not version:
        return
    _update_versions(install_root, {component_key: version})


def parse_semver(version: str) -> tuple[list[int], list[str]]:
    """Parse a semver string into (core_numbers, prerelease_identifiers).

    Implements SemVer 2.0.0 precedence essentials used by compare_semver:
    - Ignore leading 'v'/'V'
    - Ignore build metadata (+...)
    - Compare core version as numeric dot-separated identifiers
    - Handle prerelease precedence (alpha/beta/rc, numeric identifiers, etc.)
    """
    if not version:
        return [], []

    v = version.strip()
    if v.startswith(("v", "V")):
        v = v[1:]

    # Drop build metadata for precedence comparison.
    if "+" in v:
        v = v.split("+", 1)[0]

    # Split core and prerelease.
    core_part, pre_part = ([*v.split("-", 1), ""])[:2] if "-" in v else (v, "")

    def parse_core_number(part: str) -> int:
        num = ""
        for ch in part:
            if ch.isdigit():
                num += ch
            else:
                break
        return int(num) if num else 0

    core_numbers = [parse_core_number(p) for p in core_part.split(".") if p != ""]
    prerelease = [p for p in pre_part.split(".") if p != ""] if pre_part else []
    return core_numbers, prerelease


def compare_semver(a: str | None, b: str | None) -> int:
    if not a and not b:
        return 0
    if a and not b:
        return 1
    if b and not a:
        return -1

    left_core, left_pre = parse_semver(a or "")
    right_core, right_pre = parse_semver(b or "")

    # Compare major.minor.patch (or longer) numerically.
    max_len = max(len(left_core), len(right_core))
    left_core += [0] * (max_len - len(left_core))
    right_core += [0] * (max_len - len(right_core))
    for left_item, right_item in zip(left_core, right_core, strict=False):
        if left_item > right_item:
            return 1
        if left_item < right_item:
            return -1

    # Core equal: version without prerelease has higher precedence.
    if not left_pre and not right_pre:
        return 0
    if not left_pre and right_pre:
        return 1
    if left_pre and not right_pre:
        return -1

    # Both prerelease: compare dot-separated identifiers.
    def is_numeric_identifier(s: str) -> bool:
        return s.isdigit()

    for left_item, right_item in zip(left_pre, right_pre, strict=False):
        l_num = is_numeric_identifier(left_item)
        r_num = is_numeric_identifier(right_item)

        if l_num and r_num:
            li, ri = int(left_item), int(right_item)
            if li > ri:
                return 1
            if li < ri:
                return -1
            continue

        if l_num and not r_num:
            return -1  # numeric < non-numeric
        if not l_num and r_num:
            return 1

        # both non-numeric: ASCII lexical compare
        if left_item > right_item:
            return 1
        if left_item < right_item:
            return -1

    # All shared identifiers equal: shorter prerelease has lower precedence.
    if len(left_pre) > len(right_pre):
        return 1
    if len(left_pre) < len(right_pre):
        return -1
    return 0


def ensure_cache_dir() -> Path:
    CACHE_DIR.mkdir(parents=True, exist_ok=True)
    return CACHE_DIR


def cleanup_cache_file(path: Path) -> None:
    try:
        if path.exists():
            path.unlink()
            print(Console.ok(t("inf_cache_cleaned", path=path)))
        meta = Path(str(path) + ".url")
        if meta.exists():
            meta.unlink()
    except OSError as e:
        print(Console.warn(t("wrn_cache_clean_failed", path=path, error=e)))


def clean_cache() -> None:
    if not CACHE_DIR.exists():
        print(Console.info(t("inf_cache_empty")))
        return
    total_size = 0
    count = 0
    for f in CACHE_DIR.iterdir():
        if f.is_file():
            total_size += f.stat().st_size
            count += 1
    if count == 0:
        print(Console.info(t("inf_cache_empty")))
        return
    size_mb = total_size / (1024 * 1024)
    print(Console.info(t("inf_cache_summary", count=count, size=f"{size_mb:.1f} MB")))
    try:
        shutil.rmtree(CACHE_DIR)
        print(Console.ok(t("inf_cache_purged")))
    except OSError as e:
        print(Console.warn(t("wrn_cache_clean_failed", path=CACHE_DIR, error=e)))


def _parse_positive_int(value: str | None) -> int:
    if not value:
        return 0
    try:
        parsed = int(value.strip())
    except (ValueError, TypeError):
        return 0
    return parsed if parsed > 0 else 0


def _parse_content_range(header_value: str) -> tuple[int | None, int | None, int | None]:
    """解析 Content-Range 头，返回 (start, end, total)。

    支持:
      - bytes start-end/total
      - bytes start-end/*
      - bytes */total
    """
    value = header_value.strip()
    if not value.lower().startswith("bytes "):
        return None, None, None
    spec = value[6:].strip()
    if "/" not in spec:
        return None, None, None
    range_part, total_part = spec.split("/", 1)
    range_part = range_part.strip()
    total_part = total_part.strip()

    total: int | None = None
    if total_part != "*":
        try:
            parsed_total = int(total_part)
            total = parsed_total if parsed_total >= 0 else None
        except ValueError:
            total = None

    if range_part == "*":
        return None, None, total
    if "-" not in range_part:
        return None, None, total
    start_str, end_str = range_part.split("-", 1)
    try:
        start = int(start_str.strip())
        end = int(end_str.strip())
    except ValueError:
        return None, None, total
    if start < 0 or end < start:
        return None, None, total
    return start, end, total


def _compute_file_sha256(path: Path) -> str:
    digest = hashlib.sha256()
    with open(path, "rb") as f:
        while True:
            chunk = f.read(DOWNLOAD_CHUNK_SIZE)
            if not chunk:
                break
            digest.update(chunk)
    return digest.hexdigest()


def download_file(
    url: str,
    dest_path: Path,
    resume: bool = False,
    extra_headers: dict[str, str] | None = None,
    *,
    expected_size: int | None = None,
    expected_sha256: str | None = None,
    max_attempts: int = DOWNLOAD_MAX_ATTEMPTS,
    backoff_base: float = 1.0,
) -> bool:
    """下载文件到指定路径。extra_headers 仅在初始请求携带，不跟随重定向。"""

    def to_percentage(current: float, total: float) -> str:
        return f"{(current / total) * 100:.1f}%" if total > 0 else ""

    def to_file_size(size: int | None) -> str:
        if size is None or size < 0:
            return "--"
        s = float(size)
        for unit in ["B", "KB", "MB", "GB", "TB"]:
            if s < 1024.0 or unit == "TB":
                return f"{s:.1f} {unit}"
            s /= 1024.0
        return "--"

    def to_speed(bps: float) -> str:
        if bps is None or bps <= 0:
            return "--/s"
        s = float(bps)
        for unit in ["B/s", "KB/s", "MB/s", "GB/s"]:
            if s < 1024.0 or unit == "GB/s":
                return f"{s:.1f} {unit}"
            s /= 1024.0
        return "--/s"

    def seconds_to_hms(sec: float | None) -> str:
        if sec is None or sec < 0:
            return "--:--:--"
        sec = int(sec)
        h = sec // 3600
        m = (sec % 3600) // 60
        s = sec % 60
        return f"{h:02d}:{m:02d}:{s:02d}"

    def _verify_sha256(path: Path) -> bool:
        if expected_sha256 is None:
            return True
        actual_sha256 = _compute_file_sha256(path)
        if actual_sha256 == expected_sha256.lower():
            return True
        print(
            Console.warn(
                t(
                    "wrn_download_checksum_mismatch",
                    expected=expected_sha256[:16],
                    actual=actual_sha256[:16],
                )
            )
        )
        return False

    def _open_stream(
        request_url: str,
        req_headers: dict[str, str],
        client: requests.Session,
    ) -> requests.Response:
        if extra_headers:
            initial_headers = {**req_headers, **extra_headers}
            first_resp = client.get(
                request_url,
                headers=initial_headers,
                stream=True,
                allow_redirects=False,
                timeout=TIMEOUT,
            )
            if 300 <= first_resp.status_code < 400 and first_resp.headers.get("Location"):
                next_url = urljoin(request_url, first_resp.headers["Location"])
                first_resp.close()
                return client.get(
                    next_url,
                    headers=req_headers,
                    stream=True,
                    allow_redirects=True,
                    timeout=TIMEOUT,
                )
            return first_resp
        return client.get(
            request_url,
            headers=req_headers,
            stream=True,
            allow_redirects=True,
            timeout=TIMEOUT,
        )

    def _retry_delay(attempt_num: int) -> float:
        return backoff_base * (2 ** (attempt_num - 1))

    try:
        dest_path.parent.mkdir(parents=True, exist_ok=True)
        print(Console.info(t("inf_start_download", url=url)))

        url_meta = Path(str(dest_path) + ".url")
        if resume and dest_path.exists():
            if url_meta.exists():
                try:
                    cached_url = url_meta.read_text(encoding="utf-8").strip()
                except OSError:
                    cached_url = ""
                if cached_url and cached_url != url:
                    print(Console.warn(t("wrn_cache_url_mismatch")))
                    cleanup_cache_file(dest_path)

            if dest_path.exists():
                pre_size = dest_path.stat().st_size
                if expected_size is not None and pre_size > expected_size:
                    print(
                        Console.warn(
                            t(
                                "wrn_cache_size_mismatch",
                                actual=pre_size,
                                expected=expected_size,
                            )
                        )
                    )
                    cleanup_cache_file(dest_path)
                elif expected_size is not None and pre_size == expected_size and expected_sha256 is not None:
                    if _verify_sha256(dest_path):
                        with contextlib.suppress(OSError):
                            url_meta.write_text(url, encoding="utf-8")
                        print(Console.ok(t("inf_cache_file_complete", path=dest_path)))
                        return True
                    cleanup_cache_file(dest_path)

        client = _get_http_session()
        attempts = max(1, max_attempts)
        attempt = 0
        fresh_recovery_used = False

        while attempt < attempts:
            existing_size = 0
            if resume and dest_path.exists():
                existing_size = dest_path.stat().st_size
                if existing_size > 0 and attempt == 0:
                    print(Console.info(t("inf_resume_detected", size=to_file_size(existing_size))))

            req_headers: dict[str, str] = {"Accept-Encoding": "identity"}
            if existing_size > 0:
                req_headers["Range"] = f"bytes={existing_size}-"

            print(Console.info(t("inf_connecting")), end="", flush=True)
            try:
                res = _open_stream(url, req_headers, client)
            except _TRANSIENT_REQUEST_EXCEPTIONS as exc:
                print()
                attempt += 1
                if not resume:
                    cleanup_cache_file(dest_path)
                if attempt >= attempts:
                    raise
                delay = _retry_delay(attempt)
                print(
                    Console.warn(
                        t(
                            "wrn_download_retry",
                            attempt=attempt,
                            max_attempts=attempts,
                            error=exc,
                            delay=f"{delay:.1f}",
                        )
                    )
                )
                if delay > 0:
                    time.sleep(delay)
                continue

            print()
            try:
                with res:
                    status_code = res.status_code

                    if status_code == 416 and existing_size > 0:
                        _, _, complete_len = _parse_content_range(res.headers.get("Content-Range", ""))
                        size_ok = (complete_len is None or complete_len == existing_size) and (
                            expected_size is None or existing_size == expected_size
                        )
                        if size_ok and _verify_sha256(dest_path):
                            with contextlib.suppress(OSError):
                                url_meta.write_text(url, encoding="utf-8")
                            print(Console.ok(t("inf_cache_file_complete", path=dest_path)))
                            return True
                        if not size_ok:
                            print(
                                Console.warn(
                                    t(
                                        "wrn_cache_size_mismatch",
                                        actual=existing_size,
                                        expected=complete_len if complete_len is not None else expected_size,
                                    )
                                )
                            )
                        cleanup_cache_file(dest_path)
                        if not fresh_recovery_used:
                            fresh_recovery_used = True
                            continue
                        attempt += 1
                        if attempt >= attempts:
                            return False
                        delay = _retry_delay(attempt)
                        if delay > 0:
                            time.sleep(delay)
                        continue

                    if status_code in RETRYABLE_STATUS_CODES:
                        attempt += 1
                        if attempt >= attempts:
                            res.raise_for_status()
                        delay = _retry_delay(attempt)
                        print(
                            Console.warn(
                                t(
                                    "wrn_http_retry_status",
                                    status=status_code,
                                    attempt=attempt,
                                    max_attempts=attempts,
                                    delay=f"{delay:.1f}",
                                )
                            )
                        )
                        if delay > 0:
                            time.sleep(delay)
                        continue

                    res.raise_for_status()

                    content_length = _parse_positive_int(res.headers.get("Content-Length"))
                    if status_code == 206:
                        range_start, range_end, range_total = _parse_content_range(
                            res.headers.get("Content-Range", "")
                        )
                        if range_start is not None and range_start != existing_size:
                            print(
                                Console.warn(
                                    t(
                                        "wrn_resume_range_mismatch",
                                        expected=existing_size,
                                        actual=range_start,
                                    )
                                )
                            )
                            cleanup_cache_file(dest_path)
                            if not fresh_recovery_used:
                                fresh_recovery_used = True
                                continue
                            attempt += 1
                            if attempt >= attempts:
                                return False
                            delay = _retry_delay(attempt)
                            if delay > 0:
                                time.sleep(delay)
                            continue
                        file_mode = "ab"
                        size_received = existing_size
                        size_total = (
                            range_total
                            or expected_size
                            or ((existing_size + content_length) if content_length > 0 else 0)
                        )
                        expected_session_bytes = content_length or (
                            (range_end - range_start + 1)
                            if (range_start is not None and range_end is not None)
                            else 0
                        )
                        print(
                            Console.info(
                                t(
                                    "inf_resuming_download",
                                    downloaded=to_file_size(existing_size),
                                    total=to_file_size(size_total),
                                )
                            )
                        )
                    else:
                        file_mode = "wb"
                        size_received = 0
                        size_total = content_length or expected_size or 0
                        expected_session_bytes = content_length
                        if existing_size > 0:
                            print(Console.warn(t("wrn_resume_not_supported")))

                    # 写入前先记录来源 URL，确保中途断流后下次续传能核对来源一致性。
                    with contextlib.suppress(OSError):
                        url_meta.write_text(url, encoding="utf-8")

                    session_received = 0
                    cached_progress_str = ""
                    start_ts = time.time()

                    with open(dest_path, file_mode) as out_file:
                        while True:
                            # read1() 保证断流前已到达 socket 的字节也能先返回落盘，同时在 EOF 截断时仍抛出 ProtocolError/IncompleteRead。
                            chunk = res.raw.read1(DOWNLOAD_CHUNK_SIZE, decode_content=True)
                            if not chunk:
                                break
                            out_file.write(chunk)
                            size_received += len(chunk)
                            session_received += len(chunk)

                            elapsed = max(1e-6, time.time() - start_ts)
                            speed = session_received / elapsed
                            eta = None
                            if size_total > 0 and speed > 0:
                                eta = (size_total - size_received) / speed

                            progress_str = (
                                f"{to_file_size(size_received)}/{to_file_size(size_total)} "
                                f"({to_percentage(size_received, size_total)}) | "
                                f"{to_speed(speed)} | ETA {seconds_to_hms(eta)}"
                            )

                            if progress_str != cached_progress_str:
                                print(
                                    f"\r{Console.info(t('inf_downloading', progress=progress_str))}",
                                    end="",
                                    flush=True,
                                )
                                cached_progress_str = progress_str

                    print()
                    content_encoding = res.headers.get("Content-Encoding", "").strip().lower()
                    is_identity_encoding = content_encoding in ("", "identity")
                    actual_size = dest_path.stat().st_size if dest_path.exists() else 0
                    target_total = size_total or expected_size or 0

                    session_incomplete = (
                        is_identity_encoding
                        and expected_session_bytes > 0
                        and session_received != expected_session_bytes
                    )
                    total_incomplete = size_total > 0 and (
                        size_received != size_total or actual_size != size_total
                    )
                    expected_incomplete = expected_size is not None and actual_size != expected_size

                    if session_incomplete or total_incomplete or expected_incomplete:
                        print(
                            Console.warn(
                                t(
                                    "wrn_download_incomplete",
                                    received=actual_size,
                                    expected=target_total,
                                )
                            )
                        )
                        attempt += 1
                        can_resume_prefix = resume and target_total > 0 and 0 < actual_size < target_total
                        if not can_resume_prefix:
                            cleanup_cache_file(dest_path)
                        if attempt >= attempts:
                            print(
                                Console.err(
                                    t(
                                        "err_download_incomplete",
                                        received=actual_size,
                                        expected=target_total,
                                    )
                                )
                            )
                            return False
                        delay = _retry_delay(attempt)
                        print(
                            Console.warn(
                                t(
                                    "wrn_download_retry",
                                    attempt=attempt,
                                    max_attempts=attempts,
                                    error=f"incomplete ({actual_size}/{target_total})",
                                    delay=f"{delay:.1f}",
                                )
                            )
                        )
                        if delay > 0:
                            time.sleep(delay)
                        continue

                    if not _verify_sha256(dest_path):
                        cleanup_cache_file(dest_path)
                        if existing_size > 0 and not fresh_recovery_used:
                            fresh_recovery_used = True
                            continue
                        attempt += 1
                        if attempt >= attempts:
                            return False
                        delay = _retry_delay(attempt)
                        if delay > 0:
                            time.sleep(delay)
                        continue

                    print(Console.ok(t("inf_download_complete", path=dest_path)))
                    with contextlib.suppress(OSError):
                        url_meta.write_text(url, encoding="utf-8")
                    return True
            except _TRANSIENT_REQUEST_EXCEPTIONS as exc:
                print()
                attempt += 1
                if not resume:
                    cleanup_cache_file(dest_path)
                if attempt >= attempts:
                    raise
                delay = _retry_delay(attempt)
                print(
                    Console.warn(
                        t(
                            "wrn_download_retry",
                            attempt=attempt,
                            max_attempts=attempts,
                            error=exc,
                            delay=f"{delay:.1f}",
                        )
                    )
                )
                if delay > 0:
                    time.sleep(delay)
                continue

        return False
    except requests.HTTPError as e:
        code = e.response.status_code if e.response is not None else 0
        reason = e.response.reason if e.response is not None else str(e)
        print(Console.err(t("err_network_error_with_code", reason=reason, code=code)))
    except requests.RequestException as e:
        print(Console.err(t("err_download_failed", error_type=type(e).__name__, error=e)))
    except Exception as e:
        print(Console.err(t("err_download_failed", error_type=type(e).__name__, error=e)))
    return False


def install_maafw(
    install_root: Path,
    skip_if_exist: bool = True,
    update_mode: bool = False,
    local_version: str | None = None,
) -> tuple[bool, str | None, bool]:
    """安装 MaaFramework，若遇占用则提示用户手动处理"""
    real_install_root = install_root.resolve()
    maafw_dest = real_install_root / "maafw"
    maafw_deps = PROJECT_BASE / "deps"
    maafw_agentbinary_src = maafw_deps / "share" / "MaaAgentBinary"
    maafw_agentbinary_dest = maafw_deps / "bin" / "MaaAgentBinary"
    maafw_installed = maafw_deps.exists() and any(maafw_deps.iterdir())

    if skip_if_exist and maafw_installed:
        print(Console.ok(t("inf_maafw_installed_skip")))
        return True, local_version, False

    asset = get_latest_release_asset(MFW_REPO, ["maa", OS_KEYWORD, ARCH_KEYWORD])
    if asset is None:
        print(Console.err(t("err_maafw_url_not_found")))
        return False, local_version, False
    url, filename, remote_version = asset.url, asset.name, asset.tag_name

    if (
        update_mode
        and maafw_installed
        and local_version
        and remote_version
        and compare_semver(local_version, remote_version) >= 0
    ):
        # 将 share/MaaAgentBinary 链接到 deps/bin；为避免MaaFramework 未来可能补上该目录，先保守处理，不是软链接时跳过。
        if not ensure_directory_link(maafw_agentbinary_src, maafw_agentbinary_dest, skip_if_src_missing=True, skip_if_dst_not_link=True):
            return False, local_version, False
        print(Console.ok(t("inf_maafw_latest_version", version=local_version)))
        return True, local_version, False

    cache_dir = ensure_cache_dir()
    download_path = cache_dir / filename
    if not download_file(
        url,
        download_path,
        resume=True,
        expected_size=asset.size,
        expected_sha256=asset.sha256,
    ):
        return False, local_version, False

    with tempfile.TemporaryDirectory() as tmp_dir:
        tmp_path = Path(tmp_dir)

        print(Console.info(t("inf_extract_maafw")))
        try:
            extract_root = tmp_path / "extracted"
            extract_root.mkdir(parents=True, exist_ok=True)

            # 先解压并校验包含 bin 目录，再替换现有 deps/ 与 install/maafw，避免坏包破坏本地环境。
            try:
                shutil.unpack_archive(str(download_path), extract_root)
            except _ARCHIVE_CORRUPT_EXCEPTIONS as e:
                cleanup_cache_file(download_path)
                print(Console.err(t("err_maafw_install_failed", error=e)))
                return False, local_version, False

            sdk_root = None
            for root, dirs, _ in os.walk(extract_root):
                if "bin" in dirs:
                    sdk_root = Path(root)
                    break

            if not sdk_root:
                print(Console.err(t("err_bin_not_found")))
                return False, local_version, False

            maafw_dest_is_link = is_directory_link(maafw_dest)
            if maafw_dest_is_link:
                print(Console.ok(t("inf_link_already_exists", path=maafw_dest)))
            elif maafw_dest.exists():
                if maafw_dest.is_dir():
                    def _delete_maafw_dest():
                        print(Console.info(t("inf_delete_old_dir", path=maafw_dest)))
                        remove_directory_or_link(maafw_dest)
                    try:
                        if not _retry_on_permission(_delete_maafw_dest, error_key="err_cannot_delete_maafw", path=maafw_dest):
                            return False, local_version, False
                    except Exception as e:
                        print(Console.err(t("err_unknown_error_delete", error=e)))
                        return False, local_version, False
                else:
                    maafw_dest.unlink(missing_ok=True)

            # 先将完整 SDK 复制到项目根目录 deps/
            print(Console.info(t("inf_copying_sdk", dest=maafw_deps)))
            def _copy_sdk():
                if maafw_deps.exists():
                    shutil.rmtree(maafw_deps)
                shutil.copytree(sdk_root, maafw_deps)
            if not _retry_on_permission(_copy_sdk, error_key="err_cannot_access_deps", path=maafw_deps):
                return False, local_version, False
            print(Console.ok(t("inf_sdk_copied", dest=maafw_deps)))

            # 将 share/MaaAgentBinary 链接到 deps/bin；为避免MaaFramework 未来可能补上该目录，先保守处理，不是软链接时跳过。
            if not ensure_directory_link(maafw_agentbinary_src, maafw_agentbinary_dest, skip_if_src_missing=True, skip_if_dst_not_link=True):
                return False, local_version, False

            if not maafw_dest_is_link:
                # 创建 install/maafw -> deps/bin 的目录链接
                bin_path = maafw_deps / "bin"
                print(Console.info(t("inf_creating_link", link=maafw_dest, target=bin_path)))
                if not create_directory_link(bin_path, maafw_dest):
                    print(Console.err(t("err_create_link_failed")))
                    return False, local_version, False

            print(Console.ok(t("inf_maafw_install_complete")))
            cleanup_cache_file(download_path)
            version_to_write = remote_version or local_version
            if version_to_write:
                _update_component_version(install_root, "maafw", version_to_write)
            return True, version_to_write, True
        except Exception as e:
            print(Console.err(t("err_maafw_install_failed", error=e)))
            return False, local_version, False


def install_mxu(
    install_root: Path,
    skip_if_exist: bool = True,
    update_mode: bool = False,
    local_version: str | None = None,
) -> tuple[bool, str | None, bool]:
    """安装 MXU，若遇占用则提示用户手动处理"""
    real_install_root = install_root.resolve()
    mxu_path = real_install_root / MXU_DIST_NAME
    mxu_installed = mxu_path.exists()

    if skip_if_exist and mxu_installed:
        print(Console.ok(t("inf_mxu_installed_skip")))
        return True, local_version, False

    asset = get_latest_release_asset(MXU_REPO, ["mxu", OS_KEYWORD, ARCH_KEYWORD])
    if asset is None:
        print(Console.err(t("err_mxu_url_not_found")))
        return False, local_version, False
    url, filename, remote_version = asset.url, asset.name, asset.tag_name

    if (
        update_mode
        and mxu_installed
        and local_version
        and remote_version
        and compare_semver(local_version, remote_version) >= 0
    ):
        print(Console.ok(t("inf_mxu_latest_version", version=local_version)))
        return True, local_version, False

    cache_dir = ensure_cache_dir()
    download_path = cache_dir / filename
    if not download_file(
        url,
        download_path,
        resume=True,
        expected_size=asset.size,
        expected_sha256=asset.sha256,
    ):
        return False, local_version, False

    with tempfile.TemporaryDirectory() as tmp_dir:
        tmp_path = Path(tmp_dir)

        print(Console.info(t("inf_extract_install_mxu")))
        try:
            extract_root = tmp_path / "extracted"
            extract_root.mkdir(parents=True, exist_ok=True)

            # 先解压并确认目标文件存在，再删除旧的 mxu 可执行文件，避免损坏压缩包删空本地安装。
            try:
                shutil.unpack_archive(str(download_path), extract_root)
            except _ARCHIVE_CORRUPT_EXCEPTIONS as e:
                cleanup_cache_file(download_path)
                print(Console.err(t("err_mxu_install_failed", error=e)))
                return False, local_version, False

            target_files = [MXU_DIST_NAME]
            if OS_KEYWORD == "win":
                target_files.append("mxu.pdb")
            target_file_set = {f.lower() for f in target_files}

            has_mxu_entry = any(
                (OS_KEYWORD == "macos" and item.name.lower() == "mxu.app")
                or item.name.lower() == MXU_DIST_NAME.lower()
                for item in extract_root.iterdir()
            )
            if not has_mxu_entry:
                print(Console.err(t("err_mxu_not_found", name=MXU_DIST_NAME)))
                return False, local_version, False

            if mxu_path.exists() or mxu_path.is_symlink():
                def _delete_mxu():
                    print(Console.info(t("inf_delete_old_file", path=mxu_path)))
                    mxu_path.unlink()
                try:
                    if not _retry_on_permission(_delete_mxu, error_key="err_cannot_delete_mxu", name=MXU_DIST_NAME):
                        return False, local_version, False
                except Exception as e:
                    print(Console.err(t("err_unknown_error_delete_file", error=e)))
                    return False, local_version, False

            real_install_root.mkdir(parents=True, exist_ok=True)
            copied = False
            for item in extract_root.iterdir():
                if OS_KEYWORD == "macos" and item.name.lower() == "mxu.app":
                    dest = real_install_root / item.name
                    remove_directory_or_link(dest)
                    shutil.copytree(item, dest, symlinks=True)
                    mxu_path.symlink_to(Path(item.name) / "Contents" / "MacOS" / MXU_DIST_NAME)
                    copied = mxu_path.is_file()
                    print(Console.ok(t("inf_updated_file", name=item.name)))
                elif item.name.lower() in target_file_set:
                    dest = real_install_root / item.name
                    shutil.copy2(item, dest)
                    print(Console.ok(t("inf_updated_file", name=item.name)))
                    if item.name.lower() == MXU_DIST_NAME.lower():
                        copied = True

            if not copied:
                print(Console.err(t("err_mxu_not_found", name=MXU_DIST_NAME)))
                return False, local_version, False
            print(Console.ok(t("inf_mxu_install_complete")))
            cleanup_cache_file(download_path)
            version_to_write = remote_version or local_version
            if version_to_write:
                _update_component_version(install_root, "mxu", version_to_write)
            return True, version_to_write, True
        except Exception as e:
            print(Console.err(t("err_mxu_install_failed", error=e)))
            return False, local_version, False


def find_cpp_algo_binary(search_root: Path) -> Path | None:
    preferred_names = (
        ["cpp-algo.exe", "cpp-algo"] if OS_KEYWORD == "win" else ["cpp-algo", "cpp-algo.exe"]
    )
    candidates: list[Path] = []
    for name in preferred_names:
        candidates.extend(path for path in search_root.rglob(name) if path.is_file())

    if not candidates:
        return None

    def _arch_rank(path_parts: list[str]) -> int:
        joined_path = "/".join(path_parts)
        preferred_hints = set(ARCH_VARIANT_HINTS.get(ARCH_KEYWORD, ()))
        all_hints = {hint for hints in ARCH_VARIANT_HINTS.values() for hint in hints}
        has_preferred_arch = any(hint in joined_path for hint in preferred_hints)
        has_other_arch = any(hint in joined_path for hint in (all_hints - preferred_hints))
        if has_preferred_arch:
            return 0
        if has_other_arch:
            return 2
        return 1

    def _score(path: Path) -> tuple[int, int, int, int]:
        path_parts = [part.lower() for part in path.parts]
        in_agent_dir = "agent" in path_parts
        agent_dir_rank = 0 if in_agent_dir else 1
        preferred_name_rank = 0 if path.name.lower() == preferred_names[0] else 1
        return agent_dir_rank, preferred_name_rank, _arch_rank(path_parts), len(path_parts)

    candidates.sort(key=_score)
    return candidates[0]


def _replace_file_with_retry(src_path: Path, target_path: Path) -> None:
    tmp_target = target_path.with_name(f".{target_path.name}.tmp")
    def _do_replace():
        tmp_target.unlink(missing_ok=True)
        shutil.copy2(src_path, tmp_target)
        os.replace(tmp_target, target_path)
    try:
        if not _retry_on_permission(_do_replace):
            raise PermissionError(t("err_user_declined_replace", path=target_path))
    finally:
        tmp_target.unlink(missing_ok=True)


def _is_supported_archive(path: Path) -> bool:
    lower_name = path.name.lower()
    for _, extensions, _ in shutil.get_unpack_formats():
        if any(lower_name.endswith(ext.lower()) for ext in extensions):
            return True
    return False


def copy_cpp_algo_binary(src_path: Path, install_root: Path) -> None:
    agent_dir = install_root / "agent"
    agent_dir.mkdir(parents=True, exist_ok=True)

    target_path = agent_dir / CPP_ALGO_DIST_NAME
    _replace_file_with_retry(src_path, target_path)
    print(Console.ok(t("inf_updated_file", name=target_path.name)))

    if OS_KEYWORD != "win":
        target_path.chmod(target_path.stat().st_mode | 0o111)

    pdb_src = src_path.with_suffix(".pdb")
    if pdb_src.exists():
        pdb_target = agent_dir / f"{Path(CPP_ALGO_DIST_NAME).stem}.pdb"
        _replace_file_with_retry(pdb_src, pdb_target)
        print(Console.ok(t("inf_updated_file", name=pdb_target.name)))

    for companion_name in CPP_ALGO_COMPANION_FILES:
        companion_src = src_path.parent / companion_name
        if not companion_src.exists():
            print(Console.warn(t("wrn_cpp_algo_companion_missing", name=companion_name)))
            continue
        companion_target = agent_dir / companion_name
        _replace_file_with_retry(companion_src, companion_target)
        print(Console.ok(t("inf_updated_file", name=companion_target.name)))


def _github_auth_headers() -> dict[str, str] | None:
    """Return GitHub API auth headers, or None if no token is configured."""
    token = get_github_token()
    if not token:
        return None
    return {
        "Authorization": f"Bearer {token}",
        "Accept": "application/vnd.github+json",
        "X-GitHub-Api-Version": "2022-11-28",
    }


def _git_output(*args: str) -> str | None:
    """Return trimmed output from a git command in the project checkout."""
    try:
        result = subprocess.run(
            ["git", "-C", str(PROJECT_BASE), *args],
            capture_output=True,
            text=True,
            check=False,
        )
    except OSError:
        return None
    if result.returncode != 0:
        return None
    output = result.stdout.strip()
    return output or None


def _current_git_branch() -> str | None:
    """Return the checked-out branch, or ``None`` for a detached checkout."""
    return _git_output("symbolic-ref", "--quiet", "--short", "HEAD")


def _current_git_head_sha() -> str | None:
    return _git_output("rev-parse", "HEAD")


def _is_git_sha(version: str | None) -> bool:
    """Return True if version looks like a short git SHA (7-40 hex chars)."""
    if not version:
        return False
    v = version.strip().lower()
    return 7 <= len(v) <= 40 and all(c in "0123456789abcdef" for c in v)


def _github_api_get(url: str, auth_headers: dict[str, str]) -> Any:
    """Make an authenticated GET request to the GitHub API and return parsed JSON."""
    resp = _request_with_retry(url, headers=auth_headers)
    try:
        resp.raise_for_status()
        return resp.json()
    finally:
        resp.close()


def parse_artifact_digest(value: object) -> str | None:
    """解析 GitHub artifact 的 digest 字段为 64 位小写 hex。

    GitHub 在 artifact 上传时计算并暴露 sha256:<hex>（UI 与 REST API 同一来源）。
    返回规范化后的 hex；无法解析（缺失 / 非字符串 / 前缀或长度不符）返回 None。
    """
    if not isinstance(value, str):
        return None
    text = value.strip()
    if text.lower().startswith('sha256:'):
        text = text[len('sha256:'):]
    text = text.strip().lower()
    if len(text) != 64:
        return None
    try:
        int(text, 16)
    except ValueError:
        return None
    return text


def _sort_runs_by_recency(runs: list[dict]) -> list[dict]:
    """Return *runs* ordered from newest to oldest.

    GitHub does not document an ordering for ``workflow_runs``; treating the
    first element as newest is what let a stale build be installed as latest.
    ``run_number`` is monotonic, so it leads; the other two only break ties,
    which keeps a missing field from distorting the order.
    """

    def _key(run: dict) -> tuple[int, str, int]:
        run_number = run.get("run_number")
        created_at = run.get("created_at")
        run_id = run.get("id")
        return (
            run_number if isinstance(run_number, int) else 0,
            created_at if isinstance(created_at, str) else "",
            run_id if isinstance(run_id, int) else 0,
        )

    return sorted(runs, key=_key, reverse=True)


def cpp_algo_artifact_name() -> str:
    """返回 install.yml 为 cpp-algo 上传的 artifact 名。"""
    return f"cpp-algo-{OS_KEYWORD}-{ARCH_KEYWORD}"


def cloud_shell_artifact_name() -> str:
    """返回 install.yml 为云游戏外壳上传的 artifact 名（仅 Windows 构建）。"""
    return f"cloud-shell-{OS_KEYWORD}-{ARCH_KEYWORD}"


def _find_ci_artifact_in_runs(
    auth_headers: dict[str, str],
    runs: list[dict],
    artifact_name: str,
    max_probe: int = 20,
) -> tuple[str | None, str | None, str | None]:
    """Return the newest matching (download_url, head_sha, digest) from *runs*.

    Runs are sorted here rather than trusted, and a run whose artifacts were
    pruned or expired is skipped instead of aborting the search, so one bad run
    cannot hide a good older one.

    Only the newest candidate is returned; whether it is worth installing is the
    caller's call, since that depends on the digest already recorded on disk.
    """
    probed = 0

    for run in _sort_runs_by_recency(runs):
        if probed >= max_probe:
            break

        run_id = run.get("id")
        head_sha = run.get("head_sha", "")
        if not run_id or not head_sha:
            continue
        probed += 1

        artifacts_url = (
            f"https://api.github.com/repos/{MAAEND_REPO}/actions/"
            f"runs/{run_id}/artifacts"
        )
        try:
            artifacts_data = _github_api_get(artifacts_url, auth_headers)
        except requests.HTTPError as e:
            status_code = e.response.status_code if e.response is not None else 0
            if status_code in (403, 429):
                print(Console.warn(t("wrn_ci_artifact_rate_limited", code=status_code)))
                break
            print(Console.warn(t("wrn_ci_artifact_list_artifacts_failed", error=e)))
            continue
        except requests.RequestException as e:
            print(Console.warn(t("wrn_ci_artifact_network_error", error=e)))
            continue
        except Exception as e:
            print(Console.warn(t("wrn_ci_artifact_list_artifacts_failed", error=e)))
            continue

        for artifact in artifacts_data.get("artifacts", []):
            if artifact.get("name") != artifact_name or artifact.get("expired", False):
                continue
            artifact_id = artifact["id"]
            download_url = (
                f"https://api.github.com/repos/{MAAEND_REPO}/actions/"
                f"artifacts/{artifact_id}/zip"
            )
            digest = parse_artifact_digest(artifact.get("digest"))
            print(Console.ok(t("inf_ci_artifact_found", sha=head_sha[:7])))
            return download_url, head_sha, digest

    return None, None, None


def _fetch_workflow_runs(
    auth_headers: dict[str, str],
    runs_url: str,
) -> list[dict] | None:
    """Fetch ``workflow_runs`` from *runs_url*, or None if the request failed."""
    try:
        data = _github_api_get(runs_url, auth_headers)
    except requests.HTTPError as e:
        status_code = e.response.status_code if e.response is not None else 0
        if status_code in (403, 429):
            print(Console.warn(t("wrn_ci_artifact_rate_limited", code=status_code)))
        else:
            print(Console.warn(t("wrn_ci_artifact_list_runs_failed", error=e)))
        return None
    except requests.RequestException as e:
        print(Console.warn(t("wrn_ci_artifact_network_error", error=e)))
        return None
    except Exception as e:
        print(Console.warn(t("wrn_ci_artifact_list_runs_failed", error=e)))
        return None
    return data.get("workflow_runs", [])


def _install_yml_runs_url(**query: str) -> str:
    """Build an install.yml workflow-runs URL from *query* parameters."""
    return (
        f"https://api.github.com/repos/{MAAEND_REPO}/actions/workflows/"
        f"install.yml/runs?{urlencode(query, quote_via=quote)}"
    )


def _remote_branch_tip(branch: str) -> str | None:
    """Return the commit a remote currently points *branch* at, or None.

    Listing runs by branch can return a stale page (observed alternating
    between a months-old and the current one), so the tip commit is queried
    instead and an old page cannot be mistaken for the latest build.
    """
    # A contributor's ``origin`` is usually their own fork, so only a remote
    # that really points at the canonical repo may answer.
    def _canonical_remote() -> str | None:
        remotes = _git_output("remote")
        for remote in (remotes.split() if remotes else []):
            url = (_git_output("remote", "get-url", remote) or "").removesuffix(".git").lower()
            if url.endswith(MAAEND_REPO.lower()) or f"/{MAAEND_REPO.lower()}" in url:
                return remote
        return None

    # The API is authoritative; a remote-tracking ref only reflects the last fetch.
    try:
        data = _github_api_get(
            f"https://api.github.com/repos/{MAAEND_REPO}/git/ref/heads/{branch}",
            {},
        )
    except Exception:
        data = None
    obj = (data or {}).get("object") or {}
    sha = obj.get("sha")
    if isinstance(sha, str) and sha:
        return sha

    remote = _canonical_remote()
    if remote:
        return _git_output("rev-parse", f"refs/remotes/{remote}/{branch}")
    return None


def _commit_pull_requests(
    auth_headers: dict[str, str],
    head_sha: str,
) -> list[dict]:
    """Return pull requests whose head is *head_sha* (possibly empty)."""
    try:
        return _github_api_get(
            f"https://api.github.com/repos/{MAAEND_REPO}/commits/{head_sha}/pulls",
            auth_headers,
        )
    except Exception:
        # Best-effort: a miss just means this route cannot help.
        return []


def _search_ci_artifact_runs(
    auth_headers: dict[str, str],
    runs_url: str,
    artifact_name: str,
) -> tuple[str | None, str | None, str | None]:
    """Query *runs_url* and return its newest matching artifact."""
    runs = _fetch_workflow_runs(auth_headers, runs_url)
    if not runs:
        return None, None, None
    return _find_ci_artifact_in_runs(auth_headers, runs, artifact_name)


def _branch_commit_shas(
    auth_headers: dict[str, str],
    branch: str,
    limit: int,
) -> list[str]:
    """Return commit hashes on *branch* newest first, or [] if unavailable."""
    try:
        data = _github_api_get(
            f"https://api.github.com/repos/{MAAEND_REPO}/commits?"
            f"{urlencode({'sha': branch, 'per_page': str(limit)})}",
            auth_headers,
        )
    except Exception:
        # Best-effort: falling back to a branch listing is the caller's choice.
        return []
    if not isinstance(data, list):
        return []
    return [c["sha"] for c in data if isinstance(c, dict) and c.get("sha")]


def _search_ci_artifact_by_commit(
    auth_headers: dict[str, str],
    branch: str,
    tip: str,
    artifact_name: str,
    max_commits: int = 30,
) -> tuple[str | None, str | None, str | None] | None:
    """Return the newest matching build on *branch*, walking back from *tip*.

    Listing runs by branch can return a wholly stale page whose newest entry is
    months old, and sorting cannot repair that, so commits are asked about one
    by one. Most commits have no run: a change that leaves the build inputs
    alone does not trigger CI.

    Returns None when the search could not be carried out (commit list
    unreadable, or a request failed), so the caller can tell "no build this
    far back" apart from "could not look".
    """
    commits = _branch_commit_shas(auth_headers, branch, max_commits)
    if not commits:
        return None

    for sha in [tip] + [c for c in commits if c != tip]:
        runs = _fetch_workflow_runs(
            auth_headers,
            _install_yml_runs_url(
                head_sha=sha, event="push", status="success", per_page="5",
            ),
        )
        # A failed request means we cannot tell whether this commit has a
        # build; probing on would report that failure as "not found".
        if runs is None:
            return None
        result = _find_ci_artifact_in_runs(auth_headers, runs, artifact_name)
        if result[0] is not None:
            return result
    return None, None, None


def _find_ci_artifact(
    auth_headers: dict[str, str] | None,
    pr_number: int | None = None,
    run_id: int | None = None,
    branch: str | None = None,
    artifact_name: str | None = None,
) -> tuple[str | None, str | None, str | None]:
    """Find a CI artifact from a successful install.yml workflow run.

    *artifact_name* defaults to the cpp-algo artifact; passing another name
    looks for that artifact instead (e.g. the CloudShell one).

    *run_id* and *pr_number* are explicit requests. Otherwise the current
    checkout is used: ``v2`` takes its newest push build, while any other
    branch resolves its own build by HEAD commit, then branch name, then the
    commit's PR, and only then falls back to ``v2`` with a warning.

    Returns (download_url, version_sha, digest) or (None, None, None).
    """
    if auth_headers is None:
        print(Console.info(t("inf_ci_artifact_no_token")))
        return None, None, None

    artifact_name = artifact_name or cpp_algo_artifact_name()

    # --- run_id branch: fetch a specific workflow run directly ---
    if run_id is not None:
        print(Console.info(t("inf_ci_artifact_search_run", run_id=run_id)))
        run_url = (
            f"https://api.github.com/repos/{MAAEND_REPO}/actions/runs/{run_id}"
        )
        try:
            run_data = _github_api_get(run_url, auth_headers)
        except requests.HTTPError as e:
            status_code = e.response.status_code if e.response is not None else 0
            if status_code in (403, 429):
                print(Console.warn(t("wrn_ci_artifact_rate_limited", code=status_code)))
            elif status_code == 404:
                print(Console.warn(t("wrn_ci_artifact_run_not_successful",
                                     run_id=run_id, status="404", conclusion="not found")))
            else:
                print(Console.warn(t("wrn_ci_artifact_list_runs_failed", error=e)))
            return None, None, None
        except requests.RequestException as e:
            print(Console.warn(t("wrn_ci_artifact_network_error", error=e)))
            return None, None, None
        except Exception as e:
            print(Console.warn(t("wrn_ci_artifact_list_runs_failed", error=e)))
            return None, None, None

        status = run_data.get("status", "?")
        conclusion = run_data.get("conclusion", "?")
        if status != "completed" or conclusion != "success":
            print(Console.warn(t("wrn_ci_artifact_run_not_successful",
                                 run_id=run_id, status=status, conclusion=conclusion)))
            return None, None, None

        head_sha = run_data.get("head_sha", "")
        artifacts_url = (
            f"https://api.github.com/repos/{MAAEND_REPO}/actions/"
            f"runs/{run_id}/artifacts"
        )
        try:
            artifacts_data = _github_api_get(artifacts_url, auth_headers)
        except requests.HTTPError as e:
            status_code = e.response.status_code if e.response is not None else 0
            if status_code in (403, 429):
                print(Console.warn(t("wrn_ci_artifact_rate_limited", code=status_code)))
            else:
                print(Console.warn(t("wrn_ci_artifact_list_artifacts_failed", error=e)))
            return None, None, None
        except requests.RequestException as e:
            print(Console.warn(t("wrn_ci_artifact_network_error", error=e)))
            return None, None, None
        except Exception as e:
            print(Console.warn(t("wrn_ci_artifact_list_artifacts_failed", error=e)))
            return None, None, None

        for artifact in artifacts_data.get("artifacts", []):
            if artifact.get("name") == artifact_name and not artifact.get("expired", False):
                artifact_id = artifact["id"]
                download_url = (
                    f"https://api.github.com/repos/{MAAEND_REPO}/actions/"
                    f"artifacts/{artifact_id}/zip"
                )
                print(Console.ok(t("inf_ci_artifact_found", sha=head_sha[:7])))
                return download_url, head_sha, parse_artifact_digest(artifact.get("digest"))

        print(Console.info(t("inf_ci_artifact_not_found")))
        return None, None, None

    # --- pr_number branch: search runs by PR head SHA ---
    if pr_number is not None:
        print(Console.info(t("inf_ci_artifact_search", name=artifact_name)))
        # Fetch PR metadata for head SHA and display info
        pr_url = f"https://api.github.com/repos/{MAAEND_REPO}/pulls/{pr_number}"
        try:
            pr_data = _github_api_get(pr_url, auth_headers)
        except requests.HTTPError as e:
            status_code = e.response.status_code if e.response is not None else 0
            if status_code == 404:
                print(Console.warn(t("inf_ci_artifact_pr_not_found", pr=pr_number)))
            elif status_code in (403, 429):
                print(Console.warn(t("wrn_ci_artifact_rate_limited", code=status_code)))
            else:
                print(Console.warn(t("wrn_ci_artifact_list_runs_failed", error=e)))
            return None, None, None
        except requests.RequestException as e:
            print(Console.warn(t("wrn_ci_artifact_network_error", error=e)))
            return None, None, None
        except Exception as e:
            print(Console.warn(t("wrn_ci_artifact_list_runs_failed", error=e)))
            return None, None, None

        pr_title = pr_data.get("title", "?")
        pr_author = pr_data.get("user", {}).get("login", "?")
        head_sha = pr_data.get("head", {}).get("sha", "")
        print(Console.info(t("inf_ci_artifact_pr_info",
                             pr=pr_number, title=pr_title, author=pr_author)))

        # Phase 1: query by head_sha (precise, covers the common case)
        if head_sha:
            runs_url = (
                f"https://api.github.com/repos/{MAAEND_REPO}/actions/workflows/"
                f"install.yml/runs?event=pull_request&status=success"
                f"&head_sha={head_sha}&per_page=10"
            )
            try:
                data = _github_api_get(runs_url, auth_headers)
            except requests.HTTPError as e:
                status_code = e.response.status_code if e.response is not None else 0
                if status_code in (403, 429):
                    print(Console.warn(t("wrn_ci_artifact_rate_limited", code=status_code)))
                    return None, None, None
                else:
                    print(Console.warn(t("wrn_ci_artifact_list_runs_failed", error=e)))
                    return None, None, None
            except requests.RequestException as e:
                print(Console.warn(t("wrn_ci_artifact_network_error", error=e)))
                return None, None, None
            except Exception as e:
                print(Console.warn(t("wrn_ci_artifact_list_runs_failed", error=e)))
                return None, None, None

            sha_runs = data.get("workflow_runs", [])
            if sha_runs:
                result = _find_ci_artifact_in_runs(
                    auth_headers, sha_runs, artifact_name,
                )
                if result[0] is not None:
                    return result

        # Covers force-pushed PRs, where CI ran against an older head SHA.
        # Not filtering on ``run["pull_requests"]``: it stays empty when the PR
        # head lives in a fork, and a push run may list an unrelated fork PR.
        head_ref = pr_data.get("head", {}).get("ref", "")
        if head_ref:
            ref_query = urlencode({
                "branch": head_ref,
                "status": "success",
                "per_page": "30",
            }, quote_via=quote)
            result = _search_ci_artifact_runs(
                auth_headers,
                f"https://api.github.com/repos/{MAAEND_REPO}/actions/workflows/"
                f"install.yml/runs?{ref_query}",
                artifact_name,
            )
            if result[0] is not None:
                return result

        print(Console.info(t("inf_ci_artifact_pr_no_runs", pr=pr_number)))
        return None, None, None

    # Detached checkouts normalize to v2.
    checkout_branch = branch if branch is not None else _current_git_branch()
    branch = checkout_branch or MAIN_BRANCH
    print(Console.info(t("inf_ci_artifact_search_branch", name=artifact_name, branch=branch)))

    def _search_runs(runs_url: str) -> tuple[str | None, str | None, str | None]:
        return _search_ci_artifact_runs(auth_headers, runs_url, artifact_name)

    # v2 is only push-triggered, and without the event filter forks that also
    # happen to have a branch named ``v2`` would leak their PR runs in here.
    if branch == MAIN_BRANCH:
        tip = _remote_branch_tip(branch)
        if tip:
            walked = _search_ci_artifact_by_commit(
                auth_headers, branch, tip, artifact_name,
            )
            if walked is not None:
                if walked[0] is not None:
                    return walked
                print(Console.info(t("inf_ci_artifact_no_runs", branch=branch)))
                print(Console.info(t("inf_ci_artifact_not_found")))
                return None, None, None

        # Only reached when the walk could not run (commit list unreadable, or
        # a request failed): a stale listing is still better than giving up.
        result = _search_runs(_install_yml_runs_url(
            branch=branch, event="push", status="success", per_page="20",
        ))
        if result[0] is not None:
            return result
        print(Console.info(t("inf_ci_artifact_no_runs", branch=branch)))
        print(Console.info(t("inf_ci_artifact_not_found")))
        return None, None, None

    # Any other branch: the local name is unreliable (``pr-4945`` for a branch
    # that is really ``feat/android-agent-ci``), so the commit is tried first as
    # the only rename-proof key, then the branch name, then the commit's PR.
    head_sha = _current_git_head_sha()
    if head_sha:
        result = _search_runs(_install_yml_runs_url(
            head_sha=head_sha, status="success", per_page="20",
        ))
        if result[0] is not None:
            return result

    result = _search_runs(_install_yml_runs_url(
        branch=branch, status="success", per_page="20",
    ))
    if result[0] is not None:
        return result

    # Force-pushed branches: CI only ever built a commit that is no longer the tip.
    if head_sha:
        for pull in _commit_pull_requests(auth_headers, head_sha):
            pull_sha = (pull.get("head") or {}).get("sha", "")
            if not pull_sha or pull_sha == head_sha:
                continue
            print(Console.info(t("inf_ci_artifact_search_pull",
                                 pr=pull.get("number", "?"))))
            result = _search_runs(_install_yml_runs_url(
                event="pull_request", head_sha=pull_sha,
                status="success", per_page="20",
            ))
            if result[0] is not None:
                return result

    # Announce the downgrade: silently using v2's agent is how users get misled.
    print(Console.warn(t("wrn_ci_artifact_branch_fallback", branch=branch, name=artifact_name)))
    if artifact_name == cpp_algo_artifact_name():
        print(Console.info(t("inf_ci_artifact_branch_fallback_hint")))
    main_tip = _remote_branch_tip(MAIN_BRANCH)
    if main_tip:
        walked = _search_ci_artifact_by_commit(
            auth_headers, MAIN_BRANCH, main_tip, artifact_name,
        )
        # Same rule as the v2 path above: once the commit list was read, a
        # miss is final — the branch listing can be a wholly stale page.
        if walked is not None:
            if walked[0] is not None:
                return walked
            print(Console.info(t("inf_ci_artifact_no_runs", branch=branch)))
            print(Console.info(t("inf_ci_artifact_not_found")))
            return None, None, None
    result = _search_runs(_install_yml_runs_url(
        branch=MAIN_BRANCH, event="push", status="success", per_page="20",
    ))
    if result[0] is not None:
        return result

    print(Console.info(t("inf_ci_artifact_no_runs", branch=branch)))
    print(Console.info(t("inf_ci_artifact_not_found")))
    return None, None, None


def _download_ci_artifact(
    download_url: str,
    auth_headers: dict[str, str],
    dest_path: Path,
) -> bool:
    """把 GitHub artifact 下载到 *dest_path*，返回是否下载成功。

    GitHub 的 artifact 接口会 302 跳到 Azure Blob 存储，跨域重定向不应携带
    Authorization 头（否则可能 401）。先禁用自动重定向取到 Location，再由
    download_file 从自带 SAS 签名的存储地址下载（支持 keep-alive、代理与重试）。
    """
    storage_url: str | None = None
    try:
        api_resp = _request_with_retry(
            download_url,
            headers=auth_headers,
            allow_redirects=False,
        )
        try:
            if 300 <= api_resp.status_code < 400:
                location = api_resp.headers.get("Location")
                if location:
                    storage_url = urljoin(download_url, location)
            else:
                body = api_resp.text[:512]
                print(
                    Console.warn(
                        t(
                            "wrn_ci_artifact_unexpected_status",
                            status=api_resp.status_code,
                            reason=api_resp.reason,
                            body=body,
                        )
                    )
                )
        finally:
            api_resp.close()
    except Exception:
        # 具体原因由调用方按“下载失败”统一提示，这里不重复打印。
        return False

    if storage_url is None:
        return False
    return download_file(storage_url, dest_path, resume=False)


def install_cpp_algo(
    install_root: Path,
    skip_if_exist: bool = True,
    update_mode: bool = False,
    local_version: str | None = None,
    pr_number: int | None = None,
    run_id: int | None = None,
) -> tuple[bool, str | None, bool]:
    real_install_root = install_root.resolve()
    cpp_algo_path = real_install_root / "agent" / CPP_ALGO_DIST_NAME
    cpp_algo_installed = cpp_algo_path.exists()

    # When a specific PR or run is requested, always proceed past the skip
    # check — the user explicitly asked for a particular artifact.
    if skip_if_exist and cpp_algo_installed and pr_number is None and run_id is None:
        print(Console.ok(t("inf_cpp_algo_installed_skip")))
        return True, local_version, False

    # ~~~ CI artifact fast path ~~~
    # Try to grab just the cpp-algo binary from a recent successful workflow run.
    # Default: latest v2 push. Optionally: from a specific PR or run ID.
    auth_headers = _github_auth_headers()
    local_versions = read_versions_file(install_root / VERSION_FILE_NAME)
    local_digest = local_versions.get("cpp_algo_sha256")

    explicit_selection = pr_number is not None or run_id is not None
    ci_url, ci_version, ci_digest = _find_ci_artifact(
        auth_headers, pr_number=pr_number, run_id=run_id,
    )

    # When a specific PR/run was requested but no artifact was found, fall
    # back to the current checkout's branch before trying a release.
    if ci_url is None and explicit_selection:
        print(Console.warn(t("wrn_ci_artifact_pr_run_not_found_fallback")))
        ci_url, ci_version, ci_digest = _find_ci_artifact(auth_headers)

    if ci_url:
        # Fast path: the remote artifact is byte-identical (same GitHub digest)
        # to the one we last downloaded — no need to re-download.
        if (
            update_mode
            and cpp_algo_installed
            and ci_digest is not None
            and local_digest
            and ci_digest == local_digest
        ):
            print(Console.ok(t("inf_cpp_algo_digest_match", sha=ci_digest[:16])))
            return True, local_version, False

        if update_mode and cpp_algo_installed and ci_digest is None:
            print(Console.warn(t("wrn_cpp_algo_digest_unavailable")))

        ci_should_skip = (
            update_mode
            and cpp_algo_installed
            and _is_git_sha(local_version)
            and _is_git_sha(ci_version)
            and local_version == ci_version
        )
        if ci_should_skip:
            print(Console.ok(t("inf_cpp_algo_latest_version", version=local_version)))
            return True, local_version, False

        cache_dir = ensure_cache_dir()
        ci_download_path = cache_dir / f"{cpp_algo_artifact_name()}.zip"
        ci_downloaded = (
            _download_ci_artifact(ci_url, auth_headers, ci_download_path)
            if auth_headers is not None
            else False
        )

        if ci_downloaded:
            with tempfile.TemporaryDirectory() as tmp_dir:
                extract_root = Path(tmp_dir) / "extracted"
                extract_root.mkdir(parents=True, exist_ok=True)
                try:
                    shutil.unpack_archive(str(ci_download_path), extract_root)
                    cpp_algo_src = find_cpp_algo_binary(extract_root)
                    if not cpp_algo_src:
                        print(Console.warn(t("wrn_ci_artifact_no_binary")))
                    else:
                        copy_cpp_algo_binary(cpp_algo_src, real_install_root)
                        print(Console.ok(t("inf_cpp_algo_install_complete")))
                        cleanup_cache_file(ci_download_path)
                        version_to_write = ci_version or local_version
                        _update_versions(install_root, {
                            "cpp_algo": version_to_write,
                            "cpp_algo_sha256": ci_digest,
                        })
                        return True, version_to_write, True
                except PermissionError:
                    # User declined the retry prompt — release fallback would
                    # hit the same file-in-use problem, so bail out directly.
                    cleanup_cache_file(ci_download_path)
                    return False, local_version, False
                except Exception as e:
                    print(Console.warn(t("wrn_ci_artifact_extract_failed", error=e)))
            cleanup_cache_file(ci_download_path)
        elif auth_headers is not None:
            print(Console.warn(t("wrn_ci_artifact_download_failed")))

        # Fall through to release download on any failure
        if auth_headers is not None:
            print(Console.info(t("inf_fallback_to_release")))

    # ~~~ Release fallback (original logic) ~~~
    asset = get_latest_release_asset(MAAEND_REPO, ["maaend", OS_KEYWORD, ARCH_KEYWORD])
    if asset is None:
        print(Console.err(t("err_cpp_algo_url_not_found")))
        return False, local_version, False
    url, filename, remote_version = asset.url, asset.name, asset.tag_name

    if (
        update_mode
        and cpp_algo_installed
        and local_version
        and remote_version
        and not _is_git_sha(local_version)
        and not _is_git_sha(remote_version)
        and compare_semver(local_version, remote_version) >= 0
    ):
        print(Console.ok(t("inf_cpp_algo_latest_version", version=local_version)))
        return True, local_version, False

    cache_dir = ensure_cache_dir()
    download_path = cache_dir / filename
    if not download_file(
        url,
        download_path,
        resume=True,
        expected_size=asset.size,
        expected_sha256=asset.sha256,
    ):
        return False, local_version, False

    with tempfile.TemporaryDirectory() as tmp_dir:
        tmp_path = Path(tmp_dir)

        print(Console.info(t("inf_extract_install_cpp_algo")))
        try:
            lower_filename = filename.lower()
            if lower_filename.endswith(".dmg"):
                if platform.system() != "Darwin":
                    print(Console.err(t("err_cpp_algo_dmg_unsupported")))
                    return False, local_version, False

                mount_dir = tmp_path / "mounted"
                mount_dir.mkdir(parents=True, exist_ok=True)
                attach_result = subprocess.run(
                    [
                        "hdiutil",
                        "attach",
                        str(download_path),
                        "-nobrowse",
                        "-readonly",
                        "-mountpoint",
                        str(mount_dir),
                    ],
                    capture_output=True,
                    text=True,
                )
                if attach_result.returncode != 0:
                    error_message = (
                        attach_result.stderr.strip()
                        or attach_result.stdout.strip()
                        or str(attach_result.returncode)
                    )
                    print(Console.err(t("err_cpp_algo_dmg_attach_failed", error=error_message)))
                    return False, local_version, False

                try:
                    cpp_algo_src = find_cpp_algo_binary(mount_dir)
                    if not cpp_algo_src:
                        print(Console.err(t("err_cpp_algo_not_found", name=CPP_ALGO_DIST_NAME)))
                        return False, local_version, False
                    copy_cpp_algo_binary(cpp_algo_src, real_install_root)
                finally:
                    detach_result = subprocess.run(
                        ["hdiutil", "detach", str(mount_dir), "-force"],
                        capture_output=True,
                        text=True,
                    )
                    if detach_result.returncode != 0:
                        error_message = (
                            detach_result.stderr.strip()
                            or detach_result.stdout.strip()
                            or str(detach_result.returncode)
                        )
                        print(Console.warn(t("wrn_cpp_algo_dmg_detach_failed", error=error_message)))
            else:
                cpp_algo_src: Path | None = None
                if _is_supported_archive(download_path):
                    extract_root = tmp_path / "extracted"
                    extract_root.mkdir(parents=True, exist_ok=True)
                    try:
                        shutil.unpack_archive(str(download_path), extract_root)
                    except _ARCHIVE_CORRUPT_EXCEPTIONS as e:
                        cleanup_cache_file(download_path)
                        print(Console.err(t("err_cpp_algo_install_failed", error=f"{type(e).__name__}: {e}")))
                        return False, local_version, False
                    cpp_algo_src = find_cpp_algo_binary(extract_root)
                elif download_path.is_file():
                    cpp_algo_src = download_path

                if not cpp_algo_src:
                    print(Console.err(t("err_cpp_algo_not_found", name=CPP_ALGO_DIST_NAME)))
                    return False, local_version, False
                copy_cpp_algo_binary(cpp_algo_src, real_install_root)

            print(Console.ok(t("inf_cpp_algo_install_complete")))
            cleanup_cache_file(download_path)
            version_to_write = remote_version or local_version
            # 走 Release 回退安装成功：清除 CI artifact digest 记录，避免旧 digest
            # 在新一轮 CI 恢复后误判"一致"而跳过下载。
            if version_to_write:
                _update_component_version(install_root, "cpp_algo", version_to_write)
            _update_versions(install_root, {"cpp_algo_sha256": None})
            return True, version_to_write, True
        except Exception as e:
            traceback.print_exc()
            error_with_type = f"{type(e).__name__}: {e}"
            print(Console.err(t("err_cpp_algo_install_failed", error=error_with_type)))
            return False, local_version, False


def find_cloud_shell_binary(search_root: Path) -> Path | None:
    """在解压后的 artifact 里找 maaend-cloud.exe，优先本机架构目录下的那个。"""
    candidates = [path for path in search_root.rglob(CLOUD_SHELL_DIST_NAME) if path.is_file()]
    if not candidates:
        return None

    def _arch_rank(path: Path) -> int:
        joined_path = "/".join(part.lower() for part in path.parts)
        preferred_hints = set(ARCH_VARIANT_HINTS.get(ARCH_KEYWORD, ()))
        all_hints = {hint for hints in ARCH_VARIANT_HINTS.values() for hint in hints}
        if any(hint in joined_path for hint in preferred_hints):
            return 0
        if any(hint in joined_path for hint in (all_hints - preferred_hints)):
            return 2
        return 1

    candidates.sort(key=lambda path: (_arch_rank(path), len(path.parts)))
    return candidates[0]


def copy_cloud_shell(src_binary: Path, install_root: Path) -> None:
    """把 maaend-cloud.exe 及其同目录下的文件装进 install/cloud-shell/。

    整个目录一起复制而不是只拷 exe：以后外壳若带出依赖 DLL 或数据文件，
    这里不用跟着改。
    """
    target_dir = install_root / CLOUD_SHELL_DIR_NAME
    target_dir.mkdir(parents=True, exist_ok=True)
    for item in sorted(src_binary.parent.iterdir()):
        if not item.is_file():
            continue
        target_path = target_dir / item.name
        _replace_file_with_retry(item, target_path)
        print(Console.ok(t("inf_updated_file", name=f"{CLOUD_SHELL_DIR_NAME}/{target_path.name}")))


def install_cloud_shell(
    install_root: Path,
    skip_if_exist: bool = True,
    update_mode: bool = False,
    local_version: str | None = None,
) -> tuple[bool, str | None, bool]:
    """从 CI artifact 安装云游戏外壳 CloudShell（仅 Windows）。

    外壳只在 install.yml 的 Windows 矩阵构建，并单独上传为 cloud-shell-win-<arch>，
    这里只取那一个小 artifact，不从 Release 回退——外壳随整包发布，为了一个 exe
    去下整个安装包不划算。取不到时只告警跳过：外壳只服务「云·终末地网页版」控制器，
    缺它不影响其它任务，不该让整个 setup-workspace 失败。
    """
    if OS_KEYWORD != "win":
        print(Console.info(t("inf_cloud_shell_windows_only")))
        return True, local_version, False

    real_install_root = install_root.resolve()
    shell_path = real_install_root / CLOUD_SHELL_DIR_NAME / CLOUD_SHELL_DIST_NAME

    if skip_if_exist and shell_path.exists():
        print(Console.ok(t("inf_cloud_shell_installed_skip")))
        return True, local_version, False

    auth_headers = _github_auth_headers()
    local_versions = read_versions_file(install_root / VERSION_FILE_NAME)
    local_digest = local_versions.get("cloud_shell_sha256")

    ci_url, ci_version, ci_digest = _find_ci_artifact(
        auth_headers, artifact_name=cloud_shell_artifact_name(),
    )
    if not ci_url:
        print(Console.warn(t("wrn_cloud_shell_no_artifact")))
        return True, local_version, False

    if (
        update_mode
        and shell_path.exists()
        and ci_digest is not None
        and local_digest
        and ci_digest == local_digest
    ):
        print(Console.ok(t("inf_cloud_shell_digest_match", sha=ci_digest[:16])))
        return True, local_version, False

    ci_download_path = ensure_cache_dir() / f"{cloud_shell_artifact_name()}.zip"
    if auth_headers is None or not _download_ci_artifact(
        ci_url, auth_headers, ci_download_path,
    ):
        print(Console.warn(t("wrn_cloud_shell_download_failed")))
        cleanup_cache_file(ci_download_path)
        return True, local_version, False

    with tempfile.TemporaryDirectory() as tmp_dir:
        extract_root = Path(tmp_dir) / "extracted"
        extract_root.mkdir(parents=True, exist_ok=True)
        try:
            shutil.unpack_archive(str(ci_download_path), extract_root)
            shell_src = find_cloud_shell_binary(extract_root)
            if not shell_src:
                print(Console.warn(t("wrn_cloud_shell_no_binary")))
                cleanup_cache_file(ci_download_path)
                return True, local_version, False
            copy_cloud_shell(shell_src, real_install_root)
        except PermissionError:
            # 用户选择不重试，本轮就当没装；外壳是可选项，不中断 setup。
            cleanup_cache_file(ci_download_path)
            return True, local_version, False
        except Exception as e:
            print(Console.warn(t("wrn_ci_artifact_extract_failed", error=e)))
            cleanup_cache_file(ci_download_path)
            return True, local_version, False

    cleanup_cache_file(ci_download_path)
    version_to_write = ci_version or local_version
    print(Console.ok(t("inf_cloud_shell_install_complete")))
    _update_versions(install_root, {
        "cloud_shell": version_to_write,
        "cloud_shell_sha256": ci_digest,
    })
    return True, version_to_write, True


def _is_cn_locale() -> bool:
    """检测当前系统语言是否为简体中文"""
    import locale as _locale

    loc = _locale.getlocale()
    lang = (loc[0] or "").lower()
    return lang in ("zh_cn", "chinese (simplified)_china")


def main() -> None:
    init_local()

    if _is_cn_locale():
        print(
            Console.warn(
                "[提示] 本脚本需要访问 GitHub，若出现下载超时或连接失败，可尝试配置系统代理"
            )
        )
        print("-" * 60)

    parser = argparse.ArgumentParser(prog="setup-workspace", description=t("description"))
    parser.add_argument("--update", action="store_true", help=t("arg_update"))
    parser.add_argument("--clean-cache", action="store_true", help=t("arg_clean_cache"))
    group = parser.add_mutually_exclusive_group()
    group.add_argument(
        "--cpp-algo-pr", type=int, default=None, metavar="N",
        help=t("arg_cpp_algo_pr"),
    )
    group.add_argument(
        "--cpp-algo-run", type=int, default=None, metavar="ID",
        help=t("arg_cpp_algo_run"),
    )
    args = parser.parse_args()

    if args.clean_cache:
        clean_cache()
        return

    install_dir = PROJECT_BASE / "install"
    version_file = install_dir / VERSION_FILE_NAME
    local_versions = read_versions_file(version_file)
    print(Console.hdr(t("header_workspace_init")))
    configure_token()
    if not update_submodules(skip_if_exist=not args.update):
        print(Console.err(t("fatal_submodule_failed")))
        sys.exit(1)
    print(Console.hdr(t("header_bootstrap_maadeps")))
    if not bootstrap_maadeps(skip_if_exist=True):   # 这玩意太慢了，也不常更新，没必要每次下载
        print(Console.err(t("fatal_maadeps_failed")))
        sys.exit(1)
    print(Console.hdr(t("header_bootstrap_3rdparty")))
    if not bootstrap_3rdparty(update=args.update):
        print(Console.err(t("fatal_3rdparty_failed")))
        sys.exit(1)
    print(Console.hdr(t("header_build_go")))
    if not run_build_script():
        print(Console.err(t("fatal_build_failed")))
        sys.exit(1)
    print(Console.hdr(t("header_download_deps")))
    maafw_ok, _, _ = install_maafw(
        install_dir,
        skip_if_exist=not args.update,
        update_mode=args.update,
        local_version=local_versions.get("maafw"),
    )
    if not maafw_ok:
        print(Console.err(t("fatal_maafw_failed")))
        sys.exit(1)

    mxu_ok, _, _ = install_mxu(
        install_dir,
        skip_if_exist=not args.update,
        update_mode=args.update,
        local_version=local_versions.get("mxu"),
    )
    if not mxu_ok:
        print(Console.err(t("fatal_mxu_failed")))
        sys.exit(1)

    cpp_algo_ok, _, _ = install_cpp_algo(
        install_dir,
        skip_if_exist=not args.update
        and args.cpp_algo_pr is None
        and args.cpp_algo_run is None,
        update_mode=args.update,
        local_version=local_versions.get("cpp_algo"),
        pr_number=args.cpp_algo_pr,
        run_id=args.cpp_algo_run,
    )
    if not cpp_algo_ok:
        print(Console.err(t("fatal_cpp_algo_failed")))
        sys.exit(1)

    # 云游戏外壳可选：取不到 CI 产物只告警，不中断 setup
    install_cloud_shell(
        install_dir,
        skip_if_exist=not args.update,
        update_mode=args.update,
        local_version=local_versions.get("cloud_shell"),
    )

    print(Console.ok(t("header_setup_complete")))
    print(Console.info(t("inf_workspace_ready", mxu_path=install_dir / MXU_DIST_NAME)))
    print(Console.info(t("inf_install_dir_hint", install_dir=install_dir)))

    dev_doc = (
        PROJECT_BASE / "docs/zh_cn/developers/README.md"
        if _is_cn_locale()
        else PROJECT_BASE / "docs/en_us/developers/README.md"
    )
    print(Console.info(t("inf_read_dev_doc", doc_path=dev_doc)))


if __name__ == "__main__":
    main()
