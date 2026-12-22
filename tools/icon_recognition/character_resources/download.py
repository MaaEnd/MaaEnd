"""下载三类角色 Sprite 到缓存，只返回本轮可发布的资源。"""

from io import BytesIO
from pathlib import Path
from typing import Any

from download import IMAGE_ROOT_URL, PUBLISHED_IMAGE_ROOT, DownloadJob, download_images
from PIL import Image

PORTRAIT_PREFIXES = {
    "charicon": "icon_",
    "charbattleicon": "icon_",
    "charroundicon": "icon_round_",
}


def validate_portrait(content: bytes) -> None:
    # 竖卡不是方图，两种圆头像边长也不是 2 的幂。保留原始尺寸和透明通道。
    with Image.open(BytesIO(content), formats=["PNG"]) as image:
        image.load()


def download_portraits(catalog: dict[str, dict[str, Any]], cache: Path, workers: int) -> list[DownloadJob]:
    jobs = []
    for char_id, row in catalog.items():
        for kind, prefix in PORTRAIT_PREFIXES.items():
            # 竖卡和战斗头像同名，缓存、下载报告和发布路径都要包含种类。
            # 远端取 Sprite，发布文件沿用识别器约定的 .png 名称。
            stem = f"{kind}/{prefix}{char_id}"
            relative = f"{stem}.png"
            jobs.append(
                DownloadJob(
                    icon_id=relative,
                    rarity=row["rarity"],
                    url=f"{IMAGE_ROOT_URL}/{stem}.spr.png@raw",
                    destination=cache / relative,
                    validate=validate_portrait,
                    published=PUBLISHED_IMAGE_ROOT / "char" / relative,
                )
            )

    report = download_images(jobs, workers=workers, timeout=60)
    if report["failures"]:
        raise RuntimeError(f"角色头像下载失败: {report['failures']}")
    missing = {entry["iconId"] for entry in report["unpublishedIcons"]}
    for path in sorted(missing):
        print(f"警告：头像尚未发布 (404)，跳过 {path}")
    preserved = {entry["iconId"] for entry in report["preservedIcons"]}
    for entry in report["preservedIcons"]:
        print(f"警告：保留已发布头像 {entry['iconId']}：{entry['error']}")
    available = [job for job in jobs if job.icon_id not in missing]
    absent = PORTRAIT_PREFIXES.keys() - {job.destination.parent.name for job in available}
    if absent:
        raise RuntimeError(f"整类头像均未找到，请检查资源路径: {sorted(absent)}")
    print(f"角色头像：可用 {len(available)}，未发布 {len(missing)}，缓存未变化 {report['skipped']}")
    return [job for job in available if job.icon_id not in preserved]
